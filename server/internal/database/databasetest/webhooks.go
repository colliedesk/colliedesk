package databasetest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Querier is the owner's pool, as a test holds it.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// AddWebhook gives a workspace a webhook that picks every event, so a test can see what the triggers
// queue for it. db is the owner's pool (tests connect as the
// owner).
func AddWebhook(t testing.TB, db Querier, workspaceID string) {
	t.Helper()
	if _, err := db.Exec(context.Background(), `INSERT INTO webhooks(workspace_id,name,url,events,sealed_secret,sealed_key_id)
		VALUES($1,'tap','https://hooks.example.com/x','{conversation.created,conversation.assigned,conversation.status_changed,conversation.customer_replied}','\x00','test')`,
		workspaceID); err != nil {
		t.Fatalf("add webhook: %v", err)
	}
}

// QueuedWebhooks counts the deliveries queued for a workspace.
func QueuedWebhooks(t testing.TB, db Querier, workspaceID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM webhook_deliveries WHERE workspace_id=$1`, workspaceID).Scan(&n); err != nil {
		t.Fatalf("count deliveries: %v", err)
	}
	return n
}
