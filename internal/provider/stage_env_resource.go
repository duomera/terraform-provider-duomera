package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type stageEnvVarResource struct{ client *Client }

type stageEnvVarModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.Int64  `tfsdk:"project_id"`
	Stage     types.String `tfsdk:"stage"`
	Name      types.String `tfsdk:"name"`
	Value     types.String `tfsdk:"value"`
}

func NewStageEnvVarResource() resource.Resource { return &stageEnvVarResource{} }

func (r *stageEnvVarResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_stage_environment_variable"
}

func (r *stageEnvVarResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An environment variable of every branch of a stage (production, staging or development), from " +
			"their next build on; a branch's own `duomera_environment_variable` of the same name wins. The platform keeps " +
			"it encrypted and never shows it again, so a value changed outside Terraform isn't noticed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{MarkdownDescription: "`<project id>/<stage>/<NAME>`.", Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "The project (a `duomera_project`'s `id`). Another project replaces the variable.",
				Required:            true, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"stage": schema.StringAttribute{
				MarkdownDescription: "`production`, `staging` or `dev`. Production's are for the project's admins. Another stage replaces the variable.",
				Required:            true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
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

func (r *stageEnvVarResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func stageEnvID(m stageEnvVarModel) types.String {
	return types.StringValue(fmt.Sprintf("%d/%s/%s", m.ProjectID.ValueInt64(), m.Stage.ValueString(), m.Name.ValueString()))
}

func (r *stageEnvVarResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan stageEnvVarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.SetStageEnvVar(ctx, plan.ProjectID.ValueInt64(), plan.Stage.ValueString(), plan.Name.ValueString(), plan.Value.ValueString()); err != nil {
		resp.Diagnostics.AddError("Setting the variable failed", err.Error())
		return
	}
	plan.ID = stageEnvID(plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stageEnvVarResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state stageEnvVarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vars, err := r.client.StageEnvVars(ctx, state.ProjectID.ValueInt64(), state.Stage.ValueString())
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the stage's variables failed", err.Error())
		return
	}
	for _, v := range vars {
		if v.Name == state.Name.ValueString() {
			state.ID = stageEnvID(state)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *stageEnvVarResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan stageEnvVarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.SetStageEnvVar(ctx, plan.ProjectID.ValueInt64(), plan.Stage.ValueString(), plan.Name.ValueString(), plan.Value.ValueString()); err != nil {
		resp.Diagnostics.AddError("Setting the variable failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stageEnvVarResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state stageEnvVarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.RemoveStageEnvVar(ctx, state.ProjectID.ValueInt64(), state.Stage.ValueString(), state.Name.ValueString())
	if err != nil && !IsNotFound(err) {
		resp.Diagnostics.AddError("Removing the variable failed", err.Error())
	}
}

// ImportState takes `<project id>/<stage>/<NAME>`; the value isn't readable, so the next apply sets it again.
func (r *stageEnvVarResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, rest, err := splitID(req.ID)
	stage, name, ok := strings.Cut(rest, "/")
	if err != nil || !ok || stage == "" || name == "" {
		resp.Diagnostics.AddError("Importing the variable failed", "expected <project id>/<stage>/<NAME>")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("stage"), stage)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}
