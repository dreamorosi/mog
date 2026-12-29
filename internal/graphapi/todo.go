package graphapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func parseDate(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date format")
}

// TodoList is a simplified task list for output
type TodoList struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName" untrusted:"true"`
	IsOwner     bool   `json:"isOwner"`
}

// TodoTask is a simplified task for output
type TodoTask struct {
	ID             string   `json:"id"`
	Title          string   `json:"title" untrusted:"true"`
	Status         string   `json:"status"`
	Importance     string   `json:"importance"`
	DueDate        string   `json:"dueDateTime,omitempty"`
	CreatedAt      string   `json:"createdDateTime"`
	CompletedAt    string   `json:"completedDateTime,omitempty"`
	Body           string   `json:"body,omitempty" untrusted:"true" concise:"omit"`
	StartDate      string   `json:"startDateTime,omitempty"`
	IsReminderOn   bool     `json:"isReminderOn"`
	ReminderDate   string   `json:"reminderDateTime,omitempty"`
	Recurrence     string   `json:"recurrence,omitempty"`
	Categories     []string `json:"categories,omitempty"`
	HasAttachments bool     `json:"hasAttachments"`
}

// TodoChecklistItem is a simplified checklist item for output
type TodoChecklistItem struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName" untrusted:"true"`
	IsChecked   bool   `json:"isChecked"`
	CreatedAt   string `json:"createdDateTime,omitempty"`
}

// TodoAttachment is a simplified attachment for output
type TodoAttachment struct {
	ID          string `json:"id"`
	Name        string `json:"name" untrusted:"true"`
	ContentType string `json:"contentType"`
	Size        int32  `json:"size"`
}

// TodoLinkedResource is a simplified linked resource for output
type TodoLinkedResource struct {
	ID              string `json:"id"`
	DisplayName     string `json:"displayName" untrusted:"true"`
	ApplicationName string `json:"applicationName" untrusted:"true"`
	ExternalID      string `json:"externalId" untrusted:"true"`
	WebURL          string `json:"webUrl" untrusted:"true"`
}

// todoTime decodes a Graph Edm.DateTimeOffset as the SDK did: RFC 3339, with
// the local offset assumed when the value carries none.
type todoTime struct {
	time.Time
}

func (t *todoTime) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if len(s) == 19 {
		s += time.Now().Format("-07:00")
	}
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	t.Time = parsed
	return nil
}

func todoFormatCreated(t *todoTime) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02T15:04:05Z")
}

func todoNormalizeDateTime(dt *wireDateTimeTimeZone) string {
	if dt == nil {
		return ""
	}
	return normalizeGraphUTC(dt.DateTime)
}

func todoUTCDateTime(t time.Time) *wireDateTimeTimeZone {
	return &wireDateTimeTimeZone{DateTime: t.UTC().Format("2006-01-02T15:04:05"), TimeZone: graphTimeZoneUTC}
}

type todoWireList struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	IsOwner     bool   `json:"isOwner"`
}

func (l todoWireList) toTodoList() TodoList {
	return TodoList{ID: l.ID, DisplayName: l.DisplayName, IsOwner: l.IsOwner}
}

type todoWireTask struct {
	ID                string                `json:"id"`
	Title             string                `json:"title"`
	Status            string                `json:"status"`
	Importance        string                `json:"importance"`
	CreatedDateTime   *todoTime             `json:"createdDateTime"`
	CompletedDateTime *wireDateTimeTimeZone `json:"completedDateTime"`
	DueDateTime       *wireDateTimeTimeZone `json:"dueDateTime"`
	Body              *wireItemBody         `json:"body"`
	StartDateTime     *wireDateTimeTimeZone `json:"startDateTime"`
	IsReminderOn      bool                  `json:"isReminderOn"`
	ReminderDateTime  *wireDateTimeTimeZone `json:"reminderDateTime"`
	Recurrence        *todoWireRecurrence   `json:"recurrence"`
	Categories        []string              `json:"categories"`
	HasAttachments    bool                  `json:"hasAttachments"`
}

