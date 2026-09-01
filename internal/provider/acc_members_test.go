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
	registerAccConfig("mattermost_team_member",
		testAccMemberMinimal, testAccMemberMaximal)
	registerAccConfig("mattermost_channel_member",
		testAccMemberMinimal, testAccMemberMaximal)
}

// testAccMemberFixtures is the team, channel and user the membership tests
// hang their memberships off.
const testAccMemberFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Membership host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Membership host channel"
}

resource "mattermost_user" "member" {
  username = "%[3]s"
  email    = "%[4]s"
  password = "%[5]s"
}
`

// testAccMemberMinimal joins the user to the team and channel with nothing but
// the identifiers, so the roles the server picks are exercised.
const testAccMemberMinimal = testAccMemberFixtures + `
resource "mattermost_team_member" "test" {
  team_id = mattermost_team.host.id
  user_id = mattermost_user.member.id
}

resource "mattermost_channel_member" "test" {
  channel_id = mattermost_channel.host.id
  user_id    = mattermost_user.member.id

  depends_on = [mattermost_team_member.test]
}
`

// testAccMemberMaximal promotes the member to administrator of both, and sets
// every per-channel notification property.
const testAccMemberMaximal = testAccMemberFixtures + `
resource "mattermost_team_member" "test" {
  team_id      = mattermost_team.host.id
  user_id      = mattermost_user.member.id
  scheme_admin = true
  scheme_user  = true
}

resource "mattermost_channel_member" "test" {
  channel_id   = mattermost_channel.host.id
  user_id      = mattermost_user.member.id
  scheme_admin = true
  scheme_user  = true

  notify_props = {
    desktop                = "all"
    email                  = "none"
    push                   = "mention"
    mark_unread            = "mention"
    ignore_channel_mentions = "on"
  }

  depends_on = [mattermost_team_member.test]
}
`

// TestAccMembership covers team and channel membership together, since a
// channel membership is only legal for someone already on the team.
func TestAccMembership(t *testing.T) {
	team := accName(t, "t")
	channel := accName(t, "c")
	username := accName(t, "u")
	email := accEmail(t, "u")
	password := accPassword()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkTeamMemberDestroyed(t), checkChannelMemberDestroyed(t)),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccMemberMinimal, team, channel, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team_member.test",
						"scheme_user", "true"),
					resource.TestCheckResourceAttr("mattermost_team_member.test",
						"scheme_admin", "false"),
					resource.TestCheckResourceAttr("mattermost_team_member.test",
						"scheme_guest", "false"),
					resource.TestCheckResourceAttr("mattermost_team_member.test",
						"roles", "team_user"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"scheme_user", "true"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"roles", "channel_user"),
					// The composite identifier is what import takes.
					resource.TestCheckResourceAttrSet("mattermost_team_member.test", "id"),
					resource.TestCheckResourceAttrSet("mattermost_channel_member.test", "id"),
				),
			},
			{
				Config: accConfig(testAccMemberMaximal, team, channel, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team_member.test",
						"scheme_admin", "true"),
					resource.TestCheckResourceAttr("mattermost_team_member.test",
						"roles", "team_admin team_user"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"scheme_admin", "true"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"roles", "channel_admin channel_user"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"notify_props.desktop", "all"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"notify_props.mark_unread", "mention"),
					resource.TestCheckResourceAttr("mattermost_channel_member.test",
						"notify_props.ignore_channel_mentions", "on"),
				),
			},
			{
				ResourceName:      "mattermost_team_member.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "mattermost_channel_member.test",
				ImportState:       true,
				ImportStateVerify: true,
				// An import has no configuration to say which notification
				// keys are managed, so it reports the server's whole map.
				ImportStateVerifyIgnore: []string{"notify_props"},
			},
		},
	})
}

// checkTeamMemberDestroyed asserts the membership is gone.
func checkTeamMemberDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_team_member",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			member, _, err := c.GetTeamMember(ctx,
				rs.Primary.Attributes["team_id"], rs.Primary.Attributes["user_id"], "")
			if err != nil {
				return err
			}
			if member.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}

// checkChannelMemberDestroyed asserts the membership is gone.
func checkChannelMemberDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_channel_member",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetChannelMember(ctx,
				rs.Primary.Attributes["channel_id"], rs.Primary.Attributes["user_id"], "")

			return err
		})
}
