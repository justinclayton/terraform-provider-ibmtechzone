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

func validV2RequestID(id string) bool {
	return id != "" && strings.TrimSpace(id) == id &&
		!strings.ContainsAny(id, "/\\") && id != "." && id != ".."
}

// CreateDDRV2Request returns the created ID before polling so the caller can
// persist it. An error after sending the POST can represent an unknown outcome;
// callers must investigate instead of automatically submitting another POST.
func (c *Client) CreateDDRV2Request(ctx context.Context, input DDRV2RequestInput) (string, error) {
	payload, err := BuildDDRV2RequestPayload(input)
	if err != nil {
		return "", err
	}
	status, body, err := c.DoPost(ctx, "/api/request", payload)
	if err != nil {
		return "", errors.New("V2 request creation outcome is unknown; investigate before retrying")
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("V2 request creation returned HTTP %d; investigate before retrying", status)
	}
	var response struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &response) != nil || !validV2RequestID(response.ID) {
		return "", errors.New("V2 request creation returned no valid ID; investigate before retrying")
	}
	return response.ID, nil
}

// RequestDDRV2Deletion submits the observed request deletion, but acceptance
// does not prove that the AWS account was returned to its pool. Callers must
// retain state until they have independently verified reclamation.
func (c *Client) RequestDDRV2Deletion(ctx context.Context, id string) error {
	if !validV2RequestID(id) {
		return errors.New("invalid V2 request ID")
	}
	payload, err := json.Marshal(map[string]string{"id": id, "type": "reservation"})
	if err != nil {
		return errors.New("could not construct V2 deletion request")
	}
	status, body, err := c.DoDelete(ctx, "/api/request/"+url.PathEscape(id), payload)
	if err != nil {
		return errors.New("V2 deletion outcome is unknown; investigate before retrying")
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("V2 deletion returned HTTP %d; investigate before retrying", status)
	}
	var response struct {
		Success bool   `json:"success"`
		ID      string `json:"id"`
	}
	if json.Unmarshal(body, &response) != nil || !response.Success || response.ID != id {
		return errors.New("V2 deletion response did not confirm the requested ID; investigate before retrying")
	}
	return nil
}

// WaitForDDRV2Deletion observes request and environment status after an
// accepted deletion. These statuses do not prove AWS account reclamation.
func (c *Client) WaitForDDRV2Deletion(ctx context.Context, id string, interval time.Duration) error {
	if !validV2RequestID(id) {
		return errors.New("invalid V2 request ID")
	}
	if _, ok := ctx.Deadline(); !ok || interval <= 0 {
		return errors.New("V2 deletion polling requires a deadline and a positive interval")
	}
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("V2 deletion polling stopped: %w", ctx.Err())
		}
		status, body, err := c.DoGet(ctx, "/api/request/"+url.PathEscape(id))
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("V2 deletion polling stopped: %w", ctx.Err())
			}
			return errors.New("V2 deletion polling could not reach TechZone")
		}
		switch {
		case status == 404:
			// A missing record does not confirm environment or account cleanup.
		case status == 401 || status == 403 || status >= 300 && status < 400:
			return fmt.Errorf("V2 deletion polling authorization failed (HTTP %d)", status)
		case status < 200 || status >= 300:
			return fmt.Errorf("V2 deletion polling failed (HTTP %d)", status)
		default:
			var request v2RequestStatus
			if json.Unmarshal(body, &request) != nil || request.ID != id ||
				request.Type != "reservation" || strings.TrimSpace(request.Status) == "" {
				return errors.New("invalid V2 request response while polling deletion")
			}
			if len(request.Environments) != 1 || strings.TrimSpace(request.Environments[0].Status) == "" {
				return errors.New("V2 deletion polling requires one environment with a status")
			}
			requestStatus := strings.ToLower(strings.TrimSpace(request.Status))
			environmentStatus := strings.ToLower(strings.TrimSpace(request.Environments[0].Status))
			if (requestStatus == "deleted" || requestStatus == "complete") && environmentStatus == "complete" {
				return nil
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("V2 deletion polling stopped: %w", ctx.Err())
		case <-timer.C:
		}
	}
}
