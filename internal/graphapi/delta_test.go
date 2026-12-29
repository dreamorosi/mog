package graphapi

import (
	"encoding/json"
	"testing"
)

func TestValidateDeltaContinuation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url   string
		scope graphContinuationScope
	}{
		{
			url:   "https://graph.microsoft.com/v1.0/me/mailFolders/inbox/messages/delta?$deltatoken=abc",
			scope: mailMessagesDeltaScope("", "inbox"),
		},
		{
			url:   "https://graph.microsoft.us/v1.0/me/contacts/delta?$skiptoken=xyz",
			scope: continuationScope("graph.microsoft.us", "/v1.0/me/contacts/delta"),
		},
		{
			url:   "https://microsoftgraph.chinacloudapi.cn/v1.0/me/calendarView/delta?$deltatoken=q",
			scope: continuationScope("microsoftgraph.chinacloudapi.cn", "/v1.0/me/calendarView/delta"),
		},
	}
	for _, tc := range tests {
		if err := validateGraphContinuation(tc.url, tc.scope); err != nil {
			t.Errorf("expected %q to be accepted, got %v", tc.url, err)
		}
	}
}

func TestDeltaWireItemMarksRemoved(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]bool{
		`{"id":"a"}`: false,
		`{"id":"a","@removed":{"reason":"deleted"}}`: true,
		`{"id":"a","@removed":{}}`:                   true,
	} {
		var item deltaWireItem[contactWire]
		if err := json.Unmarshal([]byte(body), &item); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if item.removed != want || item.item.ID != "a" {
			t.Errorf("%s: removed = %t, id = %q; want %t, a", body, item.removed, item.item.ID, want)
		}
	}
}
