package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// UserProfile is a simplified user profile for output
type UserProfile struct {
	DisplayName string `json:"displayName" untrusted:"true"`
	Email       string `json:"mail"`
	UPN         string `json:"userPrincipalName"`
	JobTitle    string `json:"jobTitle,omitempty" untrusted:"true"`
	Department  string `json:"department,omitempty" untrusted:"true"`
	Office      string `json:"officeLocation,omitempty" untrusted:"true"`
	Phone       string `json:"businessPhones,omitempty"`
}

// GetProfile retrieves the current user's profile information
func (c *Client) GetProfile(ctx context.Context) (*UserProfile, error) {
	query := url.Values{}
	query.Set("$select", strings.Join([]string{
		"displayName",
		"mail",
		"userPrincipalName",
		"jobTitle",
		"department",
		"officeLocation",
		"businessPhones",
	}, ","))

	var resp struct {
		DisplayName       string   `json:"displayName"`
		Mail              string   `json:"mail"`
		UserPrincipalName string   `json:"userPrincipalName"`
		JobTitle          string   `json:"jobTitle"`
		Department        string   `json:"department"`
		OfficeLocation    string   `json:"officeLocation"`
		BusinessPhones    []string `json:"businessPhones"`
	}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: "/me", query: query}, &resp); err != nil {
		return nil, fmt.Errorf("getting user profile: %w", err)
	}

	return &UserProfile{
		DisplayName: resp.DisplayName,
		Email:       resp.Mail,
		UPN:         resp.UserPrincipalName,
		JobTitle:    resp.JobTitle,
		Department:  resp.Department,
		Office:      resp.OfficeLocation,
		Phone:       strings.Join(resp.BusinessPhones, ", "),
	}, nil
}
