package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- the licence ---------------------------------------------------------

var (
	_ resource.Resource              = (*licenseResource)(nil)
	_ resource.ResourceWithConfigure = (*licenseResource)(nil)
)

// serverLicense is the API object the licence resource round-trips. The
// endpoint that installs a licence returns nothing, and the one that reads it
// back answers with a flat map of strings, so this carries that map.
type serverLicense struct {
	// Features is the licence as the client licence endpoint reports it.
	Features map[string]string
}

type licenseResource = crud[licenseModel, serverLicense, *licenseModel]

type licenseModel struct {
	ID           types.String `tfsdk:"id"`
	LicenseFile  types.String `tfsdk:"license_file_base64"`
	SkuName      types.String `tfsdk:"sku_name"`
	SkuShortName types.String `tfsdk:"sku_short_name"`
	Company      types.String `tfsdk:"company"`
	Users        types.Int64  `tfsdk:"users"`
	IssuedAt     types.String `tfsdk:"issued_at"`
	StartsAt     types.String `tfsdk:"starts_at"`
	ExpiresAt    types.String `tfsdk:"expires_at"`
	Features     types.Map    `tfsdk:"features"`
}

// GetID reports the identifier held in state.
func (m *licenseModel) GetID() types.String { return m.ID }

// Apply copies the installed licence into the model.
func (m *licenseModel) Apply(l *serverLicense) {
	m.ID = optString(l.Features["Id"])
	m.SkuName = optString(l.Features["SkuName"])
	m.SkuShortName = optString(l.Features["SkuShortName"])
	m.Company = optString(l.Features["Company"])
	m.Users = parseInt64Attr(l.Features["Users"])
	m.IssuedAt = millisString(parseMillis(l.Features["IssuedAt"]))
	m.StartsAt = millisString(parseMillis(l.Features["StartsAt"]))
	m.ExpiresAt = millisString(parseMillis(l.Features["ExpiresAt"]))
	m.Features = stringMap(l.Features)
}

// NewLicenseResource returns the mattermost_license resource.
func NewLicenseResource() resource.Resource {
	return &licenseResource{
		name:  "license",
		label: "licence",
		schema: schema.Schema{
			MarkdownDescription: "The server's enterprise licence.\n\n" +
				"Destroying the resource removes the licence, which returns the server to the " +
				"free feature set — every licensed feature stops working at once. Removing a " +
				"licence from a running server is not a quiet operation, so plan it.",
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Identifier the licence carries.",
				},
				"license_file_base64": schema.StringAttribute{
					Required:  true,
					Sensitive: true,
					MarkdownDescription: "The licence file, base64-encoded. Use " +
						"`filebase64(\"${path.module}/mattermost.mattermost-license\")`.\n\n" +
						"Mattermost never returns the file, so a licence replaced outside " +
						"Terraform is detected through the identifier and expiry rather than " +
						"through the file itself. Changing the file replaces the resource.",
					PlanModifiers: []planModifierString{requiresReplace()},
					Validators:    []validatorString{notEmpty("license_file_base64")},
				},
				"sku_name":       computedLicenseAttr("Name of the licensed product."),
				"sku_short_name": computedLicenseAttr("Short name of the licensed product."),
				"company":        computedLicenseAttr("Company the licence was issued to."),
				"issued_at":      computedLicenseAttr("When the licence was issued (RFC 3339)."),
				"starts_at":      computedLicenseAttr("When the licence takes effect (RFC 3339)."),
				"expires_at":     computedLicenseAttr("When the licence expires (RFC 3339)."),
				"users": schema.Int64Attribute{
					Computed:            true,
					MarkdownDescription: "How many users the licence covers.",
				},
				"features": schema.MapAttribute{
					Computed:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Every field the client licence endpoint reports, including " +
						"one entry per licensed feature. This is what the acceptance suite and the " +
						"`mattermost_license` data source read to decide whether a feature is " +
						"available.",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *licenseModel, d *diagnostics,
		) (*serverLicense, error) {
			file, ok := decodeBase64(plan.LicenseFile, "license_file_base64", d)
			if !ok {
				return nil, nil
			}

			if _, err := c.UploadLicenseFile(ctx, file); err != nil {
				return nil, err
			}

			return readLicense(ctx, c)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, _ *licenseModel,
		) (*serverLicense, error) {
			license, err := readLicense(ctx, c)
			if err != nil {
				return nil, err
			}
			// An unlicensed server answers with a map saying so, rather than
			// with an error; to Terraform that is the licence being gone.
			if license.Features["IsLicensed"] != "true" {
				return nil, nil
			}

			return license, nil
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, _ string, _ *licenseModel) error {
			_, err := c.RemoveLicenseFile(ctx)

			return err
		},
		noImport: true,
	}
}

