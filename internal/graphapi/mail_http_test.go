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

// mailRequest is what a fake Graph saw of one request.
type mailRequest struct {
	method      string
	path        string
	query       string
	prefer      []string
	contentType string
	accept      string
	body        []byte
}

func (r *mailRequest) json(t *testing.T) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatalf("decoding %s %s body %q: %v", r.method, r.path, r.body, err)
	}
	return got
}

// mailRecordingClient answers every request with respond and records it.
func mailRecordingClient(t *testing.T, respond func(*http.Request) *http.Response) (*Client, *[]mailRequest) {
	t.Helper()
	var requests []mailRequest
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		var body []byte
		if req.Body != nil {
			body, _ = io.ReadAll(req.Body)
		}
		requests = append(requests, mailRequest{
			method:      req.Method,
			path:        req.URL.EscapedPath(),
			query:       req.URL.RawQuery,
			prefer:      req.Header.Values("Prefer"),
			contentType: req.Header.Get("Content-Type"),
			accept:      req.Header.Get("Accept"),
			body:        body,
		})
		return respond(req)
	})
	return client, &requests
}

func mailJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("decoding want %q: %v", raw, err)
	}
	return v
}

func assertMailRequest(t *testing.T, got *mailRequest, method, path, wantBody string) {
	t.Helper()
	if got.method != method || got.path != path {
		t.Errorf("request = %s %s, want %s %s", got.method, got.path, method, path)
	}
	if wantBody == "" {
		if len(got.body) != 0 {
			t.Errorf("%s %s body = %q, want none", method, path, got.body)
		}
		return
	}
	if got.contentType != "application/json" {
		t.Errorf("%s %s Content-Type = %q, want application/json", method, path, got.contentType)
	}
	if body, want := got.json(t), mailJSON(t, wantBody); !reflect.DeepEqual(body, want) {
		t.Errorf("%s %s body = %v, want %v", method, path, body, want)
	}
}

