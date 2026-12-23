package lifecycle

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The copy of the sequence (#242, the maintainer's comment of 2026-10-28) is kept word for word; the
// changes are listed in docs/internals/lifecycle-emails.md (E6 says the renewal month, never a bill).

const (
	docsForwarding = "https://colliedesk.com/docs/email-channel"
	docsExport     = "https://colliedesk.com/docs/export"
)

var toolLabels = map[string]string{"freshdesk": "Freshdesk", "helpscout": "Help Scout", "zendesk": "Zendesk"}

// link is an address with the sequence's tracking: utm_source=lifecycle and utm_content=<key>.
func link(base, key string) string {
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
	}
	fragment := ""
	if at := strings.Index(base, "#"); at >= 0 {
		base, fragment = base[:at], base[at:]
	}
	return base + separator + "utm_source=lifecycle&utm_content=" + url.QueryEscape(key) + fragment
}

func firstName(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func greeting(f *facts) string {
	if name := firstName(f.recipient.name); name != "" {
		return "Hi " + name + ","
	}
	return "Hi,"
}

func (f *facts) tool() string {
	if f.answers.CurrentTool != nil {
		if label, ok := toolLabels[*f.answers.CurrentTool]; ok {
			return label
		}
	}
	return ""
}

// text is key's subject and body for the workspace, or false when the email cannot be written (a value it
// needs is missing).
func (s *Service) text(ctx context.Context, key string, f *facts, now time.Time) (string, string, bool) {
	origin := s.origin(f)
	app := func(path string) string { return link(origin+path, key) }
	hi := greeting(f)
	trialEnd := ""
	if f.trialEndsAt != nil {
		// Dates are written in the workspace's timezone; the schedule itself counts 24-hour steps.
		trialEnd = f.trialEndsAt.In(f.location).Format("January 2")
	}
	tool := f.tool()
	switch key {
	case KeyE0:
		var b strings.Builder
		fmt.Fprintf(&b, "%s\n\nI'm Chinh, I build Colliedesk. Your workspace %s is live and the trial runs until %s.\n\n", hi, f.name, trialEnd)
		fmt.Fprintf(&b, "The one step that makes it real: connect your support address, so new customer emails land here.\n%s\n\n", app("/setup/email"))
		b.WriteString("It takes about 5 minutes.")
		if tool != "" {
			fmt.Fprintf(&b, " If you use %s, you can bring your tickets and help center across first: %s", tool, app("/setup/import"))
		}
		b.WriteString("\n\nOne question, if you have a second: what made you look for another help desk this week? Just hit reply. I read every answer myself.\n\nChinh\n")
		return "Your Colliedesk workspace is ready", b.String(), true
	case KeyE1:
		if tool == "" {
			return "", "", false
		}
		offer := fmt.Sprintf("send me a read-only %s API key and I'll import your tickets, contacts and help center into %s.", tool, f.name)
		// A Freshdesk key goes into the customer's own workspace (the import page takes it), never into a reply.
		// The app has no such page for Help Scout.
		if *f.answers.CurrentTool == "freshdesk" {
			offer = "invite me to your workspace as an admin and paste your Freshdesk API key there, and I'll import your tickets, contacts and help center."
		}
		return "Want me to move your " + tool + " data for you?", fmt.Sprintf(`%s

Most teams stall at the import, not because it is hard but because nobody owns it.

If you'd like, I'll do it for you: %s You check the result before anything goes live; nothing changes in %s.

Or do it yourself in a few clicks: %s

Chinh
`, hi, offer, tool, app("/setup/import")), true
	case KeyE2:
		forwarding := f.forwardingAddress
		if forwarding == "" {
			forwarding = "the Colliedesk address in Settings, Channels, Email"
		}
		return "The 5-minute step most trials skip", fmt.Sprintf(`%s

Colliedesk only becomes useful when real customer emails arrive in it. That means one forwarding rule from your support address to your Colliedesk address:

%s

Step-by-step for Google Workspace and Microsoft 365: %s

If your mail is set up in an unusual way, reply with what you use and I'll tell you the exact setting.

Chinh
`, hi, forwarding, link(docsForwarding, key)), true
	case KeyE4:
		return "Did something get in the way?", fmt.Sprintf(`%s

I noticed you haven't been back to %s since %s. That usually means something blocked you, and I'd rather know than guess.

Was it one of these?
- the import
- connecting email
- it just isn't the right fit

A one-word reply is plenty. If it's not a fit, that's useful to me too.

Chinh
`, hi, f.name, f.createdAt.In(f.location).Format("Monday")), true
	case KeyE5:
		feature, why, path := nextFeature(f)
		if feature == "" {
			return "", "", false
		}
		return "You answered your first customer in Colliedesk", fmt.Sprintf(`%s

%s has answered %d conversations so far. Nice.

The next thing worth 10 minutes: %s. %s
%s

Chinh
`, hi, f.name, f.replies, feature, why, app(path)), true
	case KeyE6:
		left, known := s.foundingLeft()
		if f.answers.AgentCount == nil || f.answers.RenewalMonth == nil || !known || left < 1 {
			return "", "", false
		}
		month, err := time.Parse("2006-01", *f.answers.RenewalMonth)
		if err != nil {
			return "", "", false
		}
		renews := month.Format("January 2006")
		return "Your renewal in " + renews, fmt.Sprintf(`%s

When you signed up you said your team has %d agents and your current plan renews in %s.

With Colliedesk that team costs $396 a year on Founding, flat, however many agents you add up to 10.

If you'd like to switch before the renewal, I'll handle the move and stay on hand for the first week.
%s

Chinh
`, hi, *f.answers.AgentCount, renews, app("/settings/billing")), true
	case KeyE7:
		var founding string
		if left, known := s.foundingLeft(); known && left > 0 {
			founding = fmt.Sprintf("- To keep working: Founding is $99 a quarter, locked for life, up to 10 agents. %d of 10 Founding spots are left. Refund within 30 days of the first payment, no questions.", left)
		} else {
			founding = "- To keep working, choose a plan. Refund within 30 days of the first payment, no questions."
		}
		return "Your trial ends on " + trialEnd, fmt.Sprintf(`%s

Your trial of %s ends in 2 days. What happens then:

- Your data stays. The workspace is locked, not deleted.
- You can export everything for free at any time: %s
%s
%s

Need more time to decide? Reply and I'll extend it.

Chinh
`, hi, f.name, link(docsExport, key), founding, app("/settings/billing")), true
	case KeyE8:
		return f.name + " is paused", fmt.Sprintf(`%s

Your trial ended today, so %s is paused. Nothing is deleted.

If you were still in the middle of testing, reply "more time" and I'll give you another 7 days.

To continue: %s
To take your data with you: %s

Chinh
`, hi, f.name, app("/settings/billing"), link(docsExport, key)), true
	case KeyE9:
		return "One question before I stop emailing", fmt.Sprintf(`%s

This is my last email about %s.

What was missing? One line is enough. I read every answer and it shapes what we build next.

Chinh
`, hi, f.name), true
	case KeyPaidTwoWeeks:
		return "Two weeks in", fmt.Sprintf(`%s

Two weeks in with %s: what annoys you most?

One line is plenty, I read every answer.

Chinh
`, hi, f.name), true
	case KeyP1, KeyP3, KeyP7:
		step, name, left := s.openStep(ctx, f, now)
		if step == "" {
			return "", "", false
		}
		steps := "1 step"
		if left != 1 {
			steps = fmt.Sprintf("%d steps", left)
		}
		return "Next in your setup: " + name, fmt.Sprintf(`%s

Your setup plan for %s has %s left. Next: %s.

It opens right where you left off: %s

If something is in the way, reply and tell me what. I read every answer.

Chinh
`, hi, f.name, steps, name, app("/setup/"+step)), true
	}
	return "", "", false
}

// openStep is the first step of the plan that is not done or dismissed, with its name, and how many are left.
func (s *Service) openStep(ctx context.Context, f *facts, now time.Time) (string, string, int) {
	progress, err := s.store.SetupProgress(ctx, f.id, now, store.SetupOptions{})
	if err != nil {
		return "", "", 0
	}
	status := map[string]store.SetupStep{}
	for _, step := range progress.Steps {
		status[step.Key] = step
	}
	first, name, left := "", "", 0
	for _, key := range progress.Plan {
		if step := status[key]; step.Status != store.StatusDone && step.Status != store.StatusDismissed {
			if first == "" {
				first, name = key, step.Name
			}
			left++
		}
	}
	return first, name, left
}
