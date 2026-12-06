package retention_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// conversationTagged tags the workspace's conversation, which queues it for the team report.
func (e *env) conversationTagged(t *testing.T, workspaceID string) {
	t.Helper()
	e.exec(t, `WITH tag AS (INSERT INTO tags(workspace_id,name) VALUES($1,'billing') ON CONFLICT (workspace_id,name) DO UPDATE SET name=excluded.name RETURNING id)
		INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id) SELECT $1,c.id,tag.id FROM conversations c, tag WHERE c.workspace_id=$1`, workspaceID)
}

// A workspace whose conversation has a tag is deleted whole: its tags going with it queue nothing for
// the team report, and what was queued goes with the workspace.
func TestAWorkspaceWhoseConversationHasATagIsDeleted(t *testing.T) {
	e := newEnv(t)
	a := e.workspace(t, "Alpha", "2026-11-01T00:00:00Z", "ann@alpha.example")
	e.conversationTagged(t, a.ID)

	e.run(t, "2027-10-02T00:00:00Z")
	if got := e.run(t, "2027-11-01T00:00:00Z"); got.Deleted != 1 || e.exists(t, a.ID) {
		t.Fatalf("workspace with a tagged conversation: %+v, still there %v", got, e.exists(t, a.ID))
	}
	if left := e.dataRows(t, a.ID); len(left) != 0 {
		t.Fatalf("rows left after the delete: %v", left)
	}
}

// A tag taken off a conversation that stays is queued for the team report; one deleted with its
// conversation is not.
func TestATagTakenOffIsQueuedForTheTeamReportAndADeletedConversationIsNot(t *testing.T) {
	e := newEnv(t)
	a := e.workspace(t, "Alpha", "2026-11-01T00:00:00Z", "ann@alpha.example")
	e.conversationTagged(t, a.ID)
	ctx := context.Background()
	queued := func() (count int) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM report_changes WHERE workspace_id=$1`, a.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	e.exec(t, `DELETE FROM report_changes WHERE workspace_id=$1`, a.ID)
	if err := e.db.InWorkspace(ctx, a.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM conversation_tags WHERE workspace_id=$1`, a.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := queued(); got != 1 {
		t.Fatalf("a tag taken off queued %d changes, want 1", got)
	}
	e.conversationTagged(t, a.ID)
	e.exec(t, `DELETE FROM report_changes WHERE workspace_id=$1`, a.ID)
	if err := e.db.InWorkspace(ctx, a.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM conversations WHERE workspace_id=$1`, a.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := queued(); got != 0 {
		t.Fatalf("a deleted conversation queued %d changes, want none", got)
	}
}
