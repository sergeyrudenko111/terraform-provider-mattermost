package provider

import (
	"maps"
	"net/http"
	"strings"
	"testing"
)

// The resources below need a licence the acceptance suite may not have, so
// their lifecycles are driven against a stand-in server. What is checked is
// what the provider does — which endpoints it calls, in what order, with what
// body, and what it puts in state — rather than what Mattermost does with it.

func TestDriveScheme(t *testing.T) {
	t.Parallel()

	created := map[string]any{
		"id": "scheme00000000000000000000", "name": "acme", "display_name": "Acme",
		"description": "d", "scope": "team", "create_at": 1, "update_at": 1, "delete_at": 0,
		"default_team_admin_role": "role1", "default_team_user_role": "role2",
		"default_channel_admin_role": "role3", "default_channel_user_role": "role4",
	}

	patched := map[string]any{}
	maps.Copy(patched, created)
	patched["display_name"] = "Acme updated"

	mock := newMockServer(t, map[string]mockRoute{
		"POST /schemes": {body: created},
		"GET /schemes/scheme00000000000000000000":       {body: created},
		"PUT /schemes/scheme00000000000000000000/patch": {body: patched},
		"DELETE /schemes/scheme00000000000000000000":    {body: statusOK},
	})

	d := newDriver(t, NewSchemeResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "acme", "display_name": "Acme", "description": "d", "scope": "team",
	})
	requireNoError(t, "creating the scheme", diags)

	if got := d.attr(state, "id"); got != "scheme00000000000000000000" {
		t.Errorf("id = %v, want the identifier the server assigned", got)
	}
	// Creating a scheme creates its roles, which is how mattermost_role finds
	// something safe to rewrite.
	if got := d.attr(state, "default_team_user_role"); got != "role2" {
		t.Errorf("default_team_user_role = %v, want the role the server made", got)
	}

	state, diags = d.read(state)
	requireNoError(t, "reading the scheme", diags)

	state, diags = d.update(state, map[string]any{
		"id": "scheme00000000000000000000", "name": "acme",
		"display_name": "Acme updated", "description": "d", "scope": "team",
	})
	requireNoError(t, "updating the scheme", diags)

	if got := d.attr(state, "display_name"); got != "Acme updated" {
		t.Errorf("display_name = %v, want the patched value", got)
	}

	requireNoError(t, "destroying the scheme", d.destroy(state))

	if !mock.asked("DELETE /schemes/scheme00000000000000000000") {
		t.Error("destroying a scheme should delete it")
	}
}

func TestDriveSchemeReportsAnArchivedSchemeAsGone(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /schemes/scheme00000000000000000000": {body: map[string]any{
			"id": "scheme00000000000000000000", "name": "acme", "display_name": "Acme",
			"scope": "team", "delete_at": 99,
		}},
	})

	d := newDriver(t, NewSchemeResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "scheme00000000000000000000", "name": "acme",
		"display_name": "Acme", "scope": "team",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a deleted scheme", diags)

	// A deleted scheme is still readable, and to Terraform that is the
	// resource having gone: the next plan recreates it.
	if !after.Raw.IsNull() {
		t.Error("a scheme with a delete_at should be dropped from state")
	}
}

func TestDriveRole(t *testing.T) {
	t.Parallel()

	role := map[string]any{
		"id": "role0000000000000000000000", "name": "acme_team_user",
		"display_name": "Team User", "description": "d",
		"permissions":    []string{"create_post", "read_channel"},
		"scheme_managed": true, "built_in": false,
		"create_at": 1, "update_at": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /roles/name/acme_team_user":              {body: role},
		"GET /roles/role0000000000000000000000":       {body: role},
		"PUT /roles/role0000000000000000000000/patch": {body: role},
	})

	d := newDriver(t, NewRoleResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "acme_team_user", "permissions": []string{"create_post", "read_channel"},
	})
	requireNoError(t, "taking over the role", diags)

	// A role is not created: it is found by name and its permissions replaced.
	if !mock.asked("GET /roles/name/acme_team_user") {
		t.Error("taking over a role should look it up by name")
	}
	if !mock.asked("PUT /roles/role0000000000000000000000/patch") {
		t.Error("taking over a role should set its permissions")
	}

	body := mock.bodyFor("PUT /roles/role0000000000000000000000/patch")
	if !strings.Contains(body, "create_post") {
		t.Errorf("the patch body was %q, want the configured permissions", body)
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the role", diags)

	// A role outlives the resource, so destroying it removes nothing.
	requireNoError(t, "releasing the role", d.destroy(state))

	if mock.asked("DELETE /roles/role0000000000000000000000") {
		t.Error("a role must not be deleted: Mattermost has no such endpoint")
	}
}

