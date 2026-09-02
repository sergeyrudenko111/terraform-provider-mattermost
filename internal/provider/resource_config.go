package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

var (
	_ resource.Resource                = (*configResource)(nil)
	_ resource.ResourceWithConfigure   = (*configResource)(nil)
	_ resource.ResourceWithImportState = (*configResource)(nil)
)

// serverConfig is the API object this resource round-trips: the settings the
// configuration names, and the values they had before Terraform touched them.
type serverConfig struct {
	// Managed is the current value of every setting the resource manages.
	Managed map[string]any
	// Restore is what those settings held before, so that destroying the
	// resource can put them back.
	Restore map[string]any
}

type configResource = crud[configModel, serverConfig, *configModel]

type configModel struct {
	ID       types.String `tfsdk:"id"`
	Settings types.String `tfsdk:"settings"`
	Restore  types.String `tfsdk:"restore"`
}

// GetID reports the identifier held in state.
func (m *configModel) GetID() types.String { return m.ID }

// Apply copies the managed settings into the model.
func (m *configModel) Apply(c *serverConfig) {
	m.ID = types.StringValue("config")
	m.Settings = jsonString(c.Managed)

	// The restore point is recorded once, when Terraform first takes the
	// settings over, and left alone afterwards: it is what the server held
	// before, not what it holds now.
	if m.Restore.IsNull() || m.Restore.IsUnknown() {
		m.Restore = jsonString(c.Restore)
	}
}

// NewConfigResource returns the mattermost_config resource.
func NewConfigResource() resource.Resource {
	return &configResource{
		name:  "config",
		label: "server configuration",
		schema: schema.Schema{
			MarkdownDescription: "Settings in the server configuration.\n\n" +
				"The configuration has several hundred settings across four dozen sections, and " +
				"a resource with an attribute for each would be unusable and would fall behind " +
				"every Mattermost release. This resource takes the settings you want to manage " +
				"as a JSON object shaped like the configuration itself, and manages exactly " +
				"those:\n\n" +
				"```hcl\n" +
				"resource \"mattermost_config\" \"this\" {\n" +
				"  settings = jsonencode({\n" +
				"    TeamSettings = {\n" +
				"      SiteName                  = \"Acme\"\n" +
				"      MaxUsersPerTeam           = 200\n" +
				"      EnableOpenServer          = false\n" +
				"    }\n" +
				"    ServiceSettings = {\n" +
				"      EnableCustomEmoji         = true\n" +
				"      EnableIncomingWebhooks    = true\n" +
				"    }\n" +
				"  })\n" +
				"}\n" +
				"```\n\n" +
				"Everything the object does not name is left alone, and is not reported as " +
				"drift. Section and setting names are those of `GET /api/v4/config`, which is " +
				"also what the system console writes.\n\n" +
				"Destroying the resource puts the managed settings back to the values they held " +
				"when Terraform first took them over, rather than leaving your changes in place.\n\n" +
				"> Only one `mattermost_config` should manage a given setting. Two that name the " +
				"same setting will fight, each reporting the other's value as drift.",
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Always `config`. The server has one configuration, so " +
						"there is nothing to distinguish.",
					PlanModifiers: []planModifierString{useStateForUnknown()},
				},
				"settings": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "The settings to manage, as a JSON object shaped like the " +
						"server configuration. Build it with `jsonencode` rather than writing JSON " +
						"by hand.",
					Validators: []validatorString{isJSONObject()},
				},
				"restore": schema.StringAttribute{
					Computed:  true,
					Sensitive: true,
					MarkdownDescription: "What the managed settings held before Terraform took them " +
						"over, recorded when the resource was created and used to put them back " +
						"when it is destroyed.\n\nIt is marked sensitive because the configuration " +
						"carries credentials. Mattermost redacts those on read, so a redacted value " +
						"is not written back.",
					PlanModifiers: []planModifierString{useStateForUnknown()},
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *configModel, d *diagnostics,
		) (*serverConfig, error) {
			wanted := jsonObject(plan.Settings, "settings", d)
			if d.HasError() {
				return nil, nil
			}

			// What the settings hold now is the restore point, so it is read
			// before anything is changed.
			before, err := currentConfig(ctx, c)
			if err != nil {
				return nil, err
			}

			managed, err := applyConfigSettings(ctx, c, wanted)
			if err != nil {
				return nil, err
			}

			return &serverConfig{
				Managed: managed,
				Restore: projectJSON(before, wanted),
			}, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *configModel,
		) (*serverConfig, error) {
			var wanted map[string]any
			if err := json.Unmarshal([]byte(strValue(state.Settings)), &wanted); err != nil {
				return nil, fmt.Errorf("reading the managed settings from state: %w", err)
			}

			current, err := currentConfig(ctx, c)
			if err != nil {
				return nil, err
			}

			return &serverConfig{Managed: projectJSON(current, wanted)}, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string, plan, _ *configModel, d *diagnostics,
		) (*serverConfig, error) {
			wanted := jsonObject(plan.Settings, "settings", d)
			if d.HasError() {
				return nil, nil
			}

			managed, err := applyConfigSettings(ctx, c, wanted)
			if err != nil {
				return nil, err
			}

			return &serverConfig{Managed: managed}, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *configModel,
		) error {
			restore := strValue(state.Restore)
			if restore == "" {
				return nil
			}

			var previous map[string]any
			if err := json.Unmarshal([]byte(restore), &previous); err != nil {
				return fmt.Errorf("reading the restore point from state: %w", err)
			}

			// A redacted value must not be written back: it would replace a
			// real credential with a row of asterisks.
			if _, err := applyConfigSettings(ctx, c, withoutRedacted(previous)); err != nil {
				return err
			}

			return nil
		},
		// The configuration has no identity to import by: importing it would
		// mean naming the settings to manage, which is the configuration's
		// job. `terraform apply` adopts whatever is already set.
		noImport: true,
	}
}

