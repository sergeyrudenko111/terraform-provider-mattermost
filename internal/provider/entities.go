package provider

import (
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"
)

// This file holds one entity descriptor per Mattermost object. Each descriptor
// drives every data source for that object — the singular lookup, the plural
// listing, and the singleton where there is one — so they cannot present
// different attributes for the same thing.

func teamEntity() entity[model.Team] {
	return entity[model.Team]{
		label: "team",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"name":              computedString("URL slug of the team."),
			"display_name":      computedString("Name of the team as it is shown."),
			"description":       computedString("Description of the team."),
			"type":              computedString("`O` for an open team, `I` for invite-only."),
			"email":             computedString("Contact address for the team."),
			"company_name":      computedString("Company the team belongs to."),
			"allowed_domains":   computedString("Email domains whose users may join."),
			"allow_open_invite": computedBool("Whether the team may be joined without an invitation."),
			"group_constrained": computedBool("Whether membership is managed by linked groups."),
			"scheme_id":         computedString("ID of the permission scheme the team uses."),
			"invite_id": dschema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Token embedded in the team's invitation links. Anyone holding " +
					"it can join the team.",
			},
			"policy_id": computedString("ID of the data retention policy applied to the team."),
			"delete_at": computedString("When the team was archived (RFC 3339), or null."),
		}, timestampDataAttributes("team")),
		idFn: func(t *model.Team) types.String { return types.StringValue(t.Id) },
		mapFn: func(t *model.Team) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"name":              types.StringValue(t.Name),
				"display_name":      types.StringValue(t.DisplayName),
				"description":       optString(t.Description),
				"type":              types.StringValue(t.Type),
				"email":             optString(t.Email),
				"company_name":      optString(t.CompanyName),
				"allowed_domains":   optString(t.AllowedDomains),
				"allow_open_invite": types.BoolValue(t.AllowOpenInvite),
				"group_constrained": types.BoolValue(model.SafeDereference(t.GroupConstrained)),
				"scheme_id":         optString(model.SafeDereference(t.SchemeId)),
				"invite_id":         optString(t.InviteId),
				"policy_id":         optString(model.SafeDereference(t.PolicyID)),
				"delete_at":         millisString(t.DeleteAt),
			}, timestampValues(t.CreateAt, t.UpdateAt))
		},
	}
}

func channelEntity() entity[model.Channel] {
	return entity[model.Channel]{
		label: "channel",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"team_id":           computedString("ID of the team the channel belongs to."),
			"name":              computedString("URL slug of the channel."),
			"display_name":      computedString("Name of the channel as it is shown."),
			"type":              computedString("`O` public, `P` private, `D` direct, `G` group."),
			"header":            computedString("Text shown in the channel's header bar."),
			"purpose":           computedString("Short description of what the channel is for."),
			"group_constrained": computedBool("Whether membership is managed by linked groups."),
			"scheme_id":         computedString("ID of the permission scheme the channel uses."),
			"creator_id":        computedString("ID of the user who created the channel."),
			"policy_id":         computedString("ID of the data retention policy applied."),
			"shared":            computedBool("Whether the channel is shared with another deployment."),
			"total_msg_count":   computedInt64("Number of messages posted in the channel."),
			"last_post_at":      computedString("When the most recent message was posted (RFC 3339)."),
			"delete_at":         computedString("When the channel was archived (RFC 3339), or null."),
		}, timestampDataAttributes("channel")),
		idFn: func(c *model.Channel) types.String { return types.StringValue(c.Id) },
		mapFn: func(c *model.Channel) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"team_id":           optString(c.TeamId),
				"name":              types.StringValue(c.Name),
				"display_name":      types.StringValue(c.DisplayName),
				"type":              types.StringValue(string(c.Type)),
				"header":            optString(c.Header),
				"purpose":           optString(c.Purpose),
				"group_constrained": types.BoolValue(model.SafeDereference(c.GroupConstrained)),
				"scheme_id":         optString(model.SafeDereference(c.SchemeId)),
				"creator_id":        optString(c.CreatorId),
				"policy_id":         optString(model.SafeDereference(c.PolicyID)),
				"shared":            types.BoolValue(model.SafeDereference(c.Shared)),
				"total_msg_count":   types.Int64Value(c.TotalMsgCount),
				"last_post_at":      millisString(c.LastPostAt),
				"delete_at":         millisString(c.DeleteAt),
			}, timestampValues(c.CreateAt, c.UpdateAt))
		},
	}
}

