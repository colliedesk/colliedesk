package sandbox_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
	"github.com/jackc/pgx/v5"
)

// newSandbox creates a workspace with an empty sandbox and returns the admin who made both.
func newSandbox(t *testing.T) (*database.DB, auth.Principal, auth.WorkspaceRef) {
	t.Helper()
	db := database.New(databasetest.Pool(t))
	admin, ref := addSandbox(t, db, "Acme", "admin@acme.test")
	return db, admin, ref
}

// addSandbox creates a workspace named name with an empty sandbox in db.
func addSandbox(t *testing.T, db *database.DB, name, email string) (auth.Principal, auth.WorkspaceRef) {
	t.Helper()
	ctx := context.Background()
	service := auth.NewWithDB(db, "https://desk.example.com")
	_, link, err := service.CreateWorkspace(ctx, name, email)
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link, "?token=")
	redeemed, err := service.Redeem(ctx, token, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := service.Authenticate(ctx, redeemed.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := service.CreateSandbox(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	return admin, ref
}

func value[T any](t *testing.T, db *database.DB, workspaceID, sql string, args ...any) T {
	t.Helper()
	var out T
	if err := db.InWorkspace(context.Background(), workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&out)
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSeedFillsASandboxWithSampleWorkThatIsNotImported(t *testing.T) {
	db, admin, ref := newSandbox(t)
	service := sandbox.Service{DB: db}
	start := time.Now()

	if err := service.Seed(context.Background(), ref.ID, admin.Agent.Email); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded in %s", time.Since(start))

	for what, want := range map[string]struct {
		sql string
		n   int
	}{
		"conversations":            {`SELECT count(*) FROM conversations WHERE workspace_id=$1`, 14},
		"customers":                {`SELECT count(*) FROM contacts WHERE workspace_id=$1 AND email LIKE '%@example.com'`, 10},
		"other customers":          {`SELECT count(*) FROM contacts WHERE workspace_id=$1 AND email NOT LIKE '%@example.com'`, 0},
		"imported conversations":   {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND origin IS NOT NULL`, 0},
		"imported messages":        {`SELECT count(*) FROM messages WHERE workspace_id=$1 AND origin IS NOT NULL`, 0},
		"import ledger rows":       {`SELECT count(*) FROM import_items WHERE workspace_id=$1`, 0},
		"without a number":         {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND number IS NULL`, 0},
		"not on the email channel": {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND (channel<>'email' OR channel_id IS NULL)`, 0},
		"sends queued":             {`SELECT count(*) FROM channel_outbox WHERE workspace_id=$1`, 0},
		"assigned to the creator":  {`SELECT count(*) FROM conversations c JOIN agents a ON a.workspace_id=c.workspace_id AND a.id=c.assignee_id WHERE c.workspace_id=$1 AND a.email='admin@acme.test'`, 2},
		"waiting on the customer":  {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND status='pending'`, 1},
		"resolved":                 {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND status='resolved'`, 1},
		"older than two weeks":     {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND updated_at<now()-interval '14 days'`, 1},
		"newer than an hour":       {`SELECT count(*) FROM conversations WHERE workspace_id=$1 AND updated_at>now()-interval '1 hour'`, 2},
		"published articles":       {`SELECT count(*) FROM kb_articles WHERE workspace_id=$1 AND status='published'`, 4},
		"saved replies":            {`SELECT count(*) FROM saved_replies WHERE workspace_id=$1`, 3},
		"sample email channel":     {`SELECT count(*) FROM email_channels WHERE workspace_id=$1 AND support_address LIKE 'support@%.invalid'`, 1},
		"seeded":                   {`SELECT count(*) FROM workspaces WHERE id=$1 AND sandbox_seeded_at IS NOT NULL`, 1},
	} {
		if got := value[int](t, db, ref.ID, want.sql, ref.ID); got != want.n {
			t.Errorf("%s = %d, want %d", what, got, want.n)
		}
	}
	// Nothing of it lands in the workspace.
	if got := value[int](t, db, admin.Workspace.ID, `SELECT count(*) FROM conversations`); got != 0 {
		t.Errorf("conversations in the workspace = %d", got)
	}
}

func TestSeedRefusesAWorkspaceThatIsNoSandbox(t *testing.T) {
	db, admin, _ := newSandbox(t)

	err := (&sandbox.Service{DB: db}).Seed(context.Background(), admin.Workspace.ID, admin.Agent.Email)

	if err == nil {
		t.Fatal("seeded a real workspace")
	}
	for _, table := range []string{"conversations", "contacts", "channels", "kb_articles", "saved_replies"} {
		if got := value[int](t, db, admin.Workspace.ID, `SELECT count(*) FROM `+table+` WHERE workspace_id=$1`, admin.Workspace.ID); got != 0 {
			t.Errorf("%s in a real workspace = %d, want none", table, got)
		}
	}
}
