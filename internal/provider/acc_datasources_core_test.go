package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccDataConfig("mattermost_me", testAccDataCore)
	registerAccDataConfig("mattermost_team", testAccDataCore)
	registerAccDataConfig("mattermost_teams", testAccDataCore)
	registerAccDataConfig("mattermost_channel", testAccDataCore)
	registerAccDataConfig("mattermost_channels", testAccDataCore)
	registerAccDataConfig("mattermost_user", testAccDataCore)
	registerAccDataConfig("mattermost_users", testAccDataCore)
	registerAccDataConfig("mattermost_bot", testAccDataCore)
	registerAccDataConfig("mattermost_bots", testAccDataCore)
}

// testAccDataCore builds one of everything the core data sources read, then
// reads each of them back by every selector they offer.
const testAccDataCore = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Data source host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Data source host channel"
}

resource "mattermost_user" "host" {
  username = "%[3]s"
  email    = "%[4]s"
  password = "%[5]s"
}

resource "mattermost_bot" "host" {
  username = "%[6]s"
}

data "mattermost_me" "current" {}


data "mattermost_team" "by_id" {
  id = mattermost_team.host.id
}

data "mattermost_team" "by_name" {
  name = mattermost_team.host.name
}

data "mattermost_teams" "all" {
  depends_on = [mattermost_team.host]
}

data "mattermost_channel" "by_id" {
  id = mattermost_channel.host.id
}

data "mattermost_channel" "by_name" {
  team_id = mattermost_team.host.id
  name    = mattermost_channel.host.name
}

data "mattermost_channels" "all" {
  depends_on = [mattermost_channel.host]
}

data "mattermost_channels" "in_team" {
  team_id    = mattermost_team.host.id
  depends_on = [mattermost_channel.host]
}

data "mattermost_user" "by_id" {
  id = mattermost_user.host.id
}

data "mattermost_user" "by_username" {
  username = mattermost_user.host.username
}

data "mattermost_user" "by_email" {
  email = mattermost_user.host.email
}

data "mattermost_users" "all" {
  depends_on = [mattermost_user.host]
}

data "mattermost_users" "in_team" {
  team_id    = mattermost_team.host.id
  depends_on = [mattermost_team.host]
}

data "mattermost_bot" "by_id" {
  id = mattermost_bot.host.id
}

data "mattermost_bots" "all" {
  depends_on = [mattermost_bot.host]
}
`

// TestAccCoreDataSources reads every core data source by every selector, and
// checks that a lookup by one selector agrees with a lookup by another.
func TestAccCoreDataSources(t *testing.T) {
	team := accName(t, "t")
	channel := accName(t, "c")
	username := accName(t, "u")
	email := accEmail(t, "u")
	password := accPassword()
	bot := accName(t, "b")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccDataCore, team, channel, username, email, password, bot),
				Check: resource.ComposeAggregateTestCheckFunc(
					// The authenticated account.
					resource.TestCheckResourceAttrSet("data.mattermost_me.current", "id"),
					resource.TestCheckResourceAttrSet("data.mattermost_me.current", "username"),

					// A lookup by slug must find the same team as one by ID.
					resource.TestCheckResourceAttrPair(
						"data.mattermost_team.by_id", "id",
						"data.mattermost_team.by_name", "id"),
					resource.TestCheckResourceAttr("data.mattermost_team.by_id", "name", team),
					resource.TestCheckResourceAttr("data.mattermost_team.by_id", "type", "O"),
					resource.TestCheckResourceAttrSet("data.mattermost_team.by_id", "invite_id"),

					resource.TestCheckResourceAttrPair(
						"data.mattermost_channel.by_id", "id",
						"data.mattermost_channel.by_name", "id"),
					resource.TestCheckResourceAttr("data.mattermost_channel.by_id", "name", channel),
					// The counters the resource deliberately leaves out are
					// here, where they are read fresh.
					resource.TestCheckResourceAttrSet(
						"data.mattermost_channel.by_id", "total_msg_count"),

					// All three user selectors must agree.
					resource.TestCheckResourceAttrPair(
						"data.mattermost_user.by_id", "id",
						"data.mattermost_user.by_username", "id"),
					resource.TestCheckResourceAttrPair(
						"data.mattermost_user.by_id", "id",
						"data.mattermost_user.by_email", "id"),
					resource.TestCheckResourceAttr(
						"data.mattermost_user.by_id", "username", username),
					resource.TestCheckResourceAttr("data.mattermost_user.by_id", "active", "true"),
					resource.TestCheckResourceAttr("data.mattermost_user.by_id", "is_bot", "false"),

					resource.TestCheckResourceAttrPair(
						"data.mattermost_bot.by_id", "id", "mattermost_bot.host", "id"),
					resource.TestCheckResourceAttr("data.mattermost_bot.by_id", "username", bot),

					// The listings must be non-empty and contain the fixtures.
					checkListContains("data.mattermost_teams.all", "teams", "name", team),
					checkListContains("data.mattermost_channels.all", "channels", "name", channel),
					checkListContains("data.mattermost_channels.in_team", "channels", "name", channel),
					checkListContains("data.mattermost_users.all", "users", "username", username),
					// The fixture user is not on the team, so the team
					// listing is checked for being non-empty rather than for
					// holding them: it holds whoever created the team.
					checkListNonEmpty("data.mattermost_users.in_team", "users"),
					checkListContains("data.mattermost_bots.all", "bots", "username", bot),
				),
			},
		},
	})
}
