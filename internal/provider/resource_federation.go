package provider

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- connected deployments -----------------------------------------------

var (
	_ resource.Resource                = (*remoteClusterResource)(nil)
	_ resource.ResourceWithConfigure   = (*remoteClusterResource)(nil)
	_ resource.ResourceWithImportState = (*remoteClusterResource)(nil)
)

type remoteClusterResource = crud[remoteClusterModel, model.RemoteCluster, *remoteClusterModel]

type remoteClusterModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	DisplayName   types.String `tfsdk:"display_name"`
	DefaultTeamID types.String `tfsdk:"default_team_id"`
	Password      types.String `tfsdk:"password"`
	Invite        types.String `tfsdk:"invite"`
	SiteURL       types.String `tfsdk:"site_url"`
	CreatorID     types.String `tfsdk:"creator_id"`
	LastPingAt    types.String `tfsdk:"last_ping_at"`
	CreateAt      types.String `tfsdk:"create_at"`
}

// GetID reports the identifier held in state.
func (m *remoteClusterModel) GetID() types.String { return m.ID }

// Apply copies an API remote cluster into the model.
func (m *remoteClusterModel) Apply(rc *model.RemoteCluster) {
	m.ID = types.StringValue(rc.RemoteId)
	m.Name = types.StringValue(rc.Name)
	m.DisplayName = optString(rc.DisplayName)
	m.DefaultTeamID = optString(rc.DefaultTeamId)
	m.SiteURL = optString(rc.SiteURL)
	m.CreatorID = optString(rc.CreatorId)
	m.LastPingAt = millisString(rc.LastPingAt)
	m.CreateAt = millisString(rc.CreateAt)
	// The invitation is returned once, when the connection is created, and
	// the password is never returned at all.
}

// NewRemoteClusterResource returns the mattermost_remote_cluster resource.
func NewRemoteClusterResource() resource.Resource {
	return &remoteClusterResource{
		name:  "remote_cluster",
		label: "connected deployment",
		schema: schema.Schema{
			MarkdownDescription: "A connection to another Mattermost deployment, so that channels " +
				"can be shared between them.\n\nCreating one produces an invitation, which is " +
				"given to an administrator of the other deployment along with the password. They " +
				"accept it there, and the two are connected.\n\nRequires a licence with shared " +
				"channels, and `ConnectedWorkspacesSettings.EnableSharedChannels`.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("connection"),
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Short name for the connection. It cannot be changed, so " +
						"changing it replaces the connection.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("name")},
				},
				"display_name": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Name of the connection as it is shown. Defaults to " +
						"`name`, which is what the server falls back to.",
				},
				"default_team_id": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "ID of the team that channels shared from the other " +
						"deployment land in. Mattermost requires one: `POST /remotecluster` " +
						"answers `400` without it, though nothing in the field's documentation " +
						"says so.",
					Validators: []validatorString{idValidator("team ID")},
				},
				"password": schema.StringAttribute{
					Required:  true,
					Sensitive: true,
					MarkdownDescription: "Password that protects the invitation. The other " +
						"deployment's administrator needs it to accept. Mattermost never returns " +
						"it, and changing it replaces the connection.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("password")},
				},
				"invite": schema.StringAttribute{
					Computed:  true,
					Sensitive: true,
					MarkdownDescription: "The invitation to hand to the other deployment.\n\n" +
						"It is returned only when the connection is created, so a resource imported " +
						"into Terraform will not have one; generate a fresh invitation in the " +
						"system console if you need it again.",
					PlanModifiers: []planModifierString{useStateForUnknown()},
				},
				"site_url": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Address of the other deployment, once it has accepted the " +
						"invitation.",
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who created the connection.",
				},
				"last_ping_at": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "When the two deployments last exchanged a heartbeat " +
						"(RFC 3339).",
				},
				"create_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the connection was created (RFC 3339).",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *remoteClusterModel, _ *diagnostics,
		) (*model.RemoteCluster, error) {
			created, _, err := c.CreateRemoteCluster(ctx, &model.RemoteClusterWithPassword{
				RemoteCluster: &model.RemoteCluster{
					Name:          strValue(plan.Name),
					DisplayName:   strValue(plan.DisplayName),
					DefaultTeamId: strValue(plan.DefaultTeamID),
				},
				Password: strValue(plan.Password),
			})
			if err != nil {
				return nil, err
			}

			// The invitation only exists in this response.
			plan.Invite = optString(created.Invite)

			return created.RemoteCluster, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *remoteClusterModel,
		) (*model.RemoteCluster, error) {
			cluster, _, err := c.GetRemoteCluster(ctx, id)
			if err != nil {
				return nil, err
			}
			if cluster.DeleteAt != 0 {
				return nil, nil
			}

			return cluster, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, _ *remoteClusterModel, _ *diagnostics,
		) (*model.RemoteCluster, error) {
			cluster, _, err := c.PatchRemoteCluster(ctx, id, &model.RemoteClusterPatch{
				DisplayName:   model.NewPointer(strValue(plan.DisplayName)),
				DefaultTeamId: model.NewPointer(strValue(plan.DefaultTeamID)),
			})

			return cluster, err
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *remoteClusterModel,
		) error {
			_, err := c.DeleteRemoteCluster(ctx, id)

			return err
		},
	}
}