func userEntity() entity[model.User] {
	return entity[model.User]{
		label: "user",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"username":       computedString("Username of the account."),
			"email":          computedString("Email address of the account."),
			"first_name":     computedString("Given name."),
			"last_name":      computedString("Family name."),
			"nickname":       computedString("Nickname shown alongside the username."),
			"position":       computedString("Job title shown on the profile."),
			"locale":         computedString("Interface language, as a locale code."),
			"roles":          computedString("Space-separated system roles."),
			"auth_service":   computedString("Single sign-on provider, or null for email sign-in."),
			"auth_data":      computedString("Identifier of the account at the sign-on provider."),
			"active":         computedBool("Whether the account is active."),
			"email_verified": computedBool("Whether the email address has been verified."),
			"guest":          computedBool("Whether the account is a guest."),
			"mfa_active":     computedBool("Whether multi-factor authentication is set up."),
			"is_bot":         computedBool("Whether the account belongs to a bot."),
			"last_login":     computedString("When the person last signed in (RFC 3339)."),
			"props":          computedStringMap("Arbitrary string properties on the account."),
			"notify_props":   computedStringMap("Notification settings, as the server holds them."),
			"timezone":       computedStringMap("Timezone settings."),
			"delete_at":      computedString("When the account was deactivated (RFC 3339), or null."),
		}, timestampDataAttributes("account")),
		idFn: func(u *model.User) types.String { return types.StringValue(u.Id) },
		mapFn: func(u *model.User) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"username":       types.StringValue(u.Username),
				"email":          optString(u.Email),
				"first_name":     optString(u.FirstName),
				"last_name":      optString(u.LastName),
				"nickname":       optString(u.Nickname),
				"position":       optString(u.Position),
				"locale":         optString(u.Locale),
				"roles":          roleString(u.Roles),
				"auth_service":   optString(u.AuthService),
				"auth_data":      optString(model.SafeDereference(u.AuthData)),
				"active":         types.BoolValue(u.DeleteAt == 0),
				"email_verified": types.BoolValue(u.EmailVerified),
				"guest":          types.BoolValue(hasRole(u.Roles, model.SystemGuestRoleId)),
				"mfa_active":     types.BoolValue(u.MfaActive),
				"is_bot":         types.BoolValue(u.IsBot),
				"last_login":     millisString(u.LastLogin),
				"props":          stringMap(u.Props),
				"notify_props":   stringMap(u.NotifyProps),
				"timezone":       stringMap(u.Timezone),
				"delete_at":      millisString(u.DeleteAt),
			}, timestampValues(u.CreateAt, u.UpdateAt))
		},
	}
}

func botEntity() entity[model.Bot] {
	return entity[model.Bot]{
		label: "bot",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"username":     computedString("Username of the bot."),
			"display_name": computedString("Name of the bot as it is shown."),
			"description":  computedString("What the bot is for."),
			"owner_id":     computedString("ID of the user or application that owns the bot."),
			"enabled":      computedBool("Whether the bot is enabled."),
		}, timestampDataAttributes("bot")),
		idFn: func(b *model.Bot) types.String { return types.StringValue(b.UserId) },
		mapFn: func(b *model.Bot) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"username":     types.StringValue(b.Username),
				"display_name": optString(b.DisplayName),
				"description":  optString(b.Description),
				"owner_id":     optString(b.OwnerId),
				"enabled":      types.BoolValue(b.DeleteAt == 0),
			}, timestampValues(b.CreateAt, b.UpdateAt))
		},
	}
}

