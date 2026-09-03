package provider

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// apiModel is a Terraform model that round-trips one Mattermost API object.
// Implementations are pointer receivers on the model struct.
type apiModel[A any] interface {
	// GetID returns the identifier currently held in the model. It is named
	// GetID rather than ID because the models carry an ID field.
	GetID() types.String
	// Apply copies an API object into the model, including its ID.
	Apply(obj *A)
}

// modelPtr constrains a pointer to a model that implements apiModel.
type modelPtr[T, A any] interface {
	*T
	apiModel[A]
}

// crud wires one Mattermost API object into the framework's resource
// lifecycle.
//
// T is the Terraform model struct and A the API object. The hooks carry the
// parts that differ per resource; everything else — state plumbing, drift
// detection, import — is shared.
type crud[T, A any, PT modelPtr[T, A]] struct {
	base

	// name is the resource type suffix, e.g. "team" for mattermost_team.
	name string
	// label names the object in diagnostics, e.g. "team".
	label string
	// schema is the resource schema.
	schema rschema.Schema

	// createFn creates the object from a plan.
	createFn func(
		ctx context.Context, c *mmclient.Client, plan PT, diags *diagnostics,
	) (*A, error)
	// readFn fetches the object by ID. It also receives the model held in
	// state, so a resource whose lookup needs a parent identifier — a channel
	// member's channel, a group syncable's group — can reach it.
	readFn func(context.Context, *mmclient.Client, string, PT) (*A, error)
	// updateFn applies a plan to an existing object. prior is the state being
	// replaced, so the hook can see what the practitioner changed. A nil
	// updateFn marks a resource whose every attribute requires replacement.
	updateFn func(
		ctx context.Context, c *mmclient.Client, id string, plan, prior PT, diags *diagnostics,
	) (*A, error)
	// deleteFn removes the object. It receives the model held in state so a
	// resource whose delete needs a parent identifier can reach it. A nil
	// deleteFn means the object cannot be removed through the API and is
	// simply dropped from state.
	deleteFn func(context.Context, *mmclient.Client, string, PT) error
	// importFn overrides the default passthrough import, for a resource whose
	// identity needs more than one value.
	importFn func(
		ctx context.Context,
		req resource.ImportStateRequest,
		resp *resource.ImportStateResponse,
	)
	// importParts names the attributes a composite import ID carries, in
	// order. It builds importFn when that is nil.
	importParts []string
	// noImport marks a resource that cannot be imported, because the API
	// offers no way to read it back by identity alone.
	noImport bool
}

// applyKeepingEmpty copies the API object into the model, then puts back every
// empty string the model held beforehand.
//
// Mattermost writes an unset string as "" rather than omitting it, so optString
// cannot tell an empty value from an absent one and reports both as null. On an
// Optional attribute Terraform will not accept that: a plan that set "" has to
// come back as "", or the apply fails with "provider produced inconsistent
// result". On a refresh it reads as drift that no apply ever settles.
func applyKeepingEmpty[T, A any, PT modelPtr[T, A]](model *T, obj *A) {
	before := *model
	PT(model).Apply(obj)
	keepEmptyStrings(model, &before)
}

// keepEmptyStrings restores each string field that held "" before and is null
// after.
func keepEmptyStrings[T any](after, before *T) {
	now := reflect.ValueOf(after).Elem()
	prior := reflect.ValueOf(before).Elem()
	empty := reflect.ValueOf(types.StringValue(""))

	for i := range now.NumField() {
		field := now.Field(i)
		if !field.CanSet() {
			continue
		}

		applied, ok := reflect.TypeAssert[types.String](field)
		if !ok || !applied.IsNull() {
			continue
		}

		planned, ok := reflect.TypeAssert[types.String](prior.Field(i))
		if !ok || planned.IsNull() || planned.IsUnknown() || planned.ValueString() != "" {
			continue
		}

		field.Set(empty)
	}
}

func (r *crud[T, A, PT]) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + r.name
}

func (r *crud[T, A, PT]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema
}

func (r *crud[T, A, PT]) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var model T
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)

	if resp.Diagnostics.HasError() {
		return
	}

	obj, err := r.createFn(ctx, r.client, PT(&model), &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create the Mattermost "+r.label,
			mmclient.Classify(err).Error())

		return
	}

	if resp.Diagnostics.HasError() {
		return
	}

	applyKeepingEmpty[T, A, PT](&model, obj)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *crud[T, A, PT]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model T
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := PT(&model).GetID().ValueString()

	obj, err := r.readFn(ctx, r.client, id, PT(&model))
	if err != nil {
		if mmclient.Gone(err) {
			// Deleted outside Terraform: drop it so the next plan recreates it.
			resp.State.RemoveResource(ctx)

			return
		}
		resp.Diagnostics.AddError("Unable to read the Mattermost "+r.label,
			mmclient.Classify(err).Error())

		return
	}

	if obj == nil {
		// The hook looked the object up in a collection and did not find it.
		resp.State.RemoveResource(ctx)

		return
	}

	applyKeepingEmpty[T, A, PT](&model, obj)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *crud[T, A, PT]) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var plan, state T
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if r.updateFn == nil {
		// Every attribute of this resource requires replacement, so the
		// framework should never route an update here.
		resp.Diagnostics.AddError("The Mattermost "+r.label+" cannot be updated",
			"This is a bug in the provider: the resource declared no update path, "+
				"but Terraform planned one rather than a replacement.")

		return
	}

	id := PT(&state).GetID().ValueString()

	obj, err := r.updateFn(ctx, r.client, id, PT(&plan), PT(&state), &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update the Mattermost "+r.label,
			mmclient.Classify(err).Error())

		return
	}

	if resp.Diagnostics.HasError() {
		return
	}

	applyKeepingEmpty[T, A, PT](&plan, obj)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *crud[T, A, PT]) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var model T
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if r.deleteFn == nil {
		// Nothing to do at the API; the framework removes it from state.
		return
	}

	err := r.deleteFn(ctx, r.client, PT(&model).GetID().ValueString(), PT(&model))
	switch {
	case err == nil:
	// An already-absent object is a successful delete.
	case mmclient.Gone(err):
	default:
		if unsupported, ok := errors.AsType[*unsupportedDeleteError](err); ok {
			resp.Diagnostics.AddWarning(
				"The Mattermost API cannot delete this "+r.label, unsupported.Error())

			return
		}
		resp.Diagnostics.AddError("Unable to delete the Mattermost "+r.label,
			mmclient.Classify(err).Error())
	}
}

