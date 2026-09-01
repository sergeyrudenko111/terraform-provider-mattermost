package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// A membership has no identifier of its own: it is keyed by the pair of the
// container and the member. Both resources below therefore synthesise an ID of
// "<container>:<user>", which is also the form they import from.

var (
	_ resource.Resource                = (*teamMemberResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamMemberResource)(nil)
	_ resource.ResourceWithImportState = (*teamMemberResource)(nil)
)

type teamMemberResource = crud[teamMemberModel, model.TeamMember, *teamMemberModel]

type teamMemberModel struct {
	ID            types.String `tfsdk:"id"`
	TeamID        types.String `tfsdk:"team_id"`
	UserID        types.String `tfsdk:"user_id"`
	SchemeAdmin   types.Bool   `tfsdk:"scheme_admin"`
	SchemeUser    types.Bool   `tfsdk:"scheme_user"`
	SchemeGuest   types.Bool   `tfsdk:"scheme_guest"`
	Roles         types.String `tfsdk:"roles"`
	ExplicitRoles types.String `tfsdk:"explicit_roles"`
}

// GetID reports the identifier held in state.
func (m *teamMemberModel) GetID() types.String { return m.ID }

// Apply copies an API team membership into the model.
func (m *teamMemberModel) Apply(tm *model.TeamMember) {
	m.ID = types.StringValue(tm.TeamId + ":" + tm.UserId)
	m.TeamID = types.StringValue(tm.TeamId)
	m.UserID = types.StringValue(tm.UserId)
	m.SchemeAdmin = types.BoolValue(tm.SchemeAdmin)
	m.SchemeUser = types.BoolValue(tm.SchemeUser)
	m.SchemeGuest = types.BoolValue(tm.SchemeGuest)
	m.Roles = roleString(tm.Roles)
	m.ExplicitRoles = optString(tm.ExplicitRoles)
}

// NewTeamMemberResource returns the mattermost_team_member resource.
func NewTeamMemberResource() resource.Resource {
	return &teamMemberResource{
		name:  "team_member",
		label: "team membership",
		schema: schema.Schema{
			MarkdownDescription: "Membership of a user in a team, and the roles they hold there.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("membership, as `<team_id>:<user_id>`"),
				"team_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the team.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("team ID")},
				},
				"user_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the user.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("user ID")},
				},
				"scheme_admin": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Whether the member is a team administrator.",
				},
				"scheme_user": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the member holds the ordinary team user role. " +
						"Setting it to `false` alongside `scheme_guest` makes the membership a " +
						"guest one.",
				},
				"scheme_guest": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the member is a guest in the team. This follows " +
						"from the account being a guest, so it is reported rather than set.",
				},
				"roles": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Space-separated roles the member holds, as the server " +
						"reports them.",
				},
				"explicit_roles": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Roles granted to this member directly, rather than through " +
						"the team's scheme.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *teamMemberModel, _ *diagnostics,
		) (*model.TeamMember, error) {
			member, _, err := c.AddTeamMember(ctx, strValue(plan.TeamID), strValue(plan.UserID))
			if err != nil {
				return nil, err
			}

			return applyTeamMemberRoles(ctx, c, plan, member)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *teamMemberModel,
		) (*model.TeamMember, error) {
			member, _, err := c.GetTeamMember(ctx,
				strValue(state.TeamID), strValue(state.UserID), "")
			if err != nil {
				return nil, err
			}
			// A removed membership is answered with a record whose delete_at
			// is set rather than with a 404.
			if member.DeleteAt != 0 {
				return nil, nil
			}

			return member, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string, plan, _ *teamMemberModel, _ *diagnostics,
		) (*model.TeamMember, error) {
			return applyTeamMemberRoles(ctx, c, plan, nil)
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, _ string, state *teamMemberModel) error {
			_, err := c.RemoveTeamMember(ctx, strValue(state.TeamID), strValue(state.UserID))

			return err
		},
		importParts: []string{"team_id", "user_id"},
	}
}

// applyTeamMemberRoles sets the scheme roles when the plan asks for something
// other than what the membership already has, and returns it afterwards.
func applyTeamMemberRoles(
	ctx context.Context, c *mmclient.Client, plan *teamMemberModel, current *model.TeamMember,
) (*model.TeamMember, error) {
	teamID, userID := strValue(plan.TeamID), strValue(plan.UserID)

	if wantsSchemeRoles(plan.SchemeAdmin, plan.SchemeUser) {
		roles := &model.SchemeRoles{
			SchemeAdmin: boolValue(plan.SchemeAdmin),
			SchemeUser:  schemeUserDefault(plan.SchemeUser),
			SchemeGuest: current != nil && current.SchemeGuest,
		}
		if _, err := c.UpdateTeamMemberSchemeRoles(ctx, teamID, userID, roles); err != nil {
			return nil, err
		}
	}

	member, _, err := c.GetTeamMember(ctx, teamID, userID, "")

	return member, err
}

// wantsSchemeRoles reports whether the configuration asked for a particular
// set of scheme roles, as opposed to leaving them to the server.
func wantsSchemeRoles(admin, user types.Bool) bool {
	return (!admin.IsNull() && !admin.IsUnknown()) || (!user.IsNull() && !user.IsUnknown())
}

// schemeUserDefault resolves the scheme_user flag, which defaults to true: a
// membership that is not a user role at all is a guest one, and that is set on
// the account rather than on the membership.
func schemeUserDefault(user types.Bool) bool {
	if user.IsNull() || user.IsUnknown() {
		return true
	}

	return user.ValueBool()
}

