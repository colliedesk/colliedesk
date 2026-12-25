package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/results"
)

// The switch steps of "In your history" (#350), in their order.
const (
	HistoryStepImport  = "import"
	HistoryStepAnswers = "answers"
	HistoryStepInvite  = "invite"
	HistoryStepDomain  = "domain"
	HistoryStepEmail   = "email"
	HistoryStepCancel  = "cancel"
)

// HistorySkippableSteps are the steps a team may skip: the others are what switching is.
var HistorySkippableSteps = []string{HistoryStepAnswers, HistoryStepInvite, HistoryStepDomain, HistoryStepCancel}

// ErrHistoryRenewalPast refuses a renewal date already behind the workspace's today.
var ErrHistoryRenewalPast = errors.New("the renewal date is in the past")

// ReadResultsHistory returns "In your history" (docs/internals/results.md). The measured lines are
// there once a plan is paid, or from the import on a server that sells none.
func (s *Store) ReadResultsHistory(ctx context.Context, workspaceID string, viewer results.HistoryViewer) (results.HistoryPage, error) {
	setup, err := s.SetupProgress(ctx, workspaceID, viewer.Now, SetupOptions{})
	if err != nil {
		return results.HistoryPage{}, err
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (results.HistoryPage, error) {
		page, err := results.ReadHistory(ctx, tx, workspaceID, viewer)
		if err != nil {
			return page, err
		}
		paid := !s.limits
		if s.limits {
			access, err := workspaceAccess(ctx, tx, workspaceID, viewer.Now)
			if err != nil {
				return page, err
			}
			paid = access.Plan != domain.PlanTrial && access.Plan != domain.PlanNone
		}
		if paid && page.SourceName != nil && page.State != results.HistoryFailed {
			if page.Measured, err = results.ReadHistoryMeasured(ctx, tx, workspaceID, viewer.Now, page.Minutes.Value); err != nil {
				return page, err
			}
		}
		page.Switch, err = historySwitch(ctx, tx, workspaceID, page, setup)
		return page, err
	})
}

// historySwitch reads where the team is on leaving its old help desk. Every step follows the workspace,
// except the last, which only the team knows.
func historySwitch(ctx context.Context, tx pgx.Tx, workspaceID string, page results.HistoryPage, setup SetupProgress) (results.HistorySwitch, error) {
	settings, err := results.ReadHistorySettings(ctx, tx, workspaceID)
	if err != nil {
		return results.HistorySwitch{}, err
	}
	out := results.HistorySwitch{}
	if settings.OldDeskRenewsOn != nil {
		date := settings.OldDeskRenewsOn.Format(time.DateOnly)
		out.RenewsOn = &date
	}
	if settings.OldDeskCancelledAt != nil {
		at := settings.OldDeskCancelledAt.UTC()
		out.CancelledAt = &at
	}

	var domainActive, syncing, switching, ticketsImported bool
	var offer *string
	var started bool
	var offered int
	var reviewable bool
	err = tx.QueryRow(ctx, `WITH source AS (SELECT baseline_source FROM results_state WHERE workspace_id=$1),
		offer AS (SELECT r.id, r.status, COALESCE(r.finished_at, r.created_at) AS shown_since FROM kb_import_drafts r, source WHERE r.workspace_id=$1 AND r.source=source.baseline_source
			ORDER BY r.created_at DESC, r.id LIMIT 1)
		SELECT EXISTS (SELECT 1 FROM help_center_domains WHERE workspace_id=$1 AND status='active'),
			EXISTS (SELECT 1 FROM import_jobs WHERE workspace_id=$1 AND state IN ('syncing','sync_paused')),
			EXISTS (SELECT 1 FROM import_jobs WHERE workspace_id=$1 AND phase='switch' AND state IN ('queued','running','retry_wait','waiting_key')),
			(SELECT status FROM offer),
			EXISTS (SELECT 1 FROM kb_import_draft_topics t JOIN offer ON offer.id=t.run_id WHERE t.workspace_id=$1 AND t.status<>'pending'),
			-- An undo removes every ticket of its account, whichever of the account's imports it names.
			EXISTS (SELECT 1 FROM import_items WHERE workspace_id=$1 AND entity='ticket' AND target_id IS NOT NULL),
			(SELECT count(*) FROM kb_import_draft_topics t JOIN offer ON offer.id=t.run_id WHERE t.workspace_id=$1),
			-- What Knowledge gaps still offers to start (ShownKBImportDrafts): a question not drafted whose gap is open.
			EXISTS (SELECT 1 FROM kb_import_draft_topics t JOIN offer ON offer.id=t.run_id
				JOIN kb_gaps g ON g.workspace_id=t.workspace_id AND g.id=t.gap_id AND g.status='open'
				WHERE t.workspace_id=$1 AND t.status='pending' AND offer.shown_since > now() - make_interval(days => $2))`,
		workspaceID, domain.KBImportDraftsShownDays).Scan(&domainActive, &syncing, &switching, &offer, &started, &ticketsImported, &offered, &reviewable)
	if err != nil {
		return out, fmt.Errorf("read the switch steps: %w", err)
	}

	setupState := map[string]string{}
	for _, step := range setup.Steps {
		setupState[step.Key] = step.State
	}
	step := func(key, url string) results.HistoryStep {
		s := results.HistoryStep{Key: key, Status: "todo"}
		if url != "" {
			s.URL = &url
		}
		return s
	}
	detail := func(s *results.HistoryStep, reason string) { s.Detail = &reason }

	imported := step(HistoryStepImport, "/settings/data")
	switch {
	case page.State == results.HistoryFailed:
		detail(&imported, "import_failed")
	// An import run from the command line has no job; the history's source says it finished.
	case page.SourceName != nil:
		imported.Status = "done"
	case setupState[SetupImport] == "running":
		imported.Status = "running"
	// A finished job says nothing once an undo of its account took the tickets away.
	case setupState[SetupImport] == "done" && ticketsImported:
		imported.Status = "done"
	}

	answers := step(HistoryStepAnswers, "/knowledge/gaps")
	switch {
	case imported.Status != "done":
	case offer != nil && (*offer == "waiting" || *offer == "running"):
		answers.Status = "running"
	// Every draft waiting for one of the view's questions, as "Article drafts ready" counts them.
	case page.Totals.DraftsReady != nil && *page.Totals.DraftsReady > 0:
		pending := *page.Totals.DraftsReady
		answers.Count = &pending
	case offer == nil:
		answers.Status = "skipped"
		detail(&answers, "no_offer")
	case *offer == "too_few":
		answers.Status = "skipped"
		detail(&answers, "too_few")
	case *offer == "ready" && !started && reviewable:
	case *offer == "ready" && offered == 0:
		answers.Status = "skipped"
		detail(&answers, "no_offer")
	default:
		answers.Status = "done"
	}

	invite := step(HistoryStepInvite, "/settings/members")
	if setupState[SetupInvite] == "joined" {
		invite.Status = "done"
	}
	helpDomain := step(HistoryStepDomain, "/knowledge/settings")
	if domainActive {
		helpDomain.Status = "done"
	}
	email := step(HistoryStepEmail, "/settings/channels")
	switch {
	case switching:
		email.Status, email.URL = "running", imported.URL
	case setupState[SetupEmail] != channels.StateWorking:
	case syncing:
		email.URL = imported.URL
	default:
		email.Status = "done"
	}
	cancel := step(HistoryStepCancel, "")
	if settings.OldDeskCancelledAt != nil {
		cancel.Status = "done"
	}

	out.Steps = []results.HistoryStep{imported, answers, invite, helpDomain, email, cancel}
	for i := range out.Steps {
		s := &out.Steps[i]
		if s.Status != "done" && slices.Contains(HistorySkippableSteps, s.Key) && slices.Contains(settings.SkippedSteps, s.Key) {
			s.Status, s.Count = "skipped", nil
			detail(s, "skipped_by_team")
		}
	}
	return out, nil
}

