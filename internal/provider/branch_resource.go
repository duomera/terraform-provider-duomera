package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type branchResource struct{ client *Client }

type branchModel struct {
	ID           types.Int64  `tfsdk:"id"`
	ProjectID    types.Int64  `tfsdk:"project_id"`
	Name         types.String `tfsdk:"name"`
	Stage        types.String `tfsdk:"stage"`
	PushBehavior types.String `tfsdk:"push_behavior"`
	OdooConf     types.Map    `tfsdk:"odoo_conf"`
	OdooRevision types.String `tfsdk:"odoo_revision"`
	StagingTests types.String `tfsdk:"staging_tests"`
	StagingTags  types.String `tfsdk:"staging_test_tags"`
}

func NewBranchResource() resource.Resource { return &branchResource{} }

func (r *branchResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_branch"
}

func (r *branchResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A repository branch as a development or staging branch of a project (its first build starts at " +
			"once). Production's branch comes with the project: read it with the `duomera_branch` data source.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{MarkdownDescription: "The branch's id, for its environment variables.", Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"project_id": schema.Int64Attribute{
				MarkdownDescription: "The project (a `duomera_project`'s `id`). Another project replaces the branch.",
				Required:            true, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The repository branch. Another name replaces the branch.", Required: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"stage": schema.StringAttribute{
				MarkdownDescription: "`dev` or `staging` (staging builds start from a neutralised copy of production).", Required: true,
			},
			"push_behavior": schema.StringAttribute{
				MarkdownDescription: "What a push does: `new_build`, `update` (keep the database, update modules) or `nothing`. Not set: " +
					"the project's default for the branch's stage (`duomera_project`'s `dev_push_behavior` and " +
					"`staging_push_behavior`) when it's added or moved to another stage, else as it is.",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{pushBehaviorFollowsStage()},
			},
			"odoo_conf": schema.MapAttribute{
				MarkdownDescription: "The branch's own `odoo.conf` options (those the platform allows: log levels, limits, " +
					"`server_wide_modules`, `queue_job` channels…).",
				ElementType: types.StringType, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"odoo_revision": schema.StringAttribute{
				MarkdownDescription: odooRevisionDescription, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"staging_tests": schema.StringAttribute{
				MarkdownDescription: "Tests on the branch's builds while it's a staging branch, from its next build: `off` (the " +
					"default), `all` (the repository's modules' tests) or `custom` (those `staging_test_tags` selects). Set it on " +
					"staging branches only; it's kept if the branch moves to development.",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"staging_test_tags": schema.StringAttribute{
				MarkdownDescription: "Odoo test tags (`--test-tags`) for `staging_tests = \"custom\"`, such as `/my_module,-slow`.",
				Optional:            true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *branchResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func (m *branchModel) fill(ctx context.Context, b *Branch) diag.Diagnostics {
	m.ID = types.Int64Value(b.ID)
	m.ProjectID = types.Int64Value(b.ProjectID)
	m.Name = types.StringValue(b.Name)
	m.Stage = types.StringValue(b.Stage)
	m.PushBehavior = types.StringValue(b.PushBehavior)
	m.OdooRevision = odooRevision(m.OdooRevision, b)
	m.StagingTests, m.StagingTags = stagingTests(m.StagingTags, b)
	conf := map[string]string{}
	for k, v := range b.OdooConf {
		conf[k] = v
	}
	var diags diag.Diagnostics
	// The platform stores options in its own form (numbers re-printed, base,web added to server_wide_modules): an
	// option it kept stays as configured, so the plan settles. Options added or removed elsewhere still show.
	if !m.OdooConf.IsNull() && !m.OdooConf.IsUnknown() {
		configured := map[string]string{}
		diags.Append(m.OdooConf.ElementsAs(ctx, &configured, false)...)
		for k, v := range configured {
			if _, kept := conf[k]; kept {
				conf[k] = v
			}
		}
	}
	var d diag.Diagnostics
	m.OdooConf, d = types.MapValueFrom(ctx, types.StringType, conf)
	diags.Append(d...)
	return diags
}

// change is the PATCH that brings the branch from `from` (nil: just created) to `to`.
func (to *branchModel) change(ctx context.Context, from *branchModel) (UpdateBranch, bool, diag.Diagnostics) {
	var u UpdateBranch
	var diags diag.Diagnostics
	if from != nil && !to.Stage.Equal(from.Stage) {
		u.Stage = optional(to.Stage)
	}
	if !to.PushBehavior.IsUnknown() && !to.PushBehavior.IsNull() && (from == nil || !to.PushBehavior.Equal(from.PushBehavior)) {
		u.PushBehavior = optional(to.PushBehavior)
	}
	if !to.OdooConf.IsUnknown() && !to.OdooConf.IsNull() && (from == nil || !to.OdooConf.Equal(from.OdooConf)) {
		conf := map[string]string{}
		diags = to.OdooConf.ElementsAs(ctx, &conf, false)
		u.OdooConf = &conf
	}
	var fromRevision, fromTests, fromTags *types.String
	if from != nil {
		fromRevision, fromTests, fromTags = &from.OdooRevision, &from.StagingTests, &from.StagingTags
	}
	u.OdooRevision = odooRevisionChange(to.OdooRevision, fromRevision)
	u.StagingTests = stagingTestsChange(to.StagingTests, to.StagingTags, fromTests, fromTags)
	needed := u.Stage != nil || u.PushBehavior != nil || u.OdooConf != nil || u.OdooRevision != nil || u.StagingTests != nil
	return u, needed, diags
}

func (r *branchResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan branchModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.AddBranch(ctx, plan.ProjectID.ValueInt64(), plan.Name.ValueString(), plan.Stage.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Adding the branch failed", err.Error())
		return
	}
	u, needed, diags := plan.change(ctx, nil)
	resp.Diagnostics.Append(diags...)
	planned, plannedRevision := plan.OdooConf, plan.OdooRevision
	if needed {
		// Saved first, so a refused setting leaves the branch managed rather than orphaned.
		resp.Diagnostics.Append(plan.fill(ctx, b)...)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		if b, err = r.client.UpdateBranch(ctx, b.ID, u); err != nil {
			resp.Diagnostics.AddError("Setting the branch's options failed", err.Error())
			return
		}
	}
	plan.OdooConf, plan.OdooRevision = planned, plannedRevision // as configured (see fill)
	resp.Diagnostics.Append(plan.fill(ctx, b)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *branchResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state branchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := ""
	if state.ID.IsNull() {
		name = state.Name.ValueString() // imported by name
	}
	b, err := r.client.Branch(ctx, state.ProjectID.ValueInt64(), state.ID.ValueInt64(), name)
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the branch failed", err.Error())
		return
	}
	resp.Diagnostics.Append(state.fill(ctx, b)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *branchResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state branchModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, needed, diags := plan.change(ctx, &state)
	resp.Diagnostics.Append(diags...)
	b, err := r.client.Branch(ctx, state.ProjectID.ValueInt64(), state.ID.ValueInt64(), "")
	if err == nil && needed {
		b, err = r.client.UpdateBranch(ctx, state.ID.ValueInt64(), u)
	}
	if err != nil {
		resp.Diagnostics.AddError("Changing the branch failed", err.Error())
		return
	}
	resp.Diagnostics.Append(plan.fill(ctx, b)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *branchResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state branchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteBranch(ctx, state.ID.ValueInt64()); err != nil && !IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting the branch failed", err.Error())
	}
}

// ImportState takes `<project id>/<branch name>`.
func (r *branchResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, name, err := splitID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Importing the branch failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

// pushBehaviorFollowsStage keeps an unconfigured push_behavior as it is, except when the branch moves to another
// stage: the platform then gives it the project's default for the new stage, so it's known after the change.
func pushBehaviorFollowsStage() planmodifier.String { return followsStage{} }

type followsStage struct{}

func (followsStage) Description(context.Context) string {
	return "Kept as it is unless the stage changes (the platform then sets the new stage's default)."
}

func (m followsStage) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (followsStage) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || req.StateValue.IsNull() || !resp.PlanValue.IsUnknown() {
		return
	}
	var planned, current types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("stage"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("stage"), &current)...)
	if planned.IsUnknown() || !planned.Equal(current) {
		return
	}
	resp.PlanValue = req.StateValue
}
