package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type projectResource struct{ client *Client }

type projectModel struct {
	ID                  types.Int64  `tfsdk:"id"`
	Slug                types.String `tfsdk:"slug"`
	GitProvider         types.String `tfsdk:"git_provider"`
	GitURL              types.String `tfsdk:"git_url"`
	GitToken            types.String `tfsdk:"git_token"`
	RepoOwner           types.String `tfsdk:"repo_owner"`
	RepoName            types.String `tfsdk:"repo_name"`
	OdooVersion         types.String `tfsdk:"odoo_version"`
	Edition             types.String `tfsdk:"edition"`
	ProductionBranch    types.String `tfsdk:"production_branch"`
	ProductionBranchID  types.Int64  `tfsdk:"production_branch_id"`
	OrganisationID      types.Int64  `tfsdk:"organisation_id"`
	Isolation           types.String `tfsdk:"isolation"`
	Region              types.String `tfsdk:"region"`
	Location            types.String `tfsdk:"location"`
	Geo                 types.String `tfsdk:"geo"`
	ProductionWorkers   types.Int64  `tfsdk:"production_workers"`
	StagingBranches     types.Int64  `tfsdk:"staging_branches"`
	StorageGB           types.Int64  `tfsdk:"storage_gb"`
	DevPushBehavior     types.String `tfsdk:"dev_push_behavior"`
	StagingPushBehavior types.String `tfsdk:"staging_push_behavior"`
	DeletionProtection  types.Bool   `tfsdk:"deletion_protection"`
	RepoWebURL          types.String `tfsdk:"repo_web_url"`
	MonthlyPriceCents   types.Int64  `tfsdk:"monthly_price_cents"`
	ProductionURL       types.String `tfsdk:"production_url"`
	ProductionOdooRev   types.String `tfsdk:"production_odoo_revision"`
	PaymentURL          types.String `tfsdk:"payment_confirmation_url"`
}

func NewProjectResource() resource.Resource { return &projectResource{} }

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

