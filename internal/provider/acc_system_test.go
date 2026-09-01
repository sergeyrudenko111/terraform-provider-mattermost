package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccConfig("mattermost_channel_moderation",
		testAccModerationMinimal, testAccModerationMaximal)
	registerAccConfigLicensed("config:SupportSettings.CustomTermsOfServiceEnabled",
		"mattermost_terms_of_service", testAccTermsOfService)
	registerAccConfigLicensed("acc:license_file", "mattermost_license", testAccLicense)
	registerAccConfigLicensed("config:PluginSettings.EnableUploads", "mattermost_plugin",
		testAccPluginBundle)
	registerAccConfigLicensed("acc:plugin_url", "mattermost_plugin", testAccPluginURL)
}

// --- channel moderation --------------------------------------------------

const testAccModerationFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Moderation host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Moderation host channel"
}
`

const testAccModerationMinimal = testAccModerationFixtures + `
resource "mattermost_channel_moderation" "test" {
  channel_id  = mattermost_channel.host.id
  create_post = false
}
`

const testAccModerationMaximal = testAccModerationFixtures + `
resource "mattermost_channel_moderation" "test" {
  channel_id                 = mattermost_channel.host.id
  create_post                = false
  create_reactions           = false
  manage_members             = false
  manage_bookmarks           = false
  use_channel_mentions       = false
  guest_create_post          = false
  guest_create_reactions     = false
  guest_use_channel_mentions = false
}
`

// TestAccChannelModeration covers taking each moderated permission away and
// giving it back.
func TestAccChannelModeration(t *testing.T) {
	team := accName(t, "t")
	channel := accName(t, "c")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkModerationLifted(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccModerationMinimal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"create_post", "false"),
					// The permissions the configuration did not name keep the
					// value the channel already had.
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"create_reactions", "true"),
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"manage_members", "true"),
				),
			},
			{
				Config: accConfig(testAccModerationMaximal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"create_reactions", "false"),
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"manage_members", "false"),
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"manage_bookmarks", "false"),
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"use_channel_mentions", "false"),
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"guest_create_post", "false"),
					resource.TestCheckResourceAttr("mattermost_channel_moderation.test",
						"guest_use_channel_mentions", "false"),
				),
			},
			{
				ResourceName:      "mattermost_channel_moderation.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// checkModerationLifted asserts destroying the resource put every moderated
// permission back on.
func checkModerationLifted(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		client := testAccClient(t)

		for name, rs := range state.RootModule().Resources {
			if rs.Type != "mattermost_channel_moderation" {
				continue
			}

			moderations, _, err := client.GetChannelModerations(
				context.Background(), rs.Primary.ID, "")
			if err != nil {
				// The channel is destroyed alongside the moderation, so its
				// disappearance is the moderation's too.
				if mmclient.Gone(err) {
					continue
				}

				return err
			}

			for _, moderation := range moderations {
				if moderation == nil || moderation.Roles == nil {
					continue
				}
				if role := moderation.Roles.Members; role != nil && role.Enabled && !role.Value {
					return fmt.Errorf("%w: %s still moderates %s for members",
						ErrModerationNotLifted, name, moderation.Name)
				}
			}
		}

		return nil
	}
}

// ErrModerationNotLifted reports a moderation left in place after a destroy.
var ErrModerationNotLifted = errors.New("channel moderation was not lifted")

// --- terms of service ----------------------------------------------------

const testAccTermsOfService = `
resource "mattermost_terms_of_service" "test" {
  text = "%[1]s"
}
`

// TestAccTermsOfService covers publishing custom terms of service.
func TestAccTermsOfService(t *testing.T) {
	requires(t, "config:SupportSettings.CustomTermsOfServiceEnabled")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccTermsOfService,
					"Terms published by the acceptance suite."),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_terms_of_service.test", "text",
						"Terms published by the acceptance suite."),
					resource.TestCheckResourceAttrSet("mattermost_terms_of_service.test", "user_id"),
					resource.TestCheckResourceAttrSet("mattermost_terms_of_service.test", "create_at"),
				),
			},
		},
	})
}

// --- the licence ---------------------------------------------------------

const testAccLicense = `
resource "mattermost_license" "test" {
  license_file_base64 = "%[1]s"
}
`

// TestAccLicense covers installing a licence.
//
// It only runs when MATTERMOST_LICENSE_FILE names one, because the test
// replaces the server's licence and there is nothing safe to substitute: a
// server that is already licensed would have that licence swapped for the
// test's and back again.
func TestAccLicense(t *testing.T) {
	requires(t, "acc:license_file")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccLicense, accLicenseFileBase64(t)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("mattermost_license.test", "id"),
					resource.TestCheckResourceAttrSet("mattermost_license.test", "sku_name"),
					resource.TestCheckResourceAttrSet("mattermost_license.test", "expires_at"),
					resource.TestCheckResourceAttr("mattermost_license.test",
						"features.IsLicensed", "true"),
				),
			},
		},
	})
}

// --- plugins -------------------------------------------------------------

const testAccPluginBundle = `
resource "mattermost_plugin" "test" {
  bundle_base64 = "%[1]s"
  force         = true
  enabled       = true
}
`

const testAccPluginURL = `
resource "mattermost_plugin" "test" {
  bundle_url = "%[1]s"
  force      = true
  enabled    = false
}
`

// TestAccPluginBundle installs the do-nothing plugin the suite carries.
//
// Mattermost refuses to enable plugin uploads through the API — the setting is
// on its list of changes "not allowed due to security reasons" — so this runs
// only where the server was started with uploads on.
func TestAccPluginBundle(t *testing.T) {
	requires(t, "config:PluginSettings.EnableUploads")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkPluginDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccPluginBundle, accFixturePluginBase64),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_plugin.test", "id",
						accFixturePluginID),
					resource.TestCheckResourceAttr("mattermost_plugin.test", "enabled", "true"),
					resource.TestCheckResourceAttr("mattermost_plugin.test", "version", "0.1.0"),
					resource.TestCheckResourceAttrSet("mattermost_plugin.test", "name"),
					resource.TestCheckResourceAttrSet("mattermost_plugin.test", "description"),
					resource.TestCheckResourceAttrSet("mattermost_plugin.test",
						"min_server_version"),
				),
			},
			{
				ResourceName:      "mattermost_plugin.test",
				ImportState:       true,
				ImportStateVerify: true,
				// The bundle is not something the server hands back.
				ImportStateVerifyIgnore: []string{"bundle_base64", "force"},
			},
		},
	})
}

// TestAccPluginURL installs a plugin the server downloads itself.
//
// It needs a plugin bundle the server can reach, named by
// MATTERMOST_PLUGIN_URL, because the suite has nowhere to publish its own.
func TestAccPluginURL(t *testing.T) {
	requires(t, "acc:plugin_url")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkPluginDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccPluginURL, os.Getenv("MATTERMOST_PLUGIN_URL")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_plugin.test", "enabled", "false"),
					resource.TestCheckResourceAttrSet("mattermost_plugin.test", "id"),
					resource.TestCheckResourceAttrSet("mattermost_plugin.test", "version"),
				),
			},
		},
	})
}

// checkPluginDestroyed asserts the plugin is no longer installed.
func checkPluginDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_plugin",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			plugins, _, err := c.GetPlugins(ctx)
			if err != nil {
				return err
			}

			if _, ok := findPlugin(plugins, rs.Primary.ID); ok {
				return nil
			}

			return notFoundErr()
		})
}
