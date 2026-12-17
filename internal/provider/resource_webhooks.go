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
	_ resource.Resource                = (*incomingWebhookResource)(nil)
	_ resource.ResourceWithConfigure   = (*incomingWebhookResource)(nil)
	_ resource.ResourceWithImportState = (*incomingWebhookResource)(nil)
)

type incomingWebhookResource = crud[incomingWebhookModel, model.IncomingWebhook, *incomingWebhookModel]

type incomingWebhookModel struct {
	ID            types.String `tfsdk:"id"`
	ChannelID     types.String `tfsdk:"channel_id"`
	TeamID        types.String `tfsdk:"team_id"`
	DisplayName   types.String `tfsdk:"display_name"`
	Description   types.String `tfsdk:"description"`
	Username      types.String `tfsdk:"username"`
	IconURL       types.String `tfsdk:"icon_url"`
	ChannelLocked types.Bool   `tfsdk:"channel_locked"`
	UserID        types.String `tfsdk:"user_id"`
	URL           types.String `tfsdk:"url"`
	CreateAt      types.String `tfsdk:"create_at"`
	UpdateAt      types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *incomingWebhookModel) GetID() types.String { return m.ID }

// Apply copies an API incoming webhook into the model.
func (m *incomingWebhookModel) Apply(h *model.IncomingWebhook) {
	m.ID = types.StringValue(h.Id)
	m.ChannelID = types.StringValue(h.ChannelId)
	m.TeamID = optString(h.TeamId)
	m.DisplayName = optString(h.DisplayName)
	m.Description = optString(h.Description)
	m.Username = optString(h.Username)
	m.IconURL = optString(h.IconURL)
	m.ChannelLocked = types.BoolValue(h.ChannelLocked)
	m.UserID = optString(h.UserId)
	m.CreateAt = millisString(h.CreateAt)
	m.UpdateAt = millisString(h.UpdateAt)
	// The post URL is not a field on the object; it is the server address
	// plus the hook's ID, and it is filled in by the resource.
}

// NewIncomingWebhookResource returns the mattermost_incoming_webhook resource.
func NewIncomingWebhookResource() resource.Resource {
	return &incomingWebhookResource{
		name:  "incoming_webhook",
		label: "incoming webhook",
		schema: schema.Schema{
			MarkdownDescription: "An incoming webhook: a URL that posts a message into a channel " +
				"when something outside Mattermost sends it one.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("webhook"),
				"channel_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the channel the webhook posts into by default.",
					Validators:          []validatorString{idValidator("channel ID")},
				},
				"team_id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "ID of the team the webhook belongs to, which follows from " +
						"its channel.",
				},
				"display_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Name of the webhook, shown in the integrations list.",
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the webhook is for.",
				},
				"username": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Username to post as, overriding the one on the account " +
						"that created the webhook. Requires " +
						"`ServiceSettings.EnablePostUsernameOverride`.",
				},
				"icon_url": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Profile picture to post with. Requires " +
						"`ServiceSettings.EnablePostIconOverride`.",
				},
				"channel_locked": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the webhook may only post into `channel_id`. When " +
						"false, a caller may name another channel in the payload.",
				},
				"user_id": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "ID of the user the webhook posts as. Defaults to " +
						"the caller. Setting it to another user (for example a bot) " +
						"requires `manage_others_incoming_webhooks`. Immutable: " +
						"changing it recreates the webhook.",
					PlanModifiers: []planModifierString{useStateForUnknown(), requiresReplace()},
				},
				"url": schema.StringAttribute{
					Computed:  true,
					Sensitive: true,
					MarkdownDescription: "The address to POST a message to. Anyone holding it can " +
						"post into the channel, so it is treated as a secret.",
				},
			}, timestampAttributes("webhook")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *incomingWebhookModel, _ *diagnostics,
		) (*model.IncomingWebhook, error) {
			hook, _, err := c.CreateIncomingWebhook(ctx, plan.hook(""))
			if err != nil {
				return nil, err
			}
			plan.setURL(c, hook.Id)

			return hook, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, state *incomingWebhookModel,
		) (*model.IncomingWebhook, error) {
			hook, _, err := c.GetIncomingWebhook(ctx, id, "")
			if err != nil {
				return nil, err
			}
			state.setURL(c, hook.Id)

			return hook, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *incomingWebhookModel, _ *diagnostics,
		) (*model.IncomingWebhook, error) {
			hook, _, err := c.UpdateIncomingWebhook(ctx, plan.hook(id))
			if err != nil {
				return nil, err
			}
			plan.setURL(c, hook.Id)

			return hook, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *incomingWebhookModel,
		) error {
			_, err := c.DeleteIncomingWebhook(ctx, id)

			return err
		},
	}
}

