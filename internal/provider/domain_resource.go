package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type domainResource struct{ client *Client }

type domainModel struct {
	ID                types.Int64  `tfsdk:"id"`
	ProjectID         types.Int64  `tfsdk:"project_id"`
	Hostname          types.String `tfsdk:"hostname"`
	Primary           types.Bool   `tfsdk:"primary"`
	Target            types.String `tfsdk:"target"`
	VerificationToken types.String `tfsdk:"verification_token"`
	Verified          types.Bool   `tfsdk:"verified"`
	CertStatus        types.String `tfsdk:"cert_status"`
}

func NewDomainResource() resource.Resource { return &domainResource{} }

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom domain for a project's production. Point it at `target` (a CNAME, or for an apex domain " +
			"its addresses plus a TXT record `_paas-verify.<hostname>` holding `verification_token`); the platform " +
			"verifies it and gets its certificate.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{MarkdownDescription: "The domain's id.", Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "The project (a `duomera_project`'s `id`). Another project replaces the domain.",
				Required:            true, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"hostname": schema.StringAttribute{
				MarkdownDescription: "The domain, such as `erp.example.com`. Another hostname replaces it.", Required: true,
				PlanModifiers: []planmodifier.String{replaceUnlessSame()},
			},
			"primary": schema.BoolAttribute{
				MarkdownDescription: "Production's other addresses redirect here once it's verified and has its certificate (`false` by default).",
				Optional:            true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"target": schema.StringAttribute{
				MarkdownDescription: "Where to point the domain's DNS (CNAME target).", Computed: true, PlanModifiers: keep,
			},
			"verification_token": schema.StringAttribute{
				MarkdownDescription: "For a TXT record at `_paas-verify.<hostname>`, where a CNAME isn't possible.", Computed: true, PlanModifiers: keep,
			},
			"verified":    schema.BoolAttribute{MarkdownDescription: "Whether the DNS points at the platform.", Computed: true},
			"cert_status": schema.StringAttribute{MarkdownDescription: "The domain's certificate: `pending`, `issued` or `failed`.", Computed: true},
		},
	}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

// find reads the domain by id (or hostname, when imported) into m; false if it's gone.
func (r *domainResource) find(ctx context.Context, m *domainModel) (bool, error) {
	ds, err := r.client.Domains(ctx, m.ProjectID.ValueInt64())
	if err != nil {
		return false, err
	}
	for _, d := range ds.Domains {
		if (!m.ID.IsNull() && !m.ID.IsUnknown() && d.ID == m.ID.ValueInt64()) ||
			((m.ID.IsNull() || m.ID.IsUnknown()) && sameSpelling(d.Hostname, m.Hostname.ValueString())) {
			m.ID = types.Int64Value(d.ID)
			m.Hostname = sameName(m.Hostname, d.Hostname)
			m.Primary = types.BoolValue(d.IsPrimary)
			m.Target = types.StringPointerValue(ds.Target)
			m.VerificationToken = types.StringValue(d.VerificationToken)
			m.Verified = types.BoolValue(d.VerifiedAt != nil)
			m.CertStatus = types.StringValue(d.CertStatus)
			return true, nil
		}
	}
	return false, nil
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueInt64()
	d, err := r.client.AddDomain(ctx, project, plan.Hostname.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Adding the domain failed", err.Error())
		return
	}
	primary := plan.Primary.ValueBool()
	plan.ID = types.Int64Value(d.ID)
	if primary {
		if err := r.client.SetPrimaryDomain(ctx, project, d.ID, true); err != nil {
			resp.Diagnostics.AddError("Making the domain primary failed", err.Error())
		}
	}
	if _, err := r.find(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Reading the domain failed", err.Error())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.find(ctx, &state)
	if IsNotFound(err) || (err == nil && !found) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the domain failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, id := state.ProjectID.ValueInt64(), state.ID.ValueInt64()
	want := plan.Primary.ValueBool()
	plan.ID = state.ID
	if _, err := r.find(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Reading the domain failed", err.Error())
		return
	}
	// Unset only if it still is primary: another domain may have been made primary in the same apply.
	if want != plan.Primary.ValueBool() {
		if err := r.client.SetPrimaryDomain(ctx, project, id, want); err != nil {
			resp.Diagnostics.AddError("Changing the primary domain failed", err.Error())
			return
		}
		plan.Primary = types.BoolValue(want)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.RemoveDomain(ctx, state.ProjectID.ValueInt64(), state.ID.ValueInt64())
	if err != nil && !IsNotFound(err) {
		resp.Diagnostics.AddError("Removing the domain failed", err.Error())
	}
}

// ImportState takes `<project id>/<hostname>`.
func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, hostname, err := splitID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Importing the domain failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("hostname"), hostname)...)
}
