package graphapi

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var dayNameTitle = cases.Title(language.English)

// CalendarEvent is a simplified calendar event for output
type CalendarEvent struct {
	ID                    string               `json:"id"`
	Subject               string               `json:"subject" untrusted:"true"`
	Start                 string               `json:"start"`
	End                   string               `json:"end"`
	StartTimeZone         string               `json:"startTimeZone,omitempty" untrusted:"true"`
	EndTimeZone           string               `json:"endTimeZone,omitempty" untrusted:"true"`
	OriginalStartTimeZone string               `json:"originalStartTimeZone,omitempty" untrusted:"true"`
	OriginalEndTimeZone   string               `json:"originalEndTimeZone,omitempty" untrusted:"true"`
	Location              string               `json:"location" untrusted:"true"`
	Organizer             string               `json:"organizer" untrusted:"true"`
	Attendees             []string             `json:"attendees,omitempty" untrusted:"true" concise:"omit"`
	IsAllDay              bool                 `json:"isAllDay"`
	IsOnline              bool                 `json:"isOnlineMeeting"`
	OnlineURL             string               `json:"onlineMeetingUrl,omitempty" untrusted:"true"`
	Status                string               `json:"showAs"`
	Recurrence            string               `json:"recurrence,omitempty"`
	BodyPreview           string               `json:"bodyPreview,omitempty" untrusted:"true" concise:"omit"`
	Body                  string               `json:"body,omitempty" untrusted:"true" concise:"omit"`
	BodyType              string               `json:"bodyType,omitempty"`
	ICalUID               string               `json:"iCalUId,omitempty"`
	ChangeKey             string               `json:"changeKey,omitempty"`
	CreatedAt             string               `json:"createdDateTime,omitempty"`
	ModifiedAt            string               `json:"lastModifiedDateTime,omitempty"`
	EventType             string               `json:"type,omitempty"`
	SeriesMasterID        string               `json:"seriesMasterId,omitempty"`
	OriginalStart         string               `json:"originalStart,omitempty"`
	IsCancelled           bool                 `json:"isCancelled"`
	IsReminderOn          *bool                `json:"isReminderOn,omitempty"`
	ReminderMinutes       *int32               `json:"reminderMinutesBeforeStart,omitempty"`
	TransactionID         string               `json:"transactionId,omitempty"`
	AttendeeDetails       []AttendeeDetails    `json:"attendeeDetails,omitempty" concise:"omit"`
	ResponseStatus        *EventResponseStatus `json:"responseStatus,omitempty" concise:"omit"`
	RecurrenceDetails     *RecurrenceDetails   `json:"recurrenceDetails,omitempty" concise:"omit"`
}

type AttendeeDetails struct {
	Name         string `json:"name,omitempty" untrusted:"true"`
	Address      string `json:"address,omitempty" untrusted:"true"`
	Type         string `json:"type,omitempty"`
	Response     string `json:"response,omitempty"`
	ResponseTime string `json:"responseTime,omitempty"`
}
type EventResponseStatus struct {
	Response string `json:"response,omitempty"`
	Time     string `json:"time,omitempty"`
}
type RecurrenceDetails struct {
	PatternType         string   `json:"patternType,omitempty"`
	Interval            int32    `json:"interval,omitempty"`
	DaysOfWeek          []string `json:"daysOfWeek,omitempty"`
	DayOfMonth          int32    `json:"dayOfMonth,omitempty"`
	Month               int32    `json:"month,omitempty"`
	Index               string   `json:"index,omitempty"`
	RangeType           string   `json:"rangeType,omitempty"`
	StartDate           string   `json:"startDate,omitempty"`
	EndDate             string   `json:"endDate,omitempty"`
	NumberOfOccurrences int32    `json:"numberOfOccurrences,omitempty"`
}

// EventBodyInput describes the caller-authored body of an event. A nil input
// means that the body should be omitted from an update.
type EventBodyInput struct {
	Content string
	HTML    bool
}

// CreateEventOptions contains the fields supported when creating an event.
type CreateEventOptions struct {
	CalendarID      string
	Subject         string
	Start           time.Time
	End             time.Time
	Location        string
	Attendees       []string
	IsAllDay        bool
	TimeZone        string
	IsOnlineMeeting bool
	Recurrence      string
	TransactionID   string
	ReminderOn      *bool
	ReminderMinutes *int32
	Body            *EventBodyInput
}

// UpdateEventOptions contains only the fields that should be patched. Nil
// pointers preserve the existing event values.
type UpdateEventOptions struct {
	EventID         string
	Subject         *string
	Start           *time.Time
	End             *time.Time
	Location        *string
	AllDay          *bool
	TimeZone        string
	ReminderOn      *bool
	ReminderMinutes *int32
	Body            *EventBodyInput
}

// CalendarInfo is a simplified calendar representation
type CalendarInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name" untrusted:"true"`
	Color string `json:"color"`
	Owner string `json:"owner" untrusted:"true"`
}

