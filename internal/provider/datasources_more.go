package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- permission schemes --------------------------------------------------

// NewSchemeDataSource returns the mattermost_scheme data source.
func NewSchemeDataSource() datasource.DataSource {
	return &lookupDataSource[model.Scheme]{
		name:        "scheme",
		description: "One permission scheme, looked up by its identifier.",
		entity:      schemeEntity(),
		selectors: []selector[model.Scheme]{
			{
				attr:        "id",
				description: "Identifier of the scheme.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.Scheme, error) {
					scheme, _, err := c.GetScheme(ctx, id)

					return scheme, err
				},
			},
		},
	}
}

// NewSchemesDataSource returns the mattermost_schemes data source.
func NewSchemesDataSource() datasource.DataSource {
	return &collectionDataSource[model.Scheme]{
		name: "schemes",
		description: "Permission schemes on the server, of one scope or of every scope.\n\n" +
			"Requires a licence with custom permission schemes.",
		itemsAttr: "schemes",
		entity:    schemeEntity(),
		inputs: map[string]dschema.Attribute{
			"scope": optionalString("Scope to list: `team`, `channel`, `playbook` or `run`. " +
				"Unset lists team and channel schemes together."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.Scheme, error) {
			scopes := []string{model.SchemeScopeTeam, model.SchemeScopeChannel}
			if scope := inputs["scope"]; scope != "" {
				scopes = []string{scope}
			}

			var all []*model.Scheme

			for _, scope := range scopes {
				found, err := listAll(ctx,
					func(ctx context.Context, page, perPage int) ([]*model.Scheme, error) {
						schemes, _, err := c.GetSchemes(ctx, scope, page, perPage)

						return schemes, err
					})
				if err != nil {
					return nil, err
				}
				all = append(all, found...)
			}

			return all, nil
		},
	}
}

// --- roles ---------------------------------------------------------------

// NewRoleDataSource returns the mattermost_role data source.
func NewRoleDataSource() datasource.DataSource {
	return &lookupDataSource[model.Role]{
		name: "role",
		description: "One role and the permissions it grants, looked up by its identifier or by " +
			"its name.\n\nUse it to read a built-in role's permissions before changing them with " +
			"`mattermost_role`, so that the new set can be built from the old one.",
		entity: roleEntity(),
		selectors: []selector[model.Role]{
			{
				attr:        "id",
				description: "Identifier of the role.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.Role, error) {
					role, _, err := c.GetRole(ctx, id)

					return role, err
				},
			},
			{
				attr:        "name",
				description: "Name of the role, for example `system_user` or `channel_admin`.",
				getFn: func(ctx context.Context, c *mmclient.Client, name string) (*model.Role, error) {
					role, _, err := c.GetRoleByName(ctx, name)

					return role, err
				},
			},
		},
	}
}

// NewRolesDataSource returns the mattermost_roles data source.
func NewRolesDataSource() datasource.DataSource {
	return &collectionDataSource[model.Role]{
		name:        "roles",
		description: "Every role on the server, built-in and scheme-managed alike.",
		itemsAttr:   "roles",
		entity:      roleEntity(),
		listFn: func(
			ctx context.Context, c *mmclient.Client, _ map[string]string,
		) ([]*model.Role, error) {
			roles, _, err := c.GetAllRoles(ctx)

			return roles, err
		},
	}
}

// --- groups --------------------------------------------------------------

// NewGroupDataSource returns the mattermost_group data source.
func NewGroupDataSource() datasource.DataSource {
	return &lookupDataSource[model.Group]{
		name:        "group",
		description: "One group, looked up by its identifier.",
		entity:      groupEntity(),
		selectors: []selector[model.Group]{
			{
				attr:        "id",
				description: "Identifier of the group.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.Group, error) {
					group, _, err := c.GetGroup(ctx, id, "")

					return group, err
				},
			},
		},
	}
}

