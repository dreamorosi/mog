package graphapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// calendarRequest is one request seen by a calendar test transport.
type calendarRequest struct {
	method, path, prefer string
	query                url.Values
	body                 string
}

func calendarRecorder(t *testing.T, reqs *[]calendarRequest, respond func(req *http.Request) *http.Response) roundTripFunc {
	t.Helper()
	return func(req *http.Request) *http.Response {
		var body []byte
		if req.Body != nil {
			body, _ = io.ReadAll(req.Body)
		}
		*reqs = append(*reqs, calendarRequest{
			method: req.Method, path: req.URL.EscapedPath(), prefer: req.Header.Get("Prefer"),
			query: req.URL.Query(), body: string(body),
		})
		return respond(req)
	}
}

func assertCalendarJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("request body %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want %q: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("request body = %s\nwant %s", got, want)
	}
}

const calendarFullEventJSON = `{
	"id":"ev-1","subject":"Planning","originalStartTimeZone":"Pacific Standard Time","originalEndTimeZone":null,
	"start":{"dateTime":"2030-01-15T09:00:00.0000000","timeZone":"UTC"},
	"end":{"dateTime":"2030-01-15T10:00:00.0000000"},
	"location":{"displayName":"Room 1"},
	"organizer":{"emailAddress":{"name":"Org","address":"org@example.com"}},
	"attendees":[
		{"emailAddress":{"name":"Alex","address":"alex@example.com"},"type":"optional","status":{"response":"accepted","time":"2026-08-17T12:00:00.1234567Z"}},
		{"emailAddress":{"name":"NoAddr"},"type":"weird","status":{"response":"bogus","time":"2026-08-17T12:00:00+02:00"}},
		{"type":"resource"}
	],
	"responseStatus":{"response":"tentativelyAccepted","time":"0001-01-01T00:00:00Z"},
	"isAllDay":false,"isOnlineMeeting":true,"onlineMeetingUrl":"https://teams.example.com/x","showAs":"busy",
	"bodyPreview":"Prev","body":{"contentType":"html","content":"<p>x</p>"},
	"iCalUId":"ical","changeKey":"ck","createdDateTime":"2026-08-17T10:00:00.5Z","lastModifiedDateTime":"2026-08-17T10:01:00Z",
	"type":"exception","seriesMasterId":"m-1","originalStart":"2026-08-18T09:00:00Z","isCancelled":true,
	"isReminderOn":false,"reminderMinutesBeforeStart":15,"transactionId":"tx-1",
	"recurrence":{"pattern":{"type":"weekly","interval":2,"daysOfWeek":["monday","nope","friday"],"dayOfMonth":3,"month":4,"index":"second"},"range":{"type":"endDate","startDate":"2026-08-18","endDate":"2026-09-01","numberOfOccurrences":0}}
}`

func calendarFullEvent() CalendarEvent {
	off, fifteen := false, int32(15)
	return CalendarEvent{
		ID: "ev-1", Subject: "Planning",
		Start: "2030-01-15T09:00:00Z", End: "2030-01-15T10:00:00Z", StartTimeZone: "UTC",
		OriginalStartTimeZone: "Pacific Standard Time",
		Location:              "Room 1", Organizer: "org@example.com",
		Attendees: []string{"alex@example.com"},
		IsOnline:  true, OnlineURL: "https://teams.example.com/x", Status: "busy",
		Recurrence:  "Every 2 weeks on Monday, Sunday, Friday",
		BodyPreview: "Prev", Body: "<p>x</p>", BodyType: "html",
		ICalUID: "ical", ChangeKey: "ck", CreatedAt: "2026-08-17T10:00:00Z", ModifiedAt: "2026-08-17T10:01:00Z",
		EventType: "exception", SeriesMasterID: "m-1", OriginalStart: "2026-08-18T09:00:00Z", IsCancelled: true,
		IsReminderOn: &off, ReminderMinutes: &fifteen, TransactionID: "tx-1",
		AttendeeDetails: []AttendeeDetails{
			{Name: "Alex", Address: "alex@example.com", Type: "optional", Response: "accepted", ResponseTime: "2026-08-17T12:00:00Z"},
			{Name: "NoAddr", ResponseTime: "2026-08-17T12:00:00+02:00"},
			{Type: "resource"},
		},
		ResponseStatus: &EventResponseStatus{Response: "tentativelyAccepted", Time: "0001-01-01T00:00:00Z"},
		RecurrenceDetails: &RecurrenceDetails{
			PatternType: "weekly", Interval: 2, DaysOfWeek: []string{"monday", "sunday", "friday"},
			DayOfMonth: 3, Month: 4, Index: "second",
			RangeType: "endDate", StartDate: "2026-08-18", EndDate: "2026-09-01",
		},
	}
}

