package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/shoootyou-ext/terraform-provider-ibmtechzone/internal/techzone"
)

func testV2State(t *testing.T) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	NewDDRV2RequestResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	s := schemaResp.Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	model := ddrV2RequestModel{
		ID: types.StringValue("request-1"), Name: types.StringValue("name"),
		CollectionID: types.StringValue("collection"), PlatformID: types.StringValue("platform"),
		Owner: types.StringValue("owner@example.test"), Purpose: types.StringValue("Demo"),
		OpportunityID: types.StringValue("opportunity"), AccountPool: types.StringValue("pool"),
		AdditionalAccountUsers: types.StringValue(""), HCPOrg: types.StringValue("org"),
		HCPProject: types.StringValue("project"), Template: types.StringValue("pattern"),
		DurationDays: types.Int64Value(4), TimeoutMinutes: types.Int64Value(1),
		AllowUnverifiedReclamation: types.BoolValue(false), Status: types.StringValue("Ready"),
		EnvironmentStatus: types.StringValue("Ready"), StartDate: types.StringNull(), EndDate: types.StringNull(),
		AWSConsoleURL: types.StringNull(), RoleARN: types.StringNull(), HostedZoneName: types.StringNull(),
	}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatal(diags)
	}
	return state
}

func TestDDRV2DeleteRequiresReclamationAcknowledgement(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := techzone.NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	state := testV2State(t)
	r := &ddrV2RequestResource{pd: &providerData{Client: client}}
	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)
	if !resp.Diagnostics.HasError() || calls != 0 {
		t.Fatal("delete must refuse before an API call without acknowledgement")
	}
	var result ddrV2RequestModel
	if diags := resp.State.Get(context.Background(), &result); diags.HasError() || result.ID.ValueString() != "request-1" {
		t.Fatal("delete must retain the request ID")
	}
}

func TestDDRV2ReadMissingRequestPreservesState(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client, err := techzone.NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	state := testV2State(t)
	r := &ddrV2RequestResource{pd: &providerData{Client: client}}
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("404 must fail instead of pruning state")
	}
	var result ddrV2RequestModel
	if diags := resp.State.Get(context.Background(), &result); diags.HasError() || result.ID.ValueString() != "request-1" {
		t.Fatal("refresh must retain the request ID")
	}
}

func TestDDRV2CreatePollFailureRetainsID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"id":"created-1"}`))
			return
		}
		http.Error(w, "private", http.StatusForbidden)
	}))
	defer server.Close()
	client, err := techzone.NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	state := testV2State(t)
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	r := &ddrV2RequestResource{pd: &providerData{Client: client}}
	resp := resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	if resp.Diagnostics.HasError() || len(resp.Diagnostics) == 0 {
		t.Fatal("poll failure must produce a warning, not discard created state")
	}
	var result ddrV2RequestModel
	if diags := resp.State.Get(context.Background(), &result); diags.HasError() || result.ID.ValueString() != "created-1" {
		t.Fatal("created request ID must remain in state")
	}
}
