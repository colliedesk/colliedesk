package database

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/migrations"
	"github.com/jackc/pgx/v5"
)

const agentNamesMigration = "20261230145207-agent-first-last-names.up.sql"

// An install that already has a team gets empty first and last names: nothing is guessed from a display
// name, every display name stays as it was, and the server version before this one, which names no new
// column, still adds and renames people.
func TestAgentNamesMigrationKeepsExistingPeopleAndThePreviousServerWorking(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	for _, name := range upMigrations(t) {
		if name == agentNamesMigration {
			continue
		}
		contents, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(contents)); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES($1)`, name); err != nil {
			t.Fatal(err)
		}
	}
	db := New(pool)
	privileged := func(do func(tx pgx.Tx) error) {
		t.Helper()
		if err := db.Privileged(ctx, PrivilegeMigrate, do); err != nil {
			t.Fatal(err)
		}
	}
	var workspaceID string
	addPerson := func(email, name string) {
		t.Helper()
		if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO agents(workspace_id,email,role,display_name) VALUES($1,$2,'agent',$3)`, workspaceID, email, name)
			return err
		}); err != nil {
			t.Fatalf("add %s as the previous server does: %v", email, err)
		}
	}
	privileged(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('names-co','Names Co') RETURNING id::text`).Scan(&workspaceID)
	})
	addPerson("tu@names.example", "Hoàng Tú")
	addPerson("none@names.example", "")

	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	addPerson("later@names.example", "Added Later")
	read := func(columns string) []string {
		t.Helper()
		var got []string
		if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT `+columns+` FROM agents ORDER BY created_at,email`)
			if err != nil {
				return err
			}
			got, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := []string{"||Hoàng Tú|open", "|||open", "||Added Later|open"}
	got := read(`first_name||'|'||last_name||'|'||display_name||'|'||CASE WHEN name_asked_at IS NULL THEN 'open' ELSE 'closed' END`)
	if len(got) != len(want) {
		t.Fatalf("people after the upgrade = %q, want %q", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Errorf("person %d after the upgrade = %q, want %q", index, got[index], want[index])
		}
	}
	if err := rollbackThrough(ctx, pool, agentNamesMigration); err != nil {
		t.Fatalf("down: %v", err)
	}
	if names := read(`display_name`); len(names) != 3 || names[0] != "Hoàng Tú" || names[2] != "Added Later" {
		t.Fatalf("display names after the rollback = %q", names)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
