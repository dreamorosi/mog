package graphapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Graph's JSON for messages, folders and attachments. The read types decode
// what Graph returns; the write types carry only what a request sets, with
// the @odata.type the SDK's models always sent.

const (
	mailMessageODataType             = "#microsoft.graph.message"
	mailFileAttachmentODataType      = "#microsoft.graph.fileAttachment"
	mailReferenceAttachmentODataType = "#microsoft.graph.referenceAttachment"
)

// mailWireTime is a Graph timestamp, parsed as RFC 3339 the way the SDK did:
// a value without a zone is read in the local one.
type mailWireTime time.Time

func (t *mailWireTime) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if len(value) == 19 {
		value += time.Now().Format("-07:00")
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return err
	}
	*t = mailWireTime(parsed)
	return nil
}

// mailWireBody is a message body as read. Content is nil when Graph omits it.
type mailWireBody struct {
	ContentType string  `json:"contentType"`
	Content     *string `json:"content"`
}

type mailWireFlag struct {
	FlagStatus string `json:"flagStatus"`
}

type mailWireMessage struct {
	ID                   string          `json:"id"`
	ParentFolderID       string          `json:"parentFolderId"`
	ChangeKey            string          `json:"changeKey"`
	InternetMessageID    string          `json:"internetMessageId"`
	CreatedDateTime      *mailWireTime   `json:"createdDateTime"`
	LastModifiedDateTime *mailWireTime   `json:"lastModifiedDateTime"`
	ReceivedDateTime     *mailWireTime   `json:"receivedDateTime"`
	SentDateTime         *mailWireTime   `json:"sentDateTime"`
	Subject              string          `json:"subject"`
	From                 *wireRecipient  `json:"from"`
	ToRecipients         []wireRecipient `json:"toRecipients"`
	CcRecipients         []wireRecipient `json:"ccRecipients"`
	BccRecipients        []wireRecipient `json:"bccRecipients"`
	ReplyTo              []wireRecipient `json:"replyTo"`
	IsRead               bool            `json:"isRead"`
	IsDraft              bool            `json:"isDraft"`
	HasAttachments       bool            `json:"hasAttachments"`
	BodyPreview          string          `json:"bodyPreview"`
	Body                 *mailWireBody   `json:"body"`
	Categories           []string        `json:"categories"`
	ConversationID       string          `json:"conversationId"`
	Flag                 *mailWireFlag   `json:"flag"`
}

// mailBodyType returns a body content type the output reports, or "" for a
// value other than Graph's text and html.
func mailBodyType(contentType string) string {
	switch contentType {
	case "text", "html":
		return contentType
	}
	return ""
}

func mailFlagStatus(status string) string {
	switch status {
	case "notFlagged", "complete", "flagged":
		return status
	}
	return ""
}

func mailMessageFromWire(msg *mailWireMessage) MailMessage {
	m := MailMessage{
		ID:                msg.ID,
		ParentFolderID:    msg.ParentFolderID,
		ChangeKey:         msg.ChangeKey,
		InternetMessageID: msg.InternetMessageID,
		Subject:           msg.Subject,
		To:                wireRecipientAddresses(msg.ToRecipients),
		Cc:                wireRecipientAddresses(msg.CcRecipients),
		Bcc:               wireRecipientAddresses(msg.BccRecipients),
		ReplyTo:           wireRecipientAddresses(msg.ReplyTo),
		IsRead:            msg.IsRead,
		HasAttachments:    msg.HasAttachments,
		BodyPreview:       msg.BodyPreview,
		ConversationID:    msg.ConversationID,
	}
	if msg.CreatedDateTime != nil {
		m.CreatedAt = time.Time(*msg.CreatedDateTime).Format(time.RFC3339)
	}
	if msg.LastModifiedDateTime != nil {
		m.ModifiedAt = time.Time(*msg.LastModifiedDateTime).Format(time.RFC3339)
	}
	if msg.From != nil {
		m.From = msg.From.EmailAddress.Address
	}
	if msg.ReceivedDateTime != nil {
		m.ReceivedAt = time.Time(*msg.ReceivedDateTime).Format("2006-01-02T15:04:05Z")
	}
	if len(msg.Categories) > 0 {
		m.Categories = msg.Categories
	}
	if msg.Flag != nil {
		if status := mailFlagStatus(msg.Flag.FlagStatus); status != "" {
			m.Flag = &MailFollowupFlag{Status: status}
		}
	}
	return m
}

