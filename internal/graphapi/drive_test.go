package graphapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type driveSeenRequest struct {
	method      string
	host        string
	path        string // as sent on the wire
	query       string
	accept      string
	contentType string
	auth        string
	body        string
}

// driveTestClient records every request the client sends and answers with
// respond, or with body as JSON when respond is nil.
func driveTestClient(t *testing.T, body string, respond func(*http.Request) *http.Response) (*Client, *[]driveSeenRequest) {
	t.Helper()
	var seen []driveSeenRequest
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		var payload []byte
		if req.Body != nil {
			payload, _ = io.ReadAll(req.Body)
		}
		seen = append(seen, driveSeenRequest{
			method:      req.Method,
			host:        req.URL.Host,
			path:        req.URL.EscapedPath(),
			query:       req.URL.RawQuery,
			accept:      req.Header.Get("Accept"),
			contentType: req.Header.Get("Content-Type"),
			auth:        req.Header.Get("Authorization"),
			body:        string(payload),
		})
		if respond != nil {
			return respond(req)
		}
		return graphJSONResponse(req, body)
	})
	return client, &seen
}

func driveOnlyRequest(t *testing.T, seen []driveSeenRequest) *driveSeenRequest {
	t.Helper()
	if len(seen) != 1 {
		t.Fatalf("sent %d requests, want 1: %+v", len(seen), seen)
	}
	return &seen[0]
}

func driveExpectRequest(t *testing.T, got *driveSeenRequest, method, path, query string) {
	t.Helper()
	if got.method != method || got.path != path || got.query != query {
		t.Errorf("request = %s %s?%s, want %s %s?%s", got.method, got.path, got.query, method, path, query)
	}
}

func driveStatusResponse(req *http.Request, status int, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: header, Body: http.NoBody, Request: req}
}

const driveItemsJSON = `{"value":[
	{"id":"folder-1","name":"Docs","size":2048,"webUrl":"https://contoso-my.sharepoint.com/Docs",
	 "folder":{"childCount":3},
	 "createdDateTime":"2026-01-02T03:04:05.123+02:00","lastModifiedDateTime":"2026-02-03T04:05:06Z",
	 "parentReference":{"path":"/drive/root:"},
	 "createdBy":{"user":{"displayName":"Ada"}},"lastModifiedBy":{"user":{"displayName":"Grace"}}},
	{"id":"file-1","name":"notes.txt","size":12,"file":{"mimeType":"text/plain"},
	 "@microsoft.graph.downloadUrl":"https://contoso-my.sharepoint.com/download.aspx?tempauth=abc",
	 "folder":null,"createdBy":{"application":{"displayName":"app"}}}
]}`

var driveItemsWant = []DriveItem{
	{
		ID: "folder-1", Name: "Docs", Size: 2048, ItemType: "folder", ChildCount: 3,
		CreatedAt: "2026-01-02T01:04:05Z", ModifiedAt: "2026-02-03T04:05:06Z",
		WebURL: "https://contoso-my.sharepoint.com/Docs", ParentPath: "/drive/root:",
		CreatedBy: "Ada", ModifiedBy: "Grace",
	},
	{
		ID: "file-1", Name: "notes.txt", Size: 12, ItemType: "file", MimeType: "text/plain",
		DownloadURL: "https://contoso-my.sharepoint.com/download.aspx?tempauth=abc",
	},
}

func TestDriveListDrives(t *testing.T) {
	client, seen := driveTestClient(t, `{"value":[{
		"id":"b!drive","name":"OneDrive","driveType":"business","webUrl":"https://contoso-my.sharepoint.com",
		"quota":{"total":100,"used":40,"remaining":60,"deleted":1,"state":"normal"},
		"owner":{"user":{"displayName":"Ada","email":"ada@contoso.com","id":"u1"}}
	},{"id":"b!other"}]}`, nil)

	drives, err := client.ListDrives(context.Background())
	if err != nil {
		t.Fatalf("ListDrives: %v", err)
	}
	got := driveOnlyRequest(t, *seen)
	driveExpectRequest(t, got, http.MethodGet, "/v1.0/me/drives", "")
	if got.accept != "application/json" {
		t.Errorf("Accept = %q", got.accept)
	}
	want := []DriveInfo{
		{
			ID: "b!drive", Name: "OneDrive", DriveType: "business",
			QuotaTotal: 100, QuotaUsed: 40, QuotaRemaining: 60, QuotaState: "normal",
			OwnerName: "Ada", OwnerEmail: "ada@contoso.com", WebURL: "https://contoso-my.sharepoint.com",
		},
		{ID: "b!other"},
	}
	if !reflect.DeepEqual(drives, want) {
		t.Errorf("drives = %+v\nwant %+v", drives, want)
	}
}

