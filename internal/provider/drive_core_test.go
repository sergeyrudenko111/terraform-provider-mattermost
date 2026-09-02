package provider

import (
	"maps"
	"strings"
	"testing"
)

// The resources below are covered against a live server by the acceptance
// suite. Driving them against a stand-in as well means `make test` — which
// needs no credentials and no server — still executes them, so a mistake shows
// up on a laptop rather than only on whoever next runs the acceptance suite.

func TestDriveTeam(t *testing.T) {
	t.Parallel()

	team := map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
		"type": "O", "email": "a@example.com", "invite_id": "inv",
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}

	invite := map[string]any{}
	maps.Copy(invite, team)
	invite["type"] = "I"

	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams":                                   {body: team},
		"GET /teams/team00000000000000000000aa":         {body: team},
		"PUT /teams/team00000000000000000000aa":         {body: team},
		"PUT /teams/team00000000000000000000aa/privacy": {body: invite},
		"DELETE /teams/team00000000000000000000aa":      {body: statusOK},
	})

	d := newDriver(t, NewTeamResource, mock.client(t))

	state, diags := d.create(map[string]any{"name": "acme", "display_name": "Acme"})
	requireNoError(t, "creating the team", diags)

	// The email is the server's to choose, and is reported rather than sent.
	if got := d.attr(state, "email"); got != "a@example.com" {
		t.Errorf("email = %v, want the address the server chose", got)
	}

	state, diags = d.read(state)
	requireNoError(t, "reading the team", diags)

	// Changing the privacy goes through its own endpoint, not the update.
	state, diags = d.update(state, map[string]any{
		"id": "team00000000000000000000aa", "name": "acme",
		"display_name": "Acme", "type": "I",
	})
	requireNoError(t, "making the team invite-only", diags)

	if !mock.asked("PUT /teams/team00000000000000000000aa/privacy") {
		t.Error("changing the type should use the privacy endpoint")
	}
	if got := d.attr(state, "type"); got != "I" {
		t.Errorf("type = %v, want I", got)
	}

	requireNoError(t, "destroying the team", d.destroy(state))
}

func TestDriveTeamAppliesASchemeAfterCreation(t *testing.T) {
	t.Parallel()

	team := map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
		"type": "O", "scheme_id": "scheme00000000000000000000",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams": {body: team},
		"PUT /teams/team00000000000000000000aa/scheme": {body: statusOK},
		"GET /teams/team00000000000000000000aa":        {body: team},
	})

	d := newDriver(t, NewTeamResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "acme", "display_name": "Acme", "scheme_id": "scheme00000000000000000000",
	})
	requireNoError(t, "creating the team with a scheme", diags)

	// A scheme is not part of the create payload, so it is applied after and
	// the team read back.
	if !mock.asked("PUT /teams/team00000000000000000000aa/scheme") {
		t.Error("a configured scheme should be applied after the team is made")
	}
	if got := d.attr(state, "scheme_id"); got != "scheme00000000000000000000" {
		t.Errorf("scheme_id = %v, want the scheme that was applied", got)
	}
}

func TestDriveTeamSeesAnArchivedTeamAsGone(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams/team00000000000000000000aa": {body: map[string]any{
			"id": "team00000000000000000000aa", "name": "acme",
			"display_name": "Acme", "type": "O", "delete_at": 99,
		}},
	})

	d := newDriver(t, NewTeamResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading an archived team", diags)

	if !after.Raw.IsNull() {
		t.Error("an archived team should be dropped from state")
	}
}

func TestDriveChannel(t *testing.T) {
	t.Parallel()

	channel := map[string]any{
		"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"name": "town-square", "display_name": "Town Square", "type": "O",
		"header": "h", "purpose": "p", "creator_id": "user00000000000000000000aa",
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}

	private := map[string]any{}
	maps.Copy(private, channel)
	private["type"] = "P"

	mock := newMockServer(t, map[string]mockRoute{
		"POST /channels": {body: channel},
		"GET /channels/chan00000000000000000000aa":         {body: channel},
		"PUT /channels/chan00000000000000000000aa/patch":   {body: channel},
		"PUT /channels/chan00000000000000000000aa/privacy": {body: private},
		"DELETE /channels/chan00000000000000000000aa":      {body: statusOK},
	})

	d := newDriver(t, NewChannelResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"team_id": "team00000000000000000000aa", "name": "town-square",
		"display_name": "Town Square", "header": "h", "purpose": "p",
	})
	requireNoError(t, "creating the channel", diags)

	state, diags = d.read(state)
	requireNoError(t, "reading the channel", diags)

	state, diags = d.update(state, map[string]any{
		"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"name": "town-square", "display_name": "Town Square", "type": "P",
	})
	requireNoError(t, "making the channel private", diags)

	if !mock.asked("PUT /channels/chan00000000000000000000aa/privacy") {
		t.Error("converting a channel should use the privacy endpoint")
	}

	// Clearing the header means sending an empty string, since a patch leaves
	// an absent field alone.
	body := mock.bodyFor("PUT /channels/chan00000000000000000000aa/patch")
	if !strings.Contains(body, `"header":""`) {
		t.Errorf("the patch body was %q, want the cleared header sent explicitly", body)
	}

	requireNoError(t, "destroying the channel", d.destroy(state))
}

