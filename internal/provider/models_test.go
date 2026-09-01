package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"
)

// The Apply methods are where an API object becomes Terraform state, and they
// are the part of the provider most easily got subtly wrong: a field read from
// the wrong place, a zero treated as a value, a pointer dereferenced when it is
// nil. The tests below feed each one an object with everything set and check
// what comes out, and then feed it an empty object to prove nothing panics and
// nothing is invented.

func TestTeamModelApply(t *testing.T) {
	t.Parallel()

	var m teamModel

	m.Apply(&model.Team{
		Id: "team1", Name: "acme", DisplayName: "Acme", Description: "d",
		Type: model.TeamInvite, Email: "a@example.com", CompanyName: "Acme Ltd",
		AllowedDomains: "example.com", AllowOpenInvite: true, InviteId: "inv",
		SchemeId: model.NewPointer("scheme1"), GroupConstrained: model.NewPointer(true),
		PolicyID: model.NewPointer("policy1"),
		CreateAt: 1769871845000, UpdateAt: 1769871845000, DeleteAt: 0,
	})

	if m.GetID().ValueString() != "team1" {
		t.Errorf("ID = %v, want team1", m.ID)
	}
	if m.Type.ValueString() != "I" {
		t.Errorf("Type = %v, want I", m.Type)
	}
	if !m.AllowOpenInvite.ValueBool() || !m.GroupConstrained.ValueBool() {
		t.Error("the boolean attributes were not copied")
	}
	if m.SchemeID.ValueString() != "scheme1" || m.PolicyID.ValueString() != "policy1" {
		t.Error("the pointer attributes were not dereferenced")
	}
	if !m.DeleteAt.IsNull() {
		t.Errorf("DeleteAt = %v, want null for a team that is not archived", m.DeleteAt)
	}

	var empty teamModel

	empty.Apply(&model.Team{Id: "team2", Name: "n", DisplayName: "N"})

	if !empty.Description.IsNull() || !empty.CompanyName.IsNull() {
		t.Error("unset strings should be null, not empty")
	}
	if !empty.SchemeID.IsNull() {
		t.Error("a nil scheme pointer should read as null")
	}
	if empty.GroupConstrained.ValueBool() {
		t.Error("a nil group_constrained pointer should read as false")
	}
}

func TestChannelModelApply(t *testing.T) {
	t.Parallel()

	var m channelModel

	m.Apply(&model.Channel{
		Id: "chan1", TeamId: "team1", Name: "town-square", DisplayName: "Town Square",
		Type: model.ChannelTypePrivate, Header: "h", Purpose: "p", CreatorId: "user1",
		SchemeId: model.NewPointer("scheme1"), GroupConstrained: model.NewPointer(true),
		Shared: model.NewPointer(true), PolicyID: model.NewPointer("policy1"),
		CreateAt: 1769871845000, UpdateAt: 1769871845000,
	})

	if m.Type.ValueString() != "P" {
		t.Errorf("Type = %v, want P", m.Type)
	}
	if !m.Shared.ValueBool() {
		t.Error("Shared was not copied")
	}

	var empty channelModel

	empty.Apply(&model.Channel{Id: "c", Name: "n", DisplayName: "N", Type: model.ChannelTypeOpen})

	if !empty.Header.IsNull() || !empty.Purpose.IsNull() {
		t.Error("an unset header or purpose should be null")
	}
	if empty.Shared.ValueBool() {
		t.Error("a nil shared pointer should read as false")
	}
}

func TestChannelPatchSendsEveryTextField(t *testing.T) {
	t.Parallel()

	// A patch leaves an absent field alone, so clearing a header means
	// sending the empty string rather than omitting it.
	m := &channelModel{
		DisplayName: types.StringValue("N"),
		Name:        types.StringValue("n"),
		Header:      types.StringNull(),
		Purpose:     types.StringNull(),
	}

	patch := m.channelPatch()

	if patch.Header == nil || *patch.Header != "" {
		t.Error("a cleared header must be sent as an empty string, not omitted")
	}
	if patch.Purpose == nil || *patch.Purpose != "" {
		t.Error("a cleared purpose must be sent as an empty string, not omitted")
	}
}