func schemeEntity() entity[model.Scheme] {
	return entity[model.Scheme]{
		label: "permission scheme",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"name":         computedString("Short name of the scheme."),
			"display_name": computedString("Name of the scheme as it is shown."),
			"description":  computedString("What the scheme is for."),
			"scope": computedString(
				"What the scheme governs: `team`, `channel`, `playbook` or `run`."),
			"default_team_admin_role":      computedString("Role the scheme uses for team administrators."),
			"default_team_user_role":       computedString("Role the scheme uses for team members."),
			"default_team_guest_role":      computedString("Role the scheme uses for guests in a team."),
			"default_channel_admin_role":   computedString("Role the scheme uses for channel administrators."),
			"default_channel_user_role":    computedString("Role the scheme uses for channel members."),
			"default_channel_guest_role":   computedString("Role the scheme uses for guests in a channel."),
			"default_playbook_admin_role":  computedString("Role the scheme uses for playbook administrators."),
			"default_playbook_member_role": computedString("Role the scheme uses for playbook members."),
			"default_run_admin_role":       computedString("Role the scheme uses for run administrators."),
			"default_run_member_role":      computedString("Role the scheme uses for run members."),
			"delete_at":                    computedString("When the scheme was deleted (RFC 3339), or null."),
		}, timestampDataAttributes("scheme")),
		idFn: func(s *model.Scheme) types.String { return types.StringValue(s.Id) },
		mapFn: func(s *model.Scheme) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"name":                         types.StringValue(s.Name),
				"display_name":                 types.StringValue(s.DisplayName),
				"description":                  optString(s.Description),
				"scope":                        types.StringValue(s.Scope),
				"default_team_admin_role":      optString(s.DefaultTeamAdminRole),
				"default_team_user_role":       optString(s.DefaultTeamUserRole),
				"default_team_guest_role":      optString(s.DefaultTeamGuestRole),
				"default_channel_admin_role":   optString(s.DefaultChannelAdminRole),
				"default_channel_user_role":    optString(s.DefaultChannelUserRole),
				"default_channel_guest_role":   optString(s.DefaultChannelGuestRole),
				"default_playbook_admin_role":  optString(s.DefaultPlaybookAdminRole),
				"default_playbook_member_role": optString(s.DefaultPlaybookMemberRole),
				"default_run_admin_role":       optString(s.DefaultRunAdminRole),
				"default_run_member_role":      optString(s.DefaultRunMemberRole),
				"delete_at":                    millisString(s.DeleteAt),
			}, timestampValues(s.CreateAt, s.UpdateAt))
		},
	}
}

func roleEntity() entity[model.Role] {
	return entity[model.Role]{
		label: "role",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"name":           computedString("Name of the role."),
			"display_name":   computedString("Name of the role as it is shown."),
			"description":    computedString("What the role is for."),
			"permissions":    computedStringSet("Permissions the role grants."),
			"scheme_managed": computedBool("Whether the role belongs to a permission scheme."),
			"built_in":       computedBool("Whether Mattermost defines the role itself."),
			"scheme_id":      computedString("ID of the scheme the role belongs to, when it belongs to one."),
		}, timestampDataAttributes("role")),
		idFn: func(r *model.Role) types.String { return types.StringValue(r.Id) },
		mapFn: func(r *model.Role) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"name":           types.StringValue(r.Name),
				"display_name":   optString(r.DisplayName),
				"description":    optString(r.Description),
				"permissions":    stringSet(sortedStrings(r.Permissions)),
				"scheme_managed": types.BoolValue(r.SchemeManaged),
				"built_in":       types.BoolValue(r.BuiltIn),
				"scheme_id":      optString(model.SafeDereference(r.SchemeId)),
			}, timestampValues(r.CreateAt, r.UpdateAt))
		},
	}
}

