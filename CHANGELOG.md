# Changelog

## 0.1.0 (unreleased)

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
