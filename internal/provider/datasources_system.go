package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- the server configuration --------------------------------------------

// NewConfigDataSource returns the mattermost_config data source.
func NewConfigDataSource() datasource.DataSource {
	return &singletonDataSource[configDocument]{
		name: "config",
		description: "The whole server configuration, as JSON.\n\n" +
			"Read a setting out of it with `jsondecode`:\n\n" +
			"```hcl\n" +
			"data \"mattermost_config\" \"this\" {}\n\n" +
			"locals {\n" +
			"  site_name = jsondecode(data.mattermost_config.this.settings).TeamSettings.SiteName\n" +
			"}\n" +
			"```\n\n" +
			"Mattermost redacts credentials on read — a password comes back as a row of " +
			"asterisks — so the document is safe to look at but is not a backup.",
		entity: entity[configDocument]{
			label: "server configuration",
			attrs: map[string]dschema.Attribute{
				"settings": computedString("The configuration, as a JSON object."),
			},
			idFn: func(*configDocument) types.String { return types.StringValue("config") },
			mapFn: func(d *configDocument) map[string]attrValue {
				return map[string]attrValue{"settings": types.StringValue(d.JSON)}
			},
		},
		getFn: func(ctx context.Context, c *mmclient.Client) (*configDocument, error) {
			cfg, _, err := c.GetConfig(ctx)
			if err != nil {
				return nil, err
			}

			encoded, err := json.Marshal(cfg)
			if err != nil {
				return nil, fmt.Errorf("encoding the server configuration: %w", err)
			}

			return &configDocument{JSON: string(encoded)}, nil
		},
	}
}

// configDocument is the server configuration rendered as JSON.
type configDocument struct {
	// JSON is the configuration document.
	JSON string
}

// --- the licence ---------------------------------------------------------

// NewLicenseDataSource returns the mattermost_license data source.
func NewLicenseDataSource() datasource.DataSource {
	return &singletonDataSource[serverLicense]{
		name: "license",
		description: "The server's licence, and the features it enables.\n\n" +
			"`features` holds one entry per licensed feature, which is what to test before " +
			"declaring a resource that needs one:\n\n" +
			"```hcl\n" +
			"data \"mattermost_license\" \"this\" {}\n\n" +
			"resource \"mattermost_scheme\" \"restricted\" {\n" +
			"  count = data.mattermost_license.this.features[\"CustomPermissionsSchemes\"] " +
			"== \"true\" ? 1 : 0\n" +
			"  # ...\n" +
			"}\n" +
			"```\n\n" +
			"On an unlicensed server `is_licensed` is false and `features` is nearly empty.",
		entity: entity[serverLicense]{
			label: "licence",
			attrs: map[string]dschema.Attribute{
				"is_licensed":    computedBool("Whether the server has a licence at all."),
				"sku_name":       computedString("Name of the licensed product."),
				"sku_short_name": computedString("Short name of the licensed product."),
				"company":        computedString("Company the licence was issued to."),
				"users":          computedInt64("How many users the licence covers."),
				"issued_at":      computedString("When the licence was issued (RFC 3339)."),
				"starts_at":      computedString("When the licence takes effect (RFC 3339)."),
				"expires_at":     computedString("When the licence expires (RFC 3339)."),
				"features": computedStringMap(
					"Every field the licence endpoint reports, one per licensed feature."),
			},
			idFn: func(l *serverLicense) types.String {
				return types.StringValue(firstNonEmpty(l.Features["Id"], "unlicensed"))
			},
			mapFn: func(l *serverLicense) map[string]attrValue {
				return map[string]attrValue{
					"is_licensed":    types.BoolValue(l.Features["IsLicensed"] == "true"),
					"sku_name":       optString(l.Features["SkuName"]),
					"sku_short_name": optString(l.Features["SkuShortName"]),
					"company":        optString(l.Features["Company"]),
					"users":          parseInt64Attr(l.Features["Users"]),
					"issued_at":      millisString(parseMillis(l.Features["IssuedAt"])),
					"starts_at":      millisString(parseMillis(l.Features["StartsAt"])),
					"expires_at":     millisString(parseMillis(l.Features["ExpiresAt"])),
					"features":       stringMap(l.Features),
				}
			},
		},
		getFn: readLicense,
	}
}

// --- the server itself ---------------------------------------------------

