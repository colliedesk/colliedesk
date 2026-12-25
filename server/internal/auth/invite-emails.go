package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The invite emails (docs/internals/auth.md "Invite links"). An invite queues an email without a token;
// the sender claims it and only then makes a link, so a token never waits in the database. A send that
// certainly failed removes its link; one whose outcome is unknown keeps it, so a mail that did arrive
// still signs in.

// inviteRetries are the waits after the first tries of a send that failed for now; every later one waits
// inviteRetryEvery. After inviteGiveUpAfter the email is not tried again.
var inviteRetries = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

const (
	inviteRetryEvery  = 4 * time.Hour
	inviteGiveUpAfter = 24 * time.Hour
)

// InviteEmailDue names one invite email that waits to be sent.
type InviteEmailDue struct{ WorkspaceID, ID string }

// InviteEmail is what one email says and to whom: the token is in Link only.
type InviteEmail struct {
	InviteEmailDue
	To, Link                  string
	WorkspaceName, Slug       string
	InviterName, InviterEmail string
	Roles                     []string
	ExpiresAt                 time.Time
	linkID                    string
	hash                      []byte
}

// DueInviteEmails lists, in every workspace, the emails that wait (queued and due, or claimed longer ago
// than abandoned), oldest first. Only workspace and row ids leave the transaction.
func (s *Service) DueInviteEmails(ctx context.Context, abandoned time.Duration, limit int) ([]InviteEmailDue, error) {
	var due []InviteEmailDue
	now := s.now()
	err := s.db.Privileged(ctx, database.PrivilegeInviteEmails, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text, id::text FROM invite_emails
			WHERE (status='queued' AND next_attempt_at<=$1) OR (status='sending' AND claimed_at<$2)
			ORDER BY next_attempt_at LIMIT $3`, now, now.Add(-abandoned), limit)
		if err != nil {
			return err
		}
		due, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (InviteEmailDue, error) {
			var item InviteEmailDue
			return item, row.Scan(&item.WorkspaceID, &item.ID)
		})
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list due invite emails: %w", err)
	}
	return due, nil
}

// ClaimInviteEmail claims one email right before it goes and makes its link, unless another server is
// sending it or it went. An email whose invite was used, revoked or expired is cancelled instead; one whose
// inviter can no longer give its roles fails as inviter_changed.
func (s *Service) ClaimInviteEmail(ctx context.Context, due InviteEmailDue, abandoned time.Duration) (InviteEmail, bool, error) {
	mail := InviteEmail{InviteEmailDue: due}
	var claimed bool
	now := s.now()
	err := s.db.InWorkspace(ctx, due.WorkspaceID, func(tx pgx.Tx) error {
		// The invite is locked before the email, as sending again and revoking lock them: no deadlock.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM pairing_links WHERE workspace_id=$1
			AND id=(SELECT link_id FROM invite_emails WHERE workspace_id=$1 AND id=$2) FOR SHARE`, due.WorkspaceID, due.ID); err != nil {
			return fmt.Errorf("lock the invite of an email: %w", err)
		}
		err := tx.QueryRow(ctx, `UPDATE invite_emails SET status='sending', claimed_at=$3, attempts=attempts+1
			WHERE workspace_id=$1 AND id=$2 AND ((status='queued' AND next_attempt_at<=$3) OR (status='sending' AND claimed_at<$4))
			RETURNING link_id::text, email`, due.WorkspaceID, due.ID, now, now.Add(-abandoned)).Scan(&mail.linkID, &mail.To)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim invite email: %w", err)
		}
		var open bool
		var memberID *string
		var expires time.Time
		err = tx.QueryRow(ctx, `SELECT p.used_at IS NULL AND p.revoked_at IS NULL AND p.expires_at>$3
				AND NOT EXISTS (SELECT 1 FROM agents m WHERE m.workspace_id=p.workspace_id AND m.email=p.email AND (m.deactivated_at IS NOT NULL OR p.agent_id IS DISTINCT FROM m.id)),
			p.agent_id::text, p.expires_at, w.name, w.slug, COALESCE(a.display_name,''), COALESCE(a.email,''),
			ARRAY(SELECT r.name FROM invite_roles i JOIN roles r ON r.workspace_id=i.workspace_id AND r.id=i.role_id
				WHERE i.workspace_id=p.workspace_id AND i.link_id=p.id
				ORDER BY CASE r.system WHEN 'admin' THEN 0 WHEN 'agent' THEN 1 ELSE 2 END, lower(r.name), r.id)
			FROM invite_emails e JOIN pairing_links p ON p.workspace_id=e.workspace_id AND p.id=e.link_id
			JOIN workspaces w ON w.id=p.workspace_id
			LEFT JOIN agents a ON a.workspace_id=p.workspace_id AND a.id=COALESCE(e.created_by_agent_id,p.created_by_agent_id)
			WHERE e.workspace_id=$1 AND e.id=$2`, due.WorkspaceID, due.ID, now).
			Scan(&open, &memberID, &expires, &mail.WorkspaceName, &mail.Slug, &mail.InviterName, &mail.InviterEmail, &mail.Roles)
		if err != nil {
			return fmt.Errorf("load invite email: %w", err)
		}
		if open {
			may, err := store.InviterMayStillGive(ctx, tx, due.WorkspaceID, mail.linkID)
			if err != nil {
				return err
			}
			// Unlike a cancelled email, this one says on the list why it did not go.
			if !may {
				_, err := tx.Exec(ctx, `UPDATE invite_emails SET status='failed', error_code='inviter_changed' WHERE workspace_id=$1 AND id=$2`, due.WorkspaceID, due.ID)
				return err
			}
		}
		if !open {
			_, err := tx.Exec(ctx, `UPDATE invite_emails SET status='cancelled' WHERE workspace_id=$1 AND id=$2`, due.WorkspaceID, due.ID)
			return err
		}
		lifetime := lifetimeOf(agentRef(memberID))
		token, hash, err := s.addInviteLinkTx(ctx, tx, due.WorkspaceID, mail.linkID, lifetime)
		if err != nil {
			return err
		}
		mail.hash = hash
		mail.Link = s.redeemURL(token, mail.Slug)
		mail.ExpiresAt = expires
		if byLink := now.Add(lifetime); byLink.Before(expires) {
			mail.ExpiresAt = byLink
		}
		claimed = true
		return nil
	})
	return mail, claimed, err
}

