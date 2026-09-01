package provider

import (
	"maps"
	"strings"
	"testing"
)

// The branches below are the ones a straight-through lifecycle does not reach:
// a flag that is only acted on when it changes, a side endpoint that is only
// called when the configuration asks for it. They are cheap to get wrong and
// expensive to notice, so each is driven on its own.

func TestDriveUserPromotesAndDemotesAGuest(t *testing.T) {
	t.Parallel()

	user := map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "roles": "system_user",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /users":                                    {body: user},
		"GET /users/user00000000000000000000aa":          {body: user},
		"PUT /users/user00000000000000000000aa/patch":    {body: user},
		"POST /users/user00000000000000000000aa/demote":  {body: statusOK},
		"POST /users/user00000000000000000000aa/promote": {body: statusOK},
		"PUT /users/user00000000000000000000aa/active":   {body: statusOK},
	})

	d := newDriver(t, NewUserResource, mock.client(t))

	// Guest status is a role, but it has to go through promote and demote so
	// that the person's memberships are fixed up with it.
	_, diags := d.create(map[string]any{
		"username": "acc", "email": "acc@example.com", "password": "Secret-1!",
		"guest": true,
	})
	requireNoError(t, "creating a guest", diags)

	if !mock.asked("POST /users/user00000000000000000000aa/demote") {
		t.Error("creating a guest should demote the account")
	}

	// The promotion is driven from a state that says the account is a guest,
	// which is what a plan would hold after the create above against a real
	// server: the stand-in answers every read with the same account, so it
	// cannot represent the role having changed.
	guestState := d.state(d.value(map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "password": "Secret-1!",
		"guest": true, "active": true,
	}))

	_, diags = d.update(guestState, map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "password": "Secret-1!", "guest": false,
		"active": true,
	})
	requireNoError(t, "promoting the guest", diags)

	if !mock.asked("POST /users/user00000000000000000000aa/promote") {
		t.Error("clearing the guest flag should promote the account")
	}
}

func TestDriveUserChangesTheAuthenticationService(t *testing.T) {
	t.Parallel()

	user := map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "roles": "system_user",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /users/user00000000000000000000aa":       {body: user},
		"PUT /users/user00000000000000000000aa/patch": {body: user},
		"PUT /users/user00000000000000000000aa/auth": {body: map[string]any{
			"auth_service": "ldap", "auth_data": "acc",
		}},
	})

	d := newDriver(t, NewUserResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "active": true,
	}))

	_, diags := d.update(state, map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "active": true,
		"auth_service": "ldap", "auth_data": "acc",
	})
	requireNoError(t, "moving the account to single sign-on", diags)

	if !mock.asked("PUT /users/user00000000000000000000aa/auth") {
		t.Error("changing the authentication service should use its own endpoint")
	}
}

func TestDriveBotAssignsAnOwnerAndTogglesEnabled(t *testing.T) {
	t.Parallel()

	bot := map[string]any{
		"user_id": "bot000000000000000000000aa", "username": "acc-bot",
		"owner_id": "user00000000000000000000aa", "delete_at": 0,
	}
	disabled := map[string]any{}
	maps.Copy(disabled, bot)
	disabled["delete_at"] = 99

	mock := newMockServer(t, map[string]mockRoute{
		"POST /bots": {body: map[string]any{
			"user_id": "bot000000000000000000000aa", "username": "acc-bot",
			"owner_id": "someone-else", "delete_at": 0,
		}},
		"POST /bots/bot000000000000000000000aa/assign/user00000000000000000000aa": {body: bot},
		"POST /bots/bot000000000000000000000aa/disable":                           {body: disabled},
		"POST /bots/bot000000000000000000000aa/enable":                            {body: bot},
		"GET /bots/bot000000000000000000000aa":                                    {body: bot},
		"PUT /bots/bot000000000000000000000aa":                                    {body: disabled},
	})

	d := newDriver(t, NewBotResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"username": "acc-bot", "owner_id": "user00000000000000000000aa", "enabled": false,
	})
	requireNoError(t, "creating a disabled bot with an owner", diags)

	if !mock.asked("POST /bots/bot000000000000000000000aa/assign/user00000000000000000000aa") {
		t.Error("a configured owner should be assigned")
	}
	if !mock.asked("POST /bots/bot000000000000000000000aa/disable") {
		t.Error("a bot configured as disabled should be disabled")
	}

	_, diags = d.update(state, map[string]any{
		"id": "bot000000000000000000000aa", "username": "acc-bot",
		"owner_id": "user00000000000000000000aa", "enabled": true,
	})
	requireNoError(t, "enabling the bot", diags)

	if !mock.asked("POST /bots/bot000000000000000000000aa/enable") {
		t.Error("enabling a bot should call the enable endpoint")
	}
}

