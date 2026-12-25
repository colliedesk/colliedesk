package store

import (
	"context"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/export"
	"github.com/jackc/pgx/v5"
)

// exportKBArticleConflicts writes every out-of-date flag of an article, open and cleared, oldest first,
// with who cleared it. kb_conflict_checks is the worker's queue and daily count, not the team's data,
// so it is not exported.
func exportKBArticleConflicts(ctx context.Context, tx pgx.Tx, workspaceID string, sink export.Sink) error {
	rows, err := tx.Query(ctx, `SELECT id::text,article_id::text,message_id::text,reason,created_at,cleared_at,cleared_by_agent_id::text,
		cleared_by_token_id::text,cleared_by_token_label
		FROM kb_article_conflicts WHERE workspace_id=$1 ORDER BY created_at, id`, workspaceID)
	if err != nil {
		return fmt.Errorf("export knowledge base article conflicts: %w", err)
	}
	for rows.Next() {
		var record export.KBArticleConflict
		if err := rows.Scan(&record.ID, &record.ArticleID, &record.MessageID, &record.Reason, &record.CreatedAt, &record.ClearedAt,
			&record.ClearedByAgentID, &record.ClearedByTokenID, &record.ClearedByTokenLabel); err != nil {
			rows.Close()
			return fmt.Errorf("export knowledge base article conflicts: %w", err)
		}
		record.CreatedAt, record.ClearedAt = domain.UTC(record.CreatedAt), domain.UTCOptional(record.ClearedAt)
		if err := sink.KBArticleConflict(record); err != nil {
			rows.Close()
			return err
		}
	}
	return rowsError("export knowledge base article conflicts", rows)
}