// todoTaskWrite is the body of a task create or update; nil fields are left
// out, so an update changes only what was set.
type todoTaskWrite struct {
	Body             *wireItemBody         `json:"body,omitempty"`
	Categories       *[]string             `json:"categories,omitempty"`
	DueDateTime      *wireDateTimeTimeZone `json:"dueDateTime,omitempty"`
	Importance       string                `json:"importance,omitempty"`
	IsReminderOn     *bool                 `json:"isReminderOn,omitempty"`
	Recurrence       *todoWireRecurrence   `json:"recurrence,omitempty"`
	ReminderDateTime *wireDateTimeTimeZone `json:"reminderDateTime,omitempty"`
	StartDateTime    *wireDateTimeTimeZone `json:"startDateTime,omitempty"`
	Status           string                `json:"status,omitempty"`
	Title            *string               `json:"title,omitempty"`
}

type todoWireRecurrence struct {
	Pattern *todoWirePattern `json:"pattern,omitempty"`
	Range   *todoWireRange   `json:"range,omitempty"`
}

type todoWirePattern struct {
	DayOfMonth *int32   `json:"dayOfMonth,omitempty"`
	DaysOfWeek []string `json:"daysOfWeek,omitempty"`
	Interval   *int32   `json:"interval,omitempty"`
	Month      *int32   `json:"month,omitempty"`
	Type       string   `json:"type,omitempty"`
}

type todoWireRange struct {
	StartDate string `json:"startDate,omitempty"`
	Type      string `json:"type,omitempty"`
}

type todoWireChecklistItem struct {
	ID              string    `json:"id"`
	DisplayName     string    `json:"displayName"`
	IsChecked       bool      `json:"isChecked"`
	CreatedDateTime *todoTime `json:"createdDateTime"`
}

type todoChecklistItemWrite struct {
	DisplayName *string `json:"displayName,omitempty"`
	IsChecked   *bool   `json:"isChecked,omitempty"`
}

type todoWireAttachment struct {
	ODataType    string  `json:"@odata.type"`
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	ContentType  string  `json:"contentType"`
	Size         int32   `json:"size"`
	ContentBytes *string `json:"contentBytes"`
}

func (a todoWireAttachment) toTodoAttachment() TodoAttachment {
	return TodoAttachment{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size}
}

const todoFileAttachmentType = "#microsoft.graph.taskFileAttachment"

type todoFileAttachmentWrite struct {
	ODataType    string  `json:"@odata.type"`
	ContentType  string  `json:"contentType"`
	Name         string  `json:"name"`
	ContentBytes *string `json:"contentBytes,omitempty"`
}

// todoAttachmentResponseLimit bounds an attachment download: the base64 form
// of maxAttachmentBytes plus room for the other properties. restClient.do's
// limit is smaller than that.
const todoAttachmentResponseLimit = (maxAttachmentBytes+2)/3*4 + 1<<20

type todoWireLinkedResource struct {
	ID              string `json:"id"`
	ApplicationName string `json:"applicationName"`
	DisplayName     string `json:"displayName"`
	ExternalID      string `json:"externalId"`
	WebURL          string `json:"webUrl"`
}

func (r todoWireLinkedResource) toTodoLinkedResource() TodoLinkedResource {
	return TodoLinkedResource{
		ID:              r.ID,
		DisplayName:     r.DisplayName,
		ApplicationName: r.ApplicationName,
		ExternalID:      r.ExternalID,
		WebURL:          r.WebURL,
	}
}

func todoListsPath(target string, segments ...string) string {
	return userPath(target, append([]string{"todo", "lists"}, segments...)...)
}

func todoTaskPath(target, listID, taskID string, segments ...string) string {
	return todoListsPath(target, append([]string{listID, "tasks", taskID}, segments...)...)
}

// ListTodoLists returns all task lists in the target mailbox, or in the signed-in
// user's own mailbox when target is empty.
func (c *Client) ListTodoLists(ctx context.Context, target string) ([]TodoList, error) {
	var resp *collectionPage[todoWireList]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: todoListsPath(target)}, &resp); err != nil {
		return nil, mailboxError("listing todo lists", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing todo lists: %w", errNilResponse)
	}

	result := make([]TodoList, 0, len(resp.Value))
	for _, l := range resp.Value {
		result = append(result, l.toTodoList())
	}
	return result, nil
}

