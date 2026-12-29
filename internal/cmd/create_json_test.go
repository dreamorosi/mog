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