func TestCalendarListEventsRequestAndMapping(t *testing.T) {
	start := time.Date(2030, 1, 15, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	for _, tc := range []struct {
		name, target, calendar, wantPath string
	}{
		{"own default calendar", "", "", "/v1.0/me/calendarView"},
		{"shared named calendar", "shared@example.com", "cal/1", "/v1.0/users/shared%40example.com/calendars/cal%2F1/calendarView"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reqs []calendarRequest
			client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
				resp := graphJSONResponse(req, `{"value":[`+calendarFullEventJSON+`]}`)
				resp.Header.Set("Preference-Applied", `outlook.body-content-type="html"`)
				return resp
			}))
			events, err := client.ListEvents(context.Background(), tc.target, start, start.Add(90*time.Minute), tc.calendar, 0, BodyHTML)
			if err != nil {
				t.Fatal(err)
			}
			if len(reqs) != 1 || reqs[0].method != http.MethodGet || reqs[0].path != tc.wantPath {
				t.Fatalf("requests = %+v", reqs)
			}
			assertExactQuery(t, reqs[0].query, url.Values{
				"startDateTime": {"2030-01-15T08:30:00"},
				"endDateTime":   {"2030-01-15T10:00:00"},
				"$top":          {"25"},
				"$select":       {"id,subject,start,end,originalStartTimeZone,originalEndTimeZone,location,organizer,attendees,isAllDay,isOnlineMeeting,onlineMeetingUrl,showAs,bodyPreview,recurrence,iCalUId,changeKey,type,seriesMasterId,originalStart,isCancelled,isReminderOn,reminderMinutesBeforeStart,responseStatus,transactionId,body"},
				"$orderby":      {"start/dateTime"},
			})
			if reqs[0].prefer != `outlook.body-content-type="html"` {
				t.Errorf("Prefer = %q", reqs[0].prefer)
			}
			if want := []CalendarEvent{calendarFullEvent()}; !reflect.DeepEqual(events, want) {
				t.Errorf("events = %#v\nwant %#v", events, want)
			}
		})
	}
}

