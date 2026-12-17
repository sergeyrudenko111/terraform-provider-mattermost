# Changelog

## Unreleased

### Added

`mattermost_incoming_webhook.user_id` is now optional: a session with
`manage_others_incoming_webhooks` (stock on `system_admin`) can create a
webhook owned by another user — typically a bot, so a hook posts as the
integration rather than the operator who ran the apply. Omitting it keeps the
previous behaviour and the field remains computed. Changing it after creation
is a replace, since Mattermost treats the owner as immutable.

## 0.1.1 (2026-09-03)

### Fixed

An optional string configured as the empty string came back as null once
applied, which Terraform refuses with "provider produced inconsistent result
after apply" — `description = ""` on a `mattermost_team` was enough, and every
optional string on every resource was affected. Mattermost writes an unset
string as `""` rather than omitting it, so the provider could not tell an empty
value from an absent one and reported both as null; it now keeps the empty
string where that is what was configured. An imported resource still reports an
empty string as absent, having no configured value to compare against.

## 0.1.0 (2026-09-01)

First release.

### Resources

Teams and channels: `mattermost_team`, `mattermost_channel`,
`mattermost_team_member`, `mattermost_channel_member`,
`mattermost_channel_bookmark`, `mattermost_channel_moderation`,
`mattermost_sidebar_category`, `mattermost_team_icon`.

People: `mattermost_user`, `mattermost_bot`, `mattermost_user_access_token`,
`mattermost_user_profile_image`, `mattermost_custom_profile_attribute`,
`mattermost_preference`.

Integrations: `mattermost_incoming_webhook`, `mattermost_outgoing_webhook`,
`mattermost_command`, `mattermost_oauth_app`,
`mattermost_outgoing_oauth_connection`, `mattermost_plugin`.

Permissions and groups: `mattermost_scheme`, `mattermost_role`,
`mattermost_group`, `mattermost_group_member`, `mattermost_group_team`,
`mattermost_group_channel`, `mattermost_ldap_group_link`.

Content: `mattermost_post`, `mattermost_scheduled_post`,
`mattermost_reaction`, `mattermost_emoji`.

The server: `mattermost_config`, `mattermost_license`,
`mattermost_terms_of_service`, `mattermost_brand_image`, `mattermost_job`,
`mattermost_data_retention_policy`, `mattermost_remote_cluster`,
`mattermost_shared_channel_remote`.

### Data sources

`mattermost_me`, `mattermost_server`, `mattermost_config`,
`mattermost_license`, `mattermost_plugins`, and singular and plural readers
for teams, channels, users, bots, schemes, roles, groups, emoji, incoming and
outgoing webhooks, slash commands and OAuth applications, plus
`mattermost_team_members`, `mattermost_channel_members` and
`mattermost_preferences`.
