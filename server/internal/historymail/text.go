package historymail

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/results"
)

// text.go is what the history emails say. They carry counts and hours, never a customer's words.

func historyReadyText(workspace string, page results.HistoryPage, url string) (string, string) {
	source := "old help desk"
	if page.SourceName != nil {
		source = *page.SourceName
	}
	subject := fmt.Sprintf("Your %s history is ready in Colliedesk (%s)", source, workspace)
	var hours string
	switch {
	case page.HoursAMonth != nil:
		hours = fmt.Sprintf("Articles and AI drafts could answer about %s hours of replies a month.", number(*page.HoursAMonth))
	case page.Minutes.Value == nil:
		hours = "Tell it how many minutes one reply takes to see the hours a month."
	default:
		hours = "See which questions come back and what could answer them."
	}
	body := fmt.Sprintf(`Hi,

Colliedesk counted what your team answered in the history imported from %s into "%s".

%s

See it:
%s

You get this email because you can share the results of the workspace "%s".
`, source, workspace, hours, url, workspace)
	return subject, body
}

func oldDeskText(workspace, source string, renews time.Time, url string) (string, string) {
	subject := fmt.Sprintf("%s renews on %s (%s)", source, renews.Format("January 2"), workspace)
	body := fmt.Sprintf(`Hi,

You told Colliedesk that %s renews on %s.

If your team has switched to Colliedesk, cancel it before then. What is left to do, and where to mark it cancelled:
%s

You get this email because you can share the results of the workspace "%s".
`, source, renews.Format("Monday, January 2, 2006"), url, workspace)
	return subject, body
}

func planRenewalText(workspace string, end time.Time, measured results.HistoryMeasuredSet, historyURL, billingURL string) (string, string) {
	subject := fmt.Sprintf("Your Colliedesk plan for %s renews on %s", workspace, end.Format("January 2"))
	count := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	lines := []string{
		"- " + count(measured.DraftsSentUnchanged.Count, "conversation", "conversations") + " answered with an AI draft sent nearly unchanged",
		"- " + count(measured.AutoAnswered.Count, "reply", "replies") + " AI sent by itself",
		"- " + count(measured.RequestsAvoided.Count, "request", "requests") + " a help center article answered before it was sent",
	}
	var hours string
	if measured.Hours != nil {
		hours = fmt.Sprintf("\nThat is about %s hours of replies your team did not write.\n", number(*measured.Hours))
	}
	body := fmt.Sprintf(`Hi,

Your Colliedesk plan for the workspace "%s" renews on %s.

In the last 30 days:
%s
%s
See the details:
%s

Change or cancel the plan:
%s

You get this email because you can manage the billing of the workspace "%s".
`, workspace, end.Format("Monday, January 2, 2006"), strings.Join(lines, "\n"), hours, historyURL, billingURL, workspace)
	return subject, body
}

// number writes hours to at most one decimal.
func number(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }
