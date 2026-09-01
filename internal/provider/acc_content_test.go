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
	registerAccConfig("mattermost_post", testAccContentMinimal, testAccContentMaximal)
	registerAccConfig("mattermost_reaction", testAccContentMaximal)
	registerAccConfigLicensed("config:ServiceSettings.EnableCustomEmoji", "mattermost_emoji",
		testAccEmoji)
	registerAccConfig("mattermost_channel_bookmark",
		testAccContentMinimal, testAccContentMaximal)
	registerAccConfig("mattermost_preference", testAccContentMinimal, testAccContentMaximal)
}

// testAccContentFixtures is the team and channel the content tests post into.
const testAccContentFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Content host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Content host channel"
}

data "mattermost_me" "current" {}
`

const testAccContentMinimal = testAccContentFixtures + `
resource "mattermost_post" "test" {
  channel_id = mattermost_channel.host.id
  message    = "Posted by the acceptance suite."
}

resource "mattermost_channel_bookmark" "test" {
  channel_id   = mattermost_channel.host.id
  display_name = "Acceptance bookmark"
  link_url     = "https://example.com"
}

resource "mattermost_preference" "test" {
  user_id  = data.mattermost_me.current.id
  category = "display_settings"
  name     = "use_military_time"
  value    = "false"
}
`

const testAccContentMaximal = testAccContentFixtures + `
resource "mattermost_post" "test" {
  channel_id = mattermost_channel.host.id
  message    = "Edited by the acceptance suite."
  is_pinned  = true
  file_ids   = []

  props = jsonencode({
    exercised_by = "terraform"
  })
}

resource "mattermost_post" "reply" {
  channel_id = mattermost_channel.host.id
  root_id    = mattermost_post.test.id
  message    = "A reply, to exercise root_id."
}

resource "mattermost_reaction" "test" {
  post_id    = mattermost_post.test.id
  user_id    = data.mattermost_me.current.id
  emoji_name = "tada"
}

resource "mattermost_channel_bookmark" "test" {
  channel_id   = mattermost_channel.host.id
  display_name = "Acceptance bookmark updated"
  type         = "link"
  link_url     = "https://example.com/updated"
  image_url    = "https://example.com/image.png"
  emoji        = "tada"
  sort_order   = 0
}

