---
page_title: "Mattermost Provider"
description: |-
  Manage a Mattermost server with Terraform: teams and channels, users, bots and integrations, permission schemes, groups and the system configuration.
---

# Mattermost Provider

~> **This provider is 100% AI-generated.** Every line of it — the resources,
the tests, the documentation and this page — was written by Claude, not by a
human. It has been exercised against a live Mattermost server and the
acceptance suite covers every resource and data source with every option each
of them offers, but no human has reviewed the code line by line. Read it before
you trust it with a production server.

Manage a [Mattermost](https://mattermost.com) server as code: teams and
channels, users, bots and their access tokens, webhooks, slash commands and
OAuth applications, permission schemes and roles, groups, custom emoji, the
system configuration, and the licence itself.

The provider is built on
[`model.Client4`](https://pkg.go.dev/github.com/mattermost/mattermost/server/public/model#Client4),
Mattermost's own Go client, which is maintained alongside the server and covers
the whole of API v4.

## Getting a token

Enable personal access tokens in **System Console → Integrations → Integration
Management**, then create one under **Profile → Security → Personal Access
Tokens**. The token inherits its owner's permissions, so use a system
administrator's for anything that touches configuration.

## Example usage

```terraform
terraform {
  required_providers {
    mattermost = {
      source  = "slop-place/mattermost"
      version = "~> 0.1"
    }
  }
}

provider "mattermost" {
  url   = "https://mattermost.example.com"
  token = var.mattermost_token
}

# A team, a channel in it, and a bot that posts there.
resource "mattermost_team" "engineering" {
  name         = "engineering"
  display_name = "Engineering"
  description  = "Everything that ships"
  type         = "O"
}

resource "mattermost_channel" "incidents" {
  team_id      = mattermost_team.engineering.id
  name         = "incidents"
  display_name = "Incidents"
  type         = "P"
  purpose      = "Live incidents, and the people handling them"
  header       = "[Runbook](https://example.com/runbook)"
}

resource "mattermost_bot" "alertmanager" {
  username     = "alertmanager"
  display_name = "Alertmanager"
  description  = "Posts alerts from Prometheus"
}

resource "mattermost_team_member" "alertmanager" {
  team_id = mattermost_team.engineering.id
  user_id = mattermost_bot.alertmanager.id
}

resource "mattermost_channel_member" "alertmanager" {
  channel_id = mattermost_channel.incidents.id
  user_id    = mattermost_bot.alertmanager.id

  depends_on = [mattermost_team_member.alertmanager]
}

resource "mattermost_user_access_token" "alertmanager" {
  user_id     = mattermost_bot.alertmanager.id
  description = "Prometheus Alertmanager"
}

output "alertmanager_token" {
  value     = mattermost_user_access_token.alertmanager.token
  sensitive = true
}
```

## Authentication

Credentials may be given in the provider block or through the environment:

| Argument    | Environment variable    |
|-------------|-------------------------|
| `url`       | `MATTERMOST_URL`        |
| `token`     | `MATTERMOST_TOKEN`      |
| `username`  | `MATTERMOST_USERNAME`   |
| `password`  | `MATTERMOST_PASSWORD`   |
| `mfa_token` | `MATTERMOST_MFA_TOKEN`  |
| `insecure`  | `MATTERMOST_INSECURE`   |

The provider block wins where both are set. A token is preferred to a username
and password: the password login creates a session that counts against the
account's session limit, and Terraform does not log out afterwards.

## Licensed features

A good deal of Mattermost is gated by the server's licence, and several
resources here need one: `mattermost_scheme` and `mattermost_role`,
`mattermost_data_retention_policy`, `mattermost_remote_cluster` and
`mattermost_shared_channel_remote`, `mattermost_group_team` and
`mattermost_group_channel`, `mattermost_channel_moderation`, and
`mattermost_terms_of_service`.

Read the licence before declaring one, so an unlicensed server plans cleanly
rather than failing at apply:

```hcl
data "mattermost_license" "this" {}

resource "mattermost_scheme" "restricted" {
  count = data.mattermost_license.this.features["CustomPermissionsSchemes"] == "true" ? 1 : 0

  name         = "restricted"
  display_name = "Restricted"
  scope        = "team"
}
```

A licence is not always enough on its own: guest accounts, shared channels and
plugin uploads are each gated by a configuration setting as well, which
`mattermost_config` can read and — where the server permits it — set.

## Rate limiting

Mattermost rate-limits by default. The provider retries a throttled response
(HTTP 429) automatically, honouring `Retry-After`, and backs off exponentially
on transient 5xx errors. Raise or lower `max_retries` to suit; set it to `-1`
to disable retries entirely.

## What the API will not do

Some of Mattermost's behaviour is worth knowing before you write a plan around
it. These were all found by exercising the provider against a live server, and
are handled here rather than left to surprise you.

- **Destroying archives rather than erases.** Destroying a
  `mattermost_team` or `mattermost_channel` archives it; destroying a
  `mattermost_user` deactivates the account. Mattermost only erases these when
  `ServiceSettings.EnableAPITeamDeletion` and its siblings are on, which they
  are not by default. Terraform's state is emptied either way, but a
  subsequent apply that recreates a team of the same name will fail on the
  archived one.
- **A team's `email` and a user's `email_verified` cannot be set.** Both are
  accepted by the API and silently discarded, so both are computed here.
- **Settings maps are partial.** A user's `notify_props` and `timezone`, and a
  channel membership's `notify_props`, hold only the keys you name; Mattermost
  fills in the rest and those are left alone rather than reported as drift.
  The same is true of a post's `props`.
- **Custom groups are always mentionable.** Mattermost rejects a custom group
  with `allow_reference` false, so `mattermost_group.name` is required and
  `allow_reference` is computed.
- **Only directory groups can be linked to teams and channels.**
  `mattermost_group_team` and `mattermost_group_channel` need a group from
  `mattermost_ldap_group_link`, not a custom one.
- **Token expiry is not always stored.** Where it is not, the provider fails
  rather than leave a permanent token where a temporary one was asked for.
- **An invitation cannot be read back or cancelled.** Mattermost has no
  endpoint that reports a pending invitation, and the only way to revoke one
  invalidates every outstanding invitation on the server. So
  `mattermost_guest_invitation` and `mattermost_team_invitation` read as
  no-ops, warn on destroy, and replace on any change. See the
  [guests guide](guides/guests) for the whole picture, including how to manage
  a guest's access once they accept.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `insecure` (Boolean) Skip TLS certificate verification. Only for a development server with a self-signed certificate. May also be set with the `MATTERMOST_INSECURE` environment variable.
- `max_retries` (Number) How many times to retry a throttled (HTTP 429) or transient (HTTP 5xx) response. Defaults to `5`. Set to `-1` to disable retries.
- `mfa_token` (String, Sensitive) One-time MFA code, for a password login to an account with multi-factor authentication enabled. May also be set with the `MATTERMOST_MFA_TOKEN` environment variable.
- `password` (String, Sensitive) Password to log in with when no `token` is given. May also be set with the `MATTERMOST_PASSWORD` environment variable.
- `timeout_seconds` (Number) Per-request timeout in seconds. Defaults to `60`.
- `token` (String, Sensitive) Personal access token used to authenticate. Takes precedence over `username` and `password`. May also be set with the `MATTERMOST_TOKEN` environment variable.
- `url` (String) Base URL of the Mattermost server, for example `https://mattermost.example.com`. A bare host is assumed to be HTTPS, and a trailing `/api/v4` is accepted. May also be set with the `MATTERMOST_URL` environment variable.
- `user_agent` (String) Value sent in the `User-Agent` header. Defaults to `terraform-provider-mattermost`.
- `username` (String) Username or email to log in with when no `token` is given. May also be set with the `MATTERMOST_USERNAME` environment variable.
