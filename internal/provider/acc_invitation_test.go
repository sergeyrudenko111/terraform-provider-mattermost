package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccConfigLicensed(accGuestInvitationRequirements, "mattermost_guest_invitation",
		testAccGuestInvitationPlain, testAccGuestInvitationMagic)
	registerAccConfigLicensed(accTeamInvitationRequirements, "mattermost_team_invitation",
		testAccTeamInvitationMinimal, testAccTeamInvitationMaximal)
}

// accTeamInvitationRequirements is what a server needs to invite members: the
// invitation switch, and a mailbox to read the result out of. No licence is
// involved, since an ordinary member is not a guest.
const accTeamInvitationRequirements = "config:ServiceSettings.EnableEmailInvitations," +
	accRequireMailbox

// accGuestInvitationRequirements is everything a server needs before it will
// send a guest a magic link: the licence, guests switched on, email
// invitations allowed, magic links allowed, and a mailbox the test can read
// the resulting link out of.
const accGuestInvitationRequirements = "GuestAccounts," +
	"config:GuestAccountsSettings.Enable," +
	"config:GuestAccountsSettings.EnableGuestMagicLink," +
	"config:ServiceSettings.EnableEmailInvitations," +
	accRequireMailbox

// testAccGuestInvitationFixtures is the team and the two channels the guests
// are invited into.
const testAccGuestInvitationFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Guest invitation host team"
}

resource "mattermost_channel" "first" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "First guest channel"
}

