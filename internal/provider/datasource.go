package provider

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// entity describes how one Mattermost object is presented to Terraform.
//
// A single entity powers both the singular and the plural data source for that
// object, so the two can never drift apart in the attributes they offer.
type entity[A any] struct {
	// label names the object in documentation and diagnostics.
	label string
	// attrs are the object's computed attributes, excluding "id".
	attrs map[string]dschema.Attribute
	// mapFn renders one API object as attribute values, excluding "id".
	mapFn func(*A) map[string]attr.Value
	// idFn renders the object's identifier.
	idFn func(*A) types.String
}

// types derives the attribute types from the schema, so that a descriptor
// cannot declare an attribute in one place and a mismatched type in another.
func (e entity[A]) attrTypes() map[string]attr.Type {
	out := make(map[string]attr.Type, len(e.attrs)+1)
	for name, a := range e.attrs {
		out[name] = a.GetType()
	}
	out["id"] = types.StringType

	return out
}

// objectType is the full object type of the entity, including "id".
func (e entity[A]) objectType() types.ObjectType {
	return types.ObjectType{AttrTypes: e.attrTypes()}
}

// object renders one API object as a Terraform object value.
func (e entity[A]) object(obj *A) types.Object {
	values := make(map[string]attr.Value, len(e.attrs)+1)
	maps.Copy(values, e.mapFn(obj))
	values["id"] = e.idFn(obj)

	return types.ObjectValueMust(e.objectType().AttrTypes, values)
}

// --- singular data sources -----------------------------------------------

var _ datasource.DataSourceWithConfigure = (*lookupDataSource[any])(nil)

// selector is one way of naming the object a singular data source should read.
//
// Mattermost lets most objects be looked up by more than one thing — a team by
// ID or by slug, a user by ID, username or email — and a data source that only
// took an ID would make a practitioner do the lookup themselves.
type selector[A any] struct {
	// attr is the attribute that carries the selector's value.
	attr string
	// description introduces the attribute in the documentation.
	description string
	// getFn fetches the object from the selector's value.
	getFn func(context.Context, *mmclient.Client, string) (*A, error)
}

// lookupDataSource reads one object, named by exactly one of its selectors.
type lookupDataSource[A any] struct {
	dataSourceBase

	// name is the data source type suffix, e.g. "team".
	name string
	// description introduces the data source in the documentation.
	description string
	// entity describes the object's attributes.
	entity entity[A]
	// selectors are the ways the object may be named. The first is the
	// primary one, and is what a plain ID lookup uses.
	selectors []selector[A]
	// context are extra required inputs every selector needs, such as the
	// team a channel slug is resolved within.
	context map[string]dschema.Attribute
	// contextFn reads those extra inputs before the selector runs.
	contextFn func(context.Context, *lookupRequest) error
}

// lookupRequest carries the context attributes a selector needs.
type lookupRequest struct {
	// config is the data source's configuration, for reading extra inputs.
	config func(ctx context.Context, name string, target any) error
	// values holds what contextFn read.
	values map[string]string
}

// Get reads a context attribute as a string.
func (r *lookupRequest) Get(ctx context.Context, name string) (string, error) {
	var value types.String
	if err := r.config(ctx, name, &value); err != nil {
		return "", err
	}

	return value.ValueString(), nil
}

func (d *lookupDataSource[A]) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *lookupDataSource[A]) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	attrs := make(map[string]dschema.Attribute, len(d.entity.attrs)+len(d.selectors)+1)
	maps.Copy(attrs, d.entity.attrs)
	maps.Copy(attrs, d.context)

	names := d.selectorNames()

	for _, sel := range d.selectors {
		if sel.attr == "id" {
			continue
		}
		attrs[sel.attr] = dschema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: sel.description + selectorNote(names),
		}
	}

	attrs["id"] = dschema.StringAttribute{
		Optional:            true,
		Computed:            true,
		MarkdownDescription: "Identifier of the " + d.entity.label + "." + selectorNote(names),
	}

	resp.Schema = dschema.Schema{
		MarkdownDescription: d.description,
		Attributes:          attrs,
	}
}

// selectorNames lists the attributes that may name the object.
func (d *lookupDataSource[A]) selectorNames() []string {
	out := make([]string, 0, len(d.selectors))
	for _, sel := range d.selectors {
		out = append(out, sel.attr)
	}
	sort.Strings(out)

	return out
}

// selectorNote states the one-of rule the selectors are subject to. A data
// source with a single way of naming its object has no rule to state.
const severalSelectors = 2

func selectorNote(names []string) string {
	if len(names) < severalSelectors {
		return ""
	}

	return " Set exactly one of `" + strings.Join(names, "`, `") + "`."
}