// CreateTodoList creates a new task list.
func (c *Client) CreateTodoList(ctx context.Context, target, displayName string) (*TodoList, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	body := struct {
		DisplayName string `json:"displayName"`
	}{displayName}

	var created *todoWireList
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: todoListsPath(target), body: body}, &created); err != nil {
		return nil, mailboxError("creating todo list", target, todoGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating todo list: %w", errNilResponse)
	}

	result := created.toTodoList()
	return &result, nil
}

// DeleteTodoList deletes a task list.
func (c *Client) DeleteTodoList(ctx context.Context, target, listID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return err
	}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: todoListsPath(target, listID)}, nil); err != nil {
		return mailboxError("deleting todo list", target, todoGrantHint, err)
	}
	return nil
}

// ListTodoTasks returns tasks in a given task list.
func (c *Client) ListTodoTasks(ctx context.Context, target, listID string, top int32, status string) ([]TodoTask, error) {
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	top = clampTop(top)

	query := url.Values{}
	query.Set("$top", strconv.Itoa(int(top)))
	if status != "" {
		// SECURITY: whitelist validation is mandatory here — the status value
		// is interpolated into an OData $filter string. Without this check,
		// arbitrary OData injection would be possible.
		validStatuses := map[string]bool{
			"notStarted": true, "inProgress": true, "completed": true,
			"waitingOnOthers": true, "deferred": true,
		}
		if !validStatuses[status] {
			return nil, fmt.Errorf("invalid status: %q", status)
		}
		query.Set("$filter", fmt.Sprintf("status eq '%s'", status))
	}

	var resp *collectionPage[todoWireTask]
	req := apiRequest{method: http.MethodGet, path: todoListsPath(target, listID, "tasks"), query: query}
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, mailboxError("listing todo tasks", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing todo tasks: %w", errNilResponse)
	}

	result := make([]TodoTask, 0, len(resp.Value))
	for _, t := range resp.Value {
		result = append(result, todoConvertTask(t))
	}
	return result, nil
}

// GetTodoTask returns a single task by ID.
func (c *Client) GetTodoTask(ctx context.Context, target, listID, taskID string) (*TodoTask, error) {
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	var t *todoWireTask
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: todoTaskPath(target, listID, taskID)}, &t); err != nil {
		return nil, mailboxError("getting todo task", target, todoGrantHint, err)
	}
	if t == nil {
		return nil, fmt.Errorf("getting todo task: %w", errNilResponse)
	}

	task := todoConvertTask(*t)
	return &task, nil
}

// CreateTodoTask creates a new task in the given list.
func (c *Client) CreateTodoTask(ctx context.Context, target, listID, title, dueDate, importance, body, startDate, reminderDate, recurrence string, categories []string) (*TodoTask, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}

	task := todoTaskWrite{Title: &title}

	if dueDate != "" {
		// Validate date format before sending to API
		parsed, err := parseDate(dueDate)
		if err != nil {
			return nil, fmt.Errorf("invalid due date %q: use ISO 8601 format (e.g. 2025-06-15 or 2025-06-15T09:00:00Z): %w", dueDate, err)
		}
		task.DueDateTime = todoUTCDateTime(parsed)
	}

	if importance != "" {
		if !todoValidImportance(importance) {
			return nil, fmt.Errorf("invalid importance: %q (must be low, normal, or high)", importance)
		}
		task.Importance = importance
	}

	if body != "" {
		task.Body = &wireItemBody{ContentType: "text", Content: body}
	}

	if startDate != "" {
		parsed, err := parseDate(startDate)
		if err != nil {
			return nil, fmt.Errorf("invalid start date %q: use ISO 8601 format (e.g. 2025-06-15 or 2025-06-15T09:00:00Z): %w", startDate, err)
		}
		task.StartDateTime = todoUTCDateTime(parsed)
	}

	if reminderDate != "" {
		parsed, err := parseDate(reminderDate)
		if err != nil {
			return nil, fmt.Errorf("invalid reminder date %q: use ISO 8601 format (e.g. 2025-06-15 or 2025-06-15T09:00:00Z): %w", reminderDate, err)
		}
		task.ReminderDateTime = todoUTCDateTime(parsed)
		isOn := true
		task.IsReminderOn = &isOn
	}

	if recurrence != "" {
		var start time.Time
		switch {
		case startDate != "":
			start, _ = parseDate(startDate)
		case dueDate != "":
			start, _ = parseDate(dueDate)
		default:
			start = time.Now()
		}
		rec, err := todoBuildRecurrence(recurrence, start)
		if err != nil {
			return nil, err
		}
		task.Recurrence = rec
	}

	if len(categories) > 0 {
		task.Categories = &categories
	}

	var resp *todoWireTask
	req := apiRequest{method: http.MethodPost, path: todoListsPath(target, listID, "tasks"), body: task}
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, mailboxError("creating todo task", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("creating todo task: %w", errNilResponse)
	}

	result := todoConvertTask(*resp)
	return &result, nil
}

