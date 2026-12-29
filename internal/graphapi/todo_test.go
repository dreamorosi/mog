package graphapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// todoStep is one expected Graph exchange: the request the client must send
// and the response the fake returns. An empty body means no request body; a
// status of 204 answers with no content.
type todoStep struct {
	method   string
	path     string
	query    string
	body     string
	status   int
	response string
}

// todoClient returns a client that expects exactly steps, in order.
func todoClient(t *testing.T, steps ...todoStep) *Client {
	t.Helper()
	next := 0
	t.Cleanup(func() {
		if next != len(steps) {
			t.Errorf("Graph requests = %d, want %d", next, len(steps))
		}
	})
	return testGraphClient(t, func(req *http.Request) *http.Response {
		if next >= len(steps) {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		step := steps[next]
		next++
		if req.Method != step.method {
			t.Errorf("method = %s, want %s", req.Method, step.method)
		}
		if got := req.URL.EscapedPath(); got != step.path {
			t.Errorf("path = %q, want %q", got, step.path)
		}
		if req.URL.RawQuery != step.query {
			t.Errorf("query = %q, want %q", req.URL.RawQuery, step.query)
		}
		var data []byte
		if req.Body != nil {
			data, _ = io.ReadAll(req.Body)
		}
		if step.body == "" {
			if len(data) != 0 {
				t.Errorf("request body = %s, want none", data)
			}
		} else {
			if ct := req.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			var got, want any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("decoding request body %s: %v", data, err)
			}
			if err := json.Unmarshal([]byte(step.body), &want); err != nil {
				t.Fatalf("decoding wanted body: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("request body = %s, want %s", data, step.body)
			}
		}
		switch step.status {
		case http.StatusNoContent:
			return replyDraftNoContentResponse(req)
		case 0, http.StatusOK, http.StatusCreated:
			return graphJSONResponse(req, step.response)
		default:
			return replyDraftErrorResponse(req, step.status, "ErrorItemNotFound", step.response)
		}
	})
}

const todoTaskJSON = `{
	"id": "task-1",
	"title": "Pay rent",
	"status": "inProgress",
	"importance": "high",
	"createdDateTime": "2026-01-02T03:04:05.1234567Z",
	"completedDateTime": {"dateTime": "2026-01-05T10:00:00.0000000", "timeZone": "UTC"},
	"dueDateTime": {"dateTime": "2026-01-04T00:00:00.0000000", "timeZone": "UTC"},
	"body": {"content": "Transfer to landlord", "contentType": "text"},
	"startDateTime": {"dateTime": "2026-01-03T00:00:00.0000000", "timeZone": "UTC"},
	"isReminderOn": true,
	"reminderDateTime": {"dateTime": "2026-01-03T09:30:00.0000000", "timeZone": "UTC"},
	"recurrence": {
		"pattern": {"type": "weekly", "interval": 2, "daysOfWeek": ["monday", "friday"], "firstDayOfWeek": "sunday"},
		"range": {"type": "noEnd", "startDate": "2026-01-03"}
	},
	"categories": ["Bills"],
	"hasAttachments": true
}`

var todoTaskWant = TodoTask{
	ID:             "task-1",
	Title:          "Pay rent",
	Status:         "inProgress",
	Importance:     "high",
	DueDate:        "2026-01-04T00:00:00Z",
	CreatedAt:      "2026-01-02T03:04:05Z",
	CompletedAt:    "2026-01-05T10:00:00Z",
	Body:           "Transfer to landlord",
	StartDate:      "2026-01-03T00:00:00Z",
	IsReminderOn:   true,
	ReminderDate:   "2026-01-03T09:30:00Z",
	Recurrence:     "Every 2 weeks on Monday, Friday",
	Categories:     []string{"Bills"},
	HasAttachments: true,
}

func TestTodoListsRequestsAndMapping(t *testing.T) {
	ctx := context.Background()
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: "/v1.0/me/todo/lists",
			response: `{"value":[{"id":"list-1","displayName":"Tasks","isOwner":true,"wellknownListName":"defaultList"},{"id":"list-2"}]}`},
		todoStep{method: http.MethodPost, path: "/v1.0/users/shared%40example.com/todo/lists",
			body: `{"displayName":"Work"}`, status: http.StatusCreated,
			response: `{"id":"list-3","displayName":"Work","isOwner":false}`},
		todoStep{method: http.MethodDelete, path: "/v1.0/me/todo/lists/AQMk%2Ba%2Fb%3D", status: http.StatusNoContent},
	)

	lists, err := client.ListTodoLists(ctx, "")
	if err != nil {
		t.Fatalf("ListTodoLists() error = %v", err)
	}
	wantLists := []TodoList{{ID: "list-1", DisplayName: "Tasks", IsOwner: true}, {ID: "list-2"}}
	if !reflect.DeepEqual(lists, wantLists) {
		t.Errorf("ListTodoLists() = %#v, want %#v", lists, wantLists)
	}

	created, err := client.CreateTodoList(ctx, "shared@example.com", "Work")
	if err != nil {
		t.Fatalf("CreateTodoList() error = %v", err)
	}
	if want := (TodoList{ID: "list-3", DisplayName: "Work"}); *created != want {
		t.Errorf("CreateTodoList() = %#v, want %#v", *created, want)
	}

	if err := client.DeleteTodoList(ctx, "", "AQMk+a/b="); err != nil {
		t.Fatalf("DeleteTodoList() error = %v", err)
	}
}

