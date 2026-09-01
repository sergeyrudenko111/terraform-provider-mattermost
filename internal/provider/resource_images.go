package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// The three image resources below all have the same shape: a picture is
// uploaded, the API never gives it back, and removing the resource restores
// the default. What differs is where the picture goes, so they share
// everything but that.

// uploadedImage is the API object the image resources round-trip. There is
// nothing to read back, so it carries the digest of what was sent, which is
// what makes a changed file show up as a change.
type uploadedImage struct {
	// Owner identifies what the image belongs to: a team, a user, or the
	// server itself.
	Owner string
	// Digest is the SHA-256 of the bytes that were uploaded.
	Digest string
}

type imageModel struct {
	ID          types.String `tfsdk:"id"`
	OwnerID     types.String `tfsdk:"owner_id"`
	ImageBase64 types.String `tfsdk:"image_base64"`
	Digest      types.String `tfsdk:"digest"`
}

// GetID reports the identifier held in state.
func (m *imageModel) GetID() types.String { return m.ID }

// Apply copies an uploaded image into the model.
func (m *imageModel) Apply(img *uploadedImage) {
	m.ID = types.StringValue(img.Owner)
	m.Digest = types.StringValue(img.Digest)

	// The brand image belongs to the server rather than to any one object, so
	// its owner attribute is null — but it must be *known* null, since a
	// computed attribute left unknown after an apply is a provider bug.
	if img.Owner == brandImageOwner {
		m.OwnerID = types.StringNull()

		return
	}
	m.OwnerID = types.StringValue(img.Owner)
}

// brandImageOwner is the stand-in owner for the server's own brand image,
// which belongs to nothing in particular.
const brandImageOwner = "brand"

var (
	_ resource.Resource              = (*imageResource)(nil)
	_ resource.ResourceWithConfigure = (*imageResource)(nil)
)

type imageResource = crud[imageModel, uploadedImage, *imageModel]

// imageOps are the three things an image resource has to be able to do.
type imageOps struct {
	// upload sends the picture.
	upload func(context.Context, *mmclient.Client, string, []byte) error
	// remove restores the default picture. A nil remove means the API offers
	// no way back.
	remove func(context.Context, *mmclient.Client, string) error
}

// newImageResource builds one of the image resources.
func newImageResource(
	name, label, description string,
	ownerAttr *schema.StringAttribute,
	ops imageOps,
) resource.Resource {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Identifier of what the image belongs to.",
			PlanModifiers:       []planModifierString{useStateForUnknown()},
		},
		"image_base64": schema.StringAttribute{
			Required:  true,
			Sensitive: false,
			MarkdownDescription: "The image, base64-encoded. Use " +
				"`filebase64(\"${path.module}/image.png\")`.\n\nMattermost serves the picture " +
				"from its own endpoint and never returns it with anything else, so the provider " +
				"cannot compare against what is on the server. It records a digest of what it " +
				"uploaded, and re-uploads when the configured bytes change.",
			Validators: []validatorString{notEmpty("image_base64")},
		},
		"digest": schema.StringAttribute{
			Computed: true,
			MarkdownDescription: "SHA-256 of the bytes that were uploaded, which is how a changed " +
				"image is noticed.",
		},
	}

	if ownerAttr != nil {
		attrs["owner_id"] = *ownerAttr
	} else {
		// The brand image belongs to the server, so there is nothing to name;
		// the attribute stays in the schema so the model matches, and reads
		// null.
		attrs["owner_id"] = schema.StringAttribute{
			Computed: true,
			MarkdownDescription: "Unused for this resource: the image belongs to the server " +
				"rather than to any one object.",
		}
	}

	return &imageResource{
		name:   name,
		label:  label,
		schema: schema.Schema{MarkdownDescription: description, Attributes: attrs},
		createFn: func(
			ctx context.Context, c *mmclient.Client, plan *imageModel, d *diagnostics,
		) (*uploadedImage, error) {
			return uploadImage(ctx, c, plan, ops, d)
		},
		readFn: func(
			ctx context.Context, c *mmclient.Client, id string, state *imageModel,
		) (*uploadedImage, error) {
			// There is nothing to read: the API does not return the picture
			// alongside anything, and fetching it would say nothing about
			// whether it is still the one that was uploaded. State is kept as
			// it is, and a changed configuration is what triggers a re-upload.
			return &uploadedImage{Owner: id, Digest: strValue(state.Digest)}, nil
		},
		updateFn: func(
			ctx context.Context, c *mmclient.Client, _ string, plan, _ *imageModel, d *diagnostics,
		) (*uploadedImage, error) {
			return uploadImage(ctx, c, plan, ops, d)
		},
		deleteFn: func(ctx context.Context, c *mmclient.Client, id string, _ *imageModel) error {
			if ops.remove == nil {
				return &unsupportedDeleteError{
					label: label,
					where: "in the system console",
				}
			}

			return ops.remove(ctx, c, id)
		},
		noImport: true,
	}
}