func TestDriveUser(t *testing.T) {
	t.Parallel()

	user := map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "roles": "system_user",
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /users":                                  {body: user},
		"GET /users/user00000000000000000000aa":        {body: user},
		"PUT /users/user00000000000000000000aa/patch":  {body: user},
		"PUT /users/user00000000000000000000aa/roles":  {body: statusOK},
		"PUT /users/user00000000000000000000aa/active": {body: statusOK},
		"DELETE /users/user00000000000000000000aa":     {body: statusOK},
	})

	d := newDriver(t, NewUserResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"username": "acc", "email": "acc@example.com", "password": "Secret-1!",
	})
	requireNoError(t, "creating the account", diags)

	if got := d.attr(state, "active"); got != true {
		t.Errorf("active = %v, want a new account to be active", got)
	}
	// The password is write-only, and has to survive the round trip.
	if got := d.attr(state, "password"); got != "Secret-1!" {
		t.Errorf("password = %v, want the configured value kept", got)
	}

	state, diags = d.read(state)
	requireNoError(t, "reading the account", diags)

	_, diags = d.update(state, map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "password": "Secret-1!",
		"first_name": "A", "roles": "system_user system_admin",
	})
	requireNoError(t, "updating the account", diags)

	// Roles have their own endpoint rather than riding on the patch.
	if !mock.asked("PUT /users/user00000000000000000000aa/roles") {
		t.Error("changing the roles should use the roles endpoint")
	}

	requireNoError(t, "deactivating the account", d.destroy(state))
}

func TestDriveUserChangesThePasswordThroughItsOwnEndpoint(t *testing.T) {
	t.Parallel()

	user := map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "roles": "system_user",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /users/user00000000000000000000aa":          {body: user},
		"PUT /users/user00000000000000000000aa/patch":    {body: user},
		"PUT /users/user00000000000000000000aa/password": {body: statusOK},
	})

	d := newDriver(t, NewUserResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "password": "Old-1!", "active": true,
	}))

	_, diags := d.update(state, map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "password": "New-1!", "active": true,
	})
	requireNoError(t, "changing the password", diags)

	if !mock.asked("PUT /users/user00000000000000000000aa/password") {
		t.Error("a changed password should go through the password endpoint")
	}

	body := mock.bodyFor("PUT /users/user00000000000000000000aa/password")
	if !strings.Contains(body, "Old-1!") || !strings.Contains(body, "New-1!") {
		t.Errorf("the password body was %q, want both the old and the new password", body)
	}
}

func TestDriveMemberships(t *testing.T) {
	t.Parallel()

	teamMember := map[string]any{
		"team_id": "team00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"roles": "team_user", "scheme_user": true, "delete_at": 0,
	}
	channelMember := map[string]any{
		"channel_id": "chan00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"roles": "channel_user", "scheme_user": true,
		"notify_props": map[string]any{"desktop": "all", "extra": "server"},
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams/team00000000000000000000aa/members": {body: teamMember},
		"GET /teams/team00000000000000000000aa/members/user00000000000000000000aa": {
			body: teamMember,
		},
		"DELETE /teams/team00000000000000000000aa/members/user00000000000000000000aa": {
			body: map[string]any{"status": "OK"},
		},
		"POST /channels/chan00000000000000000000aa/members": {body: channelMember},
		"GET /channels/chan00000000000000000000aa/members/user00000000000000000000aa": {
			body: channelMember,
		},
		"PUT /channels/chan00000000000000000000aa/members/user00000000000000000000aa/notify_props": {
			body: map[string]any{"status": "OK"},
		},
		"DELETE /channels/chan00000000000000000000aa/members/user00000000000000000000aa": {
			body: map[string]any{"status": "OK"},
		},
	})

	client := mock.client(t)

	team := newDriver(t, NewTeamMemberResource, client)

	teamState, diags := team.create(map[string]any{
		"team_id": "team00000000000000000000aa", "user_id": "user00000000000000000000aa",
	})
	requireNoError(t, "joining the team", diags)

	if got := team.attr(teamState, "id"); got != "team00000000000000000000aa:user00000000000000000000aa" {
		t.Errorf("id = %v, want the composite identifier", got)
	}

	requireNoError(t, "leaving the team", team.destroy(teamState))

	channel := newDriver(t, NewChannelMemberResource, client)

	channelState, diags := channel.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"notify_props": map[string]any{"desktop": "all"},
	})
	requireNoError(t, "joining the channel", diags)

	if !mock.asked(
		"PUT /channels/chan00000000000000000000aa/members/user00000000000000000000aa/notify_props") {
		t.Error("configured notification properties should be applied")
	}

	// Only the keys the configuration named are managed; the server's extra
	// one must not appear in state.
	props, _ := channel.attr(channelState, "notify_props").(string)
	if strings.Contains(props, "extra") {
		t.Errorf("notify_props = %v, want only the managed key", props)
	}

	requireNoError(t, "leaving the channel", channel.destroy(channelState))
}

func TestDriveTeamMemberSeesARemovedMembershipAsGone(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams/team00000000000000000000aa/members/user00000000000000000000aa": {
			body: map[string]any{
				"team_id": "team00000000000000000000aa",
				"user_id": "user00000000000000000000aa", "delete_at": 99,
			},
		},
	})

	d := newDriver(t, NewTeamMemberResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id":      "team00000000000000000000aa:user00000000000000000000aa",
		"team_id": "team00000000000000000000aa", "user_id": "user00000000000000000000aa",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a removed membership", diags)

	// A removed membership is answered with a record carrying a delete_at
	// rather than with a 404, which would otherwise look like it was still
	// there.
	if !after.Raw.IsNull() {
		t.Error("a membership with a delete_at should be dropped from state")
	}
}

