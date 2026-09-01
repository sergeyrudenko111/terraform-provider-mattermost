package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// dataDriver runs a data source's Read against a stand-in server, the same way
// driver does for a resource.
type dataDriver struct {
	// t is the test the driver reports against.
	t *testing.T
	// dataSource is the data source under test, already configured.
	dataSource datasource.DataSource
	// raw is the Terraform type of its schema.
	raw tftypes.Type
	// config carries the schema, for building a configuration against it.
	config tfsdk.Config
}

// newDataDriver prepares a data source to be read against a stand-in server.
func newDataDriver(
	t *testing.T, newDataSource func() datasource.DataSource, client *mmclient.Client,
) *dataDriver {
	t.Helper()

	ctx := context.Background()
	d := newDataSource()

	configurable, ok := d.(datasource.DataSourceWithConfigure)
	if !ok {
		t.Fatalf("%T does not implement Configure", d)
	}

	configureResp := &datasource.ConfigureResponse{}
	configurable.Configure(ctx,
		datasource.ConfigureRequest{ProviderData: client}, configureResp)

	if configureResp.Diagnostics.HasError() {
		t.Fatalf("configuring the data source: %v", configureResp.Diagnostics)
	}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)

	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("reading the schema: %v", schemaResp.Diagnostics)
	}

	return &dataDriver{
		t:          t,
		dataSource: d,
		raw:        schemaResp.Schema.Type().TerraformType(ctx),
		config:     tfsdk.Config{Schema: schemaResp.Schema},
	}
}

// read runs the data source with the given inputs.
func (d *dataDriver) read(inputs map[string]any) (tfsdk.State, diag.Diagnostics) {
	d.t.Helper()

	object, ok := d.raw.(tftypes.Object)
	if !ok {
		d.t.Fatalf("the data source's type is %T, want an object", d.raw)
	}

	full := make(map[string]any, len(object.AttributeTypes))
	for name := range object.AttributeTypes {
		full[name] = nil
	}
	for name, v := range inputs {
		if _, known := object.AttributeTypes[name]; !known {
			d.t.Fatalf("the data source has no attribute %q", name)
		}
		full[name] = v
	}

	encoded, err := json.Marshal(full)
	if err != nil {
		d.t.Fatalf("encoding the inputs: %v", err)
	}

	//nolint:staticcheck // no public equivalent exists; see the driver above
	value, err := tftypes.ValueFromJSON(encoded, d.raw)
	if err != nil {
		d.t.Fatalf("building the configuration: %v", err)
	}

	config := d.config
	config.Raw = value

	resp := &datasource.ReadResponse{
		State: tfsdk.State{Schema: config.Schema, Raw: value},
	}
	d.dataSource.Read(context.Background(),
		datasource.ReadRequest{Config: config}, resp)

	return resp.State, resp.Diagnostics
}

// attr reads one attribute out of a data source's state.
func (d *dataDriver) attr(state tfsdk.State, name string) any {
	d.t.Helper()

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

	if value.Type().Is(tftypes.String) {
		var out string
		if err := value.As(&out); err != nil {
			d.t.Fatalf("reading %s: %v", name, err)
		}

		return out
	}

	return value.String()
}

// listLength counts the elements of a collection attribute.
func (d *dataDriver) listLength(state tfsdk.State, name string) int {
	d.t.Helper()

	var object map[string]tftypes.Value
	if err := state.Raw.As(&object); err != nil {
		d.t.Fatalf("reading the state: %v", err)
	}

	var elements []tftypes.Value
	if err := object[name].As(&elements); err != nil {
		d.t.Fatalf("reading %s: %v", name, err)
	}

	return len(elements)
}

// --- singular lookups ----------------------------------------------------

