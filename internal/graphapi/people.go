package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// safePeopleQuery matches alphanumeric, Unicode letters, spaces, @, dots, hyphens, underscores.
// SECURITY: this whitelist prevents KQL injection in people/directory search queries.
var safePeopleQuery = regexp.MustCompile(`^[\p{L}\p{N} @._-]+$`)

// Person is a simplified person for output
type Person struct {
	DisplayName string `json:"displayName" untrusted:"true"`
	Email       string `json:"email" untrusted:"true"`
	JobTitle    string `json:"jobTitle,omitempty" untrusted:"true"`
	Department  string `json:"department,omitempty" untrusted:"true"`
	Company     string `json:"companyName,omitempty" untrusted:"true"`
}

type settingsPerson struct {
	DisplayName          string `json:"displayName"`
	JobTitle             string `json:"jobTitle"`
	Department           string `json:"department"`
	CompanyName          string `json:"companyName"`
	ScoredEmailAddresses []struct {
		Address string `json:"address"`
	} `json:"scoredEmailAddresses"`
}

type settingsDirectoryUser struct {
	DisplayName string `json:"displayName"`
	Mail        string `json:"mail"`
	JobTitle    string `json:"jobTitle"`
	Department  string `json:"department"`
	CompanyName string `json:"companyName"`
}

func (c *Client) SearchPeople(ctx context.Context, query string, top int32) ([]Person, error) {
	top = clampTop(top)

	if !safePeopleQuery.MatchString(query) {
		return nil, fmt.Errorf("search query contains invalid characters (only letters, numbers, spaces, @, ., _, - allowed)")
	}

	params := url.Values{}
	params.Set("$top", strconv.Itoa(int(top)))
	params.Set("$search", query)

	var page *collectionPage[settingsPerson]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: "/me/people", query: params}, &page); err != nil {
		return nil, enterpriseError("searching people", err)
	}
	if page == nil {
		return nil, fmt.Errorf("searching people: %w", errNilResponse)
	}

	people := make([]Person, 0, len(page.Value))
	for _, p := range page.Value {
		person := Person{
			DisplayName: p.DisplayName,
			JobTitle:    p.JobTitle,
			Department:  p.Department,
			Company:     p.CompanyName,
		}
		// Get primary email from scored email addresses
		if addrs := p.ScoredEmailAddresses; len(addrs) > 0 {
			person.Email = addrs[0].Address
		}
		people = append(people, person)
	}

	// Fall back to directory search if People API returned no results
	if len(people) == 0 {
		dirPeople, dirErr := c.SearchDirectory(ctx, query, top)
		if dirErr == nil && len(dirPeople) > 0 {
			return dirPeople, nil
		}
	}

	return people, nil
}

// SearchDirectory searches the organization directory via /users with $search
func (c *Client) SearchDirectory(ctx context.Context, query string, top int32) ([]Person, error) {
	top = clampTop(top)

	if !safePeopleQuery.MatchString(query) {
		return nil, fmt.Errorf("search query contains invalid characters (only letters, numbers, spaces, @, ., _, - allowed)")
	}

	params := url.Values{}
	params.Set("$top", strconv.Itoa(int(top)))
	params.Set("$search", fmt.Sprintf("\"displayName:%s\" OR \"mail:%s\"", query, query))
	params.Set("$select", strings.Join([]string{"displayName", "mail", "jobTitle", "department", "companyName"}, ","))
	header := http.Header{}
	header.Set("ConsistencyLevel", "eventual")

	var page *collectionPage[settingsDirectoryUser]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: "/users", query: params, header: header}, &page); err != nil {
		return nil, fmt.Errorf("searching directory: %s", graphErrorMessage(err))
	}
	if page == nil {
		return nil, fmt.Errorf("searching directory: %w", errNilResponse)
	}

	people := make([]Person, 0, len(page.Value))
	for _, u := range page.Value {
		people = append(people, Person{
			DisplayName: u.DisplayName,
			Email:       u.Mail,
			JobTitle:    u.JobTitle,
			Department:  u.Department,
			Company:     u.CompanyName,
		})
	}
	return people, nil
}
