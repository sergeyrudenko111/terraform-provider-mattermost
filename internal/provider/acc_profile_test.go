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
	registerAccConfig("mattermost_sidebar_category",
		testAccSidebarMinimal, testAccSidebarMaximal)
	registerAccConfig("mattermost_team_icon", testAccImages)
	registerAccConfig("mattermost_user_profile_image", testAccImages)
	registerAccConfigLicensed("config:TeamSettings.EnableCustomBrand",
		"mattermost_brand_image", testAccBrandImage)
	registerAccConfigLicensed("acc:custom_profile_attributes",
		"mattermost_custom_profile_attribute",
		testAccProfileAttributeMinimal, testAccProfileAttributeMaximal)
}

// --- sidebar categories --------------------------------------------------

const testAccSidebarFixtures = `
data "mattermost_me" "current" {}

resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Sidebar host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Sidebar host channel"
}

resource "mattermost_team_member" "current" {
  team_id = mattermost_team.host.id
  user_id = data.mattermost_me.current.id
}
`

const testAccSidebarMinimal = testAccSidebarFixtures + `
resource "mattermost_sidebar_category" "test" {
  user_id      = data.mattermost_me.current.id
  team_id      = mattermost_team.host.id
  display_name = "Acceptance category"

  depends_on = [mattermost_team_member.current]
}
`

const testAccSidebarMaximal = testAccSidebarFixtures + `
resource "mattermost_channel_member" "current" {
  channel_id = mattermost_channel.host.id
  user_id    = data.mattermost_me.current.id

  depends_on = [mattermost_team_member.current]
}

resource "mattermost_sidebar_category" "test" {
  user_id      = data.mattermost_me.current.id
  team_id      = mattermost_team.host.id
  display_name = "Acceptance category updated"
  channel_ids  = [mattermost_channel.host.id]
  sorting      = "manual"
  muted        = true

  depends_on = [mattermost_channel_member.current]
}
`

// TestAccSidebarCategory covers a custom sidebar category through every option.
func TestAccSidebarCategory(t *testing.T) {
	team := accName(t, "t")
	channel := accName(t, "c")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkSidebarCategoryDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccSidebarMinimal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"display_name", "Acceptance category"),
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"type", "custom"),
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"muted", "false"),
					resource.TestCheckResourceAttrSet("mattermost_sidebar_category.test",
						"sort_order"),
				),
			},
			{
				Config: accConfig(testAccSidebarMaximal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"display_name", "Acceptance category updated"),
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"sorting", "manual"),
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"muted", "true"),
					resource.TestCheckResourceAttr("mattermost_sidebar_category.test",
						"channel_ids.#", "1"),
				),
			},
			{
				ResourceName:      "mattermost_sidebar_category.test",
				ImportState:       true,
				ImportStateVerify: true,
				// A category belongs to one person's sidebar in one team, so
				// its import identity is all three together.
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					rs := state.RootModule().Resources["mattermost_sidebar_category.test"]

					return rs.Primary.Attributes["user_id"] + ":" +
						rs.Primary.Attributes["team_id"] + ":" + rs.Primary.ID, nil
				},
			},
		},
	})
}

func checkSidebarCategoryDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_sidebar_category",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetSidebarCategoryForTeamForUser(ctx,
				rs.Primary.Attributes["user_id"], rs.Primary.Attributes["team_id"],
				rs.Primary.ID, "")

			return err
		})
}

// --- images --------------------------------------------------------------

const testAccImages = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Image host team"
}

resource "mattermost_bot" "host" {
  username = "%[2]s"
}

resource "mattermost_team_icon" "test" {
  owner_id     = mattermost_team.host.id
  image_base64 = "%[3]s"
}

resource "mattermost_user_profile_image" "test" {
  owner_id     = mattermost_bot.host.id
  image_base64 = "%[3]s"
}
`

const testAccBrandImage = `
resource "mattermost_brand_image" "test" {
  image_base64 = "%[1]s"
}
`

// TestAccImages covers uploading a team icon and a profile picture, and
// replacing each with a different image.
func TestAccImages(t *testing.T) {
	team := accName(t, "t")
	bot := accName(t, "b")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccImages, team, bot, fixturePNG),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("mattermost_team_icon.test", "digest"),
					resource.TestCheckResourceAttrPair("mattermost_team_icon.test", "owner_id",
						"mattermost_team.host", "id"),
					resource.TestCheckResourceAttrSet("mattermost_user_profile_image.test",
						"digest"),
					// The digest is what makes a changed image visible, so it
					// must be the digest of the bytes that were sent.
					resource.TestCheckResourceAttr("mattermost_team_icon.test", "digest",
						fixturePNGDigest),
				),
			},
			{
				// A different image must be noticed and re-uploaded.
				Config: accConfig(testAccImages, team, bot, fixtureAltPNG),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team_icon.test", "digest",
						fixtureAltPNGDigest),
				),
			},
		},
	})
}

// TestAccBrandImage covers the server's own brand image.
func TestAccBrandImage(t *testing.T) {
	requires(t, "config:TeamSettings.EnableCustomBrand")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccBrandImage, fixturePNG),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_brand_image.test", "id", "brand"),
					resource.TestCheckResourceAttr("mattermost_brand_image.test", "digest",
						fixturePNGDigest),
				),
			},
		},
	})
}

// --- custom profile attributes -------------------------------------------

const testAccProfileAttributeMinimal = `
resource "mattermost_custom_profile_attribute" "test" {
  name = "%[1]s"
  type = "text"
}
`

const testAccProfileAttributeMaximal = `
resource "mattermost_custom_profile_attribute" "test" {
  name = "%[1]s_updated"
  type = "text"

  attrs = jsonencode({
    visibility = "when_set"
    value_type = "url"
  })
}
`

// TestAccProfileAttribute covers a custom profile attribute.
func TestAccProfileAttribute(t *testing.T) {
	requires(t, "acc:custom_profile_attributes")

	// A custom profile attribute's name has to be a legal CEL identifier, so
	// it cannot carry the dashes accName produces.
	name := "tfacc_attr_" + accRunID

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkProfileAttributeDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccProfileAttributeMinimal, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_custom_profile_attribute.test",
						"name", name),
					resource.TestCheckResourceAttr("mattermost_custom_profile_attribute.test",
						"type", "text"),
					resource.TestCheckResourceAttrSet("mattermost_custom_profile_attribute.test",
						"group_id"),
				),
			},
			{
				Config: accConfig(testAccProfileAttributeMaximal, name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_custom_profile_attribute.test",
						"name", name+"_updated"),
					resource.TestCheckResourceAttrSet("mattermost_custom_profile_attribute.test",
						"attrs"),
				),
			},
			{
				ResourceName:            "mattermost_custom_profile_attribute.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"attrs"},
			},
		},
	})
}

func checkProfileAttributeDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_custom_profile_attribute",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			fields, _, err := c.ListCPAFields(ctx)
			if err != nil {
				return err
			}

			for _, f := range fields {
				if f != nil && f.ID == rs.Primary.ID && f.DeleteAt == 0 {
					return nil
				}
			}

			return notFoundErr()
		})
}