// ListEvents returns calendar events in [startTime, endTime] from the target
// mailbox, or the signed-in user's calendar when target is empty. Targeting
// another mailbox requires the calling token to carry Calendars.Read.Shared
// and the calling user to have Exchange Full Access delegation on the target.
func (c *Client) ListEvents(ctx context.Context, target string, startTime, endTime time.Time, calendarID string, top int32, preference BodyPreference) ([]CalendarEvent, error) {
	top = clampTop(top)

	header, err := calendarBodyHeader(preference)
	if err != nil {
		return nil, err
	}
	fields := []string{"id", "subject", "start", "end", "originalStartTimeZone", "originalEndTimeZone", "location", "organizer", "attendees", "isAllDay", "isOnlineMeeting", "onlineMeetingUrl", "showAs", "bodyPreview", "recurrence", "iCalUId", "changeKey", "type", "seriesMasterId", "originalStart", "isCancelled", "isReminderOn", "reminderMinutesBeforeStart", "responseStatus", "transactionId"}
	if preference != BodyDefault {
		fields = append(fields, "body")
	}
	if calendarID != "" {
		if err := validateID(calendarID, "calendar ID"); err != nil {
			return nil, err
		}
	}
	// The caller's total cap is separate from the page size Graph is asked for.
	pageSize := min(top, 100)
	query := url.Values{}
	query.Set("startDateTime", startTime.UTC().Format("2006-01-02T15:04:05"))
	query.Set("endDateTime", endTime.UTC().Format("2006-01-02T15:04:05"))
	query.Set("$top", strconv.Itoa(int(pageSize)))
	query.Set("$select", strings.Join(fields, ","))
	query.Set("$orderby", "start/dateTime")

	path := userPath(target, "calendarView")
	if calendarID != "" {
		path = userPath(target, "calendars", calendarID, "calendarView")
	}

	// Each continuation is a page of the same view and must honour the same
	// body preference; a failed page fails the whole listing.
	events := make([]CalendarEvent, 0, pageSize)
	scope := calendarViewScope(target, calendarID)
	seen := make(map[string]bool)
	req := apiRequest{method: http.MethodGet, path: path, query: query, header: header}
	for pages := 0; ; pages++ {
		if pages >= 1000 {
			return nil, fmt.Errorf("listing events: continuation page limit reached")
		}
		var page *collectionPage[calendarWireEvent]
		respHeader, err := c.rest.doLimited(ctx, req, maxResponseBody, &page)
		if err != nil {
			return nil, fmt.Errorf("listing events: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("listing events: %w", errNilResponse)
		}
		if err := verifyPreferenceApplied(respHeader.Values(preferenceAppliedHeader), preference); err != nil {
			return nil, fmt.Errorf("listing events: %w", err)
		}
		values := make([]CalendarEvent, 0, len(page.Value))
		for i := range page.Value {
			values = append(values, calendarEventFromWire(&page.Value[i]))
		}
		if err := verifyCalendarBody(values, preference); err != nil {
			return nil, fmt.Errorf("listing events: %w", err)
		}
		events = append(events, values...)
		if len(events) >= int(top) {
			return events[:top], nil
		}
		next := page.NextLink
		if next == "" {
			return events, nil
		}
		if seen[next] {
			return nil, fmt.Errorf("listing events: repeated continuation")
		}
		seen[next] = true
		if err := validateGraphContinuation(next, scope); err != nil {
			return nil, fmt.Errorf("listing events: %w", err)
		}
		req = apiRequest{method: http.MethodGet, path: next, header: header}
	}
}

// GetEvent returns a single event from the target mailbox, or the signed-in
// user's calendar when target is empty. See ListEvents for scope requirements.
func (c *Client) GetEvent(ctx context.Context, target, eventID string, preference BodyPreference) (*CalendarEvent, error) {
	if err := validateID(eventID, "event ID"); err != nil {
		return nil, err
	}
	header, err := calendarBodyHeader(preference)
	if err != nil {
		return nil, err
	}
	var event *calendarWireEvent
	respHeader, err := c.rest.doLimited(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "events", eventID), header: header}, maxResponseBody, &event)
	if err != nil {
		return nil, fmt.Errorf("getting event: %w", err)
	}
	if err := verifyPreferenceApplied(respHeader.Values(preferenceAppliedHeader), preference); err != nil {
		return nil, fmt.Errorf("getting event: %w", err)
	}
	if event == nil {
		return nil, fmt.Errorf("getting event: %w", errNilResponse)
	}
	e := calendarEventFromWire(event)
	if err := verifyCalendarBody([]CalendarEvent{e}, preference); err != nil {
		return nil, fmt.Errorf("getting event: %w", err)
	}
	return &e, nil
}

func verifyCalendarBody(events []CalendarEvent, preference BodyPreference) error {
	if preference == BodyDefault {
		return nil
	}
	for i := range events {
		if !strings.EqualFold(events[i].BodyType, string(preference)) {
			return fmt.Errorf("provider body type = %q, want %q", events[i].BodyType, preference)
		}
	}
	return nil
}

// calendarBodyHeader returns the Prefer header that asks Graph for preference,
// or nil for Graph's default body format.
func calendarBodyHeader(preference BodyPreference) (http.Header, error) {
	value, err := preference.headerValue()
	if err != nil || preference == BodyDefault {
		return nil, err
	}
	return http.Header{preferHeader: []string{value}}, nil
}