func TestSendMessageSendsTheSDKRequestBody(t *testing.T) {
	client, requests := mailRecordingClient(t, graphEmptyResponse)
	err := client.SendMessage(context.Background(), "shared@example.com", &SendMessageOptions{
		Subject:     "S <b>",
		Body:        "B & c",
		To:          []string{"a@example.com"},
		CC:          []string{"c@example.com"},
		BCC:         []string{"b@example.com"},
		IsHTML:      true,
		Importance:  "high",
		ReadReceipt: true,
		Attachments: []AttachmentInput{{Name: "a.txt", ContentType: "text/plain", Content: []byte("hello")}},
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if len(*requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(*requests))
	}
	got := &(*requests)[0]
	assertMailRequest(t, got, http.MethodPost, "/v1.0/users/shared%40example.com/sendMail", `{
		"Message": {
			"@odata.type": "#microsoft.graph.message",
			"subject": "S <b>",
			"body": {"contentType": "html", "content": "B & c"},
			"toRecipients": [{"emailAddress": {"address": "a@example.com"}}],
			"ccRecipients": [{"emailAddress": {"address": "c@example.com"}}],
			"bccRecipients": [{"emailAddress": {"address": "b@example.com"}}],
			"attachments": [{"@odata.type": "#microsoft.graph.fileAttachment", "name": "a.txt", "contentType": "text/plain", "contentBytes": "aGVsbG8="}],
			"importance": "high",
			"isReadReceiptRequested": true
		},
		"SaveToSentItems": true
	}`)
	if strings.Contains(string(got.body), `\u003c`) {
		t.Errorf("body %s escapes HTML, which changes the size the 4 MB limit measures", got.body)
	}
}

func TestSendMessageMinimalBodyKeepsEmptyRecipientList(t *testing.T) {
	client, requests := mailRecordingClient(t, graphEmptyResponse)
	if err := client.SendMessage(context.Background(), "", &SendMessageOptions{}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	assertMailRequest(t, &(*requests)[0], http.MethodPost, "/v1.0/me/sendMail", `{
		"Message": {"@odata.type": "#microsoft.graph.message", "subject": "", "body": {"contentType": "text", "content": ""}, "toRecipients": []},
		"SaveToSentItems": true
	}`)
}

func TestMessagePatchesSendTheSDKBodies(t *testing.T) {
	tests := []struct {
		name string
		call func(*Client) error
		want string
	}{
		{"mark unread", func(c *Client) error { return c.MarkMessage(context.Background(), "", "m1", false) },
			`{"@odata.type":"#microsoft.graph.message","isRead":false}`},
		{"flag complete", func(c *Client) error { return c.FlagMessage(context.Background(), "", "m1", "complete") },
			`{"@odata.type":"#microsoft.graph.message","flag":{"flagStatus":"complete"}}`},
		{"importance low", func(c *Client) error { return c.SetImportance(context.Background(), "", "m1", "low") },
			`{"@odata.type":"#microsoft.graph.message","importance":"low"}`},
		{"categories", func(c *Client) error {
			return c.CategorizeMessage(context.Background(), "", "m1", []string{"Red", "Blue"})
		}, `{"@odata.type":"#microsoft.graph.message","categories":["Red","Blue"]}`},
		{"clear categories", func(c *Client) error { return c.CategorizeMessage(context.Background(), "", "m1", []string{}) },
			`{"@odata.type":"#microsoft.graph.message","categories":[]}`},
		{"nil categories", func(c *Client) error { return c.CategorizeMessage(context.Background(), "", "m1", nil) },
			`{"@odata.type":"#microsoft.graph.message"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
				return graphJSONResponse(req, `{"id":"m1"}`)
			})
			if err := tc.call(client); err != nil {
				t.Fatalf("call: %v", err)
			}
			if len(*requests) != 1 {
				t.Fatalf("requests = %d, want 1", len(*requests))
			}
			assertMailRequest(t, &(*requests)[0], http.MethodPatch, "/v1.0/me/messages/m1", tc.want)
		})
	}
}

func TestMessagePatchesRejectInvalidValuesWithoutRequest(t *testing.T) {
	client, requests := mailRecordingClient(t, graphEmptyResponse)
	if err := client.SetImportance(context.Background(), "", "m1", "urgent"); err == nil || !strings.Contains(err.Error(), "invalid importance") {
		t.Errorf("SetImportance error = %v, want invalid importance", err)
	}
	if err := client.FlagMessage(context.Background(), "", "m1", "done"); err == nil || !strings.Contains(err.Error(), "invalid flag status") {
		t.Errorf("FlagMessage error = %v, want invalid flag status", err)
	}
	if len(*requests) != 0 {
		t.Errorf("requests = %d, want 0", len(*requests))
	}
}

func TestMoveMessageSendsDestinationWithImmutableIDs(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"id":"moved-id"}`)
	})
	client.SetImmutableIDs(true)
	receipt, err := client.MoveMessage(context.Background(), "shared@example.com", "m1", "archive")
	if err != nil {
		t.Fatalf("MoveMessage: %v", err)
	}
	got := &(*requests)[0]
	assertMailRequest(t, got, http.MethodPost, "/v1.0/users/shared%40example.com/messages/m1/move", `{"DestinationId":"archive"}`)
	if !reflect.DeepEqual(got.prefer, []string{`IdType="ImmutableId"`}) {
		t.Errorf("Prefer = %q, want the immutable ID preference", got.prefer)
	}
	want := &MoveMessageReceipt{SourceID: "m1", ID: "moved-id", Status: "succeeded", Code: "move_succeeded"}
	if !reflect.DeepEqual(receipt, want) {
		t.Errorf("receipt = %#v, want %#v", receipt, want)
	}
}

func TestMoveMessageRejectsResponseWithoutID(t *testing.T) {
	client, _ := mailRecordingClient(t, graphEmptyResponse)
	if _, err := client.MoveMessage(context.Background(), "", "m1", "archive"); err == nil || err.Error() != "move message: graph returned no message response" {
		t.Fatalf("MoveMessage error = %v, want nil-response error", err)
	}
}

func TestReplyAndForwardSendPascalCaseActionBodies(t *testing.T) {
	tests := []struct {
		name string
		call func(*Client) error
		path string
		want string
	}{
		{"plain reply", func(c *Client) error {
			return c.ReplyMessage(context.Background(), "", "m1", &ReplyOptions{Body: "hi"})
		}, "/v1.0/me/messages/m1/reply", `{"Comment":"<div>hi</div>"}`},
		{"HTML reply all", func(c *Client) error {
			return c.ReplyMessage(context.Background(), "", "m1", &ReplyOptions{Body: "<p>x</p>", ReplyAll: true, IsHTML: true})
		}, "/v1.0/me/messages/m1/replyAll", `{"Message":{"@odata.type":"#microsoft.graph.message","body":{"contentType":"html","content":"<p>x</p>"}}}`},
		{"plain forward", func(c *Client) error {
			return c.ForwardMessage(context.Background(), "", "m1", &ForwardOptions{To: []string{"a@example.com"}, Comment: "fw"})
		}, "/v1.0/me/messages/m1/forward", `{"Comment":"<div>fw</div>","ToRecipients":[{"emailAddress":{"address":"a@example.com"}}]}`},
		{"plain forward with cc", func(c *Client) error {
			return c.ForwardMessage(context.Background(), "", "m1", &ForwardOptions{To: []string{"a@example.com"}, Cc: []string{"c@example.com"}, Comment: "fw"})
		}, "/v1.0/me/messages/m1/forward", `{"Comment":"<div>fw</div>","Message":{"@odata.type":"#microsoft.graph.message",` +
			`"toRecipients":[{"emailAddress":{"address":"a@example.com"}}],"ccRecipients":[{"emailAddress":{"address":"c@example.com"}}]}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, requests := mailRecordingClient(t, graphEmptyResponse)
			if err := tc.call(client); err != nil {
				t.Fatalf("call: %v", err)
			}
			assertMailRequest(t, &(*requests)[0], http.MethodPost, tc.path, tc.want)
		})
	}
}

func TestHTMLReplyDraftCreatesWithEmptyJSONBody(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		if req.Method == http.MethodPost {
			return graphJSONResponse(req, `{"id":"draft-id","subject":"RE: Hi","body":{"contentType":"html","content":"<html><body></body></html>"}}`)
		}
		return graphJSONResponse(req, `{"id":"draft-id"}`)
	})
	if _, err := client.CreateReplyDraft(context.Background(), "", "m1", &CreateReplyDraftOptions{Body: "<p>x</p>", IsHTML: true}); err != nil {
		t.Fatalf("CreateReplyDraft: %v", err)
	}
	create := (*requests)[0]
	if create.method != http.MethodPost || create.path != "/v1.0/me/messages/m1/createReply" {
		t.Fatalf("first request = %s %s, want createReply", create.method, create.path)
	}
	if len(create.body) != 0 || create.contentType != "application/json" {
		t.Errorf("createReply body = %q with Content-Type %q, want an empty JSON body", create.body, create.contentType)
	}
	assertMailRequest(t, &(*requests)[1], http.MethodPatch, "/v1.0/me/messages/draft-id",
		`{"@odata.type":"#microsoft.graph.message","subject":"Re: Hi","body":{"contentType":"html","content":"<html><body><p>x</p></body></html>"}}`)
}

func TestGetWellKnownMailFolderMapsFolder(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"id":"wk-id","displayName":"Inbox","totalItemCount":3,"unreadItemCount":2,"childFolderCount":1,"parentFolderId":"root"}`)
	})
	folder, err := client.GetWellKnownMailFolder(context.Background(), "shared@example.com", "inbox")
	if err != nil {
		t.Fatalf("GetWellKnownMailFolder: %v", err)
	}
	assertMailRequest(t, &(*requests)[0], http.MethodGet, "/v1.0/users/shared%40example.com/mailFolders/inbox", "")
	want := &MailFolder{ID: "wk-id", WellKnownName: "inbox", DisplayName: "Inbox", TotalCount: 3, UnreadCount: 2, ChildFolderCount: 1, ParentFolderID: "root"}
	if !reflect.DeepEqual(folder, want) {
		t.Errorf("folder = %#v, want %#v", folder, want)
	}
}

