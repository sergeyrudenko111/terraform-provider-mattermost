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
	_ resource.Resource                = (*channelResource)(nil)
	_ resource.ResourceWithConfigure   = (*channelResource)(nil)
	_ resource.ResourceWithImportState = (*channelResource)(nil)
)

type channelResource = crud[channelModel, model.Channel, *channelModel]

type channelModel struct {
	ID               types.String `tfsdk:"id"`
	TeamID           types.String `tfsdk:"team_id"`
	Name             types.String `tfsdk:"name"`
	DisplayName      types.String `tfsdk:"display_name"`
	Type             types.String `tfsdk:"type"`
	Header           types.String `tfsdk:"header"`
	Purpose          types.String `tfsdk:"purpose"`
	GroupConstrained types.Bool   `tfsdk:"group_constrained"`
	SchemeID         types.String `tfsdk:"scheme_id"`
	CreatorID        types.String `tfsdk:"creator_id"`
	PolicyID         types.String `tfsdk:"policy_id"`
	Shared           types.Bool   `tfsdk:"shared"`
	CreateAt         types.String `tfsdk:"create_at"`
	UpdateAt         types.String `tfsdk:"update_at"`
	DeleteAt         types.String `tfsdk:"delete_at"`
}

// GetID reports the identifier held in state.
func (m *channelModel) GetID() types.String { return m.ID }

// Apply copies an API channel into the model.
func (m *channelModel) Apply(c *model.Channel) {
	m.ID = types.StringValue(c.Id)
	m.TeamID = optString(c.TeamId)
	m.Name = types.StringValue(c.Name)
	m.DisplayName = types.StringValue(c.DisplayName)
	m.Type = types.StringValue(string(c.Type))
	m.Header = optString(c.Header)
	m.Purpose = optString(c.Purpose)
	m.GroupConstrained = types.BoolValue(model.SafeDereference(c.GroupConstrained))
	m.SchemeID = optString(model.SafeDereference(c.SchemeId))
	m.CreatorID = optString(c.CreatorId)
	m.PolicyID = optString(model.SafeDereference(c.PolicyID))
	m.Shared = types.BoolValue(model.SafeDereference(c.Shared))
	m.CreateAt = millisString(c.CreateAt)
	m.UpdateAt = millisString(c.UpdateAt)
	m.DeleteAt = millisString(c.DeleteAt)
}

// channelPatch renders a plan as the patch the update endpoint takes.
//
// Every text field is sent on every update, empty string included, because
// PatchChannel leaves a field alone only when it is absent: sending "" is how
// a header or purpose removed from the configuration is actually cleared.
func (m *channelModel) channelPatch() *model.ChannelPatch {
	return &model.ChannelPatch{
		DisplayName:      model.NewPointer(strValue(m.DisplayName)),
		Name:             model.NewPointer(strValue(m.Name)),
		Header:           model.NewPointer(strValue(m.Header)),
		Purpose:          model.NewPointer(strValue(m.Purpose)),
		GroupConstrained: boolPtr(m.GroupConstrained),
	}
}

