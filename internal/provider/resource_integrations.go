package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- slash commands ------------------------------------------------------

var (
	_ resource.Resource                = (*commandResource)(nil)
	_ resource.ResourceWithConfigure   = (*commandResource)(nil)
	_ resource.ResourceWithImportState = (*commandResource)(nil)
)

type commandResource = crud[commandModel, model.Command, *commandModel]

type commandModel struct {
	ID               types.String `tfsdk:"id"`
	TeamID           types.String `tfsdk:"team_id"`
	Trigger          types.String `tfsdk:"trigger"`
	URL              types.String `tfsdk:"url"`
	Method           types.String `tfsdk:"method"`
	DisplayName      types.String `tfsdk:"display_name"`
	Description      types.String `tfsdk:"description"`
	Username         types.String `tfsdk:"username"`
	IconURL          types.String `tfsdk:"icon_url"`
	AutoComplete     types.Bool   `tfsdk:"auto_complete"`
	AutoCompleteDesc types.String `tfsdk:"auto_complete_desc"`
	AutoCompleteHint types.String `tfsdk:"auto_complete_hint"`
	Token            types.String `tfsdk:"token"`
	CreatorID        types.String `tfsdk:"creator_id"`
	PluginID         types.String `tfsdk:"plugin_id"`
	CreateAt         types.String `tfsdk:"create_at"`
	UpdateAt         types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *commandModel) GetID() types.String { return m.ID }

// Apply copies an API slash command into the model.
func (m *commandModel) Apply(cmd *model.Command) {
	m.ID = types.StringValue(cmd.Id)
	m.TeamID = types.StringValue(cmd.TeamId)
	m.Trigger = types.StringValue(cmd.Trigger)
	m.URL = types.StringValue(cmd.URL)
	m.Method = types.StringValue(cmd.Method)
	m.DisplayName = optString(cmd.DisplayName)
	m.Description = optString(cmd.Description)
	m.Username = optString(cmd.Username)
	m.IconURL = optString(cmd.IconURL)
	m.AutoComplete = types.BoolValue(cmd.AutoComplete)
	m.AutoCompleteDesc = optString(cmd.AutoCompleteDesc)
	m.AutoCompleteHint = optString(cmd.AutoCompleteHint)
	m.Token = optString(cmd.Token)
	m.CreatorID = optString(cmd.CreatorId)
	m.PluginID = optString(cmd.PluginId)
	m.CreateAt = millisString(cmd.CreateAt)
	m.UpdateAt = millisString(cmd.UpdateAt)
}

// command renders the plan as the API object. token carries the command's
// existing token on an update, for the same reason an outgoing webhook's does:
// the endpoint takes a whole command and stores what the body holds.
func (m *commandModel) command(id, token string) *model.Command {
	method := strValue(m.Method)
	if method == "" {
		method = model.CommandMethodPost
	}

	return &model.Command{
		Id:               id,
		Token:            token,
		TeamId:           strValue(m.TeamID),
		Trigger:          strValue(m.Trigger),
		URL:              strValue(m.URL),
		Method:           method,
		DisplayName:      strValue(m.DisplayName),
		Description:      strValue(m.Description),
		Username:         strValue(m.Username),
		IconURL:          strValue(m.IconURL),
		AutoComplete:     boolValue(m.AutoComplete),
		AutoCompleteDesc: strValue(m.AutoCompleteDesc),
		AutoCompleteHint: strValue(m.AutoCompleteHint),
	}
}

