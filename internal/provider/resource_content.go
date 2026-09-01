package provider

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- posts ---------------------------------------------------------------

var (
	_ resource.Resource                = (*postResource)(nil)
	_ resource.ResourceWithConfigure   = (*postResource)(nil)
	_ resource.ResourceWithImportState = (*postResource)(nil)
)

type postResource = crud[postModel, model.Post, *postModel]

type postModel struct {
	ID        types.String `tfsdk:"id"`
	ChannelID types.String `tfsdk:"channel_id"`
	Message   types.String `tfsdk:"message"`
	RootID    types.String `tfsdk:"root_id"`
	IsPinned  types.Bool   `tfsdk:"is_pinned"`
	Props     types.String `tfsdk:"props"`
	FileIDs   types.List   `tfsdk:"file_ids"`
	Type      types.String `tfsdk:"type"`
	UserID    types.String `tfsdk:"user_id"`
	CreateAt  types.String `tfsdk:"create_at"`
	EditAt    types.String `tfsdk:"edit_at"`
}

// GetID reports the identifier held in state.
func (m *postModel) GetID() types.String { return m.ID }

// Apply copies an API post into the model.
func (m *postModel) Apply(p *model.Post) {
	m.ID = types.StringValue(p.Id)
	m.ChannelID = types.StringValue(p.ChannelId)
	m.Message = types.StringValue(p.Message)
	m.RootID = optString(p.RootId)
	m.IsPinned = types.BoolValue(p.IsPinned)
	m.FileIDs = applyStringList(m.FileIDs, p.FileIds)
	m.Type = optString(p.Type)
	m.UserID = optString(p.UserId)
	m.CreateAt = millisString(p.CreateAt)
	m.EditAt = millisString(p.EditAt)

	// Mattermost adds its own bookkeeping to a post's props — the username and
	// icon an integration posted under, the "from_webhook" marker — so only
	// what the configuration named is kept, on the same reasoning as the
	// settings maps elsewhere.
	m.Props = applyManagedJSON(m.Props, p.GetProps())
}

// NewPostResource returns the mattermost_post resource.
func NewPostResource() resource.Resource {
	return &postResource{
		name:  "post",
		label: "post",
		schema: schema.Schema{
			MarkdownDescription: "A message in a channel.\n\n" +
				"This is for the messages that belong in configuration — a pinned channel " +
				"description, a standing announcement, the first message in a new channel — not " +
				"for conversation. The post is made by the account the provider authenticates " +
				"as.\n\nThe post's `update_at` is not an attribute here: Mattermost advances it " +
				"when anyone reacts to the post or replies to it, so as resource state it would be " +
				"rewritten by other people's activity. `edit_at`, which only moves when the " +
				"message itself is changed, is reported instead.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("post"),
				"channel_id": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "ID of the channel to post in. A post cannot be moved " +
						"between channels in place, so changing this replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{idValidator("channel ID")},
				},
				"message": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "The message itself, in Mattermost's Markdown.",
				},
				"root_id": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "ID of the post this one replies to, making it part of that " +
						"thread. A reply cannot be moved to another thread, so changing this " +
						"replaces it.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{idValidator("post ID")},
				},
				"is_pinned": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Whether the post is pinned in its channel.",
				},
				"props": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Extra properties, as a JSON object. This is how message " +
						"attachments are set, under an `attachments` key.\n\nOnly the keys named " +
						"here are managed: Mattermost adds its own, and those are left alone.",
					Validators: []validatorString{isJSONObject()},
				},
				"file_ids": schema.ListAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "IDs of files to attach, which must already have been " +
						"uploaded.",
				},
				"type": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Kind of post. Empty for an ordinary message; Mattermost's " +
						"own system messages carry a type beginning `system_`.",
				},
				"user_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the account the post was made by.",
				},
				"edit_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the post was last edited (RFC 3339).",
				},
				"create_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the post was made (RFC 3339).",
				},
			}),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *postModel, d *diagnostics,
		) (*model.Post, error) {
			post := &model.Post{
				ChannelId: strValue(plan.ChannelID),
				Message:   strValue(plan.Message),
				RootId:    strValue(plan.RootID),
				FileIds:   toStringSlice(ctx, plan.FileIDs, d),
			}
			post.SetProps(jsonObject(plan.Props, "props", d))

			if d.HasError() {
				return nil, nil
			}

			created, _, err := c.CreatePost(ctx, post)
			if err != nil {
				return nil, err
			}

			return applyPostPinned(ctx, c, created, plan, nil)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *postModel,
		) (*model.Post, error) {
			post, _, err := c.GetPost(ctx, id, "")
			if err != nil {
				return nil, err
			}
			if post.DeleteAt != 0 {
				return nil, nil
			}

			return post, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, prior *postModel, d *diagnostics,
		) (*model.Post, error) {
			props := model.StringInterface(jsonObject(plan.Props, "props", d))
			fileIDs := model.StringArray(toStringSlice(ctx, plan.FileIDs, d))

			if d.HasError() {
				return nil, nil
			}

			post, _, err := c.PatchPost(ctx, id, &model.PostPatch{
				Message: model.NewPointer(strValue(plan.Message)),
				Props:   &props,
				FileIds: &fileIDs,
			})
			if err != nil {
				return nil, err
			}

			return applyPostPinned(ctx, c, post, plan, prior)
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *postModel) error {
			_, err := c.DeletePost(ctx, id)

			return err
		},
	}
}

