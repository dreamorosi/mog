package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DraftMessage is a simplified draft message for output
type DraftMessage struct {
	ID      string   `json:"id"`
	Subject string   `json:"subject" untrusted:"true"`
	To      []string `json:"to" untrusted:"true"`
	Cc      []string `json:"cc" untrusted:"true"`
	Bcc     []string `json:"bcc" untrusted:"true"`
	Body    string   `json:"body,omitempty" untrusted:"true"`
	Created string   `json:"createdDateTime"`
}

// ListDrafts lists messages in the Drafts folder of the target mailbox, or of
// the signed-in user's own mailbox when target is empty.
func (c *Client) ListDrafts(ctx context.Context, target string, top int32) ([]DraftMessage, error) {
	top = clampTop(top)

	selectFields := []string{"id", "subject", "toRecipients", "ccRecipients", "bccRecipients", "body", "createdDateTime"}
	query := url.Values{}
	query.Set("$top", strconv.FormatInt(int64(top), 10))
	query.Set("$select", strings.Join(selectFields, ","))
	var resp *collectionPage[mailWireMessage]
	err := c.rest.do(ctx, apiRequest{
		method: http.MethodGet,
		path:   userPath(target, "mailFolders", "drafts", "messages"),
		query:  query,
	}, &resp)
	if err != nil {
		return nil, fmt.Errorf("listing drafts: %w", err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing drafts: %w", errNilResponse)
	}

	drafts := make([]DraftMessage, 0, len(resp.Value))
	for i := range resp.Value {
		drafts = append(drafts, convertDraft(&resp.Value[i]))
	}
	return drafts, nil
}

// CreateDraft leaves a draft in the target mailbox, or in the signed-in user's
// own mailbox when target is empty.
//
// Drafting into a shared mailbox is the lower-privilege alternative to sending
// as one: it needs the Mail.ReadWrite.Shared scope and Full Access on the
// mailbox, but *not* Send As or Send on Behalf Of. The draft lands in that
// mailbox's Drafts folder for a person who does hold those rights to review and
// send, which keeps a human at the point where the message actually leaves.
func (c *Client) CreateDraft(ctx context.Context, target, subject, body string, to, cc, bcc []string, isHTML bool, inlineAttachments ...InlineAttachmentInput) (*DraftMessage, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateInlineAttachments(body, isHTML, inlineAttachments); err != nil {
		return nil, err
	}
	msg := newMailWireMessageWrite()
	msg.Subject = &subject
	msg.Body = mailBody(body, isHTML)

	toR, err := newWireRecipients(to)
	if err != nil {
		return nil, fmt.Errorf("invalid to recipient: %w", err)
	}
	msg.ToRecipients = mailRecipientList(toR)

	if len(cc) > 0 {
		ccR, err := newWireRecipients(cc)
		if err != nil {
			return nil, fmt.Errorf("invalid cc recipient: %w", err)
		}
		msg.CcRecipients = mailRecipientList(ccR)
	}
	if len(bcc) > 0 {
		bccR, err := newWireRecipients(bcc)
		if err != nil {
			return nil, fmt.Errorf("invalid bcc recipient: %w", err)
		}
		msg.BccRecipients = mailRecipientList(bccR)
	}

	var result *mailWireMessage
	err = c.rest.do(ctx, apiRequest{method: http.MethodPost, path: userPath(target, "messages"), body: msg}, &result)
	if err != nil {
		if target != "" {
			return nil, sharedMailboxDraftError("creating draft", target, err)
		}
		return nil, fmt.Errorf("creating draft: %w", err)
	}
	if result == nil {
		return nil, fmt.Errorf("creating draft: Graph returned no draft")
	}
	if len(inlineAttachments) > 0 {
		draftID := result.ID
		if draftID == "" {
			return nil, fmt.Errorf("creating draft: Graph returned a draft without an ID")
		}
		for _, attachment := range inlineAttachments {
			_, err := c.postDraftAttachment(ctx, target, draftID, newInlineFileAttachment(attachment))
			if err != nil {
				action := fmt.Sprintf("adding inline attachment %q to draft", attachment.ContentID)
				if target != "" {
					err = sharedMailboxDraftError(action, target, err)
				} else {
					err = fmt.Errorf("%s: %w", action, err)
				}
				return nil, c.cleanupFailedDraft(ctx, target, draftID, "draft", err)
			}
		}
	}

	draft := convertDraft(result)
	return &draft, nil
}

// postDraftAttachment adds attachment to a draft and returns the attachment
// Graph created, or nil when the response has no body.
func (c *Client) postDraftAttachment(ctx context.Context, target, draftID string, attachment *mailWireFileAttachmentWrite) (*mailWireAttachment, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	var created *mailWireAttachment
	err := c.rest.do(ctx, apiRequest{
		method: http.MethodPost,
		path:   userPath(target, "messages", draftID, "attachments"),
		body:   attachment,
	}, &created)
	return created, err
}

// SendDraft sends an existing draft from the target mailbox, or from the
// signed-in user's own mailbox when target is empty. Sending a draft that lives
// in someone else's mailbox still needs Send As or Send on Behalf Of — creating
// the draft does not confer the right to send it.
//
// The ID is checked to be a draft first. Graph refuses a send of a received
// message with "The specified object was not found in the store", and from a
// shared mailbox that arrived beneath the grant advice below, which sent the
// caller looking at permissions rather than at the ID they had passed.
func (c *Client) SendDraft(ctx context.Context, target, draftID string) error {
	if err := c.ensureMaySend(); err != nil {
		return err
	}
	if err := validateID(draftID, "draft ID"); err != nil {
		return err
	}
	if err := c.requireDraft(ctx, target, draftID); err != nil {
		return err
	}
	err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: userPath(target, "messages", draftID, "send")}, nil)
	if err != nil {
		if target != "" {
			return fmt.Errorf("sending draft from %s: %w\n\nSending a draft that lives in another mailbox needs the Mail.Send.Shared scope (sign in again with --scope Mail.Send.Shared), Send As or Send on Behalf Of on that mailbox in Exchange, and Full Access on it. The Full Access that allowed the draft to be created there is necessary but not sufficient: it confers no right to send", target, err)
		}
		return fmt.Errorf("sending draft: %w", err)
	}
	return nil
}

// DeleteDraft deletes a draft from the target mailbox, or from the signed-in
// user's own mailbox when target is empty.
func (c *Client) DeleteDraft(ctx context.Context, target, draftID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(draftID, "draft ID"); err != nil {
		return err
	}
	if err := c.requireDraft(ctx, target, draftID); err != nil {
		return err
	}
	err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: userPath(target, "messages", draftID)}, nil)
	if err != nil {
		return fmt.Errorf("deleting draft: %w", err)
	}
	return nil
}
