package techzone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type v2RequestStatus struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Status       string `json:"status"`
	Environments []struct {
		Status string `json:"status"`
	} `json:"environments"`
}

// WaitForDDRV2Request waits for the request and its single environment to be
// ready after creation. Its caller must retain the request ID even on error.
// A 404 is retried only in this post-create polling operation.
func (c *Client) WaitForDDRV2Request(ctx context.Context, id string, interval time.Duration) error {
	if !validV2RequestID(id) {
		return errors.New("invalid V2 request ID")
	}
	if _, ok := ctx.Deadline(); !ok || interval <= 0 {
		return errors.New("V2 request polling requires a deadline and a positive interval")
	}
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("V2 request polling stopped: %w", ctx.Err())
		}
		status, body, err := c.DoGet(ctx, "/api/request/"+url.PathEscape(id))
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("V2 request polling stopped: %w", ctx.Err())
			}
			return errors.New("V2 request polling could not reach TechZone")
		}
		switch {
		case status == 404:
			// A newly created request can take time to appear.
		case status == 401 || status == 403 || status >= 300 && status < 400:
			return fmt.Errorf("V2 request polling authorization failed (HTTP %d)", status)
		case status < 200 || status >= 300:
			return fmt.Errorf("V2 request polling failed (HTTP %d)", status)
		default:
			var request v2RequestStatus
			if err := json.Unmarshal(body, &request); err != nil ||
				request.ID != id || request.Type != "reservation" || strings.TrimSpace(request.Status) == "" {
				return errors.New("invalid V2 request response while polling")
			}
			if isV2TerminalStatus(request.Status) {
				return errors.New("V2 request reached a terminal status")
			}
			if len(request.Environments) > 1 {
				return errors.New("V2 request has multiple environments")
			}
			if len(request.Environments) == 1 {
				environmentStatus := request.Environments[0].Status
				if strings.TrimSpace(environmentStatus) == "" {
					return errors.New("V2 request environment has no status")
				}
				if isV2TerminalStatus(environmentStatus) {
					return errors.New("V2 request environment reached a terminal status")
				}
				if request.Status == "Ready" && environmentStatus == "Ready" {
					return nil
				}
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("V2 request polling stopped: %w", ctx.Err())
		case <-timer.C:
		}
	}
}

func isV2TerminalStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "error", "deleted", "expired", "complete":
		return true
	default:
		return false
	}
}