func TestDriveRetentionPolicy(t *testing.T) {
	t.Parallel()

	policy := map[string]any{
		"id": "policy00000000000000000000", "display_name": "Keep a year",
		"post_duration": 365, "team_count": 1, "channel_count": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /data_retention/policies":                             {body: policy},
		"GET /data_retention/policies/policy00000000000000000000":   {body: policy},
		"PATCH /data_retention/policies/policy00000000000000000000": {body: policy},
		"DELETE /data_retention/policies/policy00000000000000000000": {
			body: map[string]any{"status": "OK"},
		},
		"GET /data_retention/policies/policy00000000000000000000/teams": {body: map[string]any{
			"teams":       []any{map[string]any{"id": "team00000000000000000000aa", "name": "t"}},
			"total_count": 1,
		}},
		"GET /data_retention/policies/policy00000000000000000000/channels": {body: map[string]any{
			"channels":    []any{map[string]any{"id": "chan00000000000000000000aa", "name": "c"}},
			"total_count": 1,
		}},
	})

	d := newDriver(t, NewRetentionPolicyResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"display_name": "Keep a year", "post_duration_days": 365,
		"team_ids":    []string{"team00000000000000000000aa"},
		"channel_ids": []string{"chan00000000000000000000aa"},
	})
	requireNoError(t, "creating the policy", diags)

	if got := d.attr(state, "post_duration_days"); got != int64(365) {
		t.Errorf("post_duration_days = %v, want 365", got)
	}

	// The policy and what it covers come from three separate endpoints.
	for _, want := range []string{
		"GET /data_retention/policies/policy00000000000000000000",
		"GET /data_retention/policies/policy00000000000000000000/teams",
		"GET /data_retention/policies/policy00000000000000000000/channels",
	} {
		if !mock.asked(want) {
			t.Errorf("reading a policy should call %s", want)
		}
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the policy", diags)

	_, diags = d.update(state, map[string]any{
		"id": "policy00000000000000000000", "display_name": "Keep a year",
		"post_duration_days": 365,
	})
	requireNoError(t, "updating the policy", diags)

	requireNoError(t, "destroying the policy", d.destroy(state))
}

func TestDriveRetentionPolicyKeepsForEver(t *testing.T) {
	t.Parallel()

	// Mattermost spells "keep for ever" as a duration of -1, which reads
	// better in a configuration as the attribute being absent.
	policy := map[string]any{
		"id": "policy00000000000000000000", "display_name": "Keep everything",
		"post_duration": -1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /data_retention/policies":                           {body: policy},
		"GET /data_retention/policies/policy00000000000000000000": {body: policy},
		"GET /data_retention/policies/policy00000000000000000000/teams": {
			body: map[string]any{"teams": []any{}},
		},
		"GET /data_retention/policies/policy00000000000000000000/channels": {
			body: map[string]any{"channels": []any{}},
		},
	})

	d := newDriver(t, NewRetentionPolicyResource, mock.client(t))

	state, diags := d.create(map[string]any{"display_name": "Keep everything"})
	requireNoError(t, "creating the policy", diags)

	if got := d.attr(state, "post_duration_days"); got != nil {
		t.Errorf("post_duration_days = %v, want null for a policy that keeps everything", got)
	}

	body := mock.bodyFor("POST /data_retention/policies")
	if !strings.Contains(body, `"post_duration":-1`) {
		t.Errorf("the create body was %q, want a duration of -1", body)
	}
}

func TestDriveRemoteCluster(t *testing.T) {
	t.Parallel()

	cluster := map[string]any{
		"remote_id": "remote00000000000000000000", "name": "acme",
		"display_name": "Acme", "site_url": "", "create_at": 1, "delete_at": 0,
		"creator_id": "user00000000000000000000aa",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /remotecluster": {body: map[string]any{
			"remote_cluster": cluster, "invite": "an-invitation",
		}},
		"GET /remotecluster/remote00000000000000000000":    {body: cluster},
		"PATCH /remotecluster/remote00000000000000000000":  {body: cluster},
		"DELETE /remotecluster/remote00000000000000000000": {body: statusOK},
	})

	d := newDriver(t, NewRemoteClusterResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "acme", "password": "secret",
		"default_team_id": "team00000000000000000000aa",
	})
	requireNoError(t, "creating the connection", diags)

	// The invitation exists only in the create response, so it has to be
	// lifted out of it and into state.
	if got := d.attr(state, "invite"); got != "an-invitation" {
		t.Errorf("invite = %v, want the invitation from the create response", got)
	}

	after, diags := d.read(state)
	requireNoError(t, "reading the connection", diags)

	// A read does not return the invitation, and must not blank it.
	if got := d.attr(after, "invite"); got != "an-invitation" {
		t.Errorf("invite = %v after a read, want it kept", got)
	}

	_, diags = d.update(state, map[string]any{
		"id": "remote00000000000000000000", "name": "acme", "password": "secret",
		"display_name": "Acme", "default_team_id": "team00000000000000000000aa",
	})
	requireNoError(t, "updating the connection", diags)

	requireNoError(t, "destroying the connection", d.destroy(state))
}

