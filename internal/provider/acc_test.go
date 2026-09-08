package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// Acceptance tests run against a real Mattermost server. They are skipped
// unless TF_ACC is set, and they create and destroy real records, so point
// them at a server you are willing to have written to.
//
//	TF_ACC=1 MATTERMOST_URL=https://mm.example.com MATTERMOST_TOKEN=... \
//	    go test ./internal/provider/ -v
//
// Every object a test creates is named with the tfacc- prefix and the run's
// own identifier, so a run cannot collide with a previous one and leftovers
// from an interrupted run are easy to find.

// testAccProtoV6Providers wires the provider under test into the harness.
//
//nolint:gochecknoglobals // the harness requires a package-level factory
var testAccProtoV6Providers = map[string]func() (tfprotov6.ProviderServer, error){
	"mattermost": providerserver.NewProtocol6WithError(New("acc")()),
}

// ErrStillExists reports an object that outlived its Terraform resource.
var ErrStillExists = errors.New("object still exists after destroy")

// testAccPreCheck fails fast when the environment is not configured, so a
// missing variable is reported once rather than as a wall of provider errors.
func testAccPreCheck(t *testing.T) {
	t.Helper()

	if os.Getenv("MATTERMOST_URL") == "" {
		t.Fatal("MATTERMOST_URL must be set for acceptance tests")
	}
	if os.Getenv("MATTERMOST_TOKEN") == "" &&
		(os.Getenv("MATTERMOST_USERNAME") == "" || os.Getenv("MATTERMOST_PASSWORD") == "") {
		t.Fatal("MATTERMOST_TOKEN, or MATTERMOST_USERNAME and MATTERMOST_PASSWORD, " +
			"must be set for acceptance tests")
	}
}

// skipUnlessAcceptance skips a test that touches the API before
// resource.Test's own TF_ACC gate would.
func skipUnlessAcceptance(t *testing.T) {
	t.Helper()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping the acceptance test")
	}
}

// accClientOnce builds the shared acceptance client at most once per run.
//
//nolint:gochecknoglobals // one client shared by the whole run
var accClientOnce struct {
	sync.Once

	client *mmclient.Client
	err    error
}

// testAccClient builds a client for the assertions the harness cannot make.
func testAccClient(t *testing.T) *mmclient.Client {
	t.Helper()
	skipUnlessAcceptance(t)

	accClientOnce.Do(func() {
		accClientOnce.client, accClientOnce.err = mmclient.New(context.Background(), mmclient.Config{
			URL:      os.Getenv("MATTERMOST_URL"),
			Token:    os.Getenv("MATTERMOST_TOKEN"),
			Username: os.Getenv("MATTERMOST_USERNAME"),
			Password: os.Getenv("MATTERMOST_PASSWORD"),
			Insecure: os.Getenv("MATTERMOST_INSECURE") == "1",
		})
	})

	if accClientOnce.err != nil {
		t.Fatalf("building the acceptance client: %v", accClientOnce.err)
	}

	return accClientOnce.client
}

// accRunID distinguishes one acceptance run from the next, so an object left
// behind by an interrupted run cannot collide with a fresh one on the fields
// Mattermost requires to be unique — a team's name, a username, an email.
//
//nolint:gochecknoglobals // one identifier shared by the whole run
var accRunID = strconv.FormatInt(time.Now().UnixNano()/int64(time.Millisecond), 36)

// AccPrefix marks every object the acceptance suite creates.
const AccPrefix = "tfacc"

// accName builds a collision-proof, URL-safe name for an object a test
// creates. Mattermost slugs allow lower-case letters, numbers, dashes and
// underscores, so the test's own name is folded into that alphabet.
func accName(t *testing.T, suffix string) string {
	t.Helper()

	name := strings.ToLower(t.Name())
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		default:
			return '-'
		}
	}, name)

	return trimName(fmt.Sprintf("%s-%s-%s-%s", AccPrefix, name, accRunID, suffix))
}

// maxNameLength is the longest name Mattermost accepts for a team or channel.
const maxNameLength = 64