func TestTeamFromPlanKeepsUnmanagedFields(t *testing.T) {
	t.Parallel()

	current := &model.Team{
		Id: "team1", InviteId: "keep-me", Email: "server@example.com",
		CreateAt: 1769871845000, Type: model.TeamOpen,
	}

	m := &teamModel{
		Name:        types.StringValue("acme"),
		DisplayName: types.StringValue("Acme"),
	}

	out := m.teamFromPlan(current)

	// The update endpoint takes a whole team, so anything Terraform does not
	// manage has to be carried across rather than blanked.
	if out.InviteId != "keep-me" {
		t.Errorf("InviteId = %q, want the server's value carried across", out.InviteId)
	}
	if out.Email != "server@example.com" {
		t.Errorf("Email = %q, want the server's value carried across", out.Email)
	}
	if out.Id != "team1" {
		t.Errorf("Id = %q, want the existing identifier", out.Id)
	}

	// On create there is nothing to merge into, and the type defaults.
	fresh := m.teamFromPlan(nil)
	if fresh.Type != model.TeamOpen {
		t.Errorf("Type = %q, want the default of an open team", fresh.Type)
	}
}

func TestUserModelApply(t *testing.T) {
	t.Parallel()

	var m userModel

	m.Apply(&model.User{
		Id: "user1", Username: "acc", Email: "acc@example.com",
		FirstName: "A", LastName: "B", Nickname: "n", Position: "p", Locale: "en",
		Roles: "system_user system_admin", AuthService: "ldap",
		AuthData: model.NewPointer("acc"), EmailVerified: true, MfaActive: true,
		DeleteAt: 0, CreateAt: 1769871845000, UpdateAt: 1769871845000,
		LastLogin: 1769871845000,
	})

	if !m.Active.ValueBool() {
		t.Error("an account with no delete_at is active")
	}
	if m.Roles.ValueString() != "system_admin system_user" {
		t.Errorf("Roles = %v, want them sorted", m.Roles)
	}
	if m.Guest.ValueBool() {
		t.Error("an account without the guest role is not a guest")
	}
	if m.AuthData.ValueString() != "acc" {
		t.Error("AuthData was not dereferenced")
	}

	var guest userModel

	guest.Apply(&model.User{Id: "u", Username: "g", Roles: model.SystemGuestRoleId, DeleteAt: 1})

	if !guest.Guest.ValueBool() {
		t.Error("an account with the guest role is a guest")
	}
	if guest.Active.ValueBool() {
		t.Error("an account with a delete_at is not active")
	}
}

func TestUserModelApplyLeavesThePasswordAlone(t *testing.T) {
	t.Parallel()

	// The API never returns a password, so whatever the configuration holds
	// has to survive a read.
	m := &userModel{Password: types.StringValue("secret")}
	m.Apply(&model.User{Id: "u", Username: "n"})

	if m.Password.ValueString() != "secret" {
		t.Errorf("Password = %v, want the configured value kept", m.Password)
	}
}

func TestMembershipModelsApply(t *testing.T) {
	t.Parallel()

	var team teamMemberModel

	team.Apply(&model.TeamMember{
		TeamId: "team1", UserId: "user1", Roles: "team_user team_admin",
		SchemeAdmin: true, SchemeUser: true, ExplicitRoles: "team_admin",
	})

	if team.GetID().ValueString() != "team1:user1" {
		t.Errorf("ID = %v, want the composite identifier", team.ID)
	}
	if team.Roles.ValueString() != "team_admin team_user" {
		t.Errorf("Roles = %v, want them sorted", team.Roles)
	}

	var channel channelMemberModel

	channel.Apply(&model.ChannelMember{
		ChannelId: "chan1", UserId: "user1", Roles: "channel_user",
		SchemeUser: true, NotifyProps: model.StringMap{"desktop": "all"},
	})

	if channel.GetID().ValueString() != "chan1:user1" {
		t.Errorf("ID = %v, want the composite identifier", channel.ID)
	}
	// Nothing was configured, so nothing is managed.
	if !channel.NotifyProps.IsNull() {
		t.Errorf("NotifyProps = %v, want null when nothing was configured", channel.NotifyProps)
	}
}