func TestDriveSharedChannelRemote(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"POST /remotecluster/remote00000000000000000000/channels/chan00000000000000000000aa/invite": {
			body: map[string]any{"status": "OK"},
		},
		"GET /remotecluster/remote00000000000000000000/sharedchannelremotes": {
			body: []any{map[string]any{
				"channel_id": "chan00000000000000000000aa", "delete_at": 0,
			}},
		},
		"POST /remotecluster/remote00000000000000000000/channels/chan00000000000000000000aa/uninvite": {
			body: map[string]any{"status": "OK"},
		},
	})

	d := newDriver(t, NewSharedChannelRemoteResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"remote_id": "remote00000000000000000000", "channel_id": "chan00000000000000000000aa",
	})
	requireNoError(t, "sharing the channel", diags)

	if got := d.attr(state, "id"); got != "remote00000000000000000000:chan00000000000000000000aa" {
		t.Errorf("id = %v, want the composite identifier", got)
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the invitation", diags)

	requireNoError(t, "withdrawing the invitation", d.destroy(state))
}

func TestDriveSharedChannelRemoteNoticesAWithdrawnInvitation(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /remotecluster/remote00000000000000000000/sharedchannelremotes": {
			body: []any{},
		},
	})

	d := newDriver(t, NewSharedChannelRemoteResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id":        "remote00000000000000000000:chan00000000000000000000aa",
		"remote_id": "remote00000000000000000000", "channel_id": "chan00000000000000000000aa",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a withdrawn invitation", diags)

	if !after.Raw.IsNull() {
		t.Error("an invitation the server no longer lists should be dropped from state")
	}
}

func TestDriveLDAPGroupLink(t *testing.T) {
	t.Parallel()

	group := map[string]any{
		"id": "group0000000000000000000000"[:26], "name": "devs",
		"display_name": "Developers", "source": "ldap", "allow_reference": true,
		"remote_id": "cn=devs,ou=groups,dc=example,dc=com",
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /ldap/groups/cn=devs,ou=groups,dc=example,dc=com/link": {body: group},
		"GET /groups/group000000000000000000000":                     {body: group},
		"DELETE /ldap/groups/cn=devs,ou=groups,dc=example,dc=com/link": {
			body: map[string]any{"status": "OK"},
		},
	})

	d := newDriver(t, NewLDAPGroupLinkResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"dn": "cn=devs,ou=groups,dc=example,dc=com",
	})
	requireNoError(t, "linking the directory group", diags)

	if got := d.attr(state, "display_name"); got != "Developers" {
		t.Errorf("display_name = %v, want the name from the directory", got)
	}
	if got := d.attr(state, "remote_id"); got == nil {
		t.Error("remote_id should carry the group's identity in the directory")
	}

	requireNoError(t, "unlinking the directory group", d.destroy(state))

	if !mock.asked("DELETE /ldap/groups/cn=devs,ou=groups,dc=example,dc=com/link") {
		t.Error("destroying the link should unlink it, not delete the group")
	}
}

func TestDriveTermsOfService(t *testing.T) {
	t.Parallel()

	terms := map[string]any{
		"id": "terms00000000000000000000a", "text": "Be kind.",
		"user_id": "user00000000000000000000aa", "create_at": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /users/me":          {body: map[string]any{"id": "user00000000000000000000aa"}},
		"POST /terms_of_service": {body: terms},
		"GET /terms_of_service":  {body: terms},
	})

	d := newDriver(t, NewTermsOfServiceResource, mock.client(t))

	state, diags := d.create(map[string]any{"text": "Be kind."})
	requireNoError(t, "publishing the terms", diags)

	if got := d.attr(state, "text"); got != "Be kind." {
		t.Errorf("text = %v, want what was published", got)
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the terms", diags)

	// There is no way to withdraw terms of service, so a destroy warns and
	// leaves them in place rather than failing.
	diags = d.destroy(state)
	requireNoError(t, "destroying the terms", diags)

	if diags.WarningsCount() == 0 {
		t.Error("destroying terms of service should warn that they remain published")
	}
}

