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
	_ resource.Resource                = (*teamResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamResource)(nil)
	_ resource.ResourceWithImportState = (*teamResource)(nil)
)

type teamResource = crud[teamModel, model.Team, *teamModel]

type teamModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	DisplayName      types.String `tfsdk:"display_name"`
	Description      types.String `tfsdk:"description"`
	Type             types.String `tfsdk:"type"`
	Email            types.String `tfsdk:"email"`
	CompanyName      types.String `tfsdk:"company_name"`
	AllowedDomains   types.String `tfsdk:"allowed_domains"`
	AllowOpenInvite  types.Bool   `tfsdk:"allow_open_invite"`
	GroupConstrained types.Bool   `tfsdk:"group_constrained"`
	SchemeID         types.String `tfsdk:"scheme_id"`
	InviteID         types.String `tfsdk:"invite_id"`
	PolicyID         types.String `tfsdk:"policy_id"`
	CreateAt         types.String `tfsdk:"create_at"`
	UpdateAt         types.String `tfsdk:"update_at"`
	DeleteAt         types.String `tfsdk:"delete_at"`
}

// GetID reports the identifier held in state.
func (m *teamModel) GetID() types.String { return m.ID }

// Apply copies an API team into the model.
func (m *teamModel) Apply(t *model.Team) {
	m.ID = types.StringValue(t.Id)
	m.Name = types.StringValue(t.Name)
	m.DisplayName = types.StringValue(t.DisplayName)
	m.Description = optString(t.Description)
	m.Type = types.StringValue(t.Type)
	m.Email = optString(t.Email)
	m.CompanyName = optString(t.CompanyName)
	m.AllowedDomains = optString(t.AllowedDomains)
	m.AllowOpenInvite = types.BoolValue(t.AllowOpenInvite)
	m.GroupConstrained = types.BoolValue(model.SafeDereference(t.GroupConstrained))
	m.SchemeID = optString(model.SafeDereference(t.SchemeId))
	m.InviteID = optString(t.InviteId)
	m.PolicyID = optString(model.SafeDereference(t.PolicyID))
	m.CreateAt = millisString(t.CreateAt)
	m.UpdateAt = millisString(t.UpdateAt)
	m.DeleteAt = millisString(t.DeleteAt)
}

// teamFromPlan renders a plan as the API object. current is the team as the
// server last reported it, or nil on create; merging into it keeps the fields
// Terraform does not manage — the invite ID, the timestamps — intact, because
// the update endpoint takes a whole team rather than a patch.
func (m *teamModel) teamFromPlan(current *model.Team) *model.Team {
	out := &model.Team{}
	if current != nil {
		*out = *current
	}

	out.Name = strValue(m.Name)
	out.DisplayName = strValue(m.DisplayName)
	out.Description = strValue(m.Description)
	out.CompanyName = strValue(m.CompanyName)
	out.AllowedDomains = strValue(m.AllowedDomains)

	if !m.Type.IsNull() && !m.Type.IsUnknown() {
		out.Type = m.Type.ValueString()
	} else if out.Type == "" {
		out.Type = model.TeamOpen
	}
	if !m.AllowOpenInvite.IsNull() && !m.AllowOpenInvite.IsUnknown() {
		out.AllowOpenInvite = m.AllowOpenInvite.ValueBool()
	}
	if !m.GroupConstrained.IsNull() && !m.GroupConstrained.IsUnknown() {
		out.GroupConstrained = model.NewPointer(m.GroupConstrained.ValueBool())
	}

	return out
}