// Why an attribute can't change in place, and what to do instead. Terraform never replaces a project for these (a
// replacement deletes production's database, files and backups): the plan is refused with this.
const (
	fixedSlug = "The project's name is part of its addresses and can't change. Keep it; or, to make another project " +
		"deliberately, set deletion_protection = false, apply, and remove this one (terraform destroy -target) first."
	fixedRepository = "The project's repository can't change in place. Keep it; or, to build another repository " +
		"deliberately, set deletion_protection = false, apply, and remove the project (terraform destroy -target) first."
	fixedVersion = "Odoo version upgrades go through the dashboard's upgrade flow (it tries the upgrade on a copy of " +
		"production first). Once production runs the new version, set odoo_version to it."
	fixedProductionBranch = "Production's branch is chosen when the project is made: merge into it instead (the " +
		"dashboard's merge, or your repository's host). To start over deliberately, set deletion_protection = false, " +
		"apply, and remove the project (terraform destroy -target) first."
	fixedIsolation = "Isolation can't change in place: it needs production moved to another kind of server. Ask the " +
		"platform's support to move it (production keeps its data); or remove the project deliberately (deletion_protection " +
		"= false, apply, then terraform destroy -target)."
	fixedRegion = "The region can't change in place: production lives there with its data. Ask the platform's support " +
		"to move production; or remove the project deliberately (deletion_protection = false, apply, then terraform " +
		"destroy -target)."
	fixedLocation = "The location can't change in place: production lives there with its data. Ask the platform's " +
		"support to move production; or remove the project deliberately (deletion_protection = false, apply, then " +
		"terraform destroy -target)."
	fixedGeo = "The geography can't change in place: production lives there with its data. Ask the platform's support " +
		"to move production; or remove the project deliberately (deletion_protection = false, apply, then terraform " +
		"destroy -target). Removing geo from the configuration changes nothing."
	fixedOrganisation = "Whose project it is decides who can open it, so a project moves to another organisation in the " +
		"dashboard only, not with an API token: open the project's Settings, Danger zone, Move to another organisation. " +
		"Once it's there, set organisation_id to that organisation. The project keeps its id, branches and data."
	fixedEdition = "An Enterprise project can't go back to Community: its database has Enterprise modules installed."
)

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixedName := func(why string) []planmodifier.String {
		return []planmodifier.String{refuseChange(why, sameSpelling)}
	}
	exact := func(a, b string) bool { return a == b }
	resp.Schema = schema.Schema{
		MarkdownDescription: "An Odoo project: its repository, Odoo version, production branch and plan. Creating one starts " +
			"production's first build; the plan's price is the platform's (shown as `monthly_price_cents`). Terraform never " +
			"replaces a project: what the platform can't change in place is refused at plan time.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "The project's id.",
				Computed:            true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "The project's name: lowercase letters, digits and dashes (3 to 40); part of its addresses. " +
					"Can't change.",
				Required: true, PlanModifiers: []planmodifier.String{refuseChange(fixedSlug, exact)},
			},
			"git_provider": schema.StringAttribute{
				MarkdownDescription: "`github` (the default), `gitlab`, `bitbucket` (Bitbucket Cloud), `bitbucket_dc` (Bitbucket Data Center) or `gitea`. Can't change.",
				Optional:            true, Computed: true, Default: stringdefault.StaticString("github"),
				PlanModifiers: []planmodifier.String{refuseChange(fixedRepository, exact)},
			},
			"git_url": schema.StringAttribute{
				MarkdownDescription: "GitLab, Gitea, Bitbucket Data Center: the instance's address (`https://gitlab.com` and `https://gitea.com` by default). Can't change.",
				Optional:            true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), refuseChange(fixedRepository, sameSpelling)},
			},
			"git_token": schema.StringAttribute{
				MarkdownDescription: "GitLab, Bitbucket, Gitea: the repository's access token ([the permissions it needs]" +
					"(https://paas.duomera.com/docs/git-hosts)). Changing it replaces the project's token in place. Kept in Terraform's state: " +
					"protect the state like the token.",
				Optional: true, Sensitive: true,
			},
			"repo_owner": schema.StringAttribute{
				MarkdownDescription: "GitHub, Gitea: the account; GitLab: the namespace; Bitbucket: the workspace; Bitbucket Data Center: the project key. Can't change.",
				Required:            true, PlanModifiers: fixedName(fixedRepository),
			},
			"repo_name": schema.StringAttribute{
				MarkdownDescription: "The repository's name (or slug). Can't change.", Required: true, PlanModifiers: fixedName(fixedRepository),
			},
			"odoo_version": schema.StringAttribute{
				MarkdownDescription: "`14.0` to `20.0`. Upgrades go through the dashboard's upgrade flow: once production runs the new " +
					"version, set it here (a change otherwise is refused).",
				Required: true, PlanModifiers: []planmodifier.String{refuseChange(fixedVersion, exact)},
			},
			"edition": schema.StringAttribute{
				MarkdownDescription: "`community` (the default) or `enterprise` (covered by your linked GitHub account's " +
					"access to Odoo Enterprise). Changes in place to `enterprise`, from production's next build; never back.",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), refuseBackToCommunity()},
			},
			"production_branch": schema.StringAttribute{
				MarkdownDescription: "The repository branch that becomes production. Can't change.", Required: true,
				PlanModifiers: fixedName(fixedProductionBranch),
			},
			"production_branch_id": schema.Int64Attribute{
				MarkdownDescription: "Production's branch, e.g. for its `duomera_environment_variable` resources.", Computed: true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"organisation_id": schema.Int64Attribute{
				MarkdownDescription: "The organisation that owns it (one you own); your personal one by default. Can't change here: " +
					"move the project in the dashboard (its Settings, Danger zone), then set the new organisation.",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown(), refuseMove()},
			},
			"isolation": schema.StringAttribute{
				MarkdownDescription: "`container` (Shared, the default) or `dedicated` (a Dedicated server). Can't change in place.",
				Optional:            true, Computed: true, Default: stringdefault.StaticString("container"),
				PlanModifiers: []planmodifier.String{refuseChange(fixedIsolation, exact)},
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "Pins one provider's zone, such as `fsn1`; chosen by price (within `geo`) when not set. Can't change in place.",
				Optional:            true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), refuseChange(fixedRegion, exact)},
			},
			"location": schema.StringAttribute{
				MarkdownDescription: "The city it runs in, such as `helsinki-fi`: the platform picks the cheapest provider and zone there " +
					"(`region` pins an exact zone instead). Chosen by price (within `geo`) when neither is set. Can't change in " +
					"place.",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), refuseChange(fixedLocation, exact)},
			},
			"geo": schema.StringAttribute{
				MarkdownDescription: "Keep it in a geography: `europe`, `north_america`, `south_america`, `asia_pacific`, `middle_east` or `africa`. " +
					"Only used to choose where a new project runs: can't change afterwards.",
				// The platform doesn't report it back: after an import it's unknown, so setting it then changes nothing.
				Optional: true, PlanModifiers: []planmodifier.String{refuseChange(fixedGeo, exact)},
			},
			"production_workers": schema.Int64Attribute{
				MarkdownDescription: "Odoo workers for production (1 by default). A plan only gets bigger: a lower number is refused.",
				Optional:            true, Computed: true, Default: int64default.StaticInt64(1),
			},
			"staging_branches": schema.Int64Attribute{
				MarkdownDescription: "How many staging branches the plan includes (1 by default). A lower number is refused.",
				Optional:            true, Computed: true, Default: int64default.StaticInt64(1),
			},
			"storage_gb": schema.Int64Attribute{
				MarkdownDescription: "Storage for databases and files, in GB (10 by default); backups don't count. A lower number is refused.",
				Optional:            true, Computed: true, Default: int64default.StaticInt64(10),
			},
			"dev_push_behavior": schema.StringAttribute{
				MarkdownDescription: "What a push does on the project's new development branches: `new_build` (the platform's " +
					"default), `update` (the running build's database is kept and updated) or `nothing`. Branches the project " +
					"has keep theirs (`duomera_branch`'s `push_behavior`). Not set: left as it is.",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"staging_push_behavior": schema.StringAttribute{
				MarkdownDescription: "The same for new staging branches (and branches moved to staging).",
				Optional:            true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"deletion_protection": schema.BoolAttribute{
				MarkdownDescription: "While `true` (the default), Terraform refuses to delete the project and its production data.",
				Optional:            true, Computed: true, Default: booldefault.StaticBool(true),
			},
			"repo_web_url": schema.StringAttribute{
				MarkdownDescription: "The repository's page on its host.", Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"monthly_price_cents": schema.Int64Attribute{MarkdownDescription: "The plan's monthly price, in euro cents.", Computed: true},
			"production_url":      schema.StringAttribute{MarkdownDescription: "Production's address once it runs.", Computed: true},
			"production_odoo_revision": schema.StringAttribute{
				MarkdownDescription: "For production's branch. " + odooRevisionDescription, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"payment_confirmation_url": schema.StringAttribute{
				MarkdownDescription: "The payment provider's page for a payment of the project that waits (Stripe's page " +
					"for a payment your bank wants confirmed with 3-D Secure, or Creem's checkout): its first payment " +
					"or its move to another organisation (the project waits, stopped, until it's paid), or a dearer " +
					"plan (the plan applies once it's paid; until then Terraform shows the plan asked for). Null when " +
					"nothing waits. The organisation's owners only.",
				Computed: true,
			},
		},
	}
}

// refuseChange refuses, at plan time, a change of an attribute the platform can't change in place, with `why`
// (what to do instead) — rather than planning to replace the project, which would delete production's database and
// files. A new project, a value not known yet (checked again by Update before anything changes), and an attribute
// removed from the configuration (an optional one: nothing to change) pass. `same` says when two values are the same
// for the platform.
func refuseChange(why string, same func(a, b string) bool) planmodifier.String {
	return refuseChangeModifier{why: why, same: same}
}

type refuseChangeModifier struct {
	why  string
	same func(a, b string) bool
}

func (m refuseChangeModifier) Description(context.Context) string {
	return "Refuses a change the platform can't make in place (the project is never replaced)."
}

func (m refuseChangeModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m refuseChangeModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() ||
		req.PlanValue.IsUnknown() {
		return
	}
	if !m.same(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.Diagnostics.Append(refusal(req.Path, req.StateValue.ValueString(), req.PlanValue.ValueString(), m.why))
	}
}

// refusal is the diagnostic for a change the platform can't make in place.
func refusal(p path.Path, from, to, why string) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(p, fmt.Sprintf("%s can't change in place", p),
		fmt.Sprintf("Changing %s from %q to %q would need the project replaced, which deletes production's database, "+
			"files and backups: Terraform doesn't do that. %s", p, from, to, why))
}

