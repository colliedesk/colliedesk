package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
	"github.com/jackc/pgx/v5"
)

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

// BacktestMail is how a backtest's end is told: from the platform address, linking to the report on
// the workspace's own host.
type BacktestMail struct {
	Mailer           Mailer
	From             string
	Origin           string
	HelpCenterDomain string
}

// backtestEmailWindow: a run that ended longer ago than this (the server was down, mail was off) is not
// told any more; its report is in the app.
const backtestEmailWindow = 24 * time.Hour

type backtestEmail struct{ workspaceID, runID string }

// sendBacktestEmails tells the person who started each run that ended that it did, once: the run is
// claimed (email_sent_at) before anything is sent, and a failed send is logged, not retried. Totals
// only: no customer's words.
func (w *Worker) sendBacktestEmails(ctx context.Context) error {
	mail := w.service.config.BacktestMail
	if mail == nil || mail.Mailer == nil || mail.From == "" {
		return nil
	}
	now := w.service.now().UTC()
	due, err := w.claimBacktestEmails(ctx, now)
	if err != nil {
		return err
	}
	for _, item := range due {
		if err := w.sendBacktestEmail(ctx, mail, item, now); err != nil {
			slog.Error("backtest email", "workspace_id", item.workspaceID, "run", item.runID, "error", err)
		}
	}
	return nil
}

