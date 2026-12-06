package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// syncedFromSQL is the id of the import kept in sync with Freshdesk (#98) that brought the conversation $2,
// while the team has not switched (NULL otherwise): the job of the workspace that keeps in sync and is not
// ended, switching or switched, and its ledger row of the ticket naming this conversation (the ledger's primary key,
// workspace, source, entity and Freshdesk id). A conversation made in Colliedesk has no such row.
const syncedFromSQL = `(SELECT j.id::text FROM import_jobs j
	JOIN conversations c ON c.workspace_id=j.workspace_id AND c.id=$2
	JOIN import_items i ON i.workspace_id=j.workspace_id AND i.source=j.account_source AND i.entity='ticket'
		AND i.source_id=c.origin->>'external_id' AND i.target_id=c.id
	WHERE j.workspace_id=$1 AND j.kind='import' AND (j.options->>'keep_in_sync')::boolean AND j.switched_at IS NULL AND j.phase<>'switch'
		AND j.state IN ('queued','running','retry_wait','waiting_key','syncing','sync_paused') LIMIT 1)`

// SyncedFromFreshdesk returns the import that keeps a conversation in sync with Freshdesk, whose replies to
// the customer are refused until the team switches; "" when none does. It reads in tx, never on another
// connection.
func SyncedFromFreshdesk(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) (string, error) {
	var importID string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(`+syncedFromSQL+`,'')`, workspaceID, conversationID).Scan(&importID); err != nil {
		return "", fmt.Errorf("check the sync with Freshdesk: %w", err)
	}
	return importID, nil
}
