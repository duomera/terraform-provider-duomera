package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client calls the platform's API with a personal API token (`Authorization: Bearer duomera_…`).
type Client struct {
	base      string
	token     string
	http      *http.Client
	userAgent string
}

// APIError is the API's answer to a refused request: its status and `{"error": "…"}` message.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the platform answered %d", e.Status)
	}
	return fmt.Sprintf("the platform answered %d: %s", e.Status, e.Message)
}

// IsNotFound says whether err is the API's 404.
func IsNotFound(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == http.StatusNotFound
}

func NewClient(base, token, version string) *Client {
	return &Client{
		base:      strings.TrimRight(base, "/"),
		token:     token,
		http:      &http.Client{Timeout: 2 * time.Minute},
		userAgent: "terraform-provider-duomera/" + version,
	}
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var answer struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &answer)
		if answer.Error == "" && len(raw) > 0 && len(raw) < 300 {
			answer.Error = strings.TrimSpace(string(raw))
		}
		return &APIError{Status: res.StatusCode, Message: answer.Error}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// ---------------------------------------------------------------- projects

type ProjectConfig struct {
	Isolation         string  `json:"isolation"`
	ProductionWorkers int64   `json:"production_workers"`
	StagingBranches   int64   `json:"staging_branches"`
	StorageGB         int64   `json:"storage_gb"`
	Geo               *string `json:"geo"`
	// A city's key (paris-fr): the cheapest provider and zone there. Overrides Geo; Region overrides it.
	Location *string `json:"location,omitempty"`
	Region   *string `json:"region"`
}

type CreateProject struct {
	Slug             string        `json:"slug"`
	GitProvider      string        `json:"git_provider,omitempty"`
	GitURL           string        `json:"git_url,omitempty"`
	GitToken         string        `json:"git_token,omitempty"`
	RepoOwner        string        `json:"repo_owner"`
	RepoName         string        `json:"repo_name"`
	OdooVersion      string        `json:"odoo_version"`
	ProductionBranch string        `json:"production_branch"`
	Config           ProjectConfig `json:"config"`
	OrganisationID   *int64        `json:"organisation_id,omitempty"`
	// community (the platform's default) or enterprise.
	Edition string `json:"edition,omitempty"`
}

// PushDefaults is what a push does on a project's new branches, per stage: new_build, update or nothing.
type PushDefaults struct {
	Dev     string `json:"dev,omitempty"`
	Staging string `json:"staging,omitempty"`
}

// PendingPlan is a dearer plan waiting for its payment to be confirmed with the bank (3-D Secure).
type PendingPlan struct {
	ProductionWorkers int64 `json:"production_workers"`
	StagingBranches   int64 `json:"staging_branches"`
	StorageGB         int64 `json:"storage_gb"`
	// The payment provider's page to pay or confirm it (the organisation's owners only).
	ConfirmURL *string `json:"confirm_url"`
	// It doesn't fit on the project's server: it waits for a larger one ordered for it in the same city, production
	// moving there once it's ready, then it applies (platforms from before it: absent). State is its order's
	// (`waiting_payment` while its payment waits).
	Moving bool   `json:"moving"`
	State  string `json:"state"`
}

type Project struct {
	ID          int64   `json:"id"`
	Slug        string  `json:"slug"`
	GitProvider string  `json:"git_provider"`
	GitURL      *string `json:"git_url"`
	RepoOwner   string  `json:"repo_owner"`
	RepoName    string  `json:"repo_name"`
	RepoWebURL  string  `json:"repo_web_url"`
	OdooVersion string  `json:"odoo_version"`
	Edition     string  `json:"edition"`
	Region      string  `json:"region"`
	// Where it runs as a location (paris-fr), from its region; null for a region the platform can't place.
	Location           *string `json:"location"`
	Isolation          string  `json:"isolation"`
	MonthlyPriceCents  *int64  `json:"monthly_price_cents"`
	ProductionWorkers  int64   `json:"production_workers"`
	MaxStagingBranches int64   `json:"max_staging_branches"`
	StorageQuotaGB     int64   `json:"storage_quota_gb"`
	OrganisationID     *int64  `json:"organisation_id"`
	ProductionURL      *string `json:"production_url"`
	// Waiting, stopped, for its first payment (or its move to another organisation) to be paid or confirmed with the
	// bank: the payment provider's page (the organisation's owners only).
	BillingHold    bool    `json:"billing_hold"`
	BillingHoldURL *string `json:"billing_hold_url"`
	// A dearer plan waiting for its payment's confirmation (platforms from before it: absent).
	PendingPlan         *PendingPlan  `json:"pending_plan"`
	DefaultPushBehavior *PushDefaults `json:"default_push_behavior"`
}