func TestListDraftsRequestsAndMapsDrafts(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[{"id":"d1","subject":"S","toRecipients":[{"emailAddress":{"address":"a@example.com"}}],`+
			`"ccRecipients":[{"emailAddress":{"name":"No address"}}],"body":{"contentType":"html","content":"<p>x</p>"},"createdDateTime":"2026-01-01T10:00:00Z"}]}`)
	})
	drafts, err := client.ListDrafts(context.Background(), "", 0)
	if err != nil {
		t.Fatalf("ListDrafts: %v", err)
	}
	got := &(*requests)[0]
	assertMailRequest(t, got, http.MethodGet, "/v1.0/me/mailFolders/drafts/messages", "")
	if got.query != "$select=id,subject,toRecipients,ccRecipients,bccRecipients,body,createdDateTime&$top=25" {
		t.Errorf("query = %q, want drafts select and default top", got.query)
	}
	want := []DraftMessage{{ID: "d1", Subject: "S", To: []string{"a@example.com"}, Cc: []string{}, Bcc: []string{}, Body: "<p>x</p>", Created: "2026-01-01T10:00:00Z"}}
	if !reflect.DeepEqual(drafts, want) {
		t.Errorf("drafts = %#v, want %#v", drafts, want)
	}
}

func TestDeleteDraftChecksThenDeletes(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		if req.Method == http.MethodGet {
			return graphJSONResponse(req, `{"id":"d1","isDraft":true}`)
		}
		return graphEmptyResponse(req)
	})
	if err := client.DeleteDraft(context.Background(), "shared@example.com", "d1"); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	if len(*requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(*requests))
	}
	assertMailRequest(t, &(*requests)[0], http.MethodGet, "/v1.0/users/shared%40example.com/messages/d1", "")
	if (*requests)[0].query != "$select=isDraft" {
		t.Errorf("draft check query = %q, want $select=isDraft", (*requests)[0].query)
	}
	assertMailRequest(t, &(*requests)[1], http.MethodDelete, "/v1.0/users/shared%40example.com/messages/d1", "")
}

func TestDeleteDraftRefusesANonDraft(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"id":"d1","isDraft":false}`)
	})
	if err := client.DeleteDraft(context.Background(), "", "d1"); err == nil || !strings.Contains(err.Error(), "is not a draft") {
		t.Fatalf("DeleteDraft error = %v, want not-a-draft refusal", err)
	}
	if len(*requests) != 1 {
		t.Errorf("requests = %d, want only the draft check", len(*requests))
	}
}