func TestDriveBotAndToken(t *testing.T) {
	t.Parallel()

	bot := map[string]any{
		"user_id": "bot000000000000000000000aa", "username": "acc-bot",
		"display_name": "Bot", "owner_id": "user00000000000000000000aa",
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}
	token := map[string]any{
		"id": "token0000000000000000000aa", "user_id": "bot000000000000000000000aa",
		"description": "d", "is_active": true, "token": "the-token", "expires_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /bots":                                    {body: bot},
		"GET /bots/bot000000000000000000000aa":          {body: bot},
		"PUT /bots/bot000000000000000000000aa":          {body: bot},
		"POST /bots/bot000000000000000000000aa/disable": {body: bot},
		"POST /users/bot000000000000000000000aa/tokens": {body: token},
		"GET /users/tokens/token0000000000000000000aa":  {body: token},
		"POST /users/tokens/revoke":                     {body: statusOK},
		"POST /users/tokens/disable":                    {body: statusOK},
	})

	client := mock.client(t)

	bots := newDriver(t, NewBotResource, client)

	botState, diags := bots.create(map[string]any{"username": "acc-bot"})
	requireNoError(t, "creating the bot", diags)

	if got := bots.attr(botState, "enabled"); got != true {
		t.Errorf("enabled = %v, want a new bot to be enabled", got)
	}

	botState, diags = bots.read(botState)
	requireNoError(t, "reading the bot", diags)

	// Mattermost has no delete for a bot: disabling it is the whole of it.
	requireNoError(t, "destroying the bot", bots.destroy(botState))

	if !mock.asked("POST /bots/bot000000000000000000000aa/disable") {
		t.Error("destroying a bot should disable it")
	}

	tokens := newDriver(t, NewUserAccessTokenResource, client)

	tokenState, diags := tokens.create(map[string]any{
		"user_id": "bot000000000000000000000aa", "description": "d",
	})
	requireNoError(t, "issuing the token", diags)

	// The token itself is returned once, and has to be lifted out of that
	// response into state.
	if got := tokens.attr(tokenState, "token"); got != "the-token" {
		t.Errorf("token = %v, want the issued token", got)
	}

	requireNoError(t, "revoking the token", tokens.destroy(tokenState))
}

func TestDriveWebhooksAndCommand(t *testing.T) {
	t.Parallel()

	incoming := map[string]any{
		"id": "hook00000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"team_id": "team00000000000000000000aa", "display_name": "H",
		"create_at": 1, "update_at": 1,
	}
	outgoing := map[string]any{
		"id": "hook00000000000000000000bb", "team_id": "team00000000000000000000aa",
		"display_name": "H", "token": "hook-token", "trigger_when": 0,
		"trigger_words": []string{"go"}, "callback_urls": []string{"https://example.com"},
		"create_at": 1, "update_at": 1,
	}
	command := map[string]any{
		"id": "cmd000000000000000000000aa", "team_id": "team00000000000000000000aa",
		"trigger": "go", "url": "https://example.com", "method": "P",
		"token": "command-token", "create_at": 1, "update_at": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /hooks/incoming":                              {body: incoming},
		"GET /hooks/incoming/hook00000000000000000000aa":    {body: incoming},
		"PUT /hooks/incoming/hook00000000000000000000aa":    {body: incoming},
		"DELETE /hooks/incoming/hook00000000000000000000aa": {body: statusOK},
		"POST /hooks/outgoing":                              {body: outgoing},
		"GET /hooks/outgoing/hook00000000000000000000bb":    {body: outgoing},
		"PUT /hooks/outgoing/hook00000000000000000000bb":    {body: outgoing},
		"DELETE /hooks/outgoing/hook00000000000000000000bb": {body: statusOK},

		"POST /commands": {body: command},
		"GET /commands/cmd000000000000000000000aa":    {body: command},
		"PUT /commands/cmd000000000000000000000aa":    {body: command},
		"DELETE /commands/cmd000000000000000000000aa": {body: statusOK},
	})

	client := mock.client(t)

	in := newDriver(t, NewIncomingWebhookResource, client)

	inState, diags := in.create(map[string]any{"channel_id": "chan00000000000000000000aa"})
	requireNoError(t, "creating the incoming webhook", diags)

	// The post URL is not a field on the object: it is the server address plus
	// the hook's identifier, and the provider fills it in.
	url, _ := in.attr(inState, "url").(string)
	if !strings.HasSuffix(url, "/hooks/hook00000000000000000000aa") {
		t.Errorf("url = %q, want the address callers post to", url)
	}

	inState, diags = in.read(inState)
	requireNoError(t, "reading the incoming webhook", diags)

	requireNoError(t, "destroying the incoming webhook", in.destroy(inState))

	out := newDriver(t, NewOutgoingWebhookResource, client)

	outState, diags := out.create(map[string]any{
		"team_id": "team00000000000000000000aa", "trigger_words": []string{"go"},
		"callback_urls": []string{"https://example.com"},
	})
	requireNoError(t, "creating the outgoing webhook", diags)

	_, diags = out.update(outState, map[string]any{
		"id": "hook00000000000000000000bb", "team_id": "team00000000000000000000aa",
		"display_name": "H updated", "trigger_words": []string{"go"},
		"callback_urls": []string{"https://example.com"},
	})
	requireNoError(t, "updating the outgoing webhook", diags)

	// The update endpoint stores the token from the request body, so the
	// existing one has to be read first and carried across.
	body := mock.bodyFor("PUT /hooks/outgoing/hook00000000000000000000bb")
	if !strings.Contains(body, "hook-token") {
		t.Errorf("the update body was %q, want the existing token carried across", body)
	}

	requireNoError(t, "destroying the outgoing webhook", out.destroy(outState))

	cmd := newDriver(t, NewCommandResource, client)

	cmdState, diags := cmd.create(map[string]any{
		"team_id": "team00000000000000000000aa", "trigger": "go",
		"url": "https://example.com",
	})
	requireNoError(t, "creating the command", diags)

	_, diags = cmd.update(cmdState, map[string]any{
		"id": "cmd000000000000000000000aa", "team_id": "team00000000000000000000aa",
		"trigger": "go", "url": "https://example.com/updated",
	})
	requireNoError(t, "updating the command", diags)

	if body := mock.bodyFor("PUT /commands/cmd000000000000000000000aa"); !strings.Contains(
		body, "command-token") {
		t.Errorf("the update body was %q, want the existing token carried across", body)
	}

	requireNoError(t, "destroying the command", cmd.destroy(cmdState))
}

