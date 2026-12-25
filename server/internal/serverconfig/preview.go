package serverconfig

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/jackc/pgx/v5"
)

// Preview counts what a change would do across workspaces, for the console's previews (XT). It returns
// numbers and yes or no only, never a row of a workspace.
type Preview struct{ db *database.DB }

// NewPreview reads on the owner connection.
func NewPreview(db *database.DB) *Preview { return &Preview{db: db} }

// LockedWithBilling counts the workspaces that lose access the moment billing turns on: their trial ended
// and nothing paying or complimentary is in force (the rule of retention's candidates).
func (p *Preview) LockedWithBilling(ctx context.Context, now time.Time) (int, error) {
	var count int
	err := p.db.Privileged(ctx, database.PrivilegeOperatorPreview, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM workspaces w
			WHERE w.trial_ends_at <= $1 AND w.sandbox_of IS NULL
			  AND NOT EXISTS (SELECT 1 FROM workspace_billing b WHERE b.workspace_id = w.id
			      AND (b.ended_at IS NULL OR b.ended_at > $1)
			      AND (b.status IN ('active','trialing','past_due') OR (b.status = 'canceled' AND b.current_period_end > $1)))
			  AND NOT EXISTS (SELECT 1 FROM workspace_comp_plans c WHERE c.workspace_id = w.id
			      AND c.revoked_at IS NULL AND (c.until IS NULL OR c.until > $1))`, now).Scan(&count)
	})
	if err != nil {
		return 0, fmt.Errorf("count the workspaces billing would lock: %w", err)
	}
	return count, nil
}

// WorkspaceExists says whether a workspace has the slug.
func (p *Preview) WorkspaceExists(ctx context.Context, slug string) (bool, error) {
	var exists bool
	err := p.db.Privileged(ctx, database.PrivilegeOperatorPreview, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE slug = $1)`, slug).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("look up the workspace: %w", err)
	}
	return exists, nil
}

// AnyOpenHelpCenter returns the slug of one workspace whose help center is on, so a trial of the help
// center domain can fetch a real page under the new address; "" when none is.
func (p *Preview) AnyOpenHelpCenter(ctx context.Context) (string, error) {
	var slug string
	err := p.db.Privileged(ctx, database.PrivilegeOperatorPreview, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT w.slug FROM workspaces w JOIN help_centers h ON h.workspace_id = w.id AND h.primary_help_center
			WHERE h.enabled ORDER BY w.created_at, w.id LIMIT 1`).Scan(&slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return "", fmt.Errorf("find an open help center: %w", err)
	}
	return slug, nil
}

// MailboxConnections counts the email channels sending through a provider (google, microsoft) and the
// workspaces they belong to, for switching it off.
func (p *Preview) MailboxConnections(ctx context.Context, provider string) (channels, workspaces int, err error) {
	err = p.db.Privileged(ctx, database.PrivilegeOperatorPreview, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*), count(DISTINCT workspace_id) FROM mailbox_connections WHERE provider = $1`, provider).Scan(&channels, &workspaces)
	})
	if err != nil {
		return 0, 0, fmt.Errorf("count the mailbox connections: %w", err)
	}
	return channels, workspaces, nil
}

// ServerAIOutOfCredit counts the calls of the server's AI provider its account refused for want of credit
// (quota_exhausted) since the last one that answered, in the last day, and when the first of them was:
// the console warns while there are any, until a call answers again.
func (p *Preview) ServerAIOutOfCredit(ctx context.Context) (failures int, since time.Time, err error) {
	var first *time.Time
	err = p.db.Privileged(ctx, database.PrivilegeOperatorPreview, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `WITH recent AS (
				SELECT finished_at, status, error_code FROM ai_usage
				WHERE billed_to = 'server' AND status IN ('ok', 'error') AND finished_at > now() - interval '1 day'),
			answered AS (SELECT max(finished_at) AS at FROM recent WHERE status = 'ok')
			SELECT count(*), min(finished_at) FROM recent, answered
			WHERE status = 'error' AND error_code = 'quota_exhausted' AND finished_at > COALESCE(answered.at, '-infinity')`).Scan(&failures, &first)
	})
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("count the server AI provider's refusals for credit: %w", err)
	}
	if first != nil {
		since = first.UTC()
	}
	return failures, since, nil
}

// ServerAIWorkspaces counts the workspaces with an AI feature on that runs on the server's provider.
func (p *Preview) ServerAIWorkspaces(ctx context.Context) (int, error) {
	var count int
	err := p.db.Privileged(ctx, database.PrivilegeOperatorPreview, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(DISTINCT s.workspace_id) FROM ai_slots s
			JOIN workspaces w ON w.id=s.workspace_id AND w.sandbox_of IS NULL WHERE s.uses_server AND s.enabled`).Scan(&count)
	})
	if err != nil {
		return 0, fmt.Errorf("count the workspaces using the server's AI provider: %w", err)
	}
	return count, nil
}
