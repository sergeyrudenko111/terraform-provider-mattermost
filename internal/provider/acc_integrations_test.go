package provider

import (
	"context"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccConfig("mattermost_bot", testAccBotMinimal, testAccBotMaximal)
	registerAccConfig("mattermost_user_access_token",
		testAccBotMaximal, testAccTokenDisabled, testAccTokenExpiring)
	registerAccConfig("mattermost_incoming_webhook",
		testAccHooksMinimal, testAccHooksMaximal)
	registerAccConfig("mattermost_outgoing_webhook",
		testAccHooksMinimal, testAccHooksMaximal)
	registerAccConfig("mattermost_command",
		testAccCommandMinimal, testAccCommandMaximal)
	registerAccConfig("mattermost_oauth_app",
		testAccOAuthAppMinimal, testAccOAuthAppMaximal)
	registerAccConfigLicensed(
		"OutgoingOAuthConnections,config:ServiceSettings.EnableOutgoingOAuthConnections",
		"mattermost_outgoing_oauth_connection",
		testAccOutgoingOAuthClientCredentials, testAccOutgoingOAuthPassword)
}

// --- bots and tokens -----------------------------------------------------

const testAccBotMinimal = `
resource "mattermost_bot" "test" {
  username = "%[1]s"
}
`

// testAccBotMaximal also covers the access token, since a bot is the account
// a token is most often issued for.
const testAccBotMaximal = `
data "mattermost_me" "current" {}

resource "mattermost_bot" "test" {
  username     = "%[1]s"
  display_name = "Acceptance Bot"
  description  = "Exercised by the acceptance suite."
  owner_id     = data.mattermost_me.current.id
  enabled      = true
}

resource "mattermost_user_access_token" "test" {
  user_id     = mattermost_bot.test.id
  description = "Issued by the acceptance suite"
  is_active   = true
}
`

const testAccTokenDisabled = `
resource "mattermost_bot" "test" {
  username = "%[1]s"
}

resource "mattermost_user_access_token" "test" {
  user_id     = mattermost_bot.test.id
  description = "Issued by the acceptance suite"
  is_active   = false
}
`

// TestAccBotAndToken covers a bot through every option, and the personal
// access token issued against it.
func TestAccBotAndToken(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableUserAccessTokens")

	username := accName(t, "bot")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkBotDestroyed(t), checkTokenDestroyed(t)),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccBotMinimal, username),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_bot.test", "username", username),
					resource.TestCheckResourceAttr("mattermost_bot.test", "enabled", "true"),
					resource.TestCheckResourceAttrSet("mattermost_bot.test", "owner_id"),
					resource.TestCheckResourceAttrSet("mattermost_bot.test", "create_at"),
					resource.TestCheckNoResourceAttr("mattermost_bot.test", "description"),
				),
			},
			{
				Config: accConfig(testAccBotMaximal, username),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_bot.test", "display_name",
						"Acceptance Bot"),
					resource.TestCheckResourceAttr("mattermost_bot.test", "description",
						"Exercised by the acceptance suite."),
					resource.TestCheckResourceAttrPair("mattermost_bot.test", "owner_id",
						"data.mattermost_me.current", "id"),
					resource.TestCheckResourceAttr("mattermost_user_access_token.test", "is_active",
						"true"),
					// The token itself is returned once, at creation.
					resource.TestCheckResourceAttrSet("mattermost_user_access_token.test", "token"),
				),
			},
			{
				ResourceName:      "mattermost_bot.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "mattermost_user_access_token.test",
				ImportState:       true,
				ImportStateVerify: true,
				// Mattermost returns a token's value only when it is issued,
				// so an imported one cannot carry it.
				ImportStateVerifyIgnore: []string{"token"},
			},
			{
				// Disabling the token in place, and the bot with it.
				Config: accConfig(testAccTokenDisabled, username),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_user_access_token.test", "is_active",
						"false"),
				),
			},
		},
	})
}