func TestDriveLicense(t *testing.T) {
	t.Parallel()

	licensed := map[string]any{
		"IsLicensed": "true", "Id": "licence0000000000000000000",
		"SkuName": "Professional", "SkuShortName": "professional",
		"Company": "Acme", "Users": "500",
		"IssuedAt": "1769871845000", "StartsAt": "1769871845000",
		"ExpiresAt": "1801407845000",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /license":       {body: statusOK},
		"GET /license/client": {body: licensed},
		"DELETE /license":     {body: statusOK},
	})

	d := newDriver(t, NewLicenseResource, mock.client(t))

	state, diags := d.create(map[string]any{
		// "a licence file" in base64.
		"license_file_base64": "YSBsaWNlbmNlIGZpbGU=",
	})
	requireNoError(t, "installing the licence", diags)

	if got := d.attr(state, "sku_name"); got != "Professional" {
		t.Errorf("sku_name = %v, want the licensed product", got)
	}
	if got := d.attr(state, "users"); got != int64(500) {
		t.Errorf("users = %v, want 500 read out of the string the API sends", got)
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the licence", diags)

	requireNoError(t, "removing the licence", d.destroy(state))
}

func TestDriveLicenseRejectsBadBase64(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDriver(t, NewLicenseResource, mock.client(t))

	_, diags := d.create(map[string]any{"license_file_base64": "not base64!!"})
	requireError(t, "installing a licence that is not base64", diags)

	if mock.asked("POST /license") {
		t.Error("a licence that cannot be decoded should not be sent")
	}
}

func TestDriveLicenseSeesAnUnlicensedServerAsGone(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /license/client": {body: map[string]any{"IsLicensed": "false"}},
	})

	d := newDriver(t, NewLicenseResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "licence0000000000000000000", "license_file_base64": "YQ==",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading the licence of an unlicensed server", diags)

	// An unlicensed server answers with a map saying so rather than a 404,
	// which to Terraform is the licence having been removed.
	if !after.Raw.IsNull() {
		t.Error("an unlicensed server should drop the licence from state")
	}
}

func TestDriveOutgoingOAuthConnection(t *testing.T) {
	t.Parallel()

	connection := map[string]any{
		"id": "conn00000000000000000000aa", "name": "Acme",
		"grant_type": "client_credentials", "client_id": "acme",
		"oauth_token_url": "https://example.com/token",
		"audiences":       []string{"https://example.com"},
		"creator_id":      "user00000000000000000000aa",
		"create_at":       1, "update_at": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /oauth/outgoing_connections":                           {body: connection},
		"GET /oauth/outgoing_connections/conn00000000000000000000aa": {body: connection},
		"PUT /oauth/outgoing_connections/conn00000000000000000000aa": {body: connection},
		"DELETE /oauth/outgoing_connections/conn00000000000000000000aa": {
			body: map[string]any{"status": "OK"},
		},
	})

	d := newDriver(t, NewOutgoingOAuthConnectionResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"name": "Acme", "grant_type": "client_credentials",
		"client_id": "acme", "client_secret": "shh",
		"oauth_token_url": "https://example.com/token",
		"audiences":       []string{"https://example.com"},
	})
	requireNoError(t, "creating the connection", diags)

	// The secret has to reach the server even though it never comes back.
	if body := mock.bodyFor("POST /oauth/outgoing_connections"); !strings.Contains(body, "shh") {
		t.Errorf("the create body was %q, want it to carry the client secret", body)
	}

	after, diags := d.read(state)
	requireNoError(t, "reading the connection", diags)

	if got := d.attr(after, "client_secret"); got != "shh" {
		t.Errorf("client_secret = %v after a read, want the configured value kept", got)
	}

	_, diags = d.update(state, map[string]any{
		"id": "conn00000000000000000000aa", "name": "Acme",
		"grant_type": "password", "client_id": "acme", "client_secret": "shh",
		"oauth_token_url":      "https://example.com/token",
		"credentials_username": "u", "credentials_password": "p",
	})
	requireNoError(t, "updating the connection", diags)

	body := mock.bodyFor("PUT /oauth/outgoing_connections/conn00000000000000000000aa")
	if !strings.Contains(body, "credentials_username") {
		t.Errorf("the update body was %q, want the password grant's credentials", body)
	}

	requireNoError(t, "destroying the connection", d.destroy(state))
}