func TestCalendarListEventsRefusesUnappliedBodyPreference(t *testing.T) {
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[]}`)
	})
	_, err := client.ListEvents(context.Background(), "", time.Now(), time.Now().Add(time.Hour), "", 5, BodyText)
	if err == nil || !strings.Contains(err.Error(), "Preference-Applied") {
		t.Fatalf("err = %v, want a Preference-Applied mismatch", err)
	}
}

func TestCalendarGetEventRequestAndMapping(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, calendarFullEventJSON)
	}))
	event, err := client.GetEvent(context.Background(), "shared@example.com", "ev/1", BodyDefault)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].method != http.MethodGet || reqs[0].path != "/v1.0/users/shared%40example.com/events/ev%2F1" || reqs[0].prefer != "" || len(reqs[0].query) != 0 {
		t.Fatalf("requests = %+v", reqs)
	}
	if want := calendarFullEvent(); !reflect.DeepEqual(*event, want) {
		t.Errorf("event = %#v\nwant %#v", *event, want)
	}
}

func TestCalendarGetEventEmptyResponse(t *testing.T) {
	client := testGraphClient(t, graphEmptyResponse)
	if _, err := client.GetEvent(context.Background(), "", "ev-1", BodyDefault); !errors.Is(err, errNilResponse) {
		t.Fatalf("err = %v, want errNilResponse", err)
	}
}

func TestCalendarRecurrenceFormatting(t *testing.T) {
	for _, tc := range []struct{ recurrence, want string }{
		{`{"pattern":{"type":"daily","interval":1}}`, "Daily"},
		{`{"pattern":{"type":"daily","interval":3}}`, "Every 3 days"},
		{`{"pattern":{"type":"weekly"}}`, "Weekly on "},
		{`{"pattern":{"type":"absoluteMonthly","interval":2,"dayOfMonth":9}}`, "Every 2 months on day 9"},
		{`{"pattern":{"type":"relativeMonthly","daysOfWeek":["tuesday"]}}`, "Monthly on Tuesday"},
		{`{"pattern":{"type":"absoluteYearly"}}`, "Yearly on day 1"},
		{`{"pattern":{"type":"relativeYearly","interval":1,"daysOfWeek":["saturday","sunday"]}}`, "Yearly on Saturday, Sunday"},
		{`{"pattern":{"type":"hourly","interval":1}}`, ""},
		{`{"pattern":{"interval":3}}`, ""},
		{`{}`, ""},
	} {
		var r calendarWireRecurrence
		if err := json.Unmarshal([]byte(tc.recurrence), &r); err != nil {
			t.Fatal(err)
		}
		if got := calendarFormatRecurrence(&r); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.recurrence, got, tc.want)
		}
	}
}

func TestCalendarCreateEventRequest(t *testing.T) {
	minutes := int32(10)
	start := time.Date(2030, 1, 15, 0, 0, 0, 0, time.UTC)
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, calendarFullEventJSON)
	}))
	event, err := client.CreateEvent(context.Background(), "shared@example.com", &CreateEventOptions{
		CalendarID: "cal/1", Subject: "All", Start: start, End: start.Add(24 * time.Hour), IsAllDay: true, TimeZone: "Europe/Rome",
		Location: "Room <1> & co", Attendees: []string{"a@example.com", "b@example.com"}, IsOnlineMeeting: true, Recurrence: "weekly",
		TransactionID: "tx-123", ReminderMinutes: &minutes, Body: &EventBodyInput{Content: "<p>Hi & bye</p>", HTML: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].method != http.MethodPost || reqs[0].path != "/v1.0/users/shared%40example.com/calendars/cal%2F1/events" {
		t.Fatalf("requests = %+v", reqs)
	}
	assertCalendarJSON(t, reqs[0].body, `{
		"@odata.type":"#microsoft.graph.event",
		"subject":"All",
		"start":{"dateTime":"2030-01-15T00:00:00","timeZone":"Europe/Rome"},
		"end":{"dateTime":"2030-01-16T00:00:00","timeZone":"Europe/Rome"},
		"isAllDay":true,"isOnlineMeeting":true,"isReminderOn":true,"reminderMinutesBeforeStart":10,
		"transactionId":"tx-123",
		"body":{"contentType":"html","content":"<p>Hi & bye</p>"},
		"location":{"displayName":"Room <1> & co"},
		"attendees":[
			{"@odata.type":"#microsoft.graph.attendee","emailAddress":{"address":"a@example.com"},"type":"required"},
			{"@odata.type":"#microsoft.graph.attendee","emailAddress":{"address":"b@example.com"},"type":"required"}
		],
		"recurrence":{"pattern":{"type":"weekly","interval":1,"daysOfWeek":["tuesday"]},"range":{"type":"noEnd","startDate":"2030-01-15"}}
	}`)
	if want := calendarFullEvent(); !reflect.DeepEqual(*event, want) {
		t.Errorf("event = %#v\nwant %#v", *event, want)
	}
}

func TestCalendarCreateEventMinimalAndRecurrenceBodies(t *testing.T) {
	start := time.Date(2030, 1, 15, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	off := false
	for _, tc := range []struct {
		name string
		opts CreateEventOptions
		want string
	}{
		{"plain", CreateEventOptions{Subject: "Plain"},
			`{"@odata.type":"#microsoft.graph.event","subject":"Plain","isAllDay":false,"isOnlineMeeting":false,
			"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T09:30:00","timeZone":"UTC"}}`},
		{"daily, empty body, no reminder", CreateEventOptions{Recurrence: "daily", ReminderOn: &off, Body: &EventBodyInput{}},
			`{"@odata.type":"#microsoft.graph.event","subject":"","isAllDay":false,"isOnlineMeeting":false,"isReminderOn":false,
			"body":{"contentType":"text","content":""},
			"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T09:30:00","timeZone":"UTC"},
			"recurrence":{"pattern":{"type":"daily","interval":1},"range":{"type":"noEnd","startDate":"2030-01-15"}}}`},
		{"weekdays", CreateEventOptions{Subject: "W", Recurrence: "weekdays"},
			`{"@odata.type":"#microsoft.graph.event","subject":"W","isAllDay":false,"isOnlineMeeting":false,
			"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T09:30:00","timeZone":"UTC"},
			"recurrence":{"pattern":{"type":"weekly","interval":1,"daysOfWeek":["monday","tuesday","wednesday","thursday","friday"]},"range":{"type":"noEnd","startDate":"2030-01-15"}}}`},
		{"monthly", CreateEventOptions{Subject: "M", Recurrence: "monthly"},
			`{"@odata.type":"#microsoft.graph.event","subject":"M","isAllDay":false,"isOnlineMeeting":false,
			"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T09:30:00","timeZone":"UTC"},
			"recurrence":{"pattern":{"type":"absoluteMonthly","interval":1,"dayOfMonth":15},"range":{"type":"noEnd","startDate":"2030-01-15"}}}`},
		{"yearly", CreateEventOptions{Subject: "Y", Recurrence: "yearly"},
			`{"@odata.type":"#microsoft.graph.event","subject":"Y","isAllDay":false,"isOnlineMeeting":false,
			"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T09:30:00","timeZone":"UTC"},
			"recurrence":{"pattern":{"type":"absoluteYearly","interval":1,"dayOfMonth":15,"month":1},"range":{"type":"noEnd","startDate":"2030-01-15"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reqs []calendarRequest
			client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
				return graphJSONResponse(req, `{"id":"ev-1"}`)
			}))
			opts := tc.opts
			opts.Start, opts.End = start, start.Add(time.Hour)
			if _, err := client.CreateEvent(context.Background(), "", &opts); err != nil {
				t.Fatal(err)
			}
			if len(reqs) != 1 || reqs[0].path != "/v1.0/me/events" {
				t.Fatalf("requests = %+v", reqs)
			}
			assertCalendarJSON(t, reqs[0].body, tc.want)
		})
	}
}

