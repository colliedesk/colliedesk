package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The emails, in the order a pass prefers them when several are due: E before P, the lowest first.
const (
	KeyE0, KeyE1, KeyE2, KeyE3, KeyE4 = "E0", "E1", "E2", "E3", "E4"
	KeyE5, KeyE6, KeyE7, KeyE8, KeyE9 = "E5", "E6", "E7", "E8", "E9"
	KeyP1, KeyP3, KeyP7               = "P1", "P3", "P7"
	KeyPaidTwoWeeks                   = "paid_d14"
)

// Keys lists every email key in the order a pass prefers them.
var Keys = []string{KeyE0, KeyE1, KeyE2, KeyE3, KeyE4, KeyE5, KeyE6, KeyE7, KeyE8, KeyE9, KeyPaidTwoWeeks, KeyP1, KeyP3, KeyP7}

// unsubscribes are the emails that carry List-Unsubscribe.
var unsubscribes = map[string]bool{KeyE4: true, KeyE5: true, KeyE8: true, KeyE9: true}

type recipient struct {
	id, email, name string
	off             bool
}

// facts are what one workspace's pass reads to decide.
type facts struct {
	id, name, slug     string
	location           *time.Location
	createdAt          time.Time
	trialEndsAt        *time.Time
	plan               string
	paidAt             *time.Time
	answers            domain.OnboardingAnswers
	recipient          *recipient
	pausedUntil        *time.Time
	rows               map[string]string
	importStarted      bool
	migrationRequested bool
	kbImported         bool
	articles           int
	seenAfterDayOne    bool
	activated          bool
	replies            int
	agents             int
	savedReplies       int
	aiKeyDraftsOff     bool
	remindedThreeDays  bool
	forwardingAddress  string
	emailWorking       bool
	// planComplete is read only when a plan reminder may be due.
	planComplete func() (bool, error)
}