func TestDriveCommandMovesBetweenTeams(t *testing.T) {
	t.Parallel()

	command := map[string]any{
		"id": "cmd000000000000000000000aa", "team_id": "team00000000000000000000bb",
		"trigger": "go", "url": "https://example.com", "method": "P",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /commands/cmd000000000000000000000aa":      {body: command},
		"PUT /commands/cmd000000000000000000000aa":      {body: command},
		"PUT /commands/cmd000000000000000000000aa/move": {body: statusOK},
	})

	d := newDriver(t, NewCommandResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "cmd000000000000000000000aa", "team_id": "team00000000000000000000aa",
		"trigger": "go", "url": "https://example.com",
	}))

	_, diags := d.update(state, map[string]any{
		"id": "cmd000000000000000000000aa", "team_id": "team00000000000000000000bb",
		"trigger": "go", "url": "https://example.com",
	})
	requireNoError(t, "moving the command", diags)

	// The update endpoint does not move a command between teams; that has an
	// endpoint of its own.
	if !mock.asked("PUT /commands/cmd000000000000000000000aa/move") {
		t.Error("changing the team should move the command")
	}
}

func TestDriveOAuthApp(t *testing.T) {
	t.Parallel()

	app := map[string]any{
		"id": "app000000000000000000000aa", "name": "Acme",
		"homepage": "https://example.com", "callback_urls": []string{"https://example.com/cb"},
		"client_secret": "the-secret", "creator_id": "user00000000000000000000aa",
		"create_at": 1, "update_at": 1,
	}

	read := map[string]any{}
	maps.Copy(read, app)
	read["client_secret"] = ""

	mock := newMockServer(t, map[string]mockRoute{
		"POST /oauth/apps":                              {body: app},
		"GET /oauth/apps/app000000000000000000000aa":    {body: read},
		"PUT /oauth/apps/app000000000000000000000aa":    {body: read},
		"DELETE /oauth/apps/app000000000000000000000aa": {body: statusOK},
	})

	d := newDriver(t, NewOAuthAppResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "Acme", "homepage": "https://example.com",
		"callback_urls": []string{"https://example.com/cb"},
	})
	requireNoError(t, "registering the application", diags)

	if got := d.attr(state, "client_secret"); got != "the-secret" {
		t.Errorf("client_secret = %v, want the one issued at creation", got)
	}

	after, diags := d.read(state)
	requireNoError(t, "reading the application", diags)

	// A read answers with a blank secret, which must not overwrite the one in
	// state.
	if got := d.attr(after, "client_secret"); got != "the-secret" {
		t.Errorf("client_secret = %v after a read, want it kept", got)
	}

	requireNoError(t, "destroying the application", d.destroy(state))
}

func TestDrivePostAndReaction(t *testing.T) {
	t.Parallel()

	post := map[string]any{
		"id": "post00000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "hello", "user_id": "user00000000000000000000aa",
		"props":     map[string]any{"mine": "kept", "from_webhook": "true"},
		"create_at": 1, "update_at": 1, "edit_at": 0, "delete_at": 0,
	}

	pinned := map[string]any{}
	maps.Copy(pinned, post)
	pinned["is_pinned"] = true

	reaction := map[string]any{
		"post_id": "post00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"emoji_name": "tada", "create_at": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /posts":                                     {body: post},
		"GET /posts/post00000000000000000000aa":           {body: pinned},
		"PUT /posts/post00000000000000000000aa/patch":     {body: post},
		"POST /posts/post00000000000000000000aa/pin":      {body: statusOK},
		"DELETE /posts/post00000000000000000000aa":        {body: statusOK},
		"POST /reactions":                                 {body: reaction},
		"GET /posts/post00000000000000000000aa/reactions": {body: []any{reaction}},
		"DELETE /users/user00000000000000000000aa/posts/post00000000000000000000aa/reactions/tada": {
			body: map[string]any{"status": "OK"},
		},
	})

	client := mock.client(t)

	posts := newDriver(t, NewPostResource, client)

	state, diags := posts.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "message": "hello",
		"is_pinned": true, "props": `{"mine":"anything"}`,
	})
	requireNoError(t, "posting the message", diags)

	if !mock.asked("POST /posts/post00000000000000000000aa/pin") {
		t.Error("a pinned post should be pinned after it is made")
	}

	// Mattermost adds its own bookkeeping to a post's props, and only what the
	// configuration named is managed.
	props, _ := posts.attr(state, "props").(string)
	if strings.Contains(props, "from_webhook") {
		t.Errorf("props = %v, want only the managed key", props)
	}

	requireNoError(t, "deleting the post", posts.destroy(state))

	reactions := newDriver(t, NewReactionResource, client)

	reactionState, diags := reactions.create(map[string]any{
		"post_id": "post00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"emoji_name": "tada",
	})
	requireNoError(t, "reacting to the post", diags)

	_, diags = reactions.read(reactionState)
	requireNoError(t, "reading the reaction", diags)

	requireNoError(t, "removing the reaction", reactions.destroy(reactionState))
}