func TestCalendarUpdateEventPatchesOnlySetFields(t *testing.T) {
	subject, empty := "New", ""
	start := time.Date(2030, 1, 15, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	timed, minutes := false, int32(10)
	for _, tc := range []struct {
		name string
		opts UpdateEventOptions
		want string
	}{
		{"nothing", UpdateEventOptions{}, `{"@odata.type":"#microsoft.graph.event"}`},
		{"timed move", UpdateEventOptions{Subject: &subject, Start: &start, AllDay: &timed},
			`{"@odata.type":"#microsoft.graph.event","subject":"New","isAllDay":false,"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"}}`},
		{"clear subject and location", UpdateEventOptions{Subject: &empty, Location: &empty, ReminderMinutes: &minutes},
			`{"@odata.type":"#microsoft.graph.event","subject":"","location":{"displayName":""},"isReminderOn":true,"reminderMinutesBeforeStart":10}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reqs []calendarRequest
			client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
				return graphJSONResponse(req, calendarFullEventJSON)
			}))
			opts := tc.opts
			opts.EventID = "ev/1"
			event, err := client.UpdateEvent(context.Background(), "shared@example.com", &opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(reqs) != 1 || reqs[0].method != http.MethodPatch || reqs[0].path != "/v1.0/users/shared%40example.com/events/ev%2F1" {
				t.Fatalf("requests = %+v", reqs)
			}
			assertCalendarJSON(t, reqs[0].body, tc.want)
			if want := calendarFullEvent(); !reflect.DeepEqual(*event, want) {
				t.Errorf("event = %#v\nwant %#v", *event, want)
			}
		})
	}
}

func TestCalendarDeleteAndRespondRequests(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusAccepted, Header: http.Header{}, Body: http.NoBody, Request: req}
	}))
	ctx := context.Background()
	if err := client.DeleteEvent(ctx, "shared@example.com", "ev/1"); err != nil {
		t.Fatal(err)
	}
	for _, response := range []string{"accept", "decline", "tentative"} {
		if err := client.RespondToEvent(ctx, "", "ev-1", response); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.RespondToEvent(ctx, "", "ev-1", "maybe"); err == nil || !strings.Contains(err.Error(), "invalid response") {
		t.Errorf("RespondToEvent(maybe) = %v", err)
	}
	want := []calendarRequest{
		{method: http.MethodDelete, path: "/v1.0/users/shared%40example.com/events/ev%2F1"},
		{method: http.MethodPost, path: "/v1.0/me/events/ev-1/accept", body: "{}"},
		{method: http.MethodPost, path: "/v1.0/me/events/ev-1/decline", body: "{}"},
		{method: http.MethodPost, path: "/v1.0/me/events/ev-1/tentativelyAccept", body: "{}"},
	}
	if len(reqs) != len(want) {
		t.Fatalf("requests = %+v", reqs)
	}
	for i, r := range reqs {
		if r.method != want[i].method || r.path != want[i].path || r.body != want[i].body {
			t.Errorf("request %d = %+v, want %+v", i, r, want[i])
		}
	}
}

func TestCalendarRespondToEventKeepsOwnMailboxErrorRaw(t *testing.T) {
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusNotFound, "ErrorItemNotFound", "Not found.")
	})
	if err := client.RespondToEvent(context.Background(), "", "ev-1", "accept"); err == nil || err.Error() != "Not found." {
		t.Fatalf("err = %v, want the Graph message unwrapped", err)
	}
}

func TestCalendarListCalendars(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[
			{"id":"c1","name":"Cal","color":"lightBlue","owner":{"name":"O","address":"o@example.com"}},
			{"id":"c2","color":"neon"},
			{"owner":null}
		]}`)
	}))
	calendars, err := client.ListCalendars(context.Background(), "shared@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].method != http.MethodGet || reqs[0].path != "/v1.0/users/shared%40example.com/calendars" || len(reqs[0].query) != 0 {
		t.Fatalf("requests = %+v", reqs)
	}
	want := []CalendarInfo{{ID: "c1", Name: "Cal", Color: "lightBlue", Owner: "o@example.com"}, {ID: "c2"}, {}}
	if !reflect.DeepEqual(calendars, want) {
		t.Errorf("calendars = %#v, want %#v", calendars, want)
	}
}

