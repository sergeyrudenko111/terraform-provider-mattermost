package provider

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccConfig("mattermost_scheduled_post",
		testAccScheduledPostMinimal, testAccScheduledPostMaximal)
	registerAccConfig("mattermost_job", testAccJob)
	registerAccConfigLicensed("config:LdapSettings.EnableSync", "mattermost_ldap_group_link",
		testAccLDAPGroupLink)
	registerAccConfigLicensed("DataRetention", "mattermost_data_retention_policy",
		testAccRetentionMinimal, testAccRetentionMaximal)
	registerAccConfigLicensed("config:ConnectedWorkspacesSettings.EnableSharedChannels",
		"mattermost_remote_cluster", testAccRemoteClusterMinimal, testAccRemoteClusterMaximal)
	registerAccConfigLicensed("config:ConnectedWorkspacesSettings.EnableSharedChannels",
		"mattermost_shared_channel_remote", testAccSharedChannel)
}

// --- scheduled posts -----------------------------------------------------

const testAccScheduledPostFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Scheduled post host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Scheduled post host channel"
}
`

const testAccScheduledPostMinimal = testAccScheduledPostFixtures + `
resource "mattermost_scheduled_post" "test" {
  channel_id   = mattermost_channel.host.id
  message      = "Queued by the acceptance suite."
  scheduled_at = "%[3]s"
}
`

const testAccScheduledPostMaximal = testAccScheduledPostFixtures + `
resource "mattermost_post" "root" {
  channel_id = mattermost_channel.host.id
  message    = "A thread to reply into."
}

resource "mattermost_scheduled_post" "test" {
  channel_id   = mattermost_channel.host.id
  message      = "Queued by the acceptance suite, as a reply."
  scheduled_at = "%[3]s"
  root_id      = mattermost_post.root.id
}
`

// TestAccScheduledPost covers queueing a message for later, editing it, and
// withdrawing it.
func TestAccScheduledPost(t *testing.T) {
	team := accName(t, "t")
	channel := accName(t, "c")

	// Far enough ahead that the post cannot fire mid-test and disappear.
	when := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccScheduledPostMinimal, team, channel, when),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_scheduled_post.test", "message",
						"Queued by the acceptance suite."),
					resource.TestCheckResourceAttr("mattermost_scheduled_post.test", "scheduled_at",
						when),
					resource.TestCheckResourceAttrSet("mattermost_scheduled_post.test", "user_id"),
					resource.TestCheckNoResourceAttr("mattermost_scheduled_post.test",
						"processed_at"),
				),
			},
			{
				Config: accConfig(testAccScheduledPostMaximal, team, channel, when),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_scheduled_post.test", "message",
						"Queued by the acceptance suite, as a reply."),
					resource.TestCheckResourceAttrPair("mattermost_scheduled_post.test", "root_id",
						"mattermost_post.root", "id"),
				),
			},
		},
	})
}

// --- jobs ----------------------------------------------------------------

const testAccJob = `
resource "mattermost_job" "test" {
  type = "%[1]s"

  data = {
    exercised_by = "terraform"
  }
}
`

// TestAccJob covers queueing a background job.
//
// The kind of job matters: it has to be one the server will accept whatever
// its licence, and `plugins` — the job that reconciles installed plugins — is
// the one that always exists.
func TestAccJob(t *testing.T) {
	skipUnlessAcceptance(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccJob, "plugins"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_job.test", "type", "plugins"),
					resource.TestCheckResourceAttrSet("mattermost_job.test", "status"),
					resource.TestCheckResourceAttrSet("mattermost_job.test", "create_at"),
					resource.TestCheckResourceAttr("mattermost_job.test", "data.exercised_by",
						"terraform"),
				),
			},
			{
				ResourceName:      "mattermost_job.test",
				ImportState:       true,
				ImportStateVerify: true,
				// An import has no configuration to say which parameters are
				// managed, and a job's progress moves while the test runs.
				ImportStateVerifyIgnore: []string{"data", "status", "progress", "start_at"},
			},
		},
	})
}

// --- LDAP group links ----------------------------------------------------

const testAccLDAPGroupLink = `
resource "mattermost_ldap_group_link" "test" {
  dn = "%[1]s"
}
`

// TestAccLDAPGroupLink covers bringing a directory group into Mattermost.
//
// It needs a real directory, and a group in it: MATTERMOST_LDAP_GROUP_DN names
// the one to link.
func TestAccLDAPGroupLink(t *testing.T) {
	requires(t, "config:LdapSettings.EnableSync")
	requires(t, "acc:ldap_group_dn")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccLDAPGroupLink, accLDAPGroupDN()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("mattermost_ldap_group_link.test", "id"),
					resource.TestCheckResourceAttrSet("mattermost_ldap_group_link.test",
						"display_name"),
					resource.TestCheckResourceAttrSet("mattermost_ldap_group_link.test",
						"remote_id"),
				),
			},
		},
	})
}

// --- data retention ------------------------------------------------------

const testAccRetentionFixtures = `
resource "mattermost_team" "host" {
  name         = "%[1]s"
  display_name = "Retention host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[2]s"
  display_name = "Retention host channel"
}
`

const testAccRetentionMinimal = testAccRetentionFixtures + `
resource "mattermost_data_retention_policy" "test" {
  display_name = "Acceptance retention policy"
}
`

const testAccRetentionMaximal = testAccRetentionFixtures + `
resource "mattermost_data_retention_policy" "test" {
  display_name       = "Acceptance retention policy updated"
  post_duration_days = 365
  team_ids           = [mattermost_team.host.id]
  channel_ids        = [mattermost_channel.host.id]
}
`

// TestAccRetentionPolicy covers a granular retention policy.
func TestAccRetentionPolicy(t *testing.T) {
	requires(t, "DataRetention")

	team := accName(t, "t")
	channel := accName(t, "c")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkRetentionPolicyDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccRetentionMinimal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_data_retention_policy.test",
						"display_name", "Acceptance retention policy"),
					resource.TestCheckNoResourceAttr("mattermost_data_retention_policy.test",
						"post_duration_days"),
				),
			},
			{
				Config: accConfig(testAccRetentionMaximal, team, channel),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_data_retention_policy.test",
						"post_duration_days", "365"),
					resource.TestCheckResourceAttr("mattermost_data_retention_policy.test",
						"team_ids.#", "1"),
					resource.TestCheckResourceAttr("mattermost_data_retention_policy.test",
						"channel_ids.#", "1"),
				),
			},
			{
				ResourceName:      "mattermost_data_retention_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func checkRetentionPolicyDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_data_retention_policy",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			_, _, err := c.GetDataRetentionPolicyByID(ctx, rs.Primary.ID)

			return err
		})
}

// --- connected deployments -----------------------------------------------

const testAccRemoteClusterFixtures = `
resource "mattermost_team" "host" {
  name         = "%[3]s"
  display_name = "Shared channel host team"
}
`

const testAccRemoteClusterMinimal = testAccRemoteClusterFixtures + `
resource "mattermost_remote_cluster" "test" {
  name            = "%[1]s"
  password        = "%[2]s"
  default_team_id = mattermost_team.host.id
}
`

const testAccRemoteClusterMaximal = testAccRemoteClusterFixtures + `
resource "mattermost_remote_cluster" "test" {
  name            = "%[1]s"
  password        = "%[2]s"
  display_name    = "Acceptance connection"
  default_team_id = mattermost_team.host.id
}
`

const testAccSharedChannel = `
resource "mattermost_team" "host" {
  name         = "%[3]s"
  display_name = "Shared channel host team"
}