func TestDriveReactionNoticesOneRemovedElsewhere(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /posts/post00000000000000000000aa/reactions": {body: []any{}},
	})

	d := newDriver(t, NewReactionResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id":      "post00000000000000000000aa:user00000000000000000000aa:tada",
		"post_id": "post00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"emoji_name": "tada",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a reaction that is gone", diags)

	if !after.Raw.IsNull() {
		t.Error("a reaction the post no longer carries should be dropped from state")
	}
}

func TestDriveEmoji(t *testing.T) {
	t.Parallel()

	emoji := map[string]any{
		"id": "emoji0000000000000000000aa", "name": "acme",
		"creator_id": "user00000000000000000000aa", "create_at": 1, "update_at": 1,
		"delete_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /users/me":                            {body: map[string]any{"id": "user00000000000000000000aa"}},
		"POST /emoji":                              {body: emoji},
		"GET /emoji/emoji0000000000000000000aa":    {body: emoji},
		"DELETE /emoji/emoji0000000000000000000aa": {body: statusOK},
	})

	d := newDriver(t, NewEmojiResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "acme", "image_base64": "YQ==",
	})
	requireNoError(t, "uploading the emoji", diags)

	// The endpoint refuses an emoji with no creator, so the provider has to
	// look the authenticated account up rather than leave it to the server.
	if !mock.asked("GET /users/me") {
		t.Error("uploading an emoji should resolve the creator first")
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the emoji", diags)

	requireNoError(t, "deleting the emoji", d.destroy(state))
}

func TestDriveEmojiRejectsBadBase64(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDriver(t, NewEmojiResource, mock.client(t))

	_, diags := d.create(map[string]any{"name": "acme", "image_base64": "not base64!!"})
	requireError(t, "uploading an image that is not base64", diags)
}

func TestDriveBookmarkAndPreference(t *testing.T) {
	t.Parallel()

	bookmark := map[string]any{
		"id": "bmk000000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"display_name": "B", "type": "link", "link_url": "https://example.com",
		"owner_id": "user00000000000000000000aa", "sort_order": 0,
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}
	preference := map[string]any{
		"user_id": "user00000000000000000000aa", "category": "display_settings",
		"name": "use_military_time", "value": "true",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /channels/chan00000000000000000000aa/bookmarks": {body: bookmark},
		"GET /channels/chan00000000000000000000aa/bookmarks":  {body: []any{bookmark}},
		"PATCH /channels/chan00000000000000000000aa/bookmarks/bmk000000000000000000000aa": {
			body: map[string]any{"updated": bookmark},
		},
		"DELETE /channels/chan00000000000000000000aa/bookmarks/bmk000000000000000000000aa": {
			body: bookmark,
		},
		"PUT /users/user00000000000000000000aa/preferences": {body: statusOK},
		"GET /users/user00000000000000000000aa/preferences/display_settings/name/use_military_time": {
			body: preference,
		},
		"POST /users/user00000000000000000000aa/preferences/delete": {
			body: map[string]any{"status": "OK"},
		},
	})

	client := mock.client(t)

	bookmarks := newDriver(t, NewChannelBookmarkResource, client)

	state, diags := bookmarks.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "display_name": "B",
		"link_url": "https://example.com",
	})
	requireNoError(t, "creating the bookmark", diags)

	if got := bookmarks.attr(state, "type"); got != "link" {
		t.Errorf("type = %v, want link by default", got)
	}

	state, diags = bookmarks.read(state)
	requireNoError(t, "reading the bookmark", diags)

	_, diags = bookmarks.update(state, map[string]any{
		"id": "bmk000000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"display_name": "B updated", "link_url": "https://example.com",
	})
	requireNoError(t, "updating the bookmark", diags)

	requireNoError(t, "deleting the bookmark", bookmarks.destroy(state))

	preferences := newDriver(t, NewPreferenceResource, client)

	prefState, diags := preferences.create(map[string]any{
		"user_id": "user00000000000000000000aa", "category": "display_settings",
		"name": "use_military_time", "value": "true",
	})
	requireNoError(t, "setting the preference", diags)

	if got := preferences.attr(prefState, "id"); got !=
		"user00000000000000000000aa:display_settings:use_military_time" {
		t.Errorf("id = %v, want the three-part identifier", got)
	}

	requireNoError(t, "removing the preference", preferences.destroy(prefState))
}

