package graphapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// settingsRequest is what a settings test saw of one request.
type settingsRequest struct {
	method string
	path   string
	query  string
	header http.Header
	body   string
}

// settingsTestClient records every request and answers it with respond.
func settingsTestClient(t *testing.T, respond func(*http.Request) *http.Response) (*Client, *[]settingsRequest) {
	t.Helper()
	var seen []settingsRequest
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		var body []byte
		if req.Body != nil {
			body, _ = io.ReadAll(req.Body)
		}
		seen = append(seen, settingsRequest{
			method: req.Method,
			path:   req.URL.EscapedPath(),
			query:  req.URL.RawQuery,
			header: req.Header.Clone(),
			body:   string(body),
		})
		return respond(req)
	})
	return client, &seen
}

func settingsOnlyRequest(t *testing.T, seen []settingsRequest) settingsRequest {
	t.Helper()
	if len(seen) != 1 {
		t.Fatalf("saw %d requests, want 1: %+v", len(seen), seen)
	}
	return seen[0]
}

func settingsAssertJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("request body %q is not JSON: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want %q is not JSON: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("request body = %s, want %s", got, want)
	}
}

func TestListMailRulesReadsTheInboxRules(t *testing.T) {
	for _, tc := range []struct {
		target, path string
	}{
		{"", "/v1.0/me/mailFolders/inbox/messageRules"},
		{"shared@example.com", "/v1.0/users/shared%40example.com/mailFolders/inbox/messageRules"},
	} {
		client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
			return graphJSONResponse(req, `{"value":[
				{"id":"r1","displayName":"Boss","sequence":2,"isEnabled":true,
				 "conditions":{"fromAddresses":[{"emailAddress":{"name":"Boss","address":"boss@example.com"}},{"emailAddress":{"address":"cto@example.com"}}],
				               "subjectContains":["urgent","now"],"hasAttachments":true},
				 "actions":{"moveToFolder":"folder-1","delete":true,"markAsRead":true,"markImportance":"high",
				            "forwardTo":[{"emailAddress":{"address":"me@example.com"}}],"stopProcessingRules":true}},
				{"id":"r2","displayName":"Quiet","sequence":3,"isEnabled":false,
				 "conditions":null,"actions":{"markImportance":"urgent","moveToFolder":"","delete":false}}
			]}`)
		})
		rules, err := client.ListMailRules(context.Background(), tc.target)
		if err != nil {
			t.Fatalf("ListMailRules(%q): %v", tc.target, err)
		}
		req := settingsOnlyRequest(t, *seen)
		if req.method != http.MethodGet || req.path != tc.path || req.query != "" {
			t.Errorf("request = %s %s?%s, want GET %s", req.method, req.path, req.query, tc.path)
		}
		want := []MailRule{
			{
				ID: "r1", DisplayName: "Boss", Sequence: 2, IsEnabled: true,
				Conditions: "from:boss@example.com,cto@example.com; subject:urgent,now; has-attachment",
				Actions:    "move:folder-1; delete; mark-read; importance:high; forward:me@example.com; stop-processing",
			},
			{ID: "r2", DisplayName: "Quiet", Sequence: 3},
		}
		if !reflect.DeepEqual(rules, want) {
			t.Errorf("rules = %+v, want %+v", rules, want)
		}
	}
}

func TestListMailRulesNotesPersonalAccounts(t *testing.T) {
	client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusForbidden, "ErrorAccessDenied", "Access is denied.")
	})
	_, err := client.ListMailRules(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "listing mail rules: ErrorAccessDenied: Access is denied.") ||
		!strings.Contains(err.Error(), "work/school") {
		t.Fatalf("error = %v, want the personal-account note", err)
	}
	if code, status := ErrorMetadata(err); code != "ErrorAccessDenied" || status != http.StatusForbidden {
		t.Errorf("ErrorMetadata = (%q, %d)", code, status)
	}
}

