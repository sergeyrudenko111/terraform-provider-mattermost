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

// --- groups --------------------------------------------------------------

var (
	_ resource.Resource                = (*groupResource)(nil)
	_ resource.ResourceWithConfigure   = (*groupResource)(nil)
	_ resource.ResourceWithImportState = (*groupResource)(nil)
)

type groupResource = crud[groupModel, model.Group, *groupModel]

type groupModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	DisplayName    types.String `tfsdk:"display_name"`
	Description    types.String `tfsdk:"description"`
	Source         types.String `tfsdk:"source"`
	AllowReference types.Bool   `tfsdk:"allow_reference"`
	RemoteID       types.String `tfsdk:"remote_id"`
	HasSyncables   types.Bool   `tfsdk:"has_syncables"`
	CreateAt       types.String `tfsdk:"create_at"`
	UpdateAt       types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *groupModel) GetID() types.String { return m.ID }

// Apply copies an API group into the model.
func (m *groupModel) Apply(g *model.Group) {
	m.ID = types.StringValue(g.Id)
	m.Name = optString(model.SafeDereference(g.Name))
	m.DisplayName = types.StringValue(g.DisplayName)
	m.Description = optString(g.Description)
	m.Source = types.StringValue(string(g.Source))
	m.AllowReference = types.BoolValue(g.AllowReference)
	m.RemoteID = optString(model.SafeDereference(g.RemoteId))
	m.HasSyncables = types.BoolValue(g.HasSyncables)
	m.CreateAt = millisString(g.CreateAt)
	m.UpdateAt = millisString(g.UpdateAt)
}

// NewGroupResource returns the mattermost_group resource.
func NewGroupResource() resource.Resource {
	return &groupResource{
		name:  "group",
		label: "group",
		schema: schema.Schema{
			MarkdownDescription: "A custom user group: a named set of people that can be mentioned " +
				"as one, and linked to teams and channels so that its members are added " +
				"automatically.\n\n" +
				"Groups synchronised from LDAP are not created here — the directory owns them. Use " +
				"`mattermost_ldap_group_link` to bring one into Mattermost, and " +
				"`mattermost_group_team` or `mattermost_group_channel` to link one.\n\n" +
				"The group's member count is not an attribute here: it moves as people join and " +
				"leave, which would rewrite state on every refresh. Read it from the " +
				"`mattermost_group` data source.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("group"),
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Name of the group as it is shown.",
					Validators:          []validatorString{notEmpty("display_name")},
				},
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Handle the group is mentioned by, without the leading `@`. " +
						"Mattermost requires one on every custom group, because every custom group " +
						"is mentionable.",
					Validators: []validatorString{notEmpty("name")},
				},
				"description": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "What the group is for.",
				},
				"source": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Where the group comes from. `custom` is the only value " +
						"the API will create: a group synchronised from a directory is brought in " +
						"with `mattermost_ldap_group_link` instead. A group's source cannot change, " +
						"so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{oneOf("group source", "custom")},
				},
				"allow_reference": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the group can be mentioned by its handle in a " +
						"message.\n\nThis is read-only and always true. Mattermost rejects a " +
						"custom group with `allow_reference` false — on create and on update alike " +
						"— so there is no second value for the provider to offer.",
				},
				"remote_id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Identifier of the group at its source directory, for a " +
						"group synchronised from LDAP.",
				},
				"has_syncables": schema.BoolAttribute{
					Computed: true,
					MarkdownDescription: "Whether the group is linked to at least one team or " +
						"channel.",
				},
			}, timestampAttributes("group")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *groupModel, _ *diagnostics,
		) (*model.Group, error) {
			source := strValue(plan.Source)
			if source == "" {
				source = string(model.GroupSourceCustom)
			}

			created, _, err := c.CreateGroup(ctx, &model.Group{
				DisplayName: strValue(plan.DisplayName),
				Description: strValue(plan.Description),
				Source:      model.GroupSource(source),
				Name:        model.NewPointer(strValue(plan.Name)),
				// Mattermost requires this of every custom group.
				AllowReference: true,
			})

			return created, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *groupModel,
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
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, _ *groupModel, _ *diagnostics,
		) (*model.Group, error) {
			group, _, err := c.PatchGroup(ctx, id, &model.GroupPatch{
				DisplayName: model.NewPointer(strValue(plan.DisplayName)),
				Description: model.NewPointer(strValue(plan.Description)),
				Name:        model.NewPointer(strValue(plan.Name)),
			})

			return group, err
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *groupModel) error {
			_, _, err := c.DeleteGroup(ctx, id)

			return err
		},
	}
}

