package graphapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

const (
	importanceLow    = "low"
	importanceNormal = "normal"
	importanceHigh   = "high"
)

// MailRule is a simplified message rule for output
type MailRule struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName" untrusted:"true"`
	Sequence    int32  `json:"sequence"`
	IsEnabled   bool   `json:"isEnabled"`
	Conditions  string `json:"conditions" untrusted:"true"`
	Actions     string `json:"actions" untrusted:"true"`
}

// settingsRule is Graph's messageRule as mog reads and creates it.
type settingsRule struct {
	ID          string                 `json:"id,omitempty"`
	Actions     settingsRuleActions    `json:"actions"`
	Conditions  settingsRulePredicates `json:"conditions"`
	DisplayName string                 `json:"displayName"`
	IsEnabled   bool                   `json:"isEnabled"`
	Sequence    int32                  `json:"sequence"`
}

type settingsRulePredicates struct {
	FromAddresses   []wireRecipient `json:"fromAddresses,omitempty"`
	HasAttachments  bool            `json:"hasAttachments,omitempty"`
	SubjectContains []string        `json:"subjectContains,omitempty"`
}

type settingsRuleActions struct {
	Delete              bool            `json:"delete,omitempty"`
	ForwardTo           []wireRecipient `json:"forwardTo,omitempty"`
	MarkAsRead          bool            `json:"markAsRead,omitempty"`
	MarkImportance      string          `json:"markImportance,omitempty"`
	MoveToFolder        string          `json:"moveToFolder,omitempty"`
	StopProcessingRules bool            `json:"stopProcessingRules,omitempty"`
}

func settingsRulesPath(target string, segments ...string) string {
	return userPath(target, append([]string{"mailFolders", "inbox", "messageRules"}, segments...)...)
}

func (c *Client) ListMailRules(ctx context.Context, target string) ([]MailRule, error) {
	var page *collectionPage[settingsRule]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: settingsRulesPath(target)}, &page); err != nil {
		return nil, settingsError("listing mail rules", target, err)
	}
	if page == nil {
		return nil, fmt.Errorf("listing mail rules: %w", errNilResponse)
	}

	rules := make([]MailRule, 0, len(page.Value))
	for i := range page.Value {
		rules = append(rules, convertMailRule(&page.Value[i]))
	}
	return rules, nil
}

func (c *Client) CreateMailRule(ctx context.Context, target, name, from, subjectContains string, hasAttachment bool, moveFolder string, markRead, deleteMsg bool, forwardTo, importance string) (*MailRule, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	// A forwarding rule sends every matching message on.
	if forwardTo != "" {
		if err := c.ensureMaySend(); err != nil {
			return nil, err
		}
	}
	rule := settingsRule{DisplayName: name, IsEnabled: true, Sequence: 1}

	// Conditions
	hasConditions := false

	if from != "" {
		if err := ValidateEmail(from); err != nil {
			return nil, fmt.Errorf("invalid --from: %w", err)
		}
		rule.Conditions.FromAddresses = []wireRecipient{{EmailAddress: wireEmailAddress{Address: from}}}
		hasConditions = true
	}
	if subjectContains != "" {
		rule.Conditions.SubjectContains = []string{subjectContains}
		hasConditions = true
	}
	if hasAttachment {
		rule.Conditions.HasAttachments = true
		hasConditions = true
	}

	if !hasConditions {
		return nil, fmt.Errorf("at least one condition is required")
	}

	// Actions
	if moveFolder != "" {
		if err := validateID(moveFolder, "move folder"); err != nil {
			return nil, err
		}
		rule.Actions.MoveToFolder = moveFolder
	}
	rule.Actions.MarkAsRead = markRead
	rule.Actions.Delete = deleteMsg
	if forwardTo != "" {
		if err := ValidateEmail(forwardTo); err != nil {
			return nil, fmt.Errorf("invalid --forward-to: %w", err)
		}
		rule.Actions.ForwardTo = []wireRecipient{{EmailAddress: wireEmailAddress{Address: forwardTo}}}
	}
	if importance != "" {
		switch importance {
		case importanceLow, importanceNormal, importanceHigh:
			rule.Actions.MarkImportance = importance
		default:
			return nil, fmt.Errorf("invalid importance: %q", importance)
		}
	}

	var created *settingsRule
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: settingsRulesPath(target), body: rule}, &created); err != nil {
		return nil, settingsError("creating mail rule", target, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating mail rule: %w", errNilResponse)
	}

	result := convertMailRule(created)
	return &result, nil
}

func (c *Client) DeleteMailRule(ctx context.Context, target, ruleID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(ruleID, "rule ID"); err != nil {
		return err
	}
	if err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: settingsRulesPath(target, ruleID)}, nil); err != nil {
		return settingsError("deleting mail rule", target, err)
	}
	return nil
}

func convertMailRule(r *settingsRule) MailRule {
	rule := MailRule{
		ID:          r.ID,
		DisplayName: r.DisplayName,
		Sequence:    r.Sequence,
		IsEnabled:   r.IsEnabled,
	}

	// Summarize conditions
	var conds []string
	if emails := wireRecipientAddresses(r.Conditions.FromAddresses); len(emails) > 0 {
		conds = append(conds, "from:"+strings.Join(emails, ","))
	}
	if sc := r.Conditions.SubjectContains; len(sc) > 0 {
		conds = append(conds, "subject:"+strings.Join(sc, ","))
	}
	if r.Conditions.HasAttachments {
		conds = append(conds, "has-attachment")
	}
	rule.Conditions = strings.Join(conds, "; ")

	// Summarize actions
	var acts []string
	a := r.Actions
	if a.MoveToFolder != "" {
		acts = append(acts, "move:"+a.MoveToFolder)
	}
	if a.Delete {
		acts = append(acts, "delete")
	}
	if a.MarkAsRead {
		acts = append(acts, "mark-read")
	}
	if imp := settingsKnownValue(a.MarkImportance, importanceLow, importanceNormal, importanceHigh); imp != "" {
		acts = append(acts, "importance:"+imp)
	}
	if emails := wireRecipientAddresses(a.ForwardTo); len(emails) > 0 {
		acts = append(acts, "forward:"+strings.Join(emails, ","))
	}
	if a.StopProcessingRules {
		acts = append(acts, "stop-processing")
	}
	rule.Actions = strings.Join(acts, "; ")

	return rule
}
