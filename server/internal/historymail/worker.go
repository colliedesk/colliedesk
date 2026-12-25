package historymail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
)

// The three emails, each once per recipient and key: the history is ready (key: the import's source),
// the old help desk renews within a week (key: the date), and the paid plan renews within three days
// (key: the period's end).
const (
	kindHistoryReady   = "history_ready"
	kindOldDeskRenewal = "old_desk_renewal"
	kindPlanRenewal    = "plan_renewal"

	// historyReadyWithin is how long after the history was ready its email still goes: a server that was
	// down does not tell old news.
	historyReadyWithin = 24 * time.Hour
	oldDeskLeadDays    = 7
	planLead           = 3 * 24 * time.Hour
)

// ErrNoMailer means a pass was asked for on a server that cannot send mail.
var ErrNoMailer = errors.New("history emails need outbound email (set SMTP_HOST and MAIL_FROM_DOMAIN)")

// Mailer hands one composed message of a workspace to the mail relay; a sandbox sends none.
type Mailer = mailgate.Mailer

// Config wires a Service.
type Config struct {
	DB     *database.DB
	Mailer Mailer
	// From is the platform sender address, for example noreply@MAIL_FROM_DOMAIN.
	From, ReplyTo    string
	Origin           string
	HelpCenterDomain string
	// Billing is whether this server sells plans: without it there is no plan to renew and no workspace
	// locks.
	Billing bool
	// Now overrides the clock (tests).
	Now    func() time.Time
	Logger *slog.Logger
}

// Service sends the history emails.
type Service struct{ config Config }

// New returns a Service; Now defaults to the system clock and Logger to slog.Default.
func New(config Config) *Service {
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Service{config: config}
}

// RunOnce sends every email that is due and has not been sent, and says how many went out. A pass that
// fails for one workspace logs it and goes on with the rest.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	if s.config.Mailer == nil || s.config.From == "" {
		return 0, ErrNoMailer
	}
	now := s.config.Now().UTC()
	ids, err := s.candidates(ctx, now)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, id := range ids {
		count, err := s.mailWorkspace(ctx, id, now)
		sent += count
		if err != nil {
			s.config.Logger.Error("history email", "workspace_id", id, "error", err)
		}
	}
	return sent, nil
}

