package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// ScheduleInfo represents the free/busy schedule for a user
type ScheduleInfo struct {
	Email        string         `json:"email"`
	Availability string         `json:"availability"`
	Items        []ScheduleItem `json:"scheduleItems"`
}

// ScheduleItem represents a single busy block in a user's schedule
type ScheduleItem struct {
	Status  string `json:"status"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Subject string `json:"subject,omitempty" untrusted:"true"`
}

// settingsScheduleRequest is the getSchedule body. Graph's action parameters
// are capitalized, and the SDK sent them that way.
type settingsScheduleRequest struct {
	AvailabilityViewInterval int32                `json:"AvailabilityViewInterval"`
	EndTime                  wireDateTimeTimeZone `json:"EndTime"`
	Schedules                []string             `json:"Schedules,omitempty"`
	StartTime                wireDateTimeTimeZone `json:"StartTime"`
}

type settingsScheduleInformation struct {
	ScheduleID       string `json:"scheduleId"`
	AvailabilityView string `json:"availabilityView"`
	ScheduleItems    []struct {
		Status  string                `json:"status"`
		Start   *wireDateTimeTimeZone `json:"start"`
		End     *wireDateTimeTimeZone `json:"end"`
		Subject string                `json:"subject"`
	} `json:"scheduleItems"`
}

var settingsFreeBusyStatuses = []string{"unknown", "free", "tentative", "busy", "oof", "workingElsewhere"}

// GetSchedule retrieves free/busy availability for the specified email addresses
func (c *Client) GetSchedule(ctx context.Context, emails []string, start, end time.Time) ([]ScheduleInfo, error) {
	for _, email := range emails {
		if err := ValidateEmail(email); err != nil {
			return nil, fmt.Errorf("invalid email: %w", err)
		}
	}

	body := settingsScheduleRequest{
		AvailabilityViewInterval: 30,
		EndTime:                  wireDateTimeTimeZone{DateTime: end.UTC().Format("2006-01-02T15:04:05"), TimeZone: graphTimeZoneUTC},
		Schedules:                emails,
		StartTime:                wireDateTimeTimeZone{DateTime: start.UTC().Format("2006-01-02T15:04:05"), TimeZone: graphTimeZoneUTC},
	}

	var page *collectionPage[settingsScheduleInformation]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: "/me/calendar/getSchedule", body: body}, &page); err != nil {
		return nil, fmt.Errorf("getting schedule: %w", err)
	}
	if page == nil {
		return nil, fmt.Errorf("getting schedule: %w", errNilResponse)
	}

	result := make([]ScheduleInfo, 0, len(page.Value))
	for _, si := range page.Value {
		info := ScheduleInfo{
			Email:        si.ScheduleID,
			Availability: si.AvailabilityView,
		}
		for _, item := range si.ScheduleItems {
			entry := ScheduleItem{
				Status:  settingsKnownValue(item.Status, settingsFreeBusyStatuses...),
				Subject: item.Subject,
			}
			if item.Start != nil {
				entry.Start = normalizeGraphUTC(item.Start.DateTime)
			}
			if item.End != nil {
				entry.End = normalizeGraphUTC(item.End.DateTime)
			}
			info.Items = append(info.Items, entry)
		}
		result = append(result, info)
	}
	return result, nil
}