func TestDrivePlugin(t *testing.T) {
	t.Parallel()

	manifest := map[string]any{
		"id": "com.example.plugin", "name": "Example", "description": "d",
		"version": "1.0.0", "min_server_version": "9.0.0",
	}

	mock := newMockServer(t, map[string]mockRoute{
		"POST /plugins/install_from_url":           {body: manifest},
		"POST /plugins/com.example.plugin/enable":  {body: statusOK},
		"POST /plugins/com.example.plugin/disable": {body: statusOK},
		"DELETE /plugins/com.example.plugin":       {body: statusOK},
		"GET /plugins": {body: map[string]any{
			"active": []any{map[string]any{
				"id": "com.example.plugin", "name": "Example", "version": "1.0.0",
				"min_server_version": "9.0.0", "description": "d",
			}},
			"inactive": []any{},
		}},
	})

	d := newDriver(t, NewPluginResource, mock.client(t))

	state, diags := d.create(map[string]any{
		"bundle_url": "https://example.com/plugin.tar.gz", "force": true,
	})
	requireNoError(t, "installing the plugin", diags)

	if got := d.attr(state, "id"); got != "com.example.plugin" {
		t.Errorf("id = %v, want the identifier from the manifest", got)
	}
	// An installed plugin that is not running is rarely what anyone means, so
	// enabling is the default.
	if got := d.attr(state, "enabled"); got != true {
		t.Errorf("enabled = %v, want a freshly installed plugin to be enabled", got)
	}
	if got := d.attr(state, "version"); got != "1.0.0" {
		t.Errorf("version = %v, want it from the manifest", got)
	}

	_, diags = d.read(state)
	requireNoError(t, "reading the plugin", diags)

	requireNoError(t, "removing the plugin", d.destroy(state))
}

func TestDrivePluginRejectsAmbiguousSources(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDriver(t, NewPluginResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"bundle_url": "https://example.com/plugin.tar.gz", "bundle_base64": "YQ==",
	})
	requireError(t, "installing a plugin from two sources", diags)

	_, diags = d.create(map[string]any{})
	requireError(t, "installing a plugin from no source", diags)

	if len(mock.seen()) != 0 {
		t.Errorf("nothing should have been sent: %v", mock.seen())
	}
}

func TestDrivePluginNoticesOneRemovedElsewhere(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /plugins": {body: map[string]any{"active": []any{}, "inactive": []any{}}},
	})

	d := newDriver(t, NewPluginResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "com.example.plugin", "bundle_url": "https://example.com/p.tar.gz",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a plugin that is gone", diags)

	if !after.Raw.IsNull() {
		t.Error("a plugin the server no longer lists should be dropped from state")
	}
}

func TestDriveReportsALicenceRefusalPlainly(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"POST /schemes": licenceRoute(),
	})

	d := newDriver(t, NewSchemeResource, mock.client(t))

	_, diags := d.create(map[string]any{
		"name": "acme", "display_name": "Acme", "scope": "team",
	})
	requireError(t, "creating a scheme without a licence", diags)

	// The server's own message is what a practitioner needs to see, rather
	// than a wrapper hiding it.
	detail := diags.Errors()[0].Detail()
	for _, want := range []string{"501", "license", "Your license does not support this"} {
		if !strings.Contains(detail, want) {
			t.Errorf("the error was %q, want it to mention %q", detail, want)
		}
	}
}

func TestDriveDropsAResourceDeletedElsewhere(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /schemes/scheme00000000000000000000": notFoundRoute(),
	})

	d := newDriver(t, NewSchemeResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "scheme00000000000000000000", "name": "acme",
		"display_name": "Acme", "scope": "team",
	}))

	after, diags := d.read(state)
	requireNoError(t, "reading a scheme that is gone", diags)

	if !after.Raw.IsNull() {
		t.Error("a 404 on read should drop the resource so the next plan recreates it")
	}
}

func TestDriveSurfacesAnUnexpectedFailure(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /schemes/scheme00000000000000000000": {
			status: http.StatusInternalServerError,
			raw:    `{"id":"app.scheme.get.app_error","message":"Boom.","status_code":500}`,
		},
	})

	d := newDriver(t, NewSchemeResource, mock.client(t))

	state := d.state(d.value(map[string]any{
		"id": "scheme00000000000000000000", "name": "acme",
		"display_name": "Acme", "scope": "team",
	}))

	_, diags := d.read(state)

	// A 500 is not the resource being gone, and must not be swallowed.
	requireError(t, "reading a scheme the server could not fetch", diags)
}
