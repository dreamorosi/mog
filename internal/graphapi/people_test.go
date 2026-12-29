package graphapi

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestSearchPeopleQueriesRelevantPeople(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[
			{"displayName":"Alice","jobTitle":"Engineer","department":"R&D","companyName":"Contoso",
			 "scoredEmailAddresses":[{"address":"alice@example.com","relevanceScore":10},{"address":"a@example.com"}]},
			{"displayName":"Room","scoredEmailAddresses":[]}
		]}`)
	})
	people, err := client.SearchPeople(context.Background(), "alice smith", 0)
	if err != nil {
		t.Fatalf("SearchPeople: %v", err)
	}
	req := settingsOnlyRequest(t, *seen)
	if req.method != http.MethodGet || req.path != "/v1.0/me/people" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
	query, _ := url.ParseQuery(req.query)
	assertExactQuery(t, query, url.Values{"$search": {"alice smith"}, "$top": {"25"}})
	want := []Person{
		{DisplayName: "Alice", Email: "alice@example.com", JobTitle: "Engineer", Department: "R&D", Company: "Contoso"},
		{DisplayName: "Room"},
	}
	if !reflect.DeepEqual(people, want) {
		t.Errorf("people = %+v, want %+v", people, want)
	}
}

func TestSearchPeopleFallsBackToTheDirectory(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		if req.URL.Path == "/v1.0/users" {
			return graphJSONResponse(req, `{"value":[{"displayName":"Alice","mail":"alice@example.com","jobTitle":"Engineer","department":"R&D","companyName":"Contoso"}]}`)
		}
		return graphJSONResponse(req, `{"value":[]}`)
	})
	people, err := client.SearchPeople(context.Background(), "alice", 5)
	if err != nil {
		t.Fatalf("SearchPeople: %v", err)
	}
	if len(*seen) != 2 {
		t.Fatalf("saw %d requests, want 2", len(*seen))
	}
	if first := (*seen)[0]; first.path != "/v1.0/me/people" || first.header.Get("ConsistencyLevel") != "" {
		t.Errorf("first request = %s with ConsistencyLevel %q", first.path, first.header.Get("ConsistencyLevel"))
	}
	dir := (*seen)[1]
	if dir.method != http.MethodGet || dir.path != "/v1.0/users" {
		t.Errorf("directory request = %s %s", dir.method, dir.path)
	}
	if got := dir.header.Get("ConsistencyLevel"); got != "eventual" {
		t.Errorf("ConsistencyLevel = %q, want eventual", got)
	}
	if !strings.Contains(dir.query, "$select=displayName,mail,jobTitle,department,companyName") {
		t.Errorf("directory query %q lacks the $select list", dir.query)
	}
	query, _ := url.ParseQuery(dir.query)
	assertExactQuery(t, query, url.Values{
		"$search": {`"displayName:alice" OR "mail:alice"`},
		"$top":    {"5"},
		"$select": {"displayName,mail,jobTitle,department,companyName"},
	})
	want := []Person{{DisplayName: "Alice", Email: "alice@example.com", JobTitle: "Engineer", Department: "R&D", Company: "Contoso"}}
	if !reflect.DeepEqual(people, want) {
		t.Errorf("people = %+v, want %+v", people, want)
	}
}

// A directory search that fails or finds nobody leaves the empty People result.
func TestSearchPeopleIgnoresAFailedFallback(t *testing.T) {
	for _, dirResponse := range []func(*http.Request) *http.Response{
		func(req *http.Request) *http.Response {
			return replyDraftErrorResponse(req, http.StatusForbidden, "Authorization_RequestDenied", "Insufficient privileges.")
		},
		func(req *http.Request) *http.Response { return graphJSONResponse(req, `{"value":[]}`) },
	} {
		client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
			if req.URL.Path == "/v1.0/users" {
				return dirResponse(req)
			}
			return graphJSONResponse(req, `{"value":[]}`)
		})
		people, err := client.SearchPeople(context.Background(), "alice", 5)
		if err != nil || people == nil || len(people) != 0 {
			t.Fatalf("SearchPeople = %+v, %v; want empty, nil", people, err)
		}
		if len(*seen) != 2 {
			t.Errorf("saw %d requests, want 2", len(*seen))
		}
	}
}

func TestSearchDirectoryErrorCarriesGraphMessage(t *testing.T) {
	client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusForbidden, "Authorization_RequestDenied", "Insufficient privileges.")
	})
	_, err := client.SearchDirectory(context.Background(), "alice", 5)
	if err == nil || err.Error() != "searching directory: Authorization_RequestDenied: Insufficient privileges." {
		t.Fatalf("error = %v", err)
	}
}

func TestSearchPeopleErrorNotesPersonalAccounts(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusForbidden, "ErrorAccessDenied", "Access is denied.")
	})
	_, err := client.SearchPeople(context.Background(), "alice", 5)
	if err == nil || !strings.Contains(err.Error(), "searching people: ErrorAccessDenied") || !strings.Contains(err.Error(), "work/school") {
		t.Fatalf("error = %v", err)
	}
	if len(*seen) != 1 {
		t.Errorf("a failed People search fell back to the directory: %+v", *seen)
	}
}

func TestSearchPeopleRejectsUnsafeQueriesBeforeGraph(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{"value":[]}`)
	})
	for _, query := range []string{`alice" OR "x`, "a:b", ""} {
		if _, err := client.SearchPeople(context.Background(), query, 5); err == nil {
			t.Errorf("SearchPeople(%q) accepted", query)
		}
		if _, err := client.SearchDirectory(context.Background(), query, 5); err == nil {
			t.Errorf("SearchDirectory(%q) accepted", query)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("unsafe queries reached Graph: %+v", *seen)
	}
}
