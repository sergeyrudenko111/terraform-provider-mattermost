package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// The acceptance suite creates real objects on a real server, and Terraform
// destroys them at the end of each test. That is not quite enough on its own:
// a run killed part-way through leaves whatever it had made, and Mattermost
// answers most deletes by archiving rather than by erasing, so the leftovers
// pile up run after run.
//
// The sweep below is the backstop. It runs at the end of every acceptance run,
// finds everything named with the suite's prefix, and removes it — permanently
// where the server permits that, and by archiving where it does not. It also
// picks up what earlier runs left, so a server that has been tested against
// for months does not accumulate a museum of dead teams.

// outgoingOAuthPageCap is the largest page the outgoing OAuth connection
// listing accepts.
const outgoingOAuthPageCap = 100

// sweepPrefixes are the name prefixes the suite gives everything it creates.
// The second covers the objects created directly by a diagnostic probe rather
// than through Terraform.
//
//nolint:gochecknoglobals // an immutable lookup table
var sweepPrefixes = []string{AccPrefix, "tfprobe"}

// sweepResult records what one sweep removed.
type sweepResult struct {
	// removed counts the objects the sweep disposed of, by kind.
	removed map[string]int
	// failures collects what could not be removed, so a sweep reports rather
	// than hides a problem.
	failures []string
}

// String renders the sweep for a log line.
func (r *sweepResult) String() string {
	if len(r.removed) == 0 && len(r.failures) == 0 {
		return "nothing left to clean up"
	}

	parts := make([]string, 0, len(r.removed))
	for _, kind := range sortedKeys(r.removed) {
		parts = append(parts, fmt.Sprintf("%d %s", r.removed[kind], kind))
	}

	out := "removed " + strings.Join(parts, ", ")
	if len(r.failures) > 0 {
		out += "; could not remove: " + strings.Join(r.failures, "; ")
	}

	return out
}

// note records a removal.
func (r *sweepResult) note(kind string) {
	if r.removed == nil {
		r.removed = map[string]int{}
	}
	r.removed[kind]++
}

// fail records something that could not be removed.
func (r *sweepResult) fail(kind, name string, err error) {
	// An object already gone is a successful removal by another name.
	if mmclient.Gone(err) {
		return
	}
	r.failures = append(r.failures, fmt.Sprintf("%s %q: %v", kind, name, err))
}

// isSwept reports whether a name belongs to the acceptance suite.
func isSwept(name string) bool {
	for _, prefix := range sweepPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}

	return false
}

// sweepAcceptanceObjects removes everything the suite has ever created on the
// server it is pointed at.
func sweepAcceptanceObjects(ctx context.Context, c *mmclient.Client) *sweepResult {
	result := &sweepResult{}

	// Whether the server will erase rather than archive is a configuration
	// setting, and it is off by default on anything but a sandbox.
	permanent := accRequirementMet("config:ServiceSettings.EnableAPITeamDeletion")
	permanentUsers := accRequirementMet("config:ServiceSettings.EnableAPIUserDeletion")

	// Integrations first: they hang off teams and channels, and a team that
	// is erased takes its integrations with it in a way that leaves the
	// listing endpoints briefly disagreeing with themselves.
	sweepWebhooks(ctx, c, result)
	sweepOAuthApps(ctx, c, result)
	sweepEmoji(ctx, c, result)
	sweepGroups(ctx, c, result)
	sweepSchemes(ctx, c, result)
	sweepTeams(ctx, c, result, permanent)
	sweepBots(ctx, c, result)
	sweepUsers(ctx, c, result, permanentUsers)
	sweepMailbox(ctx, result)

	return result
}

// sweepMailbox empties the mail catcher of everything the suite caused to be
// sent. Enabling SMTP so that the invitation tests can read a magic link also
// makes every account the suite creates generate a welcome mail, and those
// would otherwise pile up in a mailbox kept between runs.
func sweepMailbox(ctx context.Context, result *sweepResult) {
	if mailboxURL() == "" {
		return
	}

	var page struct {
		Messages []mailboxMessage `json:"messages"`
	}

	if err := mailboxGet(ctx, "/api/v1/messages?limit=500", &page); err != nil {
		result.fail("messages", "the mailbox listing", err)

		return
	}

	var ids []string

	for _, message := range page.Messages {
		for _, to := range message.To {
			if isSwept(to.Address) {
				ids = append(ids, message.ID)

				break
			}
		}
	}

	if len(ids) == 0 {
		return
	}

	if err := mailboxDelete(ctx, ids); err != nil {
		result.fail("messages", "the suite's mail", err)

		return
	}

	for range ids {
		result.note("messages")
	}
}