// uploadImage sends the configured picture and records its digest.
func uploadImage(
	ctx context.Context, c *mmclient.Client, plan *imageModel, ops imageOps, diags *diagnostics,
) (*uploadedImage, error) {
	image, ok := decodeBase64(plan.ImageBase64, "image_base64", diags)
	if !ok {
		return nil, nil
	}

	owner := strValue(plan.OwnerID)
	if owner == "" {
		owner = brandImageOwner
	}

	if err := ops.upload(ctx, c, owner, image); err != nil {
		return nil, err
	}

	digest := sha256.Sum256(image)

	return &uploadedImage{Owner: owner, Digest: hex.EncodeToString(digest[:])}, nil
}

// NewTeamIconResource returns the mattermost_team_icon resource.
func NewTeamIconResource() resource.Resource {
	return newImageResource("team_icon", "team icon",
		"The icon shown beside a team's name.\n\nDestroying the resource puts the default icon "+
			"back.",
		&schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "ID of the team the icon belongs to.",
			PlanModifiers:       []planModifierString{requiresReplace()},
			Validators:          []validatorString{idValidator("team ID")},
		},
		imageOps{
			upload: func(ctx context.Context, c *mmclient.Client, owner string, image []byte) error {
				_, err := c.SetTeamIcon(ctx, owner, image)

				return err
			},
			remove: func(ctx context.Context, c *mmclient.Client, owner string) error {
				_, err := c.RemoveTeamIcon(ctx, owner)

				return err
			},
		})
}

// NewProfileImageResource returns the mattermost_user_profile_image resource.
func NewProfileImageResource() resource.Resource {
	return newImageResource("user_profile_image", "profile picture",
		"The profile picture of one account.\n\nMost useful for a bot, which has no way to set "+
			"its own. Destroying the resource puts the default picture back.",
		&schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "ID of the user or bot whose picture this is.",
			PlanModifiers:       []planModifierString{requiresReplace()},
			Validators:          []validatorString{idValidator("user ID")},
		},
		imageOps{
			upload: func(ctx context.Context, c *mmclient.Client, owner string, image []byte) error {
				_, err := c.SetProfileImage(ctx, owner, image)

				return err
			},
			remove: func(ctx context.Context, c *mmclient.Client, owner string) error {
				_, err := c.SetDefaultProfileImage(ctx, owner)

				return err
			},
		})
}

// NewBrandImageResource returns the mattermost_brand_image resource.
func NewBrandImageResource() resource.Resource {
	return newImageResource("brand_image", "brand image",
		"The custom brand image shown on the sign-in page.\n\nRequires "+
			"`TeamSettings.EnableCustomBrand`. Destroying the resource removes the image.",
		nil,
		imageOps{
			upload: func(ctx context.Context, c *mmclient.Client, _ string, image []byte) error {
				_, err := c.UploadBrandImage(ctx, image)

				return err
			},
			remove: func(ctx context.Context, c *mmclient.Client, _ string) error {
				_, err := c.DeleteBrandImage(ctx)

				return err
			},
		})
}
