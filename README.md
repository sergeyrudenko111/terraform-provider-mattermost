# Terraform Provider for Mattermost

> [!IMPORTANT]
> **This provider is 100% AI-generated.** Every line of it — the resources, the
> tests, the documentation and this README — was written by Claude, not by a
> human. It has been exercised against a live Mattermost 11.8 server, and the
> acceptance suite covers every resource and data source with every option each
> of them offers, but no human has reviewed the code line by line. Read it
> before you trust it with a production server.

Manage a [Mattermost](https://mattermost.com) server as code: teams and
channels, users, bots and their access tokens, webhooks, slash commands and
OAuth applications, permission schemes and roles, groups, custom emoji, the
system configuration, and the licence itself.

**41 resources**, **32 data sources**, and every one of the **600 operations**
in the documented [Mattermost API v4](https://developers.mattermost.com/api-documentation/)
accounted for — see [API coverage](#api-coverage) below for what that means.

## Usage

```hcl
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

resource "mattermost_team" "engineering" {
  name         = "engineering"
  display_name = "Engineering"
  type         = "O"
}

resource "mattermost_channel" "incidents" {
  team_id      = mattermost_team.engineering.id
  name         = "incidents"
  display_name = "Incidents"
  type         = "P"
  purpose      = "Live incidents, and the people handling them"
}

resource "mattermost_bot" "alertmanager" {
  username     = "alertmanager"
  display_name = "Alertmanager"
}

resource "mattermost_user_access_token" "alertmanager" {
  user_id     = mattermost_bot.alertmanager.id
  description = "Prometheus Alertmanager"
}
```

Credentials can come from the environment instead of the provider block:

| Argument    | Environment variable   |
|-------------|------------------------|
| `url`       | `MATTERMOST_URL`       |
| `token`     | `MATTERMOST_TOKEN`     |
| `username`  | `MATTERMOST_USERNAME`  |
| `password`  | `MATTERMOST_PASSWORD`  |
| `mfa_token` | `MATTERMOST_MFA_TOKEN` |
| `insecure`  | `MATTERMOST_INSECURE`  |

Enable personal access tokens in **System Console → Integrations → Integration
Management**, then create one under **Profile → Security → Personal Access
Tokens**. The token inherits its owner's permissions, so use a system
administrator's for anything that touches configuration.

Full reference documentation lives in [`docs/`](docs/) and on the Terraform
Registry.

## The system configuration

Mattermost's configuration has several hundred settings across four dozen
sections, and a resource with an attribute for each would be unusable and would
fall behind every release. `mattermost_config` takes the settings you want to
manage as a JSON object shaped like the configuration itself, and manages
exactly those:

```hcl
resource "mattermost_config" "this" {
  settings = jsonencode({
    TeamSettings = {
      SiteName         = "Acme"
      MaxUsersPerTeam  = 200
      EnableOpenServer = false
    }
    ServiceSettings = {
      EnableCustomEmoji      = true
      EnableIncomingWebhooks = true
    }
  })
}
```

Everything the object does not name is left alone and is not reported as drift.
Destroying the resource puts the managed settings back to what they held when
Terraform first took them over. A setting the server does not have — a typo, or
one removed in a later release — is reported rather than silently ignored,
which is what Mattermost itself does with it.

## Where Mattermost's API differs from its documentation

These were found by exercising the provider against a live server, and are
handled by the provider rather than left to trip you up. The acceptance suite
pins every one of them, so a change on the server's side shows up as a test
failure rather than as drift in somebody's state file.

| Behaviour | Handling |
|---|---|
| `POST /teams` and `PUT /teams/{id}` both accept an `email` and both silently ignore it: a team's contact address is always the creating user's. | `mattermost_team.email` is computed. |
| `POST /users/{id}/email/verify/member` answers `200` and does not set `email_verified`; `PUT /users/{id}` echoes the field back without storing it. | `mattermost_user.email_verified` is computed. |
| `POST /users/{id}/tokens` accepts `expires_at`, answers `201`, and issues a token that never expires unless the server has token expiry enabled. | The provider compares what came back with what was asked for and fails, rather than leave a permanent token where a temporary one was wanted. |
| `PUT /hooks/outgoing/{id}` and `PUT /commands/{id}` store the `token` from the request body verbatim, so omitting it rotates a secret nobody asked to change. | The provider reads the current object first and carries its token into the update. |
| `POST /emoji` answers `403` when `creator_id` is absent rather than defaulting it to the caller. | The provider fills it in from the authenticated account. |
| A custom group must be referenceable: both create and patch reject `allow_reference: false`. | `mattermost_group.name` is required and `allow_reference` is computed. |
| `POST /groups/{id}/teams/{id}/link` refuses a custom group: only a directory-synchronised group can be linked. | Documented, and the tests require a server with LDAP synchronisation running. |
| A custom profile attribute's name must be a legal CEL identifier, which nothing in its documentation says. | Validated at plan time, with the reason in the message. |
| `POST /jobs/{id}/cancel` answers `500` for a job that has already finished. | The provider reads the job's status before cancelling. |
| `PUT /config/patch` answers `403` for the settings Mattermost refuses to change through the API at all. | The server's own message names the setting and the reason, and it is passed through unchanged. |
| Deleting archives rather than erases, unless `ServiceSettings.EnableAPITeamDeletion` and its siblings are on. | Documented per resource; the acceptance sweep erases where the server permits it and archives where it does not. |
| `POST /teams/{id}/invite-guests/email` answers `501` unless `ServiceSettings.EnableEmailInvitations` is on — a switch that says nothing about guests, checked before the licence. | Documented on both invitation resources and in the guests guide. |
| The magic link is a `guest_magic_link=true` query parameter that `Client4.InviteGuestsToTeamGracefully` does not pass, so calling the method sends an ordinary signup link instead. | The provider builds that request itself, and a test asserts the parameter is on the wire. |
| With `graceful=true` the invitation endpoints answer `200` whatever happened and bury per-address failures in the body. | The provider fails the apply naming every address the server refused. |
| Nothing reads a pending invitation back, and the only cancel there is invalidates every outstanding invitation on the server. | The invitation resources read as no-ops and warn on destroy; every attribute forces replacement, so `-replace` re-sends. |
| An account may send twenty invitation emails an hour; past that the server answers `413` with a message whose template placeholders were never filled in — *"reset after `<no value>` seconds"*. | The provider recognises the identifier and explains the limit instead. |
| `GET /oauth/outgoing_connections/{id}` answers `500` — with an error about *listing* — for a connection that does not exist, where everything else answers `404`. | The provider recognises that identifier as "gone", so a connection deleted elsewhere is dropped from state rather than failing the plan. |
| `GET /remotecluster/{id}/sharedchannelremotes` omits invitations the other deployment has not confirmed unless asked, so a fresh invitation reads as already absent. | The provider asks for unconfirmed invitations, which is what a new one is. |
| `POST /remotecluster` requires `default_team_id`, which is not documented as required. | `mattermost_remote_cluster.default_team_id` is required. |

The full list, with the exact error identifiers, is in
[`internal/apispec/FINDINGS.md`](internal/apispec/FINDINGS.md).

## API coverage

The provider is built on
[`model.Client4`](https://pkg.go.dev/github.com/mattermost/mattermost/server/public/model#Client4),
Mattermost's own Go client, which is maintained alongside the server and covers
API v4 by construction — all 783 of its methods are available on the embedded
client.

What the provider itself does with that surface is written down rather than
claimed. `internal/apispec/classification.json` gives every one of the 600
documented operations one of five classes, and `make coverage-api` fails the
build if any operation is unclassified, if a class is given without a reason,
or if the resources it names are not the ones the provider offers:

| Class | Operations | |
|---|---:|---|
| `resource` | 159 | managed by a Terraform resource |
| `datasource` | 24 | read by a Terraform data source |
| `internal` | 2 | used by the provider without being surfaced |
| `not-configuration` | 175 | not configuration, and not a fit for a Terraform plan — sending a message, marking a channel read, running a search, Cloud billing |
| `client-only` | 240 | reachable through the embedded client, not surfaced as a resource |

A Mattermost release that adds endpoints makes the check fail until somebody has
looked at them and said, in writing, what they are.

## Testing

Unit tests run against an in-process stand-in server and need no credentials:

```sh
make test      # 88% statement coverage, no server required
make cover     # with a coverage report
```

They drive every resource and every data source through the framework's own
lifecycle, which covers the licence-gated paths — permission schemes, data
retention, connected deployments — that a server without the right licence
cannot exercise.

Acceptance tests create and destroy real objects, against a real server. The
server comes from Docker, so there is nothing to arrange and nothing of anyone's
to break:

```sh
make testacc-docker    # start a Mattermost, run the suite, tear it down
```

or, to keep the server between runs:

```sh
make up                # starts Mattermost and writes .env
make testacc
make down              # throws the server and its data away
```

`test/docker-compose.yml` switches on the settings the suite needs, which is
not merely convenient: `PluginSettings.EnableUploads` cannot be enabled through
the API at all — Mattermost refuses it as a security matter — so the plugin
resource can only be exercised against a server started with it on. The same
goes for permanent deletion, which lets the suite erase what it made rather
than archive it.

The stack also runs a mail catcher, because one thing the provider does cannot
be checked any other way: a guest's magic link exists only inside the
invitation email, and the API's answer says nothing about it. The suite reads
the mail and asserts the link is there, rather than trusting a `200`.

To run against a server of your own instead, fill in `.env` by hand from
`.env.example` and use `make testacc`. The suite skips whatever that server
cannot do and says which requirement was missing.

Two gates keep the acceptance suite honest about what it covers:

- **Every option is exercised.** Each test registers the configurations it
  applies; a gate reads every attribute those configurations set, compares it
  against the schema, and fails with the names of anything the suite never
  writes. An attribute that genuinely cannot be exercised carries a recorded
  exemption saying why, and a second gate fails if an exemption stops being
  needed.
- **Every registered configuration is applied.** Registering a configuration is
  what makes the first gate pass, so without this a resource could be given full
  marks by a template no test ever runs. A run that finishes without applying
  one it registered fails.

Both run under `make test`, so a gap is reported on a laptop rather than only by
whoever next runs the full suite.

### Cleaning up

Every acceptance run sweeps up after itself, whatever the outcome: a failed run
is exactly the one that leaves objects behind. The sweep removes everything
named `tfacc-*`, including leftovers from runs that were interrupted, erasing
where the server permits permanent deletion and archiving where it does not.

One limit is worth knowing before it surprises you: Mattermost allows an
account twenty invitation emails an hour, counted in the server's memory. The
invitation tests spend six of that per run, so running the suite repeatedly
against the same container will eventually fail them; `make down && make up`
starts a fresh server and clears it.

To tidy up after a run that was killed outright:

```sh
make clean-sandbox
```

## Licensed features

Several resources need a licence: `mattermost_scheme` and `mattermost_role`,
`mattermost_data_retention_policy`, `mattermost_remote_cluster` and
`mattermost_shared_channel_remote`, `mattermost_group_team` and
`mattermost_group_channel`, `mattermost_channel_moderation`, and
`mattermost_terms_of_service`.

Read the licence with the `mattermost_license` data source before declaring one,
so that an unlicensed server plans cleanly rather than failing at apply. A
licence is not always enough on its own: guest accounts, shared channels and
plugin uploads are each gated by a configuration setting as well.

The acceptance suite skips what the server it is pointed at cannot do, and says
which requirement was missing rather than failing.

## Development

```sh
make tools    # install golangci-lint, tfplugindocs, goimports
make check    # fmt, vet, lint, test
make docs     # regenerate docs/ from the schemas and examples
```

`make lint` runs golangci-lint with every linter it ships enabled. The handful
that are off are listed in `.golangci.yml`, each with the reason it cannot hold
here.

## Licence

Mozilla Public License 2.0. See [LICENSE](LICENSE).
