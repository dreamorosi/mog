package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// AttachToDraft adds a file attachment to an existing draft in the target
// mailbox, or in the signed-in user's own mailbox when target is empty. The
// Files must be under 3 MB; larger uploads need an upload session.
func (c *Client) AttachToDraft(ctx context.Context, target, draftID, name, contentType string, content []byte) (*Attachment, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(draftID, "draft ID"); err != nil {
		return nil, err
	}

	if len(content) >= MaxInlineAttachmentBytes {
		return nil, fmt.Errorf("attachment must be under 3 MB")
	}
	if err := c.requireDraft(ctx, target, draftID); err != nil {
		return nil, err
	}

	created, err := c.postDraftAttachment(ctx, target, draftID, newMailFileAttachment(name, contentType, content))
	if err != nil {
		if target != "" {
			return nil, sharedMailboxDraftError("attaching file to draft", target, err)
		}
		return nil, fmt.Errorf("attaching file to draft: %w", err)
	}

	if created == nil || created.ID == "" {
		return nil, fmt.Errorf("attaching file to draft: Graph returned no attachment ID")
	}
	return &Attachment{
		ID:          created.ID,
		Name:        created.Name,
		ContentType: created.ContentType,
		Size:        created.Size,
	}, nil
}

// DraftRecipients carries the recipient lists an UpdateDraft call replaces. A
// nil slice leaves that list untouched; an empty slice clears it.
type DraftRecipients struct {
	To  []string `json:"to" untrusted:"true"`
	CC  []string `json:"cc" untrusted:"true"`
	BCC []string `json:"bcc" untrusted:"true"`
}

// DraftContent carries the subject and body an UpdateDraft call replaces. A
// nil pointer leaves that field untouched. Body replaces the whole body, so on
// a reply or forward draft it also replaces the quoted original that Outlook
// generated; the caller must supply that history again if it is wanted.
type DraftContent struct {
	Subject *string
	Body    *string
	IsHTML  bool
}

func (content DraftContent) empty() bool {
	return content.Subject == nil && content.Body == nil
}

// UpdateDraft replaces the recipient lists, subject or body of an existing
// draft in the target mailbox, or in the signed-in user's own mailbox when
// target is empty. Only what is supplied changes.
func (c *Client) UpdateDraft(ctx context.Context, target, draftID string, recipients DraftRecipients, content DraftContent) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(draftID, "draft ID"); err != nil {
		return err
	}

	if recipients.To == nil && recipients.CC == nil && recipients.BCC == nil && content.empty() {
		return fmt.Errorf("nothing to update: no recipient lists, subject or body supplied")
	}
	if content.IsHTML && content.Body == nil {
		return fmt.Errorf("an HTML body type needs a body to apply to")
	}
	patch := newMailWireMessageWrite()
	if recipients.To != nil {
		r, err := newWireRecipients(recipients.To)
		if err != nil {
			return fmt.Errorf("invalid to recipient: %w", err)
		}
		patch.ToRecipients = mailRecipientList(r)
	}
	if recipients.CC != nil {
		r, err := newWireRecipients(recipients.CC)
		if err != nil {
			return fmt.Errorf("invalid cc recipient: %w", err)
		}
		patch.CcRecipients = mailRecipientList(r)
	}
	if recipients.BCC != nil {
		r, err := newWireRecipients(recipients.BCC)
		if err != nil {
			return fmt.Errorf("invalid bcc recipient: %w", err)
		}
		patch.BccRecipients = mailRecipientList(r)
	}

	if content.Subject != nil {
		subject := *content.Subject
		patch.Subject = &subject
	}
	if content.Body != nil {
		patch.Body = mailBody(*content.Body, content.IsHTML)
	}

	if err := c.requireDraft(ctx, target, draftID); err != nil {
		return err
	}
	if err := c.patchMessage(ctx, target, draftID, patch); err != nil {
		if target != "" {
			return sharedMailboxDraftError("updating draft", target, err)
		}
		return fmt.Errorf("updating draft: %w", err)
	}
	return nil
}

// requireDraft avoids modifying a received or already-sent message. Graph also
// rejects recipient updates if the message is sent after this read.
func (c *Client) requireDraft(ctx context.Context, target, draftID string) error {
	var message *mailWireMessage
	err := c.rest.do(ctx, apiRequest{
		method: http.MethodGet,
		path:   userPath(target, "messages", draftID),
		query:  url.Values{"$select": {"isDraft"}},
	}, &message)
	if err != nil {
		return sharedMailboxReadError("checking draft", target, err)
	}
	if message == nil || !message.IsDraft {
		return fmt.Errorf("message %s is not a draft: pass the ID of a draft, as listed by mail drafts list, not the ID of a received or sent message", draftID)
	}
	return nil
}