func TestListTodoTasksSendsTopAndStatusFilter(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: "/v1.0/users/shared%40example.com/todo/lists/list-1/tasks",
			query:    "$filter=status%20eq%20%27completed%27&$top=10",
			response: `{"value":[` + todoTaskJSON + `,{"id":"task-2","status":"someNewStatus","importance":"urgent"}],"@odata.nextLink":"https://graph.microsoft.com/v1.0/next"}`},
		todoStep{method: http.MethodGet, path: "/v1.0/me/todo/lists/list-1/tasks", query: "$top=25", response: `{"value":[]}`},
	)

	tasks, err := client.ListTodoTasks(context.Background(), "shared@example.com", "list-1", 10, "completed")
	if err != nil {
		t.Fatalf("ListTodoTasks() error = %v", err)
	}
	want := []TodoTask{todoTaskWant, {ID: "task-2"}}
	if !reflect.DeepEqual(tasks, want) {
		t.Errorf("ListTodoTasks() =\n%#v\nwant\n%#v", tasks, want)
	}

	tasks, err = client.ListTodoTasks(context.Background(), "", "list-1", 0, "")
	if err != nil {
		t.Fatalf("ListTodoTasks() default error = %v", err)
	}
	if len(tasks) != 0 || tasks == nil {
		t.Errorf("ListTodoTasks() default = %#v, want an empty slice", tasks)
	}
}

func TestListTodoTasksRejectsUnknownStatusBeforeSending(t *testing.T) {
	client := todoClient(t)
	_, err := client.ListTodoTasks(context.Background(), "", "list-1", 10, "completed' or 1 eq 1")
	if err == nil || !strings.Contains(err.Error(), "invalid status") {
		t.Fatalf("ListTodoTasks() error = %v, want invalid status", err)
	}
}

func TestGetTodoTaskMapsTheTask(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: "/v1.0/me/todo/lists/list-1/tasks/task-1", response: todoTaskJSON},
	)
	task, err := client.GetTodoTask(context.Background(), "", "list-1", "task-1")
	if err != nil {
		t.Fatalf("GetTodoTask() error = %v", err)
	}
	if !reflect.DeepEqual(*task, todoTaskWant) {
		t.Errorf("GetTodoTask() =\n%#v\nwant\n%#v", *task, todoTaskWant)
	}
}

func TestGetTodoTaskWrapsGraphError(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: "/v1.0/me/todo/lists/list-1/tasks/task-1",
			status: http.StatusNotFound, response: "The specified object was not found in the store."},
	)
	_, err := client.GetTodoTask(context.Background(), "", "list-1", "task-1")
	if err == nil || err.Error() != "getting todo task: The specified object was not found in the store." {
		t.Fatalf("GetTodoTask() error = %v", err)
	}
	var gerr *GraphError
	if !errors.As(err, &gerr) || gerr.StatusCode != http.StatusNotFound || gerr.Code != "ErrorItemNotFound" {
		t.Errorf("GetTodoTask() error does not unwrap to the Graph error: %#v", err)
	}
}

