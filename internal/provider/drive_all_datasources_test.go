package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
)

// Every data source the provider offers is read here against a stand-in
// server. The point is not to check what each one reports — the tests above
// and the acceptance suite do that — but to make sure that every lookup and
// listing the provider declares actually runs: a closure that names the wrong
// endpoint, or hands back the wrong shape, fails here rather than in front of
// somebody's plan.

// dataSourceCase is one data source, the inputs it needs, and what the
// stand-in server should answer.
type dataSourceCase struct {
	// newDataSource builds it.
	newDataSource func() datasource.DataSource
	// inputs are the attributes the configuration sets.
	inputs map[string]any
	// routes are the endpoints it is expected to call.
	routes map[string]mockRoute
}

// Canned objects the cases answer with.
//
//nolint:gochecknoglobals // immutable fixtures shared by the cases below
var (
	fixtureTeam = map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
		"type": "O", "create_at": 1, "update_at": 1,
	}
	fixtureChannel = map[string]any{
		"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"name": "c", "display_name": "C", "type": "O", "create_at": 1, "update_at": 1,
	}
	fixtureUser = map[string]any{
		"id": "user00000000000000000000aa", "username": "acc", "email": "a@example.com",
		"roles": "system_user", "create_at": 1, "update_at": 1,
	}
	fixtureBot = map[string]any{
		"user_id": "bot000000000000000000000aa", "username": "b", "create_at": 1,
		"update_at": 1,
	}
	fixtureScheme = map[string]any{
		"id": "scheme00000000000000000000", "name": "s", "display_name": "S",
		"scope": "team", "create_at": 1, "update_at": 1,
	}
	fixtureRole = map[string]any{
		"id": "role0000000000000000000000", "name": "system_user",
		"permissions": []string{"create_post"}, "built_in": true,
		"create_at": 1, "update_at": 1,
	}
	fixtureGroup = map[string]any{
		"id": "group0000000000000000000a", "name": "g", "display_name": "G",
		"source": "custom", "allow_reference": true, "create_at": 1, "update_at": 1,
	}
	fixtureEmoji = map[string]any{
		"id": "emoji0000000000000000000aa"[:26], "name": "e",
		"creator_id": "user00000000000000000000aa", "create_at": 1, "update_at": 1,
	}
	fixtureIncoming = map[string]any{
		"id": "hook00000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"display_name": "H", "create_at": 1, "update_at": 1,
	}
	fixtureOutgoing = map[string]any{
		"id": "hook00000000000000000000bb", "team_id": "team00000000000000000000aa",
		"display_name": "H", "create_at": 1, "update_at": 1,
	}
	fixtureCommand = map[string]any{
		"id": "cmd000000000000000000000aa", "team_id": "team00000000000000000000aa",
		"trigger": "go", "url": "https://example.com", "method": "P",
		"create_at": 1, "update_at": 1,
	}
	fixtureOAuthApp = map[string]any{
		"id": "app000000000000000000000aa", "name": "A", "homepage": "https://example.com",
		"create_at": 1, "update_at": 1,
	}
)

