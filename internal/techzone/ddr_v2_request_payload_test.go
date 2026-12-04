package techzone

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testDDRV2Input() DDRV2RequestInput {
	return DDRV2RequestInput{
		Name: "test", Description: "test", CollectionID: "collection",
		PlatformID: "platform", Purpose: "Demo", Owner: "user@example.test",
		OpportunityIDs: []string{"opportunity"}, CloudAccount: "any", Datacenter: "any",
		Geo: "any", Region: "any", PatternName: "pattern", RequestMethod: "pattern", Template: "pattern",
		Start: time.Date(2026, 12, 4, 12, 0, 0, 0, time.FixedZone("test", -8*60*60)),
		End:   time.Date(2026, 12, 8, 12, 0, 0, 0, time.FixedZone("test", -8*60*60)),
		UserVariables: []json.RawMessage{
			json.RawMessage(`{"id":"account_pool","name":"account_pool","value":"pool","default":"pool","type":"select-single","options":[{"value":"pool","label":"Pool"}],"acl":{}}`),
			json.RawMessage(`{"id":"additional_account_users","name":"additional_account_users","value":"","type":"text-area","acl":{}}`),
			json.RawMessage(`{"id":"hcp_org","name":"hcp_org","value":"org","required":true,"type":"text-input","acl":{}}`),
			json.RawMessage(`{"id":"hcp_project","name":"hcp_project","value":"project","required":true,"type":"text-input","acl":{}}`),
		},
	}
}

func TestBuildDDRV2RequestPayload(t *testing.T) {
	payload, err := BuildDDRV2RequestPayload(testDDRV2Input())
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Type   string `json:"type"`
		Status string `json:"status"`
		Owner  string `json:"owner"`
		Meta   struct {
			Platform       string `json:"platform"`
			Collection     string `json:"collection"`
			Source         string `json:"source"`
			Infrastructure string `json:"infrastructure"`
			Inputs         struct {
				Platform      string            `json:"platform"`
				UserVariables []json.RawMessage `json:"userVariables"`
			} `json:"inputs"`
		} `json:"meta"`
		Schedule struct {
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"schedule"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal(err)
	}
	if result.Type != "Reservation" || result.Status != "initialize" || result.Owner != "user@example.test" ||
		result.Meta.Collection != "collection" || result.Meta.Platform != "platform" ||
		result.Meta.Inputs.Platform != "platform" || result.Meta.Source != "v2" || result.Meta.Infrastructure != "aws" {
		t.Fatal("request envelope differs from the observed V2 shape")
	}
	if result.Schedule.Start != "2026-12-04T20:00:00Z" || result.Schedule.End != "2026-12-08T20:00:00Z" {
		t.Fatal("schedule was not normalized to UTC")
	}
	if len(result.Meta.Inputs.UserVariables) != 4 ||
		!strings.Contains(string(result.Meta.Inputs.UserVariables[0]), `"options":[`) ||
		!strings.Contains(string(result.Meta.Inputs.UserVariables[2]), `"required":true`) {
		t.Fatal("user variable descriptors were not preserved")
	}
}

func TestBuildDDRV2RequestPayloadRejectsInvalidInputs(t *testing.T) {
	tests := []struct {
		name   string
		change func(*DDRV2RequestInput)
	}{
		{"missing platform", func(in *DDRV2RequestInput) { in.PlatformID = "" }},
		{"invalid schedule", func(in *DDRV2RequestInput) { in.End = in.Start }},
		{"missing required variable", func(in *DDRV2RequestInput) { in.UserVariables = in.UserVariables[:3] }},
		{"duplicate variable", func(in *DDRV2RequestInput) { in.UserVariables = append(in.UserVariables, in.UserVariables[0]) }},
		{"empty required value", func(in *DDRV2RequestInput) {
			in.UserVariables[2] = json.RawMessage(`{"name":"hcp_org","value":" "}`)
		}},
		{"invalid descriptor", func(in *DDRV2RequestInput) {
			in.UserVariables[2] = json.RawMessage(`{"name":"hcp_org","value":{"secret":"private"}}`)
		}},
		{"invalid json", func(in *DDRV2RequestInput) { in.UserVariables[2] = json.RawMessage(`secret`) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			input := testDDRV2Input()
			tc.change(&input)
			_, err := BuildDDRV2RequestPayload(input)
			if err == nil {
				t.Fatal("expected invalid payload to be rejected")
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
				t.Fatal("error disclosed user data")
			}
		})
	}
}
