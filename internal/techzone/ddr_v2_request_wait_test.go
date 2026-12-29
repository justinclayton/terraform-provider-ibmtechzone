package techzone

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWaitForDDRV2RequestRetriesTransientNotFound(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/request/request-1" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		calls++
		switch calls {
		case 1:
			http.NotFound(w, r)
		case 2:
			_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Scheduled","environments":[{"status":"Scheduled","output":{}}]}`))
		case 3:
			_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Provisioning"}]}`))
		default:
			_, _ = w.Write([]byte(`{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready"}]}`))
		}
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.WaitForDDRV2Request(ctx, "request-1", time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("got %d requests, expected 4", calls)
	}
}

func TestWaitForDDRV2RequestFailsSafely(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"unauthorized", 403, `private-response`},
		{"server error", 500, `private-response`},
		{"wrong request", 200, `{"id":"other","type":"reservation","status":"Ready"}`},
		{"terminal request", 200, `{"id":"request-1","type":"reservation","status":"Failed"}`},
		{"terminal environment", 200, `{"id":"request-1","type":"reservation","status":"Provision","environments":[{"status":"Failed"}]}`},
		{"multiple environments", 200, `{"id":"request-1","type":"reservation","status":"Ready","environments":[{"status":"Ready"},{"status":"Ready"}]}`},
		{"missing environment status", 200, `{"id":"request-1","type":"reservation","status":"Ready","environments":[{}]}`},
	}
	for _, tc := range tests {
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
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err = client.WaitForDDRV2Request(ctx, "request-1", time.Millisecond)
			if err == nil || strings.Contains(err.Error(), "private") {
				t.Fatal("expected a safe polling error")
			}
		})
	}
}

func TestWaitForDDRV2RequestTimesOutOnNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "private-key")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := client.WaitForDDRV2Request(ctx, "request-1", time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}
