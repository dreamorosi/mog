package graphapi

import (
	"time"

	abs "github.com/microsoft/kiota-abstractions-go"
	khttp "github.com/microsoft/kiota-http-go"
	"github.com/microsoftgraph/msgraph-sdk-go/models"
)

// SDK-typed helpers still called from outside the mail area: delta.go uses
// convertMessage and messageIDHeaders, and calendar.go uses
// newBodyResponseContract. The mail methods use the wire-based equivalents in
// mail_wire.go; this file goes once those callers move to plain HTTP.

func (c *Client) messageIDHeaders(
	headers *abs.RequestHeaders,
) *abs.RequestHeaders {
	if !c.immutableIDs {
		return headers
	}
	if headers == nil {
		headers = abs.NewRequestHeaders()
	}
	headers.Add(preferHeader, immutableIDPreference)
	return headers
}

type messageBodyResponseContract struct {
	preference MessageBodyPreference
	inspection *khttp.HeadersInspectionOptions
}

func newMessageBodyResponseContract(preference MessageBodyPreference) (*abs.RequestHeaders, []abs.RequestOption, *messageBodyResponseContract, error) {
	value, err := preference.headerValue()
	if err != nil {
		return nil, nil, nil, err
	}
	if preference == MessageBodyDefault {
		return nil, nil, nil, nil
	}

	headers := abs.NewRequestHeaders()
	headers.Add(preferHeader, value)
	inspection := khttp.NewHeadersInspectionOptions()
	inspection.InspectResponseHeaders = true
	return headers, []abs.RequestOption{inspection}, &messageBodyResponseContract{
		preference: preference,
		inspection: inspection,
	}, nil
}

func newBodyResponseContract(preference BodyPreference) (*abs.RequestHeaders, []abs.RequestOption, *messageBodyResponseContract, error) {
	return newMessageBodyResponseContract(preference)
}

func (c *messageBodyResponseContract) verify() error {
	if c == nil {
		return nil
	}
	return verifyPreferenceApplied(c.inspection.GetResponseHeaders().Get(preferenceAppliedHeader), c.preference)
}

func convertMessage(msg models.Messageable) MailMessage {
	m := MailMessage{
		To:      []string{},
		Cc:      []string{},
		Bcc:     []string{},
		ReplyTo: []string{},
	}
	if msg.GetId() != nil {
		m.ID = *msg.GetId()
	}
	if msg.GetParentFolderId() != nil {
		m.ParentFolderID = *msg.GetParentFolderId()
	}
	if msg.GetChangeKey() != nil {
		m.ChangeKey = *msg.GetChangeKey()
	}
	if msg.GetInternetMessageId() != nil {
		m.InternetMessageID = *msg.GetInternetMessageId()
	}
	if msg.GetCreatedDateTime() != nil {
		m.CreatedAt = msg.GetCreatedDateTime().Format(time.RFC3339)
	}
	if msg.GetLastModifiedDateTime() != nil {
		m.ModifiedAt = msg.GetLastModifiedDateTime().Format(time.RFC3339)
	}
	if msg.GetSubject() != nil {
		m.Subject = *msg.GetSubject()
	}
	if msg.GetFrom() != nil && msg.GetFrom().GetEmailAddress() != nil {
		addr := msg.GetFrom().GetEmailAddress()
		if addr.GetAddress() != nil {
			m.From = *addr.GetAddress()
		}
	}
	m.To = recipientAddresses(msg.GetToRecipients())
	m.Cc = recipientAddresses(msg.GetCcRecipients())
	m.Bcc = recipientAddresses(msg.GetBccRecipients())
	m.ReplyTo = recipientAddresses(msg.GetReplyTo())
	if msg.GetReceivedDateTime() != nil {
		m.ReceivedAt = msg.GetReceivedDateTime().Format("2006-01-02T15:04:05Z")
	}
	if msg.GetIsRead() != nil {
		m.IsRead = *msg.GetIsRead()
	}
	if msg.GetHasAttachments() != nil {
		m.HasAttachments = *msg.GetHasAttachments()
	}
	if msg.GetBodyPreview() != nil {
		m.BodyPreview = *msg.GetBodyPreview()
	}
	if cats := msg.GetCategories(); len(cats) > 0 {
		m.Categories = cats
	}
	if msg.GetConversationId() != nil {
		m.ConversationID = *msg.GetConversationId()
	}
	if flag := msg.GetFlag(); flag != nil && flag.GetFlagStatus() != nil {
		m.Flag = &MailFollowupFlag{Status: flag.GetFlagStatus().String()}
	}
	return m
}

func recipientAddresses(recipients []models.Recipientable) []string {
	result := make([]string, 0, len(recipients))
	for _, recipient := range recipients {
		if recipient.GetEmailAddress() != nil &&
			recipient.GetEmailAddress().GetAddress() != nil {
			result = append(
				result,
				*recipient.GetEmailAddress().GetAddress(),
			)
		}
	}
	return result
}
