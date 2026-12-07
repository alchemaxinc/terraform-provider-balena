// Package provider implements the Terraform provider for Balena Cloud.
package provider

import (
	"context"
	"fmt"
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

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

var _ provider.Provider = &BalenaProvider{}

// BalenaProvider is the Terraform provider implementation.
type BalenaProvider struct {
	version  string
	model    *model.Model
	rejected *rejectedFields
}

// BalenaProviderModel describes the provider data model.
type BalenaProviderModel struct {
	APIToken           types.String `tfsdk:"api_token"`
	APIURL             types.String `tfsdk:"api_url"`
	HTTPTimeoutSeconds types.Int64  `tfsdk:"http_timeout_seconds"`
	MaxRetries         types.Int64  `tfsdk:"max_retries"`
}

// New returns a provider factory function.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		m, err := model.Load()
		if err != nil {
			panic(fmt.Errorf("the embedded Balena model is broken, rebuild the provider: %w", err))
		}
		return &BalenaProvider{version: version, model: m, rejected: &rejectedFields{}}
	}
}

// Metadata names the provider "balena".
func (p *BalenaProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "balena"
	resp.Version = p.version
}

// Schema describes the provider configuration.
func (p *BalenaProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The Balena provider builds every resource and data source from the embedded Balena Cloud API model. Each entity of the model has a data source, and each writable entity also has a resource.",
		Attributes: map[string]schema.Attribute{
			"api_token": schema.StringAttribute{
				Description:         "Balena Cloud API token. May also be set via the BALENA_API_TOKEN environment variable.",
				MarkdownDescription: "Balena Cloud API token. May also be set via the `BALENA_API_TOKEN` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"api_url": schema.StringAttribute{
				Description:         "Balena Cloud API URL. Defaults to https://api.balena-cloud.com. May also be set via BALENA_API_URL.",
				MarkdownDescription: "Balena Cloud API URL. Defaults to `https://api.balena-cloud.com`. May also be set via `BALENA_API_URL`.",
				Optional:            true,
			},
			"http_timeout_seconds": schema.Int64Attribute{
				Description:         "Per-request HTTP timeout in seconds. Defaults to 60. May also be set via BALENA_HTTP_TIMEOUT_SECONDS.",
				MarkdownDescription: "Per-request HTTP timeout in seconds. Defaults to `60`. May also be set via `BALENA_HTTP_TIMEOUT_SECONDS`.",
				Optional:            true,
			},
			"max_retries": schema.Int64Attribute{
				Description:         "Maximum number of retries for transient failures (409/429/5xx). Defaults to 5. May also be set via BALENA_MAX_RETRIES.",
				MarkdownDescription: "Maximum number of retries for transient failures (409/429/5xx). Defaults to `5`. May also be set via `BALENA_MAX_RETRIES`.",
				Optional:            true,
			},
		},
	}
}

// Configure builds the Balena API client from the provider configuration.
func (p *BalenaProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config BalenaProviderModel
	diags := req.Config.Get(ctx, &config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiToken := os.Getenv("BALENA_API_TOKEN")
	if !config.APIToken.IsNull() && !config.APIToken.IsUnknown() {
		apiToken = config.APIToken.ValueString()
	}
	if apiToken == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_token"),
			"Missing Balena API Token",
			"The provider requires an API token. Set the api_token attribute or the BALENA_API_TOKEN environment variable.",
		)
		return
	}

	apiURL := os.Getenv("BALENA_API_URL")
	if !config.APIURL.IsNull() && !config.APIURL.IsUnknown() {
		apiURL = config.APIURL.ValueString()
	}

	opts := []pine.Option{}
	if timeoutSecs := resolveInt64Setting(config.HTTPTimeoutSeconds, "BALENA_HTTP_TIMEOUT_SECONDS"); timeoutSecs > 0 {
		opts = append(opts, pine.WithTimeout(time.Duration(timeoutSecs)*time.Second))
	}
	if maxRetries := resolveInt64Setting(config.MaxRetries, "BALENA_MAX_RETRIES"); maxRetries >= 0 {
		opts = append(opts, pine.WithMaxRetries(int(maxRetries)))
	}

	tflog.Debug(ctx, "Creating Balena API client", map[string]interface{}{"api_url": apiURL})

	if apiURL == "" {
		apiURL = pine.DEFAULT_BASE_URL
	}
	client := pine.New(apiURL, p.model.Source.APIVersion, apiToken, "terraform-provider-balena/"+p.version, opts...)
	resp.DataSourceData = client
	resp.ResourceData = client
}

// resolveInt64Setting returns the config value if set, otherwise parses the
// named environment variable. Returns -1 when neither is set (callers treat
// negative as "unset" for max_retries) or when parsing fails.
func resolveInt64Setting(v types.Int64, envVar string) int64 {
	if !v.IsNull() && !v.IsUnknown() {
		return v.ValueInt64()
	}
	if raw := os.Getenv(envVar); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return parsed
		}
	}
	return -1
}

// Resources returns a resource for each writable entity of the model.
func (p *BalenaProvider) Resources(_ context.Context) []func() resource.Resource {
	var out []func() resource.Resource
	for _, e := range p.model.Entities {
		if e.IsResource() {
			out = append(out, newEntityResource(e, p.model, p.rejected))
		}
	}
	return out
}

// DataSources returns a data source for each entity of the model.
func (p *BalenaProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	var out []func() datasource.DataSource
	for _, e := range p.model.Entities {
		out = append(out, newEntityDataSource(e, p.model, p.rejected))
	}
	return out
}
