package provider_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const v2ResourceConfig = `
resource "ibmtechzone_ddr_v2_request" "test" {
  name = "test"
  collection_id = "collection"
  platform_id = "platform"
  owner = "owner@example.test"
  purpose = "Demo"
  opportunity_id = "opportunity"
  account_pool = "pool"
  additional_account_users = ""
  hcp_org = "org"
  hcp_project = "project"
  template = "pattern"
  duration_days = 4
  timeout_minutes = 1
  allow_unverified_reclamation = true
}
`

func TestDDRV2ManagedRequestLifecycle(t *testing.T) {
	var creates, deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/my/reservations/all":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/request":
			creates.Add(1)
			var body struct {
				Meta struct {
					Inputs struct {
						UserVariables []struct {
							Name  string `json:"name"`
							Value string `json:"value"`
						} `json:"userVariables"`
					} `json:"inputs"`
				} `json:"meta"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error("invalid V2 create payload")
			}
			variables := make(map[string]string)
			for _, variable := range body.Meta.Inputs.UserVariables {
				variables[variable.Name] = variable.Value
			}
			if len(variables) != 4 || variables["account_pool"] != "pool" ||
				variables["hcp_org"] != "org" || variables["hcp_project"] != "project" {
				t.Error("V2 create did not include the expected variable values")
			}
			_, _ = w.Write([]byte(`{"id":"request-1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/request/request-1":
			deletes.Add(1)
			_, _ = w.Write([]byte(`{"success":true,"id":"request-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/request/request-1":
			if deletes.Load() > 0 {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Complete","environments":[{"status":"Complete"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Ready","schedule":{"start":"2026-12-04T20:00:00Z","end":"2026-12-08T20:00:00Z"},"environments":[{"status":"Ready","output":[{"name":"ddr_tfc_role_arn","value":"arn:example"}]}]}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	config := providerConfigHCL(server.URL, sentinelToken) + v2ResourceConfig
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactoriesFor(server.URL, sentinelToken),
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("ibmtechzone_ddr_v2_request.test", "id", "request-1"),
				resource.TestCheckResourceAttr("ibmtechzone_ddr_v2_request.test", "status", "Ready"),
				resource.TestCheckResourceAttr("ibmtechzone_ddr_v2_request.test", "ddr_tfc_role_arn", "arn:example"),
			),
		}, {Config: config, PlanOnly: true, ExpectNonEmptyPlan: false}},
		CheckDestroy: func(_ *terraform.State) error {
			if creates.Load() != 1 || deletes.Load() != 1 {
				return fmt.Errorf("expected one create and delete, got %d and %d", creates.Load(), deletes.Load())
			}
			return nil
		},
	})
}

func TestDDRV2AmbiguousDeleteIsNotRepeated(t *testing.T) {
	var deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/my/reservations/all":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/request":
			_, _ = w.Write([]byte(`{"id":"request-1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/request/request-1":
			deletes.Add(1)
			http.Error(w, "unconfirmed", http.StatusInternalServerError)
		case r.Method == http.MethodGet && r.URL.Path == "/api/request/request-1":
			if deletes.Load() > 0 {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Complete","environments":[{"status":"Complete"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready","output":[]}]}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	config := providerConfigHCL(server.URL, sentinelToken) + v2ResourceConfig
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactoriesFor(server.URL, sentinelToken),
		Steps: []resource.TestStep{
			{Config: config},
			{Config: config, Destroy: true, ExpectError: regexp.MustCompile("V2 deletion outcome uncertain")},
			{Config: config, Destroy: true},
		},
		CheckDestroy: func(_ *terraform.State) error {
			if deletes.Load() != 1 {
				return fmt.Errorf("expected exactly one delete attempt, got %d", deletes.Load())
			}
			return nil
		},
	})
}