func (c *Client) CreateEvent(ctx context.Context, target string, opts *CreateEventOptions) (*CalendarEvent, error) {
	if opts == nil {
		return nil, fmt.Errorf("event options are required")
	}
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if len(opts.Attendees) > 0 {
		if err := c.ensureMaySend(); err != nil {
			return nil, err
		}
	}
	if opts.CalendarID != "" {
		if err := validateID(opts.CalendarID, "calendar ID"); err != nil {
			return nil, err
		}
	}
	if err := ValidateTransactionID(opts.TransactionID); err != nil {
		return nil, err
	}
	if opts.TimeZone != "" && !opts.IsAllDay {
		return nil, fmt.Errorf("event time zone is only supported for all-day events")
	}
	if err := validateEventTimeZone(opts.TimeZone); err != nil {
		return nil, err
	}
	if opts.IsAllDay && !validAllDayRange(opts.Start, opts.End) {
		return nil, fmt.Errorf("all-day events require start and end at midnight with end after start")
	}
	event := &calendarEventInput{ODataType: calendarEventODataType, Subject: &opts.Subject}

	timeZone := opts.TimeZone
	if timeZone == "" {
		timeZone = graphTimeZoneUTC
	}
	event.Start = &wireDateTimeTimeZone{DateTime: eventBoundary(opts.Start, opts.IsAllDay), TimeZone: timeZone}
	event.End = &wireDateTimeTimeZone{DateTime: eventBoundary(opts.End, opts.IsAllDay), TimeZone: timeZone}

	event.IsAllDay = &opts.IsAllDay
	event.IsOnlineMeeting = &opts.IsOnlineMeeting
	if err := applyEventReminder(event, opts.ReminderOn, opts.ReminderMinutes); err != nil {
		return nil, err
	}
	event.TransactionID = opts.TransactionID
	if opts.Body != nil {
		event.Body = newEventBody(opts.Body.Content, opts.Body.HTML)
	}

	if opts.Location != "" {
		event.Location = &calendarLocationInput{DisplayName: opts.Location}
	}

	for _, email := range opts.Attendees {
		if err := ValidateEmail(email); err != nil {
			return nil, fmt.Errorf("invalid attendee email: %w", err)
		}
		event.Attendees = append(event.Attendees, newCalendarAttendee(calendarAttendeeODataType, email))
	}

	if opts.Recurrence != "" {
		rec, err := newWireRecurrence(opts.Recurrence, opts.Start)
		if err != nil {
			return nil, err
		}
		event.Recurrence = rec
	}

	path := userPath(target, "events")
	if opts.CalendarID != "" {
		path = userPath(target, "calendars", opts.CalendarID, "events")
	}
	var created *calendarWireEvent
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: path, body: event}, &created); err != nil {
		return nil, mailboxError("creating event", target, calendarGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating event: %w", errNilResponse)
	}
	e := calendarEventFromWire(created)
	return &e, nil
}

func (c *Client) UpdateEvent(ctx context.Context, target string, opts *UpdateEventOptions) (*CalendarEvent, error) {
	if opts == nil {
		return nil, fmt.Errorf("event options are required")
	}
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(opts.EventID, "event ID"); err != nil {
		return nil, err
	}
	if err := c.ensureEventChangeMaySend(ctx, target, opts.EventID); err != nil {
		return nil, err
	}
	if opts.TimeZone != "" && (opts.AllDay == nil || !*opts.AllDay) {
		return nil, fmt.Errorf("event time zone is only supported when converting to an all-day event")
	}
	if err := validateEventTimeZone(opts.TimeZone); err != nil {
		return nil, err
	}
	if opts.AllDay != nil && *opts.AllDay && (opts.Start == nil || opts.End == nil || !validAllDayRange(*opts.Start, *opts.End)) {
		return nil, fmt.Errorf("all-day updates require start and end at midnight with end after start")
	}
	event := &calendarEventInput{ODataType: calendarEventODataType, Subject: opts.Subject}

	allDay := opts.AllDay != nil && *opts.AllDay
	timeZone := opts.TimeZone
	if timeZone == "" {
		timeZone = graphTimeZoneUTC
	}
	if opts.Start != nil {
		event.Start = &wireDateTimeTimeZone{DateTime: eventBoundary(*opts.Start, allDay), TimeZone: timeZone}
	}
	if opts.End != nil {
		event.End = &wireDateTimeTimeZone{DateTime: eventBoundary(*opts.End, allDay), TimeZone: timeZone}
	}
	if opts.Location != nil {
		event.Location = &calendarLocationInput{DisplayName: *opts.Location}
	}
	event.IsAllDay = opts.AllDay
	if err := applyEventReminder(event, opts.ReminderOn, opts.ReminderMinutes); err != nil {
		return nil, err
	}
	if opts.Body != nil {
		body, err := c.eventBodyForUpdate(ctx, target, opts.EventID, opts.Body)
		if err != nil {
			return nil, err
		}
		event.Body = body
	}

	var updated *calendarWireEvent
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPatch, path: userPath(target, "events", opts.EventID), body: event}, &updated); err != nil {
		return nil, mailboxError("updating event", target, calendarGrantHint, err)
	}
	if updated == nil {
		return nil, fmt.Errorf("updating event: %w", errNilResponse)
	}
	e := calendarEventFromWire(updated)
	return &e, nil
}

func validateEventTimeZone(name string) error {
	if name == "" {
		return nil
	}
	if _, err := time.LoadLocation(name); err != nil {
		return fmt.Errorf("invalid event time zone %q: %w", name, err)
	}
	return nil
}

func validAllDayRange(start, end time.Time) bool {
	return start.Hour() == 0 && start.Minute() == 0 && start.Second() == 0 && start.Nanosecond() == 0 &&
		end.Hour() == 0 && end.Minute() == 0 && end.Second() == 0 && end.Nanosecond() == 0 && end.After(start)
}

