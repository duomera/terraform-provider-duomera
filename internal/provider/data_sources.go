package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---------------------------------------------------------------- duomera_project

type projectDataSource struct{ client *Client }

type projectDataModel struct {
	ID                types.Int64  `tfsdk:"id"`
	Slug              types.String `tfsdk:"slug"`
	GitProvider       types.String `tfsdk:"git_provider"`
	RepoOwner         types.String `tfsdk:"repo_owner"`
	RepoName          types.String `tfsdk:"repo_name"`
	RepoWebURL        types.String `tfsdk:"repo_web_url"`
	OdooVersion       types.String `tfsdk:"odoo_version"`
	Region            types.String `tfsdk:"region"`
	Location          types.String `tfsdk:"location"`
	OrganisationID    types.Int64  `tfsdk:"organisation_id"`
	MonthlyPriceCents types.Int64  `tfsdk:"monthly_price_cents"`
	ProductionURL     types.String `tfsdk:"production_url"`
}

func NewProjectDataSource() datasource.DataSource { return &projectDataSource{} }

func (d *projectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (d *projectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a project you can see, by its `slug`.",
		Attributes: map[string]schema.Attribute{
			"slug":                schema.StringAttribute{MarkdownDescription: "The project's name in its addresses.", Required: true},
			"id":                  schema.Int64Attribute{MarkdownDescription: "The project's id.", Computed: true},
			"git_provider":        computed("Where its repository is: `github`, `gitlab`, `bitbucket`, `bitbucket_dc` or `gitea`."),
			"repo_owner":          computed("The repository's account, namespace or workspace."),
			"repo_name":           computed("The repository's name."),
			"repo_web_url":        computed("The repository's page on its host."),
			"odoo_version":        computed("The Odoo version, such as `19.0`."),
			"region":              computed("The provider's zone it runs in, such as `fsn1`."),
			"location":            computed("The city it runs in, such as `helsinki-fi`."),
			"organisation_id":     schema.Int64Attribute{MarkdownDescription: "The organisation that owns it.", Computed: true},
			"monthly_price_cents": schema.Int64Attribute{MarkdownDescription: "The plan's monthly price, in euro cents.", Computed: true},
			"production_url":      computed("Production's address once it runs."),
		},
	}
}

func (d *projectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData)
}

func (d *projectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m projectDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := d.client.Project(ctx, 0, m.Slug.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the project failed", err.Error())
		return
	}
	m.ID = types.Int64Value(p.ID)
	m.GitProvider = types.StringValue(p.GitProvider)
	m.RepoOwner = types.StringValue(p.RepoOwner)
	m.RepoName = types.StringValue(p.RepoName)
	m.RepoWebURL = types.StringValue(p.RepoWebURL)
	m.OdooVersion = types.StringValue(p.OdooVersion)
	m.Region = types.StringValue(p.Region)
	m.Location = types.StringPointerValue(p.Location)
	m.OrganisationID = types.Int64PointerValue(p.OrganisationID)
	m.MonthlyPriceCents = types.Int64PointerValue(p.MonthlyPriceCents)
	m.ProductionURL = types.StringPointerValue(p.ProductionURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---------------------------------------------------------------- duomera_branch

type branchDataSource struct{ client *Client }

type branchDataModel struct {
	ID           types.Int64  `tfsdk:"id"`
	ProjectID    types.Int64  `tfsdk:"project_id"`
	Name         types.String `tfsdk:"name"`
	Stage        types.String `tfsdk:"stage"`
	PushBehavior types.String `tfsdk:"push_behavior"`
	OdooRevision types.String `tfsdk:"odoo_revision"`
	StagingTests types.String `tfsdk:"staging_tests"`
	StagingTags  types.String `tfsdk:"staging_test_tags"`
}

func NewBranchDataSource() datasource.DataSource { return &branchDataSource{} }

func (d *branchDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_branch"
}

func (d *branchDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a project's branch by its name, such as production's (for its environment variables).",
		Attributes: map[string]schema.Attribute{
			"project_id":    schema.Int64Attribute{MarkdownDescription: "The project's id.", Required: true},
			"name":          schema.StringAttribute{MarkdownDescription: "The repository branch.", Required: true},
			"id":            schema.Int64Attribute{MarkdownDescription: "The branch's id.", Computed: true},
			"stage":         schema.StringAttribute{Computed: true, MarkdownDescription: "`production`, `staging` or `dev`."},
			"push_behavior": schema.StringAttribute{MarkdownDescription: "What a push does: `new_build`, `update` or `nothing`.", Computed: true},
			"odoo_revision": schema.StringAttribute{
				Computed: true, MarkdownDescription: "The Odoo commit its builds run, or `latest` (the platform's daily snapshot).",
			},
			"staging_tests": schema.StringAttribute{
				Computed: true, MarkdownDescription: "Tests on its builds while it's a staging branch: `off`, `all` or `custom`.",
			},
			"staging_test_tags": schema.StringAttribute{Computed: true, MarkdownDescription: "The test tags `custom` runs."},
		},
	}
}

func (d *branchDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData)
}

func (d *branchDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m branchDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := d.client.Branch(ctx, m.ProjectID.ValueInt64(), 0, m.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the branch failed", err.Error())
		return
	}
	m.ID = types.Int64Value(b.ID)
	m.Stage = types.StringValue(b.Stage)
	m.PushBehavior = types.StringValue(b.PushBehavior)
	m.OdooRevision = odooRevision(types.StringNull(), b)
	m.StagingTests, m.StagingTags = stagingTests(types.StringNull(), b)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