// SettleInviteEmail records how a claimed email ended: sent (nil), refused for good, or to be tried again
// later, and removes its link unless the mail may have arrived.
func (s *Service) SettleInviteEmail(ctx context.Context, mail InviteEmail, failed error) error {
	now := s.now()
	return s.db.InWorkspace(ctx, mail.WorkspaceID, func(tx pgx.Tx) error {
		if failed != nil && !errors.Is(failed, email.ErrOutcomeUnknown) {
			if _, err := tx.Exec(ctx, `DELETE FROM invite_link_tokens WHERE workspace_id=$1 AND link_id=$2 AND token_hash=$3`, mail.WorkspaceID, mail.linkID, mail.hash); err != nil {
				return fmt.Errorf("remove the unsent invite link: %w", err)
			}
		}
		var attempts int
		var created time.Time
		err := tx.QueryRow(ctx, `SELECT attempts, created_at FROM invite_emails WHERE workspace_id=$1 AND id=$2 AND status='sending' FOR UPDATE`,
			mail.WorkspaceID, mail.ID).Scan(&attempts, &created)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("settle invite email: %w", err)
		}
		status, code, next, sentAt := "sent", (*string)(nil), now, (*time.Time)(nil)
		refused, gaveUp := "refused", "gave_up"
		switch {
		case failed == nil:
			sentAt = &now
		case email.IsRefusal(failed):
			status, code = "failed", &refused
		case now.Sub(created) >= inviteGiveUpAfter:
			status, code = "failed", &gaveUp
		default:
			status, next = "queued", now.Add(inviteRetryEvery)
			if attempts <= len(inviteRetries) {
				next = now.Add(inviteRetries[max(attempts-1, 0)])
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE invite_emails SET status=$3, error_code=$4, next_attempt_at=$5, sent_at=$6, claimed_at=NULL
			WHERE workspace_id=$1 AND id=$2`, mail.WorkspaceID, mail.ID, status, code, next, sentAt); err != nil {
			return fmt.Errorf("settle invite email: %w", err)
		}
		return nil
	})
}