// currentConfig reads the server configuration as a plain JSON object, so that
// arbitrary settings can be projected out of it without a typed field for each.
func currentConfig(ctx context.Context, c *mmclient.Client) (map[string]any, error) {
	cfg, _, err := c.GetConfig(ctx)
	if err != nil {
		return nil, err
	}

	encoded, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("encoding the server configuration: %w", err)
	}

	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, fmt.Errorf("decoding the server configuration: %w", err)
	}

	return out, nil
}

// applyConfigSettings sends the wanted settings and returns them as stored.
//
// The patch endpoint takes a whole configuration object, but every setting on
// it is a pointer: a document that names three settings decodes to a structure
// whose other fields are nil, and the server leaves those alone. That is what
// makes managing a subset possible at all.
func applyConfigSettings(
	ctx context.Context, c *mmclient.Client, wanted map[string]any,
) (map[string]any, error) {
	if len(wanted) == 0 {
		return map[string]any{}, nil
	}

	// Check the settings exist before writing any of them. Mattermost ignores
	// what it does not recognise, so a document with one good setting and one
	// typo would otherwise apply the good one and then fail — leaving the
	// server changed, the error raised, and Terraform's state describing
	// neither.
	current, err := currentConfig(ctx, c)
	if err != nil {
		return nil, err
	}

	if missing := missingSettings(current, wanted, ""); len(missing) > 0 {
		return nil, &unknownSettingsError{paths: missing}
	}

	encoded, err := json.Marshal(wanted)
	if err != nil {
		return nil, fmt.Errorf("encoding the settings to apply: %w", err)
	}

	var patch model.Config
	if err := json.Unmarshal(encoded, &patch); err != nil {
		return nil, fmt.Errorf("the settings do not match the shape of the server "+
			"configuration: %w", err)
	}

	if _, _, err := c.PatchConfig(ctx, &patch); err != nil {
		return nil, err
	}

	// Read back rather than trusting the response: the server normalises some
	// settings, and drops others without saying so.
	stored, err := currentConfig(ctx, c)
	if err != nil {
		return nil, err
	}

	managed := projectJSON(stored, wanted)

	// The same check again, in case a setting went away between the two reads.
	// By this point the write has happened, so this can only report — which is
	// why the check above is the one that matters.
	if missing := missingSettings(managed, wanted, ""); len(missing) > 0 {
		return nil, &unknownSettingsError{paths: missing}
	}

	return managed, nil
}

// missingSettings lists the leaves of wanted that stored does not carry, as
// dotted paths.
func missingSettings(stored, wanted map[string]any, prefix string) []string {
	var missing []string

	for key, value := range wanted {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}

		storedValue, present := stored[key]
		if !present {
			missing = append(missing, path)

			continue
		}

		wantedSection, wantedIsSection := value.(map[string]any)
		storedSection, storedIsSection := storedValue.(map[string]any)

		if wantedIsSection && storedIsSection {
			missing = append(missing, missingSettings(storedSection, wantedSection, path)...)
		}
	}

	sort.Strings(missing)

	return missing
}

// unknownSettingsError reports settings the server does not have.
type unknownSettingsError struct{ paths []string }

func (e *unknownSettingsError) Error() string {
	return fmt.Sprintf(
		"the server configuration has no such setting: %s\n\n"+
			"Check the spelling against GET /api/v4/config on this server. Mattermost adds and "+
			"removes settings between releases, so a setting that exists in the documentation may "+
			"not exist on the version you are running.",
		strings.Join(e.paths, ", "))
}

// projectJSON returns the parts of source that shape names, keeping source's
// values.
//
// It is what lets the resource report only the settings the configuration
// manages: the shape comes from the practitioner's document, the values from
// the server's.
func projectJSON(source, shape map[string]any) map[string]any {
	out := make(map[string]any, len(shape))

	for key, wanted := range shape {
		value, ok := source[key]
		if !ok {
			continue
		}

		wantedSection, wantedIsSection := wanted.(map[string]any)
		valueSection, valueIsSection := value.(map[string]any)

		if wantedIsSection && valueIsSection {
			out[key] = projectJSON(valueSection, wantedSection)

			continue
		}

		out[key] = value
	}

	return out
}

// withoutRedacted drops the settings whose value the server redacted, so that
// restoring a configuration cannot overwrite a credential with asterisks.
func withoutRedacted(settings map[string]any) map[string]any {
	out := make(map[string]any, len(settings))

	for key, value := range settings {
		switch typed := value.(type) {
		case map[string]any:
			if section := withoutRedacted(typed); len(section) > 0 {
				out[key] = section
			}
		case string:
			if typed != model.FakeSetting {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}

	return out
}

// mergeSettings combines setting documents, with later ones winning. It is
// used by the tests, and kept here beside the projection it mirrors.
func mergeSettings(sources ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range sources {
		maps.Copy(out, m)
	}

	return out
}