// paymentURL is the payment provider's page for a payment of the project that waits, if one does.
func (p *Project) paymentURL() *string {
	if p.BillingHoldURL != nil {
		return p.BillingHoldURL
	}
	if p.PendingPlan != nil {
		return p.PendingPlan.ConfirmURL
	}
	return nil
}

func (c *Client) CreateProject(ctx context.Context, req CreateProject) (*Project, error) {
	var p Project
	return &p, c.do(ctx, http.MethodPost, "/v1/projects", req, &p)
}

func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var ps []Project
	return ps, c.do(ctx, http.MethodGet, "/v1/projects", nil, &ps)
}

// Project finds a project by id, or by slug when `slug` isn't empty. A missing one is a 404 APIError.
func (c *Client) Project(ctx context.Context, id int64, slug string) (*Project, error) {
	ps, err := c.Projects(ctx)
	if err != nil {
		return nil, err
	}
	for i := range ps {
		if (slug == "" && ps[i].ID == id) || (slug != "" && ps[i].Slug == slug) {
			return &ps[i], nil
		}
	}
	return nil, &APIError{Status: http.StatusNotFound, Message: "no such project (or this token can't see it)"}
}

type PlanChange struct {
	ProductionWorkers int64 `json:"production_workers"`
	StagingBranches   int64 `json:"staging_branches"`
	StorageGB         int64 `json:"storage_gb"`
}

// PlanChanged is the platform's answer to a plan change.
type PlanChanged struct {
	MonthlyPriceCents int64 `json:"monthly_price_cents"`
	// Production keeps its current workers until its next build.
	RedeployNeeded bool `json:"redeploy_needed"`
	// A dearer plan waiting for its payment (the bank's confirmation, 3-D Secure) on the provider's page ConfirmURL.
	Pending    bool    `json:"pending"`
	ConfirmURL *string `json:"confirm_url"`
}

func (c *Client) ChangePlan(ctx context.Context, projectID int64, change PlanChange) (*PlanChanged, error) {
	var out PlanChanged
	return &out, c.do(ctx, http.MethodPatch, fmt.Sprintf("/v1/projects/%d/plan", projectID), change, &out)
}

// SetEdition switches a project to Odoo Enterprise (the platform refuses going back to Community).
func (c *Client) SetEdition(ctx context.Context, projectID int64, edition string) error {
	return c.do(ctx, http.MethodPatch, fmt.Sprintf("/v1/projects/%d/edition", projectID), map[string]string{"edition": edition}, nil)
}

// SetPushDefaults changes what a push does on the project's new branches (the stages given).
func (c *Client) SetPushDefaults(ctx context.Context, projectID int64, d PushDefaults) (*PushDefaults, error) {
	var out PushDefaults
	return &out, c.do(ctx, http.MethodPut, fmt.Sprintf("/v1/projects/%d/push-defaults", projectID), d, &out)
}

// GetPushDefaults reads what a push does on the project's new branches.
func (c *Client) GetPushDefaults(ctx context.Context, projectID int64) (*PushDefaults, error) {
	var out PushDefaults
	return &out, c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/projects/%d/push-defaults", projectID), nil, &out)
}

func (c *Client) SetRepositoryToken(ctx context.Context, projectID int64, token string) error {
	return c.do(ctx, http.MethodPut, fmt.Sprintf("/v1/projects/%d/repository-token", projectID), map[string]string{"token": token}, nil)
}

func (c *Client) DeleteProject(ctx context.Context, projectID int64, slug string) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/projects/%d", projectID), map[string]string{"confirm": slug}, nil)
}

// ---------------------------------------------------------------- branches

type Branch struct {
	ID           int64             `json:"id"`
	ProjectID    int64             `json:"project_id"`
	Name         string            `json:"name"`
	Stage        string            `json:"stage"`
	PushBehavior string            `json:"push_behavior"`
	OdooConf     map[string]string `json:"odoo_conf"`
	// The Odoo commit its builds run; nil: the latest (the platform's daily snapshot).
	OdooRevision *string `json:"odoo_revision"`
	// Tests on its builds while it's a staging branch (nil: a platform from before the setting, so none).
	StagingTests *StagingTests `json:"staging_tests"`
}