resource "mattermost_channel" "second" {
  team_id      = mattermost_team.host.id
  name         = "%[3]s"
  display_name = "Second guest channel"
}
`

// testAccGuestInvitationPlain sends the ordinary invitation: a signup link,
// one address, one channel, and nothing optional set.
const testAccGuestInvitationPlain = testAccGuestInvitationFixtures + `
resource "mattermost_guest_invitation" "test" {
  team_id     = mattermost_team.host.id
  emails      = ["%[4]s"]
  channel_ids = [mattermost_channel.first.id]
}
`

// testAccGuestInvitationMagic sends the magic-link invitation, to two
// addresses, into both channels, with a message. Every attribute forces
// replacement, so applying this after the plain one re-sends rather than
// editing.
const testAccGuestInvitationMagic = testAccGuestInvitationFixtures + `
resource "mattermost_guest_invitation" "test" {
  team_id     = mattermost_team.host.id
  emails      = ["%[5]s", "%[6]s"]
  channel_ids = [mattermost_channel.first.id, mattermost_channel.second.id]
  message     = "Welcome aboard, come and look at the channels."
  magic_link  = true
}
`

// Mattermost limits invitations to twenty an hour per sending account, and the
// limiter lives in the server's memory. Between them the two invitation tests
// spend six of that allowance per run, so a handful of runs against the same
// container will exhaust it and the seventh will fail rather than skip. That is
// the right failure — an invitation that cannot be sent is not a feature the
// server lacks — and `make down && make up` clears it.

// TestAccGuestInvitation sends both kinds of invitation and reads the mail the
// server sent, because the link is the whole point of the resource and the
// API's answer says nothing about it. A 200 from the send proves only that
// Mattermost queued something.
func TestAccGuestInvitation(t *testing.T) {
	requires(t, accGuestInvitationRequirements)

	team := accName(t, "t")
	first := accName(t, "c1")
	second := accName(t, "c2")
	plain := accEmail(t, "g0")
	magicOne := accEmail(t, "g1")
	magicTwo := accEmail(t, "g2")

	// Mail outlives the objects that caused it, so the addresses this test
	// used are emptied out of the mailbox whatever happens.
	t.Cleanup(func() { mailboxForget(t, plain, magicOne, magicTwo) })

	args := []any{team, first, second, plain, magicOne, magicTwo}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccGuestInvitationPlain, args...),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_guest_invitation.test",
						"delivered.#", "1"),
					resource.TestCheckResourceAttr("mattermost_guest_invitation.test",
						"delivered.0", plain),
					resource.TestCheckResourceAttrSet("mattermost_guest_invitation.test",
						"sent_at"),
					// The identifier is the team and the addresses, since
					// Mattermost gives an invitation none of its own.
					resource.TestMatchResourceAttr("mattermost_guest_invitation.test",
						"id", regexp.MustCompile(`^[a-z0-9]{26}:`+regexp.QuoteMeta(plain)+`$`)),
					// Without magic_link the guest is asked to make an account.
					checkInvitationBody(t, plain, "/signup_user_complete/"),
				),
			},
			{
				Config: accConfig(testAccGuestInvitationMagic, args...),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_guest_invitation.test",
						"delivered.#", "2"),
					resource.TestCheckResourceAttr("mattermost_guest_invitation.test",
						"magic_link", "true"),
					// Both addresses get a link that signs them in outright,
					// and the note travels with it.
					checkInvitationBody(t, magicOne, "/login/one_time_link?t="),
					checkInvitationBody(t, magicTwo, "/login/one_time_link?t="),
					checkInvitationBody(t, magicOne, "Welcome aboard"),
				),
			},
		},
	})
}

// checkInvitationBody asserts the invitation that reached an address contains
// a fragment of text.
func checkInvitationBody(t *testing.T, address, want string) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		body, err := mailboxAwait(t.Context(), address, want)
		if err != nil {
			return err
		}

		if !strings.Contains(body, want) {
			return fmt.Errorf("the invitation to %s does not contain %q", address, want)
		}

		return nil
	}
}

// --- the mailbox ---------------------------------------------------------
//
// Mailpit catches everything the server sends. It is not part of Mattermost,
// so the suite talks to it directly rather than through the provider's client.

// accRequireMailbox is met when MATTERMOST_MAILBOX_URL names a Mailpit
// instance catching the server's outgoing mail.
const accRequireMailbox = "acc:mailbox"

// mailboxURL is the Mailpit instance the environment names.
func mailboxURL() string {
	return strings.TrimRight(os.Getenv("MATTERMOST_MAILBOX_URL"), "/")
}

// mailboxTimeout bounds the wait for a message. Mattermost sends invitations
// from a background worker, so the mail arrives shortly after the API answers
// rather than during the call.
const mailboxTimeout = 30 * time.Second

// mailboxAwait returns the newest message sent to an address whose body holds
// want, waiting for it to arrive.
//
// It matches on the content rather than on the address alone because a
// replacement sends a second invitation to the same address, and the one that
// matters is the one carrying the new link.
func mailboxAwait(ctx context.Context, address, want string) (string, error) {
	deadline := time.Now().Add(mailboxTimeout)

	var last error

	for {
		bodies, err := mailboxBodies(ctx, address)
		if err != nil {
			last = err
		}

		for _, body := range bodies {
			if strings.Contains(body, want) {
				return body, nil
			}
		}

		if time.Now().After(deadline) {
			if last != nil {
				return "", fmt.Errorf("reading the mailbox for %s: %w", address, last)
			}

			return "", fmt.Errorf(
				"no message to %s containing %q arrived within %s (%d message(s) did)",
				address, want, mailboxTimeout, len(bodies))
		}

		time.Sleep(time.Second)
	}
}

// mailboxMessage is the part of a Mailpit message the suite reads. Mailpit
// spells its JSON in Go's own capitals rather than snake case, so the tags
// have to match it.
//
//nolint:tagliatelle // the field names are Mailpit's, not ours
type mailboxMessage struct {
	ID   string `json:"ID"`
	Text string `json:"Text"`
	HTML string `json:"HTML"`
	To   []struct {
		Address string `json:"Address"`
	} `json:"To"`
}

// mailboxSearch returns the messages Mailpit holds for an address.
func mailboxSearch(ctx context.Context, address string) ([]mailboxMessage, error) {
	query := url.Values{"query": {"to:" + address}}

	var page struct {
		Messages []mailboxMessage `json:"messages"`
	}

	if err := mailboxGet(ctx, "/api/v1/search?"+query.Encode(), &page); err != nil {
		return nil, err
	}

	return page.Messages, nil
}

// mailboxBodies returns the text of every message sent to an address, newest
// first, with the HTML part appended so a link that only appears there is
// still found.
func mailboxBodies(ctx context.Context, address string) ([]string, error) {
	found, err := mailboxSearch(ctx, address)
	if err != nil {
		return nil, err
	}

	bodies := make([]string, 0, len(found))

	for _, summary := range found {
		var full mailboxMessage
		if err := mailboxGet(ctx, "/api/v1/message/"+summary.ID, &full); err != nil {
			return nil, err
		}
		// The HTML part escapes the ampersands in a link, so both parts are
		// searched: whichever spelling the caller asked for, one of them has
		// it verbatim.
		bodies = append(bodies, full.Text+"\n"+full.HTML)
	}

	return bodies, nil
}

// mailboxForget deletes every message Mailpit holds for the given addresses,
// so a test leaves the mailbox as it found it.
func mailboxForget(t *testing.T, addresses ...string) {
	t.Helper()

	// A test's own context is already cancelled by the time its cleanup runs,
	// so the tidying is given one of its own.
	ctx, cancel := context.WithTimeout(context.Background(), mailboxTimeout)
	defer cancel()

	var ids []string

	for _, address := range addresses {
		found, err := mailboxSearch(ctx, address)
		if err != nil {
			t.Logf("emptying the mailbox for %s: %v", address, err)

			continue
		}

		for _, message := range found {
			ids = append(ids, message.ID)
		}
	}

	if len(ids) == 0 {
		return
	}

	if err := mailboxDelete(ctx, ids); err != nil {
		t.Logf("emptying the mailbox: %v", err)
	}
}

// mailboxDelete removes messages from the mailbox by identifier.
func mailboxDelete(ctx context.Context, ids []string) error {
	body, err := json.Marshal(map[string][]string{"IDs": ids})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete,
		mailboxURL()+"/api/v1/messages", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the mailbox answered %s", resp.Status)
	}

	return nil
}

// mailboxGet reads JSON from the mailbox.
func mailboxGet(ctx context.Context, path string, into any) error {
	base := mailboxURL()
	if base == "" {
		return errors.New("MATTERMOST_MAILBOX_URL is not set")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the mailbox answered %s for %s", resp.Status, path)
	}

	return json.NewDecoder(resp.Body).Decode(into)
}

// testAccTeamInvitationMinimal invites one address to the team with nothing
// optional set, which is the form the server's own clients send.
const testAccTeamInvitationMinimal = testAccGuestInvitationFixtures + `
resource "mattermost_team_invitation" "test" {
  team_id = mattermost_team.host.id
  emails  = ["%[4]s"]
}
`

// testAccTeamInvitationMaximal names channels and a message, which switches
// the endpoint to its object form.
const testAccTeamInvitationMaximal = testAccGuestInvitationFixtures + `
resource "mattermost_team_invitation" "test" {
  team_id     = mattermost_team.host.id
  emails      = ["%[5]s", "%[6]s"]
  channel_ids = [mattermost_channel.first.id, mattermost_channel.second.id]
  message     = "Come and join the team, there is room."
}
`

// TestAccTeamInvitation covers the member invitation, whose two config shapes
// take different paths through the API: a bare list of addresses, and an
// object naming channels and a message.
func TestAccTeamInvitation(t *testing.T) {
	requires(t, accTeamInvitationRequirements)

	team := accName(t, "t")
	first := accName(t, "c1")
	second := accName(t, "c2")
	plain := accEmail(t, "m0")
	withChannels := accEmail(t, "m1")
	alsoWithChannels := accEmail(t, "m2")

	t.Cleanup(func() { mailboxForget(t, plain, withChannels, alsoWithChannels) })

	args := []any{team, first, second, plain, withChannels, alsoWithChannels}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccTeamInvitationMinimal, args...),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team_invitation.test",
						"delivered.#", "1"),
					resource.TestCheckResourceAttr("mattermost_team_invitation.test",
						"delivered.0", plain),
					resource.TestCheckNoResourceAttr("mattermost_team_invitation.test",
						"channel_ids"),
					checkInvitationBody(t, plain, "/signup_user_complete/"),
				),
			},
			{
				Config: accConfig(testAccTeamInvitationMaximal, args...),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team_invitation.test",
						"delivered.#", "2"),
					resource.TestCheckResourceAttr("mattermost_team_invitation.test",
						"channel_ids.#", "2"),
					checkInvitationBody(t, withChannels, "/signup_user_complete/"),
					checkInvitationBody(t, alsoWithChannels, "Come and join the team"),
				),
			},
		},
	})
}
