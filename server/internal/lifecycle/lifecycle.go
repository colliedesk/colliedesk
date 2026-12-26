// Package lifecycle sends the trial email sequence of a cloud sign-up (#242, docs/internals/lifecycle-emails.md):
// E0 to E9 over the trial and a week after it, the setup plan reminders P1, P3 and P7, and one email two weeks
// after the first payment. Each email goes at most once per workspace (lifecycle_emails), at most one a day,
// only while its condition holds and inside its window; E3 is only ever drafted for an operator. It also sends
// the setup step funnel events (TrackSteps) and answers the operator console's Trials screen.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
	"github.com/jackc/pgx/v5"
)

// Timing of the sequence.
const (
	// window is how long an email stays due; past it, it is skipped, never sent late.
	window = 72 * time.Hour
	// dailyGap is the least time between two emails to one workspace: at most one a day.
	dailyGap = 20 * time.Hour
	// welcomeWait is how long E0 waits for the About your team answers.
	welcomeWait = 30 * time.Minute
	// ReplyPause is how long a reply from the team pauses the automatic emails.
	ReplyPause = 48 * time.Hour
	// claimFor is how long a claim holds: one older was left by a server that stopped between claiming and
	// settling, and the next pass takes it back (a draft becomes a draft again).
	claimFor = 10 * time.Minute
	// followFor is how long after the trial ends a workspace stays in the sequence (E9 plus its window).
	followFor = 8 * 24 * time.Hour
)

// ErrNoMailer means a send was asked for on a server whose trial emails cannot send: no lifecycle.from or
// no outbound mail.
var ErrNoMailer = errors.New("trial emails need lifecycle.from and outbound email (SMTP_HOST, MAIL_FROM_DOMAIN)")

// ErrNotDrafted means the email asked for is not a draft (sent, discarded or never drafted).
var ErrNotDrafted = errors.New("the email is not a draft")

// ErrNotFound means the workspace is not a cloud sign-up's.
var ErrNotFound = errors.New("not a cloud sign-up")

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

// Funnel takes one funnel event (the shape of httpapi.FunnelRecorder and telemetry.Funnel).
type Funnel interface {
	Record(event, workspaceID string, properties map[string]any)
}

// Config wires a Service. Without Mailer or From the service sends nothing but still reads (the operator
// console) and tracks the setup steps.
type Config struct {
	DB *database.DB
	// Store, when set, is the server's store with the channel types it runs: without them no email step can be
	// read, and every workspace looks as if it had no mailbox (E2, the plan reminders and the step events).
	Store  *store.Store
	Mailer Mailer
	// From is the sender, a person's address with a name ("Chinh <chinh@colliedesk.com>", setting
	// lifecycle.from); ReplyTo, when set, is where answers go (lifecycle.reply_to), else From.
	From, ReplyTo string
	// ReplyWorkspace is the slug of the Colliedesk workspace whose inbox receives the answers
	// (lifecycle.reply_workspace): an email in it from a recipient pauses that recipient's workspace.
	ReplyWorkspace string
	// Origin is the web address of the app; links go to each workspace's own host (HelpCenterDomain).
	Origin, HelpCenterDomain string
	// Founding says how many Founding places are left, and whether that is known (GET /api/v1/founding).
	Founding func() (left int, known bool)
	Funnel   Funnel
	// Since, when set (lifecycle.since), is the first sign-up time in the sequence and the step events;
	// unset, the moment the migration that added them ran (lifecycle_start).
	Since *time.Time
	// Now overrides the clock (tests and collie lifecycle run --now).
	Now    func() time.Time
	Logger *slog.Logger
}

// Service runs the sequence.
type Service struct {
	config Config
	store  *store.Store
	from   *mail.Address
}

// New returns a Service. A From that is not an address leaves it unable to send.
func New(config Config) *Service {
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	s := &Service{config: config}
	switch {
	case config.Store != nil:
		s.store = config.Store
	case config.DB != nil:
		s.store = store.NewWithDB(config.DB)
	}
	if from, err := mail.ParseAddress(strings.TrimSpace(config.From)); err == nil {
		s.from = from
	}
	return s
}

// CanSend reports whether the service can send: a sender address and a relay.
func (s *Service) CanSend() bool { return s.from != nil && s.config.Mailer != nil }

