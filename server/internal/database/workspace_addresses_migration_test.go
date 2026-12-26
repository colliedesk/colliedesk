package database

import (
	"context"
	"testing"
)

const workspaceAddressesMigration = "20270103090000-workspace-addresses.up.sql"

// An upgrade keeps the address every workspace has, and from then on an address a workspace left is still its
// own. Deleting the workspace frees its addresses.
func TestWorkspaceAddressesMigrationKeepsEveryAddressWithItsWorkspace(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	for _, name := range upMigrations(t) {
		if name < workspaceAddressesMigration {
			if err := applyMigration(ctx, pool, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspaces(slug,name) VALUES('acme','Acme'),('beta','Beta')`); err != nil {
		t.Fatal(err)
	}
	for _, name := range upMigrations(t) {
		if name >= workspaceAddressesMigration {
			if err := applyMigration(ctx, pool, name); err != nil {
				t.Fatalf("upgrade: %v", err)
			}
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE workspaces SET slug='acme-help' WHERE slug='acme'`); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE workspaces SET slug='acme' WHERE slug='beta'`); err == nil {
		t.Fatal("another workspace took a former address")
	}
	created, err := pool.Exec(ctx, `INSERT INTO workspaces(slug,name) VALUES('acme','New Acme') ON CONFLICT (slug) DO NOTHING`)
	if err != nil || created.RowsAffected() != 0 {
		t.Fatalf("a new workspace on a former address: %d rows, %v; want none and no error", created.RowsAffected(), err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM workspaces WHERE slug='acme-help'`); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"acme", "acme-help"} {
		created, err := pool.Exec(ctx, `INSERT INTO workspaces(slug,name) VALUES($1,'New Acme')`, slug)
		if err != nil || created.RowsAffected() != 1 {
			t.Fatalf("%s after its workspace was deleted: %d rows, %v; want one", slug, created.RowsAffected(), err)
		}
	}
}