// NewCommandResource returns the mattermost_command resource.
func NewCommandResource() resource.Resource {
	return &commandResource{
		name:  "command",
		label: "slash command",
		schema: schema.Schema{
			MarkdownDescription: "A custom slash command, which posts to an address of yours when " +
				"someone types its trigger.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("command"),
				"team_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the team the command belongs to.",
					Validators:          []validatorString{idValidator("team ID")},
				},
				"trigger": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Word that invokes the command, without the leading slash. " +
						"Must be unique within the team.",
					Validators: []validatorString{notEmpty("trigger")},
				},
				"url": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Address Mattermost sends the command to.",
					Validators:          []validatorString{notEmpty("url")},
				},
				"method": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "HTTP method used to call `url`: `P` for POST or `G` for " +
						"GET. Defaults to `P`.",
					Validators: []validatorString{commandMethodValidator()},
				},
				"display_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Name of the command, shown in the integrations list.",
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the command does.",
				},
				"username": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Username the command's response is posted as. Requires " +
						"`ServiceSettings.EnablePostUsernameOverride`.",
				},
				"icon_url": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Profile picture the command's response is posted with. " +
						"Requires `ServiceSettings.EnablePostIconOverride`.",
				},
				"auto_complete": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the command is offered in the autocomplete list " +
						"when someone types a slash.",
				},
				"auto_complete_desc": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Description shown in the autocomplete list.",
				},
				"auto_complete_hint": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Argument hint shown in the autocomplete list, for example " +
						"`[message]`.",
				},
				"token": schema.StringAttribute{
					Computed:  true,
					Sensitive: true,
					MarkdownDescription: "Token Mattermost sends with each request, for your endpoint " +
						"to check that the call really came from this command.",
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who created the command.",
				},
				"plugin_id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "ID of the plugin that registered the command, when one " +
						"did rather than a person.",
				},
			}, timestampAttributes("command")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *commandModel, _ *diagnostics,
		) (*model.Command, error) {
			cmd, _, err := c.CreateCommand(ctx, plan.command("", ""))

			return cmd, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *commandModel,
		) (*model.Command, error) {
			cmd, _, err := c.GetCommandById(ctx, id)

			return cmd, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, prior *commandModel, _ *diagnostics,
		) (*model.Command, error) {
			current, _, err := c.GetCommandById(ctx, id)
			if err != nil {
				return nil, err
			}

			cmd, _, err := c.UpdateCommand(ctx, plan.command(id, current.Token))
			if err != nil {
				return nil, err
			}

			// A command can be moved between teams, which the update endpoint
			// does not do.
			if want := strValue(plan.TeamID); want != strValue(prior.TeamID) {
				if _, err := c.MoveCommand(ctx, want, id); err != nil {
					return nil, err
				}

				cmd, _, err = c.GetCommandById(ctx, id)
				if err != nil {
					return nil, err
				}
			}

			return cmd, nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *commandModel) error {
			_, err := c.DeleteCommand(ctx, id)

			return err
		},
	}
}

// --- OAuth applications --------------------------------------------------

var (
	_ resource.Resource                = (*oauthAppResource)(nil)
	_ resource.ResourceWithConfigure   = (*oauthAppResource)(nil)
	_ resource.ResourceWithImportState = (*oauthAppResource)(nil)
)

type oauthAppResource = crud[oauthAppModel, model.OAuthApp, *oauthAppModel]

type oauthAppModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	CallbackURLs types.Set    `tfsdk:"callback_urls"`
	Homepage     types.String `tfsdk:"homepage"`
	IconURL      types.String `tfsdk:"icon_url"`
	IsTrusted    types.Bool   `tfsdk:"is_trusted"`
	ClientSecret types.String `tfsdk:"client_secret"`
	CreatorID    types.String `tfsdk:"creator_id"`
	CreateAt     types.String `tfsdk:"create_at"`
	UpdateAt     types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *oauthAppModel) GetID() types.String { return m.ID }