// Run passes now and then every interval until ctx ends: the emails when the service can send, the
// setup step funnel events when a funnel is configured.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if s.CanSend() {
			if sent, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
				s.config.Logger.Error("trial emails", "error", err)
			} else if sent > 0 {
				s.config.Logger.Info("trial emails", "sent", sent)
			}
		}
		if s.config.Funnel != nil {
			if _, err := s.TrackSteps(ctx); err != nil && ctx.Err() == nil {
				s.config.Logger.Error("setup step events", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce sends every email due now that has not been sent, at most one per workspace, drafts E3 where it
// is due, and says how many went out. A pass that fails for one workspace logs it and goes on.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	if !s.CanSend() {
		return 0, ErrNoMailer
	}
	now := s.config.Now().UTC()
	if err := s.pauseOnReplies(ctx, now); err != nil {
		s.config.Logger.Error("trial emails: reading replies", "error", err)
	}
	ids, err := s.candidates(ctx, now, followFor)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, id := range ids {
		ok, err := s.pass(ctx, id, now)
		if err != nil {
			s.config.Logger.Error("trial email", "workspace_id", id, "error", err)
		}
		if ok {
			sent++
		}
	}
	return sent, nil
}

// sinceSQL is the first sign-up time in the sequence: $3, else the moment lifecycle_start holds.
const sinceSQL = `COALESCE($3::timestamptz, (SELECT since FROM lifecycle_start))`

// candidates are the cloud sign-ups still in the sequence: their trial not over for more than after, or
// paid within the last 17 days (the email two weeks after the first payment).
func (s *Service) candidates(ctx context.Context, now time.Time, after time.Duration) ([]string, error) {
	var ids []string
	err := s.config.DB.Privileged(ctx, database.PrivilegeLifecycleEmail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT w.id::text FROM workspaces w JOIN workspace_onboarding o ON o.workspace_id=w.id AND o.cloud_signup
			WHERE w.created_at >= `+sinceSQL+` AND ((w.trial_ends_at IS NOT NULL AND w.trial_ends_at > $1)
				OR EXISTS (SELECT 1 FROM workspace_events e WHERE e.workspace_id=w.id AND e.kind='paid' AND e.at > $2))
			ORDER BY w.created_at`, now.Add(-after), now.Add(-17*24*time.Hour), s.config.Since)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list trial email workspaces: %w", err)
	}
	return ids, nil
}

// pass looks at one workspace: it drafts E3 when due, then sends the first email that is due and allowed.
func (s *Service) pass(ctx context.Context, workspaceID string, now time.Time) (bool, error) {
	if err := s.releaseStaleClaims(ctx, workspaceID, now); err != nil {
		return false, err
	}
	f, err := s.facts(ctx, workspaceID, now)
	if err != nil || f == nil {
		return false, err
	}
	if f.due(KeyE3, now) && f.rows[KeyE3] == "" && f.recipient != nil && !f.recipient.off && !f.paid() {
		if err := s.draftE3(ctx, f, now); err != nil {
			s.config.Logger.Error("trial email draft", "workspace_id", workspaceID, "error", err)
		}
	}
	key := s.choose(ctx, f, now)
	if key == "" {
		return false, nil
	}
	subject, body, ok := s.text(ctx, key, f, now)
	if !ok {
		return false, nil
	}
	claimed, err := s.claim(ctx, f, key, now)
	if err != nil || !claimed {
		return false, err
	}
	return s.deliver(ctx, f, key, subject, body, now, false), nil
}

// releaseStaleClaims takes back the claims older than claimFor: a claimed email is forgotten (its window may
// still let it go), a claimed draft (it keeps its body) is a draft again.
func (s *Service) releaseStaleClaims(ctx context.Context, workspaceID string, now time.Time) error {
	return s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('lifecycle:'||$1,0))`, workspaceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lifecycle_emails SET status='drafted', updated_at=$2
			WHERE workspace_id=$1 AND status='claimed' AND body IS NOT NULL AND updated_at <= $3`, workspaceID, now, now.Add(-claimFor)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM lifecycle_emails WHERE workspace_id=$1 AND status='claimed' AND body IS NULL AND updated_at <= $2`,
			workspaceID, now.Add(-claimFor))
		return err
	})
}

