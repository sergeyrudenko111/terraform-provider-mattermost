package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// providerConfig builds a provider configuration from a map, leaving out
// whatever the map does not mention.
func providerConfig(t *testing.T, attrs map[string]any) tfsdk.Config {
	t.Helper()

	ctx := context.Background()

	resp := &provider.SchemaResponse{}
	testProvider().Schema(ctx, provider.SchemaRequest{}, resp)

	object, ok := resp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatal("the provider schema is not an object")
	}

	values := make(map[string]tftypes.Value, len(object.AttributeTypes))

	for name, attrType := range object.AttributeTypes {
		value, present := attrs[name]
		if !present {
			values[name] = tftypes.NewValue(attrType, nil)

			continue
		}
		values[name] = tftypes.NewValue(attrType, value)
	}

	return tfsdk.Config{
		Schema: resp.Schema,
		Raw:    tftypes.NewValue(object, values),
	}
}

// configureProvider runs Configure with the given configuration.
func configureProvider(t *testing.T, attrs map[string]any) *provider.ConfigureResponse {
	t.Helper()

	resp := &provider.ConfigureResponse{}
	testProvider().Configure(context.Background(),
		provider.ConfigureRequest{Config: providerConfig(t, attrs)}, resp)

	return resp
}

func TestConfigureFromTheProviderBlock(t *testing.T) {
	// No t.Parallel: the environment is process state.
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")

	resp := configureProvider(t, map[string]any{
		"url": "https://mattermost.example.com", "token": "a-token",
	})

	if resp.Diagnostics.HasError() {
		t.Fatalf("configuring the provider: %v", resp.Diagnostics)
	}

	client, ok := resp.ResourceData.(*mmclient.Client)
	if !ok {
		t.Fatalf("ResourceData = %T, want a client", resp.ResourceData)
	}
	if got := client.ServerURL(); got != "https://mattermost.example.com" {
		t.Errorf("ServerURL = %q, want the configured address", got)
	}
	if resp.DataSourceData == nil {
		t.Error("data sources should get the client too")
	}
}

func TestConfigureFromTheEnvironment(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "https://from-env.example.com")
	t.Setenv("MATTERMOST_TOKEN", "env-token")

	resp := configureProvider(t, map[string]any{})

	if resp.Diagnostics.HasError() {
		t.Fatalf("configuring from the environment: %v", resp.Diagnostics)
	}

	client, ok := resp.ResourceData.(*mmclient.Client)
	if !ok {
		t.Fatalf("ResourceData = %T, want a client", resp.ResourceData)
	}
	if got := client.ServerURL(); got != "https://from-env.example.com" {
		t.Errorf("ServerURL = %q, want the address from the environment", got)
	}
}

func TestConfigurationWinsOverTheEnvironment(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "https://from-env.example.com")
	t.Setenv("MATTERMOST_TOKEN", "env-token")

	resp := configureProvider(t, map[string]any{
		"url": "https://from-config.example.com", "token": "config-token",
	})

	if resp.Diagnostics.HasError() {
		t.Fatalf("configuring the provider: %v", resp.Diagnostics)
	}

	client, ok := resp.ResourceData.(*mmclient.Client)
	if !ok {
		t.Fatalf("ResourceData = %T, want a client", resp.ResourceData)
	}
	if got := client.ServerURL(); got != "https://from-config.example.com" {
		t.Errorf("ServerURL = %q, want the configured address to win", got)
	}
}

func TestConfigureReportsAMissingURL(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")

	resp := configureProvider(t, map[string]any{"token": "a-token"})

	if !resp.Diagnostics.HasError() {
		t.Fatal("configuring without a URL should be an error")
	}
	if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "MATTERMOST_URL") {
		t.Errorf("the error should name the environment variable: %v", resp.Diagnostics)
	}
}

func TestConfigureReportsMissingCredentials(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")
	t.Setenv("MATTERMOST_USERNAME", "")
	t.Setenv("MATTERMOST_PASSWORD", "")

	resp := configureProvider(t, map[string]any{"url": "https://mattermost.example.com"})

	if !resp.Diagnostics.HasError() {
		t.Fatal("configuring without credentials should be an error")
	}

	detail := resp.Diagnostics.Errors()[0].Detail()
	for _, want := range []string{"token", "username", "password"} {
		if !strings.Contains(detail, want) {
			t.Errorf("the error should mention %q: %v", want, resp.Diagnostics)
		}
	}
}