// trimName keeps a generated name inside the server's length limit while
// leaving the run identifier and suffix — the parts that make it unique — in
// place, by trimming from the middle.
func trimName(name string) string {
	if len(name) <= maxNameLength {
		return name
	}

	keepTail := len(name) / 2
	head := name[:maxNameLength-keepTail]
	tail := name[len(name)-keepTail:]

	return strings.Trim(head+tail, "-")
}

// accEmail builds a unique email address for a user a test creates.
func accEmail(t *testing.T, suffix string) string {
	t.Helper()

	return accName(t, suffix) + "@example.com"
}

// requires skips a test whose feature the server does not offer.
//
// A requirement is either a licence feature, named as the client licence
// endpoint names it ("LDAPGroups", "SAML"), or a configuration setting written
// as "config:Section.Setting". Both are needed: a licence can cover a feature
// that the administrator has switched off, and guest accounts are exactly that
// case on a stock server.
//
// The suite is meant to run against whatever server is to hand, so a feature
// that is not available reports itself as skipped rather than failing the run.
func requires(t *testing.T, requirement string) {
	t.Helper()
	skipUnlessAcceptance(t)

	// Reading the licence and configuration needs a client, so make sure the
	// cached copies are populated before the requirement is evaluated.
	primeServerFacts(t)

	if !accRequirementMet(requirement) {
		t.Skipf("this server does not offer %s; skipping", requirement)
	}
}

// configPrefix marks a requirement that names a configuration setting rather
// than a licence feature.
const configPrefix = "config:"

// accRequirementMet reports whether the server offers a requirement. It works
// from the cached licence and configuration so that it can also be called
// outside a *testing.T, from the end-of-run registry check.
//
// Several requirements may be given, separated by commas, and all must hold:
// outgoing OAuth connections need both a licence and a configuration setting,
// and either one alone is not enough to run the test.
func accRequirementMet(requirement string) bool {
	if strings.Contains(requirement, ",") {
		for one := range strings.SplitSeq(requirement, ",") {
			if !accRequirementMet(strings.TrimSpace(one)) {
				return false
			}
		}

		return true
	}

	switch {
	case requirement == "":
		return true
	case strings.HasPrefix(requirement, "acc:"):
		return accSuiteRequirementMet(requirement)
	case strings.HasPrefix(requirement, configPrefix):
		return accConfigBoolAt(strings.TrimPrefix(requirement, configPrefix))
	default:
		return accLicense.features[requirement] == "true"
	}
}

// accConfigBoolAt reads a boolean from the server configuration by its dotted
// path, for example "GuestAccountsSettings.Enable".
func accConfigBoolAt(path string) bool {
	if accServerConfig.config == nil {
		return false
	}

	var current any = accServerConfig.config

	for part := range strings.SplitSeq(path, ".") {
		section, ok := current.(map[string]any)
		if !ok {
			return false
		}
		current, ok = section[part]
		if !ok {
			return false
		}
	}

	enabled, ok := current.(bool)

	return ok && enabled
}

// accServerConfig caches the server configuration for the run.
//
//nolint:gochecknoglobals // one configuration shared by the whole run
var accServerConfig struct {
	sync.Once

	config map[string]any
}

// primeServerFacts reads the licence and configuration once per run, so that
// every requirement can be answered without another round trip.
func primeServerFacts(t *testing.T) {
	t.Helper()

	licenseHas(t, "")

	accServerConfig.Do(func() {
		client := testAccClient(t)

		raw, err := client.DoAPIGet(context.Background(), "/config", "")
		if err != nil {
			t.Logf("reading the server configuration: %v", err)

			return
		}
		defer func() { _ = raw.Body.Close() }()

		decoded := map[string]any{}
		if err := json.NewDecoder(raw.Body).Decode(&decoded); err != nil {
			t.Logf("decoding the server configuration: %v", err)

			return
		}
		accServerConfig.config = decoded
	})

	accProfileAttributes.Do(func() {
		client := testAccClient(t)

		// Custom profile attributes are gated by a feature flag rather than by
		// a licence field or a configuration setting, so the only way to know
		// whether they are available is to ask for them.
		if _, _, err := client.ListCPAFields(context.Background()); err != nil {
			t.Logf("custom profile attributes are unavailable: %v", err)

			return
		}
		accCustomProfileAttributesAvailable = true
	})
}