func TestDriveSidebarCategoryAndProfileAttribute(t *testing.T) {
	t.Parallel()

	category := map[string]any{
		"id": "category000000000000000000", "user_id": "user00000000000000000000aa",
		"team_id": "team00000000000000000000aa", "display_name": "Acme",
		"type": "custom", "sorting": "", "muted": false, "sort_order": 0,
		"channel_ids": []string{},
	}
	field := map[string]any{
		"id": "field00000000000000000000a", "name": "Location", "type": "text",
		"group_id": "group0000000000000000000a", "attrs": map[string]any{"visibility": "always"},
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}

	base := "/users/user00000000000000000000aa/teams/team00000000000000000000aa/channels/categories"

	mock := newMockServer(t, map[string]mockRoute{
		"POST " + base: {body: category},
		"GET " + base + "/category000000000000000000":                         {body: category},
		"PUT " + base + "/category000000000000000000":                         {body: category},
		"DELETE " + base + "/category000000000000000000":                      {body: statusOK},
		"POST /custom_profile_attributes/fields":                              {body: field},
		"GET /custom_profile_attributes/fields":                               {body: []any{field}},
		"PATCH /custom_profile_attributes/fields/field00000000000000000000a":  {body: field},
		"DELETE /custom_profile_attributes/fields/field00000000000000000000a": {body: statusOK},
	})

	client := mock.client(t)

	categories := newDriver(t, NewSidebarCategoryResource, client)

	state, diags := categories.create(map[string]any{
		"user_id": "user00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"display_name": "Acme",
	})
	requireNoError(t, "creating the category", diags)

	if got := categories.attr(state, "type"); got != "custom" {
		t.Errorf("type = %v, want custom", got)
	}

	_, diags = categories.update(state, map[string]any{
		"id": "category000000000000000000", "user_id": "user00000000000000000000aa",
		"team_id": "team00000000000000000000aa", "display_name": "Acme updated",
	})
	requireNoError(t, "updating the category", diags)

	requireNoError(t, "deleting the category", categories.destroy(state))

	attributes := newDriver(t, NewProfileAttributeResource, client)

	attrState, diags := attributes.create(map[string]any{
		"name": "Location", "type": "text", "attrs": `{"visibility":"always"}`,
	})
	requireNoError(t, "creating the attribute", diags)

	attrState, diags = attributes.read(attrState)
	requireNoError(t, "reading the attribute", diags)

	_, diags = attributes.update(attrState, map[string]any{
		"id": "field00000000000000000000a", "name": "Location", "type": "text",
	})
	requireNoError(t, "updating the attribute", diags)

	requireNoError(t, "deleting the attribute", attributes.destroy(attrState))
}

func TestDriveImages(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams/team00000000000000000000aa/image":   {body: statusOK},
		"DELETE /teams/team00000000000000000000aa/image": {body: statusOK},
		"POST /brand/image":                              {body: statusOK},
		"DELETE /brand/image":                            {body: statusOK},
	})

	client := mock.client(t)

	icons := newDriver(t, NewTeamIconResource, client)

	state, diags := icons.create(map[string]any{
		"owner_id": "team00000000000000000000aa", "image_base64": "YQ==",
	})
	requireNoError(t, "uploading the icon", diags)

	// The digest is what makes a changed file visible, since the API never
	// gives the picture back.
	digest, _ := icons.attr(state, "digest").(string)
	if len(digest) != 64 {
		t.Errorf("digest = %q, want a SHA-256", digest)
	}

	// A read cannot ask the server anything useful, and must leave state alone
	// rather than blanking it.
	after, diags := icons.read(state)
	requireNoError(t, "reading the icon", diags)

	if got, _ := icons.attr(after, "digest").(string); got != digest {
		t.Errorf("digest = %q after a read, want it unchanged", got)
	}

	requireNoError(t, "removing the icon", icons.destroy(state))

	brand := newDriver(t, NewBrandImageResource, client)

	brandState, diags := brand.create(map[string]any{"image_base64": "YQ=="})
	requireNoError(t, "uploading the brand image", diags)

	if got := brand.attr(brandState, "id"); got != "brand" {
		t.Errorf("id = %v, want the brand stand-in", got)
	}

	requireNoError(t, "removing the brand image", brand.destroy(brandState))
}

func TestDriveJob(t *testing.T) {
	t.Parallel()

	pending := map[string]any{
		"id": "job000000000000000000000aa", "type": "plugins", "status": "pending",
		"progress": 0, "create_at": 1, "start_at": 0, "data": map[string]any{"k": "v"},
	}
	finished := map[string]any{}
	maps.Copy(finished, pending)
	finished["status"] = "success"

	mock := newMockServer(t, map[string]mockRoute{
		"POST /jobs":                           {body: pending},
		"GET /jobs/job000000000000000000000aa": {body: finished},
	})

	d := newDriver(t, NewJobResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"type": "plugins", "data": map[string]any{"k": "v"},
	})
	requireNoError(t, "queueing the job", diags)

	if got := d.attr(state, "status"); got != "pending" {
		t.Errorf("status = %v, want the status at the moment it was queued", got)
	}

	// The status in state is from whenever the plan last ran; a job that has
	// since finished cannot be cancelled, and asking the server first is what
	// keeps the destroy from failing.
	requireNoError(t, "destroying a job that has finished", d.destroy(state))

	if mock.asked("POST /jobs/job000000000000000000000aa/cancel") {
		t.Error("a finished job should not be cancelled")
	}
}

func TestDriveJobCancelsOneStillRunning(t *testing.T) {
	t.Parallel()

	running := map[string]any{
		"id": "job000000000000000000000aa", "type": "plugins", "status": "in_progress",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /jobs/job000000000000000000000aa":         {body: running},
		"POST /jobs/job000000000000000000000aa/cancel": {body: statusOK},
	})

	d := newDriver(t, NewJobResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "job000000000000000000000aa", "type": "plugins", "status": "pending",
	}))

	requireNoError(t, "destroying a running job", d.destroy(state))

	if !mock.asked("POST /jobs/job000000000000000000000aa/cancel") {
		t.Error("a running job should be cancelled")
	}
}