func TestConfigureRejectsAnUnknownValue(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")

	ctx := context.Background()

	resp := &provider.SchemaResponse{}
	testProvider().Schema(ctx, provider.SchemaRequest{}, resp)

	object, ok := resp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatal("the provider schema is not an object")
	}

	values := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, attrType := range object.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	// A value that is only known after apply cannot configure the provider,
	// because the provider is configured before anything is applied.
	values["url"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

	configureResp := &provider.ConfigureResponse{}
	testProvider().Configure(ctx, provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: resp.Schema, Raw: tftypes.NewValue(object, values)},
	}, configureResp)

	if !configureResp.Diagnostics.HasError() {
		t.Fatal("an unknown URL should be an error")
	}
	if !strings.Contains(configureResp.Diagnostics.Errors()[0].Summary(), "not known at plan time") {
		t.Errorf("the error should explain why: %v", configureResp.Diagnostics)
	}
}

func TestConfigureRejectsABadURL(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")

	resp := configureProvider(t, map[string]any{
		"url": "ftp://example.com", "token": "a-token",
	})

	if !resp.Diagnostics.HasError() {
		t.Fatal("a URL with the wrong scheme should be an error")
	}
}

func TestConfigureAppliesTheOptionalSettings(t *testing.T) {
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")

	resp := configureProvider(t, map[string]any{
		"url": "https://mattermost.example.com", "token": "a-token",
		"user_agent": "custom", "max_retries": int64(2),
		"timeout_seconds": int64(5),
		"insecure":        true,
	})

	if resp.Diagnostics.HasError() {
		t.Fatalf("configuring with every option: %v", resp.Diagnostics)
	}
	if resp.ResourceData == nil {
		t.Error("a configured provider should hand a client to its resources")
	}
}

func TestProviderResourcesAndDataSourcesAreRegistered(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p := testProvider()

	if len(p.Resources(ctx)) == 0 {
		t.Error("the provider offers no resources")
	}
	if len(p.DataSources(ctx)) == 0 {
		t.Error("the provider offers no data sources")
	}
}

// --- importing -----------------------------------------------------------

// importResource runs ImportState against a resource.
func importResource(
	t *testing.T, newResource func() resource.Resource, id string,
) *resource.ImportStateResponse {
	t.Helper()

	ctx := context.Background()
	r, ok := newResource().(resource.ResourceWithImportState)

	if !ok {
		t.Fatalf("%T cannot be imported", newResource())
	}

	schemaResp := &resource.SchemaResponse{}
	newResource().Schema(ctx, resource.SchemaRequest{}, schemaResp)

	resp := &resource.ImportStateResponse{
		State: emptyState(t, schemaResp.Schema),
	}
	r.ImportState(ctx, resource.ImportStateRequest{ID: id}, resp)

	return resp
}

// emptyState builds a null state of a resource's shape.
func emptyState(t *testing.T, schema rschema.Schema) tfsdk.State {
	t.Helper()

	ctx := context.Background()

	object, ok := schema.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatal("the resource schema is not an object")
	}

	values := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, attrType := range object.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}

	return tfsdk.State{Schema: schema, Raw: tftypes.NewValue(object, values)}
}

func TestImportByIdentifier(t *testing.T) {
	t.Parallel()

	resp := importResource(t, NewTeamResource, "team00000000000000000000aa")
	if resp.Diagnostics.HasError() {
		t.Fatalf("importing a team: %v", resp.Diagnostics)
	}

	// An empty identifier addresses nothing, and must be refused with an
	// example rather than producing an empty resource.
	resp = importResource(t, NewTeamResource, "   ")
	if !resp.Diagnostics.HasError() {
		t.Error("importing with a blank identifier should be refused")
	}
	if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "terraform import") {
		t.Errorf("the error should show how it is done: %v", resp.Diagnostics)
	}
}

func TestImportByCompositeIdentifier(t *testing.T) {
	t.Parallel()

	resp := importResource(t, NewTeamMemberResource,
		"team00000000000000000000aa:user00000000000000000000aa")
	if resp.Diagnostics.HasError() {
		t.Fatalf("importing a membership: %v", resp.Diagnostics)
	}

	resp = importResource(t, NewTeamMemberResource, "team00000000000000000000aa")
	if !resp.Diagnostics.HasError() {
		t.Error("importing a membership with one part should be refused")
	}
}

func TestImportIsRefusedWhereItCannotWork(t *testing.T) {
	t.Parallel()

	// The configuration has no identity to import by: what to manage is the
	// configuration's own question.
	resp := importResource(t, NewConfigResource, "config")

	if !resp.Diagnostics.HasError() {
		t.Fatal("importing the configuration should be refused")
	}
	if !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "no import path") {
		t.Errorf("the refusal should explain itself: %v", resp.Diagnostics)
	}
}