resource "mattermost_channel" "host" {
  team_id      = mattermost_team.host.id
  name         = "%[3]s"
  display_name = "Shared channel host channel"
}

resource "mattermost_remote_cluster" "test" {
  name            = "%[1]s"
  password        = "%[2]s"
  default_team_id = mattermost_team.host.id
}

resource "mattermost_shared_channel_remote" "test" {
  remote_id  = mattermost_remote_cluster.test.id
  channel_id = mattermost_channel.host.id
}
`

// TestAccRemoteCluster covers a connection to another deployment.
func TestAccRemoteCluster(t *testing.T) {
	requires(t, "config:ConnectedWorkspacesSettings.EnableSharedChannels")

	name := accName(t, "rc")
	team := accName(t, "t")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkRemoteClusterDestroyed(t),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccRemoteClusterMinimal, name, accPassword(), team),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_remote_cluster.test", "name", name),
					// The invitation exists only in the create response.
					resource.TestCheckResourceAttrSet("mattermost_remote_cluster.test", "invite"),
					resource.TestCheckResourceAttrSet("mattermost_remote_cluster.test", "creator_id"),
				),
			},
			{
				Config: accConfig(testAccRemoteClusterMaximal, name, accPassword(), team),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_remote_cluster.test",
						"display_name", "Acceptance connection"),
					resource.TestCheckResourceAttrPair("mattermost_remote_cluster.test",
						"default_team_id", "mattermost_team.host", "id"),
				),
			},
			{
				ResourceName:      "mattermost_remote_cluster.test",
				ImportState:       true,
				ImportStateVerify: true,
				// Neither secret survives a round trip through the API.
				ImportStateVerifyIgnore: []string{"password", "invite"},
			},
		},
	})
}

// TestAccSharedChannelRemote covers offering a channel to a connected
// deployment.
func TestAccSharedChannelRemote(t *testing.T) {
	requires(t, "config:ConnectedWorkspacesSettings.EnableSharedChannels")

	name := accName(t, "rc")
	team := accName(t, "t")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccSharedChannel, name, accPassword(), team),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("mattermost_shared_channel_remote.test",
						"channel_id", "mattermost_channel.host", "id"),
					resource.TestCheckResourceAttrPair("mattermost_shared_channel_remote.test",
						"remote_id", "mattermost_remote_cluster.test", "id"),
				),
			},
			{
				ResourceName:      "mattermost_shared_channel_remote.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func checkRemoteClusterDestroyed(t *testing.T) resource.TestCheckFunc {
	t.Helper()

	return checkDestroyed(t, "mattermost_remote_cluster",
		func(ctx context.Context, c *mmclient.Client, rs *terraform.ResourceState) error {
			cluster, _, err := c.GetRemoteCluster(ctx, rs.Primary.ID)
			if err != nil {
				return err
			}
			if cluster.DeleteAt != 0 {
				return notFoundErr()
			}

			return nil
		})
}
