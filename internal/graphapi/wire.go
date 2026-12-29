package graphapi

// Wire types shared across resources. They mirror Graph's JSON, so unset
// fields read as zero values.

// Graph's itemBody contentType values.
const (
	wireBodyText = "text"
	wireBodyHTML = "html"
)

// Recurrence pattern types that mog creates; the recurrence names users pass
// for them are the same words.
const (
	recurrenceDaily  = "daily"
	recurrenceWeekly = "weekly"
)

type wireEmailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty"`
}

type wireRecipient struct {
	EmailAddress wireEmailAddress `json:"emailAddress"`
}

type wireItemBody struct {
	ContentType string `json:"contentType,omitempty"`
	Content     string `json:"content"`
}

type wireDateTimeTimeZone struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

// newWireRecipients validates each address and returns the recipients Graph
// expects, in order.
func newWireRecipients(emails []string) ([]wireRecipient, error) {
	recipients := make([]wireRecipient, 0, len(emails))
	for _, email := range emails {
		if err := ValidateEmail(email); err != nil {
			return nil, err
		}
		recipients = append(recipients, wireRecipient{EmailAddress: wireEmailAddress{Address: email}})
	}
	return recipients, nil
}

// wireRecipientAddresses returns the non-empty addresses of recipients.
func wireRecipientAddresses(recipients []wireRecipient) []string {
	result := make([]string, 0, len(recipients))
	for _, r := range recipients {
		if r.EmailAddress.Address != "" {
			result = append(result, r.EmailAddress.Address)
		}
	}
	return result
}
