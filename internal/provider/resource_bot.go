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
	_ resource.Resource                = (*botResource)(nil)
	_ resource.ResourceWithConfigure   = (*botResource)(nil)
	_ resource.ResourceWithImportState = (*botResource)(nil)
)

type botResource = crud[botModel, model.Bot, *botModel]

type botModel struct {
	ID          types.String `tfsdk:"id"`
	Username    types.String `tfsdk:"username"`
	DisplayName types.String `tfsdk:"display_name"`
	Description types.String `tfsdk:"description"`
	OwnerID     types.String `tfsdk:"owner_id"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	CreateAt    types.String `tfsdk:"create_at"`
	UpdateAt    types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state. A bot is keyed by the ID of the
// user account behind it, which is what every endpoint takes.
func (m *botModel) GetID() types.String { return m.ID }

// Apply copies an API bot into the model.
func (m *botModel) Apply(b *model.Bot) {
	m.ID = types.StringValue(b.UserId)
	m.Username = types.StringValue(b.Username)
	m.DisplayName = optString(b.DisplayName)
	m.Description = optString(b.Description)
	m.OwnerID = optString(b.OwnerId)
	m.Enabled = types.BoolValue(b.DeleteAt == 0)
	m.CreateAt = millisString(b.CreateAt)
	m.UpdateAt = millisString(b.UpdateAt)
}

// NewBotResource returns the mattermost_bot resource.
func NewBotResource() resource.Resource {
	return &botResource{
		name:  "bot",
		label: "bot",
		schema: schema.Schema{
			MarkdownDescription: "A bot account, which posts through the API rather than signing in.\n\n" +
				"A bot is backed by a user account, and `id` is that account's ID: pair this with " +
				"`mattermost_user_access_token` to give the bot a token, and with " +
				"`mattermost_team_member` and `mattermost_channel_member` to put it where it needs " +
				"to post.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("bot's user account"),
				"username": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Username of the bot, which appears on everything it posts.",
					Validators:          []validatorString{usernameValidator()},
				},
				"display_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Name of the bot as it is shown in the user interface.",
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the bot is for.",
				},
				"owner_id": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "ID of the user or OAuth app that owns the bot. Defaults to " +
						"the account the provider authenticates as.",
				},
				"enabled": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the bot is enabled. A disabled bot keeps its " +
						"messages and its tokens but cannot post.",
				},
			}, timestampAttributes("bot")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *botModel, _ *diagnostics,
		) (*model.Bot, error) {
			bot, _, err := c.CreateBot(ctx, &model.Bot{
				Username:    strValue(plan.Username),
				DisplayName: strValue(plan.DisplayName),
				Description: strValue(plan.Description),
			})
			if err != nil {
				return nil, err
			}

			return applyBotState(ctx, c, bot, plan, nil)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *botModel,
		) (*model.Bot, error) {
			// A disabled bot is only returned when deleted bots are asked
			// for, so the lookup includes them and the enabled flag is
			// derived from delete_at.
			bot, _, err := c.GetBotIncludeDeleted(ctx, id, "")

			return bot, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, prior *botModel, _ *diagnostics,
		) (*model.Bot, error) {
			bot, _, err := c.PatchBot(ctx, id, &model.BotPatch{
				Username:    model.NewPointer(strValue(plan.Username)),
				DisplayName: model.NewPointer(strValue(plan.DisplayName)),
				Description: model.NewPointer(strValue(plan.Description)),
			})
			if err != nil {
				return nil, err
			}

			return applyBotState(ctx, c, bot, plan, prior)
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *botModel) error {
			// Mattermost has no delete for a bot: disabling it is the whole
			// of the operation, and the backing user account stays.
			_, _, err := c.DisableBot(ctx, id)

			return err
		},
	}
}

// applyBotState applies the owner and the enabled flag, which are not part of
// the create or patch payloads.
func applyBotState(
	ctx context.Context, c *mmclient.Client, bot *model.Bot, plan, prior *botModel,
) (*model.Bot, error) {
	var err error

	if owner := strValue(plan.OwnerID); owner != "" && owner != bot.OwnerId {
		bot, _, err = c.AssignBot(ctx, bot.UserId, owner)
		if err != nil {
			return nil, err
		}
	}

	if plan.Enabled.IsNull() || plan.Enabled.IsUnknown() {
		return bot, nil
	}

	// Nothing to do when the bot already is what was asked for, both as
	// Terraform last saw it and as the server reports it now. The two can
	// disagree — a bot disabled in the system console since the last plan —
	// and either disagreement is worth acting on.
	wasEnabled := prior == nil || boolValue(prior.Enabled)
	isEnabled := bot.DeleteAt == 0
	want := plan.Enabled.ValueBool()

	if want == wasEnabled && wasEnabled == isEnabled {
		return bot, nil
	}

	if want {
		bot, _, err = c.EnableBot(ctx, bot.UserId)
	} else {
		bot, _, err = c.DisableBot(ctx, bot.UserId)
	}

	return bot, err
}
