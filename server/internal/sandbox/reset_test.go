package sandbox_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
	"github.com/jackc/pgx/v5"
)

func run(t *testing.T, db *database.DB, workspaceID, sql string, args ...any) {
	t.Helper()
	if err := db.InWorkspace(context.Background(), workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func disk(t *testing.T) (*attachments.LocalDisk, string) {
	t.Helper()
	root := t.TempDir()
	storage, err := attachments.NewLocalDisk(root)
	if err != nil {
		t.Fatal(err)
	}
	return storage, root
}

// files lists every stored file below root.
func files(t *testing.T, root string) string {
	t.Helper()
	var found []string
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			found = append(found, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(found, "\n")
}

// attach stores a file and attaches it to the newest message of the workspace.
func attach(t *testing.T, db *database.DB, storage *attachments.LocalDisk, workspaceID, content string) {
	t.Helper()
	object, err := storage.Put(context.Background(), workspaceID, strings.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	run(t, db, workspaceID, `INSERT INTO attachments(workspace_id,message_id,filename,content_type,size,sha256,storage_key)
		SELECT $1,id,'note.txt','text/plain',$2,$3,$4 FROM messages WHERE workspace_id=$1 ORDER BY created_at DESC LIMIT 1`,
		workspaceID, object.Size, object.SHA256, object.Key)
}

const contents = `SELECT concat_ws('/',
	(SELECT count(*) FROM conversations WHERE workspace_id=$1), (SELECT count(*) FROM contacts WHERE workspace_id=$1),
	(SELECT count(*) FROM tags WHERE workspace_id=$1), (SELECT count(*) FROM saved_replies WHERE workspace_id=$1),
	(SELECT count(*) FROM kb_articles WHERE workspace_id=$1), (SELECT count(*) FROM kb_collections WHERE workspace_id=$1),
	(SELECT count(*) FROM arrival_rules WHERE workspace_id=$1), (SELECT count(*) FROM attachments WHERE workspace_id=$1),
	(SELECT count(*) FROM channels WHERE workspace_id=$1), (SELECT count(*) FROM import_items WHERE workspace_id=$1))`

const people = `SELECT concat_ws('/', (SELECT count(*) FROM agents WHERE workspace_id=$1), (SELECT count(*) FROM sessions WHERE workspace_id=$1),
	(SELECT count(*) FROM roles WHERE workspace_id=$1))`

func TestResetBringsTheSampleWorkBackAndKeepsMembersAndTokens(t *testing.T) {
	ctx := context.Background()
	db, admin, ref := newSandbox(t)
	storage, root := disk(t)
	service := &sandbox.Service{DB: db, Storage: storage}
	if err := service.Seed(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
	seeded := value[string](t, db, ref.ID, contents, ref.ID)
	if seeded != "14/10/6/3/4/1/0/0/1/0" {
		t.Fatalf("seeded = %s", seeded)
	}
	run(t, db, ref.ID, `INSERT INTO sessions(workspace_id,agent_id,token_hash,role_ceiling,label,expires_at)
		SELECT $1,id,'kept-token','admin','bot',now()+interval '1 day' FROM agents WHERE workspace_id=$1`, ref.ID)
	members := value[string](t, db, ref.ID, people, ref.ID)
	// What someone did while trying things out: all of it goes.
	attach(t, db, storage, ref.ID, "tried an upload")
	run(t, db, ref.ID, `INSERT INTO tags(workspace_id,name) VALUES($1,'mine')`, ref.ID)
	run(t, db, ref.ID, `DELETE FROM conversations WHERE workspace_id=$1 AND status='resolved'`, ref.ID)
	run(t, db, ref.ID, `INSERT INTO arrival_rules(workspace_id,name,priority,position,conditions) VALUES($1,'mine','urgent',1,'[{"field":"subject","op":"contains","value":"x"}]')`, ref.ID)
	// A seed that stopped half way leaves its ledger, which would refuse the next one.
	run(t, db, ref.ID, `INSERT INTO import_items(workspace_id,source,entity,source_id,status) VALUES($1,'bundle:sandbox','ticket','vip-outage','done')`, ref.ID)

	if err := service.Reset(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}

	if got := value[string](t, db, ref.ID, contents, ref.ID); got != seeded {
		t.Errorf("after reset = %s, want %s", got, seeded)
	}
	if got := value[string](t, db, ref.ID, people, ref.ID); got != members {
		t.Errorf("members, tokens and roles = %s, want %s", got, members)
	}
	if left := files(t, root); left != "" {
		t.Errorf("files left = %s", left)
	}
	if !value[bool](t, db, ref.ID, `SELECT sandbox_seeded_at IS NOT NULL FROM workspaces WHERE id=$1`, ref.ID) {
		t.Error("not marked seeded")
	}
}

func TestResetAndDeleteNeverTouchAWorkspaceThatIsNoSandbox(t *testing.T) {
	ctx := context.Background()
	db, admin, ref := newSandbox(t)
	storage, root := disk(t)
	real := admin.Workspace.ID
	run(t, db, real, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Real Customer','real@customer.test')`, real)
	run(t, db, real, `INSERT INTO tags(workspace_id,name) VALUES($1,'billing')`, real)
	if _, err := storage.Put(ctx, real, strings.NewReader("real file"), 9); err != nil {
		t.Fatal(err)
	}
	before := value[string](t, db, real, contents, real)
	stored := files(t, root)
	service := &sandbox.Service{DB: db, Storage: storage}

	if err := service.Reset(ctx, real, admin.Agent.Email); err == nil {
		t.Error("reset a real workspace")
	}
	if err := service.Delete(ctx, real, ref.ID); err != nil {
		t.Error(err)
	}
	// Named as the sandbox of the wrong workspace, a sandbox stays too.
	if err := service.Delete(ctx, ref.ID, ref.ID); err != nil {
		t.Error(err)
	}

	if got := value[string](t, db, real, contents, real); got != before {
		t.Errorf("real workspace = %s, want %s", got, before)
	}
	if got := files(t, root); got != stored {
		t.Errorf("files = %q, want %q", got, stored)
	}
	for _, id := range []string{real, ref.ID} {
		if value[int](t, db, id, `SELECT count(*) FROM workspaces WHERE id=$1`, id) != 1 {
			t.Errorf("workspace %s is gone", id)
		}
	}
}

func TestDeleteRemovesTheSandboxAndItsFiles(t *testing.T) {
	ctx := context.Background()
	db, admin, ref := newSandbox(t)
	storage, root := disk(t)
	service := &sandbox.Service{DB: db, Storage: storage}
	if err := service.Seed(ctx, ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
	attach(t, db, storage, ref.ID, "sandbox upload")
	if _, err := storage.Put(ctx, admin.Workspace.ID, strings.NewReader("real file"), 9); err != nil {
		t.Fatal(err)
	}

	if err := service.Delete(ctx, ref.ID, admin.Workspace.ID); err != nil {
		t.Fatal(err)
	}
	// Twice is once.
	if err := service.Delete(ctx, ref.ID, admin.Workspace.ID); err != nil {
		t.Fatal(err)
	}

	if value[int](t, db, ref.ID, `SELECT count(*) FROM workspaces WHERE id=$1`, ref.ID) != 0 {
		t.Error("the sandbox is still there")
	}
	left := files(t, root)
	if strings.Contains(left, ref.ID) || !strings.Contains(left, admin.Workspace.ID) {
		t.Errorf("files left = %q", left)
	}
}
