package provider

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// The acceptance suite is required to exercise every resource and data source
// with every option it offers, so that an attribute nobody writes in anger
// cannot quietly be broken. Proving that by reading the tests does not scale,
// so it is checked mechanically instead.
//
// Each acceptance test registers the Terraform configurations it applies. The
// gate below reads every attribute those configurations set, compares the
// result against the schema, and fails with the names of anything the suite
// never writes. It runs without TF_ACC, so a gap is reported by `make test`
// rather than only by a full acceptance run.

// accConfigs records the configurations the acceptance suite applies, keyed by
// the type name of the resource or data source they cover.
//
//nolint:gochecknoglobals // a registry populated from init functions
var accConfigs = map[string][]string{}

// accRegistered records every configuration template that was registered,
// against the licence feature it needs, so that a run can tell a template that
// was skipped for want of a licence from one nobody applies at all.
//
//nolint:gochecknoglobals // a registry populated from init functions
var accRegistered = map[string]string{}

// accApplied records the configuration templates a run actually applied.
// Registering a template is a claim; applying it is the proof, and TestMain
// refuses to let a run finish with a claim it did not make good on.
//
//nolint:gochecknoglobals // a registry populated as the suite runs
var accApplied = struct {
	sync.Mutex

	seen map[string]bool
}{seen: map[string]bool{}}

// registerAccConfig records one configuration a test applies against a
// resource. Tests call it from an init function so registration happens
// whether or not TF_ACC is set.
func registerAccConfig(typeName string, configs ...string) {
	registerAccConfigLicensed("", typeName, configs...)
}

// registerAccDataConfig is registerAccConfig for a data source. A resource and
// a data source may share a type name, so the two are recorded separately.
func registerAccDataConfig(typeName string, configs ...string) {
	registerAccDataConfigLicensed("", typeName, configs...)
}

// registerAccDataConfigLicensed is registerAccConfigLicensed for a data
// source.
func registerAccDataConfigLicensed(feature, typeName string, configs ...string) {
	registerAccConfigLicensed(feature, dataKey+typeName, configs...)
}

// dataKey distinguishes a data source's registry entry from the resource of
// the same name.
const dataKey = "data:"

// registerAccConfigLicensed is registerAccConfig for a configuration that only
// applies on a server offering a particular feature. The requirement is either
// a licence feature, named as the client licence endpoint names it
// ("LDAPGroups", "SAML"), or a configuration setting written as
// "config:Section.Setting".
func registerAccConfigLicensed(feature, typeName string, configs ...string) {
	accConfigs[typeName] = append(accConfigs[typeName], configs...)

	for _, config := range configs {
		accRegistered[config] = feature
	}
}

// accConfig renders a registered configuration template and records that the
// suite applied it. Every Config field in the acceptance suite goes through
// here, so the record is complete by construction.
func accConfig(tmpl string, args ...any) string {
	accApplied.Lock()
	accApplied.seen[tmpl] = true
	accApplied.Unlock()

	return fmt.Sprintf(tmpl, args...)
}

// unappliedConfigs returns the registered templates a run did not apply,
// ignoring the ones whose licence feature the server does not have.
func unappliedConfigs(has func(string) bool) []string {
	accApplied.Lock()
	defer accApplied.Unlock()

	var out []string

	for config, feature := range accRegistered {
		if accApplied.seen[config] {
			continue
		}
		if feature != "" && !has(feature) {
			continue
		}
		out = append(out, describeConfig(config))
	}

	sort.Strings(out)

	return out
}

// describeConfig names a configuration by the blocks it declares, so a
// diagnostic points at something a reader can find. Two configurations that
// open with the same fixture block are told apart by what follows it.
func describeConfig(config string) string {
	locations := blockHeaderRe.FindAllStringSubmatchIndex(config, -1)
	blocks := make([]string, 0, len(locations))

	for _, loc := range locations {
		blocks = append(blocks, config[loc[2]:loc[3]]+" "+config[loc[4]:loc[5]])
	}

	if len(blocks) == 0 {
		return "(a configuration declaring no blocks)"
	}

	return strings.Join(blocks, " + ")
}

