package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccConfig("mattermost_channel",
		testAccChannelMinimal, testAccChannelMaximal, testAccChannelPrivate)
	registerAccConfigLicensed("CustomPermissionsSchemes", "mattermost_channel",
		testAccChannelScheme)
}

// testAccChannelTeam is the team every channel test hangs its channel off.
const testAccChannelTeam = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Channel host team"
}
`

const testAccChannelMinimal = testAccChannelTeam + `
resource "mattermost_channel" "test" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "%[3]s"
}
`

const testAccChannelMaximal = testAccChannelTeam + `
resource "mattermost_channel" "test" {
  team_id           = mattermost_team.host.id
  name              = "%[2]s"
  display_name      = "%[3]s updated"
  type              = "O"
  header            = "Header set by the acceptance suite"
  purpose           = "Exercising every option"
  group_constrained = false
}
`

// testAccChannelPrivate converts the channel in place, which goes through the
// privacy endpoint rather than the patch.
const testAccChannelPrivate = testAccChannelTeam + `
resource "mattermost_channel" "test" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "%[3]s"
  type         = "P"
}
`

const testAccChannelScheme = testAccChannelTeam + `
resource "mattermost_scheme" "test" {
  name         = "%[2]s"
  display_name = "%[3]s"
  scope        = "channel"
}

resource "mattermost_channel" "test" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "%[3]s"
  scheme_id    = mattermost_scheme.test.id
}
`

// TestAccChannel covers a channel from the minimum the API accepts, through
// every option, through a conversion from public to private, and back.
func TestAccChannel(t *testing.T) {
	team := accName(t, "team")
	name := accName(t, "chan")
	display := "TF Acc Channel"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkChannelDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccChannelMinimal, team, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_channel.test", "name", name),
					resource.TestCheckResourceAttr("mattermost_channel.test", "display_name", display),
					resource.TestCheckResourceAttr("mattermost_channel.test", "type", "O"),
					resource.TestCheckResourceAttrSet("mattermost_channel.test", "creator_id"),
					resource.TestCheckResourceAttrSet("mattermost_channel.test", "create_at"),
					resource.TestCheckResourceAttr("mattermost_channel.test", "shared", "false"),
					resource.TestCheckNoResourceAttr("mattermost_channel.test", "header"),
					resource.TestCheckNoResourceAttr("mattermost_channel.test", "purpose"),
				),
			},
			{
				Config: accConfig(testAccChannelMaximal, team, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_channel.test", "display_name",
						display+" updated"),
					resource.TestCheckResourceAttr("mattermost_channel.test", "header",
						"Header set by the acceptance suite"),
					resource.TestCheckResourceAttr("mattermost_channel.test", "purpose",
						"Exercising every option"),
					resource.TestCheckResourceAttr("mattermost_channel.test", "group_constrained",
						"false"),
				),
			},
			{
				ResourceName:      "mattermost_channel.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Clearing the header and purpose must actually clear them:
				// the patch endpoint leaves an absent field alone, so the
				// provider has to send the empty string explicitly.
				Config: accConfig(testAccChannelPrivate, team, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_channel.test", "type", "P"),
					resource.TestCheckNoResourceAttr("mattermost_channel.test", "header"),
					resource.TestCheckNoResourceAttr("mattermost_channel.test", "purpose"),
				),
			},
		},
	})
}

// checkChannelDestroyed asserts the channel is gone once Terraform has
// destroyed it.
func checkChannelDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_channel",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			channel, _, err := c.GetChannel(ctx, rs.Primary.ID)
			if err != nil {
				return err
			}
			if channel.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}
