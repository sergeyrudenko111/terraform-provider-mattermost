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
