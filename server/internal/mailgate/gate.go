// Package mailgate is the one door of the mail the server sends about a workspace (mentions, reports,
// reminders, help center links): a sandbox workspace sends none (issue #116). Mail to customers goes
// through the channel outbox, which the database keeps out of a sandbox's queue.
package mailgate

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
)

// Platform is the workspaceID of the mail that belongs to no workspace: the operator's own.
const Platform = "platform"

// Mailer hands one composed message of a workspace to the mail relay.
type Mailer interface {
	Send(ctx context.Context, workspaceID, from string, to []string, message []byte) error
}

// Relay is the mail relay underneath (email.SMTPSender).
type Relay interface {
	Send(ctx context.Context, from string, to []string, message []byte) error
}

// Gate is a Mailer over a Relay.
type Gate struct {
	DB   *database.DB
	SMTP Relay
}

// Send mails message for the workspace. A sandbox's message goes nowhere and counts as sent, so a queue
// does not try it again. When the workspace cannot be read, nothing is sent and the error says why.
func (g Gate) Send(ctx context.Context, workspaceID, from string, to []string, message []byte) error {
	if workspaceID != Platform {
		var sandbox bool
		err := g.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) (err error) {
			sandbox, err = isSandbox(ctx, tx, workspaceID)
			return err
		})
		if err != nil {
			return fmt.Errorf("check the workspace before sending: %w", err)
		}
		if sandbox {
			return nil
		}
	}
	return g.SMTP.Send(ctx, from, to, message)
}

// SendIn is Send for a caller that holds a transaction: it reads the workspace on it, so a full pool
// does not make the caller wait for itself.
func (g Gate) SendIn(ctx context.Context, tx pgx.Tx, workspaceID, from string, to []string, message []byte) error {
	sandbox, err := isSandbox(ctx, tx, workspaceID)
	if err != nil {
		return fmt.Errorf("check the workspace before sending: %w", err)
	}
	if sandbox {
		return nil
	}
	return g.SMTP.Send(ctx, from, to, message)
}

func isSandbox(ctx context.Context, tx pgx.Tx, workspaceID string) (bool, error) {
	var sandbox bool
	err := tx.QueryRow(ctx, `SELECT sandbox_of IS NOT NULL FROM workspaces WHERE id=$1`, workspaceID).Scan(&sandbox)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("workspace %s does not exist", workspaceID)
	}
	return sandbox, err
}
