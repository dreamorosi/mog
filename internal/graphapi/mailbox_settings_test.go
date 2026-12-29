package graphapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestGetAutoReplySelectsAutomaticReplies(t *testing.T) {
	for _, tc := range []struct {
		target, path string
	}{
		{"", "/v1.0/me/mailboxSettings"},
		{"shared@example.com", "/v1.0/users/shared%40example.com/mailboxSettings"},
	} {
		client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
			return graphJSONResponse(req, `{"automaticRepliesSetting":{
				"status":"scheduled","externalAudience":"contactsOnly",
				"internalReplyMessage":"<p>Away</p>","externalReplyMessage":"Out",
				"scheduledStartDateTime":{"dateTime":"2026-12-24T09:00:00.0000000","timeZone":"UTC"},
				"scheduledEndDateTime":{"dateTime":"2026-12-31T17:30:00.0000000","timeZone":"UTC"}}}`)
		})
		got, err := client.GetAutoReply(context.Background(), tc.target)
		if err != nil {
			t.Fatalf("GetAutoReply(%q): %v", tc.target, err)
		}
		req := settingsOnlyRequest(t, *seen)
		if req.method != http.MethodGet || req.path != tc.path || req.query != "$select=automaticRepliesSetting" {
			t.Errorf("request = %s %s?%s, want GET %s?$select=automaticRepliesSetting", req.method, req.path, req.query, tc.path)
		}
		want := AutoReplySettings{
			Status:           "scheduled",
			InternalMessage:  "<p>Away</p>",
			ExternalMessage:  "Out",
			StartTime:        "2026-12-24T09:00:00Z",
			EndTime:          "2026-12-31T17:30:00Z",
			ExternalAudience: "contactsOnly",
		}
		if *got != want {
			t.Errorf("settings = %+v, want %+v", *got, want)
		}
	}
}

func TestGetAutoReplyWithoutSettingIsDisabled(t *testing.T) {
	for _, body := range []string{`{}`, `{"automaticRepliesSetting":null}`} {
		client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
			return graphJSONResponse(req, body)
		})
		got, err := client.GetAutoReply(context.Background(), "")
		if err != nil {
			t.Fatalf("GetAutoReply: %v", err)
		}
		if want := (AutoReplySettings{Status: "disabled", ExternalAudience: "none"}); *got != want {
			t.Errorf("body %s: settings = %+v, want %+v", body, *got, want)
		}
	}
}

func TestGetAutoReplyDropsUnknownEnumValues(t *testing.T) {
	client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"automaticRepliesSetting":{"status":"unknownFutureValue","externalAudience":"everyone"}}`)
	})
	got, err := client.GetAutoReply(context.Background(), "")
	if err != nil {
		t.Fatalf("GetAutoReply: %v", err)
	}
	if *got != (AutoReplySettings{}) {
		t.Errorf("settings = %+v, want zero", *got)
	}
}

func TestGetAutoReplyEmptyResponse(t *testing.T) {
	client, _ := settingsTestClient(t, graphEmptyResponse)
	if _, err := client.GetAutoReply(context.Background(), ""); !errors.Is(err, errNilResponse) {
		t.Fatalf("error = %v, want errNilResponse", err)
	}
}

func TestGetAutoReplyNotesPersonalAccounts(t *testing.T) {
	client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusInternalServerError, "MailboxNotEnabledForRESTAPI", "REST API is not yet supported for this mailbox.")
	})
	_, err := client.GetAutoReply(context.Background(), "")
	if err == nil || !strings.HasPrefix(err.Error(), "getting mailbox settings: MailboxNotEnabledForRESTAPI") ||
		!strings.Contains(err.Error(), "work/school") {
		t.Fatalf("error = %v, want the personal-account note", err)
	}
}

func TestSetAutoReplyPatchesMailboxSettings(t *testing.T) {
	for _, tc := range []struct {
		name                                         string
		target, status, internal, external, from, to string
		audience, path, body                         string
	}{
		{
			name:   "scheduled",
			target: "", status: "scheduled", internal: "Away", external: "Out",
			from: "2026-12-24T09:00:00", to: "2026-12-31T17:30:00", audience: "all",
			path: "/v1.0/me/mailboxSettings",
			body: `{"automaticRepliesSetting":{"status":"scheduled","internalReplyMessage":"Away","externalReplyMessage":"Out",
				"externalAudience":"all",
				"scheduledStartDateTime":{"dateTime":"2026-12-24T09:00:00","timeZone":"UTC"},
				"scheduledEndDateTime":{"dateTime":"2026-12-31T17:30:00","timeZone":"UTC"}}}`,
		},
		{
			name:   "disabled",
			target: "shared@example.com", status: "disabled",
			path: "/v1.0/users/shared%40example.com/mailboxSettings",
			body: `{"automaticRepliesSetting":{"status":"disabled"}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
				return graphJSONResponse(req, `{"automaticRepliesSetting":{"status":"disabled"}}`)
			})
			if err := client.SetAutoReply(context.Background(), tc.target, tc.status, tc.internal, tc.external, tc.from, tc.to, tc.audience); err != nil {
				t.Fatalf("SetAutoReply: %v", err)
			}
			req := settingsOnlyRequest(t, *seen)
			if req.method != http.MethodPatch || req.path != tc.path || req.query != "" {
				t.Errorf("request = %s %s?%s, want PATCH %s", req.method, req.path, req.query, tc.path)
			}
			settingsAssertJSON(t, req.body, tc.body)
		})
	}
}

func TestSetAutoReplyRejectsBadValuesBeforeGraph(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{}`)
	})
	ctx := context.Background()
	if err := client.SetAutoReply(ctx, "", "on", "", "", "", "", ""); err == nil || !strings.Contains(err.Error(), `invalid status "on"`) {
		t.Errorf("bad status error = %v", err)
	}
	if err := client.SetAutoReply(ctx, "", "disabled", "", "", "", "", "everyone"); err == nil || !strings.Contains(err.Error(), `invalid audience "everyone"`) {
		t.Errorf("bad audience error = %v", err)
	}
	if len(*seen) != 0 {
		t.Errorf("invalid settings reached Graph: %+v", *seen)
	}
}
