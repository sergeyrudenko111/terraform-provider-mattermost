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

// --- sidebar categories --------------------------------------------------

var (
	_ resource.Resource                = (*sidebarCategoryResource)(nil)
	_ resource.ResourceWithConfigure   = (*sidebarCategoryResource)(nil)
	_ resource.ResourceWithImportState = (*sidebarCategoryResource)(nil)
)

type sidebarCategoryResource = crud[
	sidebarCategoryModel, model.SidebarCategoryWithChannels, *sidebarCategoryModel]

type sidebarCategoryModel struct {
	ID          types.String `tfsdk:"id"`
	UserID      types.String `tfsdk:"user_id"`
	TeamID      types.String `tfsdk:"team_id"`
	DisplayName types.String `tfsdk:"display_name"`
	ChannelIDs  types.List   `tfsdk:"channel_ids"`
	Sorting     types.String `tfsdk:"sorting"`
	Muted       types.Bool   `tfsdk:"muted"`
	Type        types.String `tfsdk:"type"`
	SortOrder   types.Int64  `tfsdk:"sort_order"`
}

// GetID reports the identifier held in state.
func (m *sidebarCategoryModel) GetID() types.String { return m.ID }

// Apply copies an API sidebar category into the model.
func (m *sidebarCategoryModel) Apply(cat *model.SidebarCategoryWithChannels) {
	m.ID = types.StringValue(cat.Id)
	m.UserID = types.StringValue(cat.UserId)
	m.TeamID = types.StringValue(cat.TeamId)
	m.DisplayName = types.StringValue(cat.DisplayName)
	m.ChannelIDs = applyStringList(m.ChannelIDs, cat.Channels)
	m.Sorting = optString(string(cat.Sorting))
	m.Muted = types.BoolValue(cat.Muted)
	m.Type = types.StringValue(string(cat.Type))
	m.SortOrder = types.Int64Value(cat.SortOrder)
}

// NewSidebarCategoryResource returns the mattermost_sidebar_category resource.
func NewSidebarCategoryResource() resource.Resource {
	return &sidebarCategoryResource{
		name:  "sidebar_category",
		label: "sidebar category",
		schema: schema.Schema{
			MarkdownDescription: "A custom group in one person's channel sidebar, for one team.\n\n" +
				"Sidebar categories belong to a user rather than to the server, so this is for " +
				"setting up an account — a shared or automated one, most usefully — rather than " +
				"for arranging anybody else's screen.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("category"),
				"user_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the user whose sidebar this is.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("user ID")},
				},
				"team_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the team the sidebar belongs to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("team ID")},
				},
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the category as it is shown in the sidebar.",
					Validators:          []validatorString{notEmpty("display_name")},
				},
				"channel_ids": schema.ListAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "IDs of the channels in the category, in the order they " +
						"appear. A channel can only be in one category at a time, so adding one " +
						"here takes it out of whichever category held it.",
				},
				"sorting": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "How the channels are ordered: `alpha`, `recent`, or " +
						"`manual` to keep the order of `channel_ids`.",
					Validators: []validatorString{
						oneOf("sorting", "alpha", "recent", "manual", ""),
					},
				},
				"muted": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Whether every channel in the category is muted.",
				},
				"type": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Kind of category. Always `custom` for one made here; " +
						"Mattermost's own are `channels`, `favorites` and `direct_messages`.",
				},
				"sort_order": schema.Int64Attribute{
					Computed:            true,
					MarkdownDescription: "Where the category sits among the others.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *sidebarCategoryModel, d *diagnostics,
		) (*model.SidebarCategoryWithChannels, error) {
			created, _, err := c.CreateSidebarCategoryForTeamForUser(ctx,
				strValue(plan.UserID), strValue(plan.TeamID), plan.category(ctx, "", d))
			if err != nil {
				return nil, err
			}

			// The create endpoint takes the channels but does not always
			// answer with them, so the category is read back.
			return readSidebarCategory(ctx, c, created.Id, plan)
		},
		readFn: readSidebarCategory,
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *sidebarCategoryModel, d *diagnostics,
		) (*model.SidebarCategoryWithChannels, error) {
			updated, _, err := c.UpdateSidebarCategoryForTeamForUser(ctx,
				strValue(plan.UserID), strValue(plan.TeamID), id, plan.category(ctx, id, d))
			if err != nil {
				return nil, err
			}

			return updated, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, state *sidebarCategoryModel,
		) error {
			_, err := c.DeleteSidebarCategoryForTeamForUser(ctx,
				strValue(state.UserID), strValue(state.TeamID), id)

			return err
		},
		importParts: []string{"user_id", "team_id", "id"},
	}
}

// readSidebarCategory fetches one category.
func readSidebarCategory(
	ctx context.Context, c *mmclient.Client, id string, state *sidebarCategoryModel,
) (*model.SidebarCategoryWithChannels, error) {
	category, _, err := c.GetSidebarCategoryForTeamForUser(ctx,
		strValue(state.UserID), strValue(state.TeamID), id, "")

	return category, err
}