// hook renders the plan as the API object, which the update endpoint takes
// whole rather than as a patch.
func (m *incomingWebhookModel) hook(id string) *model.IncomingWebhook {
	return &model.IncomingWebhook{
		Id:            id,
		UserId:        strValue(m.UserID),
		ChannelId:     strValue(m.ChannelID),
		DisplayName:   strValue(m.DisplayName),
		Description:   strValue(m.Description),
		Username:      strValue(m.Username),
		IconURL:       strValue(m.IconURL),
		ChannelLocked: boolValue(m.ChannelLocked),
	}
}

// setURL fills in the address callers post to, which the API does not return
// as a field of the webhook.
func (m *incomingWebhookModel) setURL(c *mmclient.Client, id string) {
	m.URL = types.StringValue(c.ServerURL() + "/hooks/" + id)
}

var (
	_ resource.Resource                = (*outgoingWebhookResource)(nil)
	_ resource.ResourceWithConfigure   = (*outgoingWebhookResource)(nil)
	_ resource.ResourceWithImportState = (*outgoingWebhookResource)(nil)
)

type outgoingWebhookResource = crud[outgoingWebhookModel, model.OutgoingWebhook, *outgoingWebhookModel]

type outgoingWebhookModel struct {
	ID           types.String `tfsdk:"id"`
	TeamID       types.String `tfsdk:"team_id"`
	ChannelID    types.String `tfsdk:"channel_id"`
	DisplayName  types.String `tfsdk:"display_name"`
	Description  types.String `tfsdk:"description"`
	TriggerWords types.Set    `tfsdk:"trigger_words"`
	TriggerWhen  types.Int64  `tfsdk:"trigger_when"`
	CallbackURLs types.Set    `tfsdk:"callback_urls"`
	ContentType  types.String `tfsdk:"content_type"`
	Username     types.String `tfsdk:"username"`
	IconURL      types.String `tfsdk:"icon_url"`
	Token        types.String `tfsdk:"token"`
	CreatorID    types.String `tfsdk:"creator_id"`
	CreateAt     types.String `tfsdk:"create_at"`
	UpdateAt     types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *outgoingWebhookModel) GetID() types.String { return m.ID }

// Apply copies an API outgoing webhook into the model.
func (m *outgoingWebhookModel) Apply(h *model.OutgoingWebhook) {
	m.ID = types.StringValue(h.Id)
	m.TeamID = types.StringValue(h.TeamId)
	m.ChannelID = optString(h.ChannelId)
	m.DisplayName = optString(h.DisplayName)
	m.Description = optString(h.Description)
	m.TriggerWords = applyStringSet(m.TriggerWords, h.TriggerWords)
	m.TriggerWhen = types.Int64Value(int64(h.TriggerWhen))
	m.CallbackURLs = applyStringSet(m.CallbackURLs, h.CallbackURLs)
	m.ContentType = optString(h.ContentType)
	m.Username = optString(h.Username)
	m.IconURL = optString(h.IconURL)
	m.Token = optString(h.Token)
	m.CreatorID = optString(h.CreatorId)
	m.CreateAt = millisString(h.CreateAt)
	m.UpdateAt = millisString(h.UpdateAt)
}