// Run sends what is due now and then every interval, until ctx ends; also, when set, runs with each
// pass (the operator's missed subscription notices).
func (s *Service) Run(ctx context.Context, every time.Duration, also func(context.Context)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if sent, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			s.config.Logger.Error("history emails", "error", err)
		} else if sent > 0 {
			s.config.Logger.Info("history emails", "sent", sent)
		}
		if also != nil {
			also(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// candidates are the workspaces where an email may be due; each is checked in its own scope.
func (s *Service) candidates(ctx context.Context, now time.Time) ([]string, error) {
	var ids []string
	err := s.config.DB.Privileged(ctx, database.PrivilegeResultsHistoryMail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text FROM kb_import_reads WHERE read_at > $1::timestamptz - interval '7 days'
			UNION SELECT workspace_id::text FROM results_history_settings WHERE old_desk_cancelled_at IS NULL
				AND old_desk_renews_on BETWEEN ($1::timestamptz - interval '2 days')::date AND ($1::timestamptz + interval '9 days')::date
			UNION SELECT workspace_id::text FROM workspace_billing WHERE $2 AND status='active' AND NOT cancel_at_period_end
				AND current_period_end > $1 AND current_period_end <= $3`, now, s.config.Billing, now.Add(planLead))
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list workspaces with history emails due: %w", err)
	}
	return ids, nil
}

type recipient struct{ id, email string }

// due is one email of one workspace, with the recipients this pass claimed.
type due struct {
	workspaceID, slug string
	kind, key         string
	subject, body     string
	recipients        []recipient
}

// mailWorkspace claims, for each recipient who has not had an email due now, the right to send it, then
// sends. The claim is committed first: two servers claiming at once cannot both win.
func (s *Service) mailWorkspace(ctx context.Context, workspaceID string, now time.Time) (int, error) {
	var emails []due
	err := s.config.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		emails = nil
		if s.config.Billing {
			access, err := store.WorkspaceAccess(ctx, tx, workspaceID, now)
			if err != nil || access.Locked {
				return err
			}
		}
		var w workspace
		if err := tx.QueryRow(ctx, `SELECT name, slug, timezone FROM workspaces WHERE id=$1`, workspaceID).Scan(&w.name, &w.slug, &w.timezone); err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		w.id = workspaceID
		w.url = workspacehost.Origin(s.config.Origin, s.config.HelpCenterDomain, w.slug)
		checks := []func(context.Context, pgx.Tx, workspace, time.Time) (*due, error){s.historyReady, s.oldDeskRenewal}
		if s.config.Billing {
			checks = append(checks, s.planRenewal)
		}
		for _, check := range checks {
			found, err := check(ctx, tx, w, now)
			if err != nil {
				return err
			}
			if found == nil {
				continue
			}
			found.workspaceID, found.slug = workspaceID, w.slug
			if err := claim(ctx, tx, found, now); err != nil {
				return err
			}
			if len(found.recipients) > 0 {
				emails = append(emails, *found)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, mail := range emails {
		for _, to := range mail.recipients {
			if s.send(ctx, mail, to, now) {
				sent++
			}
		}
	}
	return sent, nil
}

type workspace struct{ id, name, slug, timezone, url string }

// permissions is who gets each kind: those who share the results, or who pay.
var permissions = map[string]string{kindHistoryReady: "results:share", kindOldDeskRenewal: "results:share", kindPlanRenewal: "billing:manage"}

func claim(ctx context.Context, tx pgx.Tx, mail *due, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT a.id::text, lower(a.email) FROM agents a WHERE a.workspace_id=$1 AND `+store.HoldsPermission("$2")+`
		AND a.deactivated_at IS NULL ORDER BY 2`, mail.workspaceID, permissions[mail.kind])
	if err != nil {
		return fmt.Errorf("read the recipients: %w", err)
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (recipient, error) {
		var r recipient
		return r, row.Scan(&r.id, &r.email)
	})
	if err != nil {
		return fmt.Errorf("read the recipients: %w", err)
	}
	for _, to := range all {
		tag, err := tx.Exec(ctx, `INSERT INTO results_history_emails(workspace_id,agent_id,kind,key,status,updated_at) VALUES($1,$2,$3,$4,'claimed',$5)
			ON CONFLICT DO NOTHING`, mail.workspaceID, to.id, mail.kind, mail.key, now)
		if err != nil {
			return fmt.Errorf("claim the email: %w", err)
		}
		if tag.RowsAffected() == 1 {
			mail.recipients = append(mail.recipients, to)
		}
	}
	return nil
}

// historyReady is due once every part is worked out and one of them has a number, within a day of then.
func (s *Service) historyReady(ctx context.Context, tx pgx.Tx, w workspace, now time.Time) (*due, error) {
	var source string
	var finished time.Time
	err := tx.QueryRow(ctx, `SELECT r.source, GREATEST(r.read_at, COALESCE((SELECT max(b.finished_at) FROM ai_backtest_runs b
				WHERE b.workspace_id=$1 AND b.purpose='backtest'), r.read_at))
		FROM results_state s JOIN kb_import_reads r ON r.workspace_id=s.workspace_id AND r.source=s.baseline_source WHERE s.workspace_id=$1`, w.id).
		Scan(&source, &finished)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read when the history finished: %w", err)
	}
	if now.Sub(finished) > historyReadyWithin {
		return nil, nil
	}
	page, err := results.ReadHistory(ctx, tx, w.id, results.HistoryViewer{Now: now})
	if err != nil {
		return nil, err
	}
	if page.State != results.HistoryReady || (page.Articles.State != results.HistoryReady && page.Drafts.State != results.HistoryReady) {
		return nil, nil
	}
	subject, body := historyReadyText(w.name, page, w.url+"/results?view=history")
	return &due{kind: kindHistoryReady, key: source, subject: subject, body: body}, nil
}

// oldDeskRenewal is due from the start of the day a week before the renewal, in the workspace's
// timezone, until that day, unless the team cancelled.
func (s *Service) oldDeskRenewal(ctx context.Context, tx pgx.Tx, w workspace, now time.Time) (*due, error) {
	settings, err := results.ReadHistorySettings(ctx, tx, w.id)
	if err != nil || settings.OldDeskRenewsOn == nil || settings.OldDeskCancelledAt != nil {
		return nil, err
	}
	today := now.In(results.Location(w.timezone)).Format(time.DateOnly)
	renews := settings.OldDeskRenewsOn.Format(time.DateOnly)
	if today > renews || today < settings.OldDeskRenewsOn.AddDate(0, 0, -oldDeskLeadDays).Format(time.DateOnly) {
		return nil, nil
	}
	var source string
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT baseline_source FROM results_state WHERE workspace_id=$1), '')`, w.id).Scan(&source); err != nil {
		return nil, fmt.Errorf("read the imported help desk: %w", err)
	}
	subject, body := oldDeskText(w.name, results.HistorySourceName(source), *settings.OldDeskRenewsOn, w.url+"/results?view=history")
	return &due{kind: kindOldDeskRenewal, key: renews, subject: subject, body: body}, nil
}

// planRenewal is due three days before an active plan renews, when the last month measured something.
func (s *Service) planRenewal(ctx context.Context, tx pgx.Tx, w workspace, now time.Time) (*due, error) {
	var end time.Time
	err := tx.QueryRow(ctx, `SELECT current_period_end FROM workspace_billing WHERE workspace_id=$1 AND status='active' AND NOT cancel_at_period_end
		AND current_period_end > $2 AND current_period_end <= $3 ORDER BY current_period_end LIMIT 1`, w.id, now, now.Add(planLead)).Scan(&end)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the plan's renewal: %w", err)
	}
	page, err := results.ReadHistory(ctx, tx, w.id, results.HistoryViewer{Now: now})
	if err != nil {
		return nil, err
	}
	measured, err := results.ReadHistoryMeasured(ctx, tx, w.id, now, page.Minutes.Value)
	if err != nil {
		return nil, err
	}
	if measured.DraftsSentUnchanged.Count+measured.AutoAnswered.Count+measured.RequestsAvoided.Count == 0 {
		return nil, nil
	}
	subject, body := planRenewalText(w.name, end.In(results.Location(w.timezone)), *measured, w.url+"/results?view=history", w.url+"/settings/billing")
	return &due{kind: kindPlanRenewal, key: end.UTC().Format(time.RFC3339), subject: subject, body: body}, nil
}

// send mails one recipient and settles the claim: sent, or rejected for good when the relay refuses the
// address. A failure that may pass gives the claim back, so the next pass tries again.
func (s *Service) send(ctx context.Context, mail due, to recipient, now time.Time) bool {
	ctx = context.WithoutCancel(ctx)
	status := "sent"
	message, err := s.compose(mail, to.email, now)
	switch {
	case err != nil:
		s.config.Logger.Error("history email cannot be composed", "workspace_id", mail.workspaceID, "error", err)
		status = "rejected"
	default:
		switch err := s.config.Mailer.Send(ctx, mail.workspaceID, s.config.From, []string{to.email}, message); {
		case err == nil:
		case email.IsPermanent(err):
			s.config.Logger.Warn("history email rejected for good", "workspace_id", mail.workspaceID, "slug", mail.slug)
			status = "rejected"
		default:
			s.config.Logger.Error("history email not sent, will retry", "workspace_id", mail.workspaceID, "slug", mail.slug, "error", err)
			status = ""
		}
	}
	err = s.config.DB.InWorkspace(ctx, mail.workspaceID, func(tx pgx.Tx) error {
		if status == "" {
			_, err := tx.Exec(ctx, `DELETE FROM results_history_emails WHERE workspace_id=$1 AND agent_id=$2 AND kind=$3 AND key=$4`, mail.workspaceID, to.id, mail.kind, mail.key)
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE results_history_emails SET status=$5, updated_at=$6 WHERE workspace_id=$1 AND agent_id=$2 AND kind=$3 AND key=$4`,
			mail.workspaceID, to.id, mail.kind, mail.key, status, now)
		return err
	})
	if err != nil {
		s.config.Logger.Error("history email claim not settled", "workspace_id", mail.workspaceID, "error", err)
	}
	return status == "sent"
}

func (s *Service) compose(mail due, to string, now time.Time) ([]byte, error) {
	from := s.config.From
	id, err := email.NewMessageID(from[strings.LastIndex(from, "@")+1:])
	if err != nil {
		return nil, err
	}
	return email.Compose(email.Outgoing{FromName: "Colliedesk", FromAddress: from, ReplyTo: s.config.ReplyTo, ToAddress: to, Subject: mail.subject, Body: mail.body,
		MessageID: id, Date: now.Truncate(time.Second), Standalone: true})
}