// applyPostPinned pins or unpins a post, which has its own endpoints rather
// than being part of the create payload.
func applyPostPinned(
	ctx context.Context, c *mmclient.Client, post *model.Post, plan, prior *postModel,
) (*model.Post, error) {
	if plan.IsPinned.IsNull() || plan.IsPinned.IsUnknown() {
		return post, nil
	}

	want := plan.IsPinned.ValueBool()
	if want == post.IsPinned && (prior == nil || want == boolValue(prior.IsPinned)) {
		return post, nil
	}

	var err error
	if want {
		_, err = c.PinPost(ctx, post.Id)
	} else {
		_, err = c.UnpinPost(ctx, post.Id)
	}
	if err != nil {
		return nil, err
	}

	updated, _, err := c.GetPost(ctx, post.Id, "")

	return updated, err
}

// --- reactions -----------------------------------------------------------

var (
	_ resource.Resource                = (*reactionResource)(nil)
	_ resource.ResourceWithConfigure   = (*reactionResource)(nil)
	_ resource.ResourceWithImportState = (*reactionResource)(nil)
)

type reactionResource = crud[reactionModel, model.Reaction, *reactionModel]

type reactionModel struct {
	ID        types.String `tfsdk:"id"`
	PostID    types.String `tfsdk:"post_id"`
	UserID    types.String `tfsdk:"user_id"`
	EmojiName types.String `tfsdk:"emoji_name"`
	CreateAt  types.String `tfsdk:"create_at"`
}

// GetID reports the identifier held in state.
func (m *reactionModel) GetID() types.String { return m.ID }

// Apply copies an API reaction into the model.
func (m *reactionModel) Apply(r *model.Reaction) {
	m.ID = types.StringValue(r.PostId + ":" + r.UserId + ":" + r.EmojiName)
	m.PostID = types.StringValue(r.PostId)
	m.UserID = types.StringValue(r.UserId)
	m.EmojiName = types.StringValue(r.EmojiName)
	m.CreateAt = millisString(r.CreateAt)
}

// NewReactionResource returns the mattermost_reaction resource.
func NewReactionResource() resource.Resource {
	return &reactionResource{
		name:  "reaction",
		label: "reaction",
		schema: schema.Schema{
			MarkdownDescription: "An emoji reaction on a post.\n\nEvery attribute identifies the " +
				"reaction, so any change replaces it — which is what removing one reaction and " +
				"adding another amounts to anyway.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("reaction, as `<post_id>:<user_id>:<emoji_name>`"),
				"post_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the post being reacted to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("post ID")},
				},
				"user_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the user reacting.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("user ID")},
				},
				"emoji_name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Name of the emoji, without colons — `+1`, `tada`, or the " +
						"name of a `mattermost_emoji`.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("emoji_name")},
				},
				"create_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the reaction was added (RFC 3339).",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *reactionModel, _ *diagnostics,
		) (*model.Reaction, error) {
			reaction, _, err := c.SaveReaction(ctx, plan.reaction())

			return reaction, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, state *reactionModel,
		) (*model.Reaction, error) {
			// There is no endpoint for one reaction, so the post's reactions
			// are fetched and searched.
			reactions, _, err := c.GetReactions(ctx, strValue(state.PostID))
			if err != nil {
				return nil, err
			}

			want := state.reaction()

			idx := slices.IndexFunc(reactions, func(r *model.Reaction) bool {
				return r != nil && r.UserId == want.UserId && r.EmojiName == want.EmojiName
			})
			if idx < 0 {
				return nil, nil
			}

			return reactions[idx], nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, _ string, state *reactionModel) error {
			_, err := c.DeleteReaction(ctx, state.reaction())

			return err
		},
		importParts: []string{"post_id", "user_id", "emoji_name"},
	}
}