func (w *Worker) sendBacktestEmail(ctx context.Context, mail *BacktestMail, item backtestEmail, now time.Time) error {
	run, err := w.service.BacktestRunByID(ctx, item.workspaceID, item.runID)
	if err != nil || run.RequestedBy == nil {
		return err
	}
	var workspace, slug, to, zone string
	err = w.db.InWorkspace(ctx, item.workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT w.name, w.slug, lower(a.email), COALESCE(NULLIF(a.timezone_override,''), w.timezone) FROM workspaces w
			JOIN agents a ON a.workspace_id=w.id WHERE w.id=$1 AND a.id=$2 AND a.deactivated_at IS NULL`, item.workspaceID, run.RequestedBy.ID).
			Scan(&workspace, &slug, &to, &zone)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		location = time.UTC
	}
	origin := workspacehost.Origin(mail.Origin, mail.HelpCenterDomain, slug)
	subject, body := BacktestEmailText(workspace, run, origin, location)
	id, err := email.NewMessageID(mail.From[strings.LastIndex(mail.From, "@")+1:])
	if err != nil {
		return err
	}
	message, err := email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: mail.From, ToAddress: to, Subject: subject, Body: body,
		MessageID: id, Date: now.Truncate(time.Second), Standalone: true})
	if err != nil {
		return err
	}
	return mail.Mailer.Send(ctx, item.workspaceID, mail.From, []string{to}, message)
}

// shares is close, partly and off as whole percentages that add up to 100 (largest remainder, ties in
// that order), as the report rounds them.
func shares(t BacktestTally) [3]int {
	counts := [3]int{t.Close, t.Partly, t.Off}
	total := counts[0] + counts[1] + counts[2]
	var out [3]int
	if total == 0 {
		return out
	}
	left := 100
	rest := [3]int{}
	for i, n := range counts {
		out[i] = n * 100 / total
		rest[i] = n * 100 % total
		left -= out[i]
	}
	for ; left > 0; left-- {
		best := 0
		for i := 1; i < 3; i++ {
			if rest[i] > rest[best] {
				best = i
			}
		}
		out[best]++
		rest[best] = -1
	}
	return out
}

// backtestStopReasons say why a run stopped, in the words of the report (stopReason in
// web/src/features/backtest/backtest-entry-messages.ts; TestTheEmailSaysTheSameCountsAsTheReport holds
// them equal).
var backtestStopReasons = map[string]string{
	CodeAllowanceReached: "this month’s AI allowance is used up", CodeProviderGone: "its provider was removed",
	CodeInterrupted: "it was interrupted, run it again", CodeOverEstimate: "it cost more than its estimate",
	CodeWorkspaceLocked: "the workspace is locked", "refused": "the model declined to answer", "too_long": "the answer was too long",
	"empty_answer": "the answer was empty", "invalid_answer": "the score could not be read", "auth": "the provider refused its key",
	"quota_exhausted": "the provider account is out of credit", "model_not_found": "the model is not available",
	codeProcedurePickFailed: "AI could not choose a procedure",
	"timeout":               "the provider did not answer in time", "rate_limited": "the provider was busy", "overloaded": "the provider was busy",
}

// backtestStopReason is a stop's reason in words; an unknown code reads as the report's fallback.
func backtestStopReason(code *string) string {
	if code != nil {
		if words, ok := backtestStopReasons[*code]; ok {
			return words
		}
	}
	return "the provider could not answer"
}

// backtestCauseWords name a cause as the report's "Why drafts missed" does (backtest-messages.ts).
var backtestCauseWords = map[string]string{
	"missing_knowledge": "Not in your knowledge base", "needed_image": "Needed to see an image", "needed_lookup": "Needed a lookup in another system",
	"needed_fix_status": "Needed the status of a fix", "other": "Other",
}

// BacktestStop is the notice of a run that ended early: a head that says how it ended and a tail that
// says what the numbers count. The report says it with the same words (stopSentence in
// backtest-entry-messages.ts).
type BacktestStop struct{ Head, Tail string }

// scoredTail says what the numbers count once a run stopped: those scored, never those reached; none
// scored has no number.
func scoredTail(c BacktestCounts) string {
	if c.Scored == 0 {
		return "Nothing was scored, so there are no scores yet."
	}
	could := ""
	if c.Failed > 0 {
		could = fmt.Sprintf(", %d could not be", c.Failed)
	}
	if c.Scored == 1 {
		return "1 scored" + could + ". The numbers below count that one."
	}
	return fmt.Sprintf("%d scored%s. The numbers below count those %d.", c.Scored, could, c.Scored)
}

// sortedTail says what the sorting numbers count once a run stopped while it sorted (prefix "The sorting
// numbers" before any replay, "The numbers below" for a run that only sorts); none sorted has no number.
func sortedTail(sorted int, numbers, none string) string {
	switch sorted {
	case 0:
		return none
	case 1:
		return numbers + " count that one."
	}
	return fmt.Sprintf("%s count those %d.", numbers, sorted)
}

// BacktestStopSentence is the notice of a run that ended early; ok is false for one that finished,
// ended for too few replies or still runs.
func BacktestStopSentence(run BacktestRun) (BacktestStop, bool) {
	by := ""
	if run.StoppedBy != nil {
		by = " by " + run.StoppedBy.Name
	}
	c := run.Counts
	at := fmt.Sprintf("%d of %d", c.Replayed(), c.Sampled)
	reason := ""
	if run.State == TaskFailed {
		reason = ": " + backtestStopReason(run.ErrorCode)
	} else if run.State != TaskCancelled {
		return BacktestStop{}, false
	}
	switch {
	case run.State == TaskCancelled && run.StartedAt == nil:
		return BacktestStop{Head: "Cancelled" + by + " before it started.", Tail: "Nothing was sorted, replayed or scored."}, true
	case c.Sampled == 0 && c.SortSize > 0:
		// A run with too few replies only sorts.
		return BacktestStop{Head: fmt.Sprintf("Stopped%s at %d of %d sorted%s.", by, c.Sorted, c.SortSize, reason),
			Tail: sortedTail(c.Sorted, "The numbers below", "Nothing was sorted.")}, true
	case c.SortPending > 0:
		return BacktestStop{Head: fmt.Sprintf("Stopped%s while sorting, at %d of %d sorted%s.", by, c.Sorted, c.SortSize, reason),
			Tail: sortedTail(c.Sorted, "Nothing was replayed. The sorting numbers", "Nothing was sorted or replayed.")}, true
	case run.State == TaskCancelled:
		return BacktestStop{Head: "Stopped" + by + " at " + at + ".", Tail: scoredTail(run.Counts)}, true
	case run.State == TaskFailed:
		return BacktestStop{Head: "Stopped at " + at + ": " + backtestStopReason(run.ErrorCode) + ".", Tail: scoredTail(run.Counts)}, true
	}
	return BacktestStop{}, false
}

func percent(part, whole int) int {
	if whole == 0 {
		return 0
	}
	return (part*100 + whole/2) / whole
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// groupEntryLine is one model of a comparison in its email: its close share and cost a draft, or how it
// ended, from the same counts as the report's card.
func groupEntryLine(entry BacktestGroupEntry) string {
	switch {
	case entry.State == BacktestFinished && entry.Scored == 0:
		return "nothing scored"
	case entry.State == BacktestFinished:
		line := fmt.Sprintf("%d%% close", shares(entry.Totals)[0])
		if entry.CostPerDraftMicroUSD != nil {
			line += " · " + usdFine(*entry.CostPerDraftMicroUSD) + " a draft"
		} else if entry.ProviderCostPerDraft != nil {
			line += fmt.Sprintf(" · %.4g a draft in your provider's unit", *entry.ProviderCostPerDraft)
		}
		return line
	case entry.State == TaskCancelled && entry.StartedAt == nil:
		return "cancelled before it started"
	case entry.StartedAt == nil:
		return "did not start (" + backtestStopReason(entry.ErrorCode) + ")"
	case entry.State == TaskFailed:
		return fmt.Sprintf("stopped, %d of %d scored: %s", entry.Scored, entry.SampleSize, backtestStopReason(entry.ErrorCode))
	}
	return fmt.Sprintf("stopped, %d of %d scored", entry.Scored, entry.SampleSize)
}

// BacktestEmailText is the email that a backtest ended: its numbers, from the same counts and words as
// the report, and a link to it. Times are in the recipient's zone, named.
func BacktestEmailText(workspace string, run BacktestRun, origin string, zone *time.Location) (string, string) {
	link := origin + "/results/backtest/" + run.ID
	var subject string
	var b strings.Builder
	numbers := func() {
		share := shares(run.Totals)
		fmt.Fprintf(&b, "Drafts close to what your agents sent: %d%% (%d of %d)\n", share[0], run.Totals.Close, run.Counts.Scored)
		fmt.Fprintf(&b, "Partly: %d%% (%d)   Off: %d%% (%d)\n", share[1], run.Totals.Partly, share[2], run.Totals.Off)
		if len(run.ByCause) > 0 {
			top := run.ByCause[0]
			fmt.Fprintf(&b, "Most common miss: %s (%d)\n", backtestCauseWords[top.Cause], top.Count)
		}
		line := plural(run.Counts.Scored, "conversation", "conversations") + " replayed · " + run.Draft.Model
		if run.CostMicroUSD != nil {
			line += " · cost " + usdText(*run.CostMicroUSD)
		}
		b.WriteString(line + "\n")
		started := run.CreatedAt
		if run.StartedAt != nil {
			started = *run.StartedAt
		}
		knowledge := "knowledge as it was before each reply"
		if run.Knowledge == BacktestCurrent {
			knowledge = "knowledge as it is now"
		}
		fmt.Fprintf(&b, "Run %s (%s), %s.\n\n", started.In(zone).Format("Jan 2, 2006, 15:04"), zone.String(), knowledge)
	}
	switch {
	case len(run.Group) > 1:
		subject = fmt.Sprintf("AI backtest ready: %d models compared", len(run.Group))
		fmt.Fprintf(&b, "Your AI backtest for %s compared %d models on the same conversations.\n\n", workspace, len(run.Group))
		for _, entry := range run.Group {
			fmt.Fprintf(&b, "%s: %s\n", entry.Draft.Model, groupEntryLine(entry))
		}
		b.WriteString("\n")
	case run.Purpose == BacktestPurposeProcedures && run.State == BacktestFinished:
		chosen := 0
		for _, procedure := range run.ByProcedure {
			chosen += procedure.Chosen
		}
		subject = "Your try of procedures is ready"
		fmt.Fprintf(&b, "Your try of procedures for %s is ready.\n\nAI found a procedure for %d of %s.\n", workspace, chosen,
			plural(chosen+run.Counts.NoProcedure, "conversation", "conversations"))
		if run.Counts.Scored > 0 {
			numbers()
		} else {
			b.WriteString("No draft could be scored.\n\n")
		}
	case run.State == BacktestFinished && run.Counts.Scored == 0:
		// Every draft or grade failed: no share to give, and no number that counts nothing.
		subject = "AI backtest: no draft scored"
		fmt.Fprintf(&b, "Your AI backtest for %s ended, but no draft could be scored", workspace)
		if run.Counts.Failed > 0 {
			fmt.Fprintf(&b, ": %s could not be", plural(run.Counts.Failed, "conversation", "conversations"))
		}
		b.WriteString(".\n\n")
	case run.State == BacktestFinished:
		subject = fmt.Sprintf("AI backtest ready: drafts close on %d%% of tickets", shares(run.Totals)[0])
		fmt.Fprintf(&b, "Your AI backtest for %s is ready.\n\n", workspace)
		numbers()
	case run.State == BacktestNotEnoughReplies:
		subject = "AI backtest: too few replies, your inbox was sorted"
		fmt.Fprintf(&b, "%d of %d resolved conversations have an agent reply; a backtest needs %d.", run.Replies.WithReply, run.Replies.Resolved,
			BacktestMinReplies)
		if s := run.Sorting; s != nil && s.Sorted > 0 {
			fmt.Fprintf(&b, " We sorted your inbox instead: Automated mail: %d of %d (%d%%).", s.Automated, s.Sorted, percent(s.Automated, s.Sorted))
		}
		b.WriteString("\n\n")
	default:
		stop, _ := BacktestStopSentence(run)
		switch {
		case run.Counts.Sampled == 0 || run.Counts.SortPending > 0:
			subject = "AI backtest stopped while it sorted your inbox"
		case run.Counts.Scored == 0:
			subject = "AI backtest stopped: nothing was scored"
		default:
			subject = fmt.Sprintf("AI backtest stopped: %d of %d scored", run.Counts.Scored, run.Counts.Sampled)
		}
		b.WriteString(stop.Head + " " + stop.Tail + "\n\n")
		if run.Counts.Scored > 0 {
			numbers()
		}
		if run.ErrorCode != nil && *run.ErrorCode == CodeAllowanceReached {
			fmt.Fprintf(&b, "To go on, add your own AI provider: %s/settings/ai\n\n", origin)
		}
	}
	fmt.Fprintf(&b, "Open the report: %s\n\n", link)
	because := "confirmed the run"
	if run.Trigger == "import" {
		because = "ran the import"
	}
	b.WriteString("Nothing was sent to a customer. You get this email because you " + because + ".\n")
	return subject, b.String()
}