// sweepTeams archives or erases the suite's teams, and the slash commands that
// belong to them.
func sweepTeams(ctx context.Context, c *mmclient.Client, result *sweepResult, permanent bool) {
	teams, err := listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Team, error) {
		found, _, err := c.GetAllTeams(ctx, "", page, perPage)

		return found, err
	})
	if err != nil {
		result.fail("teams", "listing", err)

		return
	}

	for _, team := range teams {
		if team == nil || !isSwept(team.Name) {
			continue
		}

		// A team's commands outlive an archived team, so they go first.
		sweepCommandsForTeam(ctx, c, team.Id, result)

		switch {
		case permanent:
			if _, err := c.PermanentDeleteTeam(ctx, team.Id); err != nil {
				result.fail("team", team.Name, err)

				continue
			}
			result.note("teams erased")
		case team.DeleteAt == 0:
			if _, err := c.SoftDeleteTeam(ctx, team.Id); err != nil {
				result.fail("team", team.Name, err)

				continue
			}
			result.note("teams archived")
		}
	}
}

// sweepCommandsForTeam removes the slash commands of one team.
func sweepCommandsForTeam(
	ctx context.Context, c *mmclient.Client, teamID string, result *sweepResult,
) {
	commands, _, err := c.ListCommands(ctx, teamID, true)
	if err != nil {
		// A team that is already gone has no commands to remove.
		if !mmclient.Gone(err) {
			result.fail("commands", teamID, err)
		}

		return
	}

	for _, command := range commands {
		if command == nil {
			continue
		}
		if _, err := c.DeleteCommand(ctx, command.Id); err != nil {
			result.fail("command", command.Trigger, err)

			continue
		}
		result.note("commands")
	}
}

// sweepUsers deactivates or erases the suite's user accounts.
func sweepUsers(ctx context.Context, c *mmclient.Client, result *sweepResult, permanent bool) {
	users, err := listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.User, error) {
		found, _, err := c.GetUsers(ctx, page, perPage, "")

		return found, err
	})
	if err != nil {
		result.fail("users", "listing", err)

		return
	}

	for _, user := range users {
		if user == nil || !isSwept(user.Username) {
			continue
		}

		switch {
		case permanent:
			if _, err := c.PermanentDeleteUser(ctx, user.Id); err != nil {
				result.fail("user", user.Username, err)

				continue
			}
			result.note("users erased")
		case user.DeleteAt == 0:
			if _, err := c.DeleteUser(ctx, user.Id); err != nil {
				result.fail("user", user.Username, err)

				continue
			}
			result.note("users deactivated")
		}
	}
}

// sweepBots disables the suite's bots. Mattermost has no delete for a bot, so
// the account behind it is what sweepUsers then disposes of.
func sweepBots(ctx context.Context, c *mmclient.Client, result *sweepResult) {
	bots, err := listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Bot, error) {
		found, _, err := c.GetBotsIncludeDeleted(ctx, page, perPage, "")

		return found, err
	})
	if err != nil {
		result.fail("bots", "listing", err)

		return
	}

	for _, bot := range bots {
		if bot == nil || !isSwept(bot.Username) || bot.DeleteAt != 0 {
			continue
		}
		if _, _, err := c.DisableBot(ctx, bot.UserId); err != nil {
			result.fail("bot", bot.Username, err)

			continue
		}
		result.note("bots disabled")
	}
}

// sweepWebhooks removes the suite's incoming and outgoing webhooks.
func sweepWebhooks(ctx context.Context, c *mmclient.Client, result *sweepResult) {
	incoming, err := listAll(ctx,
		func(ctx context.Context, page, perPage int) ([]*model.IncomingWebhook, error) {
			found, _, err := c.GetIncomingWebhooks(ctx, page, perPage, "")

			return found, err
		})
	if err != nil {
		result.fail("incoming webhooks", "listing", err)
	}

	for _, hook := range incoming {
		if hook == nil || !isSwept(hook.DisplayName) {
			continue
		}
		if _, err := c.DeleteIncomingWebhook(ctx, hook.Id); err != nil {
			result.fail("incoming webhook", hook.DisplayName, err)

			continue
		}
		result.note("incoming webhooks")
	}

	outgoing, err := listAll(ctx,
		func(ctx context.Context, page, perPage int) ([]*model.OutgoingWebhook, error) {
			found, _, err := c.GetOutgoingWebhooks(ctx, page, perPage, "")

			return found, err
		})
	if err != nil {
		result.fail("outgoing webhooks", "listing", err)
	}

	for _, hook := range outgoing {
		if hook == nil || !isSwept(hook.DisplayName) {
			continue
		}
		if _, err := c.DeleteOutgoingWebhook(ctx, hook.Id); err != nil {
			result.fail("outgoing webhook", hook.DisplayName, err)

			continue
		}
		result.note("outgoing webhooks")
	}
}

