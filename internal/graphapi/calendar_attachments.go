package graphapi

import (
	"context"
	"fmt"
	"net/http"
)

// MaxCalendarAttachmentBytes is Graph's exclusive upper bound for the simple
// event-attachment endpoint. Larger files require an upload session.
const MaxCalendarAttachmentBytes = 3 << 20

// calendarAttachmentResponseLimit bounds an attachment response. Exchange caps
// an item at 150 MB, which base64 grows by a third, plus room for metadata.
const calendarAttachmentResponseLimit = (150<<20)/3*4 + 1<<20

const calendarFileAttachmentODataType = "#microsoft.graph.fileAttachment"

// CalendarAttachment is the stable output shape for an event attachment.
type CalendarAttachment struct {
	ID          string `json:"id"`
	Name        string `json:"name" untrusted:"true"`
	ContentType string `json:"contentType"`
	Size        int32  `json:"size"`
}

type calendarWireAttachment struct {
	ODataType    string `json:"@odata.type"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	ContentType  string `json:"contentType"`
	Size         int32  `json:"size"`
	ContentBytes []byte `json:"contentBytes"`
}

// ListCalendarAttachments lists attachments on an event in the target mailbox, or
// in the signed-in user's own mailbox when target is empty.
func (c *Client) ListCalendarAttachments(ctx context.Context, target, eventID string) ([]CalendarAttachment, error) {
	if err := validateID(eventID, "event ID"); err != nil {
		return nil, err
	}
	var page *collectionPage[calendarWireAttachment]
	req := apiRequest{method: http.MethodGet, path: userPath(target, "events", eventID, "attachments")}
	if _, err := c.rest.doLimited(ctx, req, calendarAttachmentResponseLimit, &page); err != nil {
		return nil, mailboxError("listing event attachments", target, calendarGrantHint, err)
	}
	if page == nil {
		return []CalendarAttachment{}, nil
	}

	attachments := make([]CalendarAttachment, 0, len(page.Value))
	for i := range page.Value {
		attachments = append(attachments, calendarAttachmentFromWire(&page.Value[i]))
	}
	return attachments, nil
}

// UploadCalendarAttachment adds a small file attachment to an event. Graph's
// simple endpoint accepts files strictly smaller than 3 MB; upload sessions
// are intentionally left for a separate large-file implementation.
func (c *Client) UploadCalendarAttachment(ctx context.Context, target, eventID, name, contentType string, content []byte) (*CalendarAttachment, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(eventID, "event ID"); err != nil {
		return nil, err
	}
	if len(content) >= MaxCalendarAttachmentBytes {
		return nil, fmt.Errorf("attachment %q is %d bytes; event attachments must be under 3 MB", name, len(content))
	}

	// A nil content leaves contentBytes out; an empty file sends "".
	body := struct {
		ODataType    string  `json:"@odata.type"`
		Name         string  `json:"name"`
		ContentType  string  `json:"contentType"`
		ContentBytes *[]byte `json:"contentBytes,omitempty"`
	}{ODataType: calendarFileAttachmentODataType, Name: name, ContentType: contentType}
	if content != nil {
		body.ContentBytes = &content
	}

	var created *calendarWireAttachment
	req := apiRequest{method: http.MethodPost, path: userPath(target, "events", eventID, "attachments"), body: body}
	if err := c.rest.do(ctx, req, &created); err != nil {
		return nil, mailboxError("uploading event attachment", target, calendarGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("uploading event attachment: Graph returned no attachment")
	}
	result := calendarAttachmentFromWire(created)
	return &result, nil
}

// DownloadCalendarAttachment downloads a file attachment from an event.
func (c *Client) DownloadCalendarAttachment(ctx context.Context, target, eventID, attachmentID string) (*CalendarAttachment, []byte, error) {
	if err := validateID(eventID, "event ID"); err != nil {
		return nil, nil, err
	}
	if err := validateID(attachmentID, "attachment ID"); err != nil {
		return nil, nil, err
	}

	var attachment *calendarWireAttachment
	req := apiRequest{method: http.MethodGet, path: userPath(target, "events", eventID, "attachments", attachmentID)}
	if _, err := c.rest.doLimited(ctx, req, calendarAttachmentResponseLimit, &attachment); err != nil {
		return nil, nil, mailboxError("downloading event attachment", target, calendarGrantHint, err)
	}
	if attachment == nil {
		return nil, nil, fmt.Errorf("downloading event attachment: Graph returned no attachment")
	}
	if attachment.ODataType != calendarFileAttachmentODataType {
		return nil, nil, fmt.Errorf("attachment %q is not a file attachment", attachment.Name)
	}
	content := attachment.ContentBytes
	if len(content) > maxAttachmentBytes {
		return nil, nil, fmt.Errorf("attachment %q is %d bytes, exceeds %d byte limit", attachment.Name, len(content), maxAttachmentBytes)
	}
	result := calendarAttachmentFromWire(attachment)
	return &result, content, nil
}

// DeleteCalendarAttachment deletes an attachment from an event.
func (c *Client) DeleteCalendarAttachment(ctx context.Context, target, eventID, attachmentID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(eventID, "event ID"); err != nil {
		return err
	}
	if err := validateID(attachmentID, "attachment ID"); err != nil {
		return err
	}
	req := apiRequest{method: http.MethodDelete, path: userPath(target, "events", eventID, "attachments", attachmentID)}
	if err := c.rest.do(ctx, req, nil); err != nil {
		return mailboxError("deleting event attachment", target, calendarGrantHint, err)
	}
	return nil
}

func calendarAttachmentFromWire(a *calendarWireAttachment) CalendarAttachment {
	return CalendarAttachment{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size}
}
