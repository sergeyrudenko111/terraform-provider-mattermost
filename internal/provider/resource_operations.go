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

// --- LDAP group links ----------------------------------------------------

var (
	_ resource.Resource                = (*ldapGroupResource)(nil)
	_ resource.ResourceWithConfigure   = (*ldapGroupResource)(nil)
	_ resource.ResourceWithImportState = (*ldapGroupResource)(nil)
)

type ldapGroupResource = crud[ldapGroupModel, model.Group, *ldapGroupModel]

type ldapGroupModel struct {
	ID             types.String `tfsdk:"id"`
	DN             types.String `tfsdk:"dn"`
	Name           types.String `tfsdk:"name"`
	DisplayName    types.String `tfsdk:"display_name"`
	AllowReference types.Bool   `tfsdk:"allow_reference"`
	RemoteID       types.String `tfsdk:"remote_id"`
	CreateAt       types.String `tfsdk:"create_at"`
	UpdateAt       types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *ldapGroupModel) GetID() types.String { return m.ID }

// Apply copies a linked LDAP group into the model.
func (m *ldapGroupModel) Apply(g *model.Group) {
	m.ID = types.StringValue(g.Id)
	m.Name = optString(model.SafeDereference(g.Name))
	m.DisplayName = types.StringValue(g.DisplayName)
	m.AllowReference = types.BoolValue(g.AllowReference)
	m.RemoteID = optString(model.SafeDereference(g.RemoteId))
	m.CreateAt = millisString(g.CreateAt)
	m.UpdateAt = millisString(g.UpdateAt)
}

// NewLDAPGroupLinkResource returns the mattermost_ldap_group_link resource.
func NewLDAPGroupLinkResource() resource.Resource {
	return &ldapGroupResource{
		name:  "ldap_group_link",
		label: "LDAP group link",
		schema: schema.Schema{
			MarkdownDescription: "A group from the directory, brought into Mattermost so it can be " +
				"linked to teams and channels.\n\nThe directory owns the group and its membership; " +
				"linking only makes Mattermost aware of it. Pair this with " +
				"`mattermost_group_team` and `mattermost_group_channel`, which only accept a " +
				"directory group.\n\nRequires a licence with LDAP groups, and LDAP synchronisation " +
				"configured and running.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("group in Mattermost"),
				"dn": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Distinguished name of the group in the directory, as " +
						"`mattermost_ldap_groups` reports it. A different group is a different " +
						"resource, so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("dn")},
				},
				"name": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Handle the group is mentioned by.",
				},
				"display_name": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Name of the group as it is shown, taken from the " +
						"directory.",
				},
				"allow_reference": schema.BoolAttribute{
					Computed:            true,
					MarkdownDescription: "Whether the group can be mentioned by its handle.",
				},
				"remote_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Identifier of the group in the directory.",
				},
			}, timestampAttributes("link")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *ldapGroupModel, _ *diagnostics,
		) (*model.Group, error) {
			group, _, err := c.LinkLdapGroup(ctx, strValue(plan.DN))

			return group, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *ldapGroupModel,
		) (*model.Group, error) {
			group, _, err := c.GetGroup(ctx, id, "")
			if err != nil {
				return nil, err
			}
			if group.DeleteAt != 0 {
				return nil, nil
			}

			return group, nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, _ string, state *ldapGroupModel) error {
			_, _, err := c.UnlinkLdapGroup(ctx, strValue(state.DN))

			return err
		},
		importParts: []string{"dn"},
	}
}

// --- scheduled posts -----------------------------------------------------

var (
	_ resource.Resource              = (*scheduledPostResource)(nil)
	_ resource.ResourceWithConfigure = (*scheduledPostResource)(nil)
)

type scheduledPostResource = crud[
	scheduledPostModel, model.ScheduledPost, *scheduledPostModel]