func TestCalendarFindMeetingTimes(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"emptySuggestionsReason":"","meetingTimeSuggestions":[
			{"confidence":87.5,"organizerAvailability":"free",
			 "meetingTimeSlot":{"start":{"dateTime":"2030-01-15T09:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T10:00:00.0000000","timeZone":"UTC"}},
			 "attendeeAvailability":[{"attendee":{"emailAddress":{"address":"a@example.com"}},"availability":"tentative"},{"availability":"unknownFutureValue"}]},
			{"confidence":100}
		]}`)
	}))
	start := time.Date(2030, 1, 15, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	suggestions, err := client.FindMeetingTimes(context.Background(), []string{"a@example.com", "b@example.com"}, start, start.Add(90*time.Minute), 90)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].method != http.MethodPost || reqs[0].path != "/v1.0/me/findMeetingTimes" {
		t.Fatalf("requests = %+v", reqs)
	}
	assertCalendarJSON(t, reqs[0].body, `{
		"attendees":[
			{"@odata.type":"#microsoft.graph.attendeeBase","emailAddress":{"address":"a@example.com"},"type":"required"},
			{"@odata.type":"#microsoft.graph.attendeeBase","emailAddress":{"address":"b@example.com"},"type":"required"}
		],
		"meetingDuration":"PT1H30M",
		"timeConstraint":{"timeSlots":[{"start":{"dateTime":"2030-01-15T08:30:00","timeZone":"UTC"},"end":{"dateTime":"2030-01-15T10:00:00","timeZone":"UTC"}}]}
	}`)
	want := []MeetingTimeSuggestion{
		{Start: "2030-01-15T09:00:00Z", End: "2030-01-15T10:00:00Z", Confidence: 87.5, OrganizerAvailability: "free",
			AttendeeAvailabilities: []AttendeeAvailabilityInfo{{Email: "a@example.com", Availability: "tentative"}, {}}},
		{Confidence: 100},
	}
	if !reflect.DeepEqual(suggestions, want) {
		t.Errorf("suggestions = %#v\nwant %#v", suggestions, want)
	}
}

func TestCalendarFindMeetingTimesEmptyReasonAndNoAttendees(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"emptySuggestionsReason":"AttendeesUnavailable","meetingTimeSuggestions":[]}`)
	}))
	_, err := client.FindMeetingTimes(context.Background(), nil, time.Now(), time.Now().Add(time.Hour), 30)
	if err == nil || err.Error() != "no meeting times available: AttendeesUnavailable" {
		t.Fatalf("err = %v", err)
	}
	var body struct {
		Attendees []any `json:"attendees"`
	}
	if err := json.Unmarshal([]byte(reqs[0].body), &body); err != nil || body.Attendees == nil {
		t.Errorf("attendees must be sent as an empty array: %s", reqs[0].body)
	}
}