// CompleteTodoTask marks a task as completed.
func (c *Client) CompleteTodoTask(ctx context.Context, target, listID, taskID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return err
	}

	req := apiRequest{method: http.MethodPatch, path: todoTaskPath(target, listID, taskID), body: todoTaskWrite{Status: "completed"}}
	if err := c.rest.do(ctx, req, nil); err != nil {
		return mailboxError("completing todo task", target, todoGrantHint, err)
	}
	return nil
}

// UpdateTodoTask updates a task's properties.
func (c *Client) UpdateTodoTask(ctx context.Context, target, listID, taskID string, title, dueDate, importance, body, startDate, reminderDate, recurrence *string, categories *[]string) (*TodoTask, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	task := todoTaskWrite{Title: title}

	// An empty due, start or recurrence value leaves the property out of the
	// patch, as the SDK did when the property was set to nil.
	if dueDate != nil && *dueDate != "" {
		parsed, err := parseDate(*dueDate)
		if err != nil {
			return nil, fmt.Errorf("invalid due date %q: use ISO 8601 format (e.g. 2025-06-15): %w", *dueDate, err)
		}
		task.DueDateTime = todoUTCDateTime(parsed)
	}

	if importance != nil {
		if !todoValidImportance(*importance) {
			return nil, fmt.Errorf("invalid importance: %q (must be low, normal, or high)", *importance)
		}
		task.Importance = *importance
	}

	if body != nil {
		task.Body = &wireItemBody{ContentType: "text", Content: *body}
	}

	if startDate != nil && *startDate != "" {
		parsed, err := parseDate(*startDate)
		if err != nil {
			return nil, fmt.Errorf("invalid start date %q: use ISO 8601 format (e.g. 2025-06-15): %w", *startDate, err)
		}
		task.StartDateTime = todoUTCDateTime(parsed)
	}

	if reminderDate != nil {
		isOn := *reminderDate != ""
		if isOn {
			parsed, err := parseDate(*reminderDate)
			if err != nil {
				return nil, fmt.Errorf("invalid reminder date %q: use ISO 8601 format (e.g. 2025-06-15): %w", *reminderDate, err)
			}
			task.ReminderDateTime = todoUTCDateTime(parsed)
		}
		task.IsReminderOn = &isOn
	}

	if recurrence != nil && *recurrence != "" {
		var start time.Time
		switch {
		case startDate != nil && *startDate != "":
			start, _ = parseDate(*startDate)
		case dueDate != nil && *dueDate != "":
			start, _ = parseDate(*dueDate)
		default:
			start = time.Now()
		}
		rec, err := todoBuildRecurrence(*recurrence, start)
		if err != nil {
			return nil, err
		}
		task.Recurrence = rec
	}

	if categories != nil && *categories != nil {
		task.Categories = categories
	}

	var resp *todoWireTask
	req := apiRequest{method: http.MethodPatch, path: todoTaskPath(target, listID, taskID), body: task}
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, mailboxError("updating todo task", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("updating todo task: %w", errNilResponse)
	}

	result := todoConvertTask(*resp)
	return &result, nil
}

