// Package provider implements the Terraform provider for Mattermost.
package provider

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// Ensure the provider satisfies the framework interfaces.
var _ provider.Provider = (*mattermostProvider)(nil)

// mattermostProvider is the Terraform provider implementation.
type mattermostProvider struct {
	// version is stamped at build time and reported to Terraform.
	version string
}

// New returns a provider factory for the given version string.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &mattermostProvider{version: version}
	}
}

// providerModel maps the provider configuration block.
type providerModel struct {
	URL        types.String `tfsdk:"url"`
	Token      types.String `tfsdk:"token"`
	Username   types.String `tfsdk:"username"`
	Password   types.String `tfsdk:"password"`
	MFAToken   types.String `tfsdk:"mfa_token"`
	Insecure   types.Bool   `tfsdk:"insecure"`
	UserAgent  types.String `tfsdk:"user_agent"`
	MaxRetries types.Int64  `tfsdk:"max_retries"`
	Timeout    types.Int64  `tfsdk:"timeout_seconds"`
}

func (p *mattermostProvider) Metadata(
	_ context.Context,
	_ provider.MetadataRequest,
	resp *provider.MetadataResponse,
) {
	resp.TypeName = "mattermost"
	resp.Version = p.version
}

func (p *mattermostProvider) Schema(
	_ context.Context,
	_ provider.SchemaRequest,
	resp *provider.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a [Mattermost](https://mattermost.com) server: teams and " +
			"channels, " +
			"users, bots and integrations, permission schemes, groups and the system configuration.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base URL of the Mattermost server, for example " +
					"`https://mattermost.example.com`. A bare host is assumed to be HTTPS, and a " +
					"trailing `/api/v4` is accepted. May also be set with the `MATTERMOST_URL` " +
					"environment variable.",
			},
			"token": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Personal access token used to authenticate. Takes precedence " +
					"over `username` and `password`. May also be set with the `MATTERMOST_TOKEN` " +
					"environment variable.",
			},
			"username": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Username or email to log in with when no `token` is given. " +
					"May also be set with the `MATTERMOST_USERNAME` environment variable.",
			},
			"password": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "Password to log in with when no `token` is given. May also be " +
					"set with the `MATTERMOST_PASSWORD` environment variable.",
			},
			"mfa_token": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "One-time MFA code, for a password login to an account with " +
					"multi-factor authentication enabled. May also be set with the " +
					"`MATTERMOST_MFA_TOKEN` environment variable.",
			},
			"insecure": schema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Skip TLS certificate verification. Only for a development " +
					"server with a self-signed certificate. May also be set with the " +
					"`MATTERMOST_INSECURE` environment variable.",
			},
			"user_agent": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Value sent in the `User-Agent` header. Defaults to " +
					"`terraform-provider-mattermost`.",
			},
			"max_retries": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "How many times to retry a throttled (HTTP 429) or transient " +
					"(HTTP 5xx) response. Defaults to `5`. Set to `-1` to disable retries.",
			},
			"timeout_seconds": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Per-request timeout in seconds. Defaults to `60`.",
			},
		},
	}
}

func (p *mattermostProvider) Configure(
	ctx context.Context,
	req provider.ConfigureRequest,
	resp *provider.ConfigureResponse,
) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Unknown values mean another resource must be applied first; Terraform
	// calls Configure again once they are resolved.
	for _, unknown := range []struct {
		name  string
		value types.String
	}{
		{"url", cfg.URL},
		{"token", cfg.Token},
		{"username", cfg.Username},
		{"password", cfg.Password},
	} {
		if unknown.value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(unknown.name),
				"Mattermost "+unknown.name+" is not known at plan time",
				"The provider cannot be configured from a value that is only known after apply. "+
					"Set it to a literal, or use the matching environment variable.")
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Configuration wins over the environment.
	clientCfg := mmclient.Config{
		URL:       firstNonEmpty(strValue(cfg.URL), os.Getenv("MATTERMOST_URL")),
		Token:     firstNonEmpty(strValue(cfg.Token), os.Getenv("MATTERMOST_TOKEN")),
		Username:  firstNonEmpty(strValue(cfg.Username), os.Getenv("MATTERMOST_USERNAME")),
		Password:  firstNonEmpty(strValue(cfg.Password), os.Getenv("MATTERMOST_PASSWORD")),
		MFAToken:  firstNonEmpty(strValue(cfg.MFAToken), os.Getenv("MATTERMOST_MFA_TOKEN")),
		UserAgent: strValue(cfg.UserAgent),
		Insecure:  boolValue(cfg.Insecure) || envBool("MATTERMOST_INSECURE"),
	}

	if clientCfg.URL == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"),
			"Missing Mattermost server URL",
			"Set the `url` argument on the provider, or the MATTERMOST_URL environment variable.")
	}
	if clientCfg.Token == "" && (clientCfg.Username == "" || clientCfg.Password == "") {
		resp.Diagnostics.AddAttributeError(path.Root("token"),
			"Missing Mattermost credentials",
			"Set the `token` argument on the provider (or the MATTERMOST_TOKEN environment "+
				"variable), or supply both `username` and `password`.")
	}

	if resp.Diagnostics.HasError() {
		return
	}

	if !cfg.MaxRetries.IsNull() {
		clientCfg.MaxRetries = int(cfg.MaxRetries.ValueInt64())
	}
	if !cfg.Timeout.IsNull() && cfg.Timeout.ValueInt64() > 0 {
		clientCfg.Timeout = time.Duration(cfg.Timeout.ValueInt64()) * time.Second
	}
	if clientCfg.UserAgent == "" {
		clientCfg.UserAgent = mmclient.DefaultUserAgent + "/" + p.version
	}

	client, err := mmclient.New(ctx, clientCfg)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create the Mattermost client", err.Error())

		return
	}

	tflog.Debug(ctx, "configured mattermost client", map[string]any{
		"server_url":  client.ServerURL(),
		"max_retries": strconv.Itoa(clientCfg.MaxRetries),
	})

	resp.DataSourceData = client
	resp.ResourceData = client
}

// envBool reads a boolean environment variable, treating anything other than
// an explicit false-ish value as true when the variable is set at all.
func envBool(name string) bool {
	raw := os.Getenv(name)
	if raw == "" {
		return false
	}

	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return false
	}

	return parsed
}

func (p *mattermostProvider) Resources(_ context.Context) []func() resource.Resource {
	return providerResources()
}

func (p *mattermostProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return providerDataSources()
}
