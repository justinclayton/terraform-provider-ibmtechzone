package techzone

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDDRV2LifecycleHTTP(t *testing.T) {
	reads := 0
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-key" {
			t.Error("authorization header was not set")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/request":
			var body struct {
				Meta struct {
					Inputs struct {
						UserVariables []json.RawMessage `json:"userVariables"`
					} `json:"inputs"`
				} `json:"meta"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Meta.Inputs.UserVariables) != 4 {
				t.Error("missing V2 user variables")
			}
			_, _ = w.Write([]byte(`{"id":"request-1","status":"initialize"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/request/request-1":
			if deleted {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Deleted","environments":[{"status":"Complete"}]}`))
				return
			}
			reads++
			if reads == 1 {
				http.NotFound(w, r)
			} else {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready"}]}`))
			}
		case r.Method == http.MethodDelete && r.URL.Path == "/api/request/request-1":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["id"] != "request-1" ||
				body["type"] != "reservation" || len(body) != 2 {
				t.Error("incorrect request deletion payload")
			}
			deleted = true
			_, _ = w.Write([]byte(`{"success":true,"id":"request-1","deletedBy":"private"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	id, err := client.CreateDDRV2Request(ctx, testDDRV2Input())
	if err != nil || id != "request-1" {
		t.Fatalf("create did not return the request ID: %v", err)
	}
	if err := client.WaitForDDRV2Request(ctx, id, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := client.RequestDDRV2Deletion(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := client.WaitForDDRV2Deletion(ctx, id, time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestDDRV2LifecycleRejectsUnconfirmedResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"false success", http.StatusOK, `{"success":false,"id":"request-1"}`},
		{"wrong id", http.StatusOK, `{"success":true,"id":"other"}`},
		{"missing json", http.StatusOK, `private`},
		{"unauthorized", http.StatusForbidden, `private`},
		{"not found", http.StatusNotFound, `private`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "private-key")
			if err != nil {
				t.Fatal(err)
			}
			err = client.RequestDDRV2Deletion(context.Background(), "request-1")
			if err == nil || strings.Contains(err.Error(), "private") {
				t.Fatal("expected a safe deletion error")
			}
		})
	}
}

func TestDDRV2CreateAmbiguousOutcome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"message":"private response but no id"}`))
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	id, err := client.CreateDDRV2Request(context.Background(), testDDRV2Input())
	if id != "" || err == nil || !strings.Contains(err.Error(), "investigate") || strings.Contains(err.Error(), "private") {
		t.Fatal("ambiguous create must require investigation without disclosing response")
	}
}

func TestDDRV2DeletionWaitRequiresRequestAndEnvironmentConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"environment still ready", 200, `{"id":"request-1","type":"reservation","status":"Deleted","environments":[{"status":"Ready"}]}`},
		{"request still ready", 200, `{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Complete"}]}`},
		{"missing request", 404, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "private-key")
			if err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			err = client.WaitForDDRV2Deletion(ctx, "request-1", time.Millisecond)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected deadline exceeded, got %v", err)
			}
		})
	}
}

func TestDDRV2DeletionWaitRecognizesObservedRequestStatuses(t *testing.T) {
	for _, status := range []string{"Deleted", "Complete"} {
		t.Run(status, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"` + status + `","environments":[{"status":"Complete"}]}`))
			}))
			defer server.Close()
			client, err := NewClient(server.URL, "private-key")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := client.WaitForDDRV2Deletion(ctx, "request-1", time.Millisecond); err != nil {
				t.Fatal(err)
			}
		})
	}
}