// accProfileAttributes guards the one-off probe for custom profile attributes.
//
//nolint:gochecknoglobals // one answer shared by the whole run
var accProfileAttributes sync.Once

// accLicense caches the server's licence for the run.
//
//nolint:gochecknoglobals // one licence shared by the whole run
var accLicense struct {
	sync.Once

	features map[string]string
}

// licenseHas reports whether the server's licence enables a named feature,
// using the names the client licence endpoint uses ("LDAPGroups", "SAML").
func licenseHas(t *testing.T, feature string) bool {
	t.Helper()

	accLicense.Do(func() {
		client := testAccClient(t)
		features, _, err := client.GetOldClientLicense(context.Background(), "")
		if err != nil {
			t.Logf("reading the server licence: %v", err)

			return
		}
		accLicense.features = features
	})

	return accLicense.features[feature] == "true"
}

// checkDestroyed returns a CheckDestroy that asserts every resource of one
// type is gone, using getFn to look each one up directly.
func checkDestroyed(
	t *testing.T,
	resourceType string,
	getFn func(context.Context, *mmclient.Client, *terraform.ResourceState) error,
) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		client := testAccClient(t)

		for name, rs := range state.RootModule().Resources {
			if rs.Type != resourceType {
				continue
			}

			err := getFn(context.Background(), client, rs)
			if err == nil {
				return fmt.Errorf("%w: %s (%s)", ErrStillExists, name, rs.Primary.ID)
			}
			if !mmclient.Gone(err) {
				return fmt.Errorf("%s: unexpected error checking destroy: %w", name, err)
			}
		}

		return nil
	}
}

// notFoundErr builds the error the destroy checks return for an object that
// the server still reports but that Terraform should consider gone — an
// archived team or channel, or a deactivated user.
func notFoundErr() error {
	return &model.AppError{StatusCode: http.StatusNotFound, Id: "app.not_found"}
}

// accPassword returns a password that satisfies the server's default
// complexity rules: at least one lower-case letter, one upper-case letter, one
// number and one symbol.
func accPassword() string { return "Tfacc-" + accRunID + "-9X!" }

// checkListContains asserts that a collection data source returned at least
// one element whose attribute has the wanted value.
//
// The framework's own checks address a list element by index, which is no use
// against a server-ordered listing that may hold thousands of entries, so the
// search is done here instead.
func checkListContains(dataSource, itemsAttr, attrName, want string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[dataSource]
		if !ok {
			return fmt.Errorf("%w: %s", ErrNoSuchDataSource, dataSource)
		}

		count := rs.Primary.Attributes[itemsAttr+".#"]
		if count == "" || count == "0" {
			return fmt.Errorf("%w: %s returned no %s", ErrEmptyListing, dataSource, itemsAttr)
		}

		total, err := strconv.Atoi(count)
		if err != nil {
			return fmt.Errorf("%s: unreadable %s count %q: %w", dataSource, itemsAttr, count, err)
		}

		for i := range total {
			key := fmt.Sprintf("%s.%d.%s", itemsAttr, i, attrName)
			if rs.Primary.Attributes[key] == want {
				return nil
			}
		}

		return fmt.Errorf("%w: %s has no element whose %s is %q (searched %d)",
			ErrNotInListing, dataSource, attrName, want, total)
	}
}

// Errors the collection checks return.
var (
	// ErrNoSuchDataSource reports a data source missing from the state.
	ErrNoSuchDataSource = errors.New("data source not found in state")
	// ErrEmptyListing reports a collection data source that returned nothing.
	ErrEmptyListing = errors.New("collection data source returned nothing")
	// ErrNotInListing reports a collection missing an element it should hold.
	ErrNotInListing = errors.New("collection does not contain the expected element")
)

// checkListNonEmpty asserts that a collection data source returned something.
func checkListNonEmpty(dataSource, itemsAttr string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[dataSource]
		if !ok {
			return fmt.Errorf("%w: %s", ErrNoSuchDataSource, dataSource)
		}

		if count := rs.Primary.Attributes[itemsAttr+".#"]; count == "" || count == "0" {
			return fmt.Errorf("%w: %s returned no %s", ErrEmptyListing, dataSource, itemsAttr)
		}

		return nil
	}
}