// dataSourceCases lists every data source the provider offers.
func dataSourceCases() map[string]dataSourceCase {
	return map[string]dataSourceCase{
		"mattermost_me": {
			newDataSource: NewMeDataSource,
			routes:        map[string]mockRoute{"GET /users/me": {body: fixtureUser}},
		},
		"mattermost_team": {
			newDataSource: NewTeamDataSource,
			inputs:        map[string]any{"id": "team00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /teams/team00000000000000000000aa": {body: fixtureTeam},
			},
		},
		"mattermost_teams": {
			newDataSource: NewTeamsDataSource,
			routes:        map[string]mockRoute{"GET /teams": {body: []any{fixtureTeam}}},
		},
		"mattermost_channel": {
			newDataSource: NewChannelDataSource,
			inputs:        map[string]any{"id": "chan00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /channels/chan00000000000000000000aa": {body: fixtureChannel},
			},
		},
		"mattermost_channels": {
			newDataSource: NewChannelsDataSource,
			routes: map[string]mockRoute{
				// The whole-server listing carries each channel's team data
				// alongside it, which the provider unwraps.
				"GET /channels": {body: []any{fixtureChannel}},
			},
		},
		"mattermost_user": {
			newDataSource: NewUserDataSource,
			inputs:        map[string]any{"id": "user00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /users/user00000000000000000000aa": {body: fixtureUser},
			},
		},
		"mattermost_users": {
			newDataSource: NewUsersDataSource,
			routes:        map[string]mockRoute{"GET /users": {body: []any{fixtureUser}}},
		},
		"mattermost_users in a team": {
			newDataSource: NewUsersDataSource,
			inputs:        map[string]any{"team_id": "team00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /users": {body: []any{fixtureUser}},
			},
		},
		"mattermost_bot": {
			newDataSource: NewBotDataSource,
			inputs:        map[string]any{"id": "bot000000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /bots/bot000000000000000000000aa": {body: fixtureBot},
			},
		},
		"mattermost_bots": {
			newDataSource: NewBotsDataSource,
			routes:        map[string]mockRoute{"GET /bots": {body: []any{fixtureBot}}},
		},
		"mattermost_scheme": {
			newDataSource: NewSchemeDataSource,
			inputs:        map[string]any{"id": "scheme00000000000000000000"},
			routes: map[string]mockRoute{
				"GET /schemes/scheme00000000000000000000": {body: fixtureScheme},
			},
		},
		"mattermost_schemes": {
			newDataSource: NewSchemesDataSource,
			inputs:        map[string]any{"scope": "team"},
			routes:        map[string]mockRoute{"GET /schemes": {body: []any{fixtureScheme}}},
		},
		"mattermost_schemes of every scope": {
			newDataSource: NewSchemesDataSource,
			routes:        map[string]mockRoute{"GET /schemes": {body: []any{fixtureScheme}}},
		},
		"mattermost_role": {
			newDataSource: NewRoleDataSource,
			inputs:        map[string]any{"name": "system_user"},
			routes: map[string]mockRoute{
				"GET /roles/name/system_user": {body: fixtureRole},
			},
		},
		"mattermost_roles": {
			newDataSource: NewRolesDataSource,
			routes:        map[string]mockRoute{"GET /roles": {body: []any{fixtureRole}}},
		},
		"mattermost_group": {
			newDataSource: NewGroupDataSource,
			inputs:        map[string]any{"id": "group0000000000000000000a"},
			routes: map[string]mockRoute{
				"GET /groups/group0000000000000000000a": {body: fixtureGroup},
			},
		},
		"mattermost_groups": {
			newDataSource: NewGroupsDataSource,
			inputs:        map[string]any{"source": "custom"},
			routes:        map[string]mockRoute{"GET /groups": {body: []any{fixtureGroup}}},
		},
		"mattermost_emoji": {
			newDataSource: NewEmojiDataSource,
			inputs:        map[string]any{"name": "e"},
			routes:        map[string]mockRoute{"GET /emoji/name/e": {body: fixtureEmoji}},
		},
		"mattermost_emojis": {
			newDataSource: NewEmojisDataSource,
			routes:        map[string]mockRoute{"GET /emoji": {body: []any{fixtureEmoji}}},
		},
		"mattermost_incoming_webhook": {
			newDataSource: NewIncomingWebhookDataSource,
			inputs:        map[string]any{"id": "hook00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /hooks/incoming/hook00000000000000000000aa": {body: fixtureIncoming},
			},
		},
		"mattermost_incoming_webhooks": {
			newDataSource: NewIncomingWebhooksDataSource,
			routes: map[string]mockRoute{
				"GET /hooks/incoming": {body: []any{fixtureIncoming}},
			},
		},
		"mattermost_incoming_webhooks in a team": {
			newDataSource: NewIncomingWebhooksDataSource,
			inputs:        map[string]any{"team_id": "team00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /hooks/incoming": {body: []any{fixtureIncoming}},
			},
		},
		"mattermost_outgoing_webhook": {
			newDataSource: NewOutgoingWebhookDataSource,
			inputs:        map[string]any{"id": "hook00000000000000000000bb"},
			routes: map[string]mockRoute{
				"GET /hooks/outgoing/hook00000000000000000000bb": {body: fixtureOutgoing},
			},
		},
		"mattermost_outgoing_webhooks": {
			newDataSource: NewOutgoingWebhooksDataSource,
			routes: map[string]mockRoute{
				"GET /hooks/outgoing": {body: []any{fixtureOutgoing}},
			},
		},
		"mattermost_outgoing_webhooks in a team": {
			newDataSource: NewOutgoingWebhooksDataSource,
			inputs:        map[string]any{"team_id": "team00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /hooks/outgoing": {body: []any{fixtureOutgoing}},
			},
		},
		"mattermost_command": {
			newDataSource: NewCommandDataSource,
			inputs:        map[string]any{"id": "cmd000000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /commands/cmd000000000000000000000aa": {body: fixtureCommand},
			},
		},
		"mattermost_commands": {
			newDataSource: NewCommandsDataSource,
			inputs:        map[string]any{"team_id": "team00000000000000000000aa"},
			routes:        map[string]mockRoute{"GET /commands": {body: []any{fixtureCommand}}},
		},
		"mattermost_oauth_app": {
			newDataSource: NewOAuthAppDataSource,
			inputs:        map[string]any{"id": "app000000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /oauth/apps/app000000000000000000000aa": {body: fixtureOAuthApp},
			},
		},
		"mattermost_oauth_apps": {
			newDataSource: NewOAuthAppsDataSource,
			routes:        map[string]mockRoute{"GET /oauth/apps": {body: []any{fixtureOAuthApp}}},
		},
		"mattermost_config": {
			newDataSource: NewConfigDataSource,
			routes: map[string]mockRoute{
				"GET /config": {body: map[string]any{"TeamSettings": map[string]any{}}},
			},
		},
		"mattermost_license": {
			newDataSource: NewLicenseDataSource,
			routes: map[string]mockRoute{
				"GET /license/client": {body: map[string]any{"IsLicensed": "true", "Id": "l"}},
			},
		},
		"mattermost_server": {
			newDataSource: NewServerDataSource,
			routes: map[string]mockRoute{
				"GET /system/ping": {body: statusOK},
			},
		},
		"mattermost_plugins": {
			newDataSource: NewPluginsDataSource,
			routes: map[string]mockRoute{
				"GET /plugins": {body: map[string]any{
					"active": []any{map[string]any{"id": "p", "name": "P"}},
					"inactive": []any{
						map[string]any{"id": "q", "name": "Q"},
					},
				}},
			},
		},
		"mattermost_team_members": {
			newDataSource: NewTeamMembersDataSource,
			inputs:        map[string]any{"team_id": "team00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /teams/team00000000000000000000aa/members": {body: []any{
					map[string]any{
						"team_id": "team00000000000000000000aa",
						"user_id": "user00000000000000000000aa", "roles": "team_user",
					},
				}},
			},
		},
		"mattermost_channel_members": {
			newDataSource: NewChannelMembersDataSource,
			inputs:        map[string]any{"channel_id": "chan00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /channels/chan00000000000000000000aa/members": {body: []any{
					map[string]any{
						"channel_id": "chan00000000000000000000aa",
						"user_id":    "user00000000000000000000aa", "roles": "channel_user",
					},
				}},
			},
		},
		"mattermost_preferences": {
			newDataSource: NewPreferencesDataSource,
			inputs:        map[string]any{"user_id": "user00000000000000000000aa"},
			routes: map[string]mockRoute{
				"GET /users/user00000000000000000000aa/preferences": {body: []any{
					map[string]any{
						"user_id": "user00000000000000000000aa", "category": "c",
						"name": "n", "value": "v",
					},
				}},
			},
		},
	}
}

