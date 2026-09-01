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
	registerAccConfigLicensed("CustomPermissionsSchemes", "mattermost_scheme",
		testAccSchemeMinimal, testAccSchemeMaximal)
	registerAccConfigLicensed("CustomPermissionsSchemes", "mattermost_role",
		testAccRoleFromScheme)
	registerAccConfig("mattermost_group", testAccGroupMinimal, testAccGroupMaximal)
	registerAccConfig("mattermost_group_member", testAccGroupMaximal)
	registerAccConfigLicensed("config:LdapSettings.EnableSync", "mattermost_group_team",
		testAccGroupLinks)
	registerAccConfigLicensed("config:LdapSettings.EnableSync", "mattermost_group_channel",
		testAccGroupLinks)
}

// --- schemes and roles ---------------------------------------------------

const testAccSchemeMinimal = `
resource "mattermost_scheme" "test" {
  name         = "%[1]s"
  display_name = "%[2]s"
  scope        = "team"
}
`

const testAccSchemeMaximal = `
resource "mattermost_scheme" "test" {
  name         = "%[1]s-two"
  display_name = "%[2]s updated"
  description  = "Exercised by the acceptance suite."
  scope        = "team"
}
`

// testAccRoleFromScheme takes over one of the roles a scheme creates, which is
// the only role a test may safely rewrite: changing a built-in role would
// alter permissions for the whole server.
const testAccRoleFromScheme = `
resource "mattermost_scheme" "test" {
  name         = "%[1]s"
  display_name = "%[2]s"
  scope        = "team"
}

resource "mattermost_role" "test" {
  name        = mattermost_scheme.test.default_team_user_role
  permissions = ["create_post", "read_channel", "add_reaction"]
}
`

// TestAccScheme covers a permission scheme and the role it creates.
func TestAccScheme(t *testing.T) {
	requires(t, "CustomPermissionsSchemes")

	name := accName(t, "sch")
	display := "TF Acc Scheme"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkSchemeDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccSchemeMinimal, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_scheme.test", "scope", "team"),
					// Creating a scheme creates its roles.
					resource.TestCheckResourceAttrSet("mattermost_scheme.test",
						"default_team_admin_role"),
					resource.TestCheckResourceAttrSet("mattermost_scheme.test",
						"default_team_user_role"),
					resource.TestCheckResourceAttrSet("mattermost_scheme.test",
						"default_channel_admin_role"),
					resource.TestCheckResourceAttrSet("mattermost_scheme.test",
						"default_channel_user_role"),
				),
			},
			{
				Config: accConfig(testAccSchemeMaximal, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_scheme.test", "description",
						"Exercised by the acceptance suite."),
					resource.TestCheckResourceAttr("mattermost_scheme.test", "name", name+"-two"),
				),
			},
			{
				ResourceName:      "mattermost_scheme.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccRole covers rewriting the permissions of a scheme's role.
func TestAccRole(t *testing.T) {
	requires(t, "CustomPermissionsSchemes")

	name := accName(t, "sch")
	display := "TF Acc Scheme"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccRoleFromScheme, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_role.test", "permissions.#", "3"),
					resource.TestCheckTypeSetElemAttr("mattermost_role.test",
						"permissions.*", "create_post"),
					resource.TestCheckResourceAttr("mattermost_role.test", "scheme_managed", "true"),
					resource.TestCheckResourceAttr("mattermost_role.test", "built_in", "false"),
					resource.TestCheckResourceAttrSet("mattermost_role.test", "display_name"),
				),
			},
			{
				ResourceName:      "mattermost_role.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// --- groups --------------------------------------------------------------

const testAccGroupMinimal = `
resource "mattermost_group" "test" {
  display_name = "%[2]s"
  name         = "%[1]s"
}
`

const testAccGroupMaximal = `
resource "mattermost_user" "member" {
  username = "%[3]s"
  email    = "%[4]s"
  password = "%[5]s"
}

resource "mattermost_group" "test" {
  display_name = "%[2]s updated"
  name         = "%[1]s-two"
  description  = "Exercised by the acceptance suite."
  source       = "custom"
}

resource "mattermost_group_member" "test" {
  group_id = mattermost_group.test.id
  user_id  = mattermost_user.member.id
}
`

// TestAccGroup covers a custom group and its membership.
func TestAccGroup(t *testing.T) {
	name := accName(t, "grp")
	display := "TF Acc Group"
	username := accName(t, "u")
	email := accEmail(t, "u")
	password := accPassword()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkGroupDestroyed(t), checkGroupMemberDestroyed(t)),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccGroupMinimal, name, display, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_group.test", "display_name", display),
					resource.TestCheckResourceAttr("mattermost_group.test", "source", "custom"),
					resource.TestCheckResourceAttr("mattermost_group.test", "allow_reference", "true"),
					resource.TestCheckResourceAttr("mattermost_group.test", "has_syncables", "false"),
					resource.TestCheckResourceAttrSet("mattermost_group.test", "create_at"),
				),
			},
			{
				Config: accConfig(testAccGroupMaximal, name, display, username, email, password),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_group.test", "name", name+"-two"),
					resource.TestCheckResourceAttr("mattermost_group.test", "description",
						"Exercised by the acceptance suite."),
					resource.TestCheckResourceAttrPair("mattermost_group_member.test", "user_id",
						"mattermost_user.member", "id"),
				),
			},
			{
				ResourceName:      "mattermost_group.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "mattermost_group_member.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// --- group links ---------------------------------------------------------

const testAccGroupLinks = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Group link host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[1]s"
  display_name = "Group link host channel"
}