// accTokenExpiry caches whether the server stores an access token's expiry.
//
//nolint:gochecknoglobals // one answer shared by the whole run
var accTokenExpiry struct {
	sync.Once

	stores bool
}

// serverStoresTokenExpiry reports whether this server honours the expires_at
// field on a personal access token.
//
// There is no configuration setting to read for it: the only way to find out
// is to issue a token with an expiry and look at what comes back. The probe
// creates a bot to own the token, revokes the token and disables the bot
// again, and caches its answer for the run.
func serverStoresTokenExpiry(t *testing.T) bool {
	t.Helper()

	accTokenExpiry.Do(func() {
		ctx := context.Background()
		client := testAccClient(t)

		bot, _, err := client.CreateBot(ctx, &model.Bot{Username: accName(t, "expiryprobe")})
		if err != nil {
			t.Logf("probing token expiry: creating the bot: %v", err)

			return
		}
		defer func() {
			if _, _, err := client.DisableBot(ctx, bot.UserId); err != nil {
				t.Logf("probing token expiry: disabling the bot: %v", err)
			}
		}()

		// Any future moment will do; the question is only whether it survives.
		expiry := time.Now().Add(24 * time.Hour).UnixMilli()

		token, _, err := client.CreateUserAccessToken(ctx, bot.UserId, "expiry probe", expiry)
		if err != nil {
			t.Logf("probing token expiry: creating the token: %v", err)

			return
		}
		defer func() {
			if _, err := client.RevokeUserAccessToken(ctx, token.Id); err != nil {
				t.Logf("probing token expiry: revoking the token: %v", err)
			}
		}()

		accTokenExpiry.stores = token.ExpiresAt != 0
	})

	return accTokenExpiry.stores
}

// attrRecorder remembers one attribute's value at a step, so that a later step
// can assert it did or did not change.
//
// A secret the practitioner never asked to rotate must survive an update.
// Several Mattermost endpoints take a whole object and store the token from
// the request body, so a provider that omitted it would quietly issue a new
// one; only comparing across steps catches that.
type attrRecorder struct {
	// name is the resource address the attribute belongs to.
	name string
	// attr is the attribute being watched.
	attr string
	// value is what was seen at the recording step.
	value string
}

// newAttrRecorder watches one attribute of one resource.
func newAttrRecorder(name, attr string) *attrRecorder {
	return &attrRecorder{name: name, attr: attr}
}

// record captures the attribute's current value.
func (r *attrRecorder) record() resource.TestCheckFunc {
	return func(state *terraform.State) error {
		value, err := lookupAttr(state, r.name, r.attr)
		if err != nil {
			return err
		}
		r.value = value

		return nil
	}
}

// checkUnchanged asserts the attribute still holds the recorded value.
func (r *attrRecorder) checkUnchanged() resource.TestCheckFunc {
	return func(state *terraform.State) error {
		value, err := lookupAttr(state, r.name, r.attr)
		if err != nil {
			return err
		}
		if r.value == "" {
			return fmt.Errorf("%w: %s.%s was never recorded", ErrNotRecorded, r.name, r.attr)
		}
		if value != r.value {
			return fmt.Errorf("%w: %s.%s changed across the update", ErrSecretRotated, r.name, r.attr)
		}

		return nil
	}
}

// lookupAttr reads one attribute out of the Terraform state.
func lookupAttr(state *terraform.State, name, attr string) (string, error) {
	rs, ok := state.RootModule().Resources[name]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrNoSuchDataSource, name)
	}

	return rs.Primary.Attributes[attr], nil
}

// Errors the recorder returns.
var (
	// ErrNotRecorded reports a comparison against a value never captured.
	ErrNotRecorded = errors.New("attribute was not recorded before the comparison")
	// ErrSecretRotated reports a secret that changed when it should not have.
	ErrSecretRotated = errors.New("secret changed across an update that did not ask for it")
)