// StagingTests is a staging branch's tests: mode off, all or custom (the tests Tags selects).
type StagingTests struct {
	Mode string  `json:"mode"`
	Tags *string `json:"tags"`
}

type UpdateBranch struct {
	Stage        *string            `json:"stage,omitempty"`
	PushBehavior *string            `json:"push_behavior,omitempty"`
	OdooConf     *map[string]string `json:"odoo_conf,omitempty"`
	// A commit id, or "latest".
	OdooRevision *string `json:"odoo_revision,omitempty"`
	// Staging branches only (the platform refuses it on others).
	StagingTests *StagingTests `json:"staging_tests,omitempty"`
}

// stagingTests is a branch's tests setting as Terraform shows it: its mode and tags (tags kept as configured when the
// platform only trimmed them).
func stagingTests(currentTags types.String, b *Branch) (types.String, types.String) {
	mode, tags := "off", (*string)(nil)
	if b.StagingTests != nil {
		mode, tags = b.StagingTests.Mode, b.StagingTests.Tags
	}
	if tags != nil && !currentTags.IsNull() && !currentTags.IsUnknown() && strings.TrimSpace(currentTags.ValueString()) == *tags {
		return types.StringValue(mode), currentTags
	}
	return types.StringValue(mode), types.StringPointerValue(tags)
}

// stagingTestsChange is the staging_tests to send to bring a branch from `from` (nil: just created, so off) to
// `to`'s mode and tags; nil when nothing changes. What isn't configured stays as it is.
func stagingTestsChange(toMode, toTags types.String, fromMode, fromTags *types.String) *StagingTests {
	known := func(v types.String) bool { return !v.IsNull() && !v.IsUnknown() }
	mode, tags := "off", (*string)(nil)
	if fromMode != nil && known(*fromMode) {
		mode = fromMode.ValueString()
	}
	if fromTags != nil && known(*fromTags) {
		tags = fromTags.ValueStringPointer()
	}
	current := StagingTests{Mode: mode, Tags: tags}
	if known(toMode) {
		mode = toMode.ValueString()
	}
	if known(toTags) {
		tags = toTags.ValueStringPointer()
	}
	sameTags := (tags == nil) == (current.Tags == nil) && (tags == nil || strings.TrimSpace(*tags) == *current.Tags)
	if mode == current.Mode && sameTags {
		return nil
	}
	return &StagingTests{Mode: mode, Tags: tags}
}

// odooRevision is a branch's Odoo commit as Terraform shows it: its id, or "latest" (kept as configured when the
// platform spells it differently).
func odooRevision(current types.String, b *Branch) types.String {
	v := "latest"
	if b.OdooRevision != nil {
		v = *b.OdooRevision
	}
	return sameName(current, v)
}

// odooRevisionChange is the odoo_revision to send when `to` differs from `from` (nil: a new branch, which follows the
// latest already).
func odooRevisionChange(to types.String, from *types.String) *string {
	if to.IsUnknown() || to.IsNull() {
		return nil
	}
	current := "latest"
	if from != nil && !from.IsNull() && !from.IsUnknown() {
		current = from.ValueString()
	}
	if sameSpelling(to.ValueString(), current) {
		return nil
	}
	return optional(to)
}

// odooRevisionDescription documents the attribute.
const odooRevisionDescription = "The Odoo commit its builds run, from its next build: a full commit id of the project's " +
	"Odoo version (`duomera odoo-commits <version>` lists the platform's snapshots), or `latest` (the default) to follow " +
	"the platform's daily snapshot. Removing it from the configuration leaves the branch as it is."

func (c *Client) AddBranch(ctx context.Context, projectID int64, name, stage string) (*Branch, error) {
	var b Branch
	return &b, c.do(ctx, http.MethodPost, fmt.Sprintf("/v1/projects/%d/branches", projectID), map[string]string{"name": name, "stage": stage}, &b)
}

func (c *Client) branches(ctx context.Context, projectID int64) ([]Branch, error) {
	var bs []Branch
	return bs, c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/projects/%d/branches", projectID), nil, &bs)
}