resource "mattermost_preference" "test" {
  user_id  = data.mattermost_me.current.id
  category = "display_settings"
  name     = "use_military_time"
  value    = "true"
}
`

// TestAccContent covers posts, reactions, bookmarks and preferences together,
// since they all hang off the same channel.
func TestAccContent(t *testing.T) {
	team := accName(t, "t")
	channel := accName(t, "c")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkPostDestroyed(t), checkBookmarkDestroyed(t)),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccContentMinimal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_post.test", "message",
						"Posted by the acceptance suite."),
					resource.TestCheckResourceAttr("mattermost_post.test", "is_pinned", "false"),
					resource.TestCheckResourceAttrSet("mattermost_post.test", "user_id"),
					resource.TestCheckNoResourceAttr("mattermost_post.test", "props"),
					resource.TestCheckResourceAttr("mattermost_channel_bookmark.test", "type", "link"),
					resource.TestCheckResourceAttrSet("mattermost_channel_bookmark.test", "owner_id"),
					resource.TestCheckResourceAttr("mattermost_preference.test", "value", "false"),
				),
			},
			{
				Config: accConfig(testAccContentMaximal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_post.test", "message",
						"Edited by the acceptance suite."),
					resource.TestCheckResourceAttr("mattermost_post.test", "is_pinned", "true"),
					resource.TestCheckResourceAttrSet("mattermost_post.test", "edit_at"),
					resource.TestCheckResourceAttrPair("mattermost_post.reply", "root_id",
						"mattermost_post.test", "id"),
					resource.TestCheckResourceAttr("mattermost_reaction.test", "emoji_name", "tada"),
					resource.TestCheckResourceAttrSet("mattermost_reaction.test", "create_at"),
					resource.TestCheckResourceAttr("mattermost_channel_bookmark.test", "emoji",
						"tada"),
					resource.TestCheckResourceAttr("mattermost_channel_bookmark.test", "image_url",
						"https://example.com/image.png"),
					resource.TestCheckResourceAttr("mattermost_preference.test", "value", "true"),
				),
			},
			{
				ResourceName:      "mattermost_post.test",
				ImportState:       true,
				ImportStateVerify: true,
				// An import has no configuration to say which props are
				// managed, so it reports none of them.
				ImportStateVerifyIgnore: []string{"props"},
			},
			{
				ResourceName:      "mattermost_reaction.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "mattermost_preference.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// --- custom emoji --------------------------------------------------------

// testAccEmoji uploads a tiny PNG. The image is a 1x1 transparent pixel, kept
// inline so the suite needs no fixture files on disk.
const testAccEmoji = `
resource "mattermost_emoji" "test" {
  name         = "%[1]s"
  filename     = "acceptance.png"
  image_base64 = "%[2]s"
}
`

// fixturePNG is an 8x8 PNG in the slop.place tray green, base64-encoded.
// It is inline so the suite needs no fixture files beside it, and it is a
// real image rather than a stub because Mattermost decodes what it is sent
// and rejects anything it cannot read.
const fixturePNG = "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAYAAADED76LAAAAEklEQVR42mOom5DxHx9mGB" +
	"kKAO9YnUG4D5HXAAAAAElFTkSuQmCC"

// TestAccEmoji covers uploading and removing a custom emoji.
func TestAccEmoji(t *testing.T) {
	requires(t, "config:ServiceSettings.EnableCustomEmoji")

	// An emoji name may not contain the dashes accName produces freely, and
	// must be short, so it is built from the run identifier alone.
	name := "tfacc_" + accRunID

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkEmojiDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccEmoji, name, fixturePNG),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_emoji.test", "name", name),
					resource.TestCheckResourceAttrSet("mattermost_emoji.test", "creator_id"),
					resource.TestCheckResourceAttrSet("mattermost_emoji.test", "create_at"),
				),
			},
			{
				ResourceName:      "mattermost_emoji.test",
				ImportState:       true,
				ImportStateVerify: true,
				// The API serves an emoji's image from its own endpoint and
				// never returns it with the emoji, so an imported one cannot
				// carry the bytes or the name they were uploaded under.
				ImportStateVerifyIgnore: []string{"image_base64", "filename"},
			},
		},
	})
}

// --- destroy checks ------------------------------------------------------

func checkPostDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_post",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			post, _, err := c.GetPost(ctx, rs.Primary.ID, "")
			if err != nil {
				return err
			}
			if post.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}

func checkBookmarkDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_channel_bookmark",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			bookmarks, _, err := c.ListChannelBookmarksForChannel(ctx,
				rs.Primary.Attributes["channel_id"], 0)
			if err != nil {
				return err
			}

			for _, b := range bookmarks {
				if b != nil && b.ChannelBookmark != nil &&
					b.Id == rs.Primary.ID && b.DeleteAt == 0 {
					return nil
				}
			}

			return notFoundErr()
		})
}

func checkEmojiDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_emoji",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			emoji, _, err := c.GetEmoji(ctx, rs.Primary.ID)
			if err != nil {
				return err
			}
			if emoji.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}

// fixtureAltPNG is a second, different image — the same size, in the highlight
// green — used to prove that a changed file is noticed and re-uploaded.
const fixtureAltPNG = "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAYAAADED76LAAAAE0lEQVR42mNYca76Pz7MMD" +
	"IUAADgaLwB+XEfpgAAAABJRU5ErkJggg=="

// The digests of the two fixture images, which the image resources record so
// that a changed file shows up as a change.
const (
	fixturePNGDigest    = "e3fc01fc7cc3d5aa8e6c98f20d4a728e0b94ee464e7ead3db0068547edb7d106"
	fixtureAltPNGDigest = "a65bb8dc211ab81d5249c88645eba4ac795dece1eaf70100e6439f566bae05cf"
)
