package provider_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestDataSourceV2Request(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/my/reservations/all":
			http.Error(w, "legacy endpoint forbidden", http.StatusForbidden)
		case "/api/request/request-1":
			if r.Method != http.MethodGet {
				t.Errorf("unexpected method %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Ready","schedule":{"start":"2026-12-03T08:30:00-05:00","end":"2026-12-07T13:30:00Z"},"environments":[{"status":"Ready","output":[{"name":"ddr_tfc_role_arn","value":"arn:example"}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactoriesFor(srv.URL, sentinelToken),
		Steps: []resource.TestStep{{
			Config: providerConfigHCL(srv.URL, sentinelToken) + `
data "ibmtechzone_v2_request" "test" {
  id = "request-1"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.ibmtechzone_v2_request.test", "status", "Ready"),
				resource.TestCheckResourceAttr("data.ibmtechzone_v2_request.test", "environment_status", "Ready"),
				resource.TestCheckResourceAttr("data.ibmtechzone_v2_request.test", "start_date", "2026-12-03T13:30:00Z"),
				resource.TestCheckResourceAttr("data.ibmtechzone_v2_request.test", "ddr_tfc_role_arn", "arn:example"),
			),
		}},
	})
}

func TestDataSourceV2RequestSuppressesErrorBody(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		error  string
	}{
		{"forbidden", http.StatusForbidden, "TechZone authorization failed"},
		{"redirect", http.StatusFound, "TechZone authorization failed"},
		{"missing", http.StatusNotFound, "Request not found"},
		{"server error", http.StatusInternalServerError, "TechZone request read failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/my/reservations/all" {
					_, _ = w.Write([]byte(`[]`))
					return
				}
				http.Error(w, "private-response-body", tc.status)
			}))
			t.Cleanup(srv.Close)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactoriesFor(srv.URL, sentinelToken),
				Steps: []resource.TestStep{{
					Config: providerConfigHCL(srv.URL, sentinelToken) + `
data "ibmtechzone_v2_request" "test" {
  id = "request-1"
}
`,
					ExpectError: regexp.MustCompile(tc.error),
				}},
			})
		})
	}
}