// computedLicenseAttr is one of the read-only fields a licence carries.
func computedLicenseAttr(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

// readLicense fetches the installed licence.
func readLicense(ctx context.Context, c *mmclient.Client) (*serverLicense, error) {
	features, _, err := c.GetOldClientLicense(ctx, "")
	if err != nil {
		return nil, err
	}

	return &serverLicense{Features: features}, nil
}

// --- terms of service ----------------------------------------------------

var (
	_ resource.Resource              = (*termsOfServiceResource)(nil)
	_ resource.ResourceWithConfigure = (*termsOfServiceResource)(nil)
)

type termsOfServiceResource = crud[
	termsOfServiceModel, model.TermsOfService, *termsOfServiceModel]

type termsOfServiceModel struct {
	ID       types.String `tfsdk:"id"`
	Text     types.String `tfsdk:"text"`
	UserID   types.String `tfsdk:"user_id"`
	CreateAt types.String `tfsdk:"create_at"`
}

// GetID reports the identifier held in state.
func (m *termsOfServiceModel) GetID() types.String { return m.ID }

// Apply copies the API terms of service into the model.
func (m *termsOfServiceModel) Apply(t *model.TermsOfService) {
	m.ID = types.StringValue(t.Id)
	m.Text = types.StringValue(t.Text)
	m.UserID = optString(t.UserId)
	m.CreateAt = millisString(t.CreateAt)
}

// NewTermsOfServiceResource returns the mattermost_terms_of_service resource.
func NewTermsOfServiceResource() resource.Resource {
	return &termsOfServiceResource{
		name:  "terms_of_service",
		label: "terms of service",
		schema: schema.Schema{
			MarkdownDescription: "The custom terms of service people must accept before using the " +
				"server.\n\nRequires a licence with custom terms of service, and " +
				"`SupportSettings.CustomTermsOfServiceEnabled`. Each change publishes a new " +
				"version, which everyone is asked to accept again.\n\n" +
				"There is no way to withdraw terms of service through the API. Destroying the " +
				"resource removes it from Terraform state and leaves the published text in place; " +
				"turn `SupportSettings.CustomTermsOfServiceEnabled` off with `mattermost_config` " +
				"to stop asking people to accept it.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("published terms of service"),
				"text": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "The text people are asked to accept, in Mattermost's " +
						"Markdown.",
					Validators: []validatorString{notEmpty("text")},
				},
				"user_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "ID of the user who published this version.",
				},
				"create_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When this version was published (RFC 3339).",
				},
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *termsOfServiceModel, _ *diagnostics,
		) (*model.TermsOfService, error) {
			me, _, err := c.GetMe(ctx, "")
			if err != nil {
				return nil, err
			}

			terms, _, err := c.CreateTermsOfService(ctx, strValue(plan.Text), me.Id)

			return terms, err
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, _ string, _ *termsOfServiceModel,
		) (*model.TermsOfService, error) {
			terms, _, err := c.GetTermsOfService(ctx, "")

			return terms, err
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string,
			plan, _ *termsOfServiceModel, _ *diagnostics,
		) (*model.TermsOfService, error) {
			me, _, err := c.GetMe(ctx, "")
			if err != nil {
				return nil, err
			}

			terms, _, err := c.CreateTermsOfService(ctx, strValue(plan.Text), me.Id)

			return terms, err
		},
		deleteFn: deleteUnsupported[termsOfServiceModel, model.TermsOfService](
			"terms of service",
			"by turning SupportSettings.CustomTermsOfServiceEnabled off"),
		noImport: true,
	}
}

