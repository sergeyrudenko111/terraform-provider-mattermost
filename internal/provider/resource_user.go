package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

var (
	_ resource.Resource                = (*userResource)(nil)
	_ resource.ResourceWithConfigure   = (*userResource)(nil)
	_ resource.ResourceWithImportState = (*userResource)(nil)
)

type userResource = crud[userModel, model.User, *userModel]

type userModel struct {
	ID            types.String `tfsdk:"id"`
	Username      types.String `tfsdk:"username"`
	Email         types.String `tfsdk:"email"`
	Password      types.String `tfsdk:"password"`
	FirstName     types.String `tfsdk:"first_name"`
	LastName      types.String `tfsdk:"last_name"`
	Nickname      types.String `tfsdk:"nickname"`
	Position      types.String `tfsdk:"position"`
	Locale        types.String `tfsdk:"locale"`
	Roles         types.String `tfsdk:"roles"`
	Props         types.Map    `tfsdk:"props"`
	NotifyProps   types.Map    `tfsdk:"notify_props"`
	Timezone      types.Map    `tfsdk:"timezone"`
	AuthService   types.String `tfsdk:"auth_service"`
	AuthData      types.String `tfsdk:"auth_data"`
	Active        types.Bool   `tfsdk:"active"`
	EmailVerified types.Bool   `tfsdk:"email_verified"`
	Guest         types.Bool   `tfsdk:"guest"`
	MFAActive     types.Bool   `tfsdk:"mfa_active"`
	IsBot         types.Bool   `tfsdk:"is_bot"`
	LastLogin     types.String `tfsdk:"last_login"`
	CreateAt      types.String `tfsdk:"create_at"`
	UpdateAt      types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *userModel) GetID() types.String { return m.ID }

// Apply copies an API user into the model.
func (m *userModel) Apply(u *model.User) {
	m.ID = types.StringValue(u.Id)
	m.Username = types.StringValue(u.Username)
	m.Email = types.StringValue(u.Email)
	m.FirstName = optString(u.FirstName)
	m.LastName = optString(u.LastName)
	m.Nickname = optString(u.Nickname)
	m.Position = optString(u.Position)
	m.Locale = optString(u.Locale)
	m.Roles = roleString(u.Roles)
	m.Props = applyManagedMap(m.Props, u.Props)
	m.NotifyProps = applyManagedMap(m.NotifyProps, u.NotifyProps)
	m.Timezone = applyManagedMap(m.Timezone, u.Timezone)
	m.AuthService = optString(u.AuthService)
	m.AuthData = optString(model.SafeDereference(u.AuthData))
	m.Active = types.BoolValue(u.DeleteAt == 0)
	m.EmailVerified = types.BoolValue(u.EmailVerified)
	m.Guest = types.BoolValue(hasRole(u.Roles, model.SystemGuestRoleId))
	m.MFAActive = types.BoolValue(u.MfaActive)
	m.IsBot = types.BoolValue(u.IsBot)
	m.LastLogin = millisString(u.LastLogin)
	m.CreateAt = millisString(u.CreateAt)
	m.UpdateAt = millisString(u.UpdateAt)
	// The password is write-only: the API never returns it, so whatever the
	// configuration holds is left in place rather than blanked.
}

