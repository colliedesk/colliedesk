package freshdesk_test

import (
	"context"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

func TestUndoingAnImportTrashesItsUntouchedSuggestions(t *testing.T) {
	env := newImportEnv(t)
	env.mustRun(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var run string
	if err := env.pool.QueryRow(ctx, `INSERT INTO ai_procedure_runs(workspace_id,state,trigger,conversations)
		VALUES($1,'running','import',2) RETURNING id::text`, env.workspaceID).Scan(&run); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO ai_tasks(workspace_id,kind,state,procedure_run_id) VALUES($1,'procedure_write','queued',$2)`, env.workspaceID, run)
	var byHand string
	if err := env.pool.QueryRow(ctx, `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Zoe','zoe@example.com') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,id,'By hand' FROM k RETURNING id::text`, env.workspaceID).Scan(&byHand); err != nil {
		t.Fatal(err)
	}
	// suggest writes a suggestion from all the imported conversations, or from one made by hand and one imported.
	suggest := func(name, change string, mostlyByHand bool) {
		t.Helper()
		var id string
		if err := env.pool.QueryRow(ctx, `INSERT INTO ai_procedures(workspace_id,name,use_when,steps,origin,run_id)
			VALUES($1,$2,'u','s','history',$3) RETURNING id::text`, env.workspaceID, name, run).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if mostlyByHand {
			exec(`INSERT INTO ai_procedure_sources(workspace_id,procedure_id,conversation_id) VALUES($1,$2,$3)`, env.workspaceID, id, byHand)
			exec(`INSERT INTO ai_procedure_sources(workspace_id,procedure_id,conversation_id) SELECT $1,$2,target_id FROM import_items
				WHERE workspace_id=$1 AND entity='ticket' AND target_id IN (SELECT id FROM conversations) ORDER BY source_id LIMIT 1`, env.workspaceID, id)
		} else {
			exec(`INSERT INTO ai_procedure_sources(workspace_id,procedure_id,conversation_id) SELECT $1,$2,target_id FROM import_items
				WHERE workspace_id=$1 AND entity='ticket' AND target_id IN (SELECT id FROM conversations)`, env.workspaceID, id)
		}
		if change != "" {
			exec(`UPDATE ai_procedures SET `+change+` WHERE id=$1`, id)
		}
	}
	suggest("Untouched", "", false)
	suggest("Edited", "version=2", false)
	suggest("Live", "version=1, live_version=1, confirmed_at=now()", false)
	suggest("Once live", "confirmed_at=now()", false)
	suggest("Elsewhere", "", true)

	options := freshdesk.UndoOptions{WorkspaceSlug: "acme-support", DryRun: true}
	dry, err := freshdesk.Undo(ctx, env.pool, env.storage, options)
	if err != nil {
		t.Fatal(err)
	}
	options.DryRun = false
	result, err := freshdesk.Undo(ctx, env.pool, env.storage, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []freshdesk.UndoResult{dry, result} {
		kept := []string{}
		for _, p := range got.KeptSuggestedProcedures {
			live := ""
			if p.Live {
				live = " (live)"
			}
			kept = append(kept, p.Name+live)
		}
		if got.SuggestedProcedures != 1 || strings.Join(kept, ", ") != "Edited, Live (live), Once live" {
			t.Fatalf("undo = %d trashed, kept %v", got.SuggestedProcedures, kept)
		}
	}
	trashed := map[string]bool{}
	rows, err := env.pool.Query(ctx, `SELECT name,deleted_at IS NOT NULL FROM ai_procedures WHERE workspace_id=$1`, env.workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	var deleted bool
	for rows.Next() {
		if err := rows.Scan(&name, &deleted); err != nil {
			t.Fatal(err)
		}
		trashed[name] = deleted
	}
	if !trashed["Untouched"] || trashed["Edited"] || trashed["Live"] || trashed["Once live"] || trashed["Elsewhere"] {
		t.Fatalf("trashed = %v", trashed)
	}
	var version int
	var kind string
	if err := env.pool.QueryRow(ctx, `SELECT v.version,v.kind FROM ai_procedures p JOIN ai_procedure_versions v ON v.procedure_id=p.id AND v.version=p.version
		WHERE p.name='Untouched'`).Scan(&version, &kind); err != nil || version != 2 || kind != "delete" {
		t.Fatalf("history = %d %s %v", version, kind, err)
	}
	var state string
	if err := env.pool.QueryRow(ctx, `SELECT state FROM ai_procedure_runs WHERE id=$1`, run).Scan(&state); err != nil || state != "cancelled" {
		t.Fatalf("run = %s %v", state, err)
	}
	// Its queued call is cancelled with it: nothing more is read or paid.
	if err := env.pool.QueryRow(ctx, `SELECT state FROM ai_tasks WHERE procedure_run_id=$1`, run).Scan(&state); err != nil || state != "cancelled" {
		t.Fatalf("task = %s %v", state, err)
	}
	if text := result.Markdown(); !strings.Contains(text, "Suggested procedures moved to the trash: 1") || !strings.Contains(text, "Live (live)") {
		t.Fatalf("markdown = %s", text)
	}
}
