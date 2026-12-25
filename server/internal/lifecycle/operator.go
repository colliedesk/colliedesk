package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/jackc/pgx/v5"
)

// Email is one trial email as the operator console lists it.
type Email struct {
	WorkspaceID   string     `json:"workspace_id"`
	WorkspaceName string     `json:"workspace_name"`
	WorkspaceSlug string     `json:"workspace_slug"`
	Key           string     `json:"key"`
	Status        string     `json:"status"`
	ToName        *string    `json:"to_name"`
	ToEmail       *string    `json:"to_email"`
	Subject       *string    `json:"subject"`
	Body          *string    `json:"body"`
	CreatedAt     time.Time  `json:"created_at"`
	SentAt        *time.Time `json:"sent_at"`
}

// TrialEmail is one email of a trial in the list: its key, status and time.
type TrialEmail struct {
	Key    string    `json:"key"`
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

// Trial is one cloud sign-up in the sequence, as the Trials screen lists it.
type Trial struct {
	WorkspaceID string       `json:"workspace_id"`
	Name        string       `json:"name"`
	Slug        string       `json:"slug"`
	SignedUpAt  time.Time    `json:"signed_up_at"`
	Plan        string       `json:"plan"`
	TrialEndsAt *time.Time   `json:"trial_ends_at"`
	Internal    bool         `json:"internal"`
	ActivatedAt *time.Time   `json:"activated_at"`
	PausedUntil *time.Time   `json:"paused_until"`
	Emails      []TrialEmail `json:"emails"`
}

// Week is one sign-up week of the activation report.
type Week struct {
	WeekStart        string   `json:"week_start"`
	Signups          int      `json:"signups"`
	ActivatedIn7Days int      `json:"activated_within_7_days"`
	ShareIn7Days     *float64 `json:"share_within_7_days"`
	MedianHours      *float64 `json:"median_hours_to_activation"`
}

// Report is the activation report from one date to another (UTC, both included).
type Report struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Weeks []Week `json:"weeks"`
}

// internalSignup is true for a workspace whose signed_up milestone says the sign-up was internal.
const internalSignup = `COALESCE((SELECT (e.detail->>'internal')::boolean FROM workspace_events e WHERE e.workspace_id=w.id AND e.kind='signed_up' LIMIT 1), false)`

