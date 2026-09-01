package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// testProvider builds the provider under test.
func testProvider() *mattermostProvider {
	return &mattermostProvider{version: "test"}
}

// TestProviderSchemaIsValid asks the framework to validate the provider
// schema, which catches malformed attributes that would otherwise only fail at
// plan time.
func TestProviderSchemaIsValid(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	resp := &provider.SchemaResponse{}
	testProvider().Schema(ctx, provider.SchemaRequest{}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("provider schema: %v", resp.Diagnostics)
	}

	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Errorf("provider schema is invalid: %v", diags)
	}
}

// TestProviderMetadata checks the provider names itself as Terraform expects.
func TestProviderMetadata(t *testing.T) {
	t.Parallel()

	resp := &provider.MetadataResponse{}
	testProvider().Metadata(context.Background(), provider.MetadataRequest{}, resp)

	if resp.TypeName != "mattermost" {
		t.Errorf("TypeName = %q, want %q", resp.TypeName, "mattermost")
	}
	if resp.Version != "test" {
		t.Errorf("Version = %q, want the version it was built with", resp.Version)
	}
}

// TestResourceSchemasAreValid validates every resource's schema, and checks
// that each declares a distinct type name, an identifier, and a description
// for every attribute.
func TestResourceSchemasAreValid(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	seen := map[string]bool{}

	for _, newResource := range providerResources() {
		r := newResource()

		metaResp := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)

		if metaResp.TypeName == "" {
			t.Errorf("%T: empty type name", r)

			continue
		}
		if seen[metaResp.TypeName] {
			t.Errorf("duplicate resource type name %q", metaResp.TypeName)
		}
		seen[metaResp.TypeName] = true

		schemaResp := &resource.SchemaResponse{}
		r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

		if schemaResp.Diagnostics.HasError() {
			t.Errorf("%s: schema: %v", metaResp.TypeName, schemaResp.Diagnostics)

			continue
		}
		if diags := schemaResp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s: invalid schema: %v", metaResp.TypeName, diags)
		}

		if schemaResp.Schema.MarkdownDescription == "" {
			t.Errorf("%s: the resource has no description", metaResp.TypeName)
		}

		idAttr, ok := schemaResp.Schema.Attributes["id"]
		if !ok {
			t.Errorf("%s: no id attribute", metaResp.TypeName)

			continue
		}
		if !idAttr.IsComputed() {
			t.Errorf("%s: id must be computed", metaResp.TypeName)
		}

		for name, attr := range schemaResp.Schema.Attributes {
			if attr.GetMarkdownDescription() == "" && attr.GetDescription() == "" {
				t.Errorf("%s.%s: the attribute has no description", metaResp.TypeName, name)
			}
		}
	}

	if len(seen) == 0 {
		t.Fatal("the provider registered no resources")
	}
	t.Logf("validated %d resources", len(seen))
}

// TestDataSourceSchemasAreValid validates every data source's schema.
func TestDataSourceSchemasAreValid(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	seen := map[string]bool{}

	for _, newDataSource := range providerDataSources() {
		d := newDataSource()

		metaResp := &datasource.MetadataResponse{}
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "mattermost"}, metaResp)

		if metaResp.TypeName == "" {
			t.Errorf("%T: empty type name", d)

			continue
		}
		if seen[metaResp.TypeName] {
			t.Errorf("duplicate data source type name %q", metaResp.TypeName)
		}
		seen[metaResp.TypeName] = true

		schemaResp := &datasource.SchemaResponse{}
		d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)

		if schemaResp.Diagnostics.HasError() {
			t.Errorf("%s: schema: %v", metaResp.TypeName, schemaResp.Diagnostics)

			continue
		}
		if diags := schemaResp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("%s: invalid schema: %v", metaResp.TypeName, diags)
		}

		if schemaResp.Schema.MarkdownDescription == "" {
			t.Errorf("%s: the data source has no description", metaResp.TypeName)
		}

		for name, attr := range schemaResp.Schema.Attributes {
			if attr.GetMarkdownDescription() == "" && attr.GetDescription() == "" {
				t.Errorf("%s.%s: the attribute has no description", metaResp.TypeName, name)
			}
		}
	}

	if len(seen) == 0 {
		t.Fatal("the provider registered no data sources")
	}
	t.Logf("validated %d data sources", len(seen))
}

// TestEveryResourceCanBeConfigured checks that each resource accepts the
// provider's client, and refuses anything else with a clear message rather
// than a panic.
func TestEveryResourceCanBeConfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, newResource := range providerResources() {
		r, ok := newResource().(resource.ResourceWithConfigure)
		if !ok {
			t.Errorf("%T does not implement Configure", newResource())

			continue
		}

		// No provider data at all happens during validation, and must be
		// tolerated silently.
		resp := &resource.ConfigureResponse{}
		r.Configure(ctx, resource.ConfigureRequest{}, resp)

		if resp.Diagnostics.HasError() {
			t.Errorf("%T: configuring with no provider data: %v", r, resp.Diagnostics)
		}

		// The wrong type is a bug in the provider, and must say so.
		resp = &resource.ConfigureResponse{}
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: "not a client"}, resp)

		if !resp.Diagnostics.HasError() {
			t.Errorf("%T: configuring with the wrong data should be an error", r)
		}
	}
}

// TestEveryDataSourceCanBeConfigured is TestEveryResourceCanBeConfigured for
// data sources.
func TestEveryDataSourceCanBeConfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, newDataSource := range providerDataSources() {
		d, ok := newDataSource().(datasource.DataSourceWithConfigure)
		if !ok {
			t.Errorf("%T does not implement Configure", newDataSource())

			continue
		}

		resp := &datasource.ConfigureResponse{}
		d.Configure(ctx, datasource.ConfigureRequest{}, resp)

		if resp.Diagnostics.HasError() {
			t.Errorf("%T: configuring with no provider data: %v", d, resp.Diagnostics)
		}

		resp = &datasource.ConfigureResponse{}
		d.Configure(ctx, datasource.ConfigureRequest{ProviderData: 42}, resp)

		if !resp.Diagnostics.HasError() {
			t.Errorf("%T: configuring with the wrong data should be an error", d)
		}
	}
}

// TestImportableResourcesDeclareImportState checks that a resource which can
// be imported says so through the framework's interface.
func TestImportableResourcesDeclareImportState(t *testing.T) {
	t.Parallel()

	for _, newResource := range providerResources() {
		if _, ok := newResource().(resource.ResourceWithImportState); !ok {
			t.Errorf("%T does not implement ImportState; every resource should, "+
				"even the ones that refuse, so the refusal carries a reason",
				newResource())
		}
	}
}