// NewGroupsDataSource returns the mattermost_groups data source.
func NewGroupsDataSource() datasource.DataSource {
	return &collectionDataSource[model.Group]{
		name:        "groups",
		description: "Groups on the server, of one source or of every source.",
		itemsAttr:   "groups",
		entity:      groupEntity(),
		inputs: map[string]dschema.Attribute{
			"source": optionalString(
				"Source to list: `custom` or `ldap`. Unset lists both."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.Group, error) {
			opts := model.GroupSearchOpts{
				PageOpts:           &model.PageOpts{Page: 0, PerPage: perPage},
				IncludeMemberCount: true,
			}
			if source := inputs["source"]; source != "" {
				opts.Source = model.GroupSource(source)
			}

			groups, _, err := c.GetGroups(ctx, opts)

			return groups, err
		},
	}
}

// --- custom emoji --------------------------------------------------------

// NewEmojiDataSource returns the mattermost_emoji data source.
func NewEmojiDataSource() datasource.DataSource {
	return &lookupDataSource[model.Emoji]{
		name:        "emoji",
		description: "One custom emoji, looked up by its identifier or by its name.",
		entity:      emojiEntity(),
		selectors: []selector[model.Emoji]{
			{
				attr:        "id",
				description: "Identifier of the emoji.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.Emoji, error) {
					emoji, _, err := c.GetEmoji(ctx, id)

					return emoji, err
				},
			},
			{
				attr:        "name",
				description: "Name of the emoji, without colons.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, name string,
				) (*model.Emoji, error) {
					emoji, _, err := c.GetEmojiByName(ctx, name)

					return emoji, err
				},
			},
		},
	}
}

// NewEmojisDataSource returns the mattermost_emojis data source.
func NewEmojisDataSource() datasource.DataSource {
	return &collectionDataSource[model.Emoji]{
		name:        "emojis",
		description: "Every custom emoji on the server.",
		itemsAttr:   "emojis",
		entity:      emojiEntity(),
		listFn: func(
			ctx context.Context, c *mmclient.Client, _ map[string]string,
		) ([]*model.Emoji, error) {
			return listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Emoji, error) {
				emojis, _, err := c.GetEmojiList(ctx, page, perPage)

				return emojis, err
			})
		},
	}
}

// --- integrations --------------------------------------------------------

// NewIncomingWebhookDataSource returns the mattermost_incoming_webhook data
// source.
func NewIncomingWebhookDataSource() datasource.DataSource {
	return &lookupDataSource[model.IncomingWebhook]{
		name:        "incoming_webhook",
		description: "One incoming webhook, looked up by its identifier.",
		entity:      incomingWebhookEntity(),
		selectors: []selector[model.IncomingWebhook]{
			{
				attr:        "id",
				description: "Identifier of the webhook.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, id string,
				) (*model.IncomingWebhook, error) {
					hook, _, err := c.GetIncomingWebhook(ctx, id, "")

					return hook, err
				},
			},
		},
	}
}

// NewIncomingWebhooksDataSource returns the mattermost_incoming_webhooks data
// source.
func NewIncomingWebhooksDataSource() datasource.DataSource {
	return &collectionDataSource[model.IncomingWebhook]{
		name:        "incoming_webhooks",
		description: "Incoming webhooks on the server, or those of one team.",
		itemsAttr:   "incoming_webhooks",
		entity:      incomingWebhookEntity(),
		inputs: map[string]dschema.Attribute{
			"team_id": optionalString(
				"ID of a team to list the webhooks of. Unset lists every webhook on the server."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.IncomingWebhook, error) {
			return listAll(ctx,
				func(ctx context.Context, page, perPage int) ([]*model.IncomingWebhook, error) {
					if teamID := inputs["team_id"]; teamID != "" {
						hooks, _, err := c.GetIncomingWebhooksForTeam(ctx, teamID, page, perPage, "")

						return hooks, err
					}

					hooks, _, err := c.GetIncomingWebhooks(ctx, page, perPage, "")

					return hooks, err
				})
		},
	}
}

// NewOutgoingWebhookDataSource returns the mattermost_outgoing_webhook data
// source.
func NewOutgoingWebhookDataSource() datasource.DataSource {
	return &lookupDataSource[model.OutgoingWebhook]{
		name:        "outgoing_webhook",
		description: "One outgoing webhook, looked up by its identifier.",
		entity:      outgoingWebhookEntity(),
		selectors: []selector[model.OutgoingWebhook]{
			{
				attr:        "id",
				description: "Identifier of the webhook.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, id string,
				) (*model.OutgoingWebhook, error) {
					hook, _, err := c.GetOutgoingWebhook(ctx, id)

					return hook, err
				},
			},
		},
	}
}