func TestSchemeRolesHelpers(t *testing.T) {
	t.Parallel()

	if wantsSchemeRoles(types.BoolNull(), types.BoolNull()) {
		t.Error("no configured roles means the server decides")
	}
	if !wantsSchemeRoles(types.BoolValue(true), types.BoolNull()) {
		t.Error("a configured admin flag means the roles are being set")
	}
	if !wantsSchemeRoles(types.BoolNull(), types.BoolValue(false)) {
		t.Error("a configured user flag means the roles are being set")
	}

	if !schemeUserDefault(types.BoolNull()) {
		t.Error("scheme_user defaults to true")
	}
	if schemeUserDefault(types.BoolValue(false)) {
		t.Error("an explicit false must be honoured")
	}
}

func TestBotModelApply(t *testing.T) {
	t.Parallel()

	var m botModel

	m.Apply(&model.Bot{
		UserId: "bot1", Username: "b", DisplayName: "B", Description: "d",
		OwnerId: "user1", CreateAt: 1, UpdateAt: 2, DeleteAt: 0,
	})

	if m.GetID().ValueString() != "bot1" {
		t.Errorf("ID = %v, want the bot's user account", m.ID)
	}
	if !m.Enabled.ValueBool() {
		t.Error("a bot with no delete_at is enabled")
	}

	var disabled botModel

	disabled.Apply(&model.Bot{UserId: "b", Username: "b", DeleteAt: 5})

	if disabled.Enabled.ValueBool() {
		t.Error("a bot with a delete_at is disabled")
	}
}

func TestWebhookModelsApply(t *testing.T) {
	t.Parallel()

	var incoming incomingWebhookModel

	incoming.Apply(&model.IncomingWebhook{
		Id: "hook1", ChannelId: "chan1", TeamId: "team1", DisplayName: "H",
		Description: "d", Username: "u", IconURL: "i", ChannelLocked: true,
		UserId: "user1", CreateAt: 1, UpdateAt: 2,
	})

	if !incoming.ChannelLocked.ValueBool() {
		t.Error("ChannelLocked was not copied")
	}

	var outgoing outgoingWebhookModel

	outgoing.Apply(&model.OutgoingWebhook{
		Id: "hook2", TeamId: "team1", ChannelId: "chan1", DisplayName: "H",
		TriggerWords: model.StringArray{"b", "a"}, TriggerWhen: 1,
		CallbackURLs: model.StringArray{"https://example.com"},
		ContentType:  "application/json", Token: "t", CreatorId: "user1",
	})

	if outgoing.TriggerWhen.ValueInt64() != 1 {
		t.Errorf("TriggerWhen = %v, want 1", outgoing.TriggerWhen)
	}
	if outgoing.Token.ValueString() != "t" {
		t.Error("Token was not copied")
	}
}

func TestOAuthAppModelKeepsTheSecret(t *testing.T) {
	t.Parallel()

	m := &oauthAppModel{ClientSecret: types.StringValue("kept")}

	// A read answers with a blank secret, which must not overwrite the one
	// obtained when the application was created.
	m.Apply(&model.OAuthApp{Id: "app1", Name: "A", ClientSecret: ""})

	if m.ClientSecret.ValueString() != "kept" {
		t.Errorf("ClientSecret = %v, want the stored value kept", m.ClientSecret)
	}

	m.Apply(&model.OAuthApp{Id: "app1", Name: "A", ClientSecret: "fresh"})

	if m.ClientSecret.ValueString() != "fresh" {
		t.Errorf("ClientSecret = %v, want a returned secret to be taken", m.ClientSecret)
	}
}

func TestUserAccessTokenModelKeepsTheToken(t *testing.T) {
	t.Parallel()

	m := &userAccessTokenModel{Token: types.StringValue("kept")}

	m.Apply(&model.UserAccessToken{Id: "tok1", UserId: "u", Description: "d", IsActive: true})

	if m.Token.ValueString() != "kept" {
		t.Errorf("Token = %v, want the issued token kept", m.Token)
	}
	if !m.IsActive.ValueBool() {
		t.Error("IsActive was not copied")
	}
	if !m.ExpiresAt.IsNull() {
		t.Errorf("ExpiresAt = %v, want null when the token does not expire", m.ExpiresAt)
	}
}