// Trials lists the cloud sign-ups in the sequence, newest first, with their emails. The plan is read from the
// stored billing state, the same for every server: "trial" until a subscription is active.
func (s *Service) Trials(ctx context.Context, limit int) ([]Trial, error) {
	now := s.config.Now().UTC()
	trials := []Trial{}
	err := s.config.DB.Privileged(ctx, database.PrivilegeLifecycleEmail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT w.id::text, w.name, w.slug, w.created_at, w.trial_ends_at, `+internalSignup+`,
			(SELECT min(at) FROM workspace_events e WHERE e.workspace_id=w.id AND e.kind='activated'),
			(SELECT p.paused_until FROM lifecycle_pauses p WHERE p.workspace_id=w.id AND p.paused_until > $1),
			EXISTS (SELECT 1 FROM workspace_events e WHERE e.workspace_id=w.id AND e.kind='paid')
			FROM workspaces w JOIN workspace_onboarding o ON o.workspace_id=w.id AND o.cloud_signup
			WHERE w.trial_ends_at IS NULL OR w.trial_ends_at > $2
			ORDER BY w.created_at DESC, w.id LIMIT $3`, now, now.Add(-followFor), limit)
		if err != nil {
			return err
		}
		for rows.Next() {
			var t Trial
			var paid bool
			if err := rows.Scan(&t.WorkspaceID, &t.Name, &t.Slug, &t.SignedUpAt, &t.TrialEndsAt, &t.Internal, &t.ActivatedAt, &t.PausedUntil, &paid); err != nil {
				return err
			}
			t.Plan = "trial"
			if paid {
				t.Plan = "paid"
			}
			t.Emails = []TrialEmail{}
			trials = append(trials, t)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		index := map[string]int{}
		ids := make([]string, len(trials))
		for i, t := range trials {
			index[t.WorkspaceID], ids[i] = i, t.WorkspaceID
		}
		emails, err := tx.Query(ctx, `SELECT workspace_id::text, email_key, status, COALESCE(sent_at, created_at) FROM lifecycle_emails
			WHERE workspace_id = ANY($1::uuid[]) AND status <> 'claimed' ORDER BY 4, 2`, ids)
		if err != nil {
			return err
		}
		for emails.Next() {
			var id string
			var e TrialEmail
			if err := emails.Scan(&id, &e.Key, &e.Status, &e.At); err != nil {
				return err
			}
			trials[index[id]].Emails = append(trials[index[id]].Emails, e)
		}
		return emails.Err()
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list trials: %w", err)
	}
	for i := range trials {
		trials[i].SignedUpAt = trials[i].SignedUpAt.UTC()
	}
	return trials, nil
}

// Activation is the activation report of the cloud sign-ups from one day to another (UTC, both included),
// by the Monday of the week they signed up. Internal sign-ups are left out.
func (s *Service) Activation(ctx context.Context, from, to time.Time) (Report, error) {
	report := Report{From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), Weeks: []Week{}}
	err := s.config.DB.Privileged(ctx, database.PrivilegeLifecycleEmail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH s AS (
				SELECT w.created_at AS signed_up_at,
					(SELECT min(at) FROM workspace_events e WHERE e.workspace_id=w.id AND e.kind='activated') AS activated_at
				FROM workspaces w JOIN workspace_onboarding o ON o.workspace_id=w.id AND o.cloud_signup
				WHERE w.created_at >= $1 AND w.created_at < $2 AND NOT `+internalSignup+`)
			SELECT to_char(date_trunc('week', signed_up_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD'), count(*)::int,
				(count(*) FILTER (WHERE activated_at <= signed_up_at + interval '7 days'))::int,
				percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM activated_at - signed_up_at) / 3600)
					FILTER (WHERE activated_at IS NOT NULL)
			FROM s GROUP BY 1 ORDER BY 1`, from, to.AddDate(0, 0, 1))
		if err != nil {
			return err
		}
		for rows.Next() {
			var week Week
			if err := rows.Scan(&week.WeekStart, &week.Signups, &week.ActivatedIn7Days, &week.MedianHours); err != nil {
				return err
			}
			if week.Signups > 0 {
				share := float64(week.ActivatedIn7Days) / float64(week.Signups)
				week.ShareIn7Days = &share
			}
			report.Weeks = append(report.Weeks, week)
		}
		return rows.Err()
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return Report{}, fmt.Errorf("activation report: %w", err)
	}
	return report, nil
}

