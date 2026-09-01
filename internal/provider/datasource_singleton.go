package provider

import (
	"context"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

var _ datasource.DataSourceWithConfigure = (*singletonDataSource[any])(nil)

// singletonDataSource reads the one object of its kind on the server: the
// account the provider authenticates as, the system configuration, the
// licence. There is nothing to select, so the whole schema is computed.
type singletonDataSource[A any] struct {
	dataSourceBase

	// name is the data source type suffix, e.g. "me".
	name string
	// description introduces the data source in the documentation.
	description string
	// entity describes the object's attributes.
	entity entity[A]
	// getFn fetches the object.
	getFn func(context.Context, *mmclient.Client) (*A, error)
}

func (d *singletonDataSource[A]) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *singletonDataSource[A]) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	attrs := make(map[string]dschema.Attribute, len(d.entity.attrs)+1)
	maps.Copy(attrs, d.entity.attrs)
	attrs["id"] = dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Identifier of the " + d.entity.label + ".",
	}

	resp.Schema = dschema.Schema{
		MarkdownDescription: d.description,
		Attributes:          attrs,
	}
}

func (d *singletonDataSource[A]) Read(
	ctx context.Context,
	_ datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	obj, err := d.getFn(ctx, d.client)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the Mattermost "+d.entity.label,
			mmclient.Classify(err).Error())

		return
	}

	setObjectState(ctx, resp, d.entity, obj)
}
