---
page_title: "Inviting guests with a magic link"
subcategory: "Guides"
description: |-
  Invite people from outside your organisation into a team as guests, with a
  link that signs them in without a password, and manage their access from
  Terraform once they accept.
---

# Inviting guests with a magic link

A guest is an account that can see only the channels it is invited to. Guests
are invited by email; with a *magic link*, that email carries a link that signs
the person in outright, so they never choose a password or create an account
themselves.

This guide covers sending the invitation, and — the more interesting half —
managing the guest's access once they accept, given that Terraform sends the
invitation but does not control whether it is taken up.

## What the server needs

Four things, and the invitation fails on any one of them:

| Requirement | Where |
|---|---|
| A licence covering guest accounts | `data.mattermost_license.this.features["GuestAccounts"]` |
| `GuestAccountsSettings.Enable` | System Console → Guest Access |
| `GuestAccountsSettings.EnableGuestMagicLink` | Not in the console on every release; set it through `mattermost_config` |
| `ServiceSettings.EnableEmailInvitations` | System Console → Site Configuration → Users and Teams |

Working SMTP is a fifth: the magic link exists only inside the email, and
Mattermost will not show it to you anywhere else.

```hcl
resource "mattermost_config" "guests" {
  settings = jsonencode({
    ServiceSettings = {
      EnableEmailInvitations = true
    }
    GuestAccountsSettings = {
      Enable               = true
      EnableGuestMagicLink = true
    }
  })
}
```

## Sending the invitation

```hcl
resource "mattermost_team" "clients" {
  name         = "clients"
  display_name = "Clients"
}

resource "mattermost_channel" "acme" {
  team_id      = mattermost_team.clients.id
  name         = "acme"
  display_name = "Acme"
}

resource "mattermost_guest_invitation" "acme" {
  team_id     = mattermost_team.clients.id
  emails      = ["sam@acme.example", "kim@acme.example"]
  channel_ids = [mattermost_channel.acme.id]
  message     = "Here is the channel we will use for the migration."
  magic_link  = true

  depends_on = [mattermost_config.guests]
}
```

Name every channel the guest should see. A guest invited to a team and no
channels can sign in and will find nothing there: unlike a member, they cannot
browse the open channels and join one.

## What the resource does and does not do

Sending an invitation is an act, not a state, and the resource is honest about
the consequences:

- **Reading does nothing.** Mattermost has no endpoint that reports a pending
  invitation, so Terraform cannot tell you whether one was accepted, expired,
  or was revoked in the console.
- **Destroying does nothing.** The only way to cancel an invitation —
  `DELETE /teams/invites/email` — invalidates *every* outstanding invitation on
  the server, which is far too blunt a thing to do on a `terraform destroy`.
  The resource leaves state with a warning and the invitation stands until it
  expires, 48 hours after it was sent.
- **Every attribute forces replacement.** An invitation already sent cannot be
  edited, so a change means a new one.

To send the same invitation again — it expired, or the mail went astray — ask
for a replacement explicitly:

```console
$ terraform apply -replace 'mattermost_guest_invitation.acme'
```

## Managing access after they accept

Once a guest signs in they are an ordinary account, and the ordinary resources
apply: `mattermost_channel_member` adds them to a channel,
`mattermost_team_member` moves them between teams, and `mattermost_user`
deactivates them when the engagement ends.

The difficulty is that you do not know their user ID, and it does not exist at
all until they accept. Look them up by email and let the count fall to zero
while the invitation is outstanding, so a plan made the minute after you sent
it still works:

```hcl
data "mattermost_users" "invited" {
  team_id = mattermost_team.clients.id
}

locals {
  # The guests who have actually accepted, by email.
  accepted = {
    for user in data.mattermost_users.invited.users :
    user.email => user.id
    if contains(mattermost_guest_invitation.acme.delivered, user.email)
  }
}

resource "mattermost_channel" "acme_planning" {
  team_id      = mattermost_team.clients.id
  name         = "acme-planning"
  display_name = "Acme planning"
}

resource "mattermost_channel_member" "acme_extra" {
  for_each = local.accepted

  channel_id = mattermost_channel.acme_planning.id
  user_id    = each.value
}
```

The map is empty until somebody accepts, and fills in on the next apply. Note
that `delivered` lists the addresses the server took the invitation for — an
address it refused fails the apply outright rather than appearing there — so it
is the right thing to match against.

~> **This does not work on the apply that creates the team.** `for_each` needs
its keys at plan time, and Terraform cannot read `data.mattermost_users` before
the team it is asked about exists. On the first run it fails with *"the
`for_each` map includes keys derived from resource attributes that cannot be
determined until apply"*. Create the team and send the invitations first —
`terraform apply -target='mattermost_team.clients'`, or simply a first apply
before you add the membership block — and every apply after that plans
cleanly, whether or not anybody has accepted yet.

If you would rather manage a guest whether or not they came in through an
invitation, drop the `contains` and match on the domain instead:

```hcl
locals {
  acme_guests = {
    for user in data.mattermost_users.invited.users :
    user.email => user.id
    if endswith(user.email, "@acme.example") && user.guest
  }
}
```

## Inviting members rather than guests

`mattermost_team_invitation` is the same resource for ordinary members: no
guest licence, no magic link, and `channel_ids` optional, since a member who is
named no channels still joins the team and can find the open ones themselves.

```hcl
resource "mattermost_team_invitation" "engineering" {
  team_id = mattermost_team.staff.id
  emails  = ["new.hire@example.com"]
  message = "Welcome aboard."
}
```

## Creating a guest outright

If you have no need to involve the person — a service account, or a directory
you already trust — `mattermost_user` makes the account directly, with no email
and nothing to accept:

```hcl
resource "mattermost_user" "auditor" {
  username = "acme-auditor"
  email    = "audit@acme.example"
  password = var.auditor_password
  guest    = true
}
```

That is a different trade: you choose the password and must deliver it
yourself, but the account exists the moment Terraform says it does, and every
attribute of it is managed from then on.
