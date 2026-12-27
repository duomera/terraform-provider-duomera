package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// planString runs a string plan modifier from `state` to `plan` (a nil state: the resource is being created).
func planString(m planmodifier.String, state *types.String, plan types.String) planmodifier.StringResponse {
	req := planmodifier.StringRequest{Path: path.Root("region"), PlanValue: plan, ConfigValue: plan}
	if state != nil {
		req.State = tfsdk.State{Raw: tftypes.NewValue(tftypes.String, "exists")}
		req.StateValue = *state
	} else {
		req.State = tfsdk.State{Raw: tftypes.NewValue(tftypes.String, nil)}
		req.StateValue = types.StringNull()
	}
	resp := planmodifier.StringResponse{PlanValue: plan}
	m.PlanModifyString(context.Background(), req, &resp)
	return resp
}

func TestRefuseChangeRefusesAtPlanTimeInsteadOfReplacing(t *testing.T) {
	m := refuseChange(fixedRegion, func(a, b string) bool { return a == b })
	fsn := types.StringValue("fsn1")
	resp := planString(m, &fsn, types.StringValue("hel1"))
	if !resp.Diagnostics.HasError() {
		t.Fatal("a region change must be refused")
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, "deletes production's database") || !strings.Contains(detail, "support") {
		t.Fatalf("the refusal says why and what to do instead: %s", detail)
	}
	if resp.RequiresReplace {
		t.Fatal("never a replacement")
	}
	for name, c := range map[string]struct {
		state *types.String
		plan  types.String
	}{
		"same value":           {&fsn, types.StringValue("fsn1")},
		"a new project":        {nil, types.StringValue("hel1")},
		"not known yet":        {&fsn, types.StringUnknown()},
		"removed from config":  {&fsn, types.StringNull()},
		"unknown in the state": {ptr(types.StringNull()), types.StringValue("hel1")},
	} {
		if resp := planString(m, c.state, c.plan); resp.Diagnostics.HasError() {
			t.Errorf("%s: refused: %v", name, resp.Diagnostics)
		}
	}
	owner := refuseChange(fixedRepository, sameSpelling)
	acme := types.StringValue("acme")
	if resp := planString(owner, &acme, types.StringValue("ACME/")); resp.Diagnostics.HasError() {
		t.Error("another spelling of the same name passes")
	}
}

func TestEnterpriseNeverGoesBackToCommunity(t *testing.T) {
	enterprise, community := types.StringValue("enterprise"), types.StringValue("community")
	if resp := planString(refuseBackToCommunity(), &enterprise, community); !resp.Diagnostics.HasError() {
		t.Error("enterprise → community is refused")
	}
	if resp := planString(refuseBackToCommunity(), &community, enterprise); resp.Diagnostics.HasError() {
		t.Error("community → enterprise changes in place")
	}
}

func ptr[T any](v T) *T { return &v }

func TestFixedChangesCatchWhatWasUnknownWhenPlanning(t *testing.T) {
	state := projectModel{
		Slug: types.StringValue("acme"), GitProvider: types.StringValue("gitea"), RepoOwner: types.StringValue("acme"),
		RepoName: types.StringValue("erp"), OdooVersion: types.StringValue("18.0"), ProductionBranch: types.StringValue("main"),
		Isolation: types.StringValue("container"), Region: types.StringValue("fsn1"), Geo: types.StringValue("europe"),
		Edition: types.StringValue("community"), GitURL: types.StringNull(),
	}
	plan := state
	if d := fixedChanges(&plan, &state); d.HasError() {
		t.Fatalf("nothing changed: %v", d)
	}
	plan.RepoOwner = types.StringValue("ACME")
	plan.Geo = types.StringNull()
	if d := fixedChanges(&plan, &state); d.HasError() {
		t.Fatalf("a respelling and geo removed change in place: %v", d)
	}
	plan.RepoName, plan.Isolation = types.StringValue("crm"), types.StringValue("dedicated")
	d := fixedChanges(&plan, &state)
	if len(d.Errors()) != 2 {
		t.Fatalf("the repository and the isolation are refused: %v", d)
	}
}