// testAccTokenExpiring asks for a token that expires. Not every server stores
// an expiry, so the test that applies this one decides at run time whether to
// expect a token or the provider's refusal to leave a permanent one behind.
const testAccTokenExpiring = `
resource "mattermost_bot" "test" {
  username = "%[1]s"
}

resource "mattermost_user_access_token" "test" {
  user_id     = mattermost_bot.test.id
  description = "Issued by the acceptance suite"
  expires_at  = "2030-01-01T00:00:00Z"
}
`

// TestAccUserAccessTokenExpiry covers the expires_at attribute on a server
// that stores it, and the provider's refusal on one that does not.
//
// Mattermost accepts an expiry it has no intention of storing and answers 200,
// so a provider that trusted the request would leave a permanent token where a
// temporary one was asked for. Which behaviour to expect is settled by asking
// the server first.
func TestAccUserAccessTokenExpiry(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableUserAccessTokens")

	username := accName(t, "bot")
	config := accConfig(testAccTokenExpiring, username)

	step := resource.TestStep{
		Config: config,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("mattermost_user_access_token.test", "expires_at",
				"2030-01-01T00:00:00Z"),
		),
	}

	if !serverStoresTokenExpiry(t) {
		step = resource.TestStep{
			Config:      config,
			ExpectError: regexp.MustCompile(`does not store token expiry`),
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkBotDestroyed(t), checkTokenDestroyed(t)),
		Steps: []resource.TestStep{step},
	})
}

// --- webhooks ------------------------------------------------------------

const testAccHookFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Webhook host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Webhook host channel"
}
`

const testAccHooksMinimal = testAccHookFixtures + `
resource "mattermost_incoming_webhook" "test" {
  channel_id = mattermost_channel.host.id
}

resource "mattermost_outgoing_webhook" "test" {
  team_id       = mattermost_team.host.id
  callback_urls = ["https://example.com/hook"]
  trigger_words = ["%[3]s"]
}
`

const testAccHooksMaximal = testAccHookFixtures + `
data "mattermost_me" "current" {}

resource "mattermost_incoming_webhook" "test" {
  channel_id     = mattermost_channel.host.id
  user_id        = data.mattermost_me.current.id
  display_name   = "Acceptance incoming hook"
  description    = "Exercised by the acceptance suite."
  username       = "acc-hook"
  icon_url       = "https://example.com/icon.png"
  channel_locked = true
}