// refuseMove refuses, at plan time, another organisation for a project that exists: the platform takes no transfer from
// an API token (who can open the project would change with it). A new project, a value not known yet (checked again by
// Update) and one removed from the configuration pass, as with refuseChange.
func refuseMove() planmodifier.Int64 { return refuseMoveModifier{} }

type refuseMoveModifier struct{}

func (refuseMoveModifier) Description(context.Context) string {
	return "Refuses moving the project to another organisation (done in the dashboard)."
}

func (m refuseMoveModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (refuseMoveModifier) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.State.Raw.IsNull() && moves(req.PlanValue, req.StateValue) {
		resp.Diagnostics.Append(refusedMove(req.Path))
	}
}

// moves says whether the plan has the project in another organisation than it's in.
func moves(to, from types.Int64) bool {
	return known(to) && known(from) && !to.Equal(from)
}

func refusedMove(p path.Path) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(p, "the project's organisation can't change here", fixedOrganisation)
}

// refuseBackToCommunity refuses an Enterprise project going back to Community at plan time.
func refuseBackToCommunity() planmodifier.String { return backToCommunity{} }

type backToCommunity struct{}

func (backToCommunity) Description(context.Context) string {
	return "Refuses going back from Enterprise to Community."
}

func (m backToCommunity) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (backToCommunity) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.IsNull() {
		return
	}
	if req.StateValue.ValueString() == "enterprise" && req.PlanValue.ValueString() != "enterprise" {
		resp.Diagnostics.AddAttributeError(req.Path, "edition can't go back to community", fixedEdition)
	}
}