func TestAnotherOrganisationIsRefusedAndSaysWhereToMoveTheProject(t *testing.T) {
	plan := func(state, to types.Int64, exists bool) planmodifier.Int64Response {
		req := planmodifier.Int64Request{Path: path.Root("organisation_id"), StateValue: state, PlanValue: to, ConfigValue: to}
		req.State = tfsdk.State{Raw: tftypes.NewValue(tftypes.String, nil)}
		if exists {
			req.State = tfsdk.State{Raw: tftypes.NewValue(tftypes.String, "exists")}
		}
		resp := planmodifier.Int64Response{PlanValue: to}
		refuseMove().PlanModifyInt64(context.Background(), req, &resp)
		return resp
	}
	five, nine := types.Int64Value(5), types.Int64Value(9)
	refused := plan(five, nine, true)
	if !refused.Diagnostics.HasError() || refused.RequiresReplace {
		t.Fatalf("refused, never a replacement: %+v", refused)
	}
	if why := refused.Diagnostics.Errors()[0].Detail(); !strings.Contains(why, "Danger zone") {
		t.Errorf("says where to move it: %s", why)
	}
	for name, r := range map[string]planmodifier.Int64Response{
		"the same organisation": plan(five, five, true),
		"a new project":         plan(types.Int64Null(), nine, false),
		"not known yet":         plan(five, types.Int64Unknown(), true),
		"removed from config":   plan(five, types.Int64Null(), true),
	} {
		if r.Diagnostics.HasError() {
			t.Errorf("%s: refused: %v", name, r.Diagnostics)
		}
	}
	// Known only while applying: checked again there.
	state := projectModel{OrganisationID: five}
	if d := fixedChanges(&projectModel{OrganisationID: nine}, &state); len(d.Errors()) != 1 {
		t.Errorf("refused when applying too: %v", d)
	}
}

func TestPushDefaultsChangeOnlyWhatIsConfiguredAndDifferent(t *testing.T) {
	current := projectModel{DevPushBehavior: types.StringValue("new_build"), StagingPushBehavior: types.StringValue("new_build")}
	if c := pushDefaultsChange(types.StringUnknown(), types.StringValue("new_build"), &current); c != nil {
		t.Errorf("nothing to change: %v", c)
	}
	c := pushDefaultsChange(types.StringValue("nothing"), types.StringNull(), &current)
	if c == nil || c.Dev != "nothing" || c.Staging != "" {
		t.Errorf("development only: %v", c)
	}
}

func TestAPendingPlanShowsAsAskedForWithItsPage(t *testing.T) {
	url := "https://invoice.stripe.test/i/1"
	price := int64(2900)
	p := Project{
		ID: 7, Slug: "acme", ProductionWorkers: 1, MaxStagingBranches: 1, StorageQuotaGB: 10, MonthlyPriceCents: &price,
		PendingPlan:         &PendingPlan{ProductionWorkers: 2, StagingBranches: 1, StorageGB: 20, ConfirmURL: &url},
		DefaultPushBehavior: &PushDefaults{Dev: "nothing", Staging: "update"},
	}
	var m projectModel
	m.fill(&p)
	if m.ProductionWorkers.ValueInt64() != 2 || m.StorageGB.ValueInt64() != 20 || m.PaymentURL.ValueString() != url {
		t.Errorf("the plan asked for and Stripe's page: %+v", m)
	}
	if m.MonthlyPriceCents.ValueInt64() != price {
		t.Error("the price is today's until it's paid")
	}
	if m.DevPushBehavior.ValueString() != "nothing" || m.StagingPushBehavior.ValueString() != "update" {
		t.Error("push defaults read back")
	}
	p.PendingPlan = nil
	m.fill(&p)
	if !m.PaymentURL.IsNull() || m.ProductionWorkers.ValueInt64() != 1 {
		t.Errorf("nothing waits: %+v", m)
	}
}

func TestAPlanMovingToALargerServerShowsAsAskedForAndSaysSo(t *testing.T) {
	p := Project{ID: 7, Slug: "acme", ProductionWorkers: 1, MaxStagingBranches: 1, StorageQuotaGB: 10,
		PendingPlan: &PendingPlan{ProductionWorkers: 2, StagingBranches: 2, StorageGB: 25, Moving: true, State: "booting"}}
	var m projectModel
	m.fill(&p)
	if m.ProductionWorkers.ValueInt64() != 2 || m.StorageGB.ValueInt64() != 25 || !m.PaymentURL.IsNull() {
		t.Errorf("the plan asked for, no page to pay: %+v", m)
	}
	summary, detail := movingWarning()
	if summary != "The plan change waits for a larger server" || !strings.Contains(detail, "moves there with a short pause") {
		t.Errorf("said so: %q %q", summary, detail)
	}
}
