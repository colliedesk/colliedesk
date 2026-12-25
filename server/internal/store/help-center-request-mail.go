package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/jackc/pgx/v5"
)

// The emails of help center requests: a request's confirmation link and a sign-in link of My requests.
// A request or a link is queued without a token; the sender claims it, and the claim makes the token and
// keeps only its SHA-256, right before the email goes. A token therefore never waits in the database,
// and an email sent again (a claim abandoned, a send that failed for now) carries a new token.

// Kinds of help center request emails.
const (
	HelpCenterRequestEmailConfirm = "confirm"
	HelpCenterRequestEmailSignIn  = "sign_in"
)

// HelpCenterRequestEmailDue names one email that waits to be sent.
type HelpCenterRequestEmailDue struct {
	WorkspaceID, ID, Kind string
}

// HelpCenterRequestEmail is what one email says and to whom: the token is in its link only.
type HelpCenterRequestEmail struct {
	HelpCenterRequestEmailDue
	To, Token string
	Page      HelpCenterRequestPage
	ExpiresAt time.Time
}

// DueHelpCenterRequestEmails lists, in every workspace, the emails that wait (queued, or claimed longer
// ago than abandoned), oldest first. Only workspace and row ids leave the transaction.
func (s *Store) DueHelpCenterRequestEmails(ctx context.Context, abandoned time.Duration, limit int) ([]HelpCenterRequestEmailDue, error) {
	var due []HelpCenterRequestEmailDue
	err := s.db.Privileged(ctx, database.PrivilegeHelpCenterRequestSweep, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text,id::text,kind FROM (
				SELECT workspace_id,id,'confirm' AS kind,created_at FROM help_center_requests
					WHERE (mail_status='queued' OR (mail_status='sending' AND mail_claimed_at<now()-make_interval(secs => $1))) AND confirmed_at IS NULL
				UNION ALL
				SELECT workspace_id,id,'sign_in',created_at FROM help_center_request_sessions
					WHERE (mail_status='queued' OR (mail_status='sending' AND mail_claimed_at<now()-make_interval(secs => $1)))
			) due ORDER BY created_at LIMIT $2`, abandoned.Seconds(), limit)
		if err != nil {
			return err
		}
		due, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (HelpCenterRequestEmailDue, error) {
			var item HelpCenterRequestEmailDue
			return item, row.Scan(&item.WorkspaceID, &item.ID, &item.Kind)
		})
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list due help center request emails: %w", err)
	}
	return due, nil
}

// ClaimHelpCenterRequestEmail claims one email right before it goes and makes its token, unless another
// server is sending it, it went, or what it links to expired or was confirmed meanwhile (that one is
// settled without an email).
func (s *Store) ClaimHelpCenterRequestEmail(ctx context.Context, due HelpCenterRequestEmailDue, abandoned time.Duration) (HelpCenterRequestEmail, bool, error) {
	mail := HelpCenterRequestEmail{HelpCenterRequestEmailDue: due}
	table := "help_center_requests"
	live := "confirmed_at IS NULL"
	if due.Kind == HelpCenterRequestEmailSignIn {
		table, live = "help_center_request_sessions", "used_at IS NULL"
	} else if due.Kind != HelpCenterRequestEmailConfirm {
		return mail, false, fmt.Errorf("unknown help center request email %q", due.Kind)
	}
	claimed, err := scoped(ctx, s, due.WorkspaceID, func(tx pgx.Tx) (bool, error) {
		token, hash, err := HelpCenterRequestToken()
		if err != nil {
			return false, err
		}
		var open bool
		err = tx.QueryRow(ctx, `UPDATE `+table+` SET mail_status='sending',mail_claimed_at=now(),token_hash=$4
			WHERE workspace_id=$1 AND id=$2 AND (mail_status='queued' OR (mail_status='sending' AND mail_claimed_at<now()-make_interval(secs => $3)))
			RETURNING email,locale,page_address,site_title,expires_at,`+live+` AND expires_at > now()`,
			due.WorkspaceID, due.ID, abandoned.Seconds(), hash).Scan(&mail.To, &mail.Page.Locale, &mail.Page.Address, &mail.Page.Title, &mail.ExpiresAt, &open)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("claim help center request email: %w", err)
		}
		if !open {
			_, err := tx.Exec(ctx, `UPDATE `+table+` SET mail_status='rejected' WHERE workspace_id=$1 AND id=$2`, due.WorkspaceID, due.ID)
			return false, err
		}
		mail.Token = token
		return true, nil
	})
	return mail, claimed, err
}

// SettleHelpCenterRequestEmail records how an email ended: sent or rejected; "" gives the claim back for a
// later round (a send that failed for now), whose claim makes a new token.
func (s *Store) SettleHelpCenterRequestEmail(ctx context.Context, due HelpCenterRequestEmailDue, status string) error {
	if status == "" {
		status = "queued"
	}
	table := "help_center_requests"
	if due.Kind == HelpCenterRequestEmailSignIn {
		table = "help_center_request_sessions"
	}
	_, err := scoped(ctx, s, due.WorkspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, err := tx.Exec(ctx, `UPDATE `+table+` SET mail_status=$3 WHERE workspace_id=$1 AND id=$2 AND mail_status='sending'`, due.WorkspaceID, due.ID, status)
		return struct{}{}, err
	})
	return err
}