// --- shared channels -----------------------------------------------------

var (
	_ resource.Resource                = (*sharedChannelResource)(nil)
	_ resource.ResourceWithConfigure   = (*sharedChannelResource)(nil)
	_ resource.ResourceWithImportState = (*sharedChannelResource)(nil)
)

// sharedChannelInvitation is the pair a mattermost_shared_channel_remote
// stands for: one channel offered to one connected deployment.
type sharedChannelInvitation struct {
	// RemoteID is the connected deployment.
	RemoteID string
	// ChannelID is the channel being shared.
	ChannelID string
}

type sharedChannelResource = crud[
	sharedChannelModel, sharedChannelInvitation, *sharedChannelModel]

type sharedChannelModel struct {
	ID        types.String `tfsdk:"id"`
	RemoteID  types.String `tfsdk:"remote_id"`
	ChannelID types.String `tfsdk:"channel_id"`
}

// GetID reports the identifier held in state.
func (m *sharedChannelModel) GetID() types.String { return m.ID }

// Apply copies an invitation into the model.
func (m *sharedChannelModel) Apply(inv *sharedChannelInvitation) {
	m.ID = types.StringValue(inv.RemoteID + ":" + inv.ChannelID)
	m.RemoteID = types.StringValue(inv.RemoteID)
	m.ChannelID = types.StringValue(inv.ChannelID)
}

// NewSharedChannelRemoteResource returns the
// mattermost_shared_channel_remote resource.
func NewSharedChannelRemoteResource() resource.Resource {
	return &sharedChannelResource{
		name:  "shared_channel_remote",
		label: "shared channel invitation",
		schema: schema.Schema{
			MarkdownDescription: "A channel shared with one connected deployment.\n\n" +
				"Both attributes identify the invitation, so any change replaces it — which is " +
				"what withdrawing one invitation and issuing another amounts to.\n\n" +
				"Requires a licence with shared channels.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("invitation, as `<remote_id>:<channel_id>`"),
				"remote_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the `mattermost_remote_cluster` to share with.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("connection ID")},
				},
				"channel_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the channel to share.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("channel ID")},
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *sharedChannelModel, _ *diagnostics,
		) (*sharedChannelInvitation, error) {
			remoteID, channelID := strValue(plan.RemoteID), strValue(plan.ChannelID)

			if _, err := c.InviteRemoteClusterToChannel(ctx, remoteID, channelID); err != nil {
				return nil, err
			}

			return &sharedChannelInvitation{RemoteID: remoteID, ChannelID: channelID}, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *sharedChannelModel,
		) (*sharedChannelInvitation, error) {
			remoteID, channelID := strValue(state.RemoteID), strValue(state.ChannelID)

			// An invitation the other deployment has not confirmed is left out
			// of this listing unless it is asked for, so a freshly issued one
			// would read as already gone.
			remotes, _, err := c.GetSharedChannelRemotesByRemoteCluster(ctx, remoteID,
				model.SharedChannelRemoteFilterOpts{IncludeUnconfirmed: true}, 0, perPage)
			if err != nil {
				return nil, err
			}

			if !slices.ContainsFunc(remotes, func(r *model.SharedChannelRemote) bool {
				return r != nil && r.ChannelId == channelID && r.DeleteAt == 0
			}) {
				return nil, nil
			}

			return &sharedChannelInvitation{RemoteID: remoteID, ChannelID: channelID}, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *sharedChannelModel,
		) error {
			_, err := c.UninviteRemoteClusterToChannel(ctx,
				strValue(state.RemoteID), strValue(state.ChannelID))

			return err
		},
		importParts: []string{"remote_id", "channel_id"},
	}
}

// --- data retention ------------------------------------------------------

var (
	_ resource.Resource                = (*retentionPolicyResource)(nil)
	_ resource.ResourceWithConfigure   = (*retentionPolicyResource)(nil)
	_ resource.ResourceWithImportState = (*retentionPolicyResource)(nil)
)

// retentionPolicy is a granular retention policy together with the teams and
// channels it covers. The endpoints split those across three calls, so this
// carries the whole picture.
type retentionPolicy struct {
	// Policy is the policy itself.
	Policy model.RetentionPolicyWithTeamAndChannelCounts
	// TeamIDs and ChannelIDs are what the policy applies to.
	TeamIDs    []string
	ChannelIDs []string
}

type retentionPolicyResource = crud[retentionPolicyModel, retentionPolicy, *retentionPolicyModel]

type retentionPolicyModel struct {
	ID               types.String `tfsdk:"id"`
	DisplayName      types.String `tfsdk:"display_name"`
	PostDurationDays types.Int64  `tfsdk:"post_duration_days"`
	TeamIDs          types.Set    `tfsdk:"team_ids"`
	ChannelIDs       types.Set    `tfsdk:"channel_ids"`
}

// GetID reports the identifier held in state.
func (m *retentionPolicyModel) GetID() types.String { return m.ID }