func TestCreateTodoTaskSendsEverySetField(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodPost, path: "/v1.0/users/shared%40example.com/todo/lists/list-1/tasks",
			body: `{
				"title": "Pay rent",
				"dueDateTime": {"dateTime": "2026-06-15T09:00:00", "timeZone": "UTC"},
				"importance": "high",
				"body": {"content": "Transfer", "contentType": "text"},
				"startDateTime": {"dateTime": "2026-06-15T00:00:00", "timeZone": "UTC"},
				"reminderDateTime": {"dateTime": "2026-06-14T18:30:00", "timeZone": "UTC"},
				"isReminderOn": true,
				"recurrence": {
					"pattern": {"type": "weekly", "interval": 1, "daysOfWeek": ["monday"]},
					"range": {"type": "noEnd", "startDate": "2026-06-15"}
				},
				"categories": ["Bills", "Home"]
			}`,
			status: http.StatusCreated, response: todoTaskJSON},
	)
	task, err := client.CreateTodoTask(context.Background(), "shared@example.com", "list-1", "Pay rent",
		"2026-06-15T11:00:00+02:00", "high", "Transfer", "2026-06-15", "2026-06-14T18:30", "weekly", []string{"Bills", "Home"})
	if err != nil {
		t.Fatalf("CreateTodoTask() error = %v", err)
	}
	if !reflect.DeepEqual(*task, todoTaskWant) {
		t.Errorf("CreateTodoTask() =\n%#v\nwant\n%#v", *task, todoTaskWant)
	}
}

func TestCreateTodoTaskSendsOnlyTheTitleByDefault(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodPost, path: "/v1.0/me/todo/lists/list-1/tasks",
			body: `{"title":""}`, status: http.StatusCreated, response: `{"id":"task-9"}`},
	)
	task, err := client.CreateTodoTask(context.Background(), "", "list-1", "", "", "", "", "", "", "", []string{})
	if err != nil {
		t.Fatalf("CreateTodoTask() error = %v", err)
	}
	if want := (TodoTask{ID: "task-9"}); !reflect.DeepEqual(*task, want) {
		t.Errorf("CreateTodoTask() = %#v, want %#v", *task, want)
	}
}

func TestCreateTodoTaskRecurrenceStartsFromTheDueDate(t *testing.T) {
	tests := []struct {
		recurrence string
		pattern    string
	}{
		{"daily", `{"type":"daily","interval":1}`},
		{"weekdays", `{"type":"weekly","interval":1,"daysOfWeek":["monday","tuesday","wednesday","thursday","friday"]}`},
		{"monthly", `{"type":"absoluteMonthly","interval":1,"dayOfMonth":20}`},
		{"yearly", `{"type":"absoluteYearly","interval":1,"dayOfMonth":20,"month":3}`},
	}
	for _, tc := range tests {
		t.Run(tc.recurrence, func(t *testing.T) {
			client := todoClient(t,
				todoStep{method: http.MethodPost, path: "/v1.0/me/todo/lists/list-1/tasks",
					body: `{"title":"Water plants",
						"dueDateTime":{"dateTime":"2026-03-20T00:00:00","timeZone":"UTC"},
						"recurrence":{"pattern":` + tc.pattern + `,"range":{"type":"noEnd","startDate":"2026-03-20"}}}`,
					response: `{"id":"task-1"}`},
			)
			if _, err := client.CreateTodoTask(context.Background(), "", "list-1", "Water plants",
				"2026-03-20", "", "", "", "", tc.recurrence, nil); err != nil {
				t.Fatalf("CreateTodoTask() error = %v", err)
			}
		})
	}
}