// NewOutgoingWebhooksDataSource returns the mattermost_outgoing_webhooks data
// source.
func NewOutgoingWebhooksDataSource() datasource.DataSource {
	return &collectionDataSource[model.OutgoingWebhook]{
		name:        "outgoing_webhooks",
		description: "Outgoing webhooks on the server, or those of one team.",
		itemsAttr:   "outgoing_webhooks",
		entity:      outgoingWebhookEntity(),
		inputs: map[string]dschema.Attribute{
			"team_id": optionalString(
				"ID of a team to list the webhooks of. Unset lists every webhook on the server."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.OutgoingWebhook, error) {
			return listAll(ctx,
				func(ctx context.Context, page, perPage int) ([]*model.OutgoingWebhook, error) {
					if teamID := inputs["team_id"]; teamID != "" {
						hooks, _, err := c.GetOutgoingWebhooksForTeam(ctx, teamID, page, perPage, "")

						return hooks, err
					}

					hooks, _, err := c.GetOutgoingWebhooks(ctx, page, perPage, "")

					return hooks, err
				})
		},
	}
}

// NewCommandDataSource returns the mattermost_command data source.
func NewCommandDataSource() datasource.DataSource {
	return &lookupDataSource[model.Command]{
		name:        "command",
		description: "One slash command, looked up by its identifier.",
		entity:      commandEntity(),
		selectors: []selector[model.Command]{
			{
				attr:        "id",
				description: "Identifier of the command.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, id string,
				) (*model.Command, error) {
					cmd, _, err := c.GetCommandById(ctx, id)

					return cmd, err
				},
			},
		},
	}
}

// NewCommandsDataSource returns the mattermost_commands data source.
func NewCommandsDataSource() datasource.DataSource {
	return &collectionDataSource[model.Command]{
		name:        "commands",
		description: "The custom slash commands of one team.",
		itemsAttr:   "commands",
		entity:      commandEntity(),
		inputs: map[string]dschema.Attribute{
			"team_id": requiredString("ID of the team whose commands to list."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.Command, error) {
			commands, _, err := c.ListCommands(ctx, inputs["team_id"], true)

			return commands, err
		},
	}
}

// NewOAuthAppDataSource returns the mattermost_oauth_app data source.
func NewOAuthAppDataSource() datasource.DataSource {
	return &lookupDataSource[model.OAuthApp]{
		name:        "oauth_app",
		description: "One OAuth application, looked up by its identifier.",
		entity:      oauthAppEntity(),
		selectors: []selector[model.OAuthApp]{
			{
				attr:        "id",
				description: "Identifier of the application, which is also its OAuth client ID.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, id string,
				) (*model.OAuthApp, error) {
					app, _, err := c.GetOAuthApp(ctx, id)

					return app, err
				},
			},
		},
	}
}

// NewOAuthAppsDataSource returns the mattermost_oauth_apps data source.
func NewOAuthAppsDataSource() datasource.DataSource {
	return &collectionDataSource[model.OAuthApp]{
		name:        "oauth_apps",
		description: "Every OAuth application registered on the server.",
		itemsAttr:   "oauth_apps",
		entity:      oauthAppEntity(),
		listFn: func(
			ctx context.Context, c *mmclient.Client, _ map[string]string,
		) ([]*model.OAuthApp, error) {
			return listAll(ctx,
				func(ctx context.Context, page, perPage int) ([]*model.OAuthApp, error) {
					apps, _, err := c.GetOAuthApps(ctx, page, perPage)

					return apps, err
				})
		},
	}
}