func eventBoundary(value time.Time, allDay bool) string {
	if allDay {
		// This is a wall-clock value paired with a separate Graph timeZone field.
		// Formatting the date in UTC avoids normalizing midnight across timezone transitions.
		return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC).Format("2006-01-02T15:04:05")
	}
	return value.UTC().Format("2006-01-02T15:04:05")
}

func applyEventReminder(event *calendarEventInput, on *bool, minutes *int32) error {
	if minutes != nil {
		if *minutes < 0 {
			return fmt.Errorf("reminder minutes must be nonnegative")
		}
		if on != nil && !*on {
			return fmt.Errorf("reminder minutes cannot be combined with a disabled reminder")
		}
		enabled := true
		event.IsReminderOn = &enabled
		event.ReminderMinutesBeforeStart = minutes
	} else if on != nil {
		event.IsReminderOn = on
	}
	return nil
}

func newEventBody(content string, isHTML bool) *wireItemBody {
	contentType := wireBodyText
	if isHTML {
		contentType = wireBodyHTML
	}
	return &wireItemBody{ContentType: contentType, Content: content}
}

// eventBodyForUpdate protects the provider-generated online-meeting section.
// Graph stores the join information inside the HTML body and warns that
// replacing it without preserving that section disables the online meeting.
func (c *Client) eventBodyForUpdate(ctx context.Context, target, eventID string, input *EventBodyInput) (*wireItemBody, error) {
	current, err := c.GetEvent(ctx, target, eventID, BodyHTML)
	if err != nil {
		return nil, fmt.Errorf("reading existing event body: %w", err)
	}
	if !current.IsOnline {
		return newEventBody(input.Content, input.HTML), nil
	}
	content, err := preserveOnlineMeetingBody(current.Body, input.Content, input.HTML)
	if err != nil {
		return nil, fmt.Errorf("updating online meeting body: %w", err)
	}
	return newEventBody(content, true), nil
}

func preserveOnlineMeetingBody(existing, replacement string, replacementHTML bool) (string, error) {
	lower := strings.ToLower(existing)
	marker := strings.Index(lower, `class="me-email-text"`)
	if marker < 0 {
		marker = strings.Index(lower, "join microsoft teams meeting")
	}
	if marker < 0 {
		return "", fmt.Errorf("could not identify the provider meeting section")
	}
	start := strings.LastIndex(lower[:marker], "<div")
	if start < 0 {
		return "", fmt.Errorf("could not identify the provider meeting section")
	}
	end := strings.LastIndex(lower, "</body>")
	if end < start {
		return "", fmt.Errorf("existing meeting body is malformed")
	}
	meetingHTML := existing[start:end]
	userHTML := replacement
	if !replacementHTML {
		userHTML = strings.ReplaceAll(html.EscapeString(replacement), "\n", "<br>\n")
	}
	return "<html><body>" + userHTML + meetingHTML + "</body></html>", nil
}

func (c *Client) DeleteEvent(ctx context.Context, target, eventID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(eventID, "event ID"); err != nil {
		return err
	}
	if err := c.ensureEventChangeMaySend(ctx, target, eventID); err != nil {
		return err
	}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: userPath(target, "events", eventID)}, nil); err != nil {
		return mailboxError("deleting event", target, calendarGrantHint, err)
	}
	return nil
}

// ensureEventChangeMaySend refuses, under --no-send, changing or deleting an
// event unless the lookup shows it notifies no one: a copy of someone else's
// meeting, or a single event the mailbox organizes with no attendees. A series
// is refused, since an occurrence changed on its own may have attendees the
// series lacks. Anything the lookup leaves unclear is refused too.
//
// Someone could add attendees between this lookup and the change. Graph offers
// no precondition that would close that gap, and it needs a concurrent edit in
// another client, so it is accepted.
func (c *Client) ensureEventChangeMaySend(ctx context.Context, target, eventID string) error {
	if !c.noSend {
		return nil
	}
	refuse := func(why string) error { return fmt.Errorf("%w: %s", ErrNoSend, why) }
	query := url.Values{}
	query.Set("$select", "isOrganizer,attendees,type")
	var event *struct {
		IsOrganizer *bool              `json:"isOrganizer"`
		Type        string             `json:"type"`
		Attendees   *[]json.RawMessage `json:"attendees"`
	}
	err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "events", eventID), query: query}, &event)
	switch {
	case err != nil:
		return fmt.Errorf("%w: could not check whether the event notifies anyone: %w", ErrNoSend, err)
	case event == nil || event.IsOrganizer == nil:
		return refuse("could not tell who organizes the event")
	case !*event.IsOrganizer:
		return nil
	case calendarEnum(event.Type, calendarEventTypes...) == "":
		return refuse("could not tell whether the event is part of a series")
	case event.Type == "seriesMaster":
		return refuse("the event is a recurring series, whose occurrences may have attendees")
	case event.Attendees == nil:
		return refuse("could not tell whether the event has attendees")
	case len(*event.Attendees) > 0:
		return refuse("the event has attendees, who would be notified")
	}
	return nil
}

func (c *Client) RespondToEvent(ctx context.Context, target, eventID, response string) error {
	if err := c.ensureMaySend(); err != nil {
		return err
	}
	if err := validateID(eventID, "event ID"); err != nil {
		return err
	}
	var action string
	switch response {
	case "accept":
		action = "accept"
	case "decline":
		action = "decline"
	case "tentative":
		action = "tentativelyAccept"
	default:
		return fmt.Errorf("invalid response: %q (must be accept, decline, or tentative)", response)
	}
	err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: userPath(target, "events", eventID, action), body: struct{}{}}, nil)
	if err != nil && target != "" {
		return sharedMailboxItemError("responding to event", target, calendarGrantHint, err)
	}
	return err
}