// facts reads one workspace; nil when it is not a cloud sign-up any more.
func (s *Service) facts(ctx context.Context, workspaceID string, now time.Time) (*facts, error) {
	f := &facts{id: workspaceID, rows: map[string]string{}}
	found := false
	err := s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var cloud bool
		var timezone string
		err := tx.QueryRow(ctx, `SELECT w.name, w.slug, w.created_at, w.trial_ends_at, COALESCE(o.cloud_signup,false), w.timezone
			FROM workspaces w LEFT JOIN workspace_onboarding o ON o.workspace_id=w.id WHERE w.id=$1`, workspaceID).
			Scan(&f.name, &f.slug, &f.createdAt, &f.trialEndsAt, &cloud, &timezone)
		f.location = time.UTC
		if loc, err := time.LoadLocation(timezone); err == nil && timezone != "" {
			f.location = loc
		}
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !cloud) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		access, err := store.WorkspaceAccess(ctx, tx, workspaceID, now)
		if err != nil {
			return err
		}
		f.plan = access.Plan
		if f.answers, err = store.OnboardingAnswersTx(ctx, tx, workspaceID); err != nil {
			return err
		}
		var r recipient
		err = tx.QueryRow(ctx, `SELECT a.id::text, lower(a.email), COALESCE(a.display_name,''), a.trial_emails_off FROM agents a
			WHERE a.workspace_id=$1 AND a.deactivated_at IS NULL AND `+store.HoldsPermission("$2")+`
			ORDER BY a.created_at, a.id LIMIT 1`, workspaceID, "billing:manage").Scan(&r.id, &r.email, &r.name, &r.off)
		switch {
		case err == nil:
			f.recipient = &r
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		rows, err := tx.Query(ctx, `SELECT email_key, status FROM lifecycle_emails WHERE workspace_id=$1`, workspaceID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var key, status string
			if err := rows.Scan(&key, &status); err != nil {
				return err
			}
			f.rows[key] = status
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT
			(SELECT paused_until FROM lifecycle_pauses WHERE workspace_id=$1 AND paused_until > $2),
			(SELECT min(at) FROM workspace_events WHERE workspace_id=$1 AND kind='paid'),
			EXISTS (SELECT 1 FROM workspace_events WHERE workspace_id=$1 AND kind='activated'),
			EXISTS (SELECT 1 FROM import_jobs WHERE workspace_id=$1 AND kind='import'),
			EXISTS (SELECT 1 FROM workspace_migration_requests WHERE workspace_id=$1),
			EXISTS (SELECT 1 FROM import_jobs WHERE workspace_id=$1 AND kind='import' AND state='finished'),
			(SELECT count(*) FROM kb_articles WHERE workspace_id=$1 AND status='published' AND deleted_at IS NULL),
			EXISTS (SELECT 1 FROM sessions WHERE workspace_id=$1 AND scope IS NULL AND last_seen_at > $3),
			(SELECT count(DISTINCT conversation_id) FROM messages WHERE workspace_id=$1 AND kind='outgoing' AND origin IS NULL AND notice_kind IS NULL
				AND (author_agent_id IS NOT NULL OR agent_token_id IS NOT NULL)),
			(SELECT count(*) FROM agents WHERE workspace_id=$1 AND deactivated_at IS NULL),
			(SELECT count(*) FROM saved_replies WHERE workspace_id=$1 AND deleted_at IS NULL),
			EXISTS (SELECT 1 FROM ai_providers WHERE workspace_id=$1)
				AND NOT EXISTS (SELECT 1 FROM ai_slots WHERE workspace_id=$1 AND slot='draft' AND enabled),
			EXISTS (SELECT 1 FROM workspace_trial_reminders WHERE workspace_id=$1 AND kind='three_days' AND trial_ends_at=$4 AND status='sent'),
			COALESCE((SELECT e.support_address FROM email_channels e WHERE e.workspace_id=$1 ORDER BY e.created_at LIMIT 1), '')`,
			workspaceID, now, f.createdAt.Add(24*time.Hour), f.trialEndsAt).
			Scan(&f.pausedUntil, &f.paidAt, &f.activated, &f.importStarted, &f.migrationRequested, &f.kbImported, &f.articles,
				&f.seenAfterDayOne, &f.replies, &f.agents, &f.savedReplies, &f.aiKeyDraftsOff, &f.remindedThreeDays, &f.forwardingAddress)
	})
	if err != nil {
		return nil, fmt.Errorf("read trial email facts: %w", err)
	}
	if !found {
		return nil, nil
	}
	f.kbImported = f.kbImported && f.articles > 0
	state, _, err := s.store.EmailSetupState(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	f.emailWorking = state == channels.StateWorking
	f.planComplete = func() (bool, error) {
		progress, err := s.store.SetupProgress(ctx, workspaceID, now, store.SetupOptions{})
		return progress.Complete, err
	}
	return f, nil
}

// paid is true once the workspace paid (a paid milestone) or holds a plan: not the trial, and not none (a
// trial that ended unpaid).
func (f *facts) paid() bool {
	return f.paidAt != nil || (f.plan != "" && f.plan != domain.PlanTrial && f.plan != domain.PlanNone)
}

// dueAt is when key is due for the workspace; false when it never is.
func (f *facts) dueAt(key string) (time.Time, bool) {
	day := func(n int) time.Time { return f.createdAt.Add(time.Duration(n) * 24 * time.Hour) }
	fromEnd := func(days int) (time.Time, bool) {
		if f.trialEndsAt == nil {
			return time.Time{}, false
		}
		return f.trialEndsAt.Add(time.Duration(days) * 24 * time.Hour), true
	}
	switch key {
	case KeyE0:
		at := f.createdAt.Add(welcomeWait)
		if f.answers.AnsweredAt != nil && f.answers.AnsweredAt.Before(at) {
			at = *f.answers.AnsweredAt
		}
		return at, true
	case KeyE1, KeyP1:
		return day(1), true
	case KeyE2:
		return day(2), true
	case KeyP3:
		return day(3), true
	case KeyE3:
		return day(4), true
	case KeyE4:
		return day(5), true
	case KeyE5, KeyP7:
		return day(7), true
	case KeyE6:
		return fromEnd(-5)
	case KeyE7:
		return fromEnd(-2)
	case KeyE8:
		return fromEnd(0)
	case KeyE9:
		return fromEnd(7)
	case KeyPaidTwoWeeks:
		if f.paidAt == nil {
			return time.Time{}, false
		}
		return f.paidAt.Add(14 * 24 * time.Hour), true
	}
	return time.Time{}, false
}

// due is true while key is inside its window.
func (f *facts) due(key string, now time.Time) bool {
	at, ok := f.dueAt(key)
	return ok && !now.Before(at) && now.Before(at.Add(window))
}

// choose is the email a pass sends now, or "": the first due key whose condition holds, unless the workspace
// is paused, had an email in the last day, or has nobody to write to.
func (s *Service) choose(ctx context.Context, f *facts, now time.Time) string {
	if f.recipient == nil || f.pausedUntil != nil {
		return ""
	}
	for _, key := range Keys {
		if key == KeyE3 || f.rows[key] != "" || !f.due(key, now) {
			continue
		}
		if ok, err := s.allowed(f, key); err != nil {
			s.config.Logger.Error("trial email condition", "workspace_id", f.id, "key", key, "error", err)
		} else if ok {
			return key
		}
	}
	return ""
}

// allowed is key's condition (the table in docs/internals/lifecycle-emails.md). A paid workspace gets only the
// email two weeks after paying; a person who turned the emails off gets only E7.
func (s *Service) allowed(f *facts, key string) (bool, error) {
	if f.recipient.off && key != KeyE7 {
		return false, nil
	}
	if key == KeyPaidTwoWeeks {
		return f.paidAt != nil, nil
	}
	if f.paid() {
		return false, nil
	}
	tool := ""
	if f.answers.CurrentTool != nil {
		tool = *f.answers.CurrentTool
	}
	switch key {
	case KeyE0:
		return true, nil
	case KeyE1:
		return !f.importStarted && !f.migrationRequested && (tool == "freshdesk" || tool == "helpscout"), nil
	case KeyE2:
		return !f.emailWorking, nil
	case KeyE4:
		return !f.seenAfterDayOne, nil
	case KeyE5:
		feature, _, _ := nextFeature(f)
		return f.activated && feature != "", nil
	case KeyE6:
		left, known := s.foundingLeft()
		return f.answers.AgentCount != nil && f.answers.RenewalMonth != nil && *f.answers.AgentCount <= domain.FoundingSlots && known && left > 0, nil
	case KeyE7:
		return !f.remindedThreeDays, nil
	case KeyE8, KeyE9:
		return true, nil
	case KeyP1, KeyP3, KeyP7:
		complete, err := f.planComplete()
		return !complete, err
	}
	return false, nil
}

func (s *Service) foundingLeft() (int, bool) {
	if s.config.Founding == nil {
		return 0, false
	}
	return s.config.Founding()
}

// nextFeature is E5's one next feature from the workspace's data: AI drafts with its own key, inviting a
// teammate, or saved replies; "" when none fits.
func nextFeature(f *facts) (feature, why, path string) {
	switch {
	case f.aiKeyDraftsOff:
		return "AI drafts with your own key", "Your AI key is set; drafts would have an answer waiting on every new email.", "/settings/ai"
	case f.answers.AgentCount != nil && *f.answers.AgentCount > 1 && f.agents < 2:
		return "invite a teammate", "You said your team has more people; answers go faster when they are here.", "/setup/invite"
	case f.replies >= 10 && f.savedReplies == 0:
		return "saved replies", "You have written the same kind of answer more than once; save it and use it in one click.", "/setup/saved_replies"
	}
	return "", "", ""
}