func groupEntity() entity[model.Group] {
	return entity[model.Group]{
		label: "group",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"name":            computedString("Handle the group is mentioned by."),
			"display_name":    computedString("Name of the group as it is shown."),
			"description":     computedString("What the group is for."),
			"source":          computedString("Where the group comes from: `custom` or `ldap`."),
			"allow_reference": computedBool("Whether the group can be mentioned by its handle."),
			"remote_id":       computedString("Identifier of the group at its source directory."),
			"member_count":    computedInt64("How many people are in the group."),
			"has_syncables":   computedBool("Whether the group is linked to a team or channel."),
			"delete_at":       computedString("When the group was deleted (RFC 3339), or null."),
		}, timestampDataAttributes("group")),
		idFn: func(g *model.Group) types.String { return types.StringValue(g.Id) },
		mapFn: func(g *model.Group) map[string]attrValue {
			memberCount := types.Int64Null()
			if g.MemberCount != nil {
				memberCount = types.Int64Value(int64(*g.MemberCount))
			}

			return mergeValues(map[string]attrValue{
				"name":            optString(model.SafeDereference(g.Name)),
				"display_name":    types.StringValue(g.DisplayName),
				"description":     optString(g.Description),
				"source":          types.StringValue(string(g.Source)),
				"allow_reference": types.BoolValue(g.AllowReference),
				"remote_id":       optString(model.SafeDereference(g.RemoteId)),
				"member_count":    memberCount,
				"has_syncables":   types.BoolValue(g.HasSyncables),
				"delete_at":       millisString(g.DeleteAt),
			}, timestampValues(g.CreateAt, g.UpdateAt))
		},
	}
}

func emojiEntity() entity[model.Emoji] {
	return entity[model.Emoji]{
		label: "custom emoji",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"name":       computedString("Name of the emoji, without colons."),
			"creator_id": computedString("ID of the user who uploaded it."),
		}, timestampDataAttributes("emoji")),
		idFn: func(e *model.Emoji) types.String { return types.StringValue(e.Id) },
		mapFn: func(e *model.Emoji) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"name":       types.StringValue(e.Name),
				"creator_id": optString(e.CreatorId),
			}, timestampValues(e.CreateAt, e.UpdateAt))
		},
	}
}

func incomingWebhookEntity() entity[model.IncomingWebhook] {
	return entity[model.IncomingWebhook]{
		label: "incoming webhook",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"channel_id":     computedString("ID of the channel the webhook posts into."),
			"team_id":        computedString("ID of the team the webhook belongs to."),
			"display_name":   computedString("Name of the webhook."),
			"description":    computedString("What the webhook is for."),
			"username":       computedString("Username the webhook posts as."),
			"icon_url":       computedString("Profile picture the webhook posts with."),
			"channel_locked": computedBool("Whether the webhook may only post into its channel."),
			"user_id":        computedString("ID of the user the webhook posts as."),
		}, timestampDataAttributes("webhook")),
		idFn: func(h *model.IncomingWebhook) types.String { return types.StringValue(h.Id) },
		mapFn: func(h *model.IncomingWebhook) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"channel_id":     types.StringValue(h.ChannelId),
				"team_id":        optString(h.TeamId),
				"display_name":   optString(h.DisplayName),
				"description":    optString(h.Description),
				"username":       optString(h.Username),
				"icon_url":       optString(h.IconURL),
				"channel_locked": types.BoolValue(h.ChannelLocked),
				"user_id":        optString(h.UserId),
			}, timestampValues(h.CreateAt, h.UpdateAt))
		},
	}
}

func outgoingWebhookEntity() entity[model.OutgoingWebhook] {
	return entity[model.OutgoingWebhook]{
		label: "outgoing webhook",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"team_id":       computedString("ID of the team the webhook belongs to."),
			"channel_id":    computedString("ID of the channel the webhook watches."),
			"display_name":  computedString("Name of the webhook."),
			"description":   computedString("What the webhook is for."),
			"trigger_words": computedStringSet("Words that make the webhook fire."),
			"trigger_when":  computedInt64("0 to fire on a prefix, 1 on an exact match."),
			"callback_urls": computedStringSet("Addresses Mattermost posts to."),
			"content_type":  computedString("How the payload is encoded."),
			"username":      computedString("Username the webhook's replies are posted as."),
			"icon_url":      computedString("Profile picture the webhook's replies are posted with."),
			"creator_id":    computedString("ID of the user who created the webhook."),
		}, timestampDataAttributes("webhook")),
		idFn: func(h *model.OutgoingWebhook) types.String { return types.StringValue(h.Id) },
		mapFn: func(h *model.OutgoingWebhook) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"team_id":       types.StringValue(h.TeamId),
				"channel_id":    optString(h.ChannelId),
				"display_name":  optString(h.DisplayName),
				"description":   optString(h.Description),
				"trigger_words": stringSet(sortedStrings(h.TriggerWords)),
				"trigger_when":  types.Int64Value(int64(h.TriggerWhen)),
				"callback_urls": stringSet(sortedStrings(h.CallbackURLs)),
				"content_type":  optString(h.ContentType),
				"username":      optString(h.Username),
				"icon_url":      optString(h.IconURL),
				"creator_id":    optString(h.CreatorId),
			}, timestampValues(h.CreateAt, h.UpdateAt))
		},
	}
}

