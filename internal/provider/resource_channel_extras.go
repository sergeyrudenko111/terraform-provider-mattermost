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

// --- channel bookmarks ---------------------------------------------------

var (
	_ resource.Resource                = (*channelBookmarkResource)(nil)
	_ resource.ResourceWithConfigure   = (*channelBookmarkResource)(nil)
	_ resource.ResourceWithImportState = (*channelBookmarkResource)(nil)
)

type channelBookmarkResource = crud[
	channelBookmarkModel, model.ChannelBookmark, *channelBookmarkModel]

type channelBookmarkModel struct {
	ID          types.String `tfsdk:"id"`
	ChannelID   types.String `tfsdk:"channel_id"`
	DisplayName types.String `tfsdk:"display_name"`
	Type        types.String `tfsdk:"type"`
	LinkURL     types.String `tfsdk:"link_url"`
	FileID      types.String `tfsdk:"file_id"`
	ImageURL    types.String `tfsdk:"image_url"`
	Emoji       types.String `tfsdk:"emoji"`
	SortOrder   types.Int64  `tfsdk:"sort_order"`
	OwnerID     types.String `tfsdk:"owner_id"`
	CreateAt    types.String `tfsdk:"create_at"`
	UpdateAt    types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *channelBookmarkModel) GetID() types.String { return m.ID }

// Apply copies an API channel bookmark into the model.
func (m *channelBookmarkModel) Apply(b *model.ChannelBookmark) {
	m.ID = types.StringValue(b.Id)
	m.ChannelID = types.StringValue(b.ChannelId)
	m.DisplayName = types.StringValue(b.DisplayName)
	m.Type = types.StringValue(string(b.Type))
	m.LinkURL = optString(b.LinkUrl)
	m.FileID = optString(b.FileId)
	m.ImageURL = optString(b.ImageUrl)
	m.Emoji = optString(b.Emoji)
	m.SortOrder = types.Int64Value(b.SortOrder)
	m.OwnerID = optString(b.OwnerId)
	m.CreateAt = millisString(b.CreateAt)
	m.UpdateAt = millisString(b.UpdateAt)
}

// NewChannelBookmarkResource returns the mattermost_channel_bookmark resource.
func NewChannelBookmarkResource() resource.Resource {
	return &channelBookmarkResource{
		name:  "channel_bookmark",
		label: "channel bookmark",
		schema: schema.Schema{
			MarkdownDescription: "A bookmark in a channel's bookmark bar: a link, or a file that " +
				"has already been uploaded to the channel.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("bookmark"),
				"channel_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the channel the bookmark belongs to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("channel ID")},
				},
				"display_name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Text shown on the bookmark.",
					Validators:          []validatorString{notEmpty("display_name")},
				},
				"type": schema.StringAttribute{
					Optional: true,
					Computed: true,
					MarkdownDescription: "What the bookmark points at: `link` for a `link_url`, or " +
						"`file` for a `file_id`. Defaults to `link`. A bookmark's kind cannot " +
						"change, so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{oneOf("bookmark type", "link", "file")},
				},
				"link_url": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Address the bookmark points at, for a `link` bookmark.",
				},
				"file_id": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "ID of the file the bookmark points at, for a `file` " +
						"bookmark. The file must already be in the channel.",
				},
				"image_url": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Image shown alongside the bookmark, for a `link` bookmark.",
				},
				"emoji": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Emoji shown alongside the bookmark, without colons.",
				},
				"sort_order": schema.Int64Attribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Position of the bookmark in the bar, counting from zero.",
				},
				"owner_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who created the bookmark.",
				},
			}, timestampAttributes("bookmark")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *channelBookmarkModel, _ *diagnostics,
		) (*model.ChannelBookmark, error) {
			bookmarkType := model.ChannelBookmarkType(strValue(plan.Type))
			if bookmarkType == "" {
				bookmarkType = model.ChannelBookmarkLink
			}

			created, _, err := c.CreateChannelBookmark(ctx, &model.ChannelBookmark{
				ChannelId:   strValue(plan.ChannelID),
				DisplayName: strValue(plan.DisplayName),
				Type:        bookmarkType,
				LinkUrl:     strValue(plan.LinkURL),
				FileId:      strValue(plan.FileID),
				ImageUrl:    strValue(plan.ImageURL),
				Emoji:       strValue(plan.Emoji),
				SortOrder:   int64Value(plan.SortOrder),
			})
			if err != nil {
				return nil, err
			}

			return created.ChannelBookmark, nil
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, state *channelBookmarkModel,
		) (*model.ChannelBookmark, error) {
			// There is no endpoint for one bookmark, so the channel's
			// bookmarks are listed and searched.
			bookmarks, _, err := c.ListChannelBookmarksForChannel(ctx, strValue(state.ChannelID), 0)
			if err != nil {
				return nil, err
			}

			idx := slices.IndexFunc(bookmarks, func(b *model.ChannelBookmarkWithFileInfo) bool {
				return b != nil && b.ChannelBookmark != nil && b.Id == id && b.DeleteAt == 0
			})
			if idx < 0 {
				return nil, nil
			}

			return bookmarks[idx].ChannelBookmark, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *channelBookmarkModel, _ *diagnostics,
		) (*model.ChannelBookmark, error) {
			updated, _, err := c.UpdateChannelBookmark(ctx, strValue(plan.ChannelID), id,
				&model.ChannelBookmarkPatch{
					DisplayName: model.NewPointer(strValue(plan.DisplayName)),
					LinkUrl:     model.NewPointer(strValue(plan.LinkURL)),
					FileId:      model.NewPointer(strValue(plan.FileID)),
					ImageUrl:    model.NewPointer(strValue(plan.ImageURL)),
					Emoji:       model.NewPointer(strValue(plan.Emoji)),
					SortOrder:   int64Ptr(plan.SortOrder),
				})
			if err != nil {
				return nil, err
			}

			return updated.Updated.ChannelBookmark, nil
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, state *channelBookmarkModel,
		) error {
			_, _, err := c.DeleteChannelBookmark(ctx, strValue(state.ChannelID), id)

			return err
		},
		importParts: []string{"channel_id", "id"},
	}
}

