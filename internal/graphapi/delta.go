package graphapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxPageSizeHeader expresses a delta page-size preference. The /delta
// endpoints reject the $top query option (page size can't be guaranteed across
// change tracking), so the size is requested via the Prefer header instead.
func maxPageSizeHeader(top int32) http.Header {
	if top <= 0 {
		return nil
	}
	return http.Header{preferHeader: {fmt.Sprintf("odata.maxpagesize=%d", top)}}
}

// Delta sync wraps Microsoft Graph's /delta endpoints for mail, calendar, and
// contacts. Each call returns the changes since a prior opaque token plus a new
// token to use next time — stateless and agent-driven, with no server state
// (an opaque cursor model). One call returns one page: when Complete is
// false a nextLink token is returned (more changes available right now); when
// Complete is true the token is a deltaLink (caught up — store it for the next
// sync). An item with Removed=true is a deletion (only its ID is populated).

// DeltaPage is the continuation cursor returned by a delta call.
type DeltaPage struct {
	Token    string `json:"deltaToken,omitempty"` // opaque cursor; pass back to fetch the next page/changes
	Complete bool   `json:"complete"`             // true when caught up (token is a deltaLink); false = more pages now
}

// MailDelta is a changed message; Removed marks a deletion.
type MailDelta struct {
	MailMessage
	Removed bool `json:"removed,omitempty"`
}

// CalendarDelta is a changed event; Removed marks a deletion.
type CalendarDelta struct {
	CalendarEvent
	Removed bool `json:"removed,omitempty"`
}

// ContactDelta is a changed contact; Removed marks a deletion.
type ContactDelta struct {
	Contact
	Removed bool `json:"removed,omitempty"`
}

// graphAPIHosts are the Microsoft Graph endpoints continuations may target. A
// continuation is a full Graph URL replayed with the authenticated adapter, so
// it must be validated before use to avoid bearer-token exfiltration.
var graphAPIHosts = map[string]bool{
	"graph.microsoft.com":             true,
	"graph.microsoft.us":              true, // US Government L4
	"dod-graph.microsoft.us":          true, // US Government L5 (DOD)
	"microsoftgraph.chinacloudapi.cn": true, // 21Vianet (China)
}

// deltaWireItem is one entry of a delta page: the resource, and whether Graph
// marked it "@removed" (a deletion, with only the ID populated).
type deltaWireItem[T any] struct {
	item    T
	removed bool
}

func (d *deltaWireItem[T]) UnmarshalJSON(data []byte) error {
	var marker struct {
		Removed json.RawMessage `json:"@removed"`
	}
	if err := json.Unmarshal(data, &marker); err != nil {
		return err
	}
	d.removed = marker.Removed != nil
	return json.Unmarshal(data, &d.item)
}

// getDelta fetches one delta page. An empty token starts a sync at initial
// (the SDK called the function as "delta()") with query; otherwise token,
// already validated against its scope, is requested as is.
func getDelta[T any](ctx context.Context, c *Client, initial string, query url.Values, token string, header http.Header, action string) ([]deltaWireItem[T], DeltaPage, error) {
	req := apiRequest{method: http.MethodGet, path: initial + "()", query: query, header: header}
	if token != "" {
		req = apiRequest{method: http.MethodGet, path: token, header: header}
	}
	var page *collectionPage[deltaWireItem[T]]
	if err := c.rest.do(ctx, req, &page); err != nil {
		return nil, DeltaPage{}, err
	}
	if page == nil {
		return nil, DeltaPage{}, fmt.Errorf("%s: %w", action, errNilResponse)
	}
	return page.Value, deltaPageFrom(page.DeltaLink, page.NextLink), nil
}

// deltaPageFrom picks the continuation token: a deltaLink means caught up, a
// nextLink means more pages remain now.
func deltaPageFrom(deltaLink, nextLink string) DeltaPage {
	if deltaLink != "" {
		return DeltaPage{Token: deltaLink, Complete: true}
	}
	if nextLink != "" {
		return DeltaPage{Token: nextLink, Complete: false}
	}
	return DeltaPage{Complete: true}
}

