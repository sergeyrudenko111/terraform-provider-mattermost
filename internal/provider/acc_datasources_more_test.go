package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	for _, name := range []string{
		"mattermost_role", "mattermost_roles",
		"mattermost_group", "mattermost_groups",
		"mattermost_emoji", "mattermost_emojis",
		"mattermost_incoming_webhook", "mattermost_incoming_webhooks",
		"mattermost_outgoing_webhook", "mattermost_outgoing_webhooks",
		"mattermost_command", "mattermost_commands",
		"mattermost_oauth_app", "mattermost_oauth_apps",
		"mattermost_config", "mattermost_license", "mattermost_server",
		"mattermost_plugins",
		"mattermost_team_members", "mattermost_channel_members",
		"mattermost_preferences",
	} {
		registerAccDataConfig(name, testAccDataMore)
	}

	registerAccDataConfigLicensed("CustomPermissionsSchemes",
		"mattermost_scheme", testAccDataSchemes)
	registerAccDataConfigLicensed("CustomPermissionsSchemes",
		"mattermost_schemes", testAccDataSchemes)
}

// testAccDataMore builds one of everything the remaining data sources read,
// then reads each of them back.
const testAccDataMore = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Data source host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Data source host channel"
}

resource "mattermost_group" "host" {
  display_name = "Data source host group"
  name         = "%[3]s"
}

resource "mattermost_emoji" "host" {
  name         = "%[4]s"
  image_base64 = "%[5]s"
}

resource "mattermost_incoming_webhook" "host" {
  channel_id   = mattermost_channel.host.id
  display_name = "%[3]s incoming"
}

resource "mattermost_outgoing_webhook" "host" {
  team_id       = mattermost_team.host.id
  display_name  = "%[3]s outgoing"
  callback_urls = ["https://example.com/hook"]
  trigger_words = ["%[3]s"]
}

resource "mattermost_command" "host" {
  team_id = mattermost_team.host.id
  trigger = "%[3]s"
  url     = "https://example.com/command"
}

resource "mattermost_oauth_app" "host" {
  name          = "%[3]s"
  homepage      = "https://example.com"
  callback_urls = ["https://example.com/callback"]
}

data "mattermost_role" "by_name" {
  name = "system_user"
}

data "mattermost_role" "by_id" {
  id = data.mattermost_role.by_name.id
}

data "mattermost_roles" "all" {}

data "mattermost_group" "one" {
  id = mattermost_group.host.id
}

data "mattermost_groups" "all" {
  source     = "custom"
  depends_on = [mattermost_group.host]
}

data "mattermost_emoji" "by_id" {
  id = mattermost_emoji.host.id
}

data "mattermost_emoji" "by_name" {
  name = mattermost_emoji.host.name
}

data "mattermost_emojis" "all" {
  depends_on = [mattermost_emoji.host]
}

data "mattermost_incoming_webhook" "one" {
  id = mattermost_incoming_webhook.host.id
}

data "mattermost_incoming_webhooks" "all" {
  depends_on = [mattermost_incoming_webhook.host]
}

data "mattermost_incoming_webhooks" "in_team" {
  team_id    = mattermost_team.host.id
  depends_on = [mattermost_incoming_webhook.host]
}

data "mattermost_outgoing_webhook" "one" {
  id = mattermost_outgoing_webhook.host.id
}

data "mattermost_outgoing_webhooks" "all" {
  depends_on = [mattermost_outgoing_webhook.host]
}

data "mattermost_outgoing_webhooks" "in_team" {
  team_id    = mattermost_team.host.id
  depends_on = [mattermost_outgoing_webhook.host]
}

data "mattermost_command" "one" {
  id = mattermost_command.host.id
}

data "mattermost_commands" "in_team" {
  team_id    = mattermost_team.host.id
  depends_on = [mattermost_command.host]
}

data "mattermost_oauth_app" "one" {
  id = mattermost_oauth_app.host.id
}

data "mattermost_oauth_apps" "all" {
  depends_on = [mattermost_oauth_app.host]
}

data "mattermost_config" "this" {}

data "mattermost_license" "this" {}

data "mattermost_server" "this" {}

data "mattermost_plugins" "all" {}

data "mattermost_team_members" "in_team" {
  team_id    = mattermost_team.host.id
  depends_on = [mattermost_team.host]
}

data "mattermost_channel_members" "in_channel" {
  channel_id = mattermost_channel.host.id
  depends_on = [mattermost_channel.host]
}

data "mattermost_me" "current" {}

