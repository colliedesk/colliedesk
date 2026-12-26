package freshdesk_test

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// An import, a rerun that changes a ticket and an undo are the source system's history: no webhook
// hears of them.
func TestImportsSendNoWebhooks(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t) // tickets put in groups (#442), and the groups undone, are history too
	databasetest.AddWebhook(t, env.pool, env.workspaceID)
	env.mustRun(t)
	var grouped int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE workspace_id=$1 AND group_id IS NOT NULL`, env.workspaceID).Scan(&grouped); err != nil || grouped == 0 {
		t.Fatalf("conversations in a group after the import = %d (%v), want some", grouped, err)
	}
	if n := databasetest.QueuedWebhooks(t, env.pool, env.workspaceID); n != 0 {
		t.Fatalf("the import queued %d deliveries", n)
	}
	conversation := env.target(t, "ticket", "1")
	if _, err := env.pool.Exec(context.Background(), `UPDATE conversations SET status='resolved' WHERE id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	env.fake.ticket1Updated = true
	if n := databasetest.QueuedWebhooks(t, env.pool, env.workspaceID); n == 0 {
		t.Fatal("the tap is deaf: a change made here queued nothing")
	}
	if _, err := env.pool.Exec(context.Background(), `DELETE FROM webhook_deliveries`); err != nil {
		t.Fatal(err)
	}
	env.mustRun(t)
	if n := databasetest.QueuedWebhooks(t, env.pool, env.workspaceID); n != 0 {
		t.Fatalf("the rerun queued %d deliveries", n)
	}
	if _, err := freshdesk.Undo(context.Background(), env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"}); err != nil {
		t.Fatal(err)
	}
	if n := databasetest.QueuedWebhooks(t, env.pool, env.workspaceID); n != 0 {
		t.Fatalf("the undo queued %d deliveries", n)
	}
}