// --- channel moderation --------------------------------------------------

var (
	_ resource.Resource                = (*channelModerationResource)(nil)
	_ resource.ResourceWithConfigure   = (*channelModerationResource)(nil)
	_ resource.ResourceWithImportState = (*channelModerationResource)(nil)
)

// channelModerations is the whole set of moderation settings for one channel,
// which is what the endpoints work in.
type channelModerations struct {
	// ChannelID is the channel the settings belong to.
	ChannelID string
	// Settings is what the server reports for it.
	Settings []*model.ChannelModeration
}

type channelModerationResource = crud[
	channelModerationModel, channelModerations, *channelModerationModel]

type channelModerationModel struct {
	ID                      types.String `tfsdk:"id"`
	ChannelID               types.String `tfsdk:"channel_id"`
	CreatePost              types.Bool   `tfsdk:"create_post"`
	CreateReactions         types.Bool   `tfsdk:"create_reactions"`
	ManageMembers           types.Bool   `tfsdk:"manage_members"`
	ManageBookmarks         types.Bool   `tfsdk:"manage_bookmarks"`
	UseChannelMentions      types.Bool   `tfsdk:"use_channel_mentions"`
	GuestCreatePost         types.Bool   `tfsdk:"guest_create_post"`
	GuestCreateReactions    types.Bool   `tfsdk:"guest_create_reactions"`
	GuestUseChannelMentions types.Bool   `tfsdk:"guest_use_channel_mentions"`
}

// GetID reports the identifier held in state.
func (m *channelModerationModel) GetID() types.String { return m.ID }

// Apply copies a channel's moderation settings into the model.
func (m *channelModerationModel) Apply(mods *channelModerations) {
	m.ID = types.StringValue(mods.ChannelID)
	m.ChannelID = types.StringValue(mods.ChannelID)

	for _, moderation := range mods.Settings {
		if moderation == nil || moderation.Roles == nil {
			continue
		}

		members := moderatedValue(moderation.Roles.Members)
		guests := moderatedValue(moderation.Roles.Guests)

		switch moderation.Name {
		case model.PermissionCreatePost.Id:
			m.CreatePost, m.GuestCreatePost = members, guests
		case "create_reactions":
			m.CreateReactions, m.GuestCreateReactions = members, guests
		case "manage_members":
			m.ManageMembers = members
		case "manage_bookmarks":
			m.ManageBookmarks = members
		case "use_channel_mentions":
			m.UseChannelMentions, m.GuestUseChannelMentions = members, guests
		}
	}
}

// moderatedValue renders one moderated role, treating a setting the channel
// does not offer as unset rather than as false.
func moderatedValue(role *model.ChannelModeratedRole) types.Bool {
	if role == nil || !role.Enabled {
		return types.BoolNull()
	}

	return types.BoolValue(role.Value)
}

// moderationAttribute is one of the permissions a channel can moderate.
func moderationAttribute(who, what string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		MarkdownDescription: "Whether " + who + " may " + what + " in the channel.",
	}
}