func TestDriveMembershipSetsSchemeRoles(t *testing.T) {
	t.Parallel()

	member := map[string]any{
		"team_id": "team00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"roles": "team_user team_admin", "scheme_user": true, "scheme_admin": true,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams/team00000000000000000000aa/members":                           {body: member},
		"GET /teams/team00000000000000000000aa/members/user00000000000000000000aa": {body: member},
		"PUT /teams/team00000000000000000000aa/members/user00000000000000000000aa/schemeRoles": {
			body: map[string]any{"status": "OK"},
		},
	})

	d := newDriver(t, NewTeamMemberResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"team_id": "team00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"scheme_admin": true,
	})
	requireNoError(t, "making the member an administrator", diags)

	if !mock.asked(
		"PUT /teams/team00000000000000000000aa/members/user00000000000000000000aa/schemeRoles") {
		t.Error("configured scheme roles should be applied")
	}

	_, diags = d.update(state, map[string]any{
		"id":      "team00000000000000000000aa:user00000000000000000000aa",
		"team_id": "team00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"scheme_admin": false,
	})
	requireNoError(t, "demoting the member", diags)
}

func TestDriveChannelMemberSetsSchemeRoles(t *testing.T) {
	t.Parallel()

	member := map[string]any{
		"channel_id": "chan00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"roles": "channel_user channel_admin", "scheme_user": true, "scheme_admin": true,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /channels/chan00000000000000000000aa/members": {body: member},
		"GET /channels/chan00000000000000000000aa/members/user00000000000000000000aa": {
			body: member,
		},
		"PUT /channels/chan00000000000000000000aa/members/user00000000000000000000aa/schemeRoles": {
			body: map[string]any{"status": "OK"},
		},
	})

	d := newDriver(t, NewChannelMemberResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"scheme_admin": true,
	})
	requireNoError(t, "making the member a channel administrator", diags)

	if !mock.asked(
		"PUT /channels/chan00000000000000000000aa/members/user00000000000000000000aa/schemeRoles") {
		t.Error("configured scheme roles should be applied")
	}
}

func TestDriveTokenIsIssuedDisabled(t *testing.T) {
	t.Parallel()

	active := map[string]any{
		"id": "token0000000000000000000aa", "user_id": "bot000000000000000000000aa",
		"description": "d", "is_active": true, "token": "the-token",
	}
	inactive := map[string]any{}
	maps.Copy(inactive, active)
	inactive["is_active"] = false
	inactive["token"] = ""

	mock := newMockServer(t, map[string]mockRoute{
		"POST /users/bot000000000000000000000aa/tokens": {body: active},
		"POST /users/tokens/disable":                    {body: statusOK},
		"POST /users/tokens/enable":                     {body: statusOK},
		"GET /users/tokens/token0000000000000000000aa":  {body: inactive},
	})

	d := newDriver(t, NewUserAccessTokenResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"user_id": "bot000000000000000000000aa", "description": "d", "is_active": false,
	})
	requireNoError(t, "issuing a disabled token", diags)

	if !mock.asked("POST /users/tokens/disable") {
		t.Error("a token configured as inactive should be disabled")
	}
	// The token itself is only in the create response, and has to survive the
	// re-read that follows disabling it.
	if got := d.attr(state, "token"); got != "the-token" {
		t.Errorf("token = %v, want the issued token kept through the disable", got)
	}

	_, diags = d.update(state, map[string]any{
		"id": "token0000000000000000000aa", "user_id": "bot000000000000000000000aa",
		"description": "d", "is_active": true,
	})
	requireNoError(t, "enabling the token", diags)

	if !mock.asked("POST /users/tokens/enable") {
		t.Error("enabling a token should call the enable endpoint")
	}
}

func TestDriveTokenRefusesADiscardedExpiry(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"POST /users/bot000000000000000000000aa/tokens": {body: map[string]any{
			"id": "token0000000000000000000aa", "user_id": "bot000000000000000000000aa",
			"description": "d", "is_active": true, "token": "the-token",
			// The server took the request and dropped the expiry.
			"expires_at": 0,
		}},
	})

	d := newDriver(t, NewUserAccessTokenResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"user_id": "bot000000000000000000000aa", "description": "d",
		"expires_at": "2030-01-01T00:00:00Z",
	})
	requireError(t, "issuing a token whose expiry the server discarded", diags)

	// Silently issuing a permanent token where a temporary one was asked for
	// is the failure worth being loud about.
	if !strings.Contains(diags.Errors()[0].Detail(), "never expires") {
		t.Errorf("the error should say what was actually issued: %v", diags)
	}
}

func TestDriveTokenRejectsABadExpiry(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDriver(t, NewUserAccessTokenResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"user_id": "bot000000000000000000000aa", "description": "d",
		"expires_at": "next Tuesday",
	})
	requireError(t, "issuing a token with an unreadable expiry", diags)

	if len(mock.seen()) != 0 {
		t.Error("a request with an unreadable expiry should not be sent")
	}
}