// fixedChanges are the refusals for what can't change in place between the state and the plan: checked again when
// applying, for values that weren't known when planning.
func fixedChanges(plan, state *projectModel) diag.Diagnostics {
	var out diag.Diagnostics
	exact := func(a, b string) bool { return a == b }
	check := func(name string, to, from types.String, same func(a, b string) bool, why string) {
		if to.IsNull() || to.IsUnknown() || from.IsNull() || from.IsUnknown() || same(from.ValueString(), to.ValueString()) {
			return
		}
		out.Append(refusal(path.Root(name), from.ValueString(), to.ValueString(), why))
	}
	check("slug", plan.Slug, state.Slug, exact, fixedSlug)
	check("git_provider", plan.GitProvider, state.GitProvider, exact, fixedRepository)
	check("git_url", plan.GitURL, state.GitURL, sameSpelling, fixedRepository)
	check("repo_owner", plan.RepoOwner, state.RepoOwner, sameSpelling, fixedRepository)
	check("repo_name", plan.RepoName, state.RepoName, sameSpelling, fixedRepository)
	check("odoo_version", plan.OdooVersion, state.OdooVersion, exact, fixedVersion)
	check("production_branch", plan.ProductionBranch, state.ProductionBranch, sameSpelling, fixedProductionBranch)
	check("isolation", plan.Isolation, state.Isolation, exact, fixedIsolation)
	check("region", plan.Region, state.Region, exact, fixedRegion)
	check("location", plan.Location, state.Location, exact, fixedLocation)
	check("geo", plan.Geo, state.Geo, exact, fixedGeo)
	if moves(plan.OrganisationID, state.OrganisationID) {
		out.Append(refusedMove(path.Root("organisation_id")))
	}
	if state.Edition.ValueString() == "enterprise" && !plan.Edition.IsUnknown() && !plan.Edition.IsNull() &&
		plan.Edition.ValueString() != "enterprise" {
		out.AddAttributeError(path.Root("edition"), "edition can't go back to community", fixedEdition)
	}
	return out
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func optional(s types.String) *string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	v := s.ValueString()
	return &v
}

// known says whether a planned value is set and known.
func known(v interface {
	IsNull() bool
	IsUnknown() bool
}) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// sameName keeps what the configuration says when the platform spells it differently (case, a trailing slash).
func sameName(current types.String, fromAPI string) types.String {
	if !current.IsNull() && !current.IsUnknown() && sameSpelling(current.ValueString(), fromAPI) {
		return current
	}
	return types.StringValue(fromAPI)
}

// sameSpelling says whether two names are the same for the platform (case, a trailing slash or dot).
func sameSpelling(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, "/."), strings.TrimRight(b, "/."))
}