// NewChannelModerationResource returns the mattermost_channel_moderation
// resource.
func NewChannelModerationResource() resource.Resource {
	return &channelModerationResource{
		name:  "channel_moderation",
		label: "channel moderation",
		schema: schema.Schema{
			MarkdownDescription: "What members and guests are allowed to do in one channel.\n\n" +
				"These settings can only take permissions away, never grant them: a permission " +
				"the channel's scheme does not give in the first place stays off, and the " +
				"attribute for it reads null rather than false.\n\n" +
				"Destroying the resource turns every moderated permission back on, which is the " +
				"unmoderated state a channel starts in.\n\n" +
				"Requires a licence with channel moderation.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("channel whose moderation this is"),
				"channel_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the channel.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("channel ID")},
				},
				"create_post":            moderationAttribute("members", "post messages"),
				"create_reactions":       moderationAttribute("members", "react to messages"),
				"manage_members":         moderationAttribute("members", "add and remove people"),
				"manage_bookmarks":       moderationAttribute("members", "manage the bookmarks"),
				"use_channel_mentions":   moderationAttribute("members", "use @channel and @here"),
				"guest_create_post":      moderationAttribute("guests", "post messages"),
				"guest_create_reactions": moderationAttribute("guests", "react to messages"),
				"guest_use_channel_mentions": moderationAttribute("guests",
					"use @channel and @here"),
			},
		},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *channelModerationModel, _ *diagnostics,
		) (*channelModerations, error) {
			return patchModerations(ctx, c, strValue(plan.ChannelID), plan.patch())
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *channelModerationModel,
		) (*channelModerations, error) {
			settings, _, err := c.GetChannelModerations(ctx, id, "")
			if err != nil {
				return nil, err
			}

			return &channelModerations{ChannelID: id, Settings: settings}, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string,
			plan, _ *channelModerationModel, _ *diagnostics,
		) (*channelModerations, error) {
			return patchModerations(ctx, c, id, plan.patch())
		},
		deleteFn: func(
			ctx context.Context, c *mmclient.Client, id string, _ *channelModerationModel,
		) error {
			// Unmoderated is every permission on, which is what a channel has
			// before anyone moderates it.
			_, err := patchModerations(ctx, c, id, allModerationsOn())

			return err
		},
	}
}

// patchModerations applies a set of moderation changes and returns the result.
func patchModerations(
	ctx context.Context, c *mmclient.Client, channelID string, patch []*model.ChannelModerationPatch,
) (*channelModerations, error) {
	if len(patch) == 0 {
		settings, _, err := c.GetChannelModerations(ctx, channelID, "")
		if err != nil {
			return nil, err
		}

		return &channelModerations{ChannelID: channelID, Settings: settings}, nil
	}

	settings, _, err := c.PatchChannelModerations(ctx, channelID, patch)
	if err != nil {
		return nil, err
	}

	return &channelModerations{ChannelID: channelID, Settings: settings}, nil
}

// moderatedPermissions names the permissions a channel can moderate, in the
// order the system console shows them.
//
//nolint:gochecknoglobals // an immutable lookup table
var moderatedPermissions = []string{
	"create_post", "create_reactions", "manage_members", "manage_bookmarks",
	"use_channel_mentions",
}

// patch renders the plan as the API's moderation patch, naming only the
// permissions the configuration actually set.
func (m *channelModerationModel) patch() []*model.ChannelModerationPatch {
	byName := map[string]*model.ChannelModeratedRolesPatch{
		"create_post": {
			Members: boolPtr(m.CreatePost), Guests: boolPtr(m.GuestCreatePost),
		},
		"create_reactions": {
			Members: boolPtr(m.CreateReactions), Guests: boolPtr(m.GuestCreateReactions),
		},
		"manage_members": {
			Members: boolPtr(m.ManageMembers),
		},
		"manage_bookmarks": {
			Members: boolPtr(m.ManageBookmarks),
		},
		"use_channel_mentions": {
			Members: boolPtr(m.UseChannelMentions), Guests: boolPtr(m.GuestUseChannelMentions),
		},
	}

	var patch []*model.ChannelModerationPatch

	for _, name := range moderatedPermissions {
		roles := byName[name]
		if roles.Members == nil && roles.Guests == nil {
			continue
		}
		patch = append(patch, &model.ChannelModerationPatch{
			Name: model.NewPointer(name), Roles: roles,
		})
	}

	return patch
}

// membersOnlyModeration reports whether a moderated permission has no guest
// half. Guests have no say over a channel's membership or its bookmarks, so
// the server reports a null guest role for those two and rejects a patch that
// names one.
func membersOnlyModeration(name string) bool {
	return name == "manage_members" || name == "manage_bookmarks"
}

// allModerationsOn builds the patch that lifts every moderation.
func allModerationsOn() []*model.ChannelModerationPatch {
	patch := make([]*model.ChannelModerationPatch, 0, len(moderatedPermissions))

	for _, name := range moderatedPermissions {
		roles := &model.ChannelModeratedRolesPatch{Members: model.NewPointer(true)}
		if !membersOnlyModeration(name) {
			roles.Guests = model.NewPointer(true)
		}
		patch = append(patch, &model.ChannelModerationPatch{
			Name: model.NewPointer(name), Roles: roles,
		})
	}

	return patch
}