// Branch finds a project's branch by id, or by name when `name` isn't empty.
func (c *Client) Branch(ctx context.Context, projectID, id int64, name string) (*Branch, error) {
	bs, err := c.branches(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for i := range bs {
		if (name == "" && bs[i].ID == id) || (name != "" && bs[i].Name == name) {
			return &bs[i], nil
		}
	}
	return nil, &APIError{Status: http.StatusNotFound, Message: "no such branch"}
}

func (c *Client) UpdateBranch(ctx context.Context, branchID int64, change UpdateBranch) (*Branch, error) {
	var b Branch
	return &b, c.do(ctx, http.MethodPatch, fmt.Sprintf("/v1/branches/%d", branchID), change, &b)
}

func (c *Client) DeleteBranch(ctx context.Context, branchID int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/branches/%d", branchID), nil, nil)
}

// ---------------------------------------------------------------- domains

type Domain struct {
	ID                int64   `json:"id"`
	Hostname          string  `json:"hostname"`
	VerifiedAt        *string `json:"verified_at"`
	CertStatus        string  `json:"cert_status"`
	IsPrimary         bool    `json:"is_primary"`
	VerificationToken string  `json:"verification_token"`
}

type Domains struct {
	Target  *string  `json:"target"`
	Domains []Domain `json:"domains"`
}

func (c *Client) AddDomain(ctx context.Context, projectID int64, hostname string) (*Domain, error) {
	var d Domain
	return &d, c.do(ctx, http.MethodPost, fmt.Sprintf("/v1/projects/%d/domains", projectID), map[string]string{"hostname": hostname}, &d)
}

func (c *Client) Domains(ctx context.Context, projectID int64) (*Domains, error) {
	var ds Domains
	return &ds, c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/projects/%d/domains", projectID), nil, &ds)
}

func (c *Client) SetPrimaryDomain(ctx context.Context, projectID, domainID int64, primary bool) error {
	return c.do(ctx, http.MethodPatch, fmt.Sprintf("/v1/projects/%d/domains/%d", projectID, domainID), map[string]bool{"primary": primary}, nil)
}

func (c *Client) RemoveDomain(ctx context.Context, projectID, domainID int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/projects/%d/domains/%d", projectID, domainID), nil, nil)
}

// ---------------------------------------------------------------- environment variables

type EnvVar struct {
	Name      string `json:"name"`
	UpdatedAt string `json:"updated_at"`
}

func (c *Client) EnvVars(ctx context.Context, branchID int64) ([]EnvVar, error) {
	var vs []EnvVar
	return vs, c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/branches/%d/env", branchID), nil, &vs)
}

func (c *Client) SetEnvVar(ctx context.Context, branchID int64, name, value string) error {
	return c.do(ctx, http.MethodPut, fmt.Sprintf("/v1/branches/%d/env/%s", branchID, url.PathEscape(name)), map[string]string{"value": value}, nil)
}

func (c *Client) RemoveEnvVar(ctx context.Context, branchID int64, name string) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/branches/%d/env/%s", branchID, url.PathEscape(name)), nil, nil)
}

// StageEnvVars are a stage's variables (on the project): every branch of the stage gets them, under its own.
func (c *Client) StageEnvVars(ctx context.Context, projectID int64, stage string) ([]EnvVar, error) {
	var vs []EnvVar
	return vs, c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/projects/%d/env/%s", projectID, url.PathEscape(stage)), nil, &vs)
}

func (c *Client) SetStageEnvVar(ctx context.Context, projectID int64, stage, name, value string) error {
	return c.do(ctx, http.MethodPut, fmt.Sprintf("/v1/projects/%d/env/%s/%s", projectID, url.PathEscape(stage), url.PathEscape(name)), map[string]string{"value": value}, nil)
}

func (c *Client) RemoveStageEnvVar(ctx context.Context, projectID int64, stage, name string) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/projects/%d/env/%s/%s", projectID, url.PathEscape(stage), url.PathEscape(name)), nil, nil)
}

// splitID splits an import id `a/b` whose first part is a number.
func splitID(id string) (int64, string, error) {
	first, rest, ok := strings.Cut(id, "/")
	n, err := strconv.ParseInt(first, 10, 64)
	if !ok || err != nil || rest == "" {
		return 0, "", fmt.Errorf("expected <number>/<name>, got %q", id)
	}
	return n, rest, nil
}