// DeleteTodoTask deletes a task.
func (c *Client) DeleteTodoTask(ctx context.Context, target, listID, taskID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return err
	}

	if err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: todoTaskPath(target, listID, taskID)}, nil); err != nil {
		return mailboxError("deleting todo task", target, todoGrantHint, err)
	}
	return nil
}

func todoValidImportance(importance string) bool {
	switch importance {
	case "low", "normal", "high":
		return true
	}
	return false
}

// todoKnownStatus and todoKnownImportance drop values outside Graph's enums,
// which the SDK parsed as unset.
func todoKnownStatus(status string) string {
	switch status {
	case "notStarted", "inProgress", "completed", "waitingOnOthers", "deferred":
		return status
	}
	return ""
}

func todoKnownImportance(importance string) string {
	if todoValidImportance(importance) {
		return importance
	}
	return ""
}

func todoConvertTask(t todoWireTask) TodoTask {
	task := TodoTask{
		ID:             t.ID,
		Title:          t.Title,
		Status:         todoKnownStatus(t.Status),
		Importance:     todoKnownImportance(t.Importance),
		CreatedAt:      todoFormatCreated(t.CreatedDateTime),
		CompletedAt:    todoNormalizeDateTime(t.CompletedDateTime),
		DueDate:        todoNormalizeDateTime(t.DueDateTime),
		StartDate:      todoNormalizeDateTime(t.StartDateTime),
		IsReminderOn:   t.IsReminderOn,
		ReminderDate:   todoNormalizeDateTime(t.ReminderDateTime),
		Categories:     t.Categories,
		HasAttachments: t.HasAttachments,
	}
	if t.Body != nil {
		task.Body = t.Body.Content
	}
	if t.Recurrence != nil {
		task.Recurrence = todoFormatRecurrence(t.Recurrence)
	}
	return task
}

