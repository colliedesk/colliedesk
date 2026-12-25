package results

import (
	"context"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
)

// The numbers "before the move" come from the time the old help desk recorded: the entries the import's
// ledger names. Time a person logs in Colliedesk must not change them, whenever they logged it and
// however far a rerun of the import moves the window, and a deleted entry counts nowhere.
func TestTheHistoryBeforeTheMoveIgnoresTimeLoggedHere(t *testing.T) {
	ctx := context.Background()
	pool := databasetest.Pool(t)
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, pool, "acme")
	const source = "freshdesk:account:9"
	anchor := ago(20)
	created := anchor.Add(-2 * Day)
	conversation := f.conversation("imported", created, []byte(`{"system":"freshdesk","external_id":"1"}`), in(0), out(time.Minute))
	f.exec(`INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,$2,'ticket','1',$3,'done')`, f.workspace, source, conversation)
	f.exec(`INSERT INTO results_state(workspace_id,baseline_source,baseline_anchor_at,baseline_import_status) VALUES($1,$2,$3,'OK')`, f.workspace, source, anchor)
	logged := `INSERT INTO time_entries(workspace_id,conversation_id,minutes,billable,executed_at,created_at,deleted_at) VALUES($1,$2,$3,true,$4,$5,$6)`
	imported := func(id string, minutes int, deleted any) {
		f.exec(`WITH t AS (INSERT INTO time_entries(workspace_id,conversation_id,minutes,billable,executed_at,created_at,deleted_at) VALUES($1,$2,$3,true,$4,$4,$5) RETURNING id)
			INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) SELECT $1,$6,'time_entry',$7,id,'done' FROM t`,
			f.workspace, conversation, minutes, created, deleted, source, id)
	}
	imported("1", 10, nil)

	read := func() (baseline, history int) {
		t.Helper()
		tx, err := database.New(pool).BeginWorkspace(ctx, f.workspace)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		in, err := LoadBaseline(ctx, tx, f.workspace, source, anchor)
		if err != nil || len(in.Conversations) != 1 {
			t.Fatalf("baseline conversations = %d, err %v; want the imported one", len(in.Conversations), err)
		}
		past, ok, err := LoadHistory(ctx, tx, f.workspace)
		if err != nil || !ok || len(past.Tickets) != 1 {
			t.Fatalf("history tickets = %d, ok %v, err %v; want the imported one", len(past.Tickets), ok, err)
		}
		return in.Conversations[0].HandleMinutes, past.Tickets[0].LoggedMinutes
	}

	if baseline, history := read(); baseline != 10 || history != 10 {
		t.Fatalf("before: baseline %d, history %d; want the imported 10", baseline, history)
	}
	// Logged while the first import was still running, and logged today dated back before the import.
	f.exec(logged, f.workspace, conversation, 1000, created, created, nil)
	f.exec(logged, f.workspace, conversation, 100, created, ago(10), nil)
	// An imported entry someone deleted.
	imported("2", 7, measured)
	if baseline, history := read(); baseline != 10 || history != 10 {
		t.Errorf("after: baseline %d, history %d; want 10 both", baseline, history)
	}
	// The import runs again after the time was logged: the window of the history ends later.
	f.exec(`INSERT INTO kb_import_reads(workspace_id,source,window_from,window_to,conversations,read_at) VALUES($1,$2,$3,$4,1,$4)`,
		f.workspace, source, ago(40), ago(5))
	if baseline, history := read(); baseline != 10 || history != 10 {
		t.Errorf("after a rerun of the import: baseline %d, history %d; want 10 both", baseline, history)
	}
}