// exemptAttributes lists the attributes the suite is allowed not to write,
// keyed by "<type>.<attribute>", each with the reason it cannot be.
//
// An exemption is a gap being recorded rather than hidden. Every entry has to
// say what stops the suite exercising the attribute, and an entry that stops
// being true shows up as a coverage failure the moment the attribute becomes
// testable.
//
//nolint:gochecknoglobals // an immutable lookup table
var exemptAttributes = map[string]string{
	"mattermost_channel_bookmark.file_id": "Mattermost 11.8 answers 500 " +
		"(app.channel.bookmark.save.app_error) for every file bookmark, whether or not the file " +
		"has been attached to a post first, so the attribute cannot be exercised against a live " +
		"server. It is kept because the API documents it and a fixed server will accept it.",
}

// blockHeaderRe finds the opening line of a resource or data source block.
var blockHeaderRe = regexp.MustCompile(
	`(?m)^\s*(resource|data)\s+"([a-z0-9_]+)"\s+"[^"]+"\s*\{`)

// assignmentRe finds an attribute assignment or a nested block header inside a
// configuration body.
var assignmentRe = regexp.MustCompile(`(?m)^\s*([a-z_][a-z0-9_]*)\s*(=|\{)`)

// attributesWritten returns the attribute names a configuration sets on blocks
// of the given kind and type.
//
// The kind matters: a resource and a data source share a type name — a
// mattermost_team is both — so counting every block with that name would
// credit the data source with the attributes only the resource sets.
func attributesWritten(kind, typeName string, configs []string) map[string]bool {
	written := map[string]bool{}

	for _, config := range configs {
		for _, body := range blocksOfType(config, kind, typeName) {
			for _, m := range assignmentRe.FindAllStringSubmatch(body, -1) {
				written[m[1]] = true
			}
		}
	}

	return written
}

// blocksOfType returns the bodies of every block in config of one kind and
// type.
func blocksOfType(config, kind, typeName string) []string {
	locations := blockHeaderRe.FindAllStringSubmatchIndex(config, -1)
	out := make([]string, 0, len(locations))

	for _, loc := range locations {
		if config[loc[2]:loc[3]] != kind || config[loc[4]:loc[5]] != typeName {
			continue
		}

		if body, ok := blockBody(config[loc[1]-1:]); ok {
			out = append(out, body)
		}
	}

	return out
}

// blockBody returns the text between the brace that opens s and its match.
func blockBody(s string) (string, bool) {
	depth := 0

	for i, r := range s {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[1:i], true
			}
		}
	}

	return "", false
}

// settableAttributes returns the names of the attributes a practitioner may
// write on a resource: everything required or optional, at the top level and
// inside nested attributes.
func settableAttributes(attrs map[string]rschema.Attribute) map[string]bool {
	out := map[string]bool{}

	for name, attr := range attrs {
		if !attr.IsRequired() && !attr.IsOptional() {
			continue
		}
		out[name] = true

		for nested, child := range nestedResourceAttributes(attr) {
			if child.IsRequired() || child.IsOptional() {
				out[nested] = true
			}
		}
	}

	return out
}

// nestedResourceAttributes returns the attributes nested inside attr.
func nestedResourceAttributes(attr rschema.Attribute) map[string]rschema.Attribute {
	switch typed := attr.(type) {
	case rschema.SingleNestedAttribute:
		return typed.Attributes
	case rschema.ListNestedAttribute:
		return typed.NestedObject.Attributes
	case rschema.SetNestedAttribute:
		return typed.NestedObject.Attributes
	case rschema.MapNestedAttribute:
		return typed.NestedObject.Attributes
	default:
		return nil
	}
}

// settableDataAttributes is settableAttributes for a data source: the inputs a
// practitioner may write, which are the ones that are not purely computed.
func settableDataAttributes(attrs map[string]dschema.Attribute) map[string]bool {
	out := map[string]bool{}

	for name, attr := range attrs {
		if attr.IsRequired() || attr.IsOptional() {
			out[name] = true
		}
	}

	return out
}

