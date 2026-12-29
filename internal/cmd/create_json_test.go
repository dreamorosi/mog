package cmd

import (
	"encoding/json"
	"net/http"
	"testing"
)

// A script that creates something needs its ID back, so every create command
// prints the created item under --json instead of a sentence.
func TestCreateCommandsPrintTheCreatedItemAsJSON(t *testing.T) {
	tests := []struct {
		name     string
		path     []string
		args     []string
		response string
	}{
		{
			name:     "draft",
			path:     []string{"mail", "drafts", "create"},
			args:     []string{"--to", "person@example.com", "--subject", "Hello", "--body", "Hi"},
			response: `{"id":"created-id","subject":"Hello","toRecipients":[{"emailAddress":{"address":"person@example.com"}}]}`,
		},
		{
			name:     "contact",
			path:     []string{"contacts", "create"},
			args:     []string{"--first-name", "Ada", "--last-name", "Lovelace"},
			response: `{"id":"created-id","displayName":"Ada Lovelace","givenName":"Ada","surname":"Lovelace"}`,
		},
		{
			name:     "category",
			path:     []string{"mail", "categories", "create"},
			args:     []string{"--name", "Work", "--preset", "preset0"},
			response: `{"id":"created-id","displayName":"Work","color":"preset0"}`,
		},
		{
			name:     "task list",
			path:     []string{"todo", "lists", "create"},
			args:     []string{"--name", "Errands"},
			response: `{"id":"created-id","displayName":"Errands"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output, calls, err := runMailCommand(t, tc.path, append([]string{"--json"}, tc.args...),
				func(req *http.Request) *http.Response {
					if req.Method != http.MethodPost {
						t.Errorf("request method = %s, want POST", req.Method)
					}
					return graphJSONResponse(req, tc.response)
				})
			if err != nil {
				t.Fatalf("%v: %v", tc.path, err)
			}
			if calls != 1 {
				t.Fatalf("Graph handler calls = %d, want 1", calls)
			}
			var envelope struct {
				Results struct {
					ID string `json:"id"`
				} `json:"results"`
				Count int `json:"count"`
			}
			if err := json.Unmarshal([]byte(output), &envelope); err != nil {
				t.Fatalf("output is not JSON: %v\n%s", err, output)
			}
			if envelope.Count != 1 || envelope.Results.ID != "created-id" {
				t.Fatalf("receipt = %+v, want the created item's ID", envelope)
			}
		})
	}
}

// Under --dry-run --json a create command describes the item it would create,
// as JSON, without changing anything in Graph.
func TestCreateCommandsDescribeTheDryRunAsJSON(t *testing.T) {
	tests := []struct {
		action string
		path   []string
		args   []string
	}{
		{"create draft", []string{"mail", "drafts", "create"}, []string{"--to", "person@example.com", "--subject", "Hello"}},
		{"create contact", []string{"contacts", "create"}, []string{"--first-name", "Ada", "--last-name", "Lovelace"}},
		{"create category", []string{"mail", "categories", "create"}, []string{"--name", "Work"}},
		{"create inbox rule", []string{"mail", "rules", "create"}, []string{"--name", "Bills", "--from", "billing@example.com", "--mark-read"}},
		{"create mail folder", []string{"mail", "folders", "create"}, []string{"--name", "Receipts"}},
		{"create drive folder", []string{"drive", "mkdir"}, []string{"/Documents/New"}},
		{"create event", []string{"calendar", "create"}, []string{"--subject", "Sync", "--start", "2026-08-14T19:00:00Z", "--end", "2026-08-14T19:30:00Z"}},
		{"create task list", []string{"todo", "lists", "create"}, []string{"--name", "Errands"}},
		{"create task", []string{"todo", "create"}, []string{"--list", "AAMkList", "--title", "Buy milk"}},
		{"create checklist item", []string{"todo", "checklist", "create"}, []string{"AAMkTask", "--list", "AAMkList", "--name", "Step"}},
		{"create linked resource", []string{"todo", "links", "create"}, []string{"AAMkTask", "--list", "AAMkList", "--name", "Doc", "--url", "https://example.com/doc"}},
	}
	for _, tc := range tests {
		t.Run(tc.action, func(t *testing.T) {
			output, _, err := runMailCommand(t, tc.path, append([]string{"--json", "--dry-run"}, tc.args...),
				func(req *http.Request) *http.Response {
					// drive mkdir looks up the default drive's ID first.
					if req.Method != http.MethodGet {
						t.Errorf("dry run sent %s %s", req.Method, req.URL.Path)
					}
					return graphJSONResponse(req, `{"id":"drive-id"}`)
				})
			if err != nil {
				t.Fatalf("%v: %v", tc.path, err)
			}
			var envelope struct {
				Results struct {
					DryRun bool            `json:"dryRun"`
					Action string          `json:"action"`
					Item   json.RawMessage `json:"item"`
				} `json:"results"`
			}
			if err := json.Unmarshal([]byte(output), &envelope); err != nil {
				t.Fatalf("output is not JSON: %v\n%s", err, output)
			}
			if !envelope.Results.DryRun || envelope.Results.Action != tc.action || len(envelope.Results.Item) < 3 {
				t.Fatalf("receipt = %s, want a dry run of %q with the item", output, tc.action)
			}
		})
	}
}
