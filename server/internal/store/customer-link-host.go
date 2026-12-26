package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// CustomerLinkHost is the custom domain the customer's links (/r/, /f/) of an emailed message use: the one
// of its conversation's help center, else, for a help center served below the primary's address, the
// primary's. "" means the server's own address: the help center is off, locked or on its trial, or has no
// domain, or the domain is not active, or its last check failed or never opened it (a customer would get
// no page there).
func (s *Store) CustomerLinkHost(ctx context.Context, workspaceID, messageID string) (string, error) {
	helpCenterID, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		var id string
		err := tx.QueryRow(ctx, `SELECT COALESCE(c.help_center_id::text, '') FROM messages m
			JOIN conversations c ON c.workspace_id=m.workspace_id AND c.id=m.conversation_id
			WHERE m.workspace_id=$1 AND m.id=$2`, workspaceID, messageID).Scan(&id)
		return id, err
	})
	if err != nil {
		return "", fmt.Errorf("find the help center of message %s: %w", messageID, err)
	}
	site, open, err := s.OpenHelpCenterAt(ctx, workspaceID, helpCenterID)
	if err != nil || !open {
		return "", err
	}
	host := site.CustomHost
	if host == "" && !site.Primary {
		primary, open, err := s.OpenHelpCenterAt(ctx, workspaceID, "")
		if err != nil || !open {
			return "", err
		}
		host = primary.CustomHost
	}
	if host == "" {
		return "", nil
	}
	opens, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var opens bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM help_center_domains WHERE workspace_id=$1 AND hostname=$2 AND status='active'
			AND check_error IS NULL AND failing_since IS NULL AND address_checked_at IS NOT NULL AND address_error IS NULL)`, workspaceID, host).Scan(&opens)
		return opens, err
	})
	if err != nil || !opens {
		return "", err
	}
	return host, nil
}