// --- plugins -------------------------------------------------------------

var (
	_ resource.Resource                = (*pluginResource)(nil)
	_ resource.ResourceWithConfigure   = (*pluginResource)(nil)
	_ resource.ResourceWithImportState = (*pluginResource)(nil)
)

// installedPlugin is a plugin as the resource sees it: its manifest, and
// whether the server has it switched on.
type installedPlugin struct {
	// Manifest describes the plugin.
	Manifest model.Manifest
	// Enabled reports whether the server is running it.
	Enabled bool
}

type pluginResource = crud[pluginModel, installedPlugin, *pluginModel]

type pluginModel struct {
	ID               types.String `tfsdk:"id"`
	BundleURL        types.String `tfsdk:"bundle_url"`
	BundleBase64     types.String `tfsdk:"bundle_base64"`
	Force            types.Bool   `tfsdk:"force"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	Name             types.String `tfsdk:"name"`
	Description      types.String `tfsdk:"description"`
	Version          types.String `tfsdk:"version"`
	MinServerVersion types.String `tfsdk:"min_server_version"`
}

// GetID reports the identifier held in state.
func (m *pluginModel) GetID() types.String { return m.ID }

// Apply copies an installed plugin into the model.
func (m *pluginModel) Apply(p *installedPlugin) {
	m.ID = types.StringValue(p.Manifest.Id)
	m.Name = optString(p.Manifest.Name)
	m.Description = optString(p.Manifest.Description)
	m.Version = optString(p.Manifest.Version)
	m.MinServerVersion = optString(p.Manifest.MinServerVersion)
	m.Enabled = types.BoolValue(p.Enabled)
}

// NewPluginResource returns the mattermost_plugin resource.
func NewPluginResource() resource.Resource {
	return &pluginResource{
		name:  "plugin",
		label: "plugin",
		schema: schema.Schema{
			MarkdownDescription: "A plugin installed on the server, from a URL or from a bundle " +
				"you hold.\n\nRequires `PluginSettings.Enable`, and " +
				"`PluginSettings.EnableUploads` for a bundle. Configure a plugin's own settings " +
				"through `mattermost_config`, under `PluginSettings.Plugins`.",
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Identifier the plugin declares in its manifest, for " +
						"example `com.mattermost.apps`.",
					PlanModifiers: []planModifierString{useStateForUnknown()},
				},
				"bundle_url": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Address of the plugin's `.tar.gz` bundle, which the server " +
						"downloads. Set exactly one of `bundle_url` and `bundle_base64`.",
					PlanModifiers: []planModifierString{requiresReplace()},
				},
				"bundle_base64": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "The plugin's `.tar.gz` bundle, base64-encoded. Use " +
						"`filebase64(\"${path.module}/plugin.tar.gz\")`. Set exactly one of " +
						"`bundle_url` and `bundle_base64`.",
					PlanModifiers: []planModifierString{requiresReplace()},
				},
				"force": schema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Whether to replace a plugin of the same identifier that " +
						"is already installed. Without it, installing over an existing plugin fails.",
				},
				"enabled": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					MarkdownDescription: "Whether the server is running the plugin.",
				},
				"name": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Name of the plugin, from its manifest.",
				},
				"description": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "What the plugin does, from its manifest.",
				},
				"version": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Version of the plugin, from its manifest.",
				},
				"min_server_version": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Earliest Mattermost version the plugin supports, from its " +
						"manifest.",
				},
			},
		},
		createFn: installPlugin,
		readFn:   readPlugin,
		updateFn: func(
			ctx context.Context, c *mmclient.Client, id string, plan, _ *pluginModel, _ *diagnostics,
		) (*installedPlugin, error) {
			// Everything but the enabled flag requires replacement.
			return setPluginEnabled(ctx, c, id, boolValue(plan.Enabled))
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *pluginModel) error {
			_, err := c.RemovePlugin(ctx, id)

			return err
		},
	}
}