// replaceUnlessSame replaces the resource when the name changes, not when only its spelling does (the platform keeps
// the host's spelling: an imported one has it). For resources whose replacement loses nothing (a domain).
func replaceUnlessSame() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = req.PlanValue.IsUnknown() || !sameSpelling(req.StateValue.ValueString(), req.PlanValue.ValueString())
		},
		"Changing it to another name replaces the resource.", "Changing it to another name replaces the resource.",
	)
}

// production reads production's branch into the model.
func (r *projectResource) production(ctx context.Context, m *projectModel) error {
	bs, err := r.client.branches(ctx, m.ID.ValueInt64())
	if err != nil {
		return err
	}
	for _, b := range bs {
		if b.Stage == "production" {
			m.ProductionBranch = sameName(m.ProductionBranch, b.Name)
			m.ProductionBranchID = types.Int64Value(b.ID)
			m.ProductionOdooRev = odooRevision(m.ProductionOdooRev, &b)
		}
	}
	return nil
}

// fill sets what the platform says about the project. A dearer plan waiting for the bank's confirmation shows as
// asked for (it applies once paid), so Terraform doesn't ask for it again meanwhile.
func (m *projectModel) fill(p *Project) {
	m.ID = types.Int64Value(p.ID)
	m.Slug = types.StringValue(p.Slug)
	m.GitProvider = types.StringValue(p.GitProvider)
	if p.GitURL != nil {
		m.GitURL = sameName(m.GitURL, *p.GitURL)
	} else {
		m.GitURL = types.StringNull()
	}
	m.RepoOwner = sameName(m.RepoOwner, p.RepoOwner)
	m.RepoName = sameName(m.RepoName, p.RepoName)
	m.OdooVersion = types.StringValue(p.OdooVersion)
	if p.Edition != "" {
		m.Edition = types.StringValue(p.Edition)
	} else if m.Edition.IsUnknown() {
		m.Edition = types.StringValue("community")
	}
	m.OrganisationID = types.Int64PointerValue(p.OrganisationID)
	m.Isolation = types.StringValue(p.Isolation)
	m.Region = types.StringValue(p.Region)
	m.Location = types.StringPointerValue(p.Location)
	m.ProductionWorkers = types.Int64Value(p.ProductionWorkers)
	m.StagingBranches = types.Int64Value(p.MaxStagingBranches)
	m.StorageGB = types.Int64Value(p.StorageQuotaGB)
	if pp := p.PendingPlan; pp != nil {
		m.ProductionWorkers = types.Int64Value(pp.ProductionWorkers)
		m.StagingBranches = types.Int64Value(pp.StagingBranches)
		m.StorageGB = types.Int64Value(pp.StorageGB)
	}
	pushDefaults := PushDefaults{Dev: "new_build", Staging: "new_build"}
	if d := p.DefaultPushBehavior; d != nil {
		pushDefaults = *d
	}
	m.DevPushBehavior = types.StringValue(pushDefaults.Dev)
	m.StagingPushBehavior = types.StringValue(pushDefaults.Staging)
	m.RepoWebURL = types.StringValue(p.RepoWebURL)
	m.MonthlyPriceCents = types.Int64PointerValue(p.MonthlyPriceCents)
	m.ProductionURL = types.StringPointerValue(p.ProductionURL)
	m.PaymentURL = types.StringPointerValue(p.paymentURL())
}