func TestCalendarMinutesDuration(t *testing.T) {
	for minutes, want := range map[int]string{0: "P", 30: "PT30M", 60: "PT1H", 90: "PT1H30M", 1440: "P1D", 1500: "P1DT1H", 10140: "P1WT1H"} {
		if got := calendarMinutesDuration(minutes); got != want {
			t.Errorf("calendarMinutesDuration(%d) = %q, want %q", minutes, got, want)
		}
	}
}

func TestCalendarAttachmentRequests(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		switch {
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/attachments"):
			return graphJSONResponse(req, `{"value":[{"@odata.type":"#microsoft.graph.fileAttachment","id":"a1","name":"n","contentType":"text/plain","size":4,"contentBytes":"dGVzdA=="},{"@odata.type":"#microsoft.graph.itemAttachment","id":"a2","name":"item"}]}`)
		case req.Method == http.MethodGet:
			return graphJSONResponse(req, `{"@odata.type":"#microsoft.graph.itemAttachment","id":"a2","name":"item"}`)
		case req.Method == http.MethodPost:
			return graphJSONResponse(req, `{"@odata.type":"#microsoft.graph.fileAttachment","id":"a3","name":"empty.txt","size":0}`)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Header: http.Header{}, Body: http.NoBody, Request: req}
	}))
	ctx := context.Background()
	const target = "shared@example.com"

	attachments, err := client.ListCalendarAttachments(ctx, target, "ev/1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []CalendarAttachment{{ID: "a1", Name: "n", ContentType: "text/plain", Size: 4}, {ID: "a2", Name: "item"}}; !reflect.DeepEqual(attachments, want) {
		t.Errorf("attachments = %#v, want %#v", attachments, want)
	}
	if _, _, err := client.DownloadCalendarAttachment(ctx, target, "ev/1", "a/2"); err == nil || err.Error() != `attachment "item" is not a file attachment` {
		t.Errorf("download of an item attachment: %v", err)
	}
	created, err := client.UploadCalendarAttachment(ctx, target, "ev/1", "empty.txt", "text/plain", []byte{})
	if err != nil || created.ID != "a3" {
		t.Fatalf("upload = %#v, %v", created, err)
	}
	if err := client.DeleteCalendarAttachment(ctx, target, "ev/1", "a/2"); err != nil {
		t.Fatal(err)
	}

	base := "/v1.0/users/shared%40example.com/events/ev%2F1/attachments"
	want := []calendarRequest{
		{method: http.MethodGet, path: base},
		{method: http.MethodGet, path: base + "/a%2F2"},
		{method: http.MethodPost, path: base},
		{method: http.MethodDelete, path: base + "/a%2F2"},
	}
	if len(reqs) != len(want) {
		t.Fatalf("requests = %+v", reqs)
	}
	for i, r := range reqs {
		if r.method != want[i].method || r.path != want[i].path {
			t.Errorf("request %d = %s %s, want %s %s", i, r.method, r.path, want[i].method, want[i].path)
		}
	}
	assertCalendarJSON(t, reqs[2].body, `{"@odata.type":"#microsoft.graph.fileAttachment","name":"empty.txt","contentType":"text/plain","contentBytes":""}`)
}

func TestCalendarUploadWithoutContentOmitsContentBytes(t *testing.T) {
	var reqs []calendarRequest
	client := testGraphClient(t, calendarRecorder(t, &reqs, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"id":"a1"}`)
	}))
	if _, err := client.UploadCalendarAttachment(context.Background(), "", "ev-1", "n", "t", nil); err != nil {
		t.Fatal(err)
	}
	assertCalendarJSON(t, reqs[0].body, `{"@odata.type":"#microsoft.graph.fileAttachment","name":"n","contentType":"t"}`)
}

func TestCalendarAttachmentEmptyResponses(t *testing.T) {
	client := testGraphClient(t, graphEmptyResponse)
	ctx := context.Background()
	if got, err := client.ListCalendarAttachments(ctx, "", "ev-1"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("ListCalendarAttachments = %#v, %v; want an empty list", got, err)
	}
	if _, _, err := client.DownloadCalendarAttachment(ctx, "", "ev-1", "a1"); err == nil || !strings.Contains(err.Error(), "Graph returned no attachment") {
		t.Errorf("DownloadCalendarAttachment error = %v", err)
	}
	if _, err := client.UploadCalendarAttachment(ctx, "", "ev-1", "n", "t", []byte("x")); err == nil || !strings.Contains(err.Error(), "Graph returned no attachment") {
		t.Errorf("UploadCalendarAttachment error = %v", err)
	}
}