func TestDriveScheduledPost(t *testing.T) {
	t.Parallel()

	scheduled := map[string]any{
		"id": "sched0000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "later", "scheduled_at": 1801407845000,
		"user_id": "user00000000000000000000aa",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /posts/schedule":                              {body: scheduled},
		"PUT /posts/schedule/sched0000000000000000000aa":    {body: scheduled},
		"DELETE /posts/schedule/sched0000000000000000000aa": {body: scheduled},
		"GET /channels/chan00000000000000000000aa": {body: map[string]any{
			"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
			"name": "c", "display_name": "C", "type": "O",
		}},
		"GET /posts/scheduled/team/team00000000000000000000aa": {body: map[string]any{
			"team00000000000000000000aa": []any{scheduled},
		}},
	})

	d := newDriver(t, NewScheduledPostResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "message": "later",
		"scheduled_at": "2027-01-31T15:04:05Z",
	})
	requireNoError(t, "queueing the message", diags)

	state, diags = d.read(state)
	requireNoError(t, "reading the scheduled post", diags)

	_, diags = d.update(state, map[string]any{
		"id": "sched0000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "later still", "scheduled_at": "2027-01-31T15:04:05Z",
	})
	requireNoError(t, "editing the scheduled post", diags)

	requireNoError(t, "withdrawing the scheduled post", d.destroy(state))
}

func TestDriveScheduledPostSeesAPostedMessageAsGone(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /channels/chan00000000000000000000aa": {body: map[string]any{
			"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
			"name": "c", "display_name": "C", "type": "O",
		}},
		"GET /posts/scheduled/team/team00000000000000000000aa": {body: map[string]any{}},
	})

	d := newDriver(t, NewScheduledPostResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "sched0000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "later", "scheduled_at": "2027-01-31T15:04:05Z",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a scheduled post that has fired", diags)

	// Once Mattermost posts the message the scheduled post is gone, which is
	// it doing its job rather than a fault.
	if !after.Raw.IsNull() {
		t.Error("a scheduled post that has fired should be dropped from state")
	}
}

func TestDriveChannelModeration(t *testing.T) {
	t.Parallel()

	moderations := []any{
		map[string]any{"name": "create_post", "roles": map[string]any{
			"members": map[string]any{"value": false, "enabled": true},
			"guests":  map[string]any{"value": true, "enabled": true},
		}},
		map[string]any{"name": "manage_members", "roles": map[string]any{
			"members": map[string]any{"value": true, "enabled": true},
		}},
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /channels/chan00000000000000000000aa/moderations":       {body: moderations},
		"PUT /channels/chan00000000000000000000aa/moderations/patch": {body: moderations},
	})

	d := newDriver(t, NewChannelModerationResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "create_post": false,
	})
	requireNoError(t, "moderating the channel", diags)

	if got := d.attr(state, "create_post"); got != false {
		t.Errorf("create_post = %v, want false", got)
	}

	state, diags = d.read(state)
	requireNoError(t, "reading the moderation", diags)

	requireNoError(t, "lifting the moderation", d.destroy(state))

	// Destroying the resource puts every moderated permission back on.
	body := mock.bodyFor("PUT /channels/chan00000000000000000000aa/moderations/patch")
	if !strings.Contains(body, "use_channel_mentions") {
		t.Errorf("the destroy body was %q, want every moderation restored", body)
	}
}

func TestDriveConfig(t *testing.T) {
	t.Parallel()

	settings := map[string]any{
		"SupportSettings": map[string]any{"AboutLink": "https://old.example.com"},
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /config":       {body: settings},
		"PUT /config/patch": {body: statusOK},
	})

	d := newDriver(t, NewConfigResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"settings": `{"SupportSettings":{"AboutLink":"https://old.example.com"}}`,
	})
	requireNoError(t, "taking the settings over", diags)

	// The restore point is what the settings held before Terraform touched
	// them, recorded once so that a destroy can put them back.
	restore, _ := d.attr(state, "restore").(string)
	if !strings.Contains(restore, "old.example.com") {
		t.Errorf("restore = %q, want what the settings held before", restore)
	}

	if got := d.attr(state, "id"); got != "config" {
		t.Errorf("id = %v, want the singleton identifier", got)
	}

	state, diags = d.read(state)
	requireNoError(t, "reading the settings", diags)

	_, diags = d.update(state, map[string]any{
		"id":       "config",
		"settings": `{"SupportSettings":{"AboutLink":"https://old.example.com"}}`,
		"restore":  restore,
	})
	requireNoError(t, "updating the settings", diags)

	requireNoError(t, "putting the settings back", d.destroy(state))

	if !mock.asked("PUT /config/patch") {
		t.Error("destroying the resource should write the settings back")
	}
}

func TestDriveConfigDoesNotRestoreARedactedValue(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"PUT /config/patch": {body: statusOK},
	})

	d := newDriver(t, NewConfigResource, mock.client(t))

	// Mattermost redacts credentials on read, so a restore point that holds
	// one must not write the asterisks back over the real value.
	state := d.state(d.value(map[string]any{
		"id":       "config",
		"settings": `{"EmailSettings":{"SMTPPassword":"x"}}`,
		"restore": `{"EmailSettings":{"SMTPPassword":` +
			`"********************************"}}`,
	}))

	requireNoError(t, "destroying with a redacted restore point", d.destroy(state))

	if mock.asked("PUT /config/patch") {
		t.Error("a restore point of nothing but redacted values should send nothing")
	}
}

