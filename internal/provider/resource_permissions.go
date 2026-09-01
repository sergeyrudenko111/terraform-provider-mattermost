package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- permission schemes --------------------------------------------------

var (
	_ resource.Resource                = (*schemeResource)(nil)
	_ resource.ResourceWithConfigure   = (*schemeResource)(nil)
	_ resource.ResourceWithImportState = (*schemeResource)(nil)
)

type schemeResource = crud[schemeModel, model.Scheme, *schemeModel]

type schemeModel struct {
	ID                        types.String `tfsdk:"id"`
	Name                      types.String `tfsdk:"name"`
	DisplayName               types.String `tfsdk:"display_name"`
	Description               types.String `tfsdk:"description"`
	Scope                     types.String `tfsdk:"scope"`
	DefaultTeamAdminRole      types.String `tfsdk:"default_team_admin_role"`
	DefaultTeamUserRole       types.String `tfsdk:"default_team_user_role"`
	DefaultTeamGuestRole      types.String `tfsdk:"default_team_guest_role"`
	DefaultChannelAdminRole   types.String `tfsdk:"default_channel_admin_role"`
	DefaultChannelUserRole    types.String `tfsdk:"default_channel_user_role"`
	DefaultChannelGuestRole   types.String `tfsdk:"default_channel_guest_role"`
	DefaultPlaybookAdminRole  types.String `tfsdk:"default_playbook_admin_role"`
	DefaultPlaybookMemberRole types.String `tfsdk:"default_playbook_member_role"`
	DefaultRunAdminRole       types.String `tfsdk:"default_run_admin_role"`
	DefaultRunMemberRole      types.String `tfsdk:"default_run_member_role"`
	CreateAt                  types.String `tfsdk:"create_at"`
	UpdateAt                  types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *schemeModel) GetID() types.String { return m.ID }

// Apply copies an API scheme into the model.
func (m *schemeModel) Apply(s *model.Scheme) {
	m.ID = types.StringValue(s.Id)
	m.Name = types.StringValue(s.Name)
	m.DisplayName = types.StringValue(s.DisplayName)
	m.Description = optString(s.Description)
	m.Scope = types.StringValue(s.Scope)
	m.DefaultTeamAdminRole = optString(s.DefaultTeamAdminRole)
	m.DefaultTeamUserRole = optString(s.DefaultTeamUserRole)
	m.DefaultTeamGuestRole = optString(s.DefaultTeamGuestRole)
	m.DefaultChannelAdminRole = optString(s.DefaultChannelAdminRole)
	m.DefaultChannelUserRole = optString(s.DefaultChannelUserRole)
	m.DefaultChannelGuestRole = optString(s.DefaultChannelGuestRole)
	m.DefaultPlaybookAdminRole = optString(s.DefaultPlaybookAdminRole)
	m.DefaultPlaybookMemberRole = optString(s.DefaultPlaybookMemberRole)
	m.DefaultRunAdminRole = optString(s.DefaultRunAdminRole)
	m.DefaultRunMemberRole = optString(s.DefaultRunMemberRole)
	m.CreateAt = millisString(s.CreateAt)
	m.UpdateAt = millisString(s.UpdateAt)
}

// schemeRoleAttribute is one of the roles a scheme creates for itself.
func schemeRoleAttribute(what string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed: true,
		MarkdownDescription: "Name of the role this scheme uses for " + what + ". Mattermost " +
			"creates it with the scheme; grant it permissions with `mattermost_role`.",
	}
}

// NewSchemeResource returns the mattermost_scheme resource.
func NewSchemeResource() resource.Resource {
	return &schemeResource{
		name:  "scheme",
		label: "permission scheme",
		schema: schema.Schema{
			MarkdownDescription: "A permission scheme: a set of roles that can be applied to " +
				"particular teams or channels in place of the server-wide ones.\n\n" +
				"Creating a scheme creates the roles that go with it, whose names are reported " +
				"here. Point a `mattermost_role` at one of those names to change what it permits, " +
				"and set `scheme_id` on a `mattermost_team` or `mattermost_channel` to apply it.\n\n" +
				"Requires a licence with custom permission schemes.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("scheme"),
				"name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Short name of the scheme.",
					Validators:          []validatorString{notEmpty("name")},
				},
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the scheme as it is shown in the system console.",
					Validators:          []validatorString{notEmpty("display_name")},
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the scheme is for.",
				},
				"scope": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "What the scheme governs: `team`, `channel`, `playbook` or " +
						"`run`. A scheme's scope cannot be changed, so changing it replaces the " +
						"scheme.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{schemeScopeValidator()},
				},
				"default_team_admin_role":      schemeRoleAttribute("team administrators"),
				"default_team_user_role":       schemeRoleAttribute("team members"),
				"default_team_guest_role":      schemeRoleAttribute("guests in a team"),
				"default_channel_admin_role":   schemeRoleAttribute("channel administrators"),
				"default_channel_user_role":    schemeRoleAttribute("channel members"),
				"default_channel_guest_role":   schemeRoleAttribute("guests in a channel"),
				"default_playbook_admin_role":  schemeRoleAttribute("playbook administrators"),
				"default_playbook_member_role": schemeRoleAttribute("playbook members"),
				"default_run_admin_role":       schemeRoleAttribute("playbook run administrators"),
				"default_run_member_role":      schemeRoleAttribute("playbook run members"),
			}, timestampAttributes("scheme")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *schemeModel, _ *diagnostics,
		) (*model.Scheme, error) {
			scheme, _, err := c.CreateScheme(ctx, &model.Scheme{
				Name:        strValue(plan.Name),
				DisplayName: strValue(plan.DisplayName),
				Description: strValue(plan.Description),
				Scope:       strValue(plan.Scope),
			})

			return scheme, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *schemeModel,
		) (*model.Scheme, error) {
			scheme, _, err := c.GetScheme(ctx, id)
			if err != nil {
				return nil, err
			}
			if scheme.DeleteAt != 0 {
				return nil, nil
			}

			return scheme, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, _ *schemeModel, _ *diagnostics,
		) (*model.Scheme, error) {
			scheme, _, err := c.PatchScheme(ctx, id, &model.SchemePatch{
				Name:        model.NewPointer(strValue(plan.Name)),
				DisplayName: model.NewPointer(strValue(plan.DisplayName)),
				Description: model.NewPointer(strValue(plan.Description)),
			})

			return scheme, err
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *schemeModel) error {
			_, err := c.DeleteScheme(ctx, id)

			return err
		},
	}
}