// NewServerDataSource returns the mattermost_server data source.
func NewServerDataSource() datasource.DataSource {
	return &singletonDataSource[serverInfo]{
		name: "server",
		description: "What the server reports about itself: its version, its address, and whether " +
			"it is healthy.\n\nUseful for making a configuration conditional on the server " +
			"version, since Mattermost adds and removes settings between releases.",
		entity: entity[serverInfo]{
			label: "server",
			attrs: map[string]dschema.Attribute{
				"url":     computedString("Address the provider is configured to talk to."),
				"version": computedString("Version of Mattermost the server is running."),
				"status":  computedString("`OK` when the server reports itself healthy."),
				"search_backend": computedString(
					"Search backend in use: `database`, `elasticsearch` or `bleve`."),
			},
			idFn: func(s *serverInfo) types.String { return types.StringValue(s.URL) },
			mapFn: func(s *serverInfo) map[string]attrValue {
				return map[string]attrValue{
					"url":            types.StringValue(s.URL),
					"version":        optString(s.Version),
					"status":         optString(s.Status),
					"search_backend": optString(s.SearchBackend),
				}
			},
		},
		getFn: func(ctx context.Context, c *mmclient.Client) (*serverInfo, error) {
			status, resp, err := c.GetPingWithFullServerStatus(ctx)
			if err != nil {
				return nil, err
			}

			// The ping payload is an open-ended object, and the version is not
			// in it at all: it rides on the X-Version-Id response header,
			// which Client4 lifts onto the response for us.
			return &serverInfo{
				URL:           c.ServerURL(),
				Status:        pingString(status, "status"),
				SearchBackend: pingString(status, "ActiveSearchBackend"),
				Version:       resp.ServerVersion,
			}, nil
		},
	}
}

// pingString reads a string out of the server's open-ended ping payload.
func pingString(status map[string]any, key string) string {
	value, ok := status[key].(string)
	if !ok {
		return ""
	}

	return value
}

// serverInfo is what the server reports about itself.
type serverInfo struct {
	// URL is the address the provider talks to.
	URL string
	// Version is the Mattermost version reported in the response headers.
	Version string
	// Status is the ping status.
	Status string
	// SearchBackend names the search backend in use.
	SearchBackend string
}

// --- plugins -------------------------------------------------------------

// NewPluginsDataSource returns the mattermost_plugins data source.
func NewPluginsDataSource() datasource.DataSource {
	return &collectionDataSource[installedPlugin]{
		name:        "plugins",
		description: "Every plugin installed on the server, running or not.",
		itemsAttr:   "plugins",
		entity: entity[installedPlugin]{
			label: "plugin",
			attrs: map[string]dschema.Attribute{
				"name":        computedString("Name of the plugin, from its manifest."),
				"description": computedString("What the plugin does, from its manifest."),
				"version":     computedString("Version of the plugin, from its manifest."),
				"min_server_version": computedString(
					"Earliest Mattermost version the plugin supports."),
				"enabled": computedBool("Whether the server is running the plugin."),
			},
			idFn: func(p *installedPlugin) types.String {
				return types.StringValue(p.Manifest.Id)
			},
			mapFn: func(p *installedPlugin) map[string]attrValue {
				return map[string]attrValue{
					"name":               optString(p.Manifest.Name),
					"description":        optString(p.Manifest.Description),
					"version":            optString(p.Manifest.Version),
					"min_server_version": optString(p.Manifest.MinServerVersion),
					"enabled":            types.BoolValue(p.Enabled),
				}
			},
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, _ map[string]string,
		) ([]*installedPlugin, error) {
			plugins, _, err := c.GetPlugins(ctx)
			if err != nil {
				return nil, err
			}

			out := make([]*installedPlugin, 0,
				len(plugins.Active)+len(plugins.Inactive))

			for _, p := range plugins.Active {
				if p != nil {
					out = append(out, &installedPlugin{Manifest: p.Manifest, Enabled: true})
				}
			}
			for _, p := range plugins.Inactive {
				if p != nil {
					out = append(out, &installedPlugin{Manifest: p.Manifest, Enabled: false})
				}
			}

			return out, nil
		},
	}
}

// --- everyone in a team or channel ---------------------------------------

