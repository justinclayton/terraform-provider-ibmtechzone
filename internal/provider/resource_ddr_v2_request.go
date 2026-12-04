package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/shoootyou-ext/terraform-provider-ibmtechzone/internal/techzone"
)

var _ resource.Resource = &ddrV2RequestResource{}

type ddrV2RequestResource struct {
	pd *providerData
}

type ddrV2RequestModel struct {
	ID                         types.String `tfsdk:"id"`
	Name                       types.String `tfsdk:"name"`
	CollectionID               types.String `tfsdk:"collection_id"`
	PlatformID                 types.String `tfsdk:"platform_id"`
	Owner                      types.String `tfsdk:"owner"`
	Purpose                    types.String `tfsdk:"purpose"`
	OpportunityID              types.String `tfsdk:"opportunity_id"`
	AccountPool                types.String `tfsdk:"account_pool"`
	AdditionalAccountUsers     types.String `tfsdk:"additional_account_users"`
	HCPOrg                     types.String `tfsdk:"hcp_org"`
	HCPProject                 types.String `tfsdk:"hcp_project"`
	Template                   types.String `tfsdk:"template"`
	DurationDays               types.Int64  `tfsdk:"duration_days"`
	TimeoutMinutes             types.Int64  `tfsdk:"timeout_minutes"`
	AllowUnverifiedReclamation types.Bool   `tfsdk:"allow_unverified_reclamation"`
	Status                     types.String `tfsdk:"status"`
	EnvironmentStatus          types.String `tfsdk:"environment_status"`
	StartDate                  types.String `tfsdk:"start_date"`
	EndDate                    types.String `tfsdk:"end_date"`
	AWSConsoleURL              types.String `tfsdk:"aws_console_url"`
	RoleARN                    types.String `tfsdk:"ddr_tfc_role_arn"`
	HostedZoneName             types.String `tfsdk:"ddr_hosted_zone_name"`
}

func NewDDRV2RequestResource() resource.Resource { return &ddrV2RequestResource{} }

func (r *ddrV2RequestResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ddr_v2_request"
}

func (r *ddrV2RequestResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	identity := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, MarkdownDescription: description,
			Validators:    []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty")},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	additionalUsers := identity("Additional account user emails; may be empty.")
	additionalUsers.Validators = nil
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a new DDR AWS V2 request. It does not migrate legacy reservations.",
		Attributes: map[string]schema.Attribute{
			"id":                       schema.StringAttribute{Computed: true},
			"name":                     identity("Request name."),
			"collection_id":            identity("TechZone collection ID."),
			"platform_id":              identity("V2 platform ID."),
			"owner":                    identity("TechZone request owner email."),
			"purpose":                  identity("Request purpose."),
			"opportunity_id":           identity("Salesforce opportunity ID."),
			"account_pool":             identity("AWS account pool."),
			"additional_account_users": additionalUsers,
			"hcp_org":                  identity("HCP Terraform organization."),
			"hcp_project":              identity("HCP Terraform project."),
			"template":                 identity("V2 AWS pattern and request method."),
			"duration_days": schema.Int64Attribute{Required: true,
				Validators:    []validator.Int64{int64validator.Between(1, 365)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
			"timeout_minutes":              schema.Int64Attribute{Required: true, Validators: []validator.Int64{int64validator.Between(1, 1440)}},
			"allow_unverified_reclamation": schema.BoolAttribute{Required: true},
			"status":                       schema.StringAttribute{Computed: true},
			"environment_status":           schema.StringAttribute{Computed: true},
			"start_date":                   schema.StringAttribute{Computed: true},
			"end_date":                     schema.StringAttribute{Computed: true},
			"aws_console_url":              schema.StringAttribute{Computed: true, Sensitive: true},
			"ddr_tfc_role_arn":             schema.StringAttribute{Computed: true, Sensitive: true},
			"ddr_hosted_zone_name":         schema.StringAttribute{Computed: true, Sensitive: true},
		},
	}
}

func (r *ddrV2RequestResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	var ok bool
	r.pd, ok = req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "Expected TechZone provider configuration.")
	}
}

func ddrVariable(name, value, kind, label string, group, weight int, required bool) json.RawMessage {
	options := []any{}
	defaultValue := ""
	if name == "account_pool" {
		options = append(options, map[string]string{"value": value, "label": value})
		defaultValue = value
	}
	item := map[string]any{
		"id": name, "name": name, "value": value, "default": defaultValue,
		"type": kind, "label": label, "options": options, "widget": kind,
		"group": group, "weight": weight, "acl": map[string]any{},
	}
	if required {
		item["required"] = true
	}
	result, _ := json.Marshal(item)
	return result
}