func TestCreateMailRuleSendsTheRule(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"id":"new","displayName":"All","sequence":1,"isEnabled":true,
			"conditions":{"fromAddresses":[{"emailAddress":{"address":"a@example.com"}}],"subjectContains":["report"],"hasAttachments":true},
			"actions":{"moveToFolder":"folder-1","markAsRead":true,"delete":true,"markImportance":"low",
			           "forwardTo":[{"emailAddress":{"address":"b@example.com"}}]}}`)
	})
	rule, err := client.CreateMailRule(context.Background(), "shared@example.com", "All", "a@example.com", "report", true,
		"folder-1", true, true, "b@example.com", "low")
	if err != nil {
		t.Fatalf("CreateMailRule: %v", err)
	}
	req := settingsOnlyRequest(t, *seen)
	if req.method != http.MethodPost || req.path != "/v1.0/users/shared%40example.com/mailFolders/inbox/messageRules" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
	if ct := req.header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	settingsAssertJSON(t, req.body, `{
		"displayName":"All","isEnabled":true,"sequence":1,
		"conditions":{"fromAddresses":[{"emailAddress":{"address":"a@example.com"}}],"subjectContains":["report"],"hasAttachments":true},
		"actions":{"moveToFolder":"folder-1","markAsRead":true,"delete":true,"markImportance":"low",
		           "forwardTo":[{"emailAddress":{"address":"b@example.com"}}]}}`)
	want := MailRule{
		ID: "new", DisplayName: "All", Sequence: 1, IsEnabled: true,
		Conditions: "from:a@example.com; subject:report; has-attachment",
		Actions:    "move:folder-1; delete; mark-read; importance:low; forward:b@example.com",
	}
	if !reflect.DeepEqual(*rule, want) {
		t.Errorf("rule = %+v, want %+v", *rule, want)
	}
}

func TestCreateMailRuleSendsOnlyWhatWasAsked(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"id":"new","displayName":"","sequence":1,"isEnabled":true}`)
	})
	if _, err := client.CreateMailRule(context.Background(), "", "", "", "report", false, "", false, false, "", ""); err != nil {
		t.Fatalf("CreateMailRule: %v", err)
	}
	req := settingsOnlyRequest(t, *seen)
	if req.path != "/v1.0/me/mailFolders/inbox/messageRules" {
		t.Errorf("path = %s", req.path)
	}
	settingsAssertJSON(t, req.body, `{"displayName":"","isEnabled":true,"sequence":1,
		"conditions":{"subjectContains":["report"]},"actions":{}}`)
}

func TestCreateMailRuleRejectsBadInputBeforeGraph(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{}`)
	})
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		call func() error
		want string
	}{
		{"no condition", func() error {
			_, err := client.CreateMailRule(ctx, "", "x", "", "", false, "", true, false, "", "")
			return err
		}, "at least one condition is required"},
		{"bad importance", func() error {
			_, err := client.CreateMailRule(ctx, "", "x", "", "s", false, "", false, false, "", "urgent")
			return err
		}, `invalid importance: "urgent"`},
		{"bad from", func() error {
			_, err := client.CreateMailRule(ctx, "", "x", "nope", "", false, "", false, false, "", "")
			return err
		}, "invalid --from"},
		{"bad forward", func() error {
			_, err := client.CreateMailRule(ctx, "", "x", "", "s", false, "", false, false, "nope", "")
			return err
		}, "invalid --forward-to"},
	} {
		if err := tc.call(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.want)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("invalid rules reached Graph: %+v", *seen)
	}
}

func TestDeleteMailRuleDeletesByID(t *testing.T) {
	client, seen := settingsTestClient(t, replyDraftNoContentResponse)
	if err := client.DeleteMailRule(context.Background(), "", "AQ=="); err != nil {
		t.Fatalf("DeleteMailRule: %v", err)
	}
	req := settingsOnlyRequest(t, *seen)
	if req.method != http.MethodDelete || req.path != "/v1.0/me/mailFolders/inbox/messageRules/AQ%3D%3D" || req.body != "" {
		t.Errorf("request = %s %s %q", req.method, req.path, req.body)
	}
}