func TestPostModelApply(t *testing.T) {
	t.Parallel()

	post := &model.Post{
		Id: "post1", ChannelId: "chan1", Message: "hello", RootId: "root1",
		IsPinned: true, UserId: "user1", Type: "", FileIds: model.StringArray{"f1"},
		CreateAt: 1, UpdateAt: 2, EditAt: 3,
	}
	post.SetProps(model.StringInterface{"mine": "kept", "from_webhook": "true"})

	m := &postModel{Props: types.StringValue(`{"mine":"x"}`)}
	m.Apply(post)

	if !m.IsPinned.ValueBool() {
		t.Error("IsPinned was not copied")
	}
	if m.Props.ValueString() != `{"mine":"kept"}` {
		t.Errorf("Props = %v, want only the managed key", m.Props)
	}
	if m.EditAt.IsNull() {
		t.Error("EditAt should be reported")
	}
}

func TestReactionModelApply(t *testing.T) {
	t.Parallel()

	var m reactionModel

	m.Apply(&model.Reaction{PostId: "p", UserId: "u", EmojiName: "tada", CreateAt: 1})

	if m.GetID().ValueString() != "p:u:tada" {
		t.Errorf("ID = %v, want the three-part identifier", m.ID)
	}

	if got := m.reaction(); got.EmojiName != "tada" {
		t.Errorf("reaction() = %+v, want the emoji carried across", got)
	}
}

func TestGroupModelApply(t *testing.T) {
	t.Parallel()

	var m groupModel

	m.Apply(&model.Group{
		Id: "group1", Name: model.NewPointer("devs"), DisplayName: "Developers",
		Description: "d", Source: model.GroupSourceCustom, AllowReference: true,
		HasSyncables: true, CreateAt: 1, UpdateAt: 2,
	})

	if m.Name.ValueString() != "devs" {
		t.Error("Name was not dereferenced")
	}
	if !m.AllowReference.ValueBool() || !m.HasSyncables.ValueBool() {
		t.Error("the boolean attributes were not copied")
	}
	if !m.RemoteID.IsNull() {
		t.Error("a nil remote_id should read as null")
	}
}

func TestSyncableModelApply(t *testing.T) {
	t.Parallel()

	var m syncableModel

	m.Apply(&model.GroupSyncable{
		GroupId: "group1", SyncableId: "team1", AutoAdd: true, SchemeAdmin: true,
		CreateAt: 1, UpdateAt: 2,
	})

	if m.GetID().ValueString() != "group1:team1" {
		t.Errorf("ID = %v, want the composite identifier", m.ID)
	}
	if !m.AutoAdd.ValueBool() {
		t.Error("AutoAdd was not copied")
	}
}

func TestPreferenceModelApply(t *testing.T) {
	t.Parallel()

	var m preferenceModel

	m.Apply(&model.Preference{
		UserId: "user1", Category: "display_settings", Name: "use_military_time",
		Value: "true",
	})

	if m.GetID().ValueString() != "user1:display_settings:use_military_time" {
		t.Errorf("ID = %v, want the three-part identifier", m.ID)
	}

	if got := m.preference(); got.Value != "true" {
		t.Errorf("preference() = %+v, want the value carried across", got)
	}
}

func TestChannelModerationModelApply(t *testing.T) {
	t.Parallel()

	var m channelModerationModel

	m.Apply(&channelModerations{
		ChannelID: "chan1",
		Settings: []*model.ChannelModeration{
			{
				Name: "create_post",
				Roles: &model.ChannelModeratedRoles{
					Members: &model.ChannelModeratedRole{Value: false, Enabled: true},
					Guests:  &model.ChannelModeratedRole{Value: true, Enabled: true},
				},
			},
			{
				Name: "manage_members",
				Roles: &model.ChannelModeratedRoles{
					Members: &model.ChannelModeratedRole{Value: true, Enabled: true},
					// Guests have no say over membership.
					Guests: nil,
				},
			},
			{
				Name: "use_channel_mentions",
				Roles: &model.ChannelModeratedRoles{
					// A permission the channel's scheme does not grant at all
					// is reported as disabled, and reads as unset rather than
					// as false.
					Members: &model.ChannelModeratedRole{Value: false, Enabled: false},
				},
			},
			// A malformed entry must not bring the whole read down.
			{Name: "create_reactions", Roles: nil},
			nil,
		},
	})

	if m.CreatePost.ValueBool() {
		t.Error("create_post should be false for members")
	}
	if !m.GuestCreatePost.ValueBool() {
		t.Error("create_post should be true for guests")
	}
	if !m.ManageMembers.ValueBool() {
		t.Error("manage_members should be true for members")
	}
	if !m.UseChannelMentions.IsNull() {
		t.Errorf("use_channel_mentions = %v, want null when the scheme does not grant it",
			m.UseChannelMentions)
	}
}