func TestDriveChannelChangesItsScheme(t *testing.T) {
	t.Parallel()

	channel := map[string]any{
		"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"name": "c", "display_name": "C", "type": "O",
		"scheme_id": "scheme00000000000000000000",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /channels": {body: channel},
		"GET /channels/chan00000000000000000000aa":        {body: channel},
		"PUT /channels/chan00000000000000000000aa/patch":  {body: channel},
		"PUT /channels/chan00000000000000000000aa/scheme": {body: statusOK},
	})

	d := newDriver(t, NewChannelResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"team_id": "team00000000000000000000aa", "name": "c", "display_name": "C",
		"scheme_id": "scheme00000000000000000000", "group_constrained": true,
	})
	requireNoError(t, "creating a channel with a scheme", diags)

	// Neither the scheme nor group_constrained is part of the create payload.
	if !mock.asked("PUT /channels/chan00000000000000000000aa/scheme") {
		t.Error("a configured scheme should be applied after the channel is made")
	}
	if !mock.asked("PUT /channels/chan00000000000000000000aa/patch") {
		t.Error("group_constrained should be applied after the channel is made")
	}

	_, diags = d.update(state, map[string]any{
		"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"name": "c", "display_name": "C", "scheme_id": "",
	})
	requireNoError(t, "clearing the scheme", diags)
}

func TestDriveProfileImage(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"POST /users/user00000000000000000000aa/image":   {body: statusOK},
		"DELETE /users/user00000000000000000000aa/image": {body: statusOK},
	})

	d := newDriver(t, NewProfileImageResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"owner_id": "user00000000000000000000aa", "image_base64": "YQ==",
	})
	requireNoError(t, "uploading the picture", diags)

	// Replacing the image sends it again, and the digest moves with it.
	before, _ := d.attr(state, "digest").(string)

	state, diags = d.update(state, map[string]any{
		"id": "user00000000000000000000aa", "owner_id": "user00000000000000000000aa",
		"image_base64": "Yg==",
	})
	requireNoError(t, "replacing the picture", diags)

	if after, _ := d.attr(state, "digest").(string); after == before {
		t.Error("a different image should produce a different digest")
	}

	requireNoError(t, "restoring the default picture", d.destroy(state))
}

func TestDriveImageRejectsBadBase64(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDriver(t, NewTeamIconResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"owner_id": "team00000000000000000000aa", "image_base64": "not base64!!",
	})
	requireError(t, "uploading an image that is not base64", diags)

	if len(mock.seen()) != 0 {
		t.Error("an image that cannot be decoded should not be sent")
	}
}

func TestDrivePostUnpins(t *testing.T) {
	t.Parallel()

	pinned := map[string]any{
		"id": "post00000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "hello", "is_pinned": true,
	}
	unpinned := map[string]any{}
	maps.Copy(unpinned, pinned)
	unpinned["is_pinned"] = false

	mock := newMockServer(t, map[string]mockRoute{
		"PUT /posts/post00000000000000000000aa/patch":  {body: pinned},
		"POST /posts/post00000000000000000000aa/unpin": {body: statusOK},
		"GET /posts/post00000000000000000000aa":        {body: unpinned},
	})

	d := newDriver(t, NewPostResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "post00000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "hello", "is_pinned": true,
	}))

	_, diags := d.update(state, map[string]any{
		"id": "post00000000000000000000aa", "channel_id": "chan00000000000000000000aa",
		"message": "hello", "is_pinned": false,
	})
	requireNoError(t, "unpinning the post", diags)

	if !mock.asked("POST /posts/post00000000000000000000aa/unpin") {
		t.Error("clearing is_pinned should unpin the post")
	}
}

func TestDrivePostRejectsBadProps(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDriver(t, NewPostResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"channel_id": "chan00000000000000000000aa", "message": "hello",
		"props": "not json",
	})
	requireError(t, "posting with props that are not JSON", diags)
}

func TestDriveUpdateIsRefusedWhereThereIsNoUpdatePath(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})

	// Every attribute of a reaction identifies it, so the framework should
	// plan a replacement rather than an update. If it ever routes one here,
	// saying so is better than silently doing nothing.
	d := newDriver(t, NewReactionResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id":      "post00000000000000000000aa:user00000000000000000000aa:tada",
		"post_id": "post00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"emoji_name": "tada",
	}))

	_, diags := d.update(state, map[string]any{
		"id":      "post00000000000000000000aa:user00000000000000000000aa:tada",
		"post_id": "post00000000000000000000aa", "user_id": "user00000000000000000000aa",
		"emoji_name": "rocket",
	})
	requireError(t, "updating a resource with no update path", diags)

	if !strings.Contains(diags.Errors()[0].Detail(), "bug in the provider") {
		t.Errorf("the refusal should say what it means: %v", diags)
	}
}

func TestDriveDeleteToleratesAnAlreadyGoneObject(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"DELETE /teams/team00000000000000000000aa": notFoundRoute(),
	})

	d := newDriver(t, NewTeamResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
	}))

	// Something already gone is a successful delete: the end state is what was
	// asked for.
	requireNoError(t, "destroying a team that is already gone", d.destroy(state))
}

func TestDriveDeleteSurfacesARealFailure(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"DELETE /teams/team00000000000000000000aa": {
			status: 403,
			raw: `{"id":"api.context.permissions.app_error",` +
				`"message":"You do not have the appropriate permissions.","status_code":403}`,
		},
	})

	d := newDriver(t, NewTeamResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
	}))

	requireError(t, "destroying a team the account may not touch", d.destroy(state))
}