// paymentWarning tells what waits for its payment (the bank's confirmation), with the payment provider's page.
func paymentWarning(diags *diag.Diagnostics, p *Project, what string) {
	url := p.paymentURL()
	if url == nil && !p.BillingHold && p.PendingPlan == nil {
		return
	}
	page := "the organisation's billing page (only its owners see the payment provider's page)"
	if url != nil {
		page = *url
	}
	consequence := "the dearer plan applies once it's paid (Terraform shows it as asked for meanwhile; if it's never " +
		"confirmed, the next plan shows the change again)"
	if p.PendingPlan != nil && p.PendingPlan.Moving {
		consequence = "its larger server isn't ordered; once it's paid, it is, production moves there once it's ready, " +
			"and the plan applies then (Terraform shows it as asked for meanwhile)"
	}
	if p.BillingHold {
		consequence = "the project waits, stopped, until it's paid (if it's never confirmed, the platform cancels it after " +
			"its grace period)"
	}
	diags.AddWarning(fmt.Sprintf("%s waits for your bank's confirmation", what),
		fmt.Sprintf("Your bank wants the payment confirmed (3-D Secure), or it's paid on the payment provider's page: "+
			"open %s to pay or confirm it. Until then %s. payment_confirmation_url has the page too.", page, consequence))
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	create := CreateProject{
		Slug:             plan.Slug.ValueString(),
		GitProvider:      plan.GitProvider.ValueString(),
		GitURL:           plan.GitURL.ValueString(),
		GitToken:         plan.GitToken.ValueString(),
		RepoOwner:        plan.RepoOwner.ValueString(),
		RepoName:         plan.RepoName.ValueString(),
		OdooVersion:      plan.OdooVersion.ValueString(),
		ProductionBranch: plan.ProductionBranch.ValueString(),
		Config: ProjectConfig{
			Isolation:         plan.Isolation.ValueString(),
			ProductionWorkers: plan.ProductionWorkers.ValueInt64(),
			StagingBranches:   plan.StagingBranches.ValueInt64(),
			StorageGB:         plan.StorageGB.ValueInt64(),
			Geo:               optional(plan.Geo),
			Location:          optional(plan.Location),
			Region:            optional(plan.Region),
		},
	}
	if known(plan.Edition) {
		create.Edition = plan.Edition.ValueString()
	}
	if !plan.OrganisationID.IsUnknown() {
		create.OrganisationID = plan.OrganisationID.ValueInt64Pointer()
	}
	p, err := r.client.CreateProject(ctx, create)
	if err != nil {
		resp.Diagnostics.AddError("Creating the project failed", err.Error())
		return
	}
	plannedDev, plannedStaging := plan.DevPushBehavior, plan.StagingPushBehavior
	plan.fill(p)
	planned := plan.ProductionOdooRev
	if err := r.production(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Reading the project's production branch failed", err.Error())
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	// Saved first, so a refused pin or setting leaves the project managed rather than orphaned.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	paymentWarning(&resp.Diagnostics, p, "The project's first payment")
	if pin := odooRevisionChange(planned, nil); pin != nil {
		b, err := r.client.UpdateBranch(ctx, plan.ProductionBranchID.ValueInt64(), UpdateBranch{OdooRevision: pin})
		if err != nil {
			resp.Diagnostics.AddError("Pinning production's Odoo commit failed", err.Error())
			return
		}
		plan.ProductionOdooRev = odooRevision(planned, b)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
	if change := pushDefaultsChange(plannedDev, plannedStaging, &plan); change != nil {
		d, err := r.client.SetPushDefaults(ctx, plan.ID.ValueInt64(), *change)
		if err != nil {
			resp.Diagnostics.AddError("Setting what a push does on new branches failed", err.Error())
			return
		}
		plan.DevPushBehavior, plan.StagingPushBehavior = types.StringValue(d.Dev), types.StringValue(d.Staging)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

// pushDefaultsChange is the push-defaults change that brings `current` to the configured values (nil: none).
func pushDefaultsChange(dev, staging types.String, current *projectModel) *PushDefaults {
	var change PushDefaults
	if known(dev) && dev.ValueString() != current.DevPushBehavior.ValueString() {
		change.Dev = dev.ValueString()
	}
	if known(staging) && staging.ValueString() != current.StagingPushBehavior.ValueString() {
		change.Staging = staging.ValueString()
	}
	if change.Dev == "" && change.Staging == "" {
		return nil
	}
	return &change
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.Project(ctx, state.ID.ValueInt64(), "")
	if IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the project failed", err.Error())
		return
	}
	state.fill(p)
	// Production's branch (imported projects) and its Odoo pin, which may have changed elsewhere.
	if err := r.production(ctx, &state); err != nil {
		resp.Diagnostics.AddError("Reading the project's production branch failed", err.Error())
		return
	}
	if state.DeletionProtection.IsNull() {
		state.DeletionProtection = types.BoolValue(true)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// keepCurrent records the project as the platform has it after a failed change (rather than as planned), so the
// next plan shows what's still to do.
func (r *projectResource) keepCurrent(ctx context.Context, state projectModel, resp *resource.UpdateResponse) {
	if p, err := r.client.Project(ctx, state.ID.ValueInt64(), ""); err == nil {
		state.fill(p)
		_ = r.production(ctx, &state)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Values that weren't known when planning: what can't change in place is refused before anything changes.
	if refused := fixedChanges(&plan, &state); refused.HasError() {
		resp.Diagnostics.Append(refused...)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	id := state.ID.ValueInt64()
	if !plan.ProductionWorkers.Equal(state.ProductionWorkers) || !plan.StagingBranches.Equal(state.StagingBranches) ||
		!plan.StorageGB.Equal(state.StorageGB) {
		changed, err := r.client.ChangePlan(ctx, id, PlanChange{
			ProductionWorkers: plan.ProductionWorkers.ValueInt64(),
			StagingBranches:   plan.StagingBranches.ValueInt64(),
			StorageGB:         plan.StorageGB.ValueInt64(),
		})
		if err != nil {
			resp.Diagnostics.AddError("Changing the plan failed", err.Error())
			r.keepCurrent(ctx, state, resp)
			return
		}
		if changed.RedeployNeeded {
			resp.Diagnostics.AddWarning("Production keeps its current workers until its next build",
				"Redeploy production (the dashboard's Redeploy button) for the new number of workers to take effect.")
		}
	}
	if known(plan.Edition) && plan.Edition.ValueString() != state.Edition.ValueString() {
		if err := r.client.SetEdition(ctx, id, plan.Edition.ValueString()); err != nil {
			resp.Diagnostics.AddError("Changing the Odoo edition failed", err.Error())
			r.keepCurrent(ctx, state, resp)
			return
		}
	}
	if !plan.GitToken.Equal(state.GitToken) && !plan.GitToken.IsNull() {
		if err := r.client.SetRepositoryToken(ctx, id, plan.GitToken.ValueString()); err != nil {
			resp.Diagnostics.AddError("Replacing the repository's access token failed", err.Error())
			r.keepCurrent(ctx, state, resp)
			return
		}
	}
	if change := pushDefaultsChange(plan.DevPushBehavior, plan.StagingPushBehavior, &state); change != nil {
		if _, err := r.client.SetPushDefaults(ctx, id, *change); err != nil {
			resp.Diagnostics.AddError("Changing what a push does on new branches failed", err.Error())
			r.keepCurrent(ctx, state, resp)
			return
		}
	}
	if pin := odooRevisionChange(plan.ProductionOdooRev, &state.ProductionOdooRev); pin != nil {
		if _, err := r.client.UpdateBranch(ctx, state.ProductionBranchID.ValueInt64(), UpdateBranch{OdooRevision: pin}); err != nil {
			resp.Diagnostics.AddError("Pinning production's Odoo commit failed", err.Error())
			r.keepCurrent(ctx, state, resp)
			return
		}
	}
	p, err := r.client.Project(ctx, id, "")
	if err != nil {
		resp.Diagnostics.AddError("Reading the project failed", err.Error())
		return
	}
	plan.fill(p)
	if err := r.production(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Reading the project's production branch failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	switch {
	case p.PendingPlan != nil && p.PendingPlan.Moving && p.PendingPlan.State != "waiting_payment":
		resp.Diagnostics.AddWarning(movingWarning())
	case p.PendingPlan != nil:
		paymentWarning(&resp.Diagnostics, p, "The plan change")
	}
}

// movingWarning tells that a plan change waits for the larger server ordered for it (it didn't fit on the project's).
func movingWarning() (string, string) {
	return "The plan change waits for a larger server",
		"The plan doesn't fit on the project's server, so a larger one is being set up for it in the same city. Production " +
			"keeps running meanwhile, then moves there with a short pause, and the plan applies once it runs there. " +
			"Terraform shows the plan as asked for meanwhile; if no server can be had, what was paid is credit and the " +
			"next plan shows the change again."
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.DeletionProtection.ValueBool() {
		resp.Diagnostics.AddError("The project is protected from deletion",
			fmt.Sprintf("Deleting %s deletes production's database and files. Set deletion_protection = false and apply "+
				"first if that's intended.", state.Slug.ValueString()))
		return
	}
	err := r.client.DeleteProject(ctx, state.ID.ValueInt64(), state.Slug.ValueString())
	if err != nil && !IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting the project failed", err.Error())
	}
}

// ImportState takes the project's id or slug.
func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		p, err := r.client.Project(ctx, 0, req.ID)
		if err != nil {
			resp.Diagnostics.AddError("Importing the project failed", err.Error())
			return
		}
		id = p.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deletion_protection"), true)...)
}
