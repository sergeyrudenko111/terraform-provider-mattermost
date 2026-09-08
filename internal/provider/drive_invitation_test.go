package provider

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// An invitation is the one thing the provider does that leaves no trace on the
// server it can read back, so the interesting questions are all about the
// request: which endpoint, with what query, carrying what. They are asked here
// rather than in the acceptance suite, which can only see the consequences.

const driveTeamID = "team000000000000000000000a"

// invitationAccepted is the graceful answer for an address the server will
// send to.
func invitationAccepted(emails ...string) []any {
	out := make([]any, 0, len(emails))
	for _, email := range emails {
		out = append(out, map[string]any{"email": email, "error": nil})
	}

	return out
}

func TestDriveGuestInvitationMagicLink(t *testing.T) {
	t.Parallel()

	route := "POST /teams/" + driveTeamID + "/invite-guests/email"

	mock := newMockServer(t, map[string]mockRoute{
		route: {body: invitationAccepted("b@example.com", "a@example.com")},
	})

	d := newDriver(t, NewGuestInvitationResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"team_id":     driveTeamID,
		"emails":      []any{"b@example.com", "a@example.com"},
		"channel_ids": []any{"channel0000000000000000001"},
		"message":     "hello",
		"magic_link":  true,
	})
	requireNoError(t, "sending the invitation", diags)

	// The magic link is a query parameter Client4 has no method for, which is
	// why the provider builds this request itself. If it stopped being sent
	// the invitation would still succeed, and quietly ask the guest for a
	// password instead.
	query := mock.queryFor(route)
	if !strings.Contains(query, "guest_magic_link=true") {
		t.Errorf("query = %q, want it to ask for a magic link", query)
	}
	// Without graceful the server refuses the whole batch over one bad
	// address, and says nothing about which.
	if !strings.Contains(query, "graceful=true") {
		t.Errorf("query = %q, want the graceful form", query)
	}

	body := mock.bodyFor(route)
	for _, want := range []string{`"channels"`, "channel0000000000000000001", `"message":"hello"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body = %s, want it to contain %s", body, want)
		}
	}

	// The identifier and the delivery list are both sorted, so that the same
	// invitation written in another order is the same invitation.
	if got := d.attr(state, "id"); got != driveTeamID+":a@example.com,b@example.com" {
		t.Errorf("id = %v, want the team and the sorted addresses", got)
	}

	if got := d.attr(state, "sent_at"); got == nil || got == "" {
		t.Errorf("sent_at = %v, want the moment the invitation was sent", got)
	}

	// Reading cannot ask the server anything, so it must leave state alone
	// rather than emptying it.
	state, diags = d.read(state)
	requireNoError(t, "reading the invitation", diags)

	if got := d.attr(state, "id"); got != driveTeamID+":a@example.com,b@example.com" {
		t.Errorf("after read, id = %v, want it unchanged", got)
	}

	if asked := mock.seen(); len(asked) != 1 {
		t.Errorf("the server saw %v, want only the send", asked)
	}

	// Destroying warns and gives up, since there is nothing to cancel.
	diags = d.destroy(state)
	requireNoError(t, "destroying the invitation", diags)

	if diags.WarningsCount() != 1 {
		t.Errorf("destroy produced %d warnings, want one saying it cannot be cancelled", diags.WarningsCount())
	}
}

func TestDriveGuestInvitationWithoutMagicLink(t *testing.T) {
	t.Parallel()

	route := "POST /teams/" + driveTeamID + "/invite-guests/email"

	mock := newMockServer(t, map[string]mockRoute{
		route: {body: invitationAccepted("a@example.com")},
	})

	d := newDriver(t, NewGuestInvitationResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"team_id":     driveTeamID,
		"emails":      []any{"a@example.com"},
		"channel_ids": []any{"channel0000000000000000001"},
	})
	requireNoError(t, "sending the invitation", diags)

	if query := mock.queryFor(route); strings.Contains(query, "guest_magic_link") {
		t.Errorf("query = %q, want no magic link asked for", query)
	}
}

func TestDriveGuestInvitationRefused(t *testing.T) {
	t.Parallel()

	route := "POST /teams/" + driveTeamID + "/invite-guests/email"

	// The graceful form answers 200 and buries the refusal in the body. A
	// provider that trusted the status would report a guest as invited who
	// never got an email.
	mock := newMockServer(t, map[string]mockRoute{
		route: {body: []any{
			map[string]any{"email": "fine@example.com", "error": nil},
			map[string]any{"email": "member@example.com", "error": map[string]any{
				"id":      "api.team.invite_members.already_member.app_error",
				"message": "This person is already a member of the team.",
			}},
		}},
	})

	d := newDriver(t, NewGuestInvitationResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"team_id":     driveTeamID,
		"emails":      []any{"fine@example.com", "member@example.com"},
		"channel_ids": []any{"channel0000000000000000001"},
	})
	requireError(t, "an invitation the server refused", diags)

	if !strings.Contains(diags.Errors()[0].Detail(), "member@example.com") {
		t.Errorf("the error does not name the address the server refused: %v", diags.Errors()[0])
	}
}

func TestDriveGuestInvitationServerError(t *testing.T) {
	t.Parallel()

	// An address the server cannot parse fails the whole call, graceful or
	// not: the validation happens before it starts sending.
	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams/" + driveTeamID + "/invite-guests/email": {
			status: http.StatusBadRequest,
			raw: `{"id":"model.guest.is_valid.email.app_error",` +
				`"message":"Invalid email.","status_code":400}`,
		},
	})

	d := newDriver(t, NewGuestInvitationResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"team_id":     driveTeamID,
		"emails":      []any{"not-an-address"},
		"channel_ids": []any{"channel0000000000000000001"},
	})
	requireError(t, "an address the server would not parse", diags)
}

func TestDriveTeamInvitationShapes(t *testing.T) {
	t.Parallel()

	route := "POST /teams/" + driveTeamID + "/invite/email"

	// The endpoint takes either a bare list of addresses or an object naming
	// channels and a message, and the provider picks between them by what the
	// configuration says.
	for _, tc := range []struct {
		name  string
		attrs map[string]any
		want  string
	}{
		{
			name: "bare list",
			attrs: map[string]any{
				"team_id": driveTeamID,
				"emails":  []any{"a@example.com"},
			},
			want: `["a@example.com"]`,
		},
		{
			name: "object with channels",
			attrs: map[string]any{
				"team_id":     driveTeamID,
				"emails":      []any{"a@example.com"},
				"channel_ids": []any{"channel0000000000000000001"},
				"message":     "welcome",
			},
			want: `"channelIds"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mock := newMockServer(t, map[string]mockRoute{
				route: {body: invitationAccepted("a@example.com")},
			})

			d := newDriver(t, NewTeamInvitationResource, mock.client(t))

			state, diags := d.create(tc.attrs)
			requireNoError(t, "sending the invitation", diags)

			if body := mock.bodyFor(route); !strings.Contains(body, tc.want) {
				t.Errorf("body = %s, want it to contain %s", body, tc.want)
			}

			if got := d.attr(state, "delivered"); !strings.Contains(fmt.Sprint(got), "a@example.com") {
				t.Errorf("delivered = %v, want the address invited", got)
			}
		})
	}
}

func TestDriveInvitationRateLimited(t *testing.T) {
	t.Parallel()

	// Mattermost limits invitations per sender, and renders the refusal from a
	// template it does not fill in: what reaches the client says the timer
	// resets after "<no value>" seconds.
	mock := newMockServer(t, map[string]mockRoute{
		"POST /teams/" + driveTeamID + "/invite/email": {
			status: http.StatusRequestEntityTooLarge,
			raw: `{"id":"app.email.rate_limit_exceeded.app_error",` +
				`"message":"Invite emails rate limit exceeded. Timer will be reset after ` +
				`<no value> seconds. Please retry after <no value> seconds.",` +
				`"status_code":413}`,
		},
	})

	d := newDriver(t, NewTeamInvitationResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"team_id": driveTeamID,
		"emails":  []any{"a@example.com"},
	})
	requireError(t, "an invitation over the rate limit", diags)

	detail := diags.Errors()[0].Detail()
	if !strings.Contains(detail, "limits how many invitations one account may send") {
		t.Errorf("the error explains nothing about the limit: %s", detail)
	}
	// The server's own words are kept, since they carry the request ID.
	if !strings.Contains(detail, "rate limit exceeded") {
		t.Errorf("the error drops what the server said: %s", detail)
	}
}
