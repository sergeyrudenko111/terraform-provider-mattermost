package provider

import (
	"context"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// bigFloat is the arbitrary-precision number tftypes decodes into.
type bigFloat = big.Float

// driver runs a resource through the framework's own lifecycle against a
// stand-in server, so that a code path needing a licence the test machine does
// not have is still executed.
//
// It goes through the public Create/Read/Update/Delete methods rather than
// reaching for the hooks behind them, so what is exercised is what Terraform
// would actually call.
type driver struct {
	// t is the test the driver reports against.
	t *testing.T
	// resource is the resource under test, already configured.
	resource resource.Resource
	// schema is its schema.
	schema rschema.Schema
}

// newDriver prepares a resource to be driven against a stand-in server.
func newDriver(t *testing.T, newResource func() resource.Resource, client *mmclient.Client) *driver {
	t.Helper()

	ctx := context.Background()
	r := newResource()

	configurable, ok := r.(resource.ResourceWithConfigure)
	if !ok {
		t.Fatalf("%T does not implement Configure", r)
	}

	configureResp := &resource.ConfigureResponse{}
	configurable.Configure(ctx,
		resource.ConfigureRequest{ProviderData: client}, configureResp)

	if configureResp.Diagnostics.HasError() {
		t.Fatalf("configuring the resource: %v", configureResp.Diagnostics)
	}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("reading the schema: %v", schemaResp.Diagnostics)
	}

	return &driver{t: t, resource: r, schema: schemaResp.Schema}
}

// value builds a Terraform value of the resource's type from a plain map.
//
// Attributes the map does not mention become null, which is what an
// unconfigured optional attribute is.
func (d *driver) value(attrs map[string]any) tftypes.Value {
	d.t.Helper()

	ctx := context.Background()
	objectType := d.schema.Type().TerraformType(ctx)

	object, ok := objectType.(tftypes.Object)
	if !ok {
		d.t.Fatalf("the resource's type is %T, want an object", objectType)
	}

	full := make(map[string]any, len(object.AttributeTypes))
	for name := range object.AttributeTypes {
		full[name] = nil
	}
	for name, v := range attrs {
		if _, known := object.AttributeTypes[name]; !known {
			d.t.Fatalf("the resource has no attribute %q", name)
		}
		full[name] = v
	}

	encoded, err := json.Marshal(full)
	if err != nil {
		d.t.Fatalf("encoding the attributes: %v", err)
	}

	// ValueFromJSON is marked for internal use, but the framework offers no
	// other way to build a value of a schema's shape from plain data, which is
	// what a test driving a resource needs.
	//
	//nolint:staticcheck // no public equivalent exists
	value, err := tftypes.ValueFromJSON(encoded, objectType)
	if err != nil {
		d.t.Fatalf("building a %s from %s: %v", objectType, encoded, err)
	}

	return value
}

// state wraps a value as Terraform state.
func (d *driver) state(value tftypes.Value) tfsdk.State {
	return tfsdk.State{Schema: d.schema, Raw: value}
}

// plan wraps a value as a Terraform plan.
func (d *driver) plan(value tftypes.Value) tfsdk.Plan {
	return tfsdk.Plan{Schema: d.schema, Raw: value}
}

// create runs Create and returns the resulting state and diagnostics.
func (d *driver) create(attrs map[string]any) (tfsdk.State, diag.Diagnostics) {
	d.t.Helper()

	value := d.value(attrs)

	resp := &resource.CreateResponse{State: d.state(value)}
	d.resource.Create(context.Background(),
		resource.CreateRequest{Plan: d.plan(value)}, resp)

	return resp.State, resp.Diagnostics
}

// read runs Read against the given state.
func (d *driver) read(state tfsdk.State) (tfsdk.State, diag.Diagnostics) {
	d.t.Helper()

	resp := &resource.ReadResponse{State: state}
	d.resource.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	return resp.State, resp.Diagnostics
}

// update runs Update with a new plan against existing state.
func (d *driver) update(state tfsdk.State, attrs map[string]any) (tfsdk.State, diag.Diagnostics) {
	d.t.Helper()

	plan := d.value(attrs)

	resp := &resource.UpdateResponse{State: d.state(plan)}
	d.resource.Update(context.Background(), resource.UpdateRequest{
		Plan: d.plan(plan), State: state,
	}, resp)

	return resp.State, resp.Diagnostics
}

// destroy runs Delete against the given state.
func (d *driver) destroy(state tfsdk.State) diag.Diagnostics {
	d.t.Helper()

	resp := &resource.DeleteResponse{State: state}
	d.resource.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)

	return resp.Diagnostics
}

// attr reads one attribute out of a state as a plain Go value.
func (d *driver) attr(state tfsdk.State, name string) any {
	d.t.Helper()

	if state.Raw.IsNull() {
		return nil
	}

	var object map[string]tftypes.Value
	if err := state.Raw.As(&object); err != nil {
		d.t.Fatalf("reading the state: %v", err)
	}

	value, ok := object[name]
	if !ok {
		d.t.Fatalf("the state has no attribute %q", name)
	}

	if value.IsNull() {
		return nil
	}

	switch {
	case value.Type().Is(tftypes.String):
		var out string
		if err := value.As(&out); err != nil {
			d.t.Fatalf("reading %s: %v", name, err)
		}

		return out
	case value.Type().Is(tftypes.Bool):
		var out bool
		if err := value.As(&out); err != nil {
			d.t.Fatalf("reading %s: %v", name, err)
		}

		return out
	case value.Type().Is(tftypes.Number):
		var out *bigFloat
		if err := value.As(&out); err != nil {
			d.t.Fatalf("reading %s: %v", name, err)
		}

		got, _ := out.Int64()

		return got
	default:
		return value.String()
	}
}

// requireNoError fails the test when diagnostics carry an error.
func requireNoError(t *testing.T, what string, diags diag.Diagnostics) {
	t.Helper()

	if diags.HasError() {
		t.Fatalf("%s: %v", what, diags)
	}
}

// requireError fails the test when diagnostics carry no error.
func requireError(t *testing.T, what string, diags diag.Diagnostics) {
	t.Helper()

	if !diags.HasError() {
		t.Fatalf("%s: want an error", what)
	}
}