// todoBuildRecurrence creates a recurrence with no end from a simple
// recurrence string.
func todoBuildRecurrence(recurrence string, start time.Time) (*todoWireRecurrence, error) {
	interval := int32(1)
	pattern := &todoWirePattern{Interval: &interval}

	switch recurrence {
	case "daily":
		pattern.Type = "daily"
	case "weekdays":
		pattern.Type = "weekly"
		pattern.DaysOfWeek = []string{"monday", "tuesday", "wednesday", "thursday", "friday"}
	case "weekly":
		pattern.Type = "weekly"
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

	return &todoWireRecurrence{
		Pattern: pattern,
		Range:   &todoWireRange{StartDate: start.Format("2006-01-02"), Type: "noEnd"},
	}, nil
}

// todoFormatRecurrence converts a recurrence pattern to a human-readable string.
func todoFormatRecurrence(r *todoWireRecurrence) string {
	p := r.Pattern
	if p == nil {
		return ""
	}

	interval := int32(1)
	if p.Interval != nil {
		interval = *p.Interval
	}
	dayOfMonth := int32(1)
	if p.DayOfMonth != nil {
		dayOfMonth = *p.DayOfMonth
	}

	switch p.Type {
	case "daily":
		if interval == 1 {
			return "Daily"
		}
		return fmt.Sprintf("Every %d days", interval)
	case "weekly":
		days := todoFormatDaysOfWeek(p.DaysOfWeek)
		if interval == 1 {
			return fmt.Sprintf("Weekly on %s", days)
		}
		return fmt.Sprintf("Every %d weeks on %s", interval, days)
	case "absoluteMonthly":
		if interval == 1 {
			return fmt.Sprintf("Monthly on day %d", dayOfMonth)
		}
		return fmt.Sprintf("Every %d months on day %d", interval, dayOfMonth)
	case "relativeMonthly":
		days := todoFormatDaysOfWeek(p.DaysOfWeek)
		if interval == 1 {
			return fmt.Sprintf("Monthly on %s", days)
		}
		return fmt.Sprintf("Every %d months on %s", interval, days)
	case "absoluteYearly":
		if interval == 1 {
			return fmt.Sprintf("Yearly on day %d", dayOfMonth)
		}
		return fmt.Sprintf("Every %d years on day %d", interval, dayOfMonth)
	case "relativeYearly":
		days := todoFormatDaysOfWeek(p.DaysOfWeek)
		if interval == 1 {
			return fmt.Sprintf("Yearly on %s", days)
		}
		return fmt.Sprintf("Every %d years on %s", interval, days)
	default:
		// The SDK parsed an unknown pattern type as unset.
		return ""
	}
}

// todoFormatDaysOfWeek title-cases Graph's day names. An unknown day reads as
// Sunday, the zero value the SDK gave it.
func todoFormatDaysOfWeek(days []string) string {
	if len(days) == 0 {
		return ""
	}
	names := make([]string, 0, len(days))
	for _, d := range days {
		switch d {
		case "sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday":
		default:
			d = "sunday"
		}
		names = append(names, strings.ToUpper(d[:1])+d[1:])
	}
	return strings.Join(names, ", ")
}

// --- Checklist Item methods ---

// ListChecklistItems returns all checklist items for a task.
func (c *Client) ListChecklistItems(ctx context.Context, target, listID, taskID string) ([]TodoChecklistItem, error) {
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	var resp *collectionPage[todoWireChecklistItem]
	req := apiRequest{method: http.MethodGet, path: todoTaskPath(target, listID, taskID, "checklistItems")}
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, mailboxError("listing checklist items", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing checklist items: %w", errNilResponse)
	}

	result := make([]TodoChecklistItem, 0, len(resp.Value))
	for _, item := range resp.Value {
		result = append(result, todoConvertChecklistItem(item))
	}
	return result, nil
}

// CreateChecklistItem creates a new checklist item on a task.
func (c *Client) CreateChecklistItem(ctx context.Context, target, listID, taskID, displayName string) (*TodoChecklistItem, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	var created *todoWireChecklistItem
	req := apiRequest{
		method: http.MethodPost,
		path:   todoTaskPath(target, listID, taskID, "checklistItems"),
		body:   todoChecklistItemWrite{DisplayName: &displayName},
	}
	if err := c.rest.do(ctx, req, &created); err != nil {
		return nil, mailboxError("creating checklist item", target, todoGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating checklist item: %w", errNilResponse)
	}

	result := todoConvertChecklistItem(*created)
	return &result, nil
}

// UpdateChecklistItem updates a checklist item's properties.
func (c *Client) UpdateChecklistItem(ctx context.Context, target, listID, taskID, itemID string, displayName *string, isChecked *bool) (*TodoChecklistItem, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "checklist item ID"); err != nil {
		return nil, err
	}

	var updated *todoWireChecklistItem
	req := apiRequest{
		method: http.MethodPatch,
		path:   todoTaskPath(target, listID, taskID, "checklistItems", itemID),
		body:   todoChecklistItemWrite{DisplayName: displayName, IsChecked: isChecked},
	}
	if err := c.rest.do(ctx, req, &updated); err != nil {
		return nil, mailboxError("updating checklist item", target, todoGrantHint, err)
	}
	if updated == nil {
		return nil, fmt.Errorf("updating checklist item: %w", errNilResponse)
	}

	result := todoConvertChecklistItem(*updated)
	return &result, nil
}

// DeleteChecklistItem deletes a checklist item.
func (c *Client) DeleteChecklistItem(ctx context.Context, target, listID, taskID, itemID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return err
	}
	if err := validateID(itemID, "checklist item ID"); err != nil {
		return err
	}

	req := apiRequest{method: http.MethodDelete, path: todoTaskPath(target, listID, taskID, "checklistItems", itemID)}
	if err := c.rest.do(ctx, req, nil); err != nil {
		return mailboxError("deleting checklist item", target, todoGrantHint, err)
	}
	return nil
}

