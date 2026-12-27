// Package provider is the Terraform provider for Duomera, the Odoo hosting platform: projects, their development and staging
// branches, custom domains and branch environment variables, through the platform's API with a personal API token.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type duomeraProvider struct {
	version string
}

type providerModel struct {
	URL   types.String `tfsdk:"url"`
	Token types.String `tfsdk:"token"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &duomeraProvider{version: version} }
}

func (p *duomeraProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "duomera"
	resp.Version = p.version
}

func (p *duomeraProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages Odoo projects hosted on [Duomera](https://duomera.com): projects, their development and staging " +
			"branches, custom domains and environment variables.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				MarkdownDescription: "The dashboard's address: `https://paas.duomera.com`. Or set `DUOMERA_URL`.",
				Optional:            true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "An API token with **Read and write** access, made under **API tokens** in the dashboard's account " +
					"menu. Or set `DUOMERA_TOKEN`, which keeps it out of your files.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *duomeraProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	url, token := os.Getenv("DUOMERA_URL"), os.Getenv("DUOMERA_TOKEN")
	if !cfg.URL.IsNull() && !cfg.URL.IsUnknown() {
		url = cfg.URL.ValueString()
	}
	if !cfg.Token.IsNull() && !cfg.Token.IsUnknown() {
		token = cfg.Token.ValueString()
	}
	if url == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "No platform address", "Set url in the provider block or DUOMERA_URL.")
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "No API token",
			"Create one under Account → API tokens (read and write) and set token in the provider block or DUOMERA_TOKEN.")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	client := NewClient(url, token, p.version)
	resp.ResourceData = client
	resp.DataSourceData = client
}

func (p *duomeraProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewProjectResource, NewBranchResource, NewDomainResource, NewEnvVarResource, NewStageEnvVarResource}
}

func (p *duomeraProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{NewProjectDataSource, NewBranchDataSource}
}

// clientFrom is the client the provider configured (nil while Terraform validates without configuring).
func clientFrom(data any) *Client {
	c, _ := data.(*Client)
	return c
}
