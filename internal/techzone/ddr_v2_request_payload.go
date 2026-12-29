package techzone

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DDRV2RequestInput contains the fields needed to reproduce the observed
// TechZone request payload. UserVariables must include the complete variable
// descriptors, not just their names and values.
type DDRV2RequestInput struct {
	Name           string
	Description    string
	CollectionID   string
	PlatformID     string
	Purpose        string
	Owner          string
	OpportunityIDs []string
	CloudAccount   string
	Datacenter     string
	Geo            string
	Region         string
	PatternName    string
	RequestMethod  string
	Template       string
	UserVariables  []json.RawMessage
	Start          time.Time
	End            time.Time
}

// BuildDDRV2RequestPayload builds the observed request-record payload without
// making any API call. The create endpoint and full lifecycle remain separate
// from this function.
func BuildDDRV2RequestPayload(input DDRV2RequestInput) ([]byte, error) {
	requiredFields := []string{
		input.Name, input.CollectionID, input.PlatformID, input.Purpose,
		input.Owner, input.CloudAccount, input.Datacenter, input.Geo, input.Region,
		input.PatternName, input.RequestMethod, input.Template,
	}
	for _, field := range requiredFields {
		if strings.TrimSpace(field) == "" {
			return nil, errors.New("V2 request is missing a required field")
		}
	}
	if input.Start.IsZero() || input.End.IsZero() || !input.End.After(input.Start) {
		return nil, errors.New("V2 request schedule must have an end after its start")
	}
	if err := validateDDRUserVariables(input.UserVariables); err != nil {
		return nil, err
	}
	opportunities := input.OpportunityIDs
	if opportunities == nil {
		opportunities = []string{}
	}
	amounts := make([]any, len(opportunities))
	for _, id := range opportunities {
		if strings.TrimSpace(id) == "" {
			return nil, errors.New("V2 request has an empty opportunity ID")
		}
	}

	payload := map[string]any{
		"name":        input.Name,
		"description": input.Description,
		"type":        "Reservation",
		"meta": map[string]any{
			"collection": input.CollectionID,
			"platform":   input.PlatformID,
			"policy":     nil,
			"policies":   nil,
			"purpose":    input.Purpose,
			"opportunity": map[string]any{
				"id": opportunities, "amount": amounts, "product": nil,
			},
			"inputs": map[string]any{
				"cloudAccount":  input.CloudAccount,
				"datacenter":    input.Datacenter,
				"geo":           input.Geo,
				"patternName":   input.PatternName,
				"platform":      input.PlatformID,
				"region":        input.Region,
				"requestMethod": input.RequestMethod,
				"template":      input.Template,
				"userVariables": input.UserVariables,
			},
			"requestMethod":  input.RequestMethod,
			"infrastructure": "aws",
			"source":         "v2",
		},
		"owner": input.Owner,
		"access": map[string]any{
			"manage": map[string]any{
				"users": []string{input.Owner}, "roles": []string{}, "groups": []string{},
			},
		},
		"schedule": map[string]string{
			"start": input.Start.UTC().Format(time.RFC3339Nano),
			"end":   input.End.UTC().Format(time.RFC3339Nano),
		},
		"status": "initialize",
	}
	return json.Marshal(payload)
}

func validateDDRUserVariables(variables []json.RawMessage) error {
	required := map[string]bool{
		"account_pool": false, "additional_account_users": false,
		"hcp_org": false, "hcp_project": false,
	}
	seen := map[string]bool{}
	for _, raw := range variables {
		var variable struct {
			Name  string  `json:"name"`
			Value *string `json:"value"`
		}
		if err := json.Unmarshal(raw, &variable); err != nil || variable.Name == "" || variable.Value == nil {
			return errors.New("V2 request has an invalid user variable descriptor")
		}
		if seen[variable.Name] {
			return errors.New("V2 request has duplicate user variable names")
		}
		seen[variable.Name] = true
		if _, ok := required[variable.Name]; ok {
			if variable.Name != "additional_account_users" && strings.TrimSpace(*variable.Value) == "" {
				return errors.New("V2 request has an empty required user variable")
			}
			required[variable.Name] = true
		}
	}
	for _, present := range required {
		if !present {
			return errors.New("V2 request is missing required DDR user variables")
		}
	}
	return nil
}