resource "mattermost_group" "test" {
  display_name = "%[2]s"
  name         = "%[1]s"
}

resource "mattermost_group_team" "test" {
  group_id     = mattermost_group.test.id
  target_id    = mattermost_team.host.id
  auto_add     = true
  scheme_admin = false
}

resource "mattermost_group_channel" "test" {
  group_id     = mattermost_group.test.id
  target_id    = mattermost_channel.host.id
  auto_add     = true
  scheme_admin = false

  depends_on = [mattermost_group_team.test]
}
`

// TestAccGroupLinks covers linking a group to a team and to a channel.
func TestAccGroupLinks(t *testing.T) {
	// Only a directory-synchronised group can be linked, so this needs a
	// server with LDAP synchronisation actually running, not merely licensed.
	requires(t, "config:LdapSettings.EnableSync")

	name := accName(t, "gl")
	display := "TF Acc Linked Group"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccGroupLinks, name, display),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_group_team.test", "auto_add", "true"),
					resource.TestCheckResourceAttr("mattermost_group_team.test",
						"scheme_admin", "false"),
					resource.TestCheckResourceAttr("mattermost_group_channel.test",
						"auto_add", "true"),
					resource.TestCheckResourceAttrSet("mattermost_group_team.test", "create_at"),
				),
			},
			{
				ResourceName:      "mattermost_group_team.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "mattermost_group_channel.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// --- destroy checks ------------------------------------------------------

func checkSchemeDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_scheme",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			scheme, _, err := c.GetScheme(ctx, rs.Primary.ID)
			if err != nil {
				return err
			}
			if scheme.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}

func checkGroupDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_group",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			group, _, err := c.GetGroup(ctx, rs.Primary.ID, "")
			if err != nil {
				return err
			}
			if group.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}

func checkGroupMemberDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_group_member",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			members, _, err := c.GetGroupMembers(ctx, rs.Primary.Attributes["group_id"])
			if err != nil {
				// The group itself is destroyed alongside the membership, so
				// its disappearance is the membership's too.
				return err
			}

			for _, u := range members.Members {
				if u != nil && u.Id == rs.Primary.Attributes["user_id"] {
					return nil
				}
			}

			return notFoundErr()
		})
}
