package graphapi

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestGetScheduleQueriesFreeBusy(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[
			{"scheduleId":"alice@example.com","availabilityView":"0220",
			 "scheduleItems":[
				{"status":"busy","subject":"Review","start":{"dateTime":"2026-12-07T09:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-12-07T10:00:00.0000000","timeZone":"UTC"}},
				{"status":"somethingNew"}
			 ]},
			{"scheduleId":"bob@example.com","availabilityView":"0000","scheduleItems":[]}
		]}`)
	})
	loc := time.FixedZone("UTC+2", 2*60*60)
	start := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	end := time.Date(2026, 12, 7, 18, 30, 0, 0, loc)
	got, err := client.GetSchedule(context.Background(), []string{"alice@example.com", "bob@example.com"}, start, end)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}
	req := settingsOnlyRequest(t, *seen)
	if req.method != http.MethodPost || req.path != "/v1.0/me/calendar/getSchedule" || req.query != "" {
		t.Errorf("request = %s %s?%s", req.method, req.path, req.query)
	}
	if ct := req.header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	settingsAssertJSON(t, req.body, `{
		"Schedules":["alice@example.com","bob@example.com"],
		"StartTime":{"dateTime":"2026-12-07T08:00:00","timeZone":"UTC"},
		"EndTime":{"dateTime":"2026-12-07T16:30:00","timeZone":"UTC"},
		"AvailabilityViewInterval":30}`)
	want := []ScheduleInfo{
		{Email: "alice@example.com", Availability: "0220", Items: []ScheduleItem{
			{Status: "busy", Start: "2026-12-07T09:00:00Z", End: "2026-12-07T10:00:00Z", Subject: "Review"},
			{},
		}},
		{Email: "bob@example.com", Availability: "0000"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("schedules = %+v, want %+v", got, want)
	}
}

func TestGetScheduleWrapsGraphErrors(t *testing.T) {
	client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusBadRequest, "ErrorInvalidParameter", "Bad schedule.")
	})
	_, err := client.GetSchedule(context.Background(), []string{"alice@example.com"}, time.Now(), time.Now().Add(time.Hour))
	if err == nil || err.Error() != "getting schedule: Bad schedule." {
		t.Fatalf("error = %v", err)
	}
	if code, status := ErrorMetadata(err); code != "ErrorInvalidParameter" || status != http.StatusBadRequest {
		t.Errorf("ErrorMetadata = (%q, %d)", code, status)
	}
}

func TestGetScheduleRejectsBadEmailsBeforeGraph(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[]}`)
	})
	if _, err := client.GetSchedule(context.Background(), []string{"alice@example.com", "nope"}, time.Now(), time.Now()); err == nil {
		t.Fatal("want an error")
	}
	if len(*seen) != 0 {
		t.Errorf("invalid emails reached Graph: %+v", *seen)
	}
}