type scheduledPostModel struct {
	ID          types.String `tfsdk:"id"`
	ChannelID   types.String `tfsdk:"channel_id"`
	Message     types.String `tfsdk:"message"`
	ScheduledAt types.String `tfsdk:"scheduled_at"`
	RootID      types.String `tfsdk:"root_id"`
	UserID      types.String `tfsdk:"user_id"`
	ProcessedAt types.String `tfsdk:"processed_at"`
	ErrorCode   types.String `tfsdk:"error_code"`
}

// GetID reports the identifier held in state.
func (m *scheduledPostModel) GetID() types.String { return m.ID }

// Apply copies an API scheduled post into the model.
func (m *scheduledPostModel) Apply(p *model.ScheduledPost) {
	m.ID = types.StringValue(p.Id)
	m.ChannelID = types.StringValue(p.ChannelId)
	m.Message = types.StringValue(p.Message)
	m.ScheduledAt = millisString(p.ScheduledAt)
	m.RootID = optString(p.RootId)
	m.UserID = optString(p.UserId)
	m.ProcessedAt = millisString(p.ProcessedAt)
	m.ErrorCode = optString(p.ErrorCode)
}

// NewScheduledPostResource returns the mattermost_scheduled_post resource.
func NewScheduledPostResource() resource.Resource {
	return &scheduledPostResource{
		name:  "scheduled_post",
		label: "scheduled post",
		schema: schema.Schema{
			MarkdownDescription: "A message queued to be posted at a given time.\n\n" +
				"Once the moment arrives Mattermost posts the message and the scheduled post is " +
				"gone, which Terraform sees as the resource having been deleted outside its " +
				"control. That is the nature of the object rather than a fault: schedule " +
				"something far enough ahead that a plan in between still finds it.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("scheduled post"),
				"channel_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the channel the message will be posted in.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("channel ID")},
				},
				"message": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "The message, in Mattermost's Markdown.",
					Validators:          []validatorString{notEmpty("message")},
				},
				"scheduled_at": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "When to post it (RFC 3339). Must be in the future.",
					Validators:          []validatorString{isTimestamp()},
				},
				"root_id": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "ID of the post this one will reply to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("post ID")},
				},
				"user_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the account the message will be posted by.",
				},
				"processed_at": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "When Mattermost posted the message (RFC 3339), or null " +
						"while it is still queued.",
				},
				"error_code": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Why Mattermost could not post the message, when it could " +
						"not.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *scheduledPostModel, d *diagnostics,
		) (*model.ScheduledPost, error) {
			post, _, err := c.CreateScheduledPost(ctx, plan.scheduledPost("", d))

			return post, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, state *scheduledPostModel,
		) (*model.ScheduledPost, error) {
			return findScheduledPost(ctx, c, id, strValue(state.ChannelID))
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *scheduledPostModel, d *diagnostics,
		) (*model.ScheduledPost, error) {
			post, _, err := c.UpdateScheduledPost(ctx, plan.scheduledPost(id, d))

			return post, err
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *scheduledPostModel,
		) error {
			_, _, err := c.DeleteScheduledPost(ctx, id)

			return err
		},
		noImport: true,
	}
}

// scheduledPost renders the plan as the API object.
func (m *scheduledPostModel) scheduledPost(
	id string, diags *diagnostics,
) *model.ScheduledPost {
	return &model.ScheduledPost{
		Id: id,
		Draft: model.Draft{
			ChannelId: strValue(m.ChannelID),
			Message:   strValue(m.Message),
			RootId:    strValue(m.RootID),
		},
		ScheduledAt: millisFromString(m.ScheduledAt, "scheduled_at", diags),
	}
}

// findScheduledPost looks a scheduled post up among those queued for the
// account. There is no endpoint for one on its own.
func findScheduledPost(
	ctx context.Context, c *mmclient.Client, id, channelID string,
) (*model.ScheduledPost, error) {
	channel, _, err := c.GetChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}

	byTeam, _, err := c.GetUserScheduledPosts(ctx, channel.TeamId, true)
	if err != nil {
		return nil, err
	}

	for _, posts := range byTeam {
		if idx := slices.IndexFunc(posts, func(p *model.ScheduledPost) bool {
			return p != nil && p.Id == id
		}); idx >= 0 {
			return posts[idx], nil
		}
	}

	// Gone means Mattermost has posted it, which is the scheduled post
	// fulfilling its purpose rather than an error.
	return nil, nil
}

