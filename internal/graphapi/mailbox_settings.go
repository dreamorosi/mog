package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
)

// AutoReplySettings is a simplified auto-reply configuration for output
type AutoReplySettings struct {
	Status           string `json:"status"`
	InternalMessage  string `json:"internalMessage" untrusted:"true"`
	ExternalMessage  string `json:"externalMessage" untrusted:"true"`
	StartTime        string `json:"startTime,omitempty"`
	EndTime          string `json:"endTime,omitempty"`
	ExternalAudience string `json:"externalAudience"`
}

// settingsMailbox is the part of Graph's mailboxSettings that mog reads and
// writes.
type settingsMailbox struct {
	AutomaticRepliesSetting *settingsAutoReply `json:"automaticRepliesSetting,omitempty"`
}

type settingsAutoReply struct {
	ExternalAudience       string                `json:"externalAudience,omitempty"`
	ExternalReplyMessage   string                `json:"externalReplyMessage,omitempty"`
	InternalReplyMessage   string                `json:"internalReplyMessage,omitempty"`
	ScheduledEndDateTime   *wireDateTimeTimeZone `json:"scheduledEndDateTime,omitempty"`
	ScheduledStartDateTime *wireDateTimeTimeZone `json:"scheduledStartDateTime,omitempty"`
	Status                 string                `json:"status,omitempty"`
}

var (
	settingsAutoReplyStatuses = []string{"disabled", "alwaysEnabled", "scheduled"}
	settingsExternalAudiences = []string{"none", "contactsOnly", "all"}
)

// GetAutoReply retrieves the current auto-reply (out-of-office) settings
func (c *Client) GetAutoReply(ctx context.Context, target string) (*AutoReplySettings, error) {
	query := url.Values{}
	query.Set("$select", "automaticRepliesSetting")
	var resp *settingsMailbox
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "mailboxSettings"), query: query}, &resp); err != nil {
		return nil, settingsError("getting mailbox settings", target, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("getting mailbox settings: %w", errNilResponse)
	}

	ars := resp.AutomaticRepliesSetting
	if ars == nil {
		return &AutoReplySettings{Status: "disabled", ExternalAudience: "none"}, nil
	}

	result := &AutoReplySettings{
		Status:           settingsKnownValue(ars.Status, settingsAutoReplyStatuses...),
		InternalMessage:  ars.InternalReplyMessage,
		ExternalMessage:  ars.ExternalReplyMessage,
		ExternalAudience: settingsKnownValue(ars.ExternalAudience, settingsExternalAudiences...),
	}
	if ars.ScheduledStartDateTime != nil {
		result.StartTime = normalizeGraphUTC(ars.ScheduledStartDateTime.DateTime)
	}
	if ars.ScheduledEndDateTime != nil {
		result.EndTime = normalizeGraphUTC(ars.ScheduledEndDateTime.DateTime)
	}

	return result, nil
}

// SetAutoReply updates the auto-reply (out-of-office) settings
func (c *Client) SetAutoReply(ctx context.Context, target, status, internalMsg, externalMsg, startTime, endTime, audience string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	// Enabled automatic replies answer senders; turning them off sends nothing.
	if status != "disabled" {
		if err := c.ensureMaySend(); err != nil {
			return err
		}
	}
	if !slices.Contains(settingsAutoReplyStatuses, status) {
		return fmt.Errorf("invalid status %q: must be disabled, alwaysEnabled, or scheduled", status)
	}
	if audience != "" && !slices.Contains(settingsExternalAudiences, audience) {
		return fmt.Errorf("invalid audience %q: must be none, contactsOnly, or all", audience)
	}
	autoReply := &settingsAutoReply{
		Status:               status,
		InternalReplyMessage: internalMsg,
		ExternalReplyMessage: externalMsg,
		ExternalAudience:     audience,
	}
	if startTime != "" {
		autoReply.ScheduledStartDateTime = &wireDateTimeTimeZone{DateTime: startTime, TimeZone: graphTimeZoneUTC}
	}
	if endTime != "" {
		autoReply.ScheduledEndDateTime = &wireDateTimeTimeZone{DateTime: endTime, TimeZone: graphTimeZoneUTC}
	}

	body := settingsMailbox{AutomaticRepliesSetting: autoReply}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPatch, path: userPath(target, "mailboxSettings"), body: body}, nil); err != nil {
		return settingsError("updating auto-reply settings", target, err)
	}
	return nil
}