// Apply copies a retention policy into the model.
func (m *retentionPolicyModel) Apply(p *retentionPolicy) {
	m.ID = types.StringValue(p.Policy.ID)
	m.DisplayName = types.StringValue(p.Policy.DisplayName)
	m.TeamIDs = applyStringSet(m.TeamIDs, p.TeamIDs)
	m.ChannelIDs = applyStringSet(m.ChannelIDs, p.ChannelIDs)

	// A duration of -1 means "keep for ever", which reads better as an unset
	// attribute than as a magic number.
	if days := model.SafeDereference(p.Policy.PostDurationDays); days > 0 {
		m.PostDurationDays = types.Int64Value(days)
	} else {
		m.PostDurationDays = types.Int64Null()
	}
}

// NewRetentionPolicyResource returns the mattermost_data_retention_policy
// resource.
func NewRetentionPolicyResource() resource.Resource {
	return &retentionPolicyResource{
		name:  "data_retention_policy",
		label: "data retention policy",
		schema: schema.Schema{
			MarkdownDescription: "A granular data retention policy: how long messages are kept in " +
				"particular teams and channels.\n\nA channel covered by no policy follows the " +
				"server-wide setting in `DataRetentionSettings`. Requires a licence with data " +
				"retention.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("policy"),
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the policy, shown in the system console.",
					Validators:          []validatorString{notEmpty("display_name")},
				},
				"post_duration_days": schema.Int64Attribute{
					Optional: true,
					MarkdownDescription: "How many days messages are kept for. Unset keeps them " +
						"for ever, which is what Mattermost stores as a duration of -1.",
				},
				"team_ids": schema.SetAttribute{
					Optional:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "IDs of the teams the policy applies to, in their entirety.",
				},
				"channel_ids": schema.SetAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "IDs of individual channels the policy applies to, beyond " +
						"whole teams.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *retentionPolicyModel, d *diagnostics,
		) (*retentionPolicy, error) {
			created, _, err := c.CreateDataRetentionPolicy(ctx, plan.policy(ctx, "", d))
			if err != nil {
				return nil, err
			}

			return readRetentionPolicy(ctx, c, created.ID)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *retentionPolicyModel,
		) (*retentionPolicy, error) {
			return readRetentionPolicy(ctx, c, id)
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *retentionPolicyModel, d *diagnostics,
		) (*retentionPolicy, error) {
			if _, _, err := c.PatchDataRetentionPolicy(ctx, plan.policy(ctx, id, d)); err != nil {
				return nil, err
			}

			return readRetentionPolicy(ctx, c, id)
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *retentionPolicyModel,
		) error {
			_, err := c.DeleteDataRetentionPolicy(ctx, id)

			return err
		},
	}
}

// policy renders the plan as the API object.
func (m *retentionPolicyModel) policy(
	ctx context.Context, id string, diags *diagnostics,
) *model.RetentionPolicyWithTeamAndChannelIDs {
	// Mattermost spells "keep for ever" as a duration of -1.
	duration := int64(-1)
	if days := int64Value(m.PostDurationDays); days > 0 {
		duration = days
	}

	return &model.RetentionPolicyWithTeamAndChannelIDs{
		RetentionPolicy: model.RetentionPolicy{
			ID:               id,
			DisplayName:      strValue(m.DisplayName),
			PostDurationDays: model.NewPointer(duration),
		},
		TeamIDs:    toStringSlice(ctx, m.TeamIDs, diags),
		ChannelIDs: toStringSlice(ctx, m.ChannelIDs, diags),
	}
}

// readRetentionPolicy fetches a policy and the teams and channels it covers,
// which the API reports through three separate endpoints.
func readRetentionPolicy(
	ctx context.Context, c *mmclient.Client, id string,
) (*retentionPolicy, error) {
	policy, _, err := c.GetDataRetentionPolicyByID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Both listings answer with a count alongside the page, so the walk pulls
	// the slice out of the envelope.
	teams, err := listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Team, error) {
		found, _, err := c.GetTeamsForRetentionPolicy(ctx, id, page, perPage)
		if err != nil {
			return nil, err
		}

		return found.Teams, nil
	})
	if err != nil {
		return nil, err
	}

	channels, err := listAll(ctx,
		func(ctx context.Context, page, perPage int) ([]*model.Channel, error) {
			found, _, err := c.GetChannelsForRetentionPolicy(ctx, id, page, perPage)
			if err != nil {
				return nil, err
			}

			// The channel listing carries each channel's team alongside it;
			// only the channel itself matters here.
			out := make([]*model.Channel, 0, len(found.Channels))
			for i := range found.Channels {
				out = append(out, &found.Channels[i].Channel)
			}

			return out, nil
		})
	if err != nil {
		return nil, err
	}

	out := &retentionPolicy{Policy: *policy}

	for _, team := range teams {
		if team != nil {
			out.TeamIDs = append(out.TeamIDs, team.Id)
		}
	}
	for _, channel := range channels {
		if channel != nil {
			out.ChannelIDs = append(out.ChannelIDs, channel.Id)
		}
	}

	return out, nil
}