func TestCreateTodoTaskValidatesBeforeSending(t *testing.T) {
	tests := []struct {
		name                                               string
		due, importance, start, reminder, recurrence, want string
	}{
		{name: "due", due: "tomorrow", want: `invalid due date "tomorrow"`},
		{name: "importance", importance: "urgent", want: `invalid importance: "urgent" (must be low, normal, or high)`},
		{name: "start", start: "soon", want: `invalid start date "soon"`},
		{name: "reminder", reminder: "later", want: `invalid reminder date "later"`},
		{name: "recurrence", recurrence: "hourly", want: `invalid recurrence "hourly": use daily, weekdays, weekly, monthly, or yearly`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := todoClient(t)
			_, err := client.CreateTodoTask(context.Background(), "", "list-1", "t", tc.due, tc.importance, "", tc.start, tc.reminder, tc.recurrence, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("CreateTodoTask() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCompleteTodoTaskPatchesStatus(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodPatch, path: "/v1.0/users/shared%40example.com/todo/lists/list-1/tasks/task-1",
			body: `{"status":"completed"}`, response: todoTaskJSON},
		todoStep{method: http.MethodPatch, path: "/v1.0/me/todo/lists/list-1/tasks/task-1",
			body: `{"status":"completed"}`, status: http.StatusNoContent},
	)
	if err := client.CompleteTodoTask(context.Background(), "shared@example.com", "list-1", "task-1"); err != nil {
		t.Fatalf("CompleteTodoTask() error = %v", err)
	}
	if err := client.CompleteTodoTask(context.Background(), "", "list-1", "task-1"); err != nil {
		t.Fatalf("CompleteTodoTask() with no content error = %v", err)
	}
}

func TestUpdateTodoTaskPatchesOnlyTheFieldsSet(t *testing.T) {
	str := func(s string) *string { return &s }
	tests := []struct {
		name       string
		title      *string
		due        *string
		importance *string
		body       *string
		start      *string
		reminder   *string
		recurrence *string
		categories *[]string
		want       string
	}{
		{name: "title", title: str("Renamed"), want: `{"title":"Renamed"}`},
		{
			name: "every field", title: str("T"), due: str("2026-06-15"), importance: str("low"), body: str(""),
			start: str("2026-06-14"), reminder: str("2026-06-14T08:00:00Z"), recurrence: str("monthly"),
			categories: &[]string{"A"},
			want: `{"title":"T",
				"dueDateTime":{"dateTime":"2026-06-15T00:00:00","timeZone":"UTC"},
				"importance":"low",
				"body":{"content":"","contentType":"text"},
				"startDateTime":{"dateTime":"2026-06-14T00:00:00","timeZone":"UTC"},
				"reminderDateTime":{"dateTime":"2026-06-14T08:00:00","timeZone":"UTC"},
				"isReminderOn":true,
				"recurrence":{"pattern":{"type":"absoluteMonthly","interval":1,"dayOfMonth":14},"range":{"type":"noEnd","startDate":"2026-06-14"}},
				"categories":["A"]}`,
		},
		{name: "clearing the reminder turns it off", reminder: str(""), want: `{"isReminderOn":false}`},
		{name: "empty categories clear them", categories: &[]string{}, want: `{"categories":[]}`},
		{name: "clearing due, start and recurrence sends null", title: str("T"), due: str(""), start: str(""), recurrence: str(""),
			want: `{"title":"T","dueDateTime":null,"startDateTime":null,"recurrence":null}`},
		{name: "clearing only the due date", due: str(""), want: `{"dueDateTime":null}`},
		{name: "a nil category list stays out of the patch", title: str("T"), categories: new([]string), want: `{"title":"T"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := todoClient(t,
				todoStep{method: http.MethodPatch, path: "/v1.0/me/todo/lists/list-1/tasks/task-1", body: tc.want, response: todoTaskJSON},
			)
			task, err := client.UpdateTodoTask(context.Background(), "", "list-1", "task-1",
				tc.title, tc.due, tc.importance, tc.body, tc.start, tc.reminder, tc.recurrence, tc.categories)
			if err != nil {
				t.Fatalf("UpdateTodoTask() error = %v", err)
			}
			if !reflect.DeepEqual(*task, todoTaskWant) {
				t.Errorf("UpdateTodoTask() = %#v, want %#v", *task, todoTaskWant)
			}
		})
	}
}

func TestUpdateTodoTaskRejectsBadImportance(t *testing.T) {
	client := todoClient(t)
	bad := "urgent"
	_, err := client.UpdateTodoTask(context.Background(), "", "list-1", "task-1", nil, nil, &bad, nil, nil, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid importance") {
		t.Fatalf("UpdateTodoTask() error = %v, want invalid importance", err)
	}
}

func TestDeleteTodoTaskAddressesTheTask(t *testing.T) {
	client := todoClient(t,
		todoStep{method: http.MethodDelete, path: "/v1.0/users/shared%40example.com/todo/lists/list-1/tasks/task-1", status: http.StatusNoContent},
	)
	if err := client.DeleteTodoTask(context.Background(), "shared@example.com", "list-1", "task-1"); err != nil {
		t.Fatalf("DeleteTodoTask() error = %v", err)
	}
}

func TestChecklistItemRequestsAndMapping(t *testing.T) {
	ctx := context.Background()
	const base = "/v1.0/me/todo/lists/list-1/tasks/task-1/checklistItems"
	str := func(s string) *string { return &s }
	boolean := func(b bool) *bool { return &b }
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: base,
			response: `{"value":[{"id":"item-1","displayName":"Step one","isChecked":true,"createdDateTime":"2026-01-02T03:04:05.1234567Z","checkedDateTime":"2026-01-03T00:00:00Z"},{"id":"item-2"}]}`},
		todoStep{method: http.MethodPost, path: base, body: `{"displayName":"Step two"}`, status: http.StatusCreated,
			response: `{"id":"item-3","displayName":"Step two","isChecked":false,"createdDateTime":"2026-01-02T03:04:05Z"}`},
		todoStep{method: http.MethodPatch, path: base + "/item-3", body: `{"isChecked":false}`,
			response: `{"id":"item-3","displayName":"Step two"}`},
		todoStep{method: http.MethodPatch, path: base + "/item-3", body: `{"displayName":"","isChecked":true}`,
			response: `{"id":"item-3","isChecked":true}`},
		todoStep{method: http.MethodDelete, path: base + "/item-3", status: http.StatusNoContent},
	)

	items, err := client.ListChecklistItems(ctx, "", "list-1", "task-1")
	if err != nil {
		t.Fatalf("ListChecklistItems() error = %v", err)
	}
	wantItems := []TodoChecklistItem{
		{ID: "item-1", DisplayName: "Step one", IsChecked: true, CreatedAt: "2026-01-02T03:04:05Z"},
		{ID: "item-2"},
	}
	if !reflect.DeepEqual(items, wantItems) {
		t.Errorf("ListChecklistItems() = %#v, want %#v", items, wantItems)
	}

	created, err := client.CreateChecklistItem(ctx, "", "list-1", "task-1", "Step two")
	if err != nil {
		t.Fatalf("CreateChecklistItem() error = %v", err)
	}
	if want := (TodoChecklistItem{ID: "item-3", DisplayName: "Step two", CreatedAt: "2026-01-02T03:04:05Z"}); *created != want {
		t.Errorf("CreateChecklistItem() = %#v, want %#v", *created, want)
	}

	updated, err := client.UpdateChecklistItem(ctx, "", "list-1", "task-1", "item-3", nil, boolean(false))
	if err != nil {
		t.Fatalf("UpdateChecklistItem() error = %v", err)
	}
	if want := (TodoChecklistItem{ID: "item-3", DisplayName: "Step two"}); *updated != want {
		t.Errorf("UpdateChecklistItem() = %#v, want %#v", *updated, want)
	}
	if _, err := client.UpdateChecklistItem(ctx, "", "list-1", "task-1", "item-3", str(""), boolean(true)); err != nil {
		t.Fatalf("UpdateChecklistItem() both fields error = %v", err)
	}

	if err := client.DeleteChecklistItem(ctx, "", "list-1", "task-1", "item-3"); err != nil {
		t.Fatalf("DeleteChecklistItem() error = %v", err)
	}
}

func TestToggleChecklistItemFlipsTheCurrentState(t *testing.T) {
	const item = "/v1.0/users/shared%40example.com/todo/lists/list-1/tasks/task-1/checklistItems/item-1"
	tests := []struct {
		name    string
		current string
		patch   string
	}{
		{name: "unchecked", current: `{"id":"item-1","isChecked":false}`, patch: `{"isChecked":true}`},
		{name: "checked", current: `{"id":"item-1","isChecked":true}`, patch: `{"isChecked":false}`},
		{name: "unset", current: `{"id":"item-1"}`, patch: `{"isChecked":true}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := todoClient(t,
				todoStep{method: http.MethodGet, path: item, response: tc.current},
				todoStep{method: http.MethodPatch, path: item, body: tc.patch, response: `{"id":"item-1","displayName":"Step","isChecked":true}`},
			)
			got, err := client.ToggleChecklistItem(context.Background(), "shared@example.com", "list-1", "task-1", "item-1")
			if err != nil {
				t.Fatalf("ToggleChecklistItem() error = %v", err)
			}
			if want := (TodoChecklistItem{ID: "item-1", DisplayName: "Step", IsChecked: true}); *got != want {
				t.Errorf("ToggleChecklistItem() = %#v, want %#v", *got, want)
			}
		})
	}
}

func TestToggleChecklistItemNamesTheFailingStep(t *testing.T) {
	const item = "/v1.0/me/todo/lists/list-1/tasks/task-1/checklistItems/item-1"
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: item, response: `{"id":"item-1"}`},
		todoStep{method: http.MethodPatch, path: item, body: `{"isChecked":true}`, status: http.StatusNotFound, response: "gone"},
	)
	_, err := client.ToggleChecklistItem(context.Background(), "", "list-1", "task-1", "item-1")
	if err == nil || err.Error() != "toggling checklist item: gone" {
		t.Fatalf("ToggleChecklistItem() error = %v, want toggling checklist item: gone", err)
	}
}