resource "mattermost_outgoing_webhook" "test" {
  team_id       = mattermost_team.host.id
  channel_id    = mattermost_channel.host.id
  display_name  = "Acceptance outgoing hook"
  description   = "Exercised by the acceptance suite."
  trigger_words = ["%[3]s", "%[3]s-two"]
  trigger_when  = 1
  callback_urls = ["https://example.com/hook", "https://example.com/hook-two"]
  content_type  = "application/json"
  username      = "acc-hook"
  icon_url      = "https://example.com/icon.png"
}
`

// TestAccWebhooks covers both webhook kinds through every option.
func TestAccWebhooks(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableIncomingWebhooks")
	requires(t, "config:ServiceSettings.EnableOutgoingWebhooks")

	team := accName(t, "t")
	channel := accName(t, "c")
	trigger := accName(t, "trig")
	hookToken := newAttrRecorder("mattermost_outgoing_webhook.test", "token")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkIncomingHookDestroyed(t), checkOutgoingHookDestroyed(t)),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccHooksMinimal, team, channel, trigger),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("mattermost_incoming_webhook.test", "url"),
					resource.TestCheckResourceAttrSet("mattermost_incoming_webhook.test", "team_id"),
					resource.TestCheckResourceAttrSet("mattermost_incoming_webhook.test", "user_id"),
					resource.TestCheckResourceAttr("mattermost_incoming_webhook.test",
						"channel_locked", "false"),
					resource.TestCheckResourceAttrSet("mattermost_outgoing_webhook.test", "token"),
					resource.TestCheckResourceAttrSet("mattermost_outgoing_webhook.test", "creator_id"),
					resource.TestCheckResourceAttr("mattermost_outgoing_webhook.test",
						"trigger_when", "0"),
					hookToken.record(),
				),
			},
			{
				Config: accConfig(testAccHooksMaximal, team, channel, trigger),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("mattermost_incoming_webhook.test",
						"user_id", "data.mattermost_me.current", "id"),
					resource.TestCheckResourceAttr("mattermost_incoming_webhook.test",
						"display_name", "Acceptance incoming hook"),
					resource.TestCheckResourceAttr("mattermost_incoming_webhook.test",
						"username", "acc-hook"),
					resource.TestCheckResourceAttr("mattermost_incoming_webhook.test",
						"icon_url", "https://example.com/icon.png"),
					resource.TestCheckResourceAttr("mattermost_incoming_webhook.test",
						"channel_locked", "true"),
					resource.TestCheckResourceAttr("mattermost_outgoing_webhook.test",
						"trigger_when", "1"),
					resource.TestCheckResourceAttr("mattermost_outgoing_webhook.test",
						"content_type", "application/json"),
					resource.TestCheckResourceAttr("mattermost_outgoing_webhook.test",
						"callback_urls.#", "2"),
					resource.TestCheckResourceAttr("mattermost_outgoing_webhook.test",
						"trigger_words.#", "2"),
					// The update endpoint takes a whole webhook and stores the
					// token from the body, so an update that did not ask to
					// rotate the secret must not rotate it.
					hookToken.checkUnchanged(),
				),
			},
			{
				ResourceName:      "mattermost_incoming_webhook.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "mattermost_outgoing_webhook.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// testAccIncomingHookOwnedByBot exercises the user_id override: a hook whose
// owner is a bot the caller created, which Mattermost allows a session with
// manage_others_incoming_webhooks to set. The bot is added to the team and
// channel first because the server refuses a hook whose owner cannot read its
// channel (server/channels/app/webhook.go: user_membership check).
const testAccIncomingHookOwnedByBot = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Webhook host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Webhook host channel"
}

resource "mattermost_bot" "owner" {
  username = "%[3]s"
}

resource "mattermost_team_member" "owner" {
  team_id = mattermost_team.host.id
  user_id = mattermost_bot.owner.id
}

resource "mattermost_channel_member" "owner" {
  channel_id = mattermost_channel.host.id
  user_id    = mattermost_bot.owner.id

  depends_on = [mattermost_team_member.owner]
}

resource "mattermost_incoming_webhook" "test" {
  channel_id = mattermost_channel.host.id
  user_id    = mattermost_bot.owner.id

  depends_on = [mattermost_channel_member.owner]
}
`

// TestAccIncomingWebhookOwnedByBot covers the user_id attribute: a system
// admin session mints a webhook owned by a bot, posts through that webhook,
// and expects it to persist that owner — not silently rewrite it to the
// caller. Changing user_id afterwards must recreate the webhook.
func TestAccIncomingWebhookOwnedByBot(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableIncomingWebhooks")

	team := accName(t, "t")
	channel := accName(t, "c")
	botA := accName(t, "bota")
	botB := accName(t, "botb")

	// A second bot, to prove that changing user_id recreates the webhook.
	configReplaced := `
resource "mattermost_team" "host" {
  name         = "` + team + `"
  display_name = "Webhook host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "` + channel + `"
  display_name = "Webhook host channel"
}

resource "mattermost_bot" "owner" {
  username = "` + botB + `"
}

resource "mattermost_team_member" "owner" {
  team_id = mattermost_team.host.id
  user_id = mattermost_bot.owner.id
}

resource "mattermost_channel_member" "owner" {
  channel_id = mattermost_channel.host.id
  user_id    = mattermost_bot.owner.id

  depends_on = [mattermost_team_member.owner]
}

resource "mattermost_incoming_webhook" "test" {
  channel_id = mattermost_channel.host.id
  user_id    = mattermost_bot.owner.id

  depends_on = [mattermost_channel_member.owner]
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkIncomingHookDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccIncomingHookOwnedByBot, team, channel, botA),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("mattermost_incoming_webhook.test",
						"user_id", "mattermost_bot.owner", "id"),
				),
			},
			{
				ResourceName:      "mattermost_incoming_webhook.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Changing user_id is a replace: the new webhook belongs to
				// the new bot.
				Config: configReplaced,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("mattermost_incoming_webhook.test",
						"user_id", "mattermost_bot.owner", "id"),
				),
			},
		},
	})
}

// --- slash commands ------------------------------------------------------

const testAccCommandMinimal = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Command host team"
}

resource "mattermost_command" "test" {
  team_id = mattermost_team.host.id
  trigger = "%[2]s"
  url     = "https://example.com/command"
}
`

const testAccCommandMaximal = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Command host team"
}