// ListCalendars returns calendars from the target mailbox, or the signed-in
// user's mailbox when target is empty. See ListEvents for scope requirements.
func (c *Client) ListCalendars(ctx context.Context, target string) ([]CalendarInfo, error) {
	var page *collectionPage[struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Color string `json:"color"`
		Owner struct {
			Address string `json:"address"`
		} `json:"owner"`
	}]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "calendars")}, &page); err != nil {
		return nil, fmt.Errorf("listing calendars: %w", err)
	}
	if page == nil {
		return nil, fmt.Errorf("listing calendars: %w", errNilResponse)
	}

	calendars := make([]CalendarInfo, 0, len(page.Value))
	for _, cal := range page.Value {
		calendars = append(calendars, CalendarInfo{
			ID:    cal.ID,
			Name:  cal.Name,
			Color: calendarEnum(cal.Color, calendarColors...),
			Owner: cal.Owner.Address,
		})
	}
	return calendars, nil
}

// Graph event JSON. Enum values outside the sets below read as unset, and
// pointers keep "absent" apart from a zero value where the output does.

const (
	calendarEventODataType    = "#microsoft.graph.event"
	calendarAttendeeODataType = "#microsoft.graph.attendee"
)

var (
	calendarFreeBusyStatuses = []string{"unknown", "free", "tentative", "busy", "oof", "workingElsewhere"}
	calendarAttendeeTypes    = []string{"required", "optional", "resource"}
	calendarResponseTypes    = []string{"none", "organizer", "tentativelyAccepted", "accepted", "declined", "notResponded"}
	calendarEventTypes       = []string{"singleInstance", "occurrence", "exception", "seriesMaster"}
	calendarBodyTypes        = []string{wireBodyText, wireBodyHTML}
	calendarPatternTypes     = []string{recurrenceDaily, recurrenceWeekly, "absoluteMonthly", "relativeMonthly", "absoluteYearly", "relativeYearly"}
	calendarDaysOfWeek       = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	calendarWeekIndexes      = []string{"first", "second", "third", "fourth", "last"}
	calendarRangeTypes       = []string{"endDate", "noEnd", "numbered"}
	calendarColors           = []string{"auto", "lightBlue", "lightGreen", "lightOrange", "lightGray", "lightYellow", "lightTeal", "lightPink", "lightBrown", "lightRed", "maxColor"}
)

// calendarEnum returns value when it is one of known, and "" otherwise.
func calendarEnum(value string, known ...string) string {
	if slices.Contains(known, value) {
		return value
	}
	return ""
}

type calendarWireEvent struct {
	ID                    string                `json:"id"`
	Subject               string                `json:"subject"`
	Start                 *calendarWireDateTime `json:"start"`
	End                   *calendarWireDateTime `json:"end"`
	OriginalStartTimeZone string                `json:"originalStartTimeZone"`
	OriginalEndTimeZone   string                `json:"originalEndTimeZone"`
	Location              struct {
		DisplayName string `json:"displayName"`
	} `json:"location"`
	Organizer struct {
		EmailAddress struct {
			Address string `json:"address"`
		} `json:"emailAddress"`
	} `json:"organizer"`
	Attendees        []calendarWireAttendee `json:"attendees"`
	IsAllDay         bool                   `json:"isAllDay"`
	IsOnlineMeeting  bool                   `json:"isOnlineMeeting"`
	OnlineMeetingURL string                 `json:"onlineMeetingUrl"`
	ShowAs           string                 `json:"showAs"`
	BodyPreview      string                 `json:"bodyPreview"`
	Body             struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
	ICalUID                    string                      `json:"iCalUId"`
	ChangeKey                  string                      `json:"changeKey"`
	CreatedDateTime            string                      `json:"createdDateTime"`
	LastModifiedDateTime       string                      `json:"lastModifiedDateTime"`
	Type                       string                      `json:"type"`
	SeriesMasterID             string                      `json:"seriesMasterId"`
	OriginalStart              string                      `json:"originalStart"`
	IsCancelled                bool                        `json:"isCancelled"`
	IsReminderOn               *bool                       `json:"isReminderOn"`
	ReminderMinutesBeforeStart *int32                      `json:"reminderMinutesBeforeStart"`
	TransactionID              string                      `json:"transactionId"`
	ResponseStatus             *calendarWireResponseStatus `json:"responseStatus"`
	Recurrence                 *wireRecurrence             `json:"recurrence"`
}

type calendarWireDateTime struct {
	DateTime *string `json:"dateTime"`
	TimeZone string  `json:"timeZone"`
}

type calendarWireAttendee struct {
	EmailAddress *struct {
		Name    string  `json:"name"`
		Address *string `json:"address"`
	} `json:"emailAddress"`
	Type   string                      `json:"type"`
	Status *calendarWireResponseStatus `json:"status"`
}

type calendarWireResponseStatus struct {
	Response string `json:"response"`
	Time     string `json:"time"`
}

// wireRecurrence is a patternedRecurrence, both as Graph returns it
// and as mog sends it.
type wireRecurrence struct {
	Pattern *wireRecurrencePattern `json:"pattern,omitempty"`
	Range   *wireRecurrenceRange   `json:"range,omitempty"`
}

