# API surface

`endpoints.txt` and `endpoints.json` are the whole of the documented Mattermost
API v4, scraped from the OpenAPI sources in
[mattermost/mattermost](https://github.com/mattermost/mattermost/tree/master/api/v4/source)
with `scrape.py`. There are 600 operations in it.

`coverage.py` checks that provider development has not quietly left part of the
API behind. It reads three things and reconciles them:

1. the endpoint inventory above;
2. `model.Client4`, the official Go client the provider is built on, which is
   maintained alongside the server and covers the API by construction;
3. `classification.json`, which says what each endpoint means to Terraform.

Every endpoint has to fall into one of the classes in `classification.json`, and
an endpoint that falls into none fails the build. That is the point: a new
Mattermost release that adds endpoints makes the check fail until somebody has
looked at them and said, in writing, what they are.

## The classes

| Class | Meaning |
|---|---|
| `resource` | Managed by a Terraform resource. |
| `datasource` | Read by a Terraform data source. |
| `internal` | Used by the provider to do its work, but not surfaced: a lookup behind a data source's selector, a read-back after a write. |
| `not-configuration` | A real endpoint that is not configuration and has no place in a Terraform plan: sending a message, marking a channel read, running a search, uploading a file for a post. |
| `client-only` | Reachable through the embedded `model.Client4` for anyone importing the provider's client, but not surfaced as a resource or data source. |

The last two are where the honesty lives. `not-configuration` is a judgement,
and each entry carries the reason it was judged that way.
