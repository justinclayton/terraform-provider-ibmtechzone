package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

func TestV2RequestOutputAttributesAreSensitive(t *testing.T) {
	var resp datasource.SchemaResponse
	NewV2RequestDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	for _, name := range []string{"aws_console_url", "ddr_tfc_role_arn", "ddr_hosted_zone_name"} {
		attr, ok := resp.Schema.Attributes[name].(schema.StringAttribute)
		if !ok || !attr.Sensitive {
			t.Fatalf("%s must be a sensitive string", name)
		}
	}
}

func TestMapV2RequestReady(t *testing.T) {
	body := `{
		"id":"request-1","type":"reservation","status":"Ready",
		"schedule":{"start":"2026-12-03T08:30:00-05:00","end":"2026-12-07T13:30:00Z"},
		"environments":[{"status":"Ready","output":[
			{"name":"aws_console","value":"https://example.test/console"},
			{"name":"ddr_tfc_role_arn","value":"arn:aws:iam::123456789012:role/example"},
			{"name":"ddr_hosted_zone_name","value":"example.test"},
			{"name":"private_token","value":"do-not-return"}
		]}]
	}`
	result, err := mapV2Request("request-1", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if result.StartDate.ValueString() != "2026-12-03T13:30:00Z" || result.EndDate.ValueString() != "2026-12-07T13:30:00Z" {
		t.Fatal("schedule was not normalized to UTC")
	}
	if result.EnvironmentStatus.ValueString() != "Ready" ||
		result.AWSConsoleURL.ValueString() != "https://example.test/console" ||
		result.RoleARN.ValueString() != "arn:aws:iam::123456789012:role/example" ||
		result.HostedZoneName.ValueString() != "example.test" {
		t.Fatal("ready environment outputs were not mapped correctly")
	}
}

func TestMapV2RequestNonReadyDoesNotExposeOutputs(t *testing.T) {
	for _, status := range []string{"Scheduled", "Provision", "Provisioning", "Failed", "Complete"} {
		body := `{"id":"request-1","type":"reservation","status":"` + status + `",
			"environments":[{"status":"` + status + `","output":[{"name":"aws_console","value":"secret"}]}]}`
		result, err := mapV2Request("request-1", []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if !result.AWSConsoleURL.IsNull() || !result.RoleARN.IsNull() || !result.HostedZoneName.IsNull() {
			t.Fatalf("%s environment exposed outputs", status)
		}
	}
}

func TestMapV2RequestRejectsAmbiguousResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"wrong id", `{"id":"other","type":"reservation","status":"Ready"}`},
		{"missing status", `{"id":"request-1","type":"reservation"}`},
		{"wrong type", `{"id":"request-1","type":"container","status":"Ready"}`},
		{"multiple environments", `{"id":"request-1","type":"reservation","status":"Ready","environments":[{},{}]}`},
		{"missing environment status", `{"id":"request-1","type":"reservation","status":"Ready","environments":[{}]}`},
		{"bad date", `{"id":"request-1","type":"reservation","status":"Ready","schedule":{"end":"secret-bad-date"}}`},
		{"duplicate output", `{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready","output":[{"name":"ddr_tfc_role_arn","value":"x"},{"name":"ddr_tfc_role_arn","value":"x"}]}]}`},
		{"empty output", `{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready","output":[{"name":"ddr_tfc_role_arn","value":""}]}]}`},
		{"non-string output", `{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready","output":[{"name":"ddr_tfc_role_arn","value":{"private":"secret"}}]}]}`},
		{"unexpected ready output shape", `{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready","output":{"secret":"private"}}]}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := mapV2Request("request-1", []byte(tc.body))
			if err == nil {
				t.Fatal("expected an error")
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("error disclosed response data")
			}
		})
	}
}

func TestMapV2RequestMissingEnvironmentAndOutputs(t *testing.T) {
	for _, body := range []string{
		`{"id":"request-1","type":"reservation","status":"Provisioning","environments":[]}`,
		`{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready","output":[]}]}`,
		`{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Provisioning","output":[{"name":"ddr_tfc_role_arn","value":"old"}]}]}`,
		`{"id":"request-1","type":"reservation","status":"Provision","environments":[{"status":"Provisioning","output":{}}]}`,
		`{"id":"request-1","type":"reservation","status":"Failed","environments":[{"status":"Failed","output":[{"name":"tfApplyErrors","label":"Terraform Apply Errors","type":"json"}]}]}`,
	} {
		result, err := mapV2Request("request-1", []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if !result.RoleARN.IsNull() {
			t.Fatal("missing or not-ready role should be null, not an empty or stale value")
		}
	}
}