func (d *lookupDataSource[A]) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	lookup := &lookupRequest{
		config: func(ctx context.Context, name string, target any) error {
			diags := req.Config.GetAttribute(ctx, path.Root(name), target)
			if diags.HasError() {
				return fmt.Errorf("reading %s: %w", name, errDiagnostics)
			}

			return nil
		},
		values: map[string]string{},
	}

	if d.contextFn != nil {
		if err := d.contextFn(ctx, lookup); err != nil {
			resp.Diagnostics.AddError("Unable to read the data source configuration", err.Error())

			return
		}
	}

	chosen, value, ok := d.chooseSelector(ctx, req, resp)
	if !ok {
		return
	}

	obj, err := chosen.getFn(withLookup(ctx, lookup), d.client, value)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the Mattermost "+d.entity.label,
			mmclient.Classify(err).Error())

		return
	}
	if obj == nil {
		resp.Diagnostics.AddError("No such "+d.entity.label,
			fmt.Sprintf("No %s matches %s %q.", d.entity.label, chosen.attr, value))

		return
	}

	setObjectState(ctx, resp, d.entity, obj)
}

// chooseSelector resolves which selector the configuration set, insisting on
// exactly one.
func (d *lookupDataSource[A]) chooseSelector(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) (selector[A], string, bool) {
	var (
		chosen selector[A]
		value  string
		found  int
	)

	for _, sel := range d.selectors {
		var attrValue types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(sel.attr), &attrValue)...)

		if resp.Diagnostics.HasError() {
			return chosen, "", false
		}
		if attrValue.IsNull() || attrValue.IsUnknown() || attrValue.ValueString() == "" {
			continue
		}
		chosen, value, found = sel, attrValue.ValueString(), found+1
	}

	names := d.selectorNames()

	switch found {
	case 1:
		return chosen, value, true
	case 0:
		resp.Diagnostics.AddError("No "+d.entity.label+" named",
			"Set one of `"+strings.Join(names, "`, `")+"` to say which "+
				d.entity.label+" to read.")
	default:
		resp.Diagnostics.AddError("More than one "+d.entity.label+" named",
			"Set exactly one of `"+strings.Join(names, "`, `")+"`, not several.")
	}

	return chosen, "", false
}

// setObjectState writes an entity's attributes into a data source's state.
func setObjectState[A any](
	ctx context.Context,
	resp *datasource.ReadResponse,
	e entity[A],
	obj *A,
) {
	for name, value := range e.mapFn(obj) {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), e.idFn(obj))...)
}

// --- plural data sources -------------------------------------------------

var _ datasource.DataSourceWithConfigure = (*collectionDataSource[any])(nil)

// collectionDataSource reads every object of one kind.
type collectionDataSource[A any] struct {
	dataSourceBase

	// name is the data source type suffix, e.g. "teams".
	name string
	// description introduces the data source in the documentation.
	description string
	// itemsAttr is the attribute holding the collection, e.g. "teams".
	itemsAttr string
	// entity describes each element's attributes.
	entity entity[A]
	// listFn fetches every object, given the optional inputs.
	listFn func(context.Context, *mmclient.Client, map[string]string) ([]*A, error)
	// inputs are optional filters, such as the team a listing is scoped to.
	inputs map[string]dschema.Attribute
}

func (d *collectionDataSource[A]) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *collectionDataSource[A]) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	elemAttrs := make(map[string]dschema.Attribute, len(d.entity.attrs)+1)
	maps.Copy(elemAttrs, d.entity.attrs)
	elemAttrs["id"] = dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Identifier of the " + d.entity.label + ".",
	}

	attrs := map[string]dschema.Attribute{
		"id": dschema.StringAttribute{
			Computed: true,
			MarkdownDescription: "Placeholder identifier for the data source. Always `" +
				d.itemsAttr + "`.",
		},
		d.itemsAttr: dschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Every " + d.entity.label + " the server returned.",
			NestedObject:        dschema.NestedAttributeObject{Attributes: elemAttrs},
		},
	}

	maps.Copy(attrs, d.inputs)

	resp.Schema = dschema.Schema{
		MarkdownDescription: d.description,
		Attributes:          attrs,
	}
}

func (d *collectionDataSource[A]) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	inputs := map[string]string{}

	for name := range d.inputs {
		var value types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)

		if resp.Diagnostics.HasError() {
			return
		}
		inputs[name] = value.ValueString()
	}

	objects, err := d.listFn(ctx, d.client, inputs)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to list the Mattermost "+plural(d.entity.label),
			mmclient.Classify(err).Error())

		return
	}

	elems := make([]attr.Value, 0, len(objects))
	for _, obj := range objects {
		elems = append(elems, d.entity.object(obj))
	}

	list, diags := types.ListValue(d.entity.objectType(), elems)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	for name, value := range inputs {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name),
			types.StringValue(value))...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"),
		types.StringValue(d.itemsAttr))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(d.itemsAttr), list)...)
}

// plural renders an entity label as a plural, for a diagnostic.
func plural(label string) string {
	switch {
	case strings.HasSuffix(label, "s"), strings.HasSuffix(label, "x"),
		strings.HasSuffix(label, "ch"), strings.HasSuffix(label, "sh"):
		return label + "es"
	case strings.HasSuffix(label, "y"):
		return strings.TrimSuffix(label, "y") + "ies"
	default:
		return label + "s"
	}
}