// NewTeamResource returns the mattermost_team resource.
func NewTeamResource() resource.Resource {
	return &teamResource{
		name:  "team",
		label: "team",
		schema: schema.Schema{
			MarkdownDescription: "A team: the top-level container that channels and members belong to.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("team"),
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "URL slug of the team, which appears in every link to it. " +
						"Lower-case letters, numbers and dashes, 2 to 64 characters.",
					Validators: []validatorString{teamNameValidator()},
				},
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the team as it is shown in the user interface.",
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Description of the team.",
				},
				"type": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the team is open (`O`), which lets any user on the " +
						"server join it, or invite-only (`I`). Defaults to `O`.",
					Validators: []validatorString{teamTypeValidator()},
				},
				"email": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Contact address for the team. This is read-only: Mattermost " +
						"fixes it to the address of the account that created the team and silently " +
						"ignores the field on both create and update, so the provider reports what " +
						"the server chose rather than accepting a value it could not honour.",
				},
				"company_name": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Company the team belongs to.",
				},
				"allowed_domains": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Comma-separated list of email domains whose users may join " +
						"the team, for example `example.com, example.org`. Empty allows any domain.",
				},
				"allow_open_invite": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the team may be joined from the server's team " +
						"selection page without an invitation.",
				},
				"group_constrained": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether membership is managed entirely by linked groups, " +
						"so that members cannot be added by hand. Requires a licence with group sync.",
				},
				"scheme_id": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "ID of the `mattermost_scheme` that governs team and channel " +
						"roles here. Unset uses the server-wide scheme.",
				},
				"invite_id": schema.StringAttribute{
					Computed:  true,
					Sensitive: true,
					MarkdownDescription: "Token embedded in the team's invitation links. Anyone " +
						"holding it can join the team, so it is treated as a secret.",
				},
				"policy_id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "ID of the granular data retention policy applied to the " +
						"team, when one is.",
				},
				"delete_at": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "When the team was archived (RFC 3339), or null while it is " +
						"active.",
				},
			}, timestampAttributes("team")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *teamModel, _ *diagnostics,
		) (*model.Team, error) {
			team, _, err := c.CreateTeam(ctx, plan.teamFromPlan(nil))
			if err != nil {
				return nil, err
			}

			// The scheme is not part of the create payload; it is applied
			// after the fact, and only when one was asked for.
			if scheme := strValue(plan.SchemeID); scheme != "" {
				if _, err := c.UpdateTeamScheme(ctx, team.Id, scheme); err != nil {
					return nil, err
				}

				return reReadTeam(ctx, c, team.Id)
			}

			return team, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *teamModel,
		) (*model.Team, error) {
			team, _, err := c.GetTeam(ctx, id, "")
			if err != nil {
				return nil, err
			}
			// An archived team is still readable; to Terraform it is gone.
			if team.DeleteAt != 0 {
				return nil, nil
			}

			return team, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, prior *teamModel, _ *diagnostics,
		) (*model.Team, error) {
			current, _, err := c.GetTeam(ctx, id, "")
			if err != nil {
				return nil, err
			}

			team, _, err := c.UpdateTeam(ctx, plan.teamFromPlan(current))
			if err != nil {
				return nil, err
			}

			// Privacy has its own endpoint, which also fixes up the channels
			// the change implies; UpdateTeam alone does not move a team
			// between open and invite-only.
			if want := strValue(plan.Type); want != "" && want != current.Type {
				team, _, err = c.UpdateTeamPrivacy(ctx, id, want)
				if err != nil {
					return nil, err
				}
			}

			if strValue(plan.SchemeID) != strValue(prior.SchemeID) {
				if _, err := c.UpdateTeamScheme(ctx, id, strValue(plan.SchemeID)); err != nil {
					return nil, err
				}

				return reReadTeam(ctx, c, id)
			}

			return team, nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *teamModel) error {
			_, err := c.SoftDeleteTeam(ctx, id)

			return err
		},
	}
}

// reReadTeam fetches a team again, for the paths that change it through an
// endpoint answering with something other than the team itself.
func reReadTeam(ctx context.Context, c *mmclient.Client, id string) (*model.Team, error) {
	team, _, err := c.GetTeam(ctx, id, "")

	return team, err
}
