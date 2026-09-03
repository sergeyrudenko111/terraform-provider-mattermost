package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/mattermost/mattermost/server/public/model"
)

func TestExampleIDLooksLikeAnIdentifier(t *testing.T) {
	t.Parallel()

	first, second := exampleID(0), exampleID(1)

	if len(first) != idLength {
		t.Errorf("exampleID(0) is %d characters, want %d", len(first), idLength)
	}
	if first == second {
		t.Error("the parts of a composite import example should be visibly different")
	}

	// The example has to be usable: an identifier is lower-case letters and
	// numbers, and the validator that checks a real one must accept it.
	if !idPattern.MatchString(first) {
		t.Errorf("exampleID(0) = %q, which is not a valid identifier", first)
	}
}

func TestPlaceholdersAndExampleParts(t *testing.T) {
	t.Parallel()

	attrs := []string{"team_id", "user_id"}

	got := placeholders(attrs)
	if got[0] != "<team_id>" || got[1] != "<user_id>" {
		t.Errorf("placeholders = %v, want them in angle brackets", got)
	}

	parts := exampleParts(attrs)
	if len(parts) != 2 || parts[0] == parts[1] {
		t.Errorf("exampleParts = %v, want two distinct identifiers", parts)
	}
}

func TestImportCompositeID(t *testing.T) {
	t.Parallel()

	handler := importCompositeID("mattermost_team_member", []string{"team_id", "user_id"})

	schema := rschema.Schema{
		Attributes: map[string]rschema.Attribute{
			"team_id": rschema.StringAttribute{Optional: true},
			"user_id": rschema.StringAttribute{Optional: true},
		},
	}

	newResponse := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{
			State: tfsdk.State{
				Schema: schema,
				Raw: tftypes.NewValue(tftypes.Object{
					AttributeTypes: map[string]tftypes.Type{
						"team_id": tftypes.String,
						"user_id": tftypes.String,
					},
				}, map[string]tftypes.Value{
					"team_id": tftypes.NewValue(tftypes.String, nil),
					"user_id": tftypes.NewValue(tftypes.String, nil),
				}),
			},
		}
	}

	// The happy path writes both parts.
	resp := newResponse()
	handler(context.Background(),
		resource.ImportStateRequest{ID: "team1:user1"}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("importing a well-formed identifier: %v", resp.Diagnostics)
	}

	// Too few parts is reported with an example, not a panic.
	resp = newResponse()
	handler(context.Background(), resource.ImportStateRequest{ID: "team1"}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("a composite import ID with too few parts should be rejected")
	}
	if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "<team_id>:<user_id>") {
		t.Errorf("the error should show the expected shape: %v", resp.Diagnostics)
	}

	// An empty part would address the wrong thing.
	resp = newResponse()
	handler(context.Background(), resource.ImportStateRequest{ID: "team1:"}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("a composite import ID with an empty part should be rejected")
	}
}

func TestUnsupportedDeleteError(t *testing.T) {
	t.Parallel()

	err := &unsupportedDeleteError{label: "terms of service", where: "in the system console"}

	message := err.Error()
	for _, want := range []string{"terms of service", "in the system console", "Terraform state"} {
		if !strings.Contains(message, want) {
			t.Errorf("Error() = %q, want it to mention %q", message, want)
		}
	}
}

func TestIDAttributeIsComputedAndStable(t *testing.T) {
	t.Parallel()

	attr := idAttribute("team")

	if !attr.Computed {
		t.Error("an identifier is assigned by the server, so it must be computed")
	}
	if len(attr.PlanModifiers) == 0 {
		t.Error("an identifier should be held stable across plans")
	}
	if attr.MarkdownDescription == "" {
		t.Error("the identifier should be described")
	}
}

func TestTimestampAttributes(t *testing.T) {
	t.Parallel()

	attrs := timestampAttributes("team")

	for _, name := range []string{"create_at", "update_at"} {
		attr, ok := attrs[name]
		if !ok {
			t.Errorf("timestampAttributes has no %s", name)

			continue
		}
		if !attr.IsComputed() {
			t.Errorf("%s must be computed", name)
		}
	}
}

func TestWithAttributes(t *testing.T) {
	t.Parallel()

	base := map[string]rschema.Attribute{"a": rschema.StringAttribute{Computed: true}}
	extra := map[string]rschema.Attribute{"b": rschema.StringAttribute{Computed: true}}

	got := withAttributes(base, extra)

	if len(got) != 2 {
		t.Errorf("withAttributes = %v, want both maps merged", got)
	}
	// The base must not be modified: it is often a shared literal.
	if len(base) != 1 {
		t.Error("withAttributes should not modify its first argument")
	}
}

func TestPluralisation(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"team":              "teams",
		"channel":           "channels",
		"permission scheme": "permission schemes",
		"custom emoji":      "custom emojis",
		"policy":            "policies",
		"webhook":           "webhooks",
		"class":             "classes",
		"box":               "boxes",
		"batch":             "batches",
		"dish":              "dishes",
	}

	for in, want := range tests {
		if got := plural(in); got != want {
			t.Errorf("plural(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSelectorNote(t *testing.T) {
	t.Parallel()

	if got := selectorNote([]string{"id"}); got != "" {
		t.Errorf("selectorNote with one selector = %q, want nothing to say", got)
	}

	got := selectorNote([]string{"email", "id", "username"})
	for _, want := range []string{"exactly one", "email", "id", "username"} {
		if !strings.Contains(got, want) {
			t.Errorf("selectorNote = %q, want it to mention %q", got, want)
		}
	}
}

func TestApplyKeepsAnEmptyStringTheConfigurationSet(t *testing.T) {
	t.Parallel()

	// A team planned with an empty description and no company name. Mattermost
	// reports both as "", which optString maps to null; only the first was
	// asked for, so only the first has to survive as "".
	planned := teamModel{
		Name:        types.StringValue("engineering"),
		DisplayName: types.StringValue("Engineering"),
		Description: types.StringValue(""),
		CompanyName: types.StringNull(),
		SchemeID:    types.StringUnknown(),
	}

	applyKeepingEmpty[teamModel, model.Team, *teamModel](&planned, &model.Team{
		Id:          "t1",
		Name:        "engineering",
		DisplayName: "Engineering",
	})

	if planned.Description.IsNull() || planned.Description.ValueString() != "" {
		t.Errorf("description = %v, want an empty string: Terraform rejects a planned \"\" coming back null",
			planned.Description)
	}
	if !planned.CompanyName.IsNull() {
		t.Errorf("company_name = %v, want null: nothing asked for it", planned.CompanyName)
	}
	if !planned.SchemeID.IsNull() {
		t.Errorf("scheme_id = %v, want null: an unknown plan value is not an empty string",
			planned.SchemeID)
	}
	if planned.ID.ValueString() != "t1" {
		t.Errorf("id = %v, want the applied object's", planned.ID)
	}
}
