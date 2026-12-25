package domain

import "time"

// Mail to the knowledge base address that makes a draft is capped in a sliding hour, per member and
// per workspace (kb_email.max_per_sender_per_hour, kb_email.max_per_workspace_per_hour).
const (
	DefaultKBEmailPerSender    = 20
	DefaultKBEmailPerWorkspace = 100
	MaxKBEmailCap              = 10000
	// KBEmailDropsShown is how many rows of dropped mail the email settings list, from KBEmailDropsSince.
	KBEmailDropsShown = 20
	KBEmailDropsSince = 7 * 24 * time.Hour

	KBEmailSenderHourlyCap    = "sender_hourly_cap"
	KBEmailWorkspaceHourlyCap = "workspace_hourly_cap"
)

// KBEmailCaps are the hourly caps in force; a cap of 0 or less is its default.
type KBEmailCaps struct {
	PerSender, PerWorkspace int
}

// OrDefaults is the caps with each unset one at its default.
func (c KBEmailCaps) OrDefaults() KBEmailCaps {
	if c.PerSender <= 0 {
		c.PerSender = DefaultKBEmailPerSender
	}
	if c.PerWorkspace <= 0 {
		c.PerWorkspace = DefaultKBEmailPerWorkspace
	}
	return c
}

// Over is the reason mail is dropped when the sender made sender drafts and the workspace workspace
// drafts in the last hour, and the cap of that reason; "" when one more fits. The sender's cap is
// checked first, as it says more.
func (c KBEmailCaps) Over(sender, workspace int) (string, int) {
	c = c.OrDefaults()
	switch {
	case sender >= c.PerSender:
		return KBEmailSenderHourlyCap, c.PerSender
	case workspace >= c.PerWorkspace:
		return KBEmailWorkspaceHourlyCap, c.PerWorkspace
	}
	return "", 0
}

// KBEmailCapError refuses a draft of mail over an hourly cap; Reason is KBEmailSenderHourlyCap or
// KBEmailWorkspaceHourlyCap.
type KBEmailCapError struct {
	Reason string
}

func (e *KBEmailCapError) Error() string {
	return "mail to the knowledge base address over the hourly cap: " + e.Reason
}

// KBEmailDrop is mail to the knowledge base address dropped over a cap: one row per reason, sender
// and hour (UTC).
type KBEmailDrop struct {
	Reason string `json:"reason"`
	// Sender is nil once the member's account is gone.
	Sender *KBEmailDropSender `json:"sender"`
	// Limit is the cap of Reason when the last of these mails was dropped.
	Limit   int       `json:"limit"`
	Count   int       `json:"count"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}

// KBEmailDropSender names the member whose mail was dropped.
type KBEmailDropSender struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