type wireRecurrencePattern struct {
	Type       string   `json:"type,omitempty"`
	Interval   *int32   `json:"interval,omitempty"`
	DaysOfWeek []string `json:"daysOfWeek,omitempty"`
	DayOfMonth *int32   `json:"dayOfMonth,omitempty"`
	Month      *int32   `json:"month,omitempty"`
	Index      string   `json:"index,omitempty"`
}

type wireRecurrenceRange struct {
	Type                string `json:"type,omitempty"`
	StartDate           string `json:"startDate,omitempty"`
	EndDate             string `json:"endDate,omitempty"`
	NumberOfOccurrences *int32 `json:"numberOfOccurrences,omitempty"`
}

// calendarEventInput is the body of an event create or update. Nil fields are
// left out, so an update patches only what it sets.
type calendarEventInput struct {
	ODataType                  string                  `json:"@odata.type"`
	Subject                    *string                 `json:"subject,omitempty"`
	Body                       *wireItemBody           `json:"body,omitempty"`
	Start                      *wireDateTimeTimeZone   `json:"start,omitempty"`
	End                        *wireDateTimeTimeZone   `json:"end,omitempty"`
	Location                   *calendarLocationInput  `json:"location,omitempty"`
	Attendees                  []calendarAttendeeInput `json:"attendees,omitempty"`
	IsAllDay                   *bool                   `json:"isAllDay,omitempty"`
	IsOnlineMeeting            *bool                   `json:"isOnlineMeeting,omitempty"`
	IsReminderOn               *bool                   `json:"isReminderOn,omitempty"`
	ReminderMinutesBeforeStart *int32                  `json:"reminderMinutesBeforeStart,omitempty"`
	Recurrence                 *wireRecurrence         `json:"recurrence,omitempty"`
	TransactionID              string                  `json:"transactionId,omitempty"`
}

type calendarLocationInput struct {
	DisplayName string `json:"displayName"`
}

type calendarAttendeeInput struct {
	ODataType    string           `json:"@odata.type"`
	EmailAddress wireEmailAddress `json:"emailAddress"`
	Type         string           `json:"type"`
}

func newCalendarAttendee(odataType, email string) calendarAttendeeInput {
	return calendarAttendeeInput{ODataType: odataType, EmailAddress: wireEmailAddress{Address: email}, Type: "required"}
}

func calendarEventFromWire(e *calendarWireEvent) CalendarEvent {
	ev := CalendarEvent{
		ID:                    e.ID,
		Subject:               e.Subject,
		OriginalStartTimeZone: e.OriginalStartTimeZone,
		OriginalEndTimeZone:   e.OriginalEndTimeZone,
		Location:              e.Location.DisplayName,
		Organizer:             e.Organizer.EmailAddress.Address,
		IsAllDay:              e.IsAllDay,
		IsOnline:              e.IsOnlineMeeting,
		OnlineURL:             e.OnlineMeetingURL,
		Status:                calendarEnum(e.ShowAs, calendarFreeBusyStatuses...),
		BodyPreview:           e.BodyPreview,
		Body:                  e.Body.Content,
		BodyType:              calendarEnum(e.Body.ContentType, calendarBodyTypes...),
		ICalUID:               e.ICalUID,
		ChangeKey:             e.ChangeKey,
		CreatedAt:             calendarTimestamp(e.CreatedDateTime),
		ModifiedAt:            calendarTimestamp(e.LastModifiedDateTime),
		EventType:             calendarEnum(e.Type, calendarEventTypes...),
		SeriesMasterID:        e.SeriesMasterID,
		OriginalStart:         calendarTimestamp(e.OriginalStart),
		IsCancelled:           e.IsCancelled,
		IsReminderOn:          e.IsReminderOn,
		ReminderMinutes:       e.ReminderMinutesBeforeStart,
		TransactionID:         e.TransactionID,
	}
	if e.Start != nil && e.Start.DateTime != nil {
		ev.Start = normalizeGraphUTC(*e.Start.DateTime)
		ev.StartTimeZone = e.Start.TimeZone
	}
	if e.End != nil && e.End.DateTime != nil {
		ev.End = normalizeGraphUTC(*e.End.DateTime)
		ev.EndTimeZone = e.End.TimeZone
	}
	for _, a := range e.Attendees {
		d := AttendeeDetails{Type: calendarEnum(a.Type, calendarAttendeeTypes...)}
		if a.EmailAddress != nil {
			if a.EmailAddress.Address != nil {
				ev.Attendees = append(ev.Attendees, *a.EmailAddress.Address)
				d.Address = *a.EmailAddress.Address
			}
			d.Name = a.EmailAddress.Name
		}
		if a.Status != nil {
			d.Response = calendarEnum(a.Status.Response, calendarResponseTypes...)
			d.ResponseTime = calendarTimestamp(a.Status.Time)
		}
		ev.AttendeeDetails = append(ev.AttendeeDetails, d)
	}
	if s := e.ResponseStatus; s != nil {
		ev.ResponseStatus = &EventResponseStatus{
			Response: calendarEnum(s.Response, calendarResponseTypes...),
			Time:     calendarTimestamp(s.Time),
		}
	}
	if e.Recurrence != nil {
		ev.Recurrence = formatWireRecurrence(e.Recurrence)
		ev.RecurrenceDetails = calendarRecurrenceDetails(e.Recurrence)
	}
	return ev
}