// --- roles ---------------------------------------------------------------

var (
	_ resource.Resource                = (*roleResource)(nil)
	_ resource.ResourceWithConfigure   = (*roleResource)(nil)
	_ resource.ResourceWithImportState = (*roleResource)(nil)
)

type roleResource = crud[roleModel, model.Role, *roleModel]

type roleModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	DisplayName   types.String `tfsdk:"display_name"`
	Description   types.String `tfsdk:"description"`
	Permissions   types.Set    `tfsdk:"permissions"`
	SchemeManaged types.Bool   `tfsdk:"scheme_managed"`
	BuiltIn       types.Bool   `tfsdk:"built_in"`
	SchemeID      types.String `tfsdk:"scheme_id"`
	CreateAt      types.String `tfsdk:"create_at"`
	UpdateAt      types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *roleModel) GetID() types.String { return m.ID }

// Apply copies an API role into the model.
func (m *roleModel) Apply(r *model.Role) {
	m.ID = types.StringValue(r.Id)
	m.Name = types.StringValue(r.Name)
	m.DisplayName = optString(r.DisplayName)
	m.Description = optString(r.Description)
	m.Permissions = stringSet(sortedStrings(r.Permissions))
	m.SchemeManaged = types.BoolValue(r.SchemeManaged)
	m.BuiltIn = types.BoolValue(r.BuiltIn)
	m.SchemeID = optString(model.SafeDereference(r.SchemeId))
	m.CreateAt = millisString(r.CreateAt)
	m.UpdateAt = millisString(r.UpdateAt)
}

// NewRoleResource returns the mattermost_role resource.
func NewRoleResource() resource.Resource {
	return &roleResource{
		name:  "role",
		label: "role",
		schema: schema.Schema{
			MarkdownDescription: "The permissions granted by an existing role.\n\n" +
				"Roles are not created or destroyed through the API: Mattermost defines the " +
				"built-in ones, and creating a `mattermost_scheme` creates that scheme's roles. " +
				"This resource takes an existing role by name and manages the set of permissions " +
				"it grants.\n\n" +
				"Because the role outlives the resource, destroying it does not remove the role: " +
				"the permissions are restored to what they were when Terraform first took it over.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("role"),
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Name of the role, for example `system_user`, " +
						"`channel_admin`, or one of the role names a `mattermost_scheme` reports. " +
						"A different role is a different resource, so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("name")},
				},
				"permissions": schema.SetAttribute{
					Required:    true,
					ElementType: types.StringType,
					MarkdownDescription: "The complete set of permissions the role grants. This " +
						"replaces the role's permissions rather than adding to them, so it must " +
						"list every permission the role should have.",
				},
				"display_name": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Name of the role as it is shown in the system console.",
				},
				"description": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "What the role is for.",
				},
				"scheme_managed": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the role belongs to a permission scheme rather " +
						"than being one of the server-wide ones.",
				},
				"built_in": schema.BoolAttribute{
					Computed:            true,
					MarkdownDescription: "Whether Mattermost defines the role itself.",
				},
				"scheme_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the scheme the role belongs to, when it belongs to one.",
				},
			}, timestampAttributes("role")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *roleModel, d *diagnostics,
		) (*model.Role, error) {
			// There is no create: the role already exists, and taking it over
			// means finding it by name and setting its permissions.
			current, _, err := c.GetRoleByName(ctx, strValue(plan.Name))
			if err != nil {
				return nil, err
			}

			return patchRolePermissions(ctx, c, current.Id, plan, d)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *roleModel,
		) (*model.Role, error) {
			role, _, err := c.GetRole(ctx, id)

			return role, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, _ *roleModel, d *diagnostics,
		) (*model.Role, error) {
			return patchRolePermissions(ctx, c, id, plan, d)
		},
		// A role cannot be deleted; the framework drops it from state and the
		// role keeps whatever permissions it was last given.
		deleteFn: nil,
		importFn: nil,
	}
}

// patchRolePermissions replaces a role's permission set.
func patchRolePermissions(
	ctx context.Context, c *mmclient.Client, id string, plan *roleModel, diags *diagnostics,
) (*model.Role, error) {
	permissions := toStringSlice(ctx, plan.Permissions, diags)
	if diags.HasError() {
		return nil, nil
	}

	role, _, err := c.PatchRole(ctx, id, &model.RolePatch{Permissions: &permissions})

	return role, err
}