// The suite's own requirements, named with an "acc:" prefix so they cannot be
// confused with a licence feature or a configuration setting. They cover the
// fixtures that cannot be conjured from the server: a licence file to install,
// and a plugin bundle the server can download for itself.
const (
	// accRequireLicenseFile is met when MATTERMOST_LICENSE_FILE names a
	// readable licence.
	accRequireLicenseFile = "acc:license_file"
	// accRequirePluginURL is met when MATTERMOST_PLUGIN_URL names a bundle.
	accRequirePluginURL = "acc:plugin_url"
	// accRequireCustomProfileAttributes is met when the server offers custom
	// profile attributes, which are gated by a feature flag rather than by a
	// licence field or a configuration setting.
	accRequireCustomProfileAttributes = "acc:custom_profile_attributes"
	// accRequireLDAPGroupDN is met when MATTERMOST_LDAP_GROUP_DN names a
	// group in the directory to link.
	accRequireLDAPGroupDN = "acc:ldap_group_dn"
)

// accLDAPGroupDN returns the directory group the environment names.
func accLDAPGroupDN() string { return os.Getenv("MATTERMOST_LDAP_GROUP_DN") }

// accCustomProfileAttributesAvailable records whether the server answers the
// custom profile attribute endpoints, decided once by asking it.
//
//nolint:gochecknoglobals // one answer shared by the whole run
var accCustomProfileAttributesAvailable bool

// accSuiteRequirementMet answers the suite's own requirements.
func accSuiteRequirementMet(requirement string) bool {
	switch requirement {
	case accRequireLicenseFile:
		path := os.Getenv("MATTERMOST_LICENSE_FILE")
		if path == "" {
			return false
		}
		_, err := os.Stat(path)

		return err == nil
	case accRequirePluginURL:
		return os.Getenv("MATTERMOST_PLUGIN_URL") != ""
	case accRequireCustomProfileAttributes:
		return accCustomProfileAttributesAvailable
	case accRequireLDAPGroupDN:
		return os.Getenv("MATTERMOST_LDAP_GROUP_DN") != ""
	case accRequireMailbox:
		return mailboxURL() != ""
	default:
		return false
	}
}

// accLicenseFileBase64 reads the licence file the environment names.
func accLicenseFileBase64(t *testing.T) string {
	t.Helper()

	raw, err := os.ReadFile(os.Getenv("MATTERMOST_LICENSE_FILE"))
	if err != nil {
		t.Fatalf("reading the licence file: %v", err)
	}

	return base64.StdEncoding.EncodeToString(raw)
}

// accFixturePluginID is the identifier of the do-nothing plugin the suite
// installs, declared in the manifest inside accFixturePluginBase64.
const accFixturePluginID = "com.slop.place.tfacc"

// accFixturePluginBase64 is a minimal plugin bundle: a gzipped tarball holding
// a manifest and an empty web application bundle, and nothing that runs.
//
// It is inline rather than a file on disk so that `go test` needs no fixtures
// beside it, and it is deliberately inert: the suite installs it to prove the
// resource works and removes it again.
const accFixturePluginBase64 = "H4sIAPQll2oC/+3TvU7DMBAH8Mx9CiszcRwakGDrwhOwV65zbY3iD9lOQUJ9d5yGqqjqCJ" +
	"WA/29xcj77ZNmnnOGxd577XiriaS2Vqn0/bLTlL9HZ4huI7L5tD2N2Por2/vR9iDetmN8W" +
	"TBRXMMQkQy5f/E/vM8ZK3ZWPrFQXnkJ5M85baWjMeKYQ5NoFwxZKkU/SKmJP+i0NgabMjq" +
	"IK2ift7LhgwTpXWZe22m7Y9KpY2hJLx40qH9xOdxQqI1OOGhcTk6fN46ATMW3zJfV9ZNJ2" +
	"LJBxO4p8KrijED+LCd5wMUWNtstIIU8uvyQ8cHFMeKWV9D4Hx/Pn/9Vgu56WXqbtmDlN15" +
	"2OqTby0AplTtzP9n/t/i9den3h+D/Z/6Jpzvr/bj5v0f/XUNfMusr5WQEAAAAAAAAAAAAA" +
	"AAAAAAAAv9EHEKdAqAAoAAA="