// ToggleChecklistItem toggles the IsChecked state of a checklist item.
func (c *Client) ToggleChecklistItem(ctx context.Context, target, listID, taskID, itemID string) (*TodoChecklistItem, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}
	if err := validateID(itemID, "checklist item ID"); err != nil {
		return nil, err
	}

	path := todoTaskPath(target, listID, taskID, "checklistItems", itemID)

	// Get current state
	var current *todoWireChecklistItem
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: path}, &current); err != nil {
		return nil, mailboxError("getting checklist item", target, todoGrantHint, err)
	}
	if current == nil {
		return nil, fmt.Errorf("getting checklist item: %w", errNilResponse)
	}

	newChecked := !current.IsChecked

	var updated *todoWireChecklistItem
	req := apiRequest{method: http.MethodPatch, path: path, body: todoChecklistItemWrite{IsChecked: &newChecked}}
	if err := c.rest.do(ctx, req, &updated); err != nil {
		return nil, mailboxError("toggling checklist item", target, todoGrantHint, err)
	}
	if updated == nil {
		return nil, fmt.Errorf("toggling checklist item: %w", errNilResponse)
	}

	result := todoConvertChecklistItem(*updated)
	return &result, nil
}

func todoConvertChecklistItem(item todoWireChecklistItem) TodoChecklistItem {
	return TodoChecklistItem{
		ID:          item.ID,
		DisplayName: item.DisplayName,
		IsChecked:   item.IsChecked,
		CreatedAt:   todoFormatCreated(item.CreatedDateTime),
	}
}

// --- Attachment methods ---

// ListTodoAttachments returns all attachments for a task.
func (c *Client) ListTodoAttachments(ctx context.Context, target, listID, taskID string) ([]TodoAttachment, error) {
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	var resp *collectionPage[todoWireAttachment]
	req := apiRequest{method: http.MethodGet, path: todoTaskPath(target, listID, taskID, "attachments")}
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, mailboxError("listing todo attachments", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing todo attachments: %w", errNilResponse)
	}

	result := make([]TodoAttachment, 0, len(resp.Value))
	for _, a := range resp.Value {
		result = append(result, a.toTodoAttachment())
	}
	return result, nil
}

// UploadTodoAttachment uploads a file attachment to a task.
func (c *Client) UploadTodoAttachment(ctx context.Context, target, listID, taskID, name, contentType string, content []byte) (*TodoAttachment, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	att := todoFileAttachmentWrite{ODataType: todoFileAttachmentType, ContentType: contentType, Name: name}
	if content != nil {
		encoded := base64.StdEncoding.EncodeToString(content)
		att.ContentBytes = &encoded
	}

	var created *todoWireAttachment
	req := apiRequest{method: http.MethodPost, path: todoTaskPath(target, listID, taskID, "attachments"), body: att}
	if err := c.rest.do(ctx, req, &created); err != nil {
		return nil, mailboxError("uploading todo attachment", target, todoGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("uploading todo attachment: %w", errNilResponse)
	}

	result := created.toTodoAttachment()
	return &result, nil
}

// DownloadTodoAttachment downloads a task attachment's content.
func (c *Client) DownloadTodoAttachment(ctx context.Context, target, listID, taskID, attachmentID string) (name, contentType string, content []byte, err error) {
	if e := validateID(listID, "list ID"); e != nil {
		return "", "", nil, e
	}
	if e := validateID(taskID, "task ID"); e != nil {
		return "", "", nil, e
	}
	if e := validateID(attachmentID, "attachment ID"); e != nil {
		return "", "", nil, e
	}

	resp, err := c.rest.send(ctx, apiRequest{method: http.MethodGet, path: todoTaskPath(target, listID, taskID, "attachments", attachmentID)})
	if err != nil {
		return "", "", nil, mailboxError("downloading todo attachment", target, todoGrantHint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, todoAttachmentResponseLimit+1))
	if err != nil {
		return "", "", nil, mailboxError("downloading todo attachment", target, todoGrantHint, fmt.Errorf("reading Graph response: %w", err))
	}
	if len(data) > todoAttachmentResponseLimit {
		return "", "", nil, fmt.Errorf("attachment exceeds %d byte limit", maxAttachmentBytes)
	}
	var att *todoWireAttachment
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &att); err != nil {
			return "", "", nil, mailboxError("downloading todo attachment", target, todoGrantHint, fmt.Errorf("decoding Graph response: %w", err))
		}
	}
	if att == nil {
		return "", "", nil, fmt.Errorf("downloading todo attachment: %w", errNilResponse)
	}

	name = att.Name
	contentType = att.ContentType

	// Only a taskFileAttachment carries content.
	if att.ODataType == todoFileAttachmentType && att.ContentBytes != nil {
		content, err = base64.StdEncoding.DecodeString(*att.ContentBytes)
		if err != nil {
			return "", "", nil, mailboxError("downloading todo attachment", target, todoGrantHint, err)
		}
	}

	if len(content) > maxAttachmentBytes {
		return "", "", nil, fmt.Errorf("attachment %q is %d bytes, exceeds %d byte limit", name, len(content), maxAttachmentBytes)
	}

	return name, contentType, content, nil
}