func TestTodoAttachmentRequestsAndMapping(t *testing.T) {
	ctx := context.Background()
	const base = "/v1.0/users/shared%40example.com/todo/lists/list-1/tasks/task-1/attachments"
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: base,
			response: `{"value":[{"@odata.type":"#microsoft.graph.taskFileAttachment","id":"att-1","name":"a.txt","contentType":"text/plain","size":5}]}`},
		todoStep{method: http.MethodPost, path: base,
			body:     `{"@odata.type":"#microsoft.graph.taskFileAttachment","name":"a.txt","contentType":"text/plain","contentBytes":"aGVsbG8="}`,
			status:   http.StatusCreated,
			response: `{"@odata.type":"#microsoft.graph.taskFileAttachment","id":"att-1","name":"a.txt","contentType":"text/plain","size":5}`},
		todoStep{method: http.MethodPost, path: base,
			body:   `{"@odata.type":"#microsoft.graph.taskFileAttachment","name":"empty","contentType":"text/plain","contentBytes":""}`,
			status: http.StatusCreated, response: `{"id":"att-2","name":"empty"}`},
		todoStep{method: http.MethodPost, path: base,
			body:   `{"@odata.type":"#microsoft.graph.taskFileAttachment","name":"none","contentType":""}`,
			status: http.StatusCreated, response: `{"id":"att-3","name":"none"}`},
		todoStep{method: http.MethodDelete, path: base + "/att-1", status: http.StatusNoContent},
	)

	atts, err := client.ListTodoAttachments(ctx, "shared@example.com", "list-1", "task-1")
	if err != nil {
		t.Fatalf("ListTodoAttachments() error = %v", err)
	}
	want := TodoAttachment{ID: "att-1", Name: "a.txt", ContentType: "text/plain", Size: 5}
	if !reflect.DeepEqual(atts, []TodoAttachment{want}) {
		t.Errorf("ListTodoAttachments() = %#v, want %#v", atts, want)
	}

	created, err := client.UploadTodoAttachment(ctx, "shared@example.com", "list-1", "task-1", "a.txt", "text/plain", []byte("hello"))
	if err != nil {
		t.Fatalf("UploadTodoAttachment() error = %v", err)
	}
	if *created != want {
		t.Errorf("UploadTodoAttachment() = %#v, want %#v", *created, want)
	}
	if _, err := client.UploadTodoAttachment(ctx, "shared@example.com", "list-1", "task-1", "empty", "text/plain", []byte{}); err != nil {
		t.Fatalf("UploadTodoAttachment() empty error = %v", err)
	}
	if _, err := client.UploadTodoAttachment(ctx, "shared@example.com", "list-1", "task-1", "none", "", nil); err != nil {
		t.Fatalf("UploadTodoAttachment() nil error = %v", err)
	}

	if err := client.DeleteTodoAttachment(ctx, "shared@example.com", "list-1", "task-1", "att-1"); err != nil {
		t.Fatalf("DeleteTodoAttachment() error = %v", err)
	}
}