func TestDriveTeamDataSourceBySelector(t *testing.T) {
	t.Parallel()

	team := map[string]any{
		"id": "team00000000000000000000aa", "name": "acme", "display_name": "Acme",
		"type": "O", "create_at": 1, "update_at": 1, "delete_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams/team00000000000000000000aa": {body: team},
		"GET /teams/name/acme":                  {body: team},
	})

	d := newDataDriver(t, NewTeamDataSource, mock.client(t))

	byID, diags := d.read(map[string]any{"id": "team00000000000000000000aa"})
	requireNoError(t, "reading a team by identifier", diags)

	if got := d.attr(byID, "name"); got != "acme" {
		t.Errorf("name = %v, want acme", got)
	}

	byName, diags := d.read(map[string]any{"name": "acme"})
	requireNoError(t, "reading a team by name", diags)

	if got := d.attr(byName, "id"); got != "team00000000000000000000aa" {
		t.Errorf("id = %v, want the same team the identifier found", got)
	}
}

func TestDriveLookupInsistsOnExactlyOneSelector(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDataDriver(t, NewTeamDataSource, mock.client(t))

	_, diags := d.read(map[string]any{})
	requireError(t, "reading a team with nothing to select it", diags)

	if !strings.Contains(diags.Errors()[0].Detail(), "name") {
		t.Errorf("the error should list the selectors: %v", diags)
	}

	_, diags = d.read(map[string]any{"id": "team00000000000000000000aa", "name": "acme"})
	requireError(t, "reading a team with two selectors", diags)

	if !strings.Contains(diags.Errors()[0].Detail(), "not several") {
		t.Errorf("the error should say to pick one: %v", diags)
	}
}

func TestDriveChannelDataSourceNeedsATeamForANameLookup(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{})
	d := newDataDriver(t, NewChannelDataSource, mock.client(t))

	// A channel slug is only unique within its team, so a name lookup without
	// one cannot be resolved and must say so rather than guessing.
	_, diags := d.read(map[string]any{"name": "town-square"})
	requireError(t, "reading a channel by name with no team", diags)

	if !strings.Contains(diags.Errors()[0].Detail(), "team_id") {
		t.Errorf("the error should name the missing input: %v", diags)
	}
}

func TestDriveChannelDataSourceByNameWithinATeam(t *testing.T) {
	t.Parallel()

	channel := map[string]any{
		"id": "chan00000000000000000000aa", "team_id": "team00000000000000000000aa",
		"name": "town-square", "display_name": "Town Square", "type": "O",
		"create_at": 1, "update_at": 1,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams/team00000000000000000000aa/channels/name/town-square": {body: channel},
	})

	d := newDataDriver(t, NewChannelDataSource, mock.client(t))

	state, diags := d.read(map[string]any{
		"name": "town-square", "team_id": "team00000000000000000000aa",
	})
	requireNoError(t, "reading a channel by name within a team", diags)

	if got := d.attr(state, "id"); got != "chan00000000000000000000aa" {
		t.Errorf("id = %v, want the channel found in the team", got)
	}
}

func TestDriveUserDataSourceBySelector(t *testing.T) {
	t.Parallel()

	user := map[string]any{
		"id": "user00000000000000000000aa", "username": "acc",
		"email": "acc@example.com", "roles": "system_user",
		"create_at": 1, "update_at": 1, "delete_at": 0,
	}

	mock := newMockServer(t, map[string]mockRoute{
		"GET /users/user00000000000000000000aa": {body: user},
		"GET /users/username/acc":               {body: user},
		"GET /users/email/acc@example.com":      {body: user},
	})

	d := newDataDriver(t, NewUserDataSource, mock.client(t))

	for name, inputs := range map[string]map[string]any{
		"by identifier": {"id": "user00000000000000000000aa"},
		"by username":   {"username": "acc"},
		"by email":      {"email": "acc@example.com"},
	} {
		state, diags := d.read(inputs)
		requireNoError(t, "reading a user "+name, diags)

		if got := d.attr(state, "id"); got != "user00000000000000000000aa" {
			t.Errorf("%s: id = %v, want the same account", name, got)
		}
	}
}

func TestDriveLookupReportsAFailure(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams/team00000000000000000000aa": notFoundRoute(),
	})

	d := newDataDriver(t, NewTeamDataSource, mock.client(t))

	_, diags := d.read(map[string]any{"id": "team00000000000000000000aa"})
	requireError(t, "reading a team that does not exist", diags)
}