// sweepOAuthApps removes the suite's OAuth applications and outgoing OAuth
// connections.
func sweepOAuthApps(ctx context.Context, c *mmclient.Client, result *sweepResult) {
	apps, err := listAll(ctx,
		func(ctx context.Context, page, perPage int) ([]*model.OAuthApp, error) {
			found, _, err := c.GetOAuthApps(ctx, page, perPage)

			return found, err
		})
	if err != nil {
		// An unlicensed or disabled OAuth service provider has no apps to
		// sweep, and says so rather than answering with an empty list.
		if !mmclient.Unauthorized(err) && !mmclient.NotLicensed(err) {
			result.fail("oauth apps", "listing", err)
		}
	}

	for _, app := range apps {
		if app == nil || !isSwept(app.Name) {
			continue
		}
		if _, err := c.DeleteOAuthApp(ctx, app.Id); err != nil {
			result.fail("oauth app", app.Name, err)

			continue
		}
		result.note("oauth apps")
	}

	// This endpoint caps its page at 100 where the rest of the API allows 200,
	// and answers 400 rather than clamping.
	connections, _, err := c.GetOutgoingOAuthConnections(ctx,
		model.OutgoingOAuthConnectionGetConnectionsFilter{Limit: outgoingOAuthPageCap})
	if err != nil {
		if !mmclient.Unauthorized(err) && !mmclient.NotLicensed(err) {
			result.fail("outgoing oauth connections", "listing", err)
		}

		return
	}

	for _, connection := range connections {
		if connection == nil || !isSwept(connection.Name) {
			continue
		}
		if _, err := c.DeleteOutgoingOAuthConnection(ctx, connection.Id); err != nil {
			result.fail("outgoing oauth connection", connection.Name, err)

			continue
		}
		result.note("outgoing oauth connections")
	}
}

// sweepEmoji removes the suite's custom emoji.
func sweepEmoji(ctx context.Context, c *mmclient.Client, result *sweepResult) {
	emojis, err := listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Emoji, error) {
		found, _, err := c.GetEmojiList(ctx, page, perPage)

		return found, err
	})
	if err != nil {
		if !mmclient.NotLicensed(err) {
			result.fail("emoji", "listing", err)
		}

		return
	}

	for _, emoji := range emojis {
		// Emoji names cannot hold a dash, so the suite names them with an
		// underscore after the prefix.
		if emoji == nil || !strings.HasPrefix(emoji.Name, AccPrefix) {
			continue
		}
		if _, err := c.DeleteEmoji(ctx, emoji.Id); err != nil {
			result.fail("emoji", emoji.Name, err)

			continue
		}
		result.note("emoji")
	}
}

// sweepGroups removes the suite's custom groups.
func sweepGroups(ctx context.Context, c *mmclient.Client, result *sweepResult) {
	groups, _, err := c.GetGroups(ctx, model.GroupSearchOpts{
		Source:   model.GroupSourceCustom,
		PageOpts: &model.PageOpts{Page: 0, PerPage: perPage},
	})
	if err != nil {
		if !mmclient.NotLicensed(err) {
			result.fail("groups", "listing", err)
		}

		return
	}

	for _, group := range groups {
		if group == nil || group.DeleteAt != 0 || !isSwept(model.SafeDereference(group.Name)) {
			continue
		}
		if _, _, err := c.DeleteGroup(ctx, group.Id); err != nil {
			result.fail("group", model.SafeDereference(group.Name), err)

			continue
		}
		result.note("groups")
	}
}

// sweepSchemes removes the suite's permission schemes.
func sweepSchemes(ctx context.Context, c *mmclient.Client, result *sweepResult) {
	for _, scope := range []string{model.SchemeScopeTeam, model.SchemeScopeChannel} {
		schemes, err := listAll(ctx,
			func(ctx context.Context, page, perPage int) ([]*model.Scheme, error) {
				found, _, err := c.GetSchemes(ctx, scope, page, perPage)

				return found, err
			})
		if err != nil {
			if !mmclient.NotLicensed(err) {
				result.fail("schemes", scope, err)
			}

			continue
		}

		for _, scheme := range schemes {
			if scheme == nil || scheme.DeleteAt != 0 || !isSwept(scheme.Name) {
				continue
			}
			if _, err := c.DeleteScheme(ctx, scheme.Id); err != nil {
				result.fail("scheme", scheme.Name, err)

				continue
			}
			result.note("schemes")
		}
	}
}

// TestSweepLeftovers removes everything the acceptance suite has created on
// the server, including what earlier runs left behind.
//
// It runs as part of an ordinary acceptance run — TestMain sweeps once the
// tests are done — and can be invoked on its own to tidy up after a run that
// was interrupted:
//
//	make clean-sandbox
func TestSweepLeftovers(t *testing.T) {
	skipUnlessAcceptance(t)

	client := testAccClient(t)
	primeServerFacts(t)

	result := sweepAcceptanceObjects(context.Background(), client)
	t.Logf("sweep: %s", result)

	if len(result.failures) > 0 {
		t.Errorf("the sweep could not remove everything: %s", strings.Join(result.failures, "; "))
	}
}