resource "mattermost_command" "test" {
  team_id            = mattermost_team.host.id
  trigger            = "%[2]s"
  url                = "https://example.com/command"
  method             = "G"
  display_name       = "Acceptance command"
  description        = "Exercised by the acceptance suite."
  username           = "acc-command"
  icon_url           = "https://example.com/icon.png"
  auto_complete      = true
  auto_complete_desc = "Does the thing"
  auto_complete_hint = "[argument]"
}
`

// TestAccCommand covers a slash command through every option.
func TestAccCommand(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableCommands")

	team := accName(t, "t")
	trigger := accName(t, "cmd")
	commandToken := newAttrRecorder("mattermost_command.test", "token")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkCommandDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccCommandMinimal, team, trigger),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_command.test", "trigger", trigger),
					resource.TestCheckResourceAttr("mattermost_command.test", "method", "P"),
					resource.TestCheckResourceAttr("mattermost_command.test", "auto_complete", "false"),
					resource.TestCheckResourceAttrSet("mattermost_command.test", "token"),
					resource.TestCheckResourceAttrSet("mattermost_command.test", "creator_id"),
					commandToken.record(),
				),
			},
			{
				Config: accConfig(testAccCommandMaximal, team, trigger),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_command.test", "method", "G"),
					resource.TestCheckResourceAttr("mattermost_command.test", "display_name",
						"Acceptance command"),
					resource.TestCheckResourceAttr("mattermost_command.test", "auto_complete", "true"),
					resource.TestCheckResourceAttr("mattermost_command.test", "auto_complete_hint",
						"[argument]"),
					commandToken.checkUnchanged(),
				),
			},
			{
				ResourceName:      "mattermost_command.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// --- OAuth applications --------------------------------------------------

const testAccOAuthAppMinimal = `
resource "mattermost_oauth_app" "test" {
  name          = "%[1]s"
  homepage      = "https://example.com"
  callback_urls = ["https://example.com/callback"]
}
`

const testAccOAuthAppMaximal = `
resource "mattermost_oauth_app" "test" {
  name          = "%[1]s updated"
  homepage      = "https://example.com/home"
  callback_urls = ["https://example.com/callback", "https://example.com/callback-two"]
  description   = "Exercised by the acceptance suite."
  icon_url      = "https://example.com/icon.png"
  is_trusted    = true
}
`

// TestAccOAuthApp covers an OAuth application through every option.
func TestAccOAuthApp(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableOAuthServiceProvider")

	name := accName(t, "app")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkOAuthAppDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccOAuthAppMinimal, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_oauth_app.test", "name", name),
					resource.TestCheckResourceAttr("mattermost_oauth_app.test", "is_trusted", "false"),
					resource.TestCheckResourceAttrSet("mattermost_oauth_app.test", "client_secret"),
					resource.TestCheckResourceAttrSet("mattermost_oauth_app.test", "creator_id"),
				),
			},
			{
				Config: accConfig(testAccOAuthAppMaximal, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_oauth_app.test", "is_trusted", "true"),
					resource.TestCheckResourceAttr("mattermost_oauth_app.test", "callback_urls.#", "2"),
					resource.TestCheckResourceAttr("mattermost_oauth_app.test", "icon_url",
						"https://example.com/icon.png"),
				),
			},
			{
				ResourceName:      "mattermost_oauth_app.test",
				ImportState:       true,
				ImportStateVerify: true,
				// The secret is only returned when the application is created.
				ImportStateVerifyIgnore: []string{"client_secret"},
			},
		},
	})
}

// --- outgoing OAuth connections ------------------------------------------

const testAccOutgoingOAuthClientCredentials = `
resource "mattermost_outgoing_oauth_connection" "test" {
  name            = "%[1]s"
  grant_type      = "client_credentials"
  client_id       = "acc-client"
  client_secret   = "acc-secret"
  oauth_token_url = "https://example.com/oauth/token"
  audiences       = ["https://example.com"]
}
`

const testAccOutgoingOAuthPassword = `
resource "mattermost_outgoing_oauth_connection" "test" {
  name                 = "%[1]s"
  grant_type           = "password"
  client_id            = "acc-client"
  client_secret        = "acc-secret"
  oauth_token_url      = "https://example.com/oauth/token"
  audiences            = ["https://example.com", "https://example.org"]
  credentials_username = "acc-user"
  credentials_password = "acc-password"
}
`

// TestAccOutgoingOAuthConnection covers both grant types.
func TestAccOutgoingOAuthConnection(t *testing.T) {
	// The setting alone is not enough: the endpoints also refuse without an
	// enterprise licence.
	requires(t, "OutgoingOAuthConnections,config:ServiceSettings.EnableOutgoingOAuthConnections")

	name := accName(t, "conn")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkOutgoingOAuthConnectionDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccOutgoingOAuthClientCredentials, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_outgoing_oauth_connection.test",
						"grant_type", "client_credentials"),
					resource.TestCheckResourceAttr("mattermost_outgoing_oauth_connection.test",
						"audiences.#", "1"),
				),
			},
			{
				Config: accConfig(testAccOutgoingOAuthPassword, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_outgoing_oauth_connection.test",
						"grant_type", "password"),
					resource.TestCheckResourceAttr("mattermost_outgoing_oauth_connection.test",
						"credentials_username", "acc-user"),
					resource.TestCheckResourceAttr("mattermost_outgoing_oauth_connection.test",
						"audiences.#", "2"),
				),
			},
			{
				ResourceName:      "mattermost_outgoing_oauth_connection.test",
				ImportState:       true,
				ImportStateVerify: true,
				// The secrets are never returned by the API.
				ImportStateVerifyIgnore: []string{"client_secret", "credentials_password"},
			},
		},
	})
}

// --- destroy checks ------------------------------------------------------

func checkBotDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	// Mattermost has no delete for a bot; destroying one disables it, and the
	// backing account stays. A disabled bot is the expected end state.
	return checkDestroyed(t, "mattermost_bot",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			bot, _, err := c.GetBotIncludeDeleted(ctx, rs.Primary.ID, "")
			if err != nil {
				return err
			}
			if bot.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}

func checkTokenDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_user_access_token",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetUserAccessToken(ctx, rs.Primary.ID)

			return err
		})
}

func checkIncomingHookDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_incoming_webhook",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetIncomingWebhook(ctx, rs.Primary.ID, "")

			return err
		})
}

func checkOutgoingHookDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_outgoing_webhook",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetOutgoingWebhook(ctx, rs.Primary.ID)

			return err
		})
}

func checkCommandDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_command",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetCommandById(ctx, rs.Primary.ID)

			return err
		})
}

func checkOAuthAppDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_oauth_app",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetOAuthApp(ctx, rs.Primary.ID)

			return err
		})
}

func checkOutgoingOAuthConnectionDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_outgoing_oauth_connection",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetOutgoingOAuthConnection(ctx, rs.Primary.ID)
			if outgoingOAuthConnectionGone(err) {
				return notFoundErr()
			}

			return err
		})
}
