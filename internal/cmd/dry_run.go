package cmd

import "github.com/dreamorosi/mog/internal/graphapi"

// dryRunReceipt is what a create command prints under --dry-run --json: the
// item it would have created, so a script can check a planned change before
// making it. Nothing is sent to Graph.
type dryRunReceipt struct {
	DryRun  bool   `json:"dryRun"`
	Action  string `json:"action"`
	Mailbox string `json:"mailbox,omitempty"`
	Item    any    `json:"item"`
}

// printDryRunJSON prints the dry-run receipt for action in target's mailbox,
// or the signed-in user's when target is empty.
func (r *RunContext) printDryRunJSON(action, target string, item any) error {
	return r.Printer().PrintJSON(dryRunReceipt{DryRun: true, Action: action, Mailbox: target, Item: item}, 1, "")
}

// dryRunInlineImage describes an inline image a draft would carry.
type dryRunInlineImage struct {
	ContentID string `json:"contentId"`
	Name      string `json:"name"`
	Size      int    `json:"size"`
}

func dryRunInlineImages(attachments []graphapi.InlineAttachmentInput) []dryRunInlineImage {
	images := make([]dryRunInlineImage, 0, len(attachments))
	for _, a := range attachments {
		images = append(images, dryRunInlineImage{ContentID: a.ContentID, Name: a.Name, Size: len(a.Content)})
	}
	return images
}