// DeleteTodoAttachment deletes a task attachment.
func (c *Client) DeleteTodoAttachment(ctx context.Context, target, listID, taskID, attachmentID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return err
	}
	if err := validateID(attachmentID, "attachment ID"); err != nil {
		return err
	}

	req := apiRequest{method: http.MethodDelete, path: todoTaskPath(target, listID, taskID, "attachments", attachmentID)}
	if err := c.rest.do(ctx, req, nil); err != nil {
		return mailboxError("deleting todo attachment", target, todoGrantHint, err)
	}
	return nil
}

// --- Linked Resource methods ---

// ListLinkedResources returns all linked resources for a task.
func (c *Client) ListLinkedResources(ctx context.Context, target, listID, taskID string) ([]TodoLinkedResource, error) {
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	var resp *collectionPage[todoWireLinkedResource]
	req := apiRequest{method: http.MethodGet, path: todoTaskPath(target, listID, taskID, "linkedResources")}
	if err := c.rest.do(ctx, req, &resp); err != nil {
		return nil, mailboxError("listing linked resources", target, todoGrantHint, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing linked resources: %w", errNilResponse)
	}

	result := make([]TodoLinkedResource, 0, len(resp.Value))
	for _, r := range resp.Value {
		result = append(result, r.toTodoLinkedResource())
	}
	return result, nil
}

// CreateLinkedResource creates a new linked resource on a task.
func (c *Client) CreateLinkedResource(ctx context.Context, target, listID, taskID, displayName, appName, externalID, webURL string) (*TodoLinkedResource, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return nil, err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return nil, err
	}

	body := struct {
		ApplicationName string `json:"applicationName"`
		DisplayName     string `json:"displayName"`
		ExternalID      string `json:"externalId"`
		WebURL          string `json:"webUrl"`
	}{appName, displayName, externalID, webURL}

	var created *todoWireLinkedResource
	req := apiRequest{method: http.MethodPost, path: todoTaskPath(target, listID, taskID, "linkedResources"), body: body}
	if err := c.rest.do(ctx, req, &created); err != nil {
		return nil, mailboxError("creating linked resource", target, todoGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating linked resource: %w", errNilResponse)
	}

	result := created.toTodoLinkedResource()
	return &result, nil
}

// DeleteLinkedResource deletes a linked resource from a task.
func (c *Client) DeleteLinkedResource(ctx context.Context, target, listID, taskID, resourceID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(listID, "list ID"); err != nil {
		return err
	}
	if err := validateID(taskID, "task ID"); err != nil {
		return err
	}
	if err := validateID(resourceID, "linked resource ID"); err != nil {
		return err
	}

	req := apiRequest{method: http.MethodDelete, path: todoTaskPath(target, listID, taskID, "linkedResources", resourceID)}
	if err := c.rest.do(ctx, req, nil); err != nil {
		return mailboxError("deleting linked resource", target, todoGrantHint, err)
	}
	return nil
}
