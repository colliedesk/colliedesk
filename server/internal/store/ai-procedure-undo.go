package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// KeptProcedure is a suggested procedure an undone import left, as a person edited it or turned it on.
type KeptProcedure struct {
	Name string `json:"name"`
	Live bool   `json:"live"`
}

// importedSources are the suggestions of the workspace written mostly from the import's conversations.
const importedSources = `SELECT x.procedure_id FROM ai_procedure_sources x
	LEFT JOIN import_items i ON i.workspace_id=x.workspace_id AND i.source=$2 AND i.entity='ticket' AND i.target_id=x.conversation_id
	WHERE x.workspace_id=$1 GROUP BY x.procedure_id HAVING 2*count(i.target_id) > count(*)`

// UndoImportSuggestions moves the procedures suggested from the import's history to the trash when
// nobody edited them or ever turned them on, names the ones it keeps, and stops a run of suggestions
// still reading that history (docs/internals/ai.md "Suggested from history"). It runs before the
// import's conversations are deleted, which drops the record of what each was written from.
func UndoImportSuggestions(ctx context.Context, tx pgx.Tx, workspaceID, source string) (int, []KeptProcedure, error) {
	kept := []KeptProcedure{}
	cancel := func() error {
		_, err := tx.Exec(ctx, `UPDATE ai_tasks SET state='cancelled',error_code='cancelled',claim_token=NULL,lease_until=NULL,finished_at=now()
			WHERE workspace_id=$1 AND procedure_run_id IS NOT NULL AND state IN ('queued','running')`, workspaceID)
		return err
	}
	// The tasks before the lock of the procedures, as the worker takes them to record an answer: the
	// other order is a deadlock.
	if err := cancel(); err != nil {
		return 0, kept, fmt.Errorf("stop the suggestions: %w", err)
	}
	// The lock the procedures are written under (lockProcedures).
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-procedures:"+workspaceID); err != nil {
		return 0, kept, err
	}
	// Once more: an answer recorded meanwhile may have queued the next write.
	if err := cancel(); err != nil {
		return 0, kept, fmt.Errorf("stop the suggestions: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_procedure_runs SET state='cancelled',finished_at=now() WHERE workspace_id=$1 AND state IN ('queued','running')`,
		workspaceID); err != nil {
		return 0, kept, fmt.Errorf("stop the suggestions: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT name,live_version IS NOT NULL FROM ai_procedures
		WHERE workspace_id=$1 AND origin='history' AND deleted_at IS NULL AND (version>1 OR confirmed_at IS NOT NULL) AND id IN (`+importedSources+`)
		ORDER BY lower(name),id`, workspaceID, source)
	if err != nil {
		return 0, kept, fmt.Errorf("find suggestions to keep: %w", err)
	}
	if kept, err = pgx.CollectRows(rows, pgx.RowToStructByPos[KeptProcedure]); err != nil {
		return 0, kept, fmt.Errorf("find suggestions to keep: %w", err)
	}
	// Each goes to the trash as a person's delete would, with its version in the history.
	tag, err := tx.Exec(ctx, `WITH gone AS (UPDATE ai_procedures SET deleted_at=now(),version=version+1,updated_at=clock_timestamp()
			WHERE workspace_id=$1 AND origin='history' AND deleted_at IS NULL AND version=1 AND confirmed_at IS NULL AND id IN (`+importedSources+`)
			RETURNING *)
		INSERT INTO ai_procedure_versions(workspace_id,procedure_id,version,kind,name,use_when,steps,hand_off_when,tools,created_at)
		SELECT workspace_id,id,version,'delete',name,use_when,steps,hand_off_when,tools,clock_timestamp() FROM gone`, workspaceID, source)
	if err != nil {
		return 0, kept, fmt.Errorf("trash the suggestions of the import: %w", err)
	}
	return int(tag.RowsAffected()), kept, nil
}