// --- collections ---------------------------------------------------------

func TestDriveTeamsDataSource(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams": {body: []any{
			map[string]any{"id": "team00000000000000000000aa", "name": "a", "display_name": "A", "type": "O"},
			map[string]any{"id": "team00000000000000000000bb", "name": "b", "display_name": "B", "type": "I"},
		}},
	})

	d := newDataDriver(t, NewTeamsDataSource, mock.client(t))

	state, diags := d.read(map[string]any{})
	requireNoError(t, "listing the teams", diags)

	if got := d.listLength(state, "teams"); got != 2 {
		t.Errorf("teams = %d, want 2", got)
	}
	if got := d.attr(state, "id"); got != "teams" {
		t.Errorf("id = %v, want the collection's placeholder", got)
	}
}

func TestDriveCollectionScopesToItsInput(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /teams/team00000000000000000000aa/channels": {body: []any{
			map[string]any{"id": "chan00000000000000000000aa", "name": "c", "display_name": "C", "type": "O"},
		}},
	})

	d := newDataDriver(t, NewChannelsDataSource, mock.client(t))

	state, diags := d.read(map[string]any{"team_id": "team00000000000000000000aa"})
	requireNoError(t, "listing a team's channels", diags)

	if got := d.listLength(state, "channels"); got != 1 {
		t.Errorf("channels = %d, want 1", got)
	}
	// The whole-server listing must not have been used.
	if mock.asked("GET /channels") {
		t.Error("a scoped listing should not fall back to the whole server")
	}
}

func TestDriveCollectionReportsAFailure(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /roles": licenceRoute(),
	})

	d := newDataDriver(t, NewRolesDataSource, mock.client(t))

	_, diags := d.read(map[string]any{})
	requireError(t, "listing roles the server refuses", diags)
}

// --- singletons ----------------------------------------------------------

func TestDriveServerDataSource(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /system/ping": {body: map[string]any{
			"status": "OK", "ActiveSearchBackend": "database",
		}},
	})

	d := newDataDriver(t, NewServerDataSource, mock.client(t))

	state, diags := d.read(map[string]any{})
	requireNoError(t, "reading the server", diags)

	if got := d.attr(state, "status"); got != "OK" {
		t.Errorf("status = %v, want OK", got)
	}
	if got := d.attr(state, "search_backend"); got != "database" {
		t.Errorf("search_backend = %v, want database", got)
	}
}

func TestDriveLicenseDataSourceOnAnUnlicensedServer(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /license/client": {body: map[string]any{"IsLicensed": "false"}},
	})

	d := newDataDriver(t, NewLicenseDataSource, mock.client(t))

	state, diags := d.read(map[string]any{})
	requireNoError(t, "reading the licence of an unlicensed server", diags)

	// An unlicensed server still reads cleanly, so a configuration can ask
	// whether a feature is available without failing first.
	if got := d.attr(state, "id"); got != "unlicensed" {
		t.Errorf("id = %v, want the unlicensed stand-in", got)
	}
	if got := d.attr(state, "sku_name"); got != nil {
		t.Errorf("sku_name = %v, want null with no licence", got)
	}
}

func TestDriveConfigDataSource(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /config": {body: map[string]any{
			"TeamSettings": map[string]any{"SiteName": "Acme"},
		}},
	})

	d := newDataDriver(t, NewConfigDataSource, mock.client(t))

	state, diags := d.read(map[string]any{})
	requireNoError(t, "reading the configuration", diags)

	settings, ok := d.attr(state, "settings").(string)
	if !ok || !strings.Contains(settings, "TeamSettings") {
		t.Errorf("settings = %v, want the configuration as JSON", d.attr(state, "settings"))
	}
}

func TestDriveSingletonReportsAFailure(t *testing.T) {
	t.Parallel()

	mock := newMockServer(t, map[string]mockRoute{
		"GET /users/me": notFoundRoute(),
	})

	d := newDataDriver(t, NewMeDataSource, mock.client(t))

	_, diags := d.read(map[string]any{})
	requireError(t, "reading an account the server will not give", diags)
}