// NewChannelResource returns the mattermost_channel resource.
func NewChannelResource() resource.Resource {
	return &channelResource{
		name:  "channel",
		label: "channel",
		schema: schema.Schema{
			MarkdownDescription: "A public or private channel within a team.\n\n" +
				"Direct and group messages are not managed here: they are created from the set of " +
				"people in them rather than declared, and Mattermost gives them no stable name.\n\n" +
				"The channel's message count and the time of its last post are not attributes here. " +
				"They move on their own — Mattermost posts a system message when a channel is " +
				"created, joined or renamed — so as resource state they would be rewritten on every " +
				"refresh and would break `terraform import -verify`. Read them from the " +
				"`mattermost_channel` data source instead, which fetches them fresh.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("channel"),
				"team_id": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "ID of the team the channel belongs to. A channel cannot be " +
						"moved between teams in place, so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{idValidator("team ID")},
				},
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "URL slug of the channel, which appears in every link to it. " +
						"Lower-case letters, numbers, dashes and underscores.",
					Validators: []validatorString{channelNameValidator()},
				},
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the channel as it is shown in the user interface.",
				},
				"type": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the channel is public (`O`) or private (`P`). " +
						"Defaults to `O`. Changing it converts the channel in place.",
					Validators: []validatorString{channelTypeValidator()},
				},
				"header": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Text shown in the channel's header bar. Supports the same " +
						"Markdown as a message.",
				},
				"purpose": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Short description of what the channel is for, shown when " +
						"browsing channels.",
				},
				"group_constrained": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether membership is managed entirely by linked groups, so " +
						"that members cannot be added by hand. Requires a licence with group sync.",
				},
				"scheme_id": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "ID of the `mattermost_scheme` that governs channel roles " +
						"here. Unset uses the team's scheme, or the server-wide one.",
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who created the channel.",
				},
				"policy_id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "ID of the granular data retention policy applied to the " +
						"channel, when one is.",
				},
				"shared": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the channel is shared with a connected " +
						"Mattermost deployment.",
				},
				"delete_at": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "When the channel was archived (RFC 3339), or null while it " +
						"is active.",
				},
			}, timestampAttributes("channel")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *channelModel, _ *diagnostics,
		) (*model.Channel, error) {
			channelType := model.ChannelType(strValue(plan.Type))
			if channelType == "" {
				channelType = model.ChannelTypeOpen
			}

			channel, _, err := c.CreateChannel(ctx, &model.Channel{
				TeamId:      strValue(plan.TeamID),
				Name:        strValue(plan.Name),
				DisplayName: strValue(plan.DisplayName),
				Type:        channelType,
				Header:      strValue(plan.Header),
				Purpose:     strValue(plan.Purpose),
			})
			if err != nil {
				return nil, err
			}

			// group_constrained and the scheme are not part of the create
			// payload; both are applied afterwards, and only when asked for.
			if boolValue(plan.GroupConstrained) {
				channel, _, err = c.PatchChannel(ctx, channel.Id, &model.ChannelPatch{
					GroupConstrained: model.NewPointer(true),
				})
				if err != nil {
					return nil, err
				}
			}
			if scheme := strValue(plan.SchemeID); scheme != "" {
				if _, err := c.UpdateChannelScheme(ctx, channel.Id, scheme); err != nil {
					return nil, err
				}

				return reReadChannel(ctx, c, channel.Id)
			}

			return channel, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *channelModel,
		) (*model.Channel, error) {
			channel, _, err := c.GetChannel(ctx, id)
			if err != nil {
				return nil, err
			}
			// An archived channel is still readable; to Terraform it is gone.
			if channel.DeleteAt != 0 {
				return nil, nil
			}

			return channel, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, prior *channelModel, _ *diagnostics,
		) (*model.Channel, error) {
			channel, _, err := c.PatchChannel(ctx, id, plan.channelPatch())
			if err != nil {
				return nil, err
			}

			// Converting between public and private has its own endpoint.
			if want := model.ChannelType(strValue(plan.Type)); want != "" && want != channel.Type {
				channel, _, err = c.UpdateChannelPrivacy(ctx, id, want)
				if err != nil {
					return nil, err
				}
			}

			if strValue(plan.SchemeID) != strValue(prior.SchemeID) {
				if _, err := c.UpdateChannelScheme(ctx, id, strValue(plan.SchemeID)); err != nil {
					return nil, err
				}

				return reReadChannel(ctx, c, id)
			}

			return channel, nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *channelModel) error {
			_, err := c.DeleteChannel(ctx, id)

			return err
		},
	}
}

// reReadChannel fetches a channel again, for the paths that change it through
// an endpoint answering with something other than the channel itself.
func reReadChannel(ctx context.Context, c *mmclient.Client, id string) (*model.Channel, error) {
	channel, _, err := c.GetChannel(ctx, id)

	return channel, err
}