data "mattermost_preferences" "mine" {
  user_id = data.mattermost_me.current.id
}
`

// testAccDataSchemes covers the scheme data sources, which need a licence.
const testAccDataSchemes = `
resource "mattermost_scheme" "host" {
  name         = "%[1]s"
  display_name = "Data source host scheme"
  scope        = "team"
}

data "mattermost_scheme" "one" {
  id = mattermost_scheme.host.id
}

data "mattermost_schemes" "team" {
  scope      = "team"
  depends_on = [mattermost_scheme.host]
}
`

// TestAccMoreDataSources reads every remaining data source against objects the
// same configuration creates.
func TestAccMoreDataSources(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableCustomEmoji")

	team := accName(t, "t")
	channel := accName(t, "c")
	name := accName(t, "n")
	emoji := "tfacc_more_" + accRunID

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccDataMore, team, channel, name, emoji, fixturePNG),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A built-in role, by name and by identifier.
					resource.TestCheckResourceAttr("data.mattermost_role.by_name",
						"name", "system_user"),
					resource.TestCheckResourceAttr("data.mattermost_role.by_name",
						"built_in", "true"),
					resource.TestCheckResourceAttrPair("data.mattermost_role.by_id", "name",
						"data.mattermost_role.by_name", "name"),
					checkListNonEmpty("data.mattermost_roles.all", "roles"),

					resource.TestCheckResourceAttr("data.mattermost_group.one", "name", name),
					resource.TestCheckResourceAttr("data.mattermost_group.one",
						"allow_reference", "true"),
					checkListContains("data.mattermost_groups.all", "groups", "name", name),

					resource.TestCheckResourceAttrPair("data.mattermost_emoji.by_id", "id",
						"data.mattermost_emoji.by_name", "id"),
					checkListContains("data.mattermost_emojis.all", "emojis", "name", emoji),

					resource.TestCheckResourceAttr("data.mattermost_incoming_webhook.one",
						"display_name", name+" incoming"),
					checkListContains("data.mattermost_incoming_webhooks.all",
						"incoming_webhooks", "display_name", name+" incoming"),
					checkListContains("data.mattermost_incoming_webhooks.in_team",
						"incoming_webhooks", "display_name", name+" incoming"),

					resource.TestCheckResourceAttr("data.mattermost_outgoing_webhook.one",
						"display_name", name+" outgoing"),
					checkListContains("data.mattermost_outgoing_webhooks.all",
						"outgoing_webhooks", "display_name", name+" outgoing"),
					checkListContains("data.mattermost_outgoing_webhooks.in_team",
						"outgoing_webhooks", "display_name", name+" outgoing"),

					resource.TestCheckResourceAttr("data.mattermost_command.one",
						"trigger", name),
					checkListContains("data.mattermost_commands.in_team",
						"commands", "trigger", name),

					resource.TestCheckResourceAttr("data.mattermost_oauth_app.one", "name", name),
					checkListContains("data.mattermost_oauth_apps.all", "oauth_apps", "name", name),

					// The whole configuration, and the licence that gates it.
					resource.TestCheckResourceAttrSet("data.mattermost_config.this", "settings"),
					resource.TestCheckResourceAttrSet("data.mattermost_license.this", "is_licensed"),
					resource.TestCheckResourceAttrSet("data.mattermost_license.this",
						"features.IsLicensed"),

					resource.TestCheckResourceAttrSet("data.mattermost_server.this", "version"),
					resource.TestCheckResourceAttr("data.mattermost_server.this", "status", "OK"),
					resource.TestCheckResourceAttrSet("data.mattermost_server.this",
						"search_backend"),

					checkListNonEmpty("data.mattermost_plugins.all", "plugins"),
					checkListNonEmpty("data.mattermost_team_members.in_team", "members"),
					checkListNonEmpty("data.mattermost_channel_members.in_channel", "members"),
					checkListNonEmpty("data.mattermost_preferences.mine", "preferences"),
				),
			},
		},
	})
}

// TestAccSchemeDataSources reads the scheme data sources on a licensed server.
func TestAccSchemeDataSources(t *testing.T) {
	requires(t, "CustomPermissionsSchemes")

	name := accName(t, "s")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccDataSchemes, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.mattermost_scheme.one", "scope", "team"),
					resource.TestCheckResourceAttrSet("data.mattermost_scheme.one",
						"default_team_user_role"),
					checkListContains("data.mattermost_schemes.team", "schemes", "name", name),
				),
			},
		},
	})
}