// Emails lists the trial emails, newest first; status and workspaceID narrow them when set.
func (s *Service) Emails(ctx context.Context, status, workspaceID string, limit int) ([]Email, error) {
	list := []Email{}
	err := s.config.DB.Privileged(ctx, database.PrivilegeLifecycleEmail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT l.workspace_id::text, w.name, w.slug, l.email_key, l.status,
			CASE WHEN l.body IS NOT NULL THEN NULLIF(a.display_name,'') END, CASE WHEN l.body IS NOT NULL THEN a.email END,
			l.subject, l.body, l.created_at, l.sent_at
			FROM lifecycle_emails l JOIN workspaces w ON w.id=l.workspace_id
			LEFT JOIN agents a ON a.workspace_id=l.workspace_id AND a.id=l.agent_id
			WHERE l.status <> 'claimed' AND ($1 = '' OR l.status = $1) AND ($2 = '' OR l.workspace_id::text = $2)
			ORDER BY COALESCE(l.sent_at, l.created_at) DESC, l.email_key LIMIT $3`, status, workspaceID, limit)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanEmail)
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list trial emails: %w", err)
	}
	return list, nil
}

func scanEmail(row pgx.CollectableRow) (Email, error) {
	var e Email
	err := row.Scan(&e.WorkspaceID, &e.WorkspaceName, &e.WorkspaceSlug, &e.Key, &e.Status, &e.ToName, &e.ToEmail, &e.Subject, &e.Body, &e.CreatedAt, &e.SentAt)
	e.CreatedAt = e.CreatedAt.UTC()
	if e.SentAt != nil {
		at := e.SentAt.UTC()
		e.SentAt = &at
	}
	return e, err
}

// cloudSignup checks that the workspace is a cloud sign-up's.
func cloudSignup(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workspace_onboarding WHERE workspace_id=$1 AND cloud_signup)`, workspaceID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func (s *Service) email(ctx context.Context, tx pgx.Tx, workspaceID, key string) (Email, error) {
	rows, err := tx.Query(ctx, `SELECT l.workspace_id::text, w.name, w.slug, l.email_key, l.status,
			CASE WHEN l.body IS NOT NULL THEN NULLIF(a.display_name,'') END, CASE WHEN l.body IS NOT NULL THEN a.email END,
			l.subject, l.body, l.created_at, l.sent_at
		FROM lifecycle_emails l JOIN workspaces w ON w.id=l.workspace_id
			LEFT JOIN agents a ON a.workspace_id=l.workspace_id AND a.id=l.agent_id WHERE l.workspace_id=$1 AND l.email_key=$2`, workspaceID, key)
	if err != nil {
		return Email{}, err
	}
	found, err := pgx.CollectExactlyOneRow(rows, scanEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		return Email{}, ErrNotDrafted
	}
	return found, err
}

// SendDraft sends a drafted email (E3) with the operator's subject and body when given, else as drafted. It
// counts as the workspace's email of the day. A draft that cannot go out stays a draft.
func (s *Service) SendDraft(ctx context.Context, workspaceID, key, subject, body string) (Email, error) {
	if !s.CanSend() {
		return Email{}, ErrNoMailer
	}
	now := s.config.Now().UTC()
	if err := s.releaseStaleClaims(ctx, workspaceID, now); err != nil {
		return Email{}, err
	}
	f, err := s.facts(ctx, workspaceID, now)
	if err != nil {
		return Email{}, err
	}
	if f == nil {
		return Email{}, ErrNotFound
	}
	var draft Email
	err = s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('lifecycle:'||$1,0))`, workspaceID); err != nil {
			return err
		}
		var err error
		if draft, err = s.email(ctx, tx, workspaceID, key); err != nil {
			return err
		}
		if draft.Status != "drafted" {
			return ErrNotDrafted
		}
		// Taken while it is sent, so a second send waits and then finds it sent.
		_, err = tx.Exec(ctx, `UPDATE lifecycle_emails SET status='claimed', updated_at=$3 WHERE workspace_id=$1 AND email_key=$2`, workspaceID, key, now)
		return err
	})
	if err != nil {
		return Email{}, err
	}
	if subject == "" && draft.Subject != nil {
		subject = *draft.Subject
	}
	if body == "" && draft.Body != nil {
		body = *draft.Body
	}
	if f.recipient == nil || f.recipient.off || f.paid() {
		s.settle(ctx, workspaceID, key, "drafted", "", "", now)
		return Email{}, ErrNotSendable
	}
	if !s.deliver(ctx, f, key, subject, body, now, true) {
		var status string
		_ = s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT status FROM lifecycle_emails WHERE workspace_id=$1 AND email_key=$2`, workspaceID, key).Scan(&status)
		})
		if status == "claimed" {
			s.settle(ctx, workspaceID, key, "drafted", "", "", now)
			return Email{}, ErrSendFailed
		}
	}
	var sent Email
	err = s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		sent, err = s.email(ctx, tx, workspaceID, key)
		return err
	})
	return sent, err
}