// NewUserResource returns the mattermost_user resource.
func NewUserResource() resource.Resource {
	return &userResource{
		name:  "user",
		label: "user",
		schema: schema.Schema{
			MarkdownDescription: "A user account.\n\n" +
				"Destroying a user deactivates the account rather than erasing it, which is what " +
				"the API's `DELETE /users/{id}` does: the person's messages stay where they are and " +
				"the account can be reactivated. Erasing an account for good is a separate, " +
				"irreversible operation that Terraform does not perform.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("user"),
				"username": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Username, which appears wherever the person is mentioned. " +
						"Lower-case letters, numbers, periods, dashes and underscores.",
					Validators: []validatorString{usernameValidator()},
				},
				"email": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Email address of the account. Must be unique on the server.",
					Validators:          []validatorString{notEmpty("email")},
				},
				"password": schema.StringAttribute{
					Optional:  true,
					Sensitive: true,
					MarkdownDescription: "Password for the account. Required unless `auth_service` " +
						"names a single sign-on provider. Mattermost never returns a password, so " +
						"the provider cannot detect one changed outside Terraform.",
				},
				"first_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Given name.",
				},
				"last_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Family name.",
				},
				"nickname": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Nickname shown alongside the username.",
				},
				"position": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Job title shown on the person's profile.",
				},
				"locale": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Interface language, as a locale code such as `en` or `fr`. " +
						"Defaults to the server's default locale.",
				},
				"roles": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Space-separated system roles, for example " +
						"`system_user system_admin`. Defaults to `system_user`. The provider keeps " +
						"the list sorted so that a reordering on the server does not read as a change.",
				},
				"props": schema.MapAttribute{
					Optional:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Arbitrary string properties stored against the account.",
				},
				"notify_props": schema.MapAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Notification settings, for example `desktop`, `email`, " +
						"`push` and `mention_keys`.\n\nOnly the keys named here are managed. " +
						"Mattermost fills in every key it knows about, and the rest are left alone " +
						"rather than reported as drift; removing a key from this map returns that " +
						"setting to the server's default.",
				},
				"timezone": schema.MapAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Timezone settings: `useAutomaticTimezone`, " +
						"`automaticTimezone` and `manualTimezone`.",
				},
				"auth_service": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Single sign-on provider the account authenticates against: " +
						"`ldap`, `saml`, `gitlab`, `google`, `office365` or `openid`. Unset means the " +
						"account signs in with an email address and password.",
				},
				"auth_data": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Identifier of the account at the single sign-on provider. " +
						"Required when `auth_service` is set.",
				},
				"active": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the account is active. Setting it to `false` " +
						"deactivates the account without erasing it.",
				},
				"email_verified": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the email address has been verified.\n\nThis is " +
						"read-only. Mattermost offers no way to set the flag: " +
						"`POST /users/{id}/email/verify/member` answers 200 and leaves it untouched, " +
						"and `PUT /users/{id}` echoes an `email_verified` back without storing it. " +
						"The server only maintains the flag at all when " +
						"`EmailSettings.RequireEmailVerification` is enabled.",
				},
				"guest": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the account is a guest, which restricts it to the " +
						"channels it is explicitly added to. Requires a licence with guest accounts.",
				},
				"mfa_active": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether multi-factor authentication is set up on the " +
						"account. It can only be enabled by the person themselves.",
				},
				"is_bot": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the account belongs to a bot. Use `mattermost_bot` " +
						"to create one.",
				},
				"last_login": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the person last signed in (RFC 3339).",
				},
			}, timestampAttributes("user")),
		},
		createFn: createUser,
		readFn:   readUser,
		updateFn: updateUser,
		deleteFn: deleteUser,
	}
}

// createUser creates the account and then applies the settings that are not
// part of the create payload.
func createUser(
	ctx context.Context, c *mmclient.Client, plan *userModel, diags *diagnostics,
) (*model.User, error) {
	user := &model.User{
		Username:    strValue(plan.Username),
		Email:       strValue(plan.Email),
		Password:    strValue(plan.Password),
		FirstName:   strValue(plan.FirstName),
		LastName:    strValue(plan.LastName),
		Nickname:    strValue(plan.Nickname),
		Position:    strValue(plan.Position),
		Locale:      strValue(plan.Locale),
		AuthService: strValue(plan.AuthService),
		Props:       toStringMap(ctx, plan.Props, diags),
		NotifyProps: toStringMap(ctx, plan.NotifyProps, diags),
		Timezone:    toStringMap(ctx, plan.Timezone, diags),
	}
	if auth := strValue(plan.AuthData); auth != "" {
		user.AuthData = model.NewPointer(auth)
	}

	if diags.HasError() {
		return nil, nil
	}

	created, _, err := c.CreateUser(ctx, user)
	if err != nil {
		return nil, err
	}

	return applyUserSideEffects(ctx, c, created.Id, plan, nil)
}

