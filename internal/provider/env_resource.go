package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type envVarResource struct{ client *Client }

type envVarModel struct {
	ID       types.String `tfsdk:"id"`
	BranchID types.Int64  `tfsdk:"branch_id"`
	Name     types.String `tfsdk:"name"`
	Value    types.String `tfsdk:"value"`
}

func NewEnvVarResource() resource.Resource { return &envVarResource{} }

func (r *envVarResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_variable"
}

func (r *envVarResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An environment variable of a branch's builds (from its next build on). The platform keeps it " +
			"encrypted and never shows it again, so a value changed outside Terraform isn't noticed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{MarkdownDescription: "`<branch id>/<NAME>`.", Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"branch_id": schema.Int64Attribute{
				MarkdownDescription: "The branch (a `duomera_branch`'s `id`, or a `duomera_project`'s `production_branch_id` for production). Another branch replaces the variable.",
				Required:            true, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "`A`-`Z`, `0`-`9` and `_`, starting with a letter; not one the platform uses (`ODOO_*`, `PAAS_*`, `PG*`…). Another name replaces the variable.",
				Required:            true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.StringAttribute{
				MarkdownDescription: "At most 8 KB. Kept in Terraform's state: protect the state like the value.",
				Required:            true, Sensitive: true,
			},
		},
	}
}

func (r *envVarResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func (r *envVarResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan envVarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.SetEnvVar(ctx, plan.BranchID.ValueInt64(), plan.Name.ValueString(), plan.Value.ValueString()); err != nil {
		resp.Diagnostics.AddError("Setting the variable failed", err.Error())
		return
	}
	plan.ID = types.StringValue(fmt.Sprintf("%d/%s", plan.BranchID.ValueInt64(), plan.Name.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *envVarResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state envVarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vars, err := r.client.EnvVars(ctx, state.BranchID.ValueInt64())
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the branch's variables failed", err.Error())
		return
	}
	for _, v := range vars {
		if v.Name == state.Name.ValueString() {
			state.ID = types.StringValue(fmt.Sprintf("%d/%s", state.BranchID.ValueInt64(), v.Name))
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *envVarResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan envVarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.SetEnvVar(ctx, plan.BranchID.ValueInt64(), plan.Name.ValueString(), plan.Value.ValueString()); err != nil {
		resp.Diagnostics.AddError("Setting the variable failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *envVarResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state envVarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.RemoveEnvVar(ctx, state.BranchID.ValueInt64(), state.Name.ValueString())
	if err != nil && !IsNotFound(err) {
		resp.Diagnostics.AddError("Removing the variable failed", err.Error())
	}
}

// ImportState takes `<branch id>/<NAME>`; the value isn't readable, so the next apply sets it again.
func (r *envVarResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	branch, name, err := splitID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Importing the variable failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("branch_id"), branch)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}