func (r *ddrV2RequestResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.pd == nil || r.pd.Client == nil {
		resp.Diagnostics.AddError("Provider not configured", "Configure a TechZone API key.")
		return
	}
	var state ddrV2RequestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.DurationDays.ValueInt64() < 1 || state.DurationDays.ValueInt64() > 365 ||
		state.TimeoutMinutes.ValueInt64() < 1 || state.TimeoutMinutes.ValueInt64() > 1440 {
		resp.Diagnostics.AddError("Invalid request timing", "duration_days must be 1–365 and timeout_minutes must be 1–1440.")
		return
	}
	start := time.Now().UTC().Truncate(time.Minute).Add(time.Minute)
	input := techzone.DDRV2RequestInput{
		Name: state.Name.ValueString(), Description: state.Name.ValueString(),
		CollectionID: state.CollectionID.ValueString(), PlatformID: state.PlatformID.ValueString(),
		Owner: state.Owner.ValueString(), Purpose: state.Purpose.ValueString(),
		OpportunityIDs: []string{state.OpportunityID.ValueString()},
		CloudAccount:   "any", Datacenter: "any", Geo: "any", Region: "any",
		PatternName: state.Template.ValueString(), RequestMethod: state.Template.ValueString(), Template: state.Template.ValueString(),
		Start: start, End: start.Add(time.Duration(state.DurationDays.ValueInt64()) * 24 * time.Hour),
		UserVariables: []json.RawMessage{
			ddrVariable("account_pool", state.AccountPool.ValueString(), "select-single", "Account Pool", 1, 1, false),
			ddrVariable("additional_account_users", state.AdditionalAccountUsers.ValueString(), "text-area", "Additional Account Users (comma-delimited emails)", 1, 2, false),
			ddrVariable("hcp_org", state.HCPOrg.ValueString(), "text-input", "HCP Terraform Organization", 3, 1, true),
			ddrVariable("hcp_project", state.HCPProject.ValueString(), "text-input", "HCP Terraform Project", 3, 2, true),
		},
	}
	id, err := r.pd.Client.CreateDDRV2Request(ctx, input)
	if err != nil {
		resp.Diagnostics.AddError("V2 request creation failed", err.Error())
		return
	}
	state.ID = types.StringValue(id)
	state.Status = types.StringValue("initialize")
	state.EnvironmentStatus, state.StartDate, state.EndDate = types.StringNull(), types.StringNull(), types.StringNull()
	state.AWSConsoleURL, state.RoleARN, state.HostedZoneName = types.StringNull(), types.StringNull(), types.StringNull()
	// A polling failure must not discard the ID and invite a duplicate create.
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(state.TimeoutMinutes.ValueInt64())*time.Minute)
	defer cancel()
	if err := r.pd.Client.WaitForDDRV2Request(waitCtx, id, 10*time.Second); err != nil {
		resp.Diagnostics.AddWarning("V2 request not ready", "The request ID is retained in state. Inspect the request and retry refresh; do not create another request blindly.")
		return
	}
	if err := r.refresh(ctx, &state); err != nil {
		resp.Diagnostics.AddWarning("V2 request refresh failed", "The request ID is retained in state. Retry refresh.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ddrV2RequestResource) refresh(ctx context.Context, state *ddrV2RequestModel) error {
	status, body, err := r.pd.Client.DoGet(ctx, "/api/request/"+url.PathEscape(state.ID.ValueString()))
	if err != nil || status != 200 {
		return fmt.Errorf("V2 request read failed")
	}
	result, err := mapV2Request(state.ID.ValueString(), body)
	if err != nil {
		return err
	}
	state.Status, state.EnvironmentStatus = result.Status, result.EnvironmentStatus
	state.StartDate, state.EndDate = result.StartDate, result.EndDate
	state.AWSConsoleURL, state.RoleARN, state.HostedZoneName = result.AWSConsoleURL, result.RoleARN, result.HostedZoneName
	return nil
}

func (r *ddrV2RequestResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.pd == nil || r.pd.Client == nil {
		resp.Diagnostics.AddError("Provider not configured", "Configure a TechZone API key.")
		return
	}
	var state ddrV2RequestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.refresh(ctx, &state); err != nil {
		resp.Diagnostics.AddError("V2 request refresh failed", "The request could not be read. State has been retained; investigate before retrying or recreating.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ddrV2RequestResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ddrV2RequestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.TimeoutMinutes, state.AllowUnverifiedReclamation = plan.TimeoutMinutes, plan.AllowUnverifiedReclamation
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ddrV2RequestResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.pd == nil || r.pd.Client == nil {
		resp.Diagnostics.AddError("Provider not configured", "State is retained. Configure a TechZone API key.")
		return
	}
	var state ddrV2RequestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.AllowUnverifiedReclamation.ValueBool() {
		resp.Diagnostics.AddError("AWS account reclamation is unverified", "State is retained. Explicitly acknowledge the reclamation risk before deleting this request.")
		return
	}
	if req.Private == nil || resp.Private == nil {
		resp.Diagnostics.AddError("Deletion state unavailable", "State is retained; no deletion was sent.")
		return
	}
	attempted, diags := req.Private.GetKey(ctx, "v2_delete_attempted")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(attempted) == 0 {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, "v2_delete_attempted", []byte("true"))...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := r.pd.Client.RequestDDRV2Deletion(ctx, state.ID.ValueString()); err != nil {
			resp.Diagnostics.AddError("V2 deletion outcome uncertain", "State is retained and deletion will not be sent again automatically. Inspect the request and account.")
			return
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(state.TimeoutMinutes.ValueInt64())*time.Minute)
	defer cancel()
	if err := r.pd.Client.WaitForDDRV2Deletion(waitCtx, state.ID.ValueString(), 10*time.Second); err != nil {
		resp.Diagnostics.AddError("V2 deletion unconfirmed", "State is retained and deletion will not be sent again automatically. Inspect the request and account.")
		return
	}
	resp.Diagnostics.AddWarning("Account reclamation not verified", "TechZone reported deletion, but return of the AWS account to its pool was not independently verified.")
}