// --- user preferences ----------------------------------------------------

var (
	_ resource.Resource                = (*preferenceResource)(nil)
	_ resource.ResourceWithConfigure   = (*preferenceResource)(nil)
	_ resource.ResourceWithImportState = (*preferenceResource)(nil)
)

type preferenceResource = crud[preferenceModel, model.Preference, *preferenceModel]

type preferenceModel struct {
	ID       types.String `tfsdk:"id"`
	UserID   types.String `tfsdk:"user_id"`
	Category types.String `tfsdk:"category"`
	Name     types.String `tfsdk:"name"`
	Value    types.String `tfsdk:"value"`
}

// GetID reports the identifier held in state.
func (m *preferenceModel) GetID() types.String { return m.ID }

// Apply copies an API preference into the model.
func (m *preferenceModel) Apply(p *model.Preference) {
	m.ID = types.StringValue(p.UserId + ":" + p.Category + ":" + p.Name)
	m.UserID = types.StringValue(p.UserId)
	m.Category = types.StringValue(p.Category)
	m.Name = optString(p.Name)
	m.Value = types.StringValue(p.Value)
}

// NewPreferenceResource returns the mattermost_preference resource.
func NewPreferenceResource() resource.Resource {
	return &preferenceResource{
		name:  "preference",
		label: "preference",
		schema: schema.Schema{
			MarkdownDescription: "One of a user's preferences: a value stored under a category and " +
				"a name.\n\nThis is how per-account settings that have no endpoint of their own " +
				"are set — the theme, the channel sidebar's grouping, whether tutorial prompts " +
				"have been dismissed.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("preference, as `<user_id>:<category>:<name>`"),
				"user_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the user the preference belongs to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("user ID")},
				},
				"category": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Category the preference is filed under, for example " +
						"`display_settings` or `theme`.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("category")},
				},
				"name": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Name of the preference within its category. Some " +
						"categories key their single value by an empty name.",
					PlanModifiers: []planModifierString{requiresReplace()},
				},
				"value": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "The value. Mattermost stores every preference as a " +
						"string; a structured one is a JSON document in that string.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *preferenceModel, _ *diagnostics,
		) (*model.Preference, error) {
			return upsertPreference(ctx, c, plan)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *preferenceModel,
		) (*model.Preference, error) {
			pref, _, err := c.GetPreferenceByCategoryAndName(ctx,
				strValue(state.UserID), strValue(state.Category), strValue(state.Name))

			return pref, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string, plan, _ *preferenceModel, _ *diagnostics,
		) (*model.Preference, error) {
			return upsertPreference(ctx, c, plan)
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *preferenceModel,
		) error {
			_, err := c.DeletePreferences(ctx, strValue(state.UserID),
				model.Preferences{*state.preference()})

			return err
		},
		importParts: []string{"user_id", "category", "name"},
	}
}

// upsertPreference writes the preference and returns it as stored.
func upsertPreference(
	ctx context.Context, c *mmclient.Client, plan *preferenceModel,
) (*model.Preference, error) {
	pref := plan.preference()

	if _, err := c.UpdatePreferences(ctx, pref.UserId, model.Preferences{*pref}); err != nil {
		return nil, err
	}

	stored, _, err := c.GetPreferenceByCategoryAndName(ctx, pref.UserId, pref.Category, pref.Name)

	return stored, err
}

// preference renders the model as the API object.
func (m *preferenceModel) preference() *model.Preference {
	return &model.Preference{
		UserId:   strValue(m.UserID),
		Category: strValue(m.Category),
		Name:     strValue(m.Name),
		Value:    strValue(m.Value),
	}
}
