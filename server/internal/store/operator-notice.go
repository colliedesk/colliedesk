package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// operator-notice.go is how the operator hears of each new subscription once (#350): a sender claims
// the subscription's row before it sends, and gives the claim back when the send fails.

// A subscription is new for a week after it started to pay: a renewal of an older one is never told as
// new, for example when the operator sets an address up later. A row without first_active_at was written
// by the image before this one while both ran; its last write stands in.
const operatorNoticeAge = 7 * 24 * time.Hour

// ClaimOperatorNotice claims the notice of an active subscription; false when the operator already
// heard of it, it is not active, or it is not new.
func (s *Store) ClaimOperatorNotice(ctx context.Context, workspaceID, subscriptionID string, now time.Time) (bool, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		tag, err := tx.Exec(ctx, `UPDATE workspace_billing SET operator_told_at=$3 WHERE workspace_id=$1 AND polar_subscription_id=$2
			AND status='active' AND operator_told_at IS NULL AND COALESCE(first_active_at, updated_at) > $4`, workspaceID, subscriptionID, now, now.Add(-operatorNoticeAge))
		if err != nil {
			return false, fmt.Errorf("claim the operator notice: %w", err)
		}
		return tag.RowsAffected() == 1, nil
	})
}

// ReturnOperatorNotice gives a claim back, so a later pass sends the notice.
func (s *Store) ReturnOperatorNotice(ctx context.Context, workspaceID, subscriptionID string) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, err := tx.Exec(ctx, `UPDATE workspace_billing SET operator_told_at=NULL WHERE workspace_id=$1 AND polar_subscription_id=$2`, workspaceID, subscriptionID)
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("return the operator notice: %w", err)
	}
	return nil
}

// OperatorNoticeFacts is what the operator is told about a workspace that pays.
type OperatorNoticeFacts struct {
	Workspace, Slug, OwnerEmail string
	Agents                      int
	FreshdeskImport             bool
	RenewsOn                    string
}

// ReadOperatorNoticeFacts reads them.
func (s *Store) ReadOperatorNoticeFacts(ctx context.Context, workspaceID string) (OperatorNoticeFacts, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (OperatorNoticeFacts, error) {
		var facts OperatorNoticeFacts
		err := tx.QueryRow(ctx, `SELECT w.name, w.slug,
				(SELECT count(*) FROM agents WHERE workspace_id=$1 AND deactivated_at IS NULL),
				EXISTS (SELECT 1 FROM import_items WHERE workspace_id=$1 AND source LIKE 'freshdesk:%' AND entity='ticket'),
				COALESCE((SELECT old_desk_renews_on::text FROM results_history_settings WHERE workspace_id=$1), '')
			FROM workspaces w WHERE w.id=$1`, workspaceID).Scan(&facts.Workspace, &facts.Slug, &facts.Agents, &facts.FreshdeskImport, &facts.RenewsOn)
		if err != nil {
			return facts, fmt.Errorf("read the workspace: %w", err)
		}
		err = tx.QueryRow(ctx, `SELECT a.email FROM agents a WHERE a.workspace_id=$1 AND a.deactivated_at IS NULL
			AND EXISTS (SELECT 1 FROM agent_roles hr JOIN roles hp ON hp.workspace_id=hr.workspace_id AND hp.id=hr.role_id
				WHERE hr.workspace_id=a.workspace_id AND hr.agent_id=a.id AND hp.deleted_at IS NULL AND hp.system=$2)
			ORDER BY a.created_at, a.id LIMIT 1`, workspaceID, domain.SystemRoleAdmin).Scan(&facts.OwnerEmail)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return facts, fmt.Errorf("read the owner: %w", err)
		}
		return facts, nil
	})
}

// PendingOperatorNotice is an active subscription the operator has not heard of.
type PendingOperatorNotice struct {
	WorkspaceID, SubscriptionID, Plan, ProductID string
}

// PendingOperatorNotices are the new active subscriptions the webhook could not tell, or
// never saw. The newest five minutes are left to the webhook.
func (s *Store) PendingOperatorNotices(ctx context.Context, now time.Time) ([]PendingOperatorNotice, error) {
	var found []PendingOperatorNotice
	err := s.db.Privileged(ctx, database.PrivilegeResultsHistoryMail, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text, polar_subscription_id, plan, COALESCE(polar_product_id,'') FROM workspace_billing
			WHERE status='active' AND operator_told_at IS NULL AND COALESCE(first_active_at, updated_at) > $1 AND updated_at <= $2 ORDER BY updated_at LIMIT 100`,
			now.Add(-operatorNoticeAge), now.Add(-5*time.Minute))
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PendingOperatorNotice])
		return err
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("list subscriptions the operator has not heard of: %w", err)
	}
	return found, nil
}