// claim records that this pass sends key, unless another pass did, or an email went to the workspace in the
// last day. One workspace's claims take its advisory lock, so two servers cannot both send that day.
func (s *Service) claim(ctx context.Context, f *facts, key string, now time.Time) (bool, error) {
	claimed := false
	err := s.config.DB.InWorkspace(ctx, f.id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('lifecycle:'||$1,0))`, f.id); err != nil {
			return err
		}
		var recent bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lifecycle_emails WHERE workspace_id=$1
			AND ((status='sent' AND sent_at > $2) OR (status='claimed' AND updated_at > $3)))`, f.id, now.Add(-dailyGap), now.Add(-claimFor)).Scan(&recent); err != nil {
			return err
		}
		if recent {
			return nil
		}
		tag, err := tx.Exec(ctx, `INSERT INTO lifecycle_emails(workspace_id,email_key,status,agent_id,created_at,updated_at)
			VALUES($1,$2,'claimed',$3,$4,$4) ON CONFLICT DO NOTHING`, f.id, key, f.recipient.id, now)
		claimed = err == nil && tag.RowsAffected() == 1
		return err
	})
	if err != nil {
		return false, fmt.Errorf("claim trial email %s: %w", key, err)
	}
	return claimed, nil
}

// deliver sends a claimed (or, for a draft, drafted) email and settles its row: sent, or rejected for good
// when the relay refuses the address. A failure that may pass gives the claim back (a draft stays a draft).
func (s *Service) deliver(ctx context.Context, f *facts, key, subject, body string, now time.Time, draft bool) bool {
	ctx = context.WithoutCancel(ctx)
	status := "sent"
	message, err := s.compose(f, key, subject, body, now)
	if err == nil {
		err = s.config.Mailer.Send(ctx, f.id, s.from.Address, []string{f.recipient.email}, message)
	}
	switch {
	case err == nil:
	case email.IsPermanent(err) || message == nil:
		s.config.Logger.Warn("trial email rejected for good", "workspace_id", f.id, "key", key, "error", err)
		status = "rejected"
	default:
		s.config.Logger.Error("trial email not sent, will retry", "workspace_id", f.id, "key", key, "error", err)
		if !draft {
			s.settle(ctx, f.id, key, "", "", "", now)
		}
		return false
	}
	if draft {
		s.settle(ctx, f.id, key, status, subject, body, now)
	} else {
		s.settle(ctx, f.id, key, status, "", "", now)
	}
	return status == "sent"
}

// settle records how a claim ended; an empty status deletes the claim. A draft keeps its text.
func (s *Service) settle(ctx context.Context, workspaceID, key, status, subject, body string, now time.Time) {
	err := s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if status == "" {
			_, err := tx.Exec(ctx, `DELETE FROM lifecycle_emails WHERE workspace_id=$1 AND email_key=$2 AND status='claimed'`, workspaceID, key)
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE lifecycle_emails SET status=$3::text, updated_at=$4::timestamptz, sent_at=CASE WHEN $3::text='sent' THEN $4::timestamptz END,
			subject=COALESCE(NULLIF($5,''),subject), body=COALESCE(NULLIF($6,''),body) WHERE workspace_id=$1 AND email_key=$2`,
			workspaceID, key, status, now, subject, body)
		return err
	})
	if err != nil {
		s.config.Logger.Error("trial email claim not settled", "workspace_id", workspaceID, "key", key, "error", err)
	}
}

func (s *Service) compose(f *facts, key, subject, body string, now time.Time) ([]byte, error) {
	id, err := email.NewMessageID(s.from.Address[strings.LastIndex(s.from.Address, "@")+1:])
	if err != nil {
		return nil, err
	}
	replyTo := strings.TrimSpace(s.config.ReplyTo)
	if replyTo == "" {
		replyTo = s.from.Address
	}
	if parsed, err := mail.ParseAddress(replyTo); err == nil {
		replyTo = parsed.Address
	}
	unsubscribe := ""
	if unsubscribes[key] {
		unsubscribe = s.origin(f) + "/settings/account#trial-emails"
	}
	return email.Compose(email.Outgoing{FromName: s.from.Name, FromAddress: s.from.Address, ReplyTo: replyTo, ToName: f.recipient.name,
		ToAddress: f.recipient.email, Subject: subject, Body: body, MessageID: id, Date: now.Truncate(time.Second), Standalone: true,
		Unsubscribe: unsubscribe})
}

func (s *Service) origin(f *facts) string {
	return workspacehost.Origin(s.config.Origin, s.config.HelpCenterDomain, f.slug)
}