// Apply copies an API OAuth application into the model.
func (m *oauthAppModel) Apply(a *model.OAuthApp) {
	m.ID = types.StringValue(a.Id)
	m.Name = types.StringValue(a.Name)
	m.Description = optString(a.Description)
	m.CallbackURLs = applyStringSet(m.CallbackURLs, a.CallbackUrls)
	m.Homepage = optString(a.Homepage)
	m.IconURL = optString(a.IconURL)
	m.IsTrusted = types.BoolValue(a.IsTrusted)
	m.CreatorID = optString(a.CreatorId)
	m.CreateAt = millisString(a.CreateAt)
	m.UpdateAt = millisString(a.UpdateAt)

	// The secret comes back only when the app is created or the secret is
	// regenerated; a plain read answers with a blank, which must not
	// overwrite what is already in state.
	if a.ClientSecret != "" {
		m.ClientSecret = types.StringValue(a.ClientSecret)
	}
}

// app renders the plan as the API object.
func (m *oauthAppModel) app(ctx context.Context, id string, diags *diagnostics) *model.OAuthApp {
	return &model.OAuthApp{
		Id:           id,
		Name:         strValue(m.Name),
		Description:  strValue(m.Description),
		CallbackUrls: toStringSlice(ctx, m.CallbackURLs, diags),
		Homepage:     strValue(m.Homepage),
		IconURL:      strValue(m.IconURL),
		IsTrusted:    boolValue(m.IsTrusted),
	}
}

// NewOAuthAppResource returns the mattermost_oauth_app resource.
func NewOAuthAppResource() resource.Resource {
	return &oauthAppResource{
		name:  "oauth_app",
		label: "OAuth application",
		schema: schema.Schema{
			MarkdownDescription: "An OAuth 2.0 application registered with Mattermost as an identity " +
				"provider, so that a service of yours can sign people in with their Mattermost " +
				"account.\n\nRequires `ServiceSettings.EnableOAuthServiceProvider`.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("application, which is also its OAuth client ID"),
				"name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the application, shown on the authorisation page.",
					Validators:          []validatorString{notEmpty("name")},
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the application does, shown on the authorisation page.",
				},
				"callback_urls": schema.SetAttribute{
					Required:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Addresses Mattermost will redirect back to after someone " +
						"authorises the application.",
				},
				"homepage": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Address of the application's home page.",
					Validators:          []validatorString{notEmpty("homepage")},
				},
				"icon_url": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Icon shown on the authorisation page.",
				},
				"is_trusted": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the application is trusted, which skips the " +
						"authorisation page for people signing in to it.",
				},
				"client_secret": schema.StringAttribute{
					Computed:      true,
					Sensitive:     true,
					PlanModifiers: []planModifierString{useStateForUnknown()},
					MarkdownDescription: "OAuth client secret.\n\nMattermost returns it only when " +
						"the application is created, so a resource imported into Terraform will not " +
						"have one until the secret is regenerated in the system console.",
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who registered the application.",
				},
			}, timestampAttributes("application")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *oauthAppModel, d *diagnostics,
		) (*model.OAuthApp, error) {
			app, _, err := c.CreateOAuthApp(ctx, plan.app(ctx, "", d))

			return app, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *oauthAppModel,
		) (*model.OAuthApp, error) {
			app, _, err := c.GetOAuthApp(ctx, id)

			return app, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, _ *oauthAppModel, d *diagnostics,
		) (*model.OAuthApp, error) {
			app, _, err := c.UpdateOAuthApp(ctx, plan.app(ctx, id, d))

			return app, err
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *oauthAppModel) error {
			_, err := c.DeleteOAuthApp(ctx, id)

			return err
		},
	}
}

// --- user access tokens --------------------------------------------------

var (
	_ resource.Resource                = (*userAccessTokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*userAccessTokenResource)(nil)
	_ resource.ResourceWithImportState = (*userAccessTokenResource)(nil)
)

type userAccessTokenResource = crud[userAccessTokenModel, model.UserAccessToken, *userAccessTokenModel]

type userAccessTokenModel struct {
	ID          types.String `tfsdk:"id"`
	UserID      types.String `tfsdk:"user_id"`
	Description types.String `tfsdk:"description"`
	ExpiresAt   types.String `tfsdk:"expires_at"`
	IsActive    types.Bool   `tfsdk:"is_active"`
	Token       types.String `tfsdk:"token"`
}

