package helpscout_test

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// A Help Scout import, its rerun and its undo send nothing to webhooks.
func TestImportsSendNoWebhooks(t *testing.T) {
	env := newImportEnv(t)
	databasetest.AddWebhook(t, env.pool, env.workspaceID)
	env.mustRun(t)
	env.mustRun(t)
	if n := databasetest.QueuedWebhooks(t, env.pool, env.workspaceID); n != 0 {
		t.Fatalf("the imports queued %d deliveries", n)
	}
	if _, err := freshdesk.Undo(context.Background(), env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"}); err != nil {
		t.Fatal(err)
	}
	if n := databasetest.QueuedWebhooks(t, env.pool, env.workspaceID); n != 0 {
		t.Fatalf("the undo queued %d deliveries", n)
	}
}
