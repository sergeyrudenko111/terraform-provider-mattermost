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
	registerAccConfig("mattermost_user",
		testAccUserMinimal, testAccUserMaximal, testAccUserDeactivated)
	registerAccConfigLicensed("config:GuestAccountsSettings.Enable", "mattermost_user",
		testAccUserGuest)
	registerAccConfigLicensed("config:LdapSettings.Enable", "mattermost_user", testAccUserSSO)
}

const testAccUserMinimal = `
resource "mattermost_user" "test" {
  username = "%[1]s"
  email    = "%[2]s"
  password = "%[3]s"
}
`

const testAccUserMaximal = `
resource "mattermost_user" "test" {
  username       = "%[1]s"
  email          = "%[2]s"
  password       = "%[3]s"
  first_name     = "Acceptance"
  last_name      = "Suite"
  nickname       = "acc"
  position       = "Test Fixture"
  locale         = "en"
  roles          = "system_user"
  active         = true

  props = {
    exercised_by = "terraform"
  }

  notify_props = {
    desktop      = "mention"
    email        = "false"
    push         = "mention"
    mention_keys = "acc,suite"
    channel      = "true"
    first_name   = "false"
  }

  timezone = {
    useAutomaticTimezone = "false"
    automaticTimezone    = ""
    manualTimezone       = "Europe/Paris"
  }
}
`

// testAccUserDeactivated proves that deactivating an account in place works,
// and that the provider reports it rather than dropping it from state.
const testAccUserDeactivated = `
resource "mattermost_user" "test" {
  username = "%[1]s"
  email    = "%[2]s"
  password = "%[3]s"
  active   = false
}
`

// testAccUserGuest covers the guest flag, which needs a licence and goes
// through the promote and demote endpoints rather than a role change.
const testAccUserGuest = `
resource "mattermost_user" "test" {
  username = "%[1]s"
  email    = "%[2]s"
  password = "%[3]s"
  guest    = true
}
`

// testAccUserSSO covers the single sign-on attributes, which cannot be
// exercised without an identity provider configured on the server.
const testAccUserSSO = `
resource "mattermost_user" "test" {
  username     = "%[1]s"
  email        = "%[2]s"
  auth_service = "ldap"
  auth_data    = "%[1]s"
}
`

// TestAccUser covers an account from the minimum the API accepts, through
// every option, to deactivation.
func TestAccUser(t *testing.T) {
	username := accName(t, "u")
	email := accEmail(t, "u")
	password := accPassword()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkUserDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccUserMinimal, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_user.test", "username", username),
					resource.TestCheckResourceAttr("mattermost_user.test", "email", email),
					resource.TestCheckResourceAttr("mattermost_user.test", "active", "true"),
					resource.TestCheckResourceAttr("mattermost_user.test", "roles", "system_user"),
					resource.TestCheckResourceAttr("mattermost_user.test", "is_bot", "false"),
					resource.TestCheckResourceAttr("mattermost_user.test", "mfa_active", "false"),
					resource.TestCheckResourceAttrSet("mattermost_user.test", "id"),
					resource.TestCheckResourceAttrSet("mattermost_user.test", "create_at"),
				),
			},
			{
				Config: accConfig(testAccUserMaximal, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_user.test", "first_name", "Acceptance"),
					resource.TestCheckResourceAttr("mattermost_user.test", "last_name", "Suite"),
					resource.TestCheckResourceAttr("mattermost_user.test", "nickname", "acc"),
					resource.TestCheckResourceAttr("mattermost_user.test", "position", "Test Fixture"),
					resource.TestCheckResourceAttr("mattermost_user.test", "locale", "en"),
					resource.TestCheckResourceAttr("mattermost_user.test", "props.exercised_by",
						"terraform"),
					resource.TestCheckResourceAttr("mattermost_user.test", "notify_props.desktop",
						"mention"),
					resource.TestCheckResourceAttr("mattermost_user.test", "notify_props.mention_keys",
						"acc,suite"),
					resource.TestCheckResourceAttr("mattermost_user.test", "timezone.manualTimezone",
						"Europe/Paris"),
				),
			},
			{
				ResourceName:      "mattermost_user.test",
				ImportState:       true,
				ImportStateVerify: true,
				// The API never returns a password, so an imported account
				// cannot carry the one the configuration holds. The settings
				// maps come back whole on an import, since there is no
				// configuration yet to say which keys are managed.
				ImportStateVerifyIgnore: []string{
					"password", "props", "notify_props", "timezone",
				},
			},
			{
				Config: accConfig(testAccUserDeactivated, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_user.test", "active", "false"),
				),
			},
		},
	})
}

// TestAccUserGuest covers the guest flag on a licensed server.
func TestAccUserGuest(t *testing.T) {
	requires(t, "config:GuestAccountsSettings.Enable")

	username := accName(t, "g")
	email := accEmail(t, "g")
	password := accPassword()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkUserDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccUserGuest, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_user.test", "guest", "true"),
					resource.TestCheckResourceAttr("mattermost_user.test", "roles", "system_guest"),
				),
			},
		},
	})
}

// checkUserDestroyed asserts the account is deactivated once Terraform has
// destroyed it. Destroying a user deactivates rather than erases, so an
// account that is still readable but inactive is the expected end state.
func checkUserDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_user",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			user, _, err := c.GetUser(ctx, rs.Primary.ID, "")
			if err != nil {
				return err
			}
			if user.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}