// reaction renders the model as the API object.
func (m *reactionModel) reaction() *model.Reaction {
	return &model.Reaction{
		PostId:    strValue(m.PostID),
		UserId:    strValue(m.UserID),
		EmojiName: strValue(m.EmojiName),
	}
}

// --- custom emoji --------------------------------------------------------

var (
	_ resource.Resource                = (*emojiResource)(nil)
	_ resource.ResourceWithConfigure   = (*emojiResource)(nil)
	_ resource.ResourceWithImportState = (*emojiResource)(nil)
)

type emojiResource = crud[emojiModel, model.Emoji, *emojiModel]

type emojiModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	ImageBase64 types.String `tfsdk:"image_base64"`
	Filename    types.String `tfsdk:"filename"`
	CreatorID   types.String `tfsdk:"creator_id"`
	CreateAt    types.String `tfsdk:"create_at"`
	UpdateAt    types.String `tfsdk:"update_at"`
}

// GetID reports the identifier held in state.
func (m *emojiModel) GetID() types.String { return m.ID }

// Apply copies an API emoji into the model.
func (m *emojiModel) Apply(e *model.Emoji) {
	m.ID = types.StringValue(e.Id)
	m.Name = types.StringValue(e.Name)
	m.CreatorID = optString(e.CreatorId)
	m.CreateAt = millisString(e.CreateAt)
	m.UpdateAt = millisString(e.UpdateAt)
	// The image is write-only: the API serves it from a separate endpoint and
	// never returns it as part of the emoji.
}

// NewEmojiResource returns the mattermost_emoji resource.
func NewEmojiResource() resource.Resource {
	return &emojiResource{
		name:  "emoji",
		label: "custom emoji",
		schema: schema.Schema{
			MarkdownDescription: "A custom emoji.\n\nRequires " +
				"`ServiceSettings.EnableCustomEmoji`. An emoji cannot be edited: every attribute " +
				"replaces it, which is what deleting and re-uploading amounts to.",
			Attributes: withAttributes(map[string]schema.Attribute{
				"id": idAttribute("emoji"),
				"name": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Name of the emoji, without colons. Must be unique on the " +
						"server and must not clash with a built-in emoji.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("name")},
				},
				"image_base64": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "The image, base64-encoded. A PNG, JPEG or GIF of at most " +
						"512 KB and 128 by 128 pixels.\n\nUse " +
						"`filebase64(\"${path.module}/emoji.png\")` rather than pasting one in. " +
						"Mattermost does not return the image with the emoji, so a change made " +
						"outside Terraform cannot be detected.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("image_base64")},
				},
				"filename": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Name to upload the image under. Only its extension " +
						"matters, and it defaults to `emoji.png`.",
					PlanModifiers: []planModifierString{requiresReplace()},
				},
				"creator_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who uploaded the emoji.",
				},
			}, timestampAttributes("emoji")),
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *emojiModel, d *diagnostics,
		) (*model.Emoji, error) {
			image, err := base64.StdEncoding.DecodeString(strValue(plan.ImageBase64))
			if err != nil {
				d.AddAttributeError(pathRoot("image_base64"), "Invalid base64 image",
					fmt.Sprintf("The image could not be decoded: %s", err))

				return nil, nil
			}

			filename := strValue(plan.Filename)
			if filename == "" {
				filename = "emoji.png"
			}

			// The endpoint refuses an emoji whose creator is not the caller,
			// and refuses one with no creator at all, so it has to be filled
			// in rather than left to the server.
			me, _, err := c.GetMe(ctx, "")
			if err != nil {
				return nil, err
			}

			emoji, _, err := c.CreateEmoji(ctx,
				&model.Emoji{Name: strValue(plan.Name), CreatorId: me.Id}, image, filename)

			return emoji, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *emojiModel,
		) (*model.Emoji, error) {
			emoji, _, err := c.GetEmoji(ctx, id)
			if err != nil {
				return nil, err
			}
			if emoji.DeleteAt != 0 {
				return nil, nil
			}

			return emoji, nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *emojiModel) error {
			_, err := c.DeleteEmoji(ctx, id)

			return err
		},
	}
}