// NewOutgoingWebhookResource returns the mattermost_outgoing_webhook resource.
func NewOutgoingWebhookResource() resource.Resource {
	return &outgoingWebhookResource{
		name:  "outgoing_webhook",
		label: "outgoing webhook",
		schema: schema.Schema{
			MarkdownDescription: "An outgoing webhook: Mattermost posts to an address of yours when " +
				"a message in a channel starts with one of the trigger words.\n\n" +
				"Outgoing webhooks only fire in public channels.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("webhook"),
				"team_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the team the webhook belongs to.",
					Validators:          []validatorString{idValidator("team ID")},
				},
				"channel_id": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "ID of the channel to watch. Leave it unset to watch every " +
						"public channel in the team, in which case `trigger_words` is required.",
					Validators: []validatorString{idValidator("channel ID")},
				},
				"display_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Name of the webhook, shown in the integrations list.",
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the webhook is for.",
				},
				"trigger_words": schema.SetAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Words that start a message the webhook should fire on. " +
						"Required unless `channel_id` is set.",
				},
				"trigger_when": schema.Int64Attribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "When to fire: `0` when a message starts with a trigger " +
						"word, `1` when a message is exactly a trigger word. Defaults to `0`.",
					Validators: []validatorInt64{triggerWhenValidator()},
				},
				"callback_urls": schema.SetAttribute{
					Required:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Addresses Mattermost posts to when the webhook fires.",
				},
				"content_type": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "How the payload is encoded: " +
						"`application/x-www-form-urlencoded` or `application/json`. Defaults to the " +
						"form encoding.",
					Validators: []validatorString{contentTypeValidator()},
				},
				"username": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Username the webhook's replies are posted as. Requires " +
						"`ServiceSettings.EnablePostUsernameOverride`.",
				},
				"icon_url": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Profile picture the webhook's replies are posted with. " +
						"Requires `ServiceSettings.EnablePostIconOverride`.",
				},
				"token": schema.StringAttribute{
					Computed:  true,
					Sensitive: true,
					MarkdownDescription: "Token Mattermost sends with each request, for your endpoint " +
						"to check that the call really came from this webhook.",
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who created the webhook.",
				},
			}, timestampAttributes("webhook")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *outgoingWebhookModel, d *diagnostics,
		) (*model.OutgoingWebhook, error) {
			hook, _, err := c.CreateOutgoingWebhook(ctx, plan.hook(ctx, "", "", d))

			return hook, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *outgoingWebhookModel,
		) (*model.OutgoingWebhook, error) {
			hook, _, err := c.GetOutgoingWebhook(ctx, id)

			return hook, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *outgoingWebhookModel, d *diagnostics,
		) (*model.OutgoingWebhook, error) {
			current, _, err := c.GetOutgoingWebhook(ctx, id)
			if err != nil {
				return nil, err
			}

			hook, _, err := c.UpdateOutgoingWebhook(ctx, plan.hook(ctx, id, current.Token, d))

			return hook, err
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *outgoingWebhookModel,
		) error {
			_, err := c.DeleteOutgoingWebhook(ctx, id)

			return err
		},
	}
}

// hook renders the plan as the API object.
//
// token carries the hook's existing token on an update. The endpoint takes a
// whole webhook and stores the token from the body verbatim, so leaving it out
// would rotate a secret the practitioner never asked to change.
func (m *outgoingWebhookModel) hook(
	ctx context.Context, id, token string, diags *diagnostics,
) *model.OutgoingWebhook {
	return &model.OutgoingWebhook{
		Id:           id,
		Token:        token,
		TeamId:       strValue(m.TeamID),
		ChannelId:    strValue(m.ChannelID),
		DisplayName:  strValue(m.DisplayName),
		Description:  strValue(m.Description),
		TriggerWords: toStringSlice(ctx, m.TriggerWords, diags),
		TriggerWhen:  intValue(m.TriggerWhen),
		CallbackURLs: toStringSlice(ctx, m.CallbackURLs, diags),
		ContentType:  strValue(m.ContentType),
		Username:     strValue(m.Username),
		IconURL:      strValue(m.IconURL),
	}
}
