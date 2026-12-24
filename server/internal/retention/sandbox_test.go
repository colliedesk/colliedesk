package retention_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/jackc/pgx/v5"
)

// sandbox gives a workspace a sandbox with one stored file, as auth.CreateSandbox does, and returns its
// id and the file's key.
func (e *env) sandbox(t *testing.T, parent string) (string, string) {
	t.Helper()
	ctx := context.Background()
	var id string
	if err := e.db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `WITH s AS (INSERT INTO workspaces(slug,name,trial_ends_at,sandbox_of)
				SELECT slug||'-sandbox',name||' sandbox',timestamptz '2126-01-01',id FROM workspaces WHERE id=$1 RETURNING id)
			INSERT INTO workspace_comp_plans(workspace_id,plan,granted_by,granted_at) SELECT id,'team25','sandbox',now() FROM s RETURNING workspace_id::text`, parent).Scan(&id)
	}); err != nil {
		t.Fatal(err)
	}
	object, err := e.disk.Put(ctx, id, bytes.NewReader([]byte("sandbox upload")), -1)
	if err != nil {
		t.Fatal(err)
	}
	return id, object.Key
}

func TestDeletingAWorkspaceTakesItsSandboxAndItsFilesWithIt(t *testing.T) {
	e := newEnv(t)
	a := e.workspace(t, "Alpha", "2026-11-01T00:00:00Z", "ann@alpha.example")
	sandbox, key := e.sandbox(t, a.ID)

	// A sandbox is never locked, so it gets no notice of its own.
	if got := e.run(t, "2027-10-02T00:00:00Z"); got.Noticed != 1 || e.mailer.count() != 1 {
		t.Fatalf("notice day: %+v, mails %d", got, e.mailer.count())
	}
	if got := e.run(t, "2027-11-01T00:00:00Z"); got.Deleted != 1 {
		t.Fatalf("deletion day: %+v", got)
	}

	if e.exists(t, a.ID) || e.exists(t, sandbox) {
		t.Error("the workspace or its sandbox stayed")
	}
	if e.blobExists(key) {
		t.Error("the sandbox's file stayed outside the trash")
	}
}

func TestAFailedDeletionKeepsTheSandboxAndItsFiles(t *testing.T) {
	e := newEnv(t)
	a := e.workspace(t, "Alpha", "2026-11-01T00:00:00Z", "ann@alpha.example")
	sandbox, key := e.sandbox(t, a.ID)
	e.run(t, "2027-10-02T00:00:00Z")
	e.failDeletes(t, true)
	e.now = at("2027-11-01T00:00:00Z")

	if _, err := e.service.Run(context.Background()); err == nil {
		t.Fatal("run must report the failed delete")
	}

	if !e.exists(t, sandbox) || !e.blobExists(key) || !e.blobExists(a.Keys[0]) {
		t.Errorf("sandbox %v, its file %v, the workspace's file %v", e.exists(t, sandbox), e.blobExists(key), e.blobExists(a.Keys[0]))
	}
}