func TestListMessagesMapsMessageFields(t *testing.T) {
	client, _ := mailRecordingClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[{"id":"m1","subject":"one","from":{"emailAddress":{"address":"f@example.com","name":"F"}},`+
			`"toRecipients":[{"emailAddress":{"address":"t@example.com"}}],"ccRecipients":[],"receivedDateTime":"2026-01-02T10:00:00Z",`+
			`"createdDateTime":"2026-01-02T09:00:00+02:00","lastModifiedDateTime":"2026-01-02T11:00:00.123Z","isRead":true,"hasAttachments":true,`+
			`"bodyPreview":"p","categories":["Red"],"conversationId":"conv","flag":{"flagStatus":"flagged"},"internetMessageId":"<x@y>",`+
			`"parentFolderId":"pf","changeKey":"ck"},{"id":"m2","flag":{"flagStatus":"unknown"},"categories":[]}]}`)
	})
	messages, err := client.ListMessages(context.Background(), "", &ListMessagesOptions{Top: 2})
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	want := []MailMessage{
		{
			ID: "m1", ParentFolderID: "pf", ChangeKey: "ck", Subject: "one", From: "f@example.com",
			To: []string{"t@example.com"}, Cc: []string{}, Bcc: []string{}, ReplyTo: []string{},
			ReceivedAt: "2026-01-02T10:00:00Z", IsRead: true, HasAttachments: true, BodyPreview: "p",
			Categories: []string{"Red"}, ConversationID: "conv", Flag: &MailFollowupFlag{Status: "flagged"},
			InternetMessageID: "<x@y>", CreatedAt: "2026-01-02T09:00:00+02:00", ModifiedAt: "2026-01-02T11:00:00Z",
		},
		{ID: "m2", To: []string{}, Cc: []string{}, Bcc: []string{}, ReplyTo: []string{}},
	}
	if !reflect.DeepEqual(messages, want) {
		t.Errorf("messages =\n%#v\nwant\n%#v", messages, want)
	}
}

func TestGetMessagesBatchSendsTheSDKBatchShape(t *testing.T) {
	var payload struct {
		Requests []map[string]any `json:"requests"`
	}
	var requests *[]mailRequest
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		recorded := *requests
		_ = json.Unmarshal(recorded[len(recorded)-1].body, &payload)
		parts := make([]string, 0, len(payload.Requests))
		for _, step := range payload.Requests {
			parts = append(parts, `{"id":"`+step["id"].(string)+`","status":200,"headers":{"Content-Type":"application/json",`+
				`"Preference-Applied":"outlook.body-content-type=\"text\""},"body":{"id":"one","body":{"contentType":"text","content":"x"}}}`)
		}
		return graphJSONResponse(req, `{"responses":[`+strings.Join(parts, ",")+`]}`)
	})
	client.SetImmutableIDs(true)
	if _, err := client.GetMessagesBatch(context.Background(), "shared@example.com", []string{"one"}, MessageBodyText); err != nil {
		t.Fatalf("GetMessagesBatch: %v", err)
	}
	got := &(*requests)[0]
	if got.method != http.MethodPost || got.path != "/v1.0/$batch" || got.contentType != "application/json" {
		t.Errorf("request = %s %s (%s), want a JSON POST to /$batch", got.method, got.path, got.contentType)
	}
	if len(payload.Requests) != 1 {
		t.Fatalf("batch steps = %d, want 1", len(payload.Requests))
	}
	step := payload.Requests[0]
	if id, _ := step["id"].(string); len(id) != 36 {
		t.Errorf("step id = %q, want a UUID", id)
	}
	delete(step, "id")
	want := map[string]any{
		"method":    "GET",
		"url":       "/users/shared%40example.com/messages/one?%24select=" + strings.Join(messageDetailSelect, ","),
		"headers":   map[string]any{"accept": "application/json", "prefer": `outlook.body-content-type="text",IdType="ImmutableId"`},
		"body":      nil,
		"dependsOn": []any{},
	}
	if !reflect.DeepEqual(step, want) {
		t.Errorf("batch step = %v, want %v", step, want)
	}
}

func TestGetMessageMIMEAcceptsRawContent(t *testing.T) {
	client, requests := mailRecordingClient(t, func(req *http.Request) *http.Response {
		return graphRawResponse(req, "text/plain", "MIME")
	})
	if _, err := client.GetMessageMIME(context.Background(), "", "m1"); err != nil {
		t.Fatalf("GetMessageMIME: %v", err)
	}
	got := &(*requests)[0]
	if got.path != "/v1.0/me/messages/m1/$value" || got.accept != "application/octet-stream, application/json" {
		t.Errorf("request = %s (Accept %q), want the message $value with the SDK's Accept", got.path, got.accept)
	}
}