func TestDriveConfigWritesNothingWhenASettingIsUnknown(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /config": {body: map[string]any{
			"SupportSettings": map[string]any{"AboutLink": "https://old.example.com"},
		}},
		"PUT /config/patch": {body: statusOK},
	})

	d := newDriver(t, NewConfigResource, mock.client(t))

	// One good setting and one typo in the same document. Mattermost ignores
	// what it does not recognise, so a provider that wrote first and checked
	// afterwards would apply the good one, then fail — leaving the server
	// changed and Terraform's state describing neither state.
	_, diags := d.create(map[string]any{
		"settings": `{"SupportSettings":{"AboutLink":"https://new.example.com",` +
			`"NoSuchThing":"x"}}`,
	})
	requireError(t, "naming one good setting and one typo", diags)

	if mock.asked("PUT /config/patch") {
		t.Error("nothing should be written when any named setting is unknown")
	}
}

func TestDriveConfigRefusesAnUnknownSetting(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /config":       {body: map[string]any{"SupportSettings": map[string]any{}}},
		"PUT /config/patch": {body: statusOK},
	})

	d := newDriver(t, NewConfigResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"settings": `{"SupportSettings":{"NoSuchThing":"x"}}`,
	})
	requireError(t, "naming a setting the server does not have", diags)

	// Mattermost ignores what it does not recognise, so without this check a
	// typo would apply cleanly and change nothing.
	if !strings.Contains(diags.Errors()[0].Detail(), "NoSuchThing") {
		t.Errorf("the error should name the setting: %v", diags)
	}
}

func TestDriveGroupAndMembership(t *testing.T) {
	t.Parallel()

	group := map[string]any{
		"id": "group0000000000000000000a", "name": "devs", "display_name": "Developers",
		"source": "custom", "allow_reference": true, "create_at": 1, "update_at": 1,
		"delete_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /groups":                                   {body: group},
		"GET /groups/group0000000000000000000a":          {body: group},
		"PUT /groups/group0000000000000000000a/patch":    {body: group},
		"DELETE /groups/group0000000000000000000a":       {body: group},
		"POST /groups/group0000000000000000000a/members": {body: []any{}},
		"GET /groups/group0000000000000000000a/members": {body: map[string]any{
			"members":            []any{map[string]any{"id": "user00000000000000000000aa", "username": "acc"}},
			"total_member_count": 1,
		}},
		"DELETE /groups/group0000000000000000000a/members": {body: []any{}},
	})

	client := mock.client(t)

	groups := newDriver(t, NewGroupResource, client)

	state, diags := groups.create(map[string]any{
		"display_name": "Developers", "name": "devs",
	})
	requireNoError(t, "creating the group", diags)

	// Mattermost requires every custom group to be referenceable, so the
	// provider sends it rather than offering a second value.
	if body := mock.bodyFor("POST /groups"); !strings.Contains(body, `"allow_reference":true`) {
		t.Errorf("the create body was %q, want allow_reference true", body)
	}
	if got := groups.attr(state, "allow_reference"); got != true {
		t.Errorf("allow_reference = %v, want true", got)
	}

	_, diags = groups.update(state, map[string]any{
		"id": "group0000000000000000000a", "display_name": "Developers",
		"name": "devs", "source": "custom",
	})
	requireNoError(t, "updating the group", diags)

	requireNoError(t, "deleting the group", groups.destroy(state))

	members := newDriver(t, NewGroupMemberResource, client)

	memberState, diags := members.create(map[string]any{
		"group_id": "group0000000000000000000a", "user_id": "user00000000000000000000aa",
	})
	requireNoError(t, "adding the member", diags)

	_, diags = members.read(memberState)
	requireNoError(t, "reading the membership", diags)

	requireNoError(t, "removing the member", members.destroy(memberState))
}

func TestDriveGroupSyncable(t *testing.T) {
	t.Parallel()

	link := map[string]any{
		"group_id": "group0000000000000000000a", "auto_add": true,
		"scheme_admin": false, "create_at": 1, "update_at": 1, "delete_at": 0,
	}

	base := "/groups/group0000000000000000000a/teams/team00000000000000000000aa"

	mock := newMockServer(t, map[string]mockRoute{
		"POST " + base + "/link":   {body: link},
		"GET " + base:              {body: link},
		"PUT " + base + "/patch":   {body: link},
		"DELETE " + base + "/link": {body: statusOK},
	})

	d := newDriver(t, NewGroupTeamResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"group_id": "group0000000000000000000a", "target_id": "team00000000000000000000aa",
		"auto_add": true,
	})
	requireNoError(t, "linking the group to the team", diags)

	// The link carries its target only in a field the API does not serialise,
	// so the provider fills it in from what was asked for.
	if got := d.attr(state, "target_id"); got != "team00000000000000000000aa" {
		t.Errorf("target_id = %v, want the team that was linked", got)
	}
	if got := d.attr(state, "id"); got != "group0000000000000000000a:team00000000000000000000aa" {
		t.Errorf("id = %v, want the composite identifier", got)
	}

	state, diags = d.read(state)
	requireNoError(t, "reading the link", diags)

	_, diags = d.update(state, map[string]any{
		"id":       "group0000000000000000000a:team00000000000000000000aa",
		"group_id": "group0000000000000000000a", "target_id": "team00000000000000000000aa",
		"auto_add": false,
	})
	requireNoError(t, "updating the link", diags)

	requireNoError(t, "unlinking the group", d.destroy(state))
}