// GetID reports the identifier held in state.
func (m *userAccessTokenModel) GetID() types.String { return m.ID }

// Apply copies an API access token into the model.
func (m *userAccessTokenModel) Apply(t *model.UserAccessToken) {
	m.ID = types.StringValue(t.Id)
	m.UserID = types.StringValue(t.UserId)
	m.Description = optString(t.Description)
	m.ExpiresAt = millisString(t.ExpiresAt)
	m.IsActive = types.BoolValue(t.IsActive)

	// The token itself is returned only when it is created; a plain read
	// answers with a blank, which must not overwrite what is in state.
	if t.Token != "" {
		m.Token = types.StringValue(t.Token)
	}
}

// NewUserAccessTokenResource returns the mattermost_user_access_token
// resource.
func NewUserAccessTokenResource() resource.Resource {
	return &userAccessTokenResource{
		name:  "user_access_token",
		label: "personal access token",
		schema: schema.Schema{
			MarkdownDescription: "A personal access token for a user or bot, used to authenticate " +
				"against the API.\n\nRequires " +
				"`ServiceSettings.EnableUserAccessTokens`. The token's owner must hold the " +
				"`system_user_access_token` role, which `mattermost_user.roles` can grant; a bot " +
				"created with `mattermost_bot` may hold tokens without it.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("token"),
				"user_id": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "ID of the user or bot the token belongs to. A token cannot " +
						"be moved between accounts, so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{idValidator("user ID")},
				},
				"description": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "What the token is for. Mattermost requires one, and it " +
						"cannot be changed after the token is issued.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("description")},
				},
				"expires_at": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "When the token stops working (RFC 3339). Unset means it " +
						"never expires. It cannot be changed after the token is issued.\n\n" +
						"Not every server stores this. Where token expiry is not enabled, " +
						"Mattermost accepts the field, answers `200`, and issues a token that never " +
						"expires. The provider checks what came back and fails rather than leave a " +
						"permanent token where a temporary one was asked for.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{isTimestamp()},
				},
				"is_active": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the token works. Setting it to `false` disables " +
						"the token without revoking it, so it can be enabled again.",
				},
				"token": schema.StringAttribute{
					Computed:      true,
					Sensitive:     true,
					PlanModifiers: []planModifierString{useStateForUnknown()},
					MarkdownDescription: "The token itself.\n\nMattermost returns it only once, when " +
						"the token is created, so a resource imported into Terraform will not have " +
						"one and the token must be reissued to obtain it.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *userAccessTokenModel, d *diagnostics,
		) (*model.UserAccessToken, error) {
			expires := millisFromString(plan.ExpiresAt, "expires_at", d)
			if d.HasError() {
				return nil, nil
			}

			token, _, err := c.CreateUserAccessToken(ctx,
				strValue(plan.UserID), strValue(plan.Description), expires)
			if err != nil {
				return nil, err
			}

			if expires != 0 && token.ExpiresAt == 0 {
				// The server took the request but dropped the expiry. Saying
				// so is the only safe thing to do: the token that now exists
				// never expires, and it has already been issued.
				d.AddAttributeError(pathRoot("expires_at"),
					"This Mattermost server does not store token expiry",
					"The token was created, but the server discarded the expiry and issued one "+
						"that never expires. Revoke it in the system console, and either remove "+
						"`expires_at` or enable token expiry on the server.")

				return nil, nil
			}

			// The issued token is only in this response, so it is stashed
			// before anything else can overwrite the model.
			issued := token.Token

			if !plan.IsActive.IsNull() && !plan.IsActive.IsUnknown() && !plan.IsActive.ValueBool() {
				if _, err := c.DisableUserAccessToken(ctx, token.Id); err != nil {
					return nil, err
				}
				token, _, err = c.GetUserAccessToken(ctx, token.Id)
				if err != nil {
					return nil, err
				}
			}
			token.Token = issued

			return token, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *userAccessTokenModel,
		) (*model.UserAccessToken, error) {
			token, _, err := c.GetUserAccessToken(ctx, id)

			return token, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *userAccessTokenModel, _ *diagnostics,
		) (*model.UserAccessToken, error) {
			// Everything but the active flag requires replacement, so this is
			// only ever reached to enable or disable the token.
			var err error
			if boolValue(plan.IsActive) {
				_, err = c.EnableUserAccessToken(ctx, id)
			} else {
				_, err = c.DisableUserAccessToken(ctx, id)
			}
			if err != nil {
				return nil, err
			}

			token, _, err := c.GetUserAccessToken(ctx, id)

			return token, err
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *userAccessTokenModel,
		) error {
			_, err := c.RevokeUserAccessToken(ctx, id)

			return err
		},
	}
}

