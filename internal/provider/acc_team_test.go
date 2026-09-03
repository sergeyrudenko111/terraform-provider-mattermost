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
	registerAccConfig("mattermost_team", testAccTeamMinimal, testAccTeamMaximal)
	registerAccConfigLicensed("CustomPermissionsSchemes", "mattermost_team", testAccTeamScheme)
}

// testAccTeamMinimal sets only what the API requires, so that every attribute
// the provider marks computed is proven to be filled in by the server rather
// than by the configuration.
const testAccTeamMinimal = `
resource "mattermost_team" "test" {
  name         = "%[1]s"
  display_name = "%[2]s"
}
`

// testAccTeamMaximal sets every attribute the resource offers, so an option
// nobody writes in anger cannot quietly break.
const testAccTeamMaximal = `
resource "mattermost_team" "test" {
  name              = "%[1]s"
  display_name      = "%[2]s updated"
  description       = "Exercised by the acceptance suite."
  type              = "I"
  company_name      = "Slop Place"
  allowed_domains   = "example.com, example.org"
  allow_open_invite = false
  group_constrained = false
}
`

// testAccTeamEmptyDescription sets an optional string to the empty string,
// which the API stores as an absent value and reports back as "". Terraform
// requires it back exactly as it was configured, so this is the shape that
// catches an optional attribute being reported as null.
const testAccTeamEmptyDescription = `
resource "mattermost_team" "test" {
  name         = "%[1]s"
  display_name = "%[2]s"
  description  = ""
}
`

// testAccTeamScheme covers the one attribute that needs a licence: a team
// bound to a custom permission scheme.
const testAccTeamScheme = `
resource "mattermost_scheme" "test" {
  name         = "%[1]s"
  display_name = "%[2]s"
  scope        = "team"
}

resource "mattermost_team" "test" {
  name         = "%[1]s"
  display_name = "%[2]s"
  scheme_id    = mattermost_scheme.test.id
}
`

// TestAccTeam covers the whole lifecycle of a team: created from the minimum
// the API accepts, updated to set every option the resource offers, moved back
// to the minimum so that clearing an attribute is exercised too, and imported.
func TestAccTeam(t *testing.T) {
	name := accName(t, "team")
	display := "TF Acc Team"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkTeamDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccTeamMinimal, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team.test", "name", name),
					resource.TestCheckResourceAttr("mattermost_team.test", "display_name", display),
					// The server fills these in; the provider must record what
					// it chose rather than leaving them unknown.
					resource.TestCheckResourceAttr("mattermost_team.test", "type", "O"),
					resource.TestCheckResourceAttrSet("mattermost_team.test", "id"),
					resource.TestCheckResourceAttrSet("mattermost_team.test", "invite_id"),
					resource.TestCheckResourceAttrSet("mattermost_team.test", "email"),
					resource.TestCheckResourceAttrSet("mattermost_team.test", "create_at"),
					resource.TestCheckResourceAttrSet("mattermost_team.test", "update_at"),
					resource.TestCheckNoResourceAttr("mattermost_team.test", "description"),
				),
			},
			{
				// Every option at once, including the move from an open team to
				// an invite-only one, which goes through its own endpoint.
				Config: accConfig(testAccTeamMaximal, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team.test", "display_name",
						display+" updated"),
					resource.TestCheckResourceAttr("mattermost_team.test", "description",
						"Exercised by the acceptance suite."),
					resource.TestCheckResourceAttr("mattermost_team.test", "type", "I"),
					resource.TestCheckResourceAttr("mattermost_team.test", "company_name",
						"Slop Place"),
					resource.TestCheckResourceAttr("mattermost_team.test", "allowed_domains",
						"example.com, example.org"),
					resource.TestCheckResourceAttr("mattermost_team.test", "allow_open_invite",
						"false"),
					resource.TestCheckResourceAttr("mattermost_team.test", "group_constrained",
						"false"),
				),
			},
			{
				ResourceName:      "mattermost_team.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// An empty string is not the same as an unset attribute: the
				// apply has to end with description as "" rather than null.
				Config: accConfig(testAccTeamEmptyDescription, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team.test", "description", ""),
				),
			},
			{
				// Back to the minimum: the attributes removed from the
				// configuration must be cleared on the server, not left behind.
				Config: accConfig(testAccTeamMinimal, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_team.test", "display_name", display),
					resource.TestCheckNoResourceAttr("mattermost_team.test", "description"),
					resource.TestCheckNoResourceAttr("mattermost_team.test", "company_name"),
					resource.TestCheckNoResourceAttr("mattermost_team.test", "allowed_domains"),
				),
			},
		},
	})
}

// checkTeamDestroyed asserts the team is gone once Terraform has destroyed it.
func checkTeamDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_team",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			team, _, err := c.GetTeam(ctx, rs.Primary.ID, "")
			if err != nil {
				return err
			}
			// A destroyed team is archived rather than removed, so an archived
			// one counts as gone.
			if team.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}
