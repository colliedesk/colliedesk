package bundle_test

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/bundle"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
)

// A bundle import writes history, not events.
func TestImportsSendNoWebhooks(t *testing.T) {
	d := newDesk(t)
	databasetest.AddWebhook(t, d.pool, d.workspace)
	b, files := sample(d.channel)
	report, err := bundle.Run(context.Background(), d.pool, pack(t, b, files), bundle.Options{WorkspaceSlug: d.slug, Storage: d.storage})
	if err != nil || report.Status != bundle.StatusOK {
		t.Fatalf("import = %+v %v", report, err)
	}
	if n := databasetest.QueuedWebhooks(t, d.pool, d.workspace); n != 0 {
		t.Fatalf("the import queued %d deliveries", n)
	}
}