// mailDeltaSelect is the field set requested on the first delta call. Graph bakes
// the $select into the continuation tokens, so it applies to the whole sync. It
// includes the sender, received time and read state so callers can act on new
// mail without a second per-message fetch.
var mailDeltaSelect = []string{
	"id", "subject", "changeKey", "internetMessageId", "createdDateTime", "lastModifiedDateTime",
	"from", "receivedDateTime", "isRead",
}

// DeltaMessages returns message changes in a mail folder (default "inbox")
// since token. Pass an empty token to start a fresh sync.
func (c *Client) DeltaMessages(ctx context.Context, target, folderID, token string, top int32) ([]MailDelta, DeltaPage, error) {
	if folderID == "" {
		folderID = "inbox"
	}
	if token != "" {
		if err := validateGraphContinuation(token, mailMessagesDeltaScope(target, folderID)); err != nil {
			return nil, DeltaPage{}, err
		}
	}
	query := url.Values{"$select": {strings.Join(mailDeltaSelect, ",")}}
	page, cursor, err := getDelta[mailWireMessage](ctx, c, userPath(target, "mailFolders", folderID, "messages", "delta"),
		query, token, c.immutableIDHeader(maxPageSizeHeader(top)), "delta messages")
	if err != nil {
		return nil, DeltaPage{}, err
	}
	items := make([]MailDelta, 0, len(page))
	for i := range page {
		items = append(items, MailDelta{MailMessage: mailMessageFromWire(&page[i].item), Removed: page[i].removed})
	}
	return items, cursor, nil
}

// DeltaCalendarView returns event changes in [start, end] since token. The
// window is required for the initial sync; on resume the token already encodes
// it, so start/end are ignored. Pass an empty token to start a fresh sync.
func (c *Client) DeltaCalendarView(ctx context.Context, target, token string, start, end time.Time, top int32) ([]CalendarDelta, DeltaPage, error) {
	if token != "" {
		if err := validateGraphContinuation(token, calendarViewDeltaScope(target)); err != nil {
			return nil, DeltaPage{}, err
		}
	}
	// Graph calendar-view delta does not support $select.
	query := url.Values{
		"startDateTime": {start.UTC().Format(time.RFC3339)},
		"endDateTime":   {end.UTC().Format(time.RFC3339)},
	}
	page, cursor, err := getDelta[calendarWireEvent](ctx, c, userPath(target, "calendarView", "delta"),
		query, token, maxPageSizeHeader(top), "delta calendar view")
	if err != nil {
		return nil, DeltaPage{}, err
	}
	items := make([]CalendarDelta, 0, len(page))
	for i := range page {
		items = append(items, CalendarDelta{CalendarEvent: calendarEventFromWire(&page[i].item), Removed: page[i].removed})
	}
	return items, cursor, nil
}

// DeltaContacts returns contact changes since token. Pass an empty token to
// start a fresh sync.
func (c *Client) DeltaContacts(ctx context.Context, target, token string, top int32) ([]ContactDelta, DeltaPage, error) {
	if token != "" {
		if err := validateGraphContinuation(token, contactsDeltaScope(target)); err != nil {
			return nil, DeltaPage{}, err
		}
	}
	query := url.Values{"$select": {strings.Join(contactSelectFields, ",")}}
	page, cursor, err := getDelta[contactWire](ctx, c, userPath(target, "contacts", "delta"),
		query, token, maxPageSizeHeader(top), "delta contacts")
	if err != nil {
		return nil, DeltaPage{}, err
	}
	items := make([]ContactDelta, 0, len(page))
	for i := range page {
		items = append(items, ContactDelta{Contact: contactFromWire(&page[i].item), Removed: page[i].removed})
	}
	return items, cursor, nil
}
