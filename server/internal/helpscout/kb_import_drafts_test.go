package helpscout_test

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// A Help Scout import, from the command line, queues its offer of drafts in its own transaction; the
// gaps worker of `serve` reads it, and a mailbox with fewer than 20 solved conversations in 90 days
// names no topic (#349).
func TestAHelpScoutImportOffersDraftsToo(t *testing.T) {
	env := newImportEnv(t)
	env.mustRun(t)
	ctx := context.Background()
	var status, source string
	if err := env.pool.QueryRow(ctx, `SELECT status, source FROM kb_import_drafts WHERE workspace_id=$1`, env.workspaceID).Scan(&status, &source); err != nil {
		t.Fatal(err)
	}
	if status != "waiting" || source != "helpscout:mailbox:501" {
		t.Fatalf("offer = %s of %s, want waiting for the Help Scout import", status, source)
	}
	if _, err := store.New(env.pool).BuildKBGaps(ctx); err != nil {
		t.Fatal(err)
	}
	var read int
	if err := env.pool.QueryRow(ctx, `SELECT status, conversations_read FROM kb_import_drafts WHERE workspace_id=$1`, env.workspaceID).Scan(&status, &read); err != nil {
		t.Fatal(err)
	}
	if status != "too_few" {
		t.Fatalf("offer = %s after reading %d conversations, want too_few", status, read)
	}
}
