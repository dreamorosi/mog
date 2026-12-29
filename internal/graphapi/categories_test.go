package graphapi

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestListCategoriesReadsMasterCategories(t *testing.T) {
	for _, tc := range []struct {
		target, path string
	}{
		{"", "/v1.0/me/outlook/masterCategories"},
		{"shared@example.com", "/v1.0/users/shared%40example.com/outlook/masterCategories"},
	} {
		client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
			return graphJSONResponse(req, `{"value":[
				{"id":"c1","displayName":"Red","color":"preset0"},
				{"id":"c2","displayName":"Plain","color":"none"},
				{"id":"c3","displayName":"New","color":"preset99"},
				{"id":"c4","displayName":"Bare"}
			]}`)
		})
		categories, err := client.ListCategories(context.Background(), tc.target)
		if err != nil {
			t.Fatalf("ListCategories(%q): %v", tc.target, err)
		}
		req := settingsOnlyRequest(t, *seen)
		if req.method != http.MethodGet || req.path != tc.path || req.query != "" {
			t.Errorf("request = %s %s?%s, want GET %s", req.method, req.path, req.query, tc.path)
		}
		want := []Category{
			{ID: "c1", DisplayName: "Red", Color: "preset0"},
			{ID: "c2", DisplayName: "Plain", Color: "none"},
			{ID: "c3", DisplayName: "New"},
			{ID: "c4", DisplayName: "Bare"},
		}
		if !reflect.DeepEqual(categories, want) {
			t.Errorf("categories = %+v, want %+v", categories, want)
		}
	}
}

func TestCreateCategorySendsNameAndColor(t *testing.T) {
	for _, tc := range []struct {
		color, body string
	}{
		{"preset24", `{"displayName":"Green","color":"preset24"}`},
		{"", `{"displayName":"Green"}`},
	} {
		client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
			return graphJSONResponse(req, `{"id":"c9","displayName":"Green","color":"preset24"}`)
		})
		category, err := client.CreateCategory(context.Background(), "", "Green", tc.color)
		if err != nil {
			t.Fatalf("CreateCategory(%q): %v", tc.color, err)
		}
		req := settingsOnlyRequest(t, *seen)
		if req.method != http.MethodPost || req.path != "/v1.0/me/outlook/masterCategories" {
			t.Errorf("request = %s %s", req.method, req.path)
		}
		settingsAssertJSON(t, req.body, tc.body)
		if want := (Category{ID: "c9", DisplayName: "Green", Color: "preset24"}); *category != want {
			t.Errorf("category = %+v, want %+v", *category, want)
		}
	}
}

func TestCreateCategoryRejectsUnknownColorBeforeGraph(t *testing.T) {
	client, seen := settingsTestClient(t, func(req *http.Request) *http.Response {
		return graphJSONResponse(req, `{}`)
	})
	for _, color := range []string{"preset25", "Preset1", "preset01", "red"} {
		_, err := client.CreateCategory(context.Background(), "", "Green", color)
		if err == nil || !strings.Contains(err.Error(), "valid colors are preset0 through preset24, or none") {
			t.Errorf("CreateCategory(%q) error = %v", color, err)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("invalid colors reached Graph: %+v", *seen)
	}
}

func TestDeleteCategoryDeletesByID(t *testing.T) {
	client, seen := settingsTestClient(t, replyDraftNoContentResponse)
	if err := client.DeleteCategory(context.Background(), "shared@example.com", "cat-1"); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
	req := settingsOnlyRequest(t, *seen)
	if req.method != http.MethodDelete || req.path != "/v1.0/users/shared%40example.com/outlook/masterCategories/cat-1" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
}

func TestCategoryErrorsInOwnMailboxCarryGraphMessage(t *testing.T) {
	client, _ := settingsTestClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusNotFound, "ErrorItemNotFound", "Not found.")
	})
	err := client.DeleteCategory(context.Background(), "", "cat-1")
	if err == nil || err.Error() != "deleting category: ErrorItemNotFound: Not found." {
		t.Fatalf("error = %v", err)
	}
}
