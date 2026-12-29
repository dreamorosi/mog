package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
)

// Category is a simplified outlook category for output
type Category struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName" untrusted:"true"`
	Color       string `json:"color"`
}

// settingsCategory is Graph's outlookCategory.
type settingsCategory struct {
	ID          string `json:"id,omitempty"`
	Color       string `json:"color,omitempty"`
	DisplayName string `json:"displayName"`
}

// settingsCategoryColors are the values of Graph's categoryColor enum.
var settingsCategoryColors = func() []string {
	colors := []string{"none"}
	for i := 0; i <= 24; i++ {
		colors = append(colors, "preset"+strconv.Itoa(i))
	}
	return colors
}()

// settingsKnownValue returns value when it is one of known, and "" otherwise,
// as the Graph SDK dropped enum values it did not know.
func settingsKnownValue(value string, known ...string) string {
	if slices.Contains(known, value) {
		return value
	}
	return ""
}

func categoryError(action, target string, err error) error {
	if target != "" {
		return sharedMailboxItemError(action, target, mailboxSettingsGrantHint, err)
	}
	return wrapGraph(err, "%s: %s", action, graphErrorMessage(err))
}

// settingsError wraps a failure from the mailbox settings and inbox rule
// endpoints. The own-mailbox form keeps the note about personal accounts; for
// another mailbox the likelier cause is that Graph does not allow the access.
func settingsError(action, target string, err error) error {
	if target != "" {
		return sharedMailboxItemError(action, target, mailboxSettingsGrantHint, err)
	}
	return enterpriseError(action, err)
}

func settingsCategoriesPath(target string, segments ...string) string {
	return userPath(target, append([]string{"outlook", "masterCategories"}, segments...)...)
}

// ListCategories returns the category list of the target mailbox, or of the
// signed-in user's own mailbox when target is empty.
func (c *Client) ListCategories(ctx context.Context, target string) ([]Category, error) {
	var page *collectionPage[settingsCategory]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: settingsCategoriesPath(target)}, &page); err != nil {
		return nil, categoryError("listing categories", target, err)
	}
	if page == nil {
		return nil, fmt.Errorf("listing categories: %w", errNilResponse)
	}

	categories := make([]Category, 0, len(page.Value))
	for _, cat := range page.Value {
		categories = append(categories, convertCategory(cat))
	}
	return categories, nil
}

func (c *Client) CreateCategory(ctx context.Context, target, name, color string) (*Category, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	cat := settingsCategory{DisplayName: name}

	if color != "" {
		if !slices.Contains(settingsCategoryColors, color) {
			return nil, fmt.Errorf("invalid color %q: valid colors are preset0 through preset24, or none", color)
		}
		cat.Color = color
	}

	var created *settingsCategory
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: settingsCategoriesPath(target), body: cat}, &created); err != nil {
		return nil, categoryError("creating category", target, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating category: %w", errNilResponse)
	}

	result := convertCategory(*created)
	return &result, nil
}

func (c *Client) DeleteCategory(ctx context.Context, target, categoryID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(categoryID, "category ID"); err != nil {
		return err
	}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: settingsCategoriesPath(target, categoryID)}, nil); err != nil {
		return categoryError("deleting category", target, err)
	}
	return nil
}

func convertCategory(cat settingsCategory) Category {
	return Category{
		ID:          cat.ID,
		DisplayName: cat.DisplayName,
		Color:       settingsKnownValue(cat.Color, settingsCategoryColors...),
	}
}