// fillBody copies a message's body content and type into m
// (mailMessageFromWire only sets the preview, since list responses don't
// include the full body).
func fillBody(m *MailMessage, msg *mailWireMessage) {
	if msg.Body == nil {
		return
	}
	if msg.Body.Content != nil {
		m.Body = *msg.Body.Content
	}
	m.BodyType = mailBodyType(msg.Body.ContentType)
}

// convertDraft converts a Graph message to a DraftMessage.
func convertDraft(msg *mailWireMessage) DraftMessage {
	d := DraftMessage{
		ID:      msg.ID,
		Subject: msg.Subject,
		To:      wireRecipientAddresses(msg.ToRecipients),
		Cc:      wireRecipientAddresses(msg.CcRecipients),
		Bcc:     wireRecipientAddresses(msg.BccRecipients),
	}
	if msg.Body != nil && msg.Body.Content != nil {
		d.Body = *msg.Body.Content
	}
	if msg.CreatedDateTime != nil {
		d.Created = time.Time(*msg.CreatedDateTime).Format("2006-01-02T15:04:05Z")
	}
	return d
}

type mailWireFolder struct {
	ID               string `json:"id"`
	DisplayName      string `json:"displayName"`
	WellKnownName    any    `json:"wellKnownName"`
	TotalItemCount   int32  `json:"totalItemCount"`
	UnreadItemCount  int32  `json:"unreadItemCount"`
	ChildFolderCount int32  `json:"childFolderCount"`
	ParentFolderID   string `json:"parentFolderId"`
}

func convertMailFolder(value *mailWireFolder) MailFolder {
	folder := MailFolder{
		ID:               value.ID,
		DisplayName:      value.DisplayName,
		TotalCount:       value.TotalItemCount,
		UnreadCount:      value.UnreadItemCount,
		ChildFolderCount: value.ChildFolderCount,
		ParentFolderID:   value.ParentFolderID,
	}
	if name, ok := value.WellKnownName.(string); ok {
		folder.WellKnownName = name
	}
	return folder
}