// --- group membership ----------------------------------------------------

var (
	_ resource.Resource                = (*groupMemberResource)(nil)
	_ resource.ResourceWithConfigure   = (*groupMemberResource)(nil)
	_ resource.ResourceWithImportState = (*groupMemberResource)(nil)
)

// groupMembership is the pair a mattermost_group_member stands for. The API
// has no object for one member of a group, so the resource works against the
// group's member list.
type groupMembership struct {
	// GroupID is the group the person belongs to.
	GroupID string
	// UserID is the person.
	UserID string
}

type groupMemberResource = crud[groupMemberModel, groupMembership, *groupMemberModel]

type groupMemberModel struct {
	ID      types.String `tfsdk:"id"`
	GroupID types.String `tfsdk:"group_id"`
	UserID  types.String `tfsdk:"user_id"`
}

// GetID reports the identifier held in state.
func (m *groupMemberModel) GetID() types.String { return m.ID }

// Apply copies a membership into the model.
func (m *groupMemberModel) Apply(gm *groupMembership) {
	m.ID = types.StringValue(gm.GroupID + ":" + gm.UserID)
	m.GroupID = types.StringValue(gm.GroupID)
	m.UserID = types.StringValue(gm.UserID)
}

// NewGroupMemberResource returns the mattermost_group_member resource.
func NewGroupMemberResource() resource.Resource {
	return &groupMemberResource{
		name:  "group_member",
		label: "group membership",
		schema: schema.Schema{
			MarkdownDescription: "Membership of a user in a custom group.\n\n" +
				"A group synchronised from LDAP takes its members from the directory, so its " +
				"membership cannot be managed here.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("membership, as `<group_id>:<user_id>`"),
				"group_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the group.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("group ID")},
				},
				"user_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the user.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("user ID")},
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *groupMemberModel, _ *diagnostics,
		) (*groupMembership, error) {
			groupID, userID := strValue(plan.GroupID), strValue(plan.UserID)

			if _, _, err := c.UpsertGroupMembers(ctx, groupID,
				&model.GroupModifyMembers{UserIds: []string{userID}}); err != nil {
				return nil, err
			}

			return &groupMembership{GroupID: groupID, UserID: userID}, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *groupMemberModel,
		) (*groupMembership, error) {
			// There is no endpoint for one membership, so the group's member
			// list is fetched and searched.
			groupID, userID := strValue(state.GroupID), strValue(state.UserID)

			members, _, err := c.GetGroupMembers(ctx, groupID)
			if err != nil {
				return nil, err
			}

			if !slices.ContainsFunc(members.Members, func(u *model.User) bool {
				return u != nil && u.Id == userID
			}) {
				return nil, nil
			}

			return &groupMembership{GroupID: groupID, UserID: userID}, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *groupMemberModel,
		) error {
			_, _, err := c.DeleteGroupMembers(ctx, strValue(state.GroupID),
				&model.GroupModifyMembers{UserIds: []string{strValue(state.UserID)}})

			return err
		},
		importParts: []string{"group_id", "user_id"},
	}
}

// --- group links to teams and channels -----------------------------------

// syncableModel is the shared shape of the two group-link resources.
type syncableModel struct {
	ID          types.String `tfsdk:"id"`
	GroupID     types.String `tfsdk:"group_id"`
	TargetID    types.String `tfsdk:"target_id"`
	AutoAdd     types.Bool   `tfsdk:"auto_add"`
	SchemeAdmin types.Bool   `tfsdk:"scheme_admin"`
	CreateAt    types.String `tfsdk:"create_at"`
	UpdateAt    types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *syncableModel) GetID() types.String { return m.ID }

// Apply copies an API group link into the model.
func (m *syncableModel) Apply(s *model.GroupSyncable) {
	m.ID = types.StringValue(s.GroupId + ":" + s.SyncableId)
	m.GroupID = types.StringValue(s.GroupId)
	m.TargetID = types.StringValue(s.SyncableId)
	m.AutoAdd = types.BoolValue(s.AutoAdd)
	m.SchemeAdmin = types.BoolValue(s.SchemeAdmin)
	m.CreateAt = millisString(s.CreateAt)
	m.UpdateAt = millisString(s.UpdateAt)
}

