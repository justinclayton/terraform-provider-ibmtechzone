package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &v2RequestDataSource{}

type v2RequestDataSource struct {
	pd *providerData
}

type v2RequestModel struct {
	ID                types.String `tfsdk:"id"`
	Status            types.String `tfsdk:"status"`
	EnvironmentStatus types.String `tfsdk:"environment_status"`
	StartDate         types.String `tfsdk:"start_date"`
	EndDate           types.String `tfsdk:"end_date"`
	AWSConsoleURL     types.String `tfsdk:"aws_console_url"`
	RoleARN           types.String `tfsdk:"ddr_tfc_role_arn"`
	HostedZoneName    types.String `tfsdk:"ddr_hosted_zone_name"`
}

type v2RequestResponse struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Schedule struct {
		Start string `json:"start"`
		End   string `json:"end"`
	} `json:"schedule"`
	Environments []struct {
		Status string          `json:"status"`
		Output json.RawMessage `json:"output"`
	} `json:"environments"`
}

type v2EnvironmentOutput struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

func NewV2RequestDataSource() datasource.DataSource {
	return &v2RequestDataSource{}
}

func (d *v2RequestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_v2_request"
}

func (d *v2RequestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one existing TechZone V2 reservation request. Does not manage its lifecycle.",
		Attributes: map[string]schema.Attribute{
			"id":                 schema.StringAttribute{Required: true, MarkdownDescription: "Request ID."},
			"status":             schema.StringAttribute{Computed: true, MarkdownDescription: "Request status."},
			"environment_status": schema.StringAttribute{Computed: true, MarkdownDescription: "Status of the single environment, or null if absent."},
			"start_date":         schema.StringAttribute{Computed: true, MarkdownDescription: "Schedule start in UTC, or null if absent."},
			"end_date":           schema.StringAttribute{Computed: true, MarkdownDescription: "Schedule end in UTC, or null if absent."},
			"aws_console_url":    schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Console URL for a ready request and environment, or null if absent."},
			"ddr_tfc_role_arn":   schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "DDR TFC role ARN for a ready request and environment, or null if absent."},
			"ddr_hosted_zone_name": schema.StringAttribute{
				Computed: true, Sensitive: true, MarkdownDescription: "DDR hosted zone name for a ready request and environment, or null if absent.",
			},
		},
	}
}

func (d *v2RequestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", "Expected provider configuration.")
		return
	}
	d.pd = pd
}

func (d *v2RequestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.pd == nil || d.pd.Client == nil {
		resp.Diagnostics.AddError("Provider not configured", "Configure a TechZone API key.")
		return
	}

	var config v2RequestModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.ID.ValueString()
	if id == "" || strings.TrimSpace(id) != id || strings.ContainsAny(id, "/\\") || id == "." || id == ".." {
		resp.Diagnostics.AddError("Invalid request ID", "Provide a non-empty request ID without path separators.")
		return
	}

	status, body, err := d.pd.Client.DoGet(ctx, "/api/request/"+url.PathEscape(id))
	if err != nil {
		resp.Diagnostics.AddError("TechZone API unreachable", "Could not read the V2 request.")
		return
	}
	if status == 401 || status == 403 || status >= 300 && status < 400 {
		resp.Diagnostics.AddError("TechZone authorization failed", fmt.Sprintf("Request read returned HTTP %d.", status))
		return
	}
	if status == 404 {
		resp.Diagnostics.AddError("Request not found", "The V2 request was not found.")
		return
	}
	if status < 200 || status >= 300 {
		resp.Diagnostics.AddError("TechZone request read failed", fmt.Sprintf("Request read returned HTTP %d.", status))
		return
	}

	state, err := mapV2Request(id, body)
	if err != nil {
		resp.Diagnostics.AddError("Invalid TechZone request response", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func mapV2Request(id string, body []byte) (v2RequestModel, error) {
	var result v2RequestModel
	var request v2RequestResponse
	if err := json.Unmarshal(body, &request); err != nil {
		return result, fmt.Errorf("The request response is not a valid V2 request.")
	}
	if request.ID != id || request.Type != "reservation" || strings.TrimSpace(request.Status) == "" {
		return result, fmt.Errorf("The response does not identify the requested reservation and its status.")
	}
	if len(request.Environments) > 1 {
		return result, fmt.Errorf("The request has multiple environments; cannot safely select one.")
	}
	start, err := v2ScheduleDate(request.Schedule.Start)
	if err != nil {
		return result, fmt.Errorf("The request schedule start is invalid.")
	}
	end, err := v2ScheduleDate(request.Schedule.End)
	if err != nil {
		return result, fmt.Errorf("The request schedule end is invalid.")
	}
	result = v2RequestModel{
		ID: types.StringValue(id), Status: types.StringValue(request.Status),
		EnvironmentStatus: types.StringNull(), StartDate: start, EndDate: end,
		AWSConsoleURL: types.StringNull(), RoleARN: types.StringNull(), HostedZoneName: types.StringNull(),
	}
	if len(request.Environments) == 0 {
		return result, nil
	}
	env := request.Environments[0]
	if strings.TrimSpace(env.Status) == "" {
		return v2RequestModel{}, fmt.Errorf("The environment status is missing.")
	}
	result.EnvironmentStatus = types.StringValue(env.Status)
	if request.Status != "Ready" || env.Status != "Ready" {
		return result, nil
	}
	var outputs []v2EnvironmentOutput
	if len(env.Output) > 0 && string(env.Output) != "null" {
		if err := json.Unmarshal(env.Output, &outputs); err != nil {
			return v2RequestModel{}, fmt.Errorf("The ready environment output is not an array.")
		}
	}
	seen := map[string]bool{}
	for _, output := range outputs {
		if output.Name != "aws_console" && output.Name != "ddr_tfc_role_arn" && output.Name != "ddr_hosted_zone_name" {
			continue
		}
		if seen[output.Name] {
			return v2RequestModel{}, fmt.Errorf("The environment contains duplicate DDR outputs.")
		}
		seen[output.Name] = true
		var value string
		if err := json.Unmarshal(output.Value, &value); err != nil || strings.TrimSpace(value) == "" {
			return v2RequestModel{}, fmt.Errorf("A DDR output is not a non-empty string.")
		}
		switch output.Name {
		case "aws_console":
			result.AWSConsoleURL = types.StringValue(value)
		case "ddr_tfc_role_arn":
			result.RoleARN = types.StringValue(value)
		case "ddr_hosted_zone_name":
			result.HostedZoneName = types.StringValue(value)
		}
	}
	return result, nil
}

func v2ScheduleDate(value string) (types.String, error) {
	if value == "" {
		return types.StringNull(), nil
	}
	date, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return types.StringNull(), err
	}
	return types.StringValue(date.UTC().Format(time.RFC3339Nano)), nil
}