// HistoryChange is what a team changes on the history; a nil field is left as it is.
type HistoryChange struct {
	// SetMinutes changes the minutes a reply takes; Minutes nil takes them back.
	SetMinutes bool
	Minutes    *float64
	SetRenews  bool
	RenewsOn   *time.Time
	Cancelled  *bool
	Step       string
	Skipped    bool
}

// UpdateResultsHistory keeps what the team typed; the hours follow at the next read.
func (s *Store) UpdateResultsHistory(ctx context.Context, workspaceID, agentID string, change HistoryChange, now time.Time) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		if change.RenewsOn != nil {
			var timezone string
			if err := tx.QueryRow(ctx, `SELECT timezone FROM workspaces WHERE id=$1`, workspaceID).Scan(&timezone); err != nil {
				return struct{}{}, fmt.Errorf("read the workspace timezone: %w", err)
			}
			if change.RenewsOn.Format(time.DateOnly) < now.In(results.Location(timezone)).Format(time.DateOnly) {
				return struct{}{}, ErrHistoryRenewalPast
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO results_history_settings(workspace_id) VALUES($1) ON CONFLICT (workspace_id) DO NOTHING`, workspaceID); err != nil {
			return struct{}{}, fmt.Errorf("save the history settings: %w", err)
		}
		var cancelled, skipped bool
		if change.Cancelled != nil {
			cancelled = *change.Cancelled
		}
		skipped = change.Skipped
		_, err := tx.Exec(ctx, `UPDATE results_history_settings SET
				minutes_per_reply=CASE WHEN $3 THEN round($4::numeric,1) ELSE minutes_per_reply END,
				old_desk_renews_on=CASE WHEN $5 THEN $6::date ELSE old_desk_renews_on END,
				old_desk_cancelled_at=CASE WHEN NOT $7 THEN old_desk_cancelled_at WHEN $8 THEN COALESCE(old_desk_cancelled_at,$9) END,
				skipped_steps=CASE WHEN $10='' THEN skipped_steps
					WHEN $11 THEN array_append(array_remove(skipped_steps,$10),$10) ELSE array_remove(skipped_steps,$10) END,
				updated_by_agent_id=NULLIF($2,'')::uuid, updated_at=$9
			WHERE workspace_id=$1`, workspaceID, agentID, change.SetMinutes, change.Minutes, change.SetRenews, change.RenewsOn,
			change.Cancelled != nil, cancelled, now, change.Step, skipped)
		if err != nil {
			return struct{}{}, fmt.Errorf("save the history settings: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}