func TestDownloadTodoAttachmentReadsFileContent(t *testing.T) {
	const path = "/v1.0/me/todo/lists/list-1/tasks/task-1/attachments/att-1"
	tests := []struct {
		name        string
		response    string
		wantContent []byte
	}{
		{
			name:        "file attachment",
			response:    `{"@odata.type":"#microsoft.graph.taskFileAttachment","id":"att-1","name":"a.txt","contentType":"text/plain","size":5,"contentBytes":"aGVsbG8="}`,
			wantContent: []byte("hello"),
		},
		{
			// The SDK only decoded contentBytes on a taskFileAttachment.
			name:     "untyped attachment",
			response: `{"id":"att-1","name":"a.txt","contentType":"text/plain","contentBytes":"not base64!"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := todoClient(t, todoStep{method: http.MethodGet, path: path, response: tc.response})
			name, contentType, content, err := client.DownloadTodoAttachment(context.Background(), "", "list-1", "task-1", "att-1")
			if err != nil {
				t.Fatalf("DownloadTodoAttachment() error = %v", err)
			}
			if name != "a.txt" || contentType != "text/plain" || !reflect.DeepEqual(content, tc.wantContent) {
				t.Errorf("DownloadTodoAttachment() = %q, %q, %q; want a.txt, text/plain, %q", name, contentType, content, tc.wantContent)
			}
		})
	}
}

func TestDownloadTodoAttachmentErrors(t *testing.T) {
	const path = "/v1.0/me/todo/lists/list-1/tasks/task-1/attachments/att-1"
	t.Run("graph error", func(t *testing.T) {
		client := todoClient(t, todoStep{method: http.MethodGet, path: path, status: http.StatusNotFound, response: "missing"})
		_, _, _, err := client.DownloadTodoAttachment(context.Background(), "", "list-1", "task-1", "att-1")
		if err == nil || err.Error() != "downloading todo attachment: missing" {
			t.Fatalf("DownloadTodoAttachment() error = %v", err)
		}
	})
	t.Run("bad base64", func(t *testing.T) {
		client := todoClient(t, todoStep{method: http.MethodGet, path: path,
			response: `{"@odata.type":"#microsoft.graph.taskFileAttachment","contentBytes":"not base64!"}`})
		_, _, _, err := client.DownloadTodoAttachment(context.Background(), "", "list-1", "task-1", "att-1")
		if err == nil || !strings.HasPrefix(err.Error(), "downloading todo attachment: ") {
			t.Fatalf("DownloadTodoAttachment() error = %v", err)
		}
	})
	t.Run("empty response", func(t *testing.T) {
		client := testGraphClient(t, graphEmptyResponse)
		_, _, _, err := client.DownloadTodoAttachment(context.Background(), "", "list-1", "task-1", "att-1")
		if !errors.Is(err, errNilResponse) {
			t.Fatalf("DownloadTodoAttachment() error = %v, want errNilResponse", err)
		}
	})
}

func TestLinkedResourceRequestsAndMapping(t *testing.T) {
	ctx := context.Background()
	const base = "/v1.0/me/todo/lists/list-1/tasks/task-1/linkedResources"
	client := todoClient(t,
		todoStep{method: http.MethodGet, path: base,
			response: `{"value":[{"id":"lr-1","displayName":"Ticket","applicationName":"Jira","externalId":"MOG-1","webUrl":"https://example.com/MOG-1"}]}`},
		todoStep{method: http.MethodPost, path: base,
			body:     `{"applicationName":"Jira","displayName":"Ticket","externalId":"","webUrl":"https://example.com/MOG-1"}`,
			status:   http.StatusCreated,
			response: `{"id":"lr-2","displayName":"Ticket","applicationName":"Jira","webUrl":"https://example.com/MOG-1"}`},
		todoStep{method: http.MethodDelete, path: base + "/lr-2", status: http.StatusNoContent},
	)

	resources, err := client.ListLinkedResources(ctx, "", "list-1", "task-1")
	if err != nil {
		t.Fatalf("ListLinkedResources() error = %v", err)
	}
	want := []TodoLinkedResource{{ID: "lr-1", DisplayName: "Ticket", ApplicationName: "Jira", ExternalID: "MOG-1", WebURL: "https://example.com/MOG-1"}}
	if !reflect.DeepEqual(resources, want) {
		t.Errorf("ListLinkedResources() = %#v, want %#v", resources, want)
	}

	created, err := client.CreateLinkedResource(ctx, "", "list-1", "task-1", "Ticket", "Jira", "", "https://example.com/MOG-1")
	if err != nil {
		t.Fatalf("CreateLinkedResource() error = %v", err)
	}
	if wantCreated := (TodoLinkedResource{ID: "lr-2", DisplayName: "Ticket", ApplicationName: "Jira", WebURL: "https://example.com/MOG-1"}); *created != wantCreated {
		t.Errorf("CreateLinkedResource() = %#v, want %#v", *created, wantCreated)
	}

	if err := client.DeleteLinkedResource(ctx, "", "list-1", "task-1", "lr-2"); err != nil {
		t.Fatalf("DeleteLinkedResource() error = %v", err)
	}
}

func TestTodoSingleItemNilResponse(t *testing.T) {
	ctx := context.Background()
	client := testGraphClient(t, graphEmptyResponse)
	calls := map[string]func() error{
		"CreateTodoList": func() error { _, err := client.CreateTodoList(ctx, "", "Work"); return err },
		"GetTodoTask":    func() error { _, err := client.GetTodoTask(ctx, "", "l", "t"); return err },
		"CreateTodoTask": func() error {
			_, err := client.CreateTodoTask(ctx, "", "l", "t", "", "", "", "", "", "", nil)
			return err
		},
		"UpdateTodoTask": func() error {
			_, err := client.UpdateTodoTask(ctx, "", "l", "t", nil, nil, nil, nil, nil, nil, nil, nil)
			return err
		},
		"CreateChecklistItem":  func() error { _, err := client.CreateChecklistItem(ctx, "", "l", "t", "x"); return err },
		"UpdateChecklistItem":  func() error { _, err := client.UpdateChecklistItem(ctx, "", "l", "t", "i", nil, nil); return err },
		"ToggleChecklistItem":  func() error { _, err := client.ToggleChecklistItem(ctx, "", "l", "t", "i"); return err },
		"UploadTodoAttachment": func() error { _, err := client.UploadTodoAttachment(ctx, "", "l", "t", "n", "c", nil); return err },
		"CreateLinkedResource": func() error { _, err := client.CreateLinkedResource(ctx, "", "l", "t", "d", "a", "e", "w"); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, errNilResponse) {
			t.Errorf("%s() error = %v, want errNilResponse", name, err)
		}
	}
}

func TestTodoFormatRecurrence(t *testing.T) {
	i32 := func(v int32) *int32 { return &v }
	tests := []struct {
		pattern *wireRecurrencePattern
		want    string
	}{
		{nil, ""},
		{&wireRecurrencePattern{}, ""},
		{&wireRecurrencePattern{Type: "hourly"}, ""},
		{&wireRecurrencePattern{Type: "daily"}, "Daily"},
		{&wireRecurrencePattern{Type: "daily", Interval: i32(3)}, "Every 3 days"},
		{&wireRecurrencePattern{Type: "weekly", Interval: i32(1), DaysOfWeek: []string{"tuesday", "holiday"}}, "Weekly on Tuesday, Sunday"},
		{&wireRecurrencePattern{Type: "weekly", Interval: i32(0)}, "Every 0 weeks on "},
		{&wireRecurrencePattern{Type: "absoluteMonthly"}, "Monthly on day 1"},
		{&wireRecurrencePattern{Type: "absoluteMonthly", Interval: i32(2), DayOfMonth: i32(15)}, "Every 2 months on day 15"},
		{&wireRecurrencePattern{Type: "relativeMonthly", DaysOfWeek: []string{"friday"}}, "Monthly on Friday"},
		{&wireRecurrencePattern{Type: "relativeMonthly", Interval: i32(2), DaysOfWeek: []string{"friday"}}, "Every 2 months on Friday"},
		{&wireRecurrencePattern{Type: "absoluteYearly", DayOfMonth: i32(4)}, "Yearly on day 4"},
		{&wireRecurrencePattern{Type: "absoluteYearly", Interval: i32(2), DayOfMonth: i32(4)}, "Every 2 years on day 4"},
		{&wireRecurrencePattern{Type: "relativeYearly", DaysOfWeek: []string{"saturday"}}, "Yearly on Saturday"},
		{&wireRecurrencePattern{Type: "relativeYearly", Interval: i32(5), DaysOfWeek: []string{"saturday"}}, "Every 5 years on Saturday"},
	}
	for _, tc := range tests {
		if got := formatWireRecurrence(&wireRecurrence{Pattern: tc.pattern}); got != tc.want {
			t.Errorf("formatWireRecurrence(%+v) = %q, want %q", tc.pattern, got, tc.want)
		}
	}
}

func TestTodoTimeAssumesLocalOffsetWithoutZone(t *testing.T) {
	var got struct {
		At *todoTime `json:"at"`
	}
	if err := json.Unmarshal([]byte(`{"at":"2026-01-02T03:04:05"}`), &got); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if s := todoFormatCreated(got.At); s != "2026-01-02T03:04:05Z" {
		t.Errorf("formatted = %q, want 2026-01-02T03:04:05Z", s)
	}
	if err := json.Unmarshal([]byte(`{"at":"yesterday"}`), &got); err == nil {
		t.Error("decoding an invalid timestamp succeeded, want an error")
	}
}