// NewTeamMembersDataSource returns the mattermost_team_members data source.
func NewTeamMembersDataSource() datasource.DataSource {
	return &collectionDataSource[model.TeamMember]{
		name:        "team_members",
		description: "Everyone in one team, and the roles they hold there.",
		itemsAttr:   "members",
		entity: entity[model.TeamMember]{
			label: "team membership",
			attrs: map[string]dschema.Attribute{
				"team_id":        computedString("ID of the team."),
				"user_id":        computedString("ID of the user."),
				"roles":          computedString("Space-separated roles the member holds."),
				"scheme_admin":   computedBool("Whether the member is a team administrator."),
				"scheme_user":    computedBool("Whether the member holds the team user role."),
				"scheme_guest":   computedBool("Whether the member is a guest."),
				"explicit_roles": computedString("Roles granted directly rather than by a scheme."),
			},
			idFn: func(m *model.TeamMember) types.String {
				return types.StringValue(m.TeamId + ":" + m.UserId)
			},
			mapFn: func(m *model.TeamMember) map[string]attrValue {
				return map[string]attrValue{
					"team_id":        types.StringValue(m.TeamId),
					"user_id":        types.StringValue(m.UserId),
					"roles":          roleString(m.Roles),
					"scheme_admin":   types.BoolValue(m.SchemeAdmin),
					"scheme_user":    types.BoolValue(m.SchemeUser),
					"scheme_guest":   types.BoolValue(m.SchemeGuest),
					"explicit_roles": optString(m.ExplicitRoles),
				}
			},
		},
		inputs: map[string]dschema.Attribute{
			"team_id": requiredString("ID of the team whose members to list."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.TeamMember, error) {
			return listAll(ctx,
				func(ctx context.Context, page, perPage int) ([]*model.TeamMember, error) {
					members, _, err := c.GetTeamMembers(ctx, inputs["team_id"], page, perPage, "")

					return members, err
				})
		},
	}
}

// NewChannelMembersDataSource returns the mattermost_channel_members data
// source.
func NewChannelMembersDataSource() datasource.DataSource {
	return &collectionDataSource[model.ChannelMember]{
		name:        "channel_members",
		description: "Everyone in one channel, and the roles they hold there.",
		itemsAttr:   "members",
		entity: entity[model.ChannelMember]{
			label: "channel membership",
			attrs: map[string]dschema.Attribute{
				"channel_id":     computedString("ID of the channel."),
				"user_id":        computedString("ID of the user."),
				"roles":          computedString("Space-separated roles the member holds."),
				"scheme_admin":   computedBool("Whether the member is a channel administrator."),
				"scheme_user":    computedBool("Whether the member holds the channel user role."),
				"scheme_guest":   computedBool("Whether the member is a guest."),
				"explicit_roles": computedString("Roles granted directly rather than by a scheme."),
				"notify_props":   computedStringMap("The member's notification settings."),
			},
			idFn: func(m *model.ChannelMember) types.String {
				return types.StringValue(m.ChannelId + ":" + m.UserId)
			},
			mapFn: func(m *model.ChannelMember) map[string]attrValue {
				return map[string]attrValue{
					"channel_id":     types.StringValue(m.ChannelId),
					"user_id":        types.StringValue(m.UserId),
					"roles":          roleString(m.Roles),
					"scheme_admin":   types.BoolValue(m.SchemeAdmin),
					"scheme_user":    types.BoolValue(m.SchemeUser),
					"scheme_guest":   types.BoolValue(m.SchemeGuest),
					"explicit_roles": optString(m.ExplicitRoles),
					"notify_props":   stringMap(m.NotifyProps),
				}
			},
		},
		inputs: map[string]dschema.Attribute{
			"channel_id": requiredString("ID of the channel whose members to list."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.ChannelMember, error) {
			return listAll(ctx,
				func(ctx context.Context, page, perPage int) ([]*model.ChannelMember, error) {
					members, _, err := c.GetChannelMembers(ctx,
						inputs["channel_id"], page, perPage, "")
					if err != nil {
						return nil, err
					}

					// The channel endpoint answers with values where the rest
					// of the API answers with pointers.
					out := make([]*model.ChannelMember, 0, len(members))
					for i := range members {
						out = append(out, &members[i])
					}

					return out, nil
				})
		},
	}
}

// --- one person's preferences --------------------------------------------

// NewPreferencesDataSource returns the mattermost_preferences data source.
func NewPreferencesDataSource() datasource.DataSource {
	return &collectionDataSource[model.Preference]{
		name: "preferences",
		description: "Every preference stored against one account.\n\n" +
			"Useful for finding out what a category and name actually look like before " +
			"declaring a `mattermost_preference`, since Mattermost documents very few of them.",
		itemsAttr: "preferences",
		entity: entity[model.Preference]{
			label: "preference",
			attrs: map[string]dschema.Attribute{
				"user_id":  computedString("ID of the account the preference belongs to."),
				"category": computedString("Category the preference is filed under."),
				"name":     computedString("Name of the preference within its category."),
				"value":    computedString("The value, which Mattermost stores as a string."),
			},
			idFn: func(p *model.Preference) types.String {
				return types.StringValue(p.UserId + ":" + p.Category + ":" + p.Name)
			},
			mapFn: func(p *model.Preference) map[string]attrValue {
				return map[string]attrValue{
					"user_id":  types.StringValue(p.UserId),
					"category": types.StringValue(p.Category),
					"name":     optString(p.Name),
					"value":    types.StringValue(p.Value),
				}
			},
		},
		inputs: map[string]dschema.Attribute{
			"user_id": requiredString("ID of the account whose preferences to list."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.Preference, error) {
			preferences, _, err := c.GetPreferences(ctx, inputs["user_id"])
			if err != nil {
				return nil, err
			}

			out := make([]*model.Preference, 0, len(preferences))
			for i := range preferences {
				out = append(out, &preferences[i])
			}

			return out, nil
		},
	}
}
