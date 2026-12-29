package graphapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// rawAttachmentContent fetches the $value of the attachment at path. For an
// item attachment Graph returns MIME for a message, a vCard for a contact and
// iCalendar for an event. The read stops one byte past maxAttachmentBytes so
// the caller's size check still reports an oversized attachment.
func (c *Client) rawAttachmentContent(ctx context.Context, path string) ([]byte, error) {
	// No Accept header was sent for this request before; */* is the same.
	content, err := c.mailRawValue(ctx, path+"/$value", "*/*", maxAttachmentBytes+1)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("graph returned no content for the attachment")
	}
	return content, nil
}

// mailRawValue GETs a non-JSON resource and reads at most limit bytes of it,
// or all of it when limit is negative.
func (c *Client) mailRawValue(ctx context.Context, path, accept string, limit int64) ([]byte, error) {
	resp, err := c.rest.send(ctx, apiRequest{
		method: http.MethodGet,
		path:   path,
		header: http.Header{"Accept": {accept}},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body io.Reader = resp.Body
	if limit >= 0 {
		body = io.LimitReader(resp.Body, limit)
	}
	content, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("reading Graph response: %w", err)
	}
	return content, nil
}

// itemAttachmentFilename names a downloaded item attachment after the format
// Graph actually returned, which the attachment's contentType does not reliably
// report: Outlook leaves it empty on some forwarded messages.
func itemAttachmentFilename(name string, content []byte) string {
	ext := ".eml"
	head := bytes.TrimLeft(content[:min(len(content), 64)], "\uFEFF \t\r\n")
	switch {
	case bytes.HasPrefix(head, []byte("BEGIN:VCARD")):
		ext = ".vcf"
	case bytes.HasPrefix(head, []byte("BEGIN:VCALENDAR")):
		ext = ".ics"
	}
	// The caller strips directory components and leading dots from the result,
	// so reduce the name to its last component first; otherwise "folder/" or
	// ".eml" would lose the extension to that sanitizing.
	name = strings.TrimRight(name, `/\ `)
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	stem, suffix := name, ext
	if strings.HasSuffix(strings.ToLower(name), ext) {
		stem, suffix = name[:len(name)-len(ext)], name[len(name)-len(ext):]
	}
	if strings.Trim(stem, ". ") == "" {
		stem = "attachment"
	}
	return stem + suffix
}

// GetMessageMIME returns the full message as RFC 5322 MIME, suitable for
// saving as an .eml file, from the target mailbox or from the signed-in user's
// mailbox when target is empty.
func (c *Client) GetMessageMIME(ctx context.Context, target, messageID string) ([]byte, error) {
	if err := validateID(messageID, "message ID"); err != nil {
		return nil, err
	}
	content, err := c.mailRawValue(ctx, userPath(target, "messages", messageID)+"/$value", "application/octet-stream, application/json", -1)
	if err != nil {
		return nil, sharedMailboxReadError("exporting message", target, err)
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("graph returned no MIME content for message %s", messageID)
	}
	return content, nil
}