type mailWireAttachment struct {
	ODataType    string `json:"@odata.type"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	ContentType  string `json:"contentType"`
	Size         int32  `json:"size"`
	IsInline     bool   `json:"isInline"`
	ContentID    string `json:"contentId"`
	ContentBytes []byte `json:"contentBytes"`
}

func (a *mailWireAttachment) isFile() bool {
	return a.ODataType == mailFileAttachmentODataType
}

// attachmentContentID returns the MIME Content-ID that an inline image is
// referenced by from the HTML body (src="cid:..."). Graph defines it only on
// fileAttachment, not on the attachment base type.
func attachmentContentID(a *mailWireAttachment) string {
	if !a.isFile() {
		return ""
	}
	return a.ContentID
}

func mailAttachmentFromWire(a *mailWireAttachment) Attachment {
	return Attachment{
		ID:          a.ID,
		Name:        a.Name,
		ContentType: a.ContentType,
		Size:        a.Size,
		IsInline:    a.IsInline,
		ContentID:   attachmentContentID(a),
	}
}

// mailWireMessageWrite is the part of a message that a create, update or
// action request sets. Recipient lists are pointers so that an empty list,
// which clears it, is sent while an unset one is left out.
type mailWireMessageWrite struct {
	ODataType              string                        `json:"@odata.type"`
	Subject                *string                       `json:"subject,omitempty"`
	Body                   *wireItemBody                 `json:"body,omitempty"`
	ToRecipients           *[]wireRecipient              `json:"toRecipients,omitempty"`
	CcRecipients           *[]wireRecipient              `json:"ccRecipients,omitempty"`
	BccRecipients          *[]wireRecipient              `json:"bccRecipients,omitempty"`
	Attachments            []mailWireFileAttachmentWrite `json:"attachments,omitempty"`
	Importance             string                        `json:"importance,omitempty"`
	IsReadReceiptRequested *bool                         `json:"isReadReceiptRequested,omitempty"`
	IsRead                 *bool                         `json:"isRead,omitempty"`
	Flag                   *mailWireFlag                 `json:"flag,omitempty"`
	Categories             *[]string                     `json:"categories,omitempty"`
}

func newMailWireMessageWrite() *mailWireMessageWrite {
	return &mailWireMessageWrite{ODataType: mailMessageODataType}
}

func mailRecipientList(recipients []wireRecipient) *[]wireRecipient {
	return &recipients
}

func mailBody(content string, isHTML bool) *wireItemBody {
	if isHTML {
		return &wireItemBody{ContentType: "html", Content: content}
	}
	return &wireItemBody{ContentType: "text", Content: content}
}

func htmlMessageBody(content string) *mailWireMessageWrite {
	message := newMailWireMessageWrite()
	message.Body = mailBody(content, true)
	return message
}

type mailWireFileAttachmentWrite struct {
	ODataType    string  `json:"@odata.type"`
	Name         string  `json:"name"`
	ContentType  string  `json:"contentType"`
	ContentBytes *[]byte `json:"contentBytes,omitempty"`
	IsInline     *bool   `json:"isInline,omitempty"`
	ContentID    string  `json:"contentId,omitempty"`
}

func newMailFileAttachment(name, contentType string, content []byte) mailWireFileAttachmentWrite {
	attachment := mailWireFileAttachmentWrite{
		ODataType:   mailFileAttachmentODataType,
		Name:        name,
		ContentType: contentType,
	}
	if content != nil {
		attachment.ContentBytes = &content
	}
	return attachment
}

// mailWireActionBody is the body of reply, replyAll, forward and their
// create* draft forms. Graph's action parameters are PascalCase.
type mailWireActionBody struct {
	Comment      *string               `json:"Comment,omitempty"`
	Message      *mailWireMessageWrite `json:"Message,omitempty"`
	ToRecipients *[]wireRecipient      `json:"ToRecipients,omitempty"`
}

type mailWireSendMailBody struct {
	Message         *mailWireMessageWrite `json:"Message"`
	SaveToSentItems bool                  `json:"SaveToSentItems"`
}

// mailEmptyJSONBody is what the SDK sent for an action posted without
// parameters: no content, declared as JSON.
func mailEmptyJSONBody(req apiRequest) apiRequest {
	req.rawBody = []byte{}
	req.contentType = "application/json"
	return req
}

// mailDoWithHeaders is c.rest.do that also returns the response headers,
// which a body-preference request must check. An empty body leaves out
// untouched.
func (c *Client) mailDoWithHeaders(ctx context.Context, req apiRequest, out any) (http.Header, error) {
	return c.mailDoLimited(ctx, req, out, maxResponseBody)
}

// mailDoLimited decodes a JSON response of up to limit bytes, for a response
// such as an attachment's contentBytes that may exceed maxResponseBody.
func (c *Client) mailDoLimited(ctx context.Context, req apiRequest, out any, limit int) (http.Header, error) {
	resp, err := c.rest.send(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("reading Graph response: %w", err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("graph response exceeds %d bytes", limit)
	}
	if resp.StatusCode != http.StatusNoContent && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("decoding Graph response: %w", err)
		}
	}
	return resp.Header, nil
}