var (
	_ resource.Resource                = (*channelMemberResource)(nil)
	_ resource.ResourceWithConfigure   = (*channelMemberResource)(nil)
	_ resource.ResourceWithImportState = (*channelMemberResource)(nil)
)

type channelMemberResource = crud[channelMemberModel, model.ChannelMember, *channelMemberModel]

type channelMemberModel struct {
	ID            types.String `tfsdk:"id"`
	ChannelID     types.String `tfsdk:"channel_id"`
	UserID        types.String `tfsdk:"user_id"`
	SchemeAdmin   types.Bool   `tfsdk:"scheme_admin"`
	SchemeUser    types.Bool   `tfsdk:"scheme_user"`
	SchemeGuest   types.Bool   `tfsdk:"scheme_guest"`
	NotifyProps   types.Map    `tfsdk:"notify_props"`
	Roles         types.String `tfsdk:"roles"`
	ExplicitRoles types.String `tfsdk:"explicit_roles"`
}

// GetID reports the identifier held in state.
func (m *channelMemberModel) GetID() types.String { return m.ID }

// Apply copies an API channel membership into the model.
func (m *channelMemberModel) Apply(cm *model.ChannelMember) {
	m.ID = types.StringValue(cm.ChannelId + ":" + cm.UserId)
	m.ChannelID = types.StringValue(cm.ChannelId)
	m.UserID = types.StringValue(cm.UserId)
	m.SchemeAdmin = types.BoolValue(cm.SchemeAdmin)
	m.SchemeUser = types.BoolValue(cm.SchemeUser)
	m.SchemeGuest = types.BoolValue(cm.SchemeGuest)
	m.NotifyProps = applyManagedMap(m.NotifyProps, cm.NotifyProps)
	m.Roles = roleString(cm.Roles)
	m.ExplicitRoles = optString(cm.ExplicitRoles)
}

// NewChannelMemberResource returns the mattermost_channel_member resource.
func NewChannelMemberResource() resource.Resource {
	return &channelMemberResource{
		name:  "channel_member",
		label: "channel membership",
		schema: schema.Schema{
			MarkdownDescription: "Membership of a user in a channel, the roles they hold there, and " +
				"their notification settings for it.\n\n" +
				"The user must already be a member of the channel's team; pair this with " +
				"`mattermost_team_member`.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("membership, as `<channel_id>:<user_id>`"),
				"channel_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the channel.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("channel ID")},
				},
				"user_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the user.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("user ID")},
				},
				"scheme_admin": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Whether the member is a channel administrator.",
				},
				"scheme_user": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Whether the member holds the ordinary channel user role.",
				},
				"scheme_guest": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the member is a guest in the channel, which follows " +
						"from the account being a guest.",
				},
				"notify_props": schema.MapAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Per-channel notification settings: `desktop`, `email`, " +
						"`push`, `mark_unread` and `ignore_channel_mentions`.\n\nOnly the keys " +
						"named here are managed; Mattermost fills in the rest, and those are left " +
						"alone rather than reported as drift.",
				},
				"roles": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Space-separated roles the member holds, as the server " +
						"reports them.",
				},
				"explicit_roles": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Roles granted to this member directly, rather than through " +
						"a scheme.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *channelMemberModel, diags *diagnostics,
		) (*model.ChannelMember, error) {
			if _, _, err := c.AddChannelMember(ctx,
				strValue(plan.ChannelID), strValue(plan.UserID)); err != nil {
				return nil, err
			}

			return applyChannelMemberSettings(ctx, c, plan, diags)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *channelMemberModel,
		) (*model.ChannelMember, error) {
			member, _, err := c.GetChannelMember(ctx,
				strValue(state.ChannelID), strValue(state.UserID), "")

			return member, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string,
			plan, _ *channelMemberModel, diags *diagnostics,
		) (*model.ChannelMember, error) {
			return applyChannelMemberSettings(ctx, c, plan, diags)
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *channelMemberModel,
		) error {
			_, err := c.RemoveUserFromChannel(ctx,
				strValue(state.ChannelID), strValue(state.UserID))

			return err
		},
		importParts: []string{"channel_id", "user_id"},
	}
}

// applyChannelMemberSettings sets the scheme roles and notification properties
// a plan asks for, and returns the membership afterwards.
func applyChannelMemberSettings(
	ctx context.Context, c *mmclient.Client, plan *channelMemberModel, diags *diagnostics,
) (*model.ChannelMember, error) {
	channelID, userID := strValue(plan.ChannelID), strValue(plan.UserID)

	if wantsSchemeRoles(plan.SchemeAdmin, plan.SchemeUser) {
		roles := &model.SchemeRoles{
			SchemeAdmin: boolValue(plan.SchemeAdmin),
			SchemeUser:  schemeUserDefault(plan.SchemeUser),
			SchemeGuest: boolValue(plan.SchemeGuest),
		}
		if _, err := c.UpdateChannelMemberSchemeRoles(ctx, channelID, userID, roles); err != nil {
			return nil, err
		}
	}

	if props := toStringMap(ctx, plan.NotifyProps, diags); len(props) > 0 {
		if _, err := c.UpdateChannelNotifyProps(ctx, channelID, userID, props); err != nil {
			return nil, err
		}
	}

	if diags.HasError() {
		return nil, nil
	}

	member, _, err := c.GetChannelMember(ctx, channelID, userID, "")

	return member, err
}