// readUser fetches the account.
func readUser(
	ctx context.Context, c *mmclient.Client, id string, _ *userModel,
) (*model.User, error) {
	user, _, err := c.GetUser(ctx, id, "")

	return user, err
}

// updateUser applies a plan to an existing account.
func updateUser(
	ctx context.Context, c *mmclient.Client, id string, plan, prior *userModel, diags *diagnostics,
) (*model.User, error) {
	patch := &model.UserPatch{
		Username:    model.NewPointer(strValue(plan.Username)),
		Email:       model.NewPointer(strValue(plan.Email)),
		FirstName:   model.NewPointer(strValue(plan.FirstName)),
		LastName:    model.NewPointer(strValue(plan.LastName)),
		Nickname:    model.NewPointer(strValue(plan.Nickname)),
		Position:    model.NewPointer(strValue(plan.Position)),
		Props:       toStringMap(ctx, plan.Props, diags),
		NotifyProps: toStringMap(ctx, plan.NotifyProps, diags),
		Timezone:    toStringMap(ctx, plan.Timezone, diags),
	}
	if locale := strValue(plan.Locale); locale != "" {
		patch.Locale = model.NewPointer(locale)
	}

	if diags.HasError() {
		return nil, nil
	}

	if _, _, err := c.PatchUser(ctx, id, patch); err != nil {
		return nil, err
	}

	// The password has no place in the patch: it goes through its own
	// endpoint, and only when it actually changed.
	if pw := strValue(plan.Password); pw != "" && pw != strValue(prior.Password) {
		if _, err := c.UpdateUserPassword(ctx, id, strValue(prior.Password), pw); err != nil {
			return nil, err
		}
	}

	if strValue(plan.AuthService) != strValue(prior.AuthService) ||
		strValue(plan.AuthData) != strValue(prior.AuthData) {
		auth := &model.UserAuth{AuthService: strValue(plan.AuthService)}
		if data := strValue(plan.AuthData); data != "" {
			auth.AuthData = model.NewPointer(data)
		}
		if _, _, err := c.UpdateUserAuth(ctx, id, auth); err != nil {
			return nil, err
		}
	}

	return applyUserSideEffects(ctx, c, id, plan, prior)
}

// applyUserSideEffects applies the settings that live behind their own
// endpoints — roles, guest status, activation and email verification — and
// returns the account as it stands afterwards.
func applyUserSideEffects(
	ctx context.Context, c *mmclient.Client, id string, plan, prior *userModel,
) (*model.User, error) {
	if roles := strValue(plan.Roles); roles != "" && (prior == nil || roles != strValue(prior.Roles)) {
		if _, err := c.UpdateUserRoles(ctx, id, roles); err != nil {
			return nil, err
		}
	}

	// Guest status is a role change, but it has to go through the promote and
	// demote endpoints so that the person's channel memberships are fixed up
	// with it.
	if !plan.Guest.IsNull() && !plan.Guest.IsUnknown() {
		wasGuest := prior != nil && boolValue(prior.Guest)
		if want := plan.Guest.ValueBool(); want != wasGuest {
			if err := setUserGuest(ctx, c, id, want); err != nil {
				return nil, err
			}
		}
	}

	// Activation goes last: a deactivated account rejects most other changes.
	if !plan.Active.IsNull() && !plan.Active.IsUnknown() {
		wasActive := prior == nil || boolValue(prior.Active)
		if want := plan.Active.ValueBool(); want != wasActive || prior == nil {
			if _, err := c.UpdateUserActive(ctx, id, want); err != nil {
				return nil, err
			}
		}
	}

	user, _, err := c.GetUser(ctx, id, "")

	return user, err
}

// setUserGuest promotes or demotes an account between guest and full member.
func setUserGuest(ctx context.Context, c *mmclient.Client, id string, guest bool) error {
	if guest {
		_, err := c.DemoteUserToGuest(ctx, id)

		return err
	}

	_, err := c.PromoteGuestToUser(ctx, id)

	return err
}

// deleteUser deactivates the account.
func deleteUser(ctx context.Context, c *mmclient.Client, id string, _ *userModel) error {
	_, err := c.DeleteUser(ctx, id)

	return err
}