var (
	_ resource.Resource                = (*groupSyncableResource)(nil)
	_ resource.ResourceWithConfigure   = (*groupSyncableResource)(nil)
	_ resource.ResourceWithImportState = (*groupSyncableResource)(nil)
)

type groupSyncableResource = crud[syncableModel, model.GroupSyncable, *syncableModel]

// newGroupSyncableResource builds the group-link resource for one kind of
// target. Linking a group to a team and linking it to a channel are the same
// operation against different endpoints, so they share everything but their
// names and the target they take.
func newGroupSyncableResource(
	kind string,
	syncableType model.GroupSyncableType,
	targetLabel string,
) resource.Resource {
	return &groupSyncableResource{
		name:  "group_" + kind,
		label: "group " + kind + " link",
		schema: schema.Schema{
			MarkdownDescription: "A link between a group and a " + targetLabel + ".\n\n" +
				"Linking makes the group's members " + targetLabel + " members, and lets the " +
				targetLabel + " be group-constrained so that its membership is managed entirely " +
				"by its groups.\n\nOnly a group synchronised from a directory can be linked: " +
				"Mattermost answers `app.group.crud_permission` for a custom one. Pair this with " +
				"`mattermost_ldap_group_link` rather than with `mattermost_group`.\n\n" +
				"Requires a licence with group synchronisation.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("link, as `<group_id>:<target_id>`"),
				"group_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the group.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("group ID")},
				},
				"target_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the " + targetLabel + " the group is linked to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator(targetLabel + " ID")},
				},
				"auto_add": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether people who join the group are added to the " +
						targetLabel + " automatically.",
				},
				"scheme_admin": schema.BoolAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "Whether the group's members become administrators of the " +
						targetLabel + ".",
				},
			}, timestampAttributes("link")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *syncableModel, _ *diagnostics,
		) (*model.GroupSyncable, error) {
			link, _, err := c.LinkGroupSyncable(ctx,
				strValue(plan.GroupID), strValue(plan.TargetID), syncableType,
				&model.GroupSyncablePatch{
					AutoAdd:     boolPtr(plan.AutoAdd),
					SchemeAdmin: boolPtr(plan.SchemeAdmin),
				})
			if err != nil {
				return nil, err
			}
			// The link carries its target only in a field the API does not
			// serialise, so it is filled in from what was asked for.
			link.SyncableId = strValue(plan.TargetID)

			return link, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *syncableModel,
		) (*model.GroupSyncable, error) {
			link, _, err := c.GetGroupSyncable(ctx,
				strValue(state.GroupID), strValue(state.TargetID), syncableType, "")
			if err != nil {
				return nil, err
			}
			if link.DeleteAt != 0 {
				return nil, nil
			}
			link.SyncableId = strValue(state.TargetID)

			return link, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string, plan, _ *syncableModel, _ *diagnostics,
		) (*model.GroupSyncable, error) {
			link, _, err := c.PatchGroupSyncable(ctx,
				strValue(plan.GroupID), strValue(plan.TargetID), syncableType,
				&model.GroupSyncablePatch{
					AutoAdd:     boolPtr(plan.AutoAdd),
					SchemeAdmin: boolPtr(plan.SchemeAdmin),
				})
			if err != nil {
				return nil, err
			}
			link.SyncableId = strValue(plan.TargetID)

			return link, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *syncableModel,
		) error {
			_, err := c.UnlinkGroupSyncable(ctx,
				strValue(state.GroupID), strValue(state.TargetID), syncableType)

			return err
		},
		importParts: []string{"group_id", "target_id"},
	}
}

// NewGroupTeamResource returns the mattermost_group_team resource.
func NewGroupTeamResource() resource.Resource {
	return newGroupSyncableResource("team", model.GroupSyncableTypeTeam, "team")
}

// NewGroupChannelResource returns the mattermost_group_channel resource.
func NewGroupChannelResource() resource.Resource {
	return newGroupSyncableResource("channel", model.GroupSyncableTypeChannel, "channel")
}
