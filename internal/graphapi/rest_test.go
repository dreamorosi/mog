package graphapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRESTAuthorizationOnlyForGraph(t *testing.T) {
	var seen []string
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		seen = append(seen, req.URL.Host+" "+req.Header.Get("Authorization"))
		return graphJSONResponse(req, `{}`)
	}))
	ctx := context.Background()
	for _, path := range []string{
		"/me",
		"https://graph.microsoft.com/v1.0/me/messages?$skiptoken=x",
		"https://example.sharepoint.com/download",
	} {
		if err := rest.do(ctx, apiRequest{method: http.MethodGet, path: path}, nil); err != nil {
			t.Fatalf("do(%q): %v", path, err)
		}
	}
	want := []string{
		"graph.microsoft.com Bearer test-token",
		"graph.microsoft.com Bearer test-token",
		"example.sharepoint.com ",
	}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Fatalf("authorization = %q, want %q", seen, want)
	}
}

func TestRESTRetriesThrottledRequests(t *testing.T) {
	calls := 0
	var delays []time.Duration
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		calls++
		body, _ := io.ReadAll(req.Body)
		if string(body) != `{"a":"<b>"}` {
			t.Errorf("attempt %d body = %q", calls, body)
		}
		if calls < 3 {
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Header:     http.Header{"Retry-After": {"7"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"TooManyRequests"}}`)),
				Request:    req,
			}
		}
		return graphJSONResponse(req, `{"id":"x"}`)
	}))
	rest.sleep = func(_ context.Context, d time.Duration) error {
		delays = append(delays, d)
		return nil
	}

	var out struct{ ID string }
	err := rest.do(context.Background(), apiRequest{method: http.MethodPost, path: "/me/x", body: map[string]string{"a": "<b>"}}, &out)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	if out.ID != "x" || calls != 3 {
		t.Fatalf("id = %q after %d calls", out.ID, calls)
	}
	if len(delays) != 2 || delays[0] != 7*time.Second || delays[1] != 7*time.Second {
		t.Fatalf("delays = %v", delays)
	}
}

func TestRESTGivesUpAfterMaxRetries(t *testing.T) {
	calls := 0
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		calls++
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"ServiceUnavailable","message":"try later"}}`)),
			Request:    req,
		}
	}))
	err := rest.do(context.Background(), apiRequest{method: http.MethodGet, path: "/me"}, nil)
	var gerr *GraphError
	if !errors.As(err, &gerr) || gerr.StatusCode != 503 || gerr.Code != "ServiceUnavailable" {
		t.Fatalf("err = %#v", err)
	}
	if calls != maxRetries+1 {
		t.Fatalf("calls = %d, want %d", calls, maxRetries+1)
	}
}

func TestRetryDelay(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		header  string
		attempt int
		want    time.Duration
	}{
		{"", 0, 3 * time.Second},
		{"", 2, 12 * time.Second},
		{"5", 0, 5 * time.Second},
		{"9999", 0, maxRetryDelay},
		{now.Add(20 * time.Second).Format(http.TimeFormat), 0, 20 * time.Second},
		{now.Add(-time.Minute).Format(http.TimeFormat), 0, 0},
		{"soon", 1, 6 * time.Second},
	}
	for _, tc := range cases {
		if got := retryDelay(tc.header, tc.attempt, now); got != tc.want {
			t.Errorf("retryDelay(%q, %d) = %v, want %v", tc.header, tc.attempt, got, tc.want)
		}
	}
}

func TestRESTGraphErrorMetadata(t *testing.T) {
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(
				`{"error":{"code":"ErrorAccessDenied","message":"Access is denied.","details":[{"code":"Inner","message":"more"}]}}`)),
			Request: req,
		}
	}))
	err := rest.do(context.Background(), apiRequest{method: http.MethodGet, path: "/me"}, nil)
	if code, status := ErrorMetadata(err); code != "ErrorAccessDenied" || status != 403 {
		t.Fatalf("metadata = %q %d", code, status)
	}
	if msg := graphErrorMessage(err); msg != "ErrorAccessDenied: Access is denied. (Inner: more)" {
		t.Fatalf("message = %q", msg)
	}
	if err.Error() != "Access is denied." {
		t.Fatalf("Error() = %q", err.Error())
	}
}

func TestRESTNonJSONErrorKeepsStatus(t *testing.T) {
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Header:     http.Header{"Content-Type": {"text/html"}},
			Body:       io.NopCloser(strings.NewReader(`<html>nope</html>`)),
			Request:    req,
		}
	}))
	err := rest.do(context.Background(), apiRequest{method: http.MethodGet, path: "/me"}, nil)
	if code, status := ErrorMetadata(err); code != "GraphError" || status != 404 {
		t.Fatalf("metadata = %q %d", code, status)
	}
}

func TestRESTQueryEncoding(t *testing.T) {
	var raw string
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		raw = req.URL.RawQuery
		return graphJSONResponse(req, `{}`)
	}))
	q := url.Values{}
	q.Set("$select", "id,subject")
	q.Set("$filter", "isRead eq false")
	q.Set("$top", "5")
	if err := rest.do(context.Background(), apiRequest{method: http.MethodGet, path: "/me/messages", query: q}, nil); err != nil {
		t.Fatal(err)
	}
	if want := "$filter=isRead%20eq%20false&$select=id,subject&$top=5"; raw != want {
		t.Fatalf("query = %q, want %q", raw, want)
	}
}

func TestUserPath(t *testing.T) {
	if got := userPath("", "messages", "AAMk+/x="); got != "/me/messages/AAMk%2B%2Fx%3D" {
		t.Errorf("own = %q", got)
	}
	if got := userPath("shared@example.com", "mailFolders", "inbox"); got != "/users/shared%40example.com/mailFolders/inbox" {
		t.Errorf("delegated = %q", got)
	}
}

func TestRESTRejectsRelativePathWithoutSlash(t *testing.T) {
	rest := testRESTClient(roundTripFunc(func(req *http.Request) *http.Response {
		t.Fatal("request sent")
		return nil
	}))
	if err := rest.do(context.Background(), apiRequest{method: http.MethodGet, path: "me"}, nil); err == nil {
		t.Fatal("expected error")
	}
}