func commandEntity() entity[model.Command] {
	return entity[model.Command]{
		label: "slash command",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"team_id":            computedString("ID of the team the command belongs to."),
			"trigger":            computedString("Word that invokes the command."),
			"url":                computedString("Address Mattermost sends the command to."),
			"method":             computedString("HTTP method used: `P` or `G`."),
			"display_name":       computedString("Name of the command."),
			"description":        computedString("What the command does."),
			"username":           computedString("Username the response is posted as."),
			"icon_url":           computedString("Profile picture the response is posted with."),
			"auto_complete":      computedBool("Whether the command appears in autocomplete."),
			"auto_complete_desc": computedString("Description shown in autocomplete."),
			"auto_complete_hint": computedString("Argument hint shown in autocomplete."),
			"creator_id":         computedString("ID of the user who created the command."),
			"plugin_id":          computedString("ID of the plugin that registered the command."),
		}, timestampDataAttributes("command")),
		idFn: func(cmd *model.Command) types.String { return types.StringValue(cmd.Id) },
		mapFn: func(cmd *model.Command) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"team_id":            types.StringValue(cmd.TeamId),
				"trigger":            types.StringValue(cmd.Trigger),
				"url":                types.StringValue(cmd.URL),
				"method":             types.StringValue(cmd.Method),
				"display_name":       optString(cmd.DisplayName),
				"description":        optString(cmd.Description),
				"username":           optString(cmd.Username),
				"icon_url":           optString(cmd.IconURL),
				"auto_complete":      types.BoolValue(cmd.AutoComplete),
				"auto_complete_desc": optString(cmd.AutoCompleteDesc),
				"auto_complete_hint": optString(cmd.AutoCompleteHint),
				"creator_id":         optString(cmd.CreatorId),
				"plugin_id":          optString(cmd.PluginId),
			}, timestampValues(cmd.CreateAt, cmd.UpdateAt))
		},
	}
}

func oauthAppEntity() entity[model.OAuthApp] {
	return entity[model.OAuthApp]{
		label: "OAuth application",
		attrs: mergeAttrs(map[string]dschema.Attribute{
			"name":          computedString("Name of the application."),
			"description":   computedString("What the application does."),
			"callback_urls": computedStringSet("Addresses Mattermost redirects back to."),
			"homepage":      computedString("Address of the application's home page."),
			"icon_url":      computedString("Icon shown on the authorisation page."),
			"is_trusted":    computedBool("Whether the authorisation page is skipped."),
			"creator_id":    computedString("ID of the user who registered the application."),
		}, timestampDataAttributes("application")),
		idFn: func(a *model.OAuthApp) types.String { return types.StringValue(a.Id) },
		mapFn: func(a *model.OAuthApp) map[string]attrValue {
			return mergeValues(map[string]attrValue{
				"name":          types.StringValue(a.Name),
				"description":   optString(a.Description),
				"callback_urls": stringSet(sortedStrings(a.CallbackUrls)),
				"homepage":      optString(a.Homepage),
				"icon_url":      optString(a.IconURL),
				"is_trusted":    types.BoolValue(a.IsTrusted),
				"creator_id":    optString(a.CreatorId),
			}, timestampValues(a.CreateAt, a.UpdateAt))
		},
	}
}