func TestDriveGetDrive(t *testing.T) {
	for _, tc := range []struct {
		name, driveID, path string
	}{
		{"default drive", "", "/v1.0/me/drive"},
		{"specific drive", "b!abc", "/v1.0/drives/b%21abc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := driveTestClient(t, `{"id":"b!abc","name":"OneDrive","driveType":"personal"}`, nil)
			info, err := client.GetDrive(context.Background(), tc.driveID)
			if err != nil {
				t.Fatalf("GetDrive: %v", err)
			}
			driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet, tc.path, "")
			if *info != (DriveInfo{ID: "b!abc", Name: "OneDrive", DriveType: "personal"}) {
				t.Errorf("info = %+v", *info)
			}
		})
	}

	client, seen := driveTestClient(t, `{}`, nil)
	if _, err := client.GetDrive(context.Background(), "bad id"); err == nil {
		t.Fatal("GetDrive accepted an invalid drive ID")
	}
	if len(*seen) != 0 {
		t.Fatalf("invalid drive ID sent %d requests", len(*seen))
	}
}

func TestDriveListChildren(t *testing.T) {
	client, seen := driveTestClient(t, driveItemsJSON, nil)
	items, err := client.ListDriveChildren(context.Background(), "b!d", "", 0)
	if err != nil {
		t.Fatalf("ListDriveChildren: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet,
		"/v1.0/drives/b%21d/items/root/children", "$orderby=name%20asc&$top=25")
	if !reflect.DeepEqual(items, driveItemsWant) {
		t.Errorf("items = %+v\nwant %+v", items, driveItemsWant)
	}

	client, seen = driveTestClient(t, `{"value":[]}`, nil)
	if _, err := client.ListDriveChildren(context.Background(), "b!d", "01AB!12", 5000); err != nil {
		t.Fatalf("ListDriveChildren: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet,
		"/v1.0/drives/b%21d/items/01AB%2112/children", "$orderby=name%20asc&$top=1000")
}

func TestDriveListChildrenByPath(t *testing.T) {
	client, seen := driveTestClient(t, driveItemsJSON, nil)
	items, err := client.ListDriveChildrenByPath(context.Background(), "b!d", "/Docs/Q1: plan & notes/naïve#1/", 10)
	if err != nil {
		t.Fatalf("ListDriveChildrenByPath: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet,
		"/v1.0/drives/b%21d/root:/Docs/Q1:%20plan%20&%20notes/na%C3%AFve%231:/children", "$orderby=name%20asc&$top=10")
	if !reflect.DeepEqual(items, driveItemsWant) {
		t.Errorf("items = %+v\nwant %+v", items, driveItemsWant)
	}

	client, seen = driveTestClient(t, `{"value":[]}`, nil)
	if _, err := client.ListDriveChildrenByPath(context.Background(), "b!d", "/", 0); err != nil {
		t.Fatalf("ListDriveChildrenByPath root: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet,
		"/v1.0/drives/b%21d/items/root/children", "$orderby=name%20asc&$top=25")

	client, seen = driveTestClient(t, `{"value":[]}`, nil)
	for _, bad := range []string{"a/../b", "a//b", "a/\x00", strings.Repeat("a", 401)} {
		if _, err := client.ListDriveChildrenByPath(context.Background(), "b!d", bad, 10); err == nil {
			t.Errorf("ListDriveChildrenByPath(%q) accepted an unsafe path", bad)
		}
	}
	if len(*seen) != 0 {
		t.Fatalf("unsafe paths sent %d requests", len(*seen))
	}
}

func TestDriveGetDriveItem(t *testing.T) {
	client, seen := driveTestClient(t, `{"id":"i1","name":"a.txt","size":5,"file":{},
		"@microsoft.graph.downloadUrl":"https://contoso-my.sharepoint.com/dl?tempauth=t"}`, nil)
	item, err := client.GetDriveItem(context.Background(), "b!d", "01AB!12")
	if err != nil {
		t.Fatalf("GetDriveItem: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet, "/v1.0/drives/b%21d/items/01AB%2112", "")
	want := DriveItem{ID: "i1", Name: "a.txt", Size: 5, ItemType: "file",
		DownloadURL: "https://contoso-my.sharepoint.com/dl?tempauth=t"}
	if *item != want {
		t.Errorf("item = %+v, want %+v", *item, want)
	}

	if _, err := client.GetDriveItem(context.Background(), "b!d", ""); err == nil {
		t.Fatal("GetDriveItem accepted an empty item ID")
	}
	if len(*seen) != 1 {
		t.Fatalf("invalid item ID sent a request")
	}
}

func TestDriveSearch(t *testing.T) {
	client, seen := driveTestClient(t, `{"value":[{"id":"1"},{"id":"2"},{"id":"3"}]}`, nil)
	items, err := client.SearchDrive(context.Background(), "b!d", "Q1 report@contoso.com café", 2)
	if err != nil {
		t.Fatalf("SearchDrive: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet,
		"/v1.0/drives/b%21d/search(q='Q1%20report%40contoso.com%20caf%C3%A9')", "")
	if len(items) != 2 || items[0].ID != "1" || items[1].ID != "2" {
		t.Errorf("items = %+v, want the first two", items)
	}

	for _, bad := range []string{"", "a' or 'b", "x:y", strings.Repeat("a", 1025)} {
		if _, err := client.SearchDrive(context.Background(), "b!d", bad, 2); err == nil {
			t.Errorf("SearchDrive(%q) accepted an invalid query", bad)
		}
	}
	if len(*seen) != 1 {
		t.Fatalf("invalid queries sent %d requests", len(*seen)-1)
	}
}

func TestDriveRecentAndSharedWithMe(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*Client) ([]DriveItem, error)
		path string
	}{
		{"recent", func(c *Client) ([]DriveItem, error) { return c.RecentDriveItems(context.Background(), "b!d") }, "/v1.0/drives/b%21d/recent()"},
		{"shared with me", func(c *Client) ([]DriveItem, error) { return c.SharedWithMeItems(context.Background(), "b!d") }, "/v1.0/drives/b%21d/sharedWithMe()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := driveTestClient(t, driveItemsJSON, nil)
			items, err := tc.call(client)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet, tc.path, "")
			if !reflect.DeepEqual(items, driveItemsWant) {
				t.Errorf("items = %+v\nwant %+v", items, driveItemsWant)
			}
		})
	}
}

func TestDriveDownloadFollowsRedirectWithoutToken(t *testing.T) {
	client, seen := driveTestClient(t, "", func(req *http.Request) *http.Response {
		if req.URL.Host == "graph.microsoft.com" {
			return driveStatusResponse(req, http.StatusFound, http.Header{
				"Location": {"https://contoso-my.sharepoint.com/download.aspx?tempauth=secret"},
			})
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/octet-stream"}},
			Body:       io.NopCloser(strings.NewReader("file bytes")),
			Request:    req,
		}
	})
	content, err := client.DownloadDriveItem(context.Background(), "b!d", "01AB!12")
	if err != nil {
		t.Fatalf("DownloadDriveItem: %v", err)
	}
	if string(content) != "file bytes" {
		t.Errorf("content = %q", content)
	}
	if len(*seen) != 2 {
		t.Fatalf("sent %d requests, want 2", len(*seen))
	}
	first, second := &(*seen)[0], &(*seen)[1]
	driveExpectRequest(t, first, http.MethodGet, "/v1.0/drives/b%21d/items/01AB%2112/content", "")
	if first.accept != "application/octet-stream, application/json" {
		t.Errorf("Accept = %q", first.accept)
	}
	if first.auth != "Bearer test-token" {
		t.Errorf("Graph request Authorization = %q", first.auth)
	}
	if second.host != "contoso-my.sharepoint.com" || second.auth != "" {
		t.Errorf("redirected request to %s carried Authorization %q", second.host, second.auth)
	}
}

func TestDriveUploadSmallFile(t *testing.T) {
	for _, tc := range []struct {
		replace bool
		query   string
	}{
		{false, "@microsoft.graph.conflictBehavior=fail"},
		{true, "@microsoft.graph.conflictBehavior=replace"},
	} {
		client, seen := driveTestClient(t, `{"id":"new","name":"a b.txt","size":3,"file":{"mimeType":"text/plain"}}`, nil)
		item, err := client.UploadSmallFile(context.Background(), "b!d", "/Folder/a b.txt", []byte("abc"), tc.replace)
		if err != nil {
			t.Fatalf("UploadSmallFile: %v", err)
		}
		got := driveOnlyRequest(t, *seen)
		driveExpectRequest(t, got, http.MethodPut, "/v1.0/drives/b%21d/root:/Folder/a%20b.txt:/content", tc.query)
		if got.contentType != "application/octet-stream" || got.body != "abc" {
			t.Errorf("upload Content-Type %q body %q", got.contentType, got.body)
		}
		if item.ID != "new" || item.ItemType != "file" || item.MimeType != "text/plain" {
			t.Errorf("item = %+v", *item)
		}
	}

	client, seen := driveTestClient(t, `{"id":"empty"}`, nil)
	if _, err := client.UploadSmallFile(context.Background(), "b!d", "empty.txt", nil, false); err != nil {
		t.Fatalf("UploadSmallFile empty: %v", err)
	}
	if got := driveOnlyRequest(t, *seen); got.contentType != "application/octet-stream" || got.body != "" {
		t.Errorf("empty upload Content-Type %q body %q", got.contentType, got.body)
	}
}

func TestDriveCreateUploadSession(t *testing.T) {
	client, seen := driveTestClient(t, `{"uploadUrl":"https://contoso-my.sharepoint.com/upload?tempauth=x","expirationDateTime":"2026-12-30T00:00:00Z"}`, nil)
	uploadURL, err := client.CreateUploadSession(context.Background(), "b!d", "/big/file 1.bin", true)
	if err != nil {
		t.Fatalf("CreateUploadSession: %v", err)
	}
	got := driveOnlyRequest(t, *seen)
	driveExpectRequest(t, got, http.MethodPost, "/v1.0/drives/b%21d/root:/big/file%201.bin:/createUploadSession", "")
	if got.contentType != "application/json" || got.body != `{"item":{"@microsoft.graph.conflictBehavior":"replace"}}` {
		t.Errorf("Content-Type %q body %s", got.contentType, got.body)
	}
	if uploadURL != "https://contoso-my.sharepoint.com/upload?tempauth=x" {
		t.Errorf("uploadURL = %q", uploadURL)
	}

	client, seen = driveTestClient(t, `{}`, nil)
	if _, err := client.CreateUploadSession(context.Background(), "b!d", "big.bin", false); err == nil ||
		!strings.Contains(err.Error(), "no upload URL") {
		t.Fatalf("CreateUploadSession without uploadUrl = %v", err)
	}
	if got := driveOnlyRequest(t, *seen); got.body != `{"item":{"@microsoft.graph.conflictBehavior":"fail"}}` {
		t.Errorf("body = %s", got.body)
	}
}

func TestDriveCreateFolder(t *testing.T) {
	client, seen := driveTestClient(t, `{"id":"f1","name":"New \"one\"","folder":{"childCount":0}}`, nil)
	item, err := client.CreateFolder(context.Background(), "b!d", "", `New "one"`)
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	got := driveOnlyRequest(t, *seen)
	driveExpectRequest(t, got, http.MethodPost, "/v1.0/drives/b%21d/items/root/children", "")
	wantBody := `{"@odata.type":"#microsoft.graph.driveItem","@microsoft.graph.conflictBehavior":"fail","name":"New \"one\"","folder":{}}`
	if got.body != wantBody {
		t.Errorf("body = %s\nwant %s", got.body, wantBody)
	}
	if item.ID != "f1" || item.ItemType != "folder" {
		t.Errorf("item = %+v", *item)
	}

	if _, err := client.CreateFolder(context.Background(), "b!d", "p", ""); err == nil {
		t.Fatal("CreateFolder accepted an empty name")
	}
}

func TestDriveCopyAccepted(t *testing.T) {
	for _, tc := range []struct {
		name, newName, body string
	}{
		{"renamed", "copy.txt", `{"name":"copy.txt","parentReference":{"driveId":"b!d","id":"dest!1"}}`},
		{"same name", "", `{"parentReference":{"driveId":"b!d","id":"dest!1"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := driveTestClient(t, "", func(req *http.Request) *http.Response {
				return driveStatusResponse(req, http.StatusAccepted, http.Header{
					"Location": {"https://contoso-my.sharepoint.com/_api/v2.0/monitor/abc"},
				})
			})
			if err := client.CopyDriveItem(context.Background(), "b!d", "item!1", "dest!1", tc.newName); err != nil {
				t.Fatalf("CopyDriveItem: %v", err)
			}
			got := driveOnlyRequest(t, *seen)
			driveExpectRequest(t, got, http.MethodPost, "/v1.0/drives/b%21d/items/item%211/copy", "")
			if got.body != tc.body {
				t.Errorf("body = %s, want %s", got.body, tc.body)
			}
		})
	}
}

func TestDriveMove(t *testing.T) {
	for _, tc := range []struct {
		name, dest, newName, body string
	}{
		{"move and rename", "p1", "n.txt", `{"@odata.type":"#microsoft.graph.driveItem","name":"n.txt","parentReference":{"id":"p1"}}`},
		{"rename only", "", "n.txt", `{"@odata.type":"#microsoft.graph.driveItem","name":"n.txt"}`},
		{"move only", "p1", "", `{"@odata.type":"#microsoft.graph.driveItem","parentReference":{"id":"p1"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := driveTestClient(t, `{"id":"i1","name":"n.txt","parentReference":{"path":"/drive/root:/p1"}}`, nil)
			item, err := client.MoveDriveItem(context.Background(), "b!d", "i1", tc.dest, tc.newName)
			if err != nil {
				t.Fatalf("MoveDriveItem: %v", err)
			}
			got := driveOnlyRequest(t, *seen)
			driveExpectRequest(t, got, http.MethodPatch, "/v1.0/drives/b%21d/items/i1", "")
			if got.body != tc.body || got.contentType != "application/json" {
				t.Errorf("Content-Type %q body %s, want %s", got.contentType, got.body, tc.body)
			}
			if item.ID != "i1" || item.ParentPath != "/drive/root:/p1" {
				t.Errorf("item = %+v", *item)
			}
		})
	}
}

func TestDriveDelete(t *testing.T) {
	client, seen := driveTestClient(t, "", func(req *http.Request) *http.Response {
		return driveStatusResponse(req, http.StatusNoContent, nil)
	})
	if err := client.DeleteDriveItem(context.Background(), "b!d", "i1"); err != nil {
		t.Fatalf("DeleteDriveItem: %v", err)
	}
	got := driveOnlyRequest(t, *seen)
	driveExpectRequest(t, got, http.MethodDelete, "/v1.0/drives/b%21d/items/i1", "")
	if got.body != "" {
		t.Errorf("delete body = %q", got.body)
	}
}

func TestDriveCreateShareLink(t *testing.T) {
	client, seen := driveTestClient(t, `{"id":"perm1","roles":["read"],
		"link":{"type":"view","scope":"organization","webUrl":"https://contoso-my.sharepoint.com/:t:/g/abc"}}`, nil)
	link, err := client.CreateShareLink(context.Background(), "b!d", "i1", "view", "organization")
	if err != nil {
		t.Fatalf("CreateShareLink: %v", err)
	}
	got := driveOnlyRequest(t, *seen)
	driveExpectRequest(t, got, http.MethodPost, "/v1.0/drives/b%21d/items/i1/createLink", "")
	if got.body != `{"scope":"organization","type":"view"}` {
		t.Errorf("body = %s", got.body)
	}
	want := ShareLink{ID: "perm1", LinkType: "view", URL: "https://contoso-my.sharepoint.com/:t:/g/abc", Scope: "organization"}
	if *link != want {
		t.Errorf("link = %+v, want %+v", *link, want)
	}
}

func TestDriveListVersions(t *testing.T) {
	client, seen := driveTestClient(t, `{"value":[
		{"id":"2.0","lastModifiedDateTime":"2026-03-04T05:06:07Z","size":20,"lastModifiedBy":{"user":{"displayName":"Ada"}}},
		{"id":"1.0","size":10}
	]}`, nil)
	versions, err := client.ListDriveItemVersions(context.Background(), "b!d", "i1")
	if err != nil {
		t.Fatalf("ListDriveItemVersions: %v", err)
	}
	driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet, "/v1.0/drives/b%21d/items/i1/versions", "")
	want := []DriveItemVersion{
		{ID: "2.0", ModifiedAt: "2026-03-04T05:06:07Z", Size: 20, ModifiedBy: "Ada"},
		{ID: "1.0", Size: 10},
	}
	if !reflect.DeepEqual(versions, want) {
		t.Errorf("versions = %+v, want %+v", versions, want)
	}
}

func TestDriveResolveItemByPath(t *testing.T) {
	for _, tc := range []struct {
		name, path, wire string
	}{
		{"root", "/", "/v1.0/drives/b%21d/root"},
		{"nested", "/Docs/Q1: plan.docx", "/v1.0/drives/b%21d/root:/Docs/Q1:%20plan.docx:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := driveTestClient(t, `{"id":"r1","name":"x","folder":{"childCount":1}}`, nil)
			item, err := client.ResolveItemByPath(context.Background(), "b!d", tc.path)
			if err != nil {
				t.Fatalf("ResolveItemByPath: %v", err)
			}
			driveExpectRequest(t, driveOnlyRequest(t, *seen), http.MethodGet, tc.wire, "")
			if item.ID != "r1" || item.ItemType != "folder" || item.ChildCount != 1 {
				t.Errorf("item = %+v", *item)
			}
		})
	}
}

// Item-ID routes escape the drive ID like the SDK's URI templates; path-based
// routes keep the url.PathEscape form the raw SDK URLs used.
func TestDriveIDEncodingPerRoute(t *testing.T) {
	const driveID = "b!a+b/c="
	client, seen := driveTestClient(t, `{"id":"x"}`, nil)
	if _, err := client.GetDriveItem(context.Background(), driveID, "i1"); err != nil {
		t.Fatalf("GetDriveItem: %v", err)
	}
	if _, err := client.ResolveItemByPath(context.Background(), driveID, "a+b"); err != nil {
		t.Fatalf("ResolveItemByPath: %v", err)
	}
	if len(*seen) != 2 {
		t.Fatalf("sent %d requests, want 2", len(*seen))
	}
	driveExpectRequest(t, &(*seen)[0], http.MethodGet, "/v1.0/drives/b%21a%2Bb%2Fc%3D/items/i1", "")
	driveExpectRequest(t, &(*seen)[1], http.MethodGet, "/v1.0/drives/b%21a+b%2Fc=/root:/a+b:", "")
}

func TestDriveAccessDeniedSuggestsReauth(t *testing.T) {
	client, _ := driveTestClient(t, "", func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"accessDenied","message":"Access denied"}}`)),
			Request:    req,
		}
	})
	_, err := client.ListDrives(context.Background())
	var gerr *GraphError
	if !errors.As(err, &gerr) || gerr.StatusCode != http.StatusForbidden {
		t.Fatalf("ListDrives error = %v, want a wrapped *GraphError", err)
	}
	if msg := err.Error(); !strings.HasPrefix(msg, "listing drives: accessDenied: Access denied") || !strings.Contains(msg, "mog auth login") {
		t.Errorf("error = %q", msg)
	}
}

func TestDriveRejectsBadTimestamp(t *testing.T) {
	client, _ := driveTestClient(t, `{"id":"i1","createdDateTime":"yesterday"}`, nil)
	if _, err := client.GetDriveItem(context.Background(), "b!d", "i1"); err == nil {
		t.Fatal("GetDriveItem accepted an unparseable createdDateTime")
	}
}

func TestDriveNoWriteGuard(t *testing.T) {
	c := &Client{noWrite: true}
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"UploadSmallFile": func() error { _, err := c.UploadSmallFile(ctx, "d", "p", []byte("x"), false); return err },
		"CreateUploadSession": func() error {
			_, err := c.CreateUploadSession(ctx, "d", "p", false)
			return err
		},
		"CreateFolder":    func() error { _, err := c.CreateFolder(ctx, "d", "", "n"); return err },
		"CopyDriveItem":   func() error { return c.CopyDriveItem(ctx, "d", "i", "p", "") },
		"MoveDriveItem":   func() error { _, err := c.MoveDriveItem(ctx, "d", "i", "p", ""); return err },
		"DeleteDriveItem": func() error { return c.DeleteDriveItem(ctx, "d", "i") },
		"CreateShareLink": func() error { _, err := c.CreateShareLink(ctx, "d", "i", "view", "organization"); return err },
	} {
		if err := call(); !errors.Is(err, ErrNoWrite) {
			t.Errorf("%s under --no-write = %v, want ErrNoWrite", name, err)
		}
	}
}