// installPlugin installs a plugin from whichever source the plan named.
func installPlugin(
	ctx context.Context, c *mmclient.Client, plan *pluginModel, d *diagnostics,
) (*installedPlugin, error) {
	url, bundle := strValue(plan.BundleURL), strValue(plan.BundleBase64)

	var (
		manifest *model.Manifest
		err      error
	)

	switch {
	case url != "" && bundle != "":
		d.AddError("Two plugin sources",
			"Set exactly one of `bundle_url` and `bundle_base64`, not both.")

		return nil, nil
	case url != "":
		manifest, _, err = c.InstallPluginFromURL(ctx, url, boolValue(plan.Force))
	case bundle != "":
		decoded, ok := decodeBase64(plan.BundleBase64, "bundle_base64", d)
		if !ok {
			return nil, nil
		}
		if boolValue(plan.Force) {
			manifest, _, err = c.UploadPluginForced(ctx, bytes.NewReader(decoded))
		} else {
			manifest, _, err = c.UploadPlugin(ctx, bytes.NewReader(decoded))
		}
	default:
		d.AddError("No plugin source",
			"Set one of `bundle_url` and `bundle_base64` to say where the plugin comes from.")

		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	// A freshly installed plugin is not running until it is enabled, and the
	// default is to enable it: an installed plugin that does nothing is rarely
	// what anyone means.
	enabled := true
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		enabled = plan.Enabled.ValueBool()
	}

	return setPluginEnabled(ctx, c, manifest.Id, enabled)
}

// readPlugin finds a plugin among those the server has installed.
func readPlugin(
	ctx context.Context, c *mmclient.Client, id string, _ *pluginModel,
) (*installedPlugin, error) {
	plugins, _, err := c.GetPlugins(ctx)
	if err != nil {
		return nil, err
	}

	if found, ok := findPlugin(plugins, id); ok {
		return found, nil
	}

	return nil, nil
}

// findPlugin looks an identifier up in a plugins response.
func findPlugin(plugins *model.PluginsResponse, id string) (*installedPlugin, bool) {
	if plugins == nil {
		return nil, false
	}

	if idx := slices.IndexFunc(plugins.Active, func(p *model.PluginInfo) bool {
		return p != nil && p.Id == id
	}); idx >= 0 {
		return &installedPlugin{Manifest: plugins.Active[idx].Manifest, Enabled: true}, true
	}

	if idx := slices.IndexFunc(plugins.Inactive, func(p *model.PluginInfo) bool {
		return p != nil && p.Id == id
	}); idx >= 0 {
		return &installedPlugin{Manifest: plugins.Inactive[idx].Manifest, Enabled: false}, true
	}

	return nil, false
}

// setPluginEnabled switches a plugin on or off and returns it afterwards.
func setPluginEnabled(
	ctx context.Context, c *mmclient.Client, id string, enabled bool,
) (*installedPlugin, error) {
	var err error
	if enabled {
		_, err = c.EnablePlugin(ctx, id)
	} else {
		_, err = c.DisablePlugin(ctx, id)
	}
	if err != nil {
		return nil, err
	}

	return readPlugin(ctx, c, id, nil)
}

// --- shared helpers ------------------------------------------------------

// decodeBase64 reads a base64 attribute, reporting a bad value against the
// attribute it came from.
func decodeBase64(v types.String, attrName string, diags *diagnostics) ([]byte, bool) {
	decoded, err := base64.StdEncoding.DecodeString(strValue(v))
	if err != nil {
		diags.AddAttributeError(pathRoot(attrName), "Invalid base64 value",
			fmt.Sprintf("The value of %s could not be decoded: %s", attrName, err))

		return nil, false
	}

	return decoded, true
}

// parseInt64Attr reads a numeric string the API reports as text.
func parseInt64Attr(s string) types.Int64 {
	if s == "" {
		return types.Int64Null()
	}

	parsed, err := parseInt64(s)
	if err != nil {
		return types.Int64Null()
	}

	return types.Int64Value(parsed)
}

// parseMillis reads a millisecond timestamp the API reports as text.
func parseMillis(s string) int64 {
	parsed, err := parseInt64(s)
	if err != nil {
		return 0
	}

	return parsed
}

// sortedKeys returns a map's keys in order, for a stable diagnostic.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)

	return out
}
