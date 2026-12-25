package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// A large import's conversations are filed a share at a time, each share in its own transaction, and
// one pass of the gaps worker goes on to the next share at once: the offer is ready after it.
func TestALargeImportIsReadAShareAtATime(t *testing.T) {
	pool := databasetest.Pool(t)
	s := store.New(pool)
	ws := testWorkspace(t, pool, "import-shares")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO contacts(workspace_id, name, email) SELECT $1, 'Person '||i, 'p'||i||'@x.example' FROM generate_series(1,50) i`, ws); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH c AS (INSERT INTO conversations(workspace_id, contact_id, subject, status, created_at)
		SELECT $1, (SELECT id FROM contacts WHERE workspace_id=$1 AND name='Person '||(1+i%50)),
			CASE WHEN i%2=0 THEN 'Where is my parcel' ELSE 'Change my plan number '||i END, 'resolved', now() - (i%60||' days')::interval
		FROM generate_series(1,450) i RETURNING id)
		INSERT INTO import_items(workspace_id, source, entity, source_id, target_id, status) SELECT $1, 'freshdesk:account:1', 'ticket', id::text, id, 'done' FROM c`, ws); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.QueueKBImportDrafts(ctx, tx, ws, "freshdesk:account:1", "OK", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BuildKBGaps(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	var read, signals int
	if err := pool.QueryRow(ctx, `SELECT status, conversations_read, (SELECT count(*) FROM kb_gap_signals WHERE workspace_id=$1 AND kind='recurring_topic')
		FROM kb_import_drafts WHERE workspace_id=$1`, ws).Scan(&status, &read, &signals); err != nil {
		t.Fatal(err)
	}
	if status != "ready" || read != 450 || signals != 450 {
		t.Fatalf("offer %s after reading %d, %d signals; want ready after all 450 in one pass", status, read, signals)
	}
}