// TestDriveEveryDataSource reads every data source against a stand-in server.
func TestDriveEveryDataSource(t *testing.T) {
	t.Parallel()

	for name, tc := range dataSourceCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			mock := newMockServer(t, tc.routes)
			d := newDataDriver(t, tc.newDataSource, mock.client(t))

			_, diags := d.read(tc.inputs)
			requireNoError(t, "reading "+name, diags)
		})
	}
}

// TestEveryDataSourceIsDriven checks that the table above has not fallen
// behind the provider, so a new data source cannot arrive untested.
func TestEveryDataSourceIsDriven(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	covered := map[string]bool{}

	for _, tc := range dataSourceCases() {
		resp := &datasource.MetadataResponse{}
		tc.newDataSource().Metadata(ctx,
			datasource.MetadataRequest{ProviderTypeName: "mattermost"}, resp)
		covered[resp.TypeName] = true
	}

	for _, newDataSource := range providerDataSources() {
		resp := &datasource.MetadataResponse{}
		newDataSource().Metadata(ctx,
			datasource.MetadataRequest{ProviderTypeName: "mattermost"}, resp)

		if !covered[resp.TypeName] {
			t.Errorf("%s is not driven against the stand-in server; add it to "+
				"dataSourceCases", resp.TypeName)
		}
	}
}