// --- outgoing OAuth connections ------------------------------------------

var (
	_ resource.Resource                = (*outgoingOAuthConnectionResource)(nil)
	_ resource.ResourceWithConfigure   = (*outgoingOAuthConnectionResource)(nil)
	_ resource.ResourceWithImportState = (*outgoingOAuthConnectionResource)(nil)
)

type outgoingOAuthConnectionResource = crud[
	outgoingOAuthConnectionModel, model.OutgoingOAuthConnection, *outgoingOAuthConnectionModel]

type outgoingOAuthConnectionModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	GrantType           types.String `tfsdk:"grant_type"`
	ClientID            types.String `tfsdk:"client_id"`
	ClientSecret        types.String `tfsdk:"client_secret"`
	OAuthTokenURL       types.String `tfsdk:"oauth_token_url"`
	Audiences           types.Set    `tfsdk:"audiences"`
	CredentialsUsername types.String `tfsdk:"credentials_username"`
	CredentialsPassword types.String `tfsdk:"credentials_password"`
	CreatorID           types.String `tfsdk:"creator_id"`
	CreateAt            types.String `tfsdk:"create_at"`
	UpdateAt            types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *outgoingOAuthConnectionModel) GetID() types.String { return m.ID }

// Apply copies an API outgoing OAuth connection into the model.
func (m *outgoingOAuthConnectionModel) Apply(conn *model.OutgoingOAuthConnection) {
	m.ID = types.StringValue(conn.Id)
	m.Name = types.StringValue(conn.Name)
	m.GrantType = types.StringValue(string(conn.GrantType))
	m.ClientID = optString(conn.ClientId)
	m.OAuthTokenURL = types.StringValue(conn.OAuthTokenURL)
	m.Audiences = applyStringSet(m.Audiences, conn.Audiences)
	m.CreatorID = optString(conn.CreatorId)
	m.CreateAt = millisString(conn.CreateAt)
	m.UpdateAt = millisString(conn.UpdateAt)

	// The secrets are never returned; whatever the configuration holds stays
	// in state rather than being blanked by a read.
	if username := model.SafeDereference(conn.CredentialsUsername); username != "" {
		m.CredentialsUsername = types.StringValue(username)
	}
}

// connection renders the plan as the API object.
func (m *outgoingOAuthConnectionModel) connection(
	ctx context.Context, id string, diags *diagnostics,
) *model.OutgoingOAuthConnection {
	conn := &model.OutgoingOAuthConnection{
		Id:            id,
		Name:          strValue(m.Name),
		GrantType:     model.OutgoingOAuthConnectionGrantType(strValue(m.GrantType)),
		ClientId:      strValue(m.ClientID),
		ClientSecret:  strValue(m.ClientSecret),
		OAuthTokenURL: strValue(m.OAuthTokenURL),
		Audiences:     toStringSlice(ctx, m.Audiences, diags),
	}

	if username := strValue(m.CredentialsUsername); username != "" {
		conn.CredentialsUsername = model.NewPointer(username)
	}
	if password := strValue(m.CredentialsPassword); password != "" {
		conn.CredentialsPassword = model.NewPointer(password)
	}

	return conn
}