// TestAccConfigsCoverEveryResourceOption fails when the acceptance suite never
// writes an attribute a resource offers.
func TestAccConfigsCoverEveryResourceOption(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, newResource := range providerResources() {
		r := newResource()

		metaResp := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)

		schemaResp := &resource.SchemaResponse{}
		r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

		if schemaResp.Diagnostics.HasError() {
			t.Errorf("%s: schema: %v", metaResp.TypeName, schemaResp.Diagnostics)

			continue
		}

		configs, ok := accConfigs[metaResp.TypeName]
		if !ok {
			t.Errorf("%s: the acceptance suite registers no configuration for this resource",
				metaResp.TypeName)

			continue
		}

		written := attributesWritten("resource", metaResp.TypeName, configs)
		missing := missingNames(metaResp.TypeName,
			settableAttributes(schemaResp.Schema.Attributes), written)

		if len(missing) > 0 {
			t.Errorf("%s: the acceptance suite never sets: %s",
				metaResp.TypeName, strings.Join(missing, ", "))
		}
	}
}

// TestAccConfigsCoverEveryDataSourceOption fails when the acceptance suite
// never exercises a data source, or never writes one of its inputs.
func TestAccConfigsCoverEveryDataSourceOption(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, newDataSource := range providerDataSources() {
		d := newDataSource()

		metaResp := &datasource.MetadataResponse{}
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)

		schemaResp := &datasource.SchemaResponse{}
		d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)

		if schemaResp.Diagnostics.HasError() {
			t.Errorf("%s: schema: %v", metaResp.TypeName, schemaResp.Diagnostics)

			continue
		}

		configs, ok := accConfigs[dataKey+metaResp.TypeName]
		if !ok {
			t.Errorf("%s: the acceptance suite registers no configuration for this data source",
				metaResp.TypeName)

			continue
		}

		written := attributesWritten("data", metaResp.TypeName, configs)
		missing := missingNames(metaResp.TypeName,
			settableDataAttributes(schemaResp.Schema.Attributes), written)

		if len(missing) > 0 {
			t.Errorf("%s: the acceptance suite never sets: %s",
				metaResp.TypeName, strings.Join(missing, ", "))
		}
	}
}

// missingNames returns the wanted names that were never written, in order,
// skipping the ones with a recorded exemption.
func missingNames(typeName string, wanted, written map[string]bool) []string {
	var missing []string

	for name := range wanted {
		if written[name] {
			continue
		}
		if _, exempt := exemptAttributes[typeName+"."+name]; exempt {
			continue
		}
		missing = append(missing, name)
	}

	sort.Strings(missing)

	return missing
}

// TestAccExemptionsAreStillNeeded fails when an attribute carries an exemption
// and is exercised anyway, so that a gap closed by a later test does not leave
// a stale excuse behind.
func TestAccExemptionsAreStillNeeded(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, newResource := range providerResources() {
		r := newResource()

		metaResp := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)

		written := attributesWritten("resource", metaResp.TypeName, accConfigs[metaResp.TypeName])

		for name := range written {
			if _, exempt := exemptAttributes[metaResp.TypeName+"."+name]; exempt {
				t.Errorf("%s.%s is exempt from the coverage gate but the suite writes it; "+
					"remove the exemption", metaResp.TypeName, name)
			}
		}
	}
}

// TestAccRegistryNamesAreKnown fails when a test registers a configuration for
// a type the provider does not offer, which would otherwise let a renamed
// resource silently lose its coverage.
func TestAccRegistryNamesAreKnown(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	known := map[string]bool{}

	for _, newResource := range providerResources() {
		metaResp := &resource.MetadataResponse{}
		newResource().Metadata(ctx,
			resource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)
		known[metaResp.TypeName] = true
	}

	for _, newDataSource := range providerDataSources() {
		metaResp := &datasource.MetadataResponse{}
		newDataSource().Metadata(ctx,
			datasource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)
		known[metaResp.TypeName] = true
	}

	for name := range accConfigs {
		if !known[strings.TrimPrefix(name, dataKey)] {
			t.Errorf("the acceptance suite registers a configuration for %q, "+
				"which the provider does not offer", name)
		}
	}
}