// ErrNotSendable means the draft's workspace gets no more trial emails: it paid, its recipient turned them
// off, or nobody is left to write to. It stays a draft; discard it.
var ErrNotSendable = errors.New("the workspace gets no more trial emails")

// ErrSendFailed means the relay did not take a draft; it stays a draft.
var ErrSendFailed = errors.New("the mail relay did not take the email")

// Discard drops a drafted email for good: it is kept as discarded and never drafted again.
func (s *Service) Discard(ctx context.Context, workspaceID, key string) (Email, error) {
	now := s.config.Now().UTC()
	var out Email
	err := s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := cloudSignup(ctx, tx, workspaceID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE lifecycle_emails SET status='discarded', updated_at=$3 WHERE workspace_id=$1 AND email_key=$2 AND status='drafted'`,
			workspaceID, key, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotDrafted
		}
		out, err = s.email(ctx, tx, workspaceID, key)
		return err
	})
	return out, err
}

// Pause stops the automatic emails of a workspace until now plus for; a pause already running is replaced.
func (s *Service) Pause(ctx context.Context, workspaceID string, length time.Duration, reason string) (time.Time, error) {
	until := s.config.Now().UTC().Add(length).Truncate(time.Second)
	err := s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := cloudSignup(ctx, tx, workspaceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO lifecycle_pauses(workspace_id,paused_until,reason,created_at) VALUES($1,$2,$3,$4)
			ON CONFLICT (workspace_id) DO UPDATE SET paused_until=EXCLUDED.paused_until, reason=EXCLUDED.reason, created_at=EXCLUDED.created_at`,
			workspaceID, until, reason, s.config.Now().UTC())
		return err
	})
	return until, err
}

// Resume ends a workspace's pause; a workspace that is not paused stays as it is.
func (s *Service) Resume(ctx context.Context, workspaceID string) error {
	return s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := cloudSignup(ctx, tx, workspaceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM lifecycle_pauses WHERE workspace_id=$1`, workspaceID)
		return err
	})
}

// pauseOnReplies pauses, for 48 hours from the reply, every workspace in the sequence whose recipient wrote to
// the reply workspace (lifecycle.reply_workspace) since that workspace's last email. Only the sender's address
// and the time are read there; nothing of the message is copied.
func (s *Service) pauseOnReplies(ctx context.Context, now time.Time) error {
	if s.config.ReplyWorkspace == "" {
		return nil
	}
	return s.config.DB.Privileged(ctx, database.PrivilegeLifecycleEmail, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH replies AS (
				SELECT lower(m.email_meta->>'from') AS sender, max(m.created_at) AS at
				FROM messages m JOIN workspaces r ON r.id=m.workspace_id AND r.slug=$1
				WHERE m.kind='incoming' AND m.origin IS NULL AND m.created_at > $2
				GROUP BY 1),
			hit AS (
				SELECT l.workspace_id, max(r.at) AS at
				FROM lifecycle_emails l JOIN agents a ON a.workspace_id=l.workspace_id AND a.id=l.agent_id
				JOIN replies r ON r.sender=lower(a.email) AND r.at > l.sent_at
				WHERE l.status='sent'
				GROUP BY 1)
			INSERT INTO lifecycle_pauses(workspace_id,paused_until,reason,created_at)
			SELECT workspace_id, at + $3::interval, 'reply', $4 FROM hit WHERE at + $3::interval > $4
			ON CONFLICT (workspace_id) DO UPDATE SET paused_until=GREATEST(lifecycle_pauses.paused_until, EXCLUDED.paused_until), reason='reply'`,
			s.config.ReplyWorkspace, now.Add(-ReplyPause), fmt.Sprintf("%d seconds", int(ReplyPause.Seconds())), now)
		return err
	})
}