// outgoingOAuthConnectionMissing is the identifier Mattermost answers with
// when an outgoing OAuth connection does not exist.
const outgoingOAuthConnectionMissing = "api.context.outgoing_oauth_connection.list_connections.app_error"

// outgoingOAuthConnectionGone reports whether err says the connection is not
// there.
//
// Reading one that does not exist is answered with a 500 and an identifier
// about *listing* connections, rather than with the 404 every other object
// gets, so the generic "is it gone" test cannot recognise it.
func outgoingOAuthConnectionGone(err error) bool {
	return mmclient.ErrorID(err) == outgoingOAuthConnectionMissing
}

// NewOutgoingOAuthConnectionResource returns the
// mattermost_outgoing_oauth_connection resource.
func NewOutgoingOAuthConnectionResource() resource.Resource {
	return &outgoingOAuthConnectionResource{
		name:  "outgoing_oauth_connection",
		label: "outgoing OAuth connection",
		schema: schema.Schema{
			MarkdownDescription: "Credentials Mattermost uses to authenticate itself to an outside " +
				"service, so that outgoing webhooks and slash commands pointed at that service " +
				"carry an OAuth token.\n\nRequires a licence with outgoing OAuth connections and " +
				"`ServiceSettings.EnableOutgoingOAuthConnections`.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("connection"),
				"name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the connection, shown in the system console.",
					Validators:          []validatorString{notEmpty("name")},
				},
				"grant_type": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "OAuth grant to use: `client_credentials`, or `password` " +
						"together with `credentials_username` and `credentials_password`.",
					Validators: []validatorString{
						oneOf("grant type", "client_credentials", "password"),
					},
				},
				"client_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "OAuth client ID issued by the outside service.",
					Validators:          []validatorString{notEmpty("client_id")},
				},
				"client_secret": schema.StringAttribute{
					Required:  true,
					Sensitive: true,
					MarkdownDescription: "OAuth client secret issued by the outside service. " +
						"Mattermost never returns it, so the provider cannot detect one changed " +
						"outside Terraform.",
					Validators: []validatorString{notEmpty("client_secret")},
				},
				"oauth_token_url": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Address of the outside service's token endpoint.",
					Validators:          []validatorString{notEmpty("oauth_token_url")},
				},
				"audiences": schema.SetAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Addresses this connection's token may be sent to. An " +
						"outgoing request is only signed when its URL matches one of them.",
				},
				"credentials_username": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Username, for the `password` grant.",
				},
				"credentials_password": schema.StringAttribute{
					Optional:            true,
					Sensitive:           true,
					MarkdownDescription: "Password, for the `password` grant. Never returned.",
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who created the connection.",
				},
			}, timestampAttributes("connection")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *outgoingOAuthConnectionModel, d *diagnostics,
		) (*model.OutgoingOAuthConnection, error) {
			conn, _, err := c.CreateOutgoingOAuthConnection(ctx, plan.connection(ctx, "", d))

			return conn, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *outgoingOAuthConnectionModel,
		) (*model.OutgoingOAuthConnection, error) {
			conn, _, err := c.GetOutgoingOAuthConnection(ctx, id)
			if outgoingOAuthConnectionGone(err) {
				return nil, nil
			}

			return conn, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *outgoingOAuthConnectionModel, d *diagnostics,
		) (*model.OutgoingOAuthConnection, error) {
			conn, _, err := c.UpdateOutgoingOAuthConnection(ctx, plan.connection(ctx, id, d))

			return conn, err
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *outgoingOAuthConnectionModel,
		) error {
			_, err := c.DeleteOutgoingOAuthConnection(ctx, id)

			return err
		},
	}
}