func (r *crud[T, A, PT]) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	switch {
	case r.noImport:
		resp.Diagnostics.AddError("This resource cannot be imported", fmt.Sprintf(
			"The Mattermost API offers no way to read a %s back by its identity alone, "+
				"so mattermost_%s has no import path.", r.label, r.name))
	case r.importFn != nil:
		r.importFn(ctx, req, resp)
	case len(r.importParts) > 0:
		importCompositeID("mattermost_"+r.name, r.importParts)(ctx, req, resp)
	default:
		if strings.TrimSpace(req.ID) == "" {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf(
				"Import a %s by its 26-character ID, for example "+
					"`terraform import mattermost_%s.example %s`.",
				r.label, r.name, exampleID(0)))

			return
		}
		resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	}
}

// idAttribute is the computed identifier every resource carries.
func idAttribute(label string) rschema.StringAttribute {
	return rschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Identifier of the " + label + ".",
		PlanModifiers:       []planModifierString{useStateForUnknown()},
	}
}

// timestampAttributes are the created/updated pair most objects carry.
func timestampAttributes(label string) map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"create_at": rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "When the " + label + " was created (RFC 3339).",
		},
		"update_at": rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "When the " + label + " was last changed (RFC 3339).",
		},
	}
}

// withAttributes merges extra attributes into a base map, returning a new map.
func withAttributes(
	base map[string]rschema.Attribute,
	extra ...map[string]rschema.Attribute,
) map[string]rschema.Attribute {
	out := make(map[string]rschema.Attribute, len(base))
	maps.Copy(out, base)

	for _, m := range extra {
		maps.Copy(out, m)
	}

	return out
}

// importCompositeID builds an import handler for a resource whose identity
// needs more than one value, given as colon-separated parts written to the
// named attributes in order.
func importCompositeID(
	resourceType string,
	attrs []string,
) func(context.Context, resource.ImportStateRequest, *resource.ImportStateResponse) {
	return func(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
		parts := strings.Split(req.ID, ":")
		if len(parts) != len(attrs) {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf(
				"Import %s as %s, for example `terraform import %s.example %s`. Got %q.",
				resourceType, strings.Join(placeholders(attrs), ":"), resourceType,
				strings.Join(exampleParts(attrs), ":"), req.ID))

			return
		}

		for i, name := range attrs {
			if strings.TrimSpace(parts[i]) == "" {
				resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf(
					"The %s part of the import ID is empty.", name))

				return
			}
			resp.Diagnostics.Append(
				resp.State.SetAttribute(ctx, path.Root(name), parts[i])...)
		}
	}
}

// placeholders renders attribute names as <name> for an error message.
func placeholders(attrs []string) []string {
	out := make([]string, 0, len(attrs))
	for _, a := range attrs {
		out = append(out, "<"+a+">")
	}

	return out
}

// exampleParts renders stand-in identifiers for an import example.
func exampleParts(attrs []string) []string {
	out := make([]string, 0, len(attrs))
	for i := range attrs {
		out = append(out, exampleID(i))
	}

	return out
}

// exampleIDAlphabet spells the stand-in identifiers in import examples with
// the same character set Mattermost uses, so an example looks like the real
// thing rather than like a number.
const exampleIDAlphabet = "abcdefghijklmnopqrstuvwxyz1234567890"

// idLength is the number of characters in a Mattermost identifier.
const idLength = 26

// exampleID renders the nth distinct stand-in identifier.
func exampleID(n int) string {
	var b strings.Builder
	for i := range idLength {
		b.WriteByte(exampleIDAlphabet[(i+n*idLength/2)%len(exampleIDAlphabet)])
	}

	return b.String()
}

// deleteUnsupported builds a deleteFn for an object the API offers no way to
// remove. Terraform drops the resource from state either way; the warning
// makes sure the practitioner knows the record itself is still there.
func deleteUnsupported[T, A any, PT modelPtr[T, A]](
	label, where string,
) func(context.Context, *mmclient.Client, string, PT) error {
	return func(_ context.Context, _ *mmclient.Client, _ string, _ PT) error {
		return &unsupportedDeleteError{label: label, where: where}
	}
}

// unsupportedDeleteError reports that the API has no delete for an object.
type unsupportedDeleteError struct{ label, where string }

func (e *unsupportedDeleteError) Error() string {
	return fmt.Sprintf(
		"the Mattermost API provides no way to delete a %s: it has been removed from "+
			"Terraform state, but the record itself remains and must be removed %s",
		e.label, e.where)
}