// calendarTimestamp reformats a Graph timestamp as RFC 3339, as the SDK did:
// a value without a zone is read in the local zone, and one that does not
// parse is dropped.
func calendarTimestamp(value string) string {
	if value == "" {
		return ""
	}
	if len(value) == len("2006-01-02T15:04:05") {
		value += time.Now().Format("-07:00")
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return ""
	}
	return t.Format(time.RFC3339)
}

func calendarDate(value string) string {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// calendarDay returns a known day of the week, reading anything else as
// Sunday as the SDK did.
func calendarDay(day string) string {
	if day = calendarEnum(day, calendarDaysOfWeek...); day == "" {
		return "sunday"
	}
	return day
}

func calendarRecurrenceDetails(r *wireRecurrence) *RecurrenceDetails {
	d := &RecurrenceDetails{}
	if p := r.Pattern; p != nil {
		d.PatternType = calendarEnum(p.Type, calendarPatternTypes...)
		if p.Interval != nil {
			d.Interval = *p.Interval
		}
		for _, day := range p.DaysOfWeek {
			d.DaysOfWeek = append(d.DaysOfWeek, calendarDay(day))
		}
		if p.DayOfMonth != nil {
			d.DayOfMonth = *p.DayOfMonth
		}
		if p.Month != nil {
			d.Month = *p.Month
		}
		d.Index = calendarEnum(p.Index, calendarWeekIndexes...)
	}
	if rr := r.Range; rr != nil {
		d.RangeType = calendarEnum(rr.Type, calendarRangeTypes...)
		d.StartDate = calendarDate(rr.StartDate)
		d.EndDate = calendarDate(rr.EndDate)
		if rr.NumberOfOccurrences != nil {
			d.NumberOfOccurrences = *rr.NumberOfOccurrences
		}
	}
	return d
}

// newWireRecurrence builds a never-ending recurrence from a simple
// recurrence name, anchored on start.
func newWireRecurrence(recurrence string, start time.Time) (*wireRecurrence, error) {
	interval := int32(1)
	pattern := &wireRecurrencePattern{Interval: &interval}

	switch recurrence {
	case recurrenceDaily:
		pattern.Type = recurrenceDaily
	case "weekdays":
		pattern.Type = recurrenceWeekly
		pattern.DaysOfWeek = []string{"monday", "tuesday", "wednesday", "thursday", "friday"}
	case recurrenceWeekly:
		pattern.Type = recurrenceWeekly
		pattern.DaysOfWeek = []string{strings.ToLower(start.Weekday().String())}
	case "monthly":
		pattern.Type = "absoluteMonthly"
		day := int32(start.Day())
		pattern.DayOfMonth = &day
	case "yearly":
		pattern.Type = "absoluteYearly"
		day := int32(start.Day())
		pattern.DayOfMonth = &day
		month := int32(start.Month())
		pattern.Month = &month
	default:
		return nil, fmt.Errorf("invalid recurrence %q: use daily, weekdays, weekly, monthly, or yearly", recurrence)
	}

	return &wireRecurrence{
		Pattern: pattern,
		Range:   &wireRecurrenceRange{Type: "noEnd", StartDate: start.Format("2006-01-02")},
	}, nil
}

// formatWireRecurrence converts a recurrence pattern to a human-readable string.
func formatWireRecurrence(r *wireRecurrence) string {
	p := r.Pattern
	if p == nil {
		return ""
	}

	interval := int32(1)
	if p.Interval != nil {
		interval = *p.Interval
	}
	day := int32(1)
	if p.DayOfMonth != nil {
		day = *p.DayOfMonth
	}

	switch calendarEnum(p.Type, calendarPatternTypes...) {
	case "":
		return ""
	case recurrenceDaily:
		if interval == 1 {
			return "Daily"
		}
		return fmt.Sprintf("Every %d days", interval)
	case recurrenceWeekly:
		days := calendarFormatDays(p.DaysOfWeek)
		if interval == 1 {
			return fmt.Sprintf("Weekly on %s", days)
		}
		return fmt.Sprintf("Every %d weeks on %s", interval, days)
	case "absoluteMonthly":
		if interval == 1 {
			return fmt.Sprintf("Monthly on day %d", day)
		}
		return fmt.Sprintf("Every %d months on day %d", interval, day)
	case "relativeMonthly":
		days := calendarFormatDays(p.DaysOfWeek)
		if interval == 1 {
			return fmt.Sprintf("Monthly on %s", days)
		}
		return fmt.Sprintf("Every %d months on %s", interval, days)
	case "absoluteYearly":
		if interval == 1 {
			return fmt.Sprintf("Yearly on day %d", day)
		}
		return fmt.Sprintf("Every %d years on day %d", interval, day)
	case "relativeYearly":
		days := calendarFormatDays(p.DaysOfWeek)
		if interval == 1 {
			return fmt.Sprintf("Yearly on %s", days)
		}
		return fmt.Sprintf("Every %d years on %s", interval, days)
	default:
		return "Recurring"
	}
}

func calendarFormatDays(days []string) string {
	names := make([]string, 0, len(days))
	for _, d := range days {
		names = append(names, dayNameTitle.String(calendarDay(d)))
	}
	return strings.Join(names, ", ")
}

// ListCalendarView returns expanded occurrences (including recurring) in a date range.
// ListCalendarView is an alias for ListEvents (which already calls the
// calendarView endpoint and expands recurrences). Kept for caller clarity.
func (c *Client) ListCalendarView(ctx context.Context, target string, startTime, endTime time.Time, calendarID string, top int32, preference BodyPreference) ([]CalendarEvent, error) {
	return c.ListEvents(ctx, target, startTime, endTime, calendarID, top, preference)
}

// MeetingTimeSuggestion represents a suggested meeting time
type MeetingTimeSuggestion struct {
	Start                  string                     `json:"start"`
	End                    string                     `json:"end"`
	Confidence             float64                    `json:"confidence"`
	OrganizerAvailability  string                     `json:"organizerAvailability"`
	AttendeeAvailabilities []AttendeeAvailabilityInfo `json:"attendeeAvailabilities,omitempty"`
}

// AttendeeAvailabilityInfo represents an attendee's availability for a time slot
type AttendeeAvailabilityInfo struct {
	Email        string `json:"email"`
	Availability string `json:"availability"`
}

// FindMeetingTimes finds available meeting times for the given attendees
func (c *Client) FindMeetingTimes(ctx context.Context, attendees []string, start, end time.Time, durationMinutes int32) ([]MeetingTimeSuggestion, error) {
	for _, email := range attendees {
		if err := ValidateEmail(email); err != nil {
			return nil, fmt.Errorf("invalid attendee email: %w", err)
		}
	}

	type timeSlot struct {
		Start wireDateTimeTimeZone `json:"start"`
		End   wireDateTimeTimeZone `json:"end"`
	}
	var body struct {
		Attendees      []calendarAttendeeInput `json:"attendees"`
		TimeConstraint struct {
			TimeSlots []timeSlot `json:"timeSlots"`
		} `json:"timeConstraint"`
		MeetingDuration string `json:"meetingDuration"`
	}
	body.Attendees = make([]calendarAttendeeInput, 0, len(attendees))
	for _, email := range attendees {
		body.Attendees = append(body.Attendees, newCalendarAttendee("#microsoft.graph.attendeeBase", email))
	}
	body.TimeConstraint.TimeSlots = []timeSlot{{
		Start: wireDateTimeTimeZone{DateTime: start.UTC().Format("2006-01-02T15:04:05"), TimeZone: graphTimeZoneUTC},
		End:   wireDateTimeTimeZone{DateTime: end.UTC().Format("2006-01-02T15:04:05"), TimeZone: graphTimeZoneUTC},
	}}
	body.MeetingDuration = calendarMinutesDuration(int(durationMinutes))

	var resp *struct {
		EmptySuggestionsReason string `json:"emptySuggestionsReason"`
		MeetingTimeSuggestions []struct {
			Confidence            float64 `json:"confidence"`
			OrganizerAvailability string  `json:"organizerAvailability"`
			MeetingTimeSlot       struct {
				Start wireDateTimeTimeZone `json:"start"`
				End   wireDateTimeTimeZone `json:"end"`
			} `json:"meetingTimeSlot"`
			AttendeeAvailability []struct {
				Attendee struct {
					EmailAddress wireEmailAddress `json:"emailAddress"`
				} `json:"attendee"`
				Availability string `json:"availability"`
			} `json:"attendeeAvailability"`
		} `json:"meetingTimeSuggestions"`
	}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: userPath("", "findMeetingTimes"), body: body}, &resp); err != nil {
		return nil, enterpriseError("finding meeting times", err)
	}
	if resp == nil {
		return nil, fmt.Errorf("finding meeting times: %w", errNilResponse)
	}

	// Check if the API returned a reason for no suggestions
	if resp.EmptySuggestionsReason != "" {
		return nil, fmt.Errorf("no meeting times available: %s", resp.EmptySuggestionsReason)
	}

	suggestions := make([]MeetingTimeSuggestion, 0, len(resp.MeetingTimeSuggestions))
	for _, s := range resp.MeetingTimeSuggestions {
		suggestion := MeetingTimeSuggestion{
			Start:                 normalizeGraphUTC(s.MeetingTimeSlot.Start.DateTime),
			End:                   normalizeGraphUTC(s.MeetingTimeSlot.End.DateTime),
			Confidence:            s.Confidence,
			OrganizerAvailability: calendarEnum(s.OrganizerAvailability, calendarFreeBusyStatuses...),
		}
		for _, a := range s.AttendeeAvailability {
			suggestion.AttendeeAvailabilities = append(suggestion.AttendeeAvailabilities, AttendeeAvailabilityInfo{
				Email:        a.Attendee.EmailAddress.Address,
				Availability: calendarEnum(a.Availability, calendarFreeBusyStatuses...),
			})
		}
		suggestions = append(suggestions, suggestion)
	}
	return suggestions, nil
}

// calendarMinutesDuration formats minutes as an ISO 8601 duration the way the
// SDK's ISODuration did, carrying minutes into hours, days and weeks.
func calendarMinutesDuration(minutes int) string {
	var hours, days, weeks int
	if minutes >= 60 {
		hours, minutes = minutes/60, minutes%60
	}
	if hours >= 24 {
		days, hours = hours/24, hours%24
	}
	if days >= 7 {
		weeks, days = days/7, days%7
	}
	var b strings.Builder
	b.WriteString("P")
	if weeks > 0 {
		fmt.Fprintf(&b, "%dW", weeks)
	}
	if days > 0 {
		fmt.Fprintf(&b, "%dD", days)
	}
	if hours != 0 || minutes != 0 {
		b.WriteString("T")
		if hours > 0 {
			fmt.Fprintf(&b, "%dH", hours)
		}
		if minutes > 0 {
			fmt.Fprintf(&b, "%dM", minutes)
		}
	}
	return b.String()
}