func TestChannelModerationPatchNamesOnlyWhatWasSet(t *testing.T) {
	t.Parallel()

	m := &channelModerationModel{CreatePost: types.BoolValue(false)}

	patch := m.patch()
	if len(patch) != 1 {
		t.Fatalf("patch has %d entries, want only the one that was set", len(patch))
	}
	if *patch[0].Name != "create_post" {
		t.Errorf("patch names %q, want create_post", *patch[0].Name)
	}

	// Lifting every moderation is what a destroy sends.
	all := allModerationsOn()
	if len(all) != len(moderatedPermissions) {
		t.Errorf("allModerationsOn has %d entries, want %d", len(all), len(moderatedPermissions))
	}

	for _, entry := range all {
		if membersOnlyModeration(*entry.Name) && entry.Roles.Guests != nil {
			t.Errorf("%s has no guest half and must not be sent one", *entry.Name)
		}
		if !membersOnlyModeration(*entry.Name) && entry.Roles.Guests == nil {
			t.Errorf("%s should restore its guest half too", *entry.Name)
		}
	}
}

func TestImageModelApply(t *testing.T) {
	t.Parallel()

	var owned imageModel

	owned.Apply(&uploadedImage{Owner: "team1", Digest: "abc"})

	if owned.OwnerID.ValueString() != "team1" {
		t.Errorf("OwnerID = %v, want the owner", owned.OwnerID)
	}

	var brand imageModel

	brand.Apply(&uploadedImage{Owner: brandImageOwner, Digest: "abc"})

	// The brand image belongs to the server, so its owner is null — but it has
	// to be a known null, since an unknown computed attribute after an apply
	// is a provider bug.
	if !brand.OwnerID.IsNull() || brand.OwnerID.IsUnknown() {
		t.Errorf("OwnerID = %v, want a known null", brand.OwnerID)
	}
	if brand.GetID().ValueString() != brandImageOwner {
		t.Errorf("ID = %v, want the brand stand-in", brand.ID)
	}
}

func TestLicenseModelApply(t *testing.T) {
	t.Parallel()

	var m licenseModel

	m.Apply(&serverLicense{Features: map[string]string{
		"Id": "lic1", "SkuName": "Professional", "SkuShortName": "professional",
		"Company": "Acme", "Users": "500", "IssuedAt": "1769871845000",
		"StartsAt": "1769871845000", "ExpiresAt": "1801407845000",
		"IsLicensed": "true",
	}})

	if m.GetID().ValueString() != "lic1" {
		t.Errorf("ID = %v, want the licence identifier", m.ID)
	}
	if m.Users.ValueInt64() != 500 {
		t.Errorf("Users = %v, want 500 read from the string", m.Users)
	}
	if m.ExpiresAt.IsNull() {
		t.Error("ExpiresAt should be rendered from the millisecond string")
	}
	if len(m.Features.Elements()) == 0 {
		t.Error("Features should carry the whole licence")
	}

	// An unlicensed server answers with almost nothing, and must not panic.
	var unlicensed licenseModel

	unlicensed.Apply(&serverLicense{Features: map[string]string{"IsLicensed": "false"}})

	if !unlicensed.Users.IsNull() {
		t.Errorf("Users = %v, want null when the licence says nothing", unlicensed.Users)
	}
}

func TestParseHelpersOnBadInput(t *testing.T) {
	t.Parallel()

	if got := parseInt64Attr(""); !got.IsNull() {
		t.Error("parseInt64Attr(\"\") should be null")
	}
	if got := parseInt64Attr("lots"); !got.IsNull() {
		t.Error("parseInt64Attr of an unreadable number should be null")
	}
	if got := parseMillis("never"); got != 0 {
		t.Errorf("parseMillis of an unreadable number = %d, want 0", got)
	}
}

func TestSortedKeys(t *testing.T) {
	t.Parallel()

	got := sortedKeys(map[string]int{"c": 1, "a": 2, "b": 3})
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Errorf("sortedKeys = %v, want them sorted", got)
	}
}
