package database

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

const sandboxMigration = "20261226100000-sandbox-workspaces.up.sql"

// An older image does not know sandbox_of and would treat a sandbox as a real workspace and send its
// replies, so rolling back removes the sandboxes first and leaves the real workspaces alone.
func TestSandboxDownDeletesSandboxesOnly(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up: %v", err)
	}
	err := New(pool).Privileged(ctx, PrivilegeMigrate, func(tx pgx.Tx) error {
		var parent string
		if err := tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('down-co','Down Co') RETURNING id::text`).Scan(&parent); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO workspaces(slug,name,sandbox_of) VALUES('down-co-sandbox','Down Co',$1)`, parent)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rollbackThrough(ctx, pool, sandboxMigration); err != nil {
		t.Fatalf("down: %v", err)
	}
	var slugs []string
	rows, err := pool.Query(ctx, `SELECT slug FROM workspaces ORDER BY slug`)
	if err == nil {
		slugs, err = pgx.CollectRows(rows, pgx.RowTo[string])
	}
	if err != nil || len(slugs) != 1 || slugs[0] != "down-co" {
		t.Fatalf("workspaces after the down = %q err=%v, want only down-co", slugs, err)
	}
}