// --- jobs ----------------------------------------------------------------

var (
	_ resource.Resource                = (*jobResource)(nil)
	_ resource.ResourceWithConfigure   = (*jobResource)(nil)
	_ resource.ResourceWithImportState = (*jobResource)(nil)
)

type jobResource = crud[jobModel, model.Job, *jobModel]

type jobModel struct {
	ID       types.String `tfsdk:"id"`
	Type     types.String `tfsdk:"type"`
	Data     types.Map    `tfsdk:"data"`
	Status   types.String `tfsdk:"status"`
	Progress types.Int64  `tfsdk:"progress"`
	CreateAt types.String `tfsdk:"create_at"`
	StartAt  types.String `tfsdk:"start_at"`
}

// GetID reports the identifier held in state.
func (m *jobModel) GetID() types.String { return m.ID }

// Apply copies an API job into the model.
func (m *jobModel) Apply(j *model.Job) {
	m.ID = types.StringValue(j.Id)
	m.Type = types.StringValue(j.Type)
	m.Data = applyManagedMap(m.Data, j.Data)
	m.Status = types.StringValue(j.Status)
	m.Progress = types.Int64Value(j.Progress)
	m.CreateAt = millisString(j.CreateAt)
	m.StartAt = millisString(j.StartAt)
}

// NewJobResource returns the mattermost_job resource.
func NewJobResource() resource.Resource {
	return &jobResource{
		name:  "job",
		label: "job",
		schema: schema.Schema{
			MarkdownDescription: "A background job queued on the server: an LDAP synchronisation, " +
				"a search index rebuild, a compliance export.\n\nA job is an action rather than a " +
				"thing that persists, so this resource queues one when it is created and cancels " +
				"it if it is still running when the resource is destroyed. Changing any attribute " +
				"queues a new job.\n\nUse `terraform apply -replace` to run a job again.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("job"),
				"type": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Kind of job to queue, for example `ldap_sync`, " +
						"`elasticsearch_post_indexing`, `message_export` or `data_retention`.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("type")},
				},
				"data": schema.MapAttribute{
					Optional:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Parameters for the job, which differ by kind.",
					PlanModifiers:       []planModifier{requiresReplaceMap()},
				},
				"status": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Where the job has got to: `pending`, `in_progress`, " +
						"`success`, `error`, `cancel_requested` or `canceled`.",
				},
				"progress": schema.Int64Attribute{
					Computed:            true,
					MarkdownDescription: "How far through the job is, as a percentage.",
				},
				"create_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the job was queued (RFC 3339).",
				},
				"start_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the job started running (RFC 3339).",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *jobModel, d *diagnostics,
		) (*model.Job, error) {
			job, _, err := c.CreateJob(ctx, &model.Job{
				Type: strValue(plan.Type),
				Data: toStringMap(ctx, plan.Data, d),
			})

			return job, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *jobModel,
		) (*model.Job, error) {
			job, _, err := c.GetJob(ctx, id)

			return job, err
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *jobModel) error {
			// The status held in state is whatever the job had when Terraform
			// last looked, and a job that was pending then has very likely
			// finished by now. Asking the server settles it; cancelling a job
			// that has already finished is answered with a 500.
			job, _, err := c.GetJob(ctx, id)
			if err != nil {
				return err
			}

			switch job.Status {
			case model.JobStatusPending, model.JobStatusInProgress:
				_, err := c.CancelJob(ctx, id)

				return err
			default:
				// A job that has run is a thing that happened; there is
				// nothing left to remove.
				return nil
			}
		},
	}
}