// category renders the plan as the API object.
func (m *sidebarCategoryModel) category(
	ctx context.Context, id string, diags *diagnostics,
) *model.SidebarCategoryWithChannels {
	return &model.SidebarCategoryWithChannels{
		SidebarCategory: model.SidebarCategory{
			Id:          id,
			UserId:      strValue(m.UserID),
			TeamId:      strValue(m.TeamID),
			DisplayName: strValue(m.DisplayName),
			Sorting:     model.SidebarCategorySorting(strValue(m.Sorting)),
			Muted:       boolValue(m.Muted),
			Type:        model.SidebarCategoryCustom,
		},
		Channels: toStringSlice(ctx, m.ChannelIDs, diags),
	}
}

// --- custom profile attributes -------------------------------------------

var (
	_ resource.Resource                = (*profileAttributeResource)(nil)
	_ resource.ResourceWithConfigure   = (*profileAttributeResource)(nil)
	_ resource.ResourceWithImportState = (*profileAttributeResource)(nil)
)

type profileAttributeResource = crud[
	profileAttributeModel, model.PropertyField, *profileAttributeModel]

type profileAttributeModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Type      types.String `tfsdk:"type"`
	Attrs     types.String `tfsdk:"attrs"`
	GroupID   types.String `tfsdk:"group_id"`
	CreatedBy types.String `tfsdk:"created_by"`
	CreateAt  types.String `tfsdk:"create_at"`
	UpdateAt  types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *profileAttributeModel) GetID() types.String { return m.ID }

// Apply copies an API property field into the model.
func (m *profileAttributeModel) Apply(f *model.PropertyField) {
	m.ID = types.StringValue(f.ID)
	m.Name = types.StringValue(f.Name)
	m.Type = types.StringValue(string(f.Type))
	m.GroupID = optString(f.GroupID)
	m.CreatedBy = optString(f.CreatedBy)
	m.CreateAt = millisString(f.CreateAt)
	m.UpdateAt = millisString(f.UpdateAt)
	m.Attrs = applyManagedJSON(m.Attrs, f.Attrs)
}

// NewProfileAttributeResource returns the
// mattermost_custom_profile_attribute resource.
func NewProfileAttributeResource() resource.Resource {
	return &profileAttributeResource{
		name:  "custom_profile_attribute",
		label: "custom profile attribute",
		schema: schema.Schema{
			MarkdownDescription: "A field added to everyone's profile: a location, a pronoun set, " +
				"a team name.\n\nThis declares the field. The values people put in it are theirs " +
				"to set, and are not managed here.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("attribute"),
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Name of the attribute, as it is shown on a profile.\n\n" +
						"Mattermost compiles these names into the expressions its access-control " +
						"rules are written in, so a name may contain only letters, numbers and " +
						"underscores, and may not begin with a number.",
					Validators: []validatorString{profileAttributeNameValidator()},
				},
				"type": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Kind of value the attribute holds: `text`, `select`, " +
						"`multiselect`, `date`, `user` or `multiuser`. The kind cannot change, so " +
						"changing it replaces the attribute.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators: []validatorString{
						oneOf("attribute type", "text", "select", "multiselect", "date",
							"user", "multiuser"),
					},
				},
				"attrs": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Extra settings for the attribute, as a JSON object: the " +
						"`options` of a `select`, the `visibility` of any of them, a `value_type` " +
						"such as `email` or `url` on a `text`.\n\nOnly the keys named here are " +
						"managed; Mattermost fills in the rest.",
					Validators: []validatorString{isJSONObject()},
				},
				"group_id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "ID of the property group the attribute belongs to, which " +
						"is the custom profile attribute group.",
				},
				"created_by": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who added the attribute.",
				},
			}, timestampAttributes("attribute")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *profileAttributeModel, d *diagnostics,
		) (*model.PropertyField, error) {
			field, _, err := c.CreateCPAField(ctx, &model.PropertyField{
				Name:  strValue(plan.Name),
				Type:  model.PropertyFieldType(strValue(plan.Type)),
				Attrs: jsonObject(plan.Attrs, "attrs", d),
			})

			return field, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *profileAttributeModel,
		) (*model.PropertyField, error) {
			// There is no endpoint for one attribute, so they are listed and
			// searched.
			fields, _, err := c.ListCPAFields(ctx)
			if err != nil {
				return nil, err
			}

			idx := slices.IndexFunc(fields, func(f *model.PropertyField) bool {
				return f != nil && f.ID == id && f.DeleteAt == 0
			})
			if idx < 0 {
				return nil, nil
			}

			return fields[idx], nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *profileAttributeModel, d *diagnostics,
		) (*model.PropertyField, error) {
			attrs := model.StringInterface(jsonObject(plan.Attrs, "attrs", d))
			if d.HasError() {
				return nil, nil
			}

			field, _, err := c.PatchCPAField(ctx, id, &model.PropertyFieldPatch{
				Name:  model.NewPointer(strValue(plan.Name)),
				Attrs: &attrs,
			})

			return field, err
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *profileAttributeModel,
		) error {
			_, err := c.DeleteCPAField(ctx, id)

			return err
		},
	}
}
