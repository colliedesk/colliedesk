package database

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// upgradeCheckFile is the check tests/upgrade-test.sh runs before and after the upgrade.
const upgradeCheckFile = "../../../tests/upgrade/check.sql"

// The upgrade test loads only the fixture files of the migrations the previous release has, so a
// fixture written after that release first runs there in a later upgrade. This runs the same check
// today on the whole fixture, every migration of this checkout and every file: it passes, it reads
// every help center through the reader role on every table that role reads (two help centers in acme,
// one of them in the trash, and two in beta), and it fails when a help center reads rows of another
// help center or of another workspace, or misses the nested collections whose top is wrong.
func TestUpgradeCheckPassesOnTheWholeFixtureAndCatchesAHelpCenterLeak(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	loadUpgradeFixture(t, pool)

	problems, checked := runUpgradeCheck(t, pool, nil)
	if len(problems) > 0 {
		t.Fatalf("tests/upgrade/check.sql on the whole fixture:\n%s", strings.Join(problems, "\n"))
	}
	var tables int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_policies
		WHERE schemaname = current_schema() AND policyname = 'help_center_isolation'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT h.id::text, w.slug || ' ' || COALESCE(h.handle, 'primary')
		FROM help_centers h JOIN workspaces w ON w.id = h.workspace_id ORDER BY 2`)
	if err != nil {
		t.Fatal(err)
	}
	helpCenters, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Name string }])
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, helpCenter := range helpCenters {
		names[helpCenter.Name] = helpCenter.ID
		if got := checked[helpCenter.ID]; got != tables {
			t.Errorf("the check read %d tables as the reader of %s, want all %d with a help_center_isolation policy",
				got, helpCenter.Name, tables)
		}
	}
	for _, name := range []string{"acme primary", "acme hardware", "acme legacy", "beta primary", "beta mobile"} {
		if names[name] == "" {
			t.Errorf("the fixture has no help center %s; have %v", name, names)
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	reader := query(t, pool, `SELECT roles[1]::text FROM pg_policies
		WHERE schemaname = current_schema() AND tablename = 'kb_articles' AND policyname = 'help_center_isolation'`)
	leaks := []struct {
		name, want string
		sql        []string
	}{
		{"a placement of another help center", "kb_collection_help_centers: the reader of help center " + names["beta primary"] +
			" reads 1 rows of its workspace that the help center does not show",
			[]string{`ALTER POLICY help_center_isolation ON kb_collection_help_centers USING (true)`}},
		{"nested collections that lost their top", "kb_collections: the reader of help center " + names["acme primary"] +
			" reads 1 of the 2 rows the help center shows",
			[]string{
				`ALTER TABLE kb_collections DISABLE TRIGGER USER`,
				`UPDATE kb_collections SET top_collection_id = id WHERE parent_id IS NOT NULL`,
			}},
		{"a help center of another workspace", "help_centers: the reader of help center " + names["acme primary"] +
			" reads 2 rows of other workspaces",
			[]string{
				`ALTER POLICY help_center_isolation ON help_centers USING (true)`,
				`CREATE POLICY upgrade_check_leak ON help_centers FOR SELECT TO ` + pgx.Identifier{reader}.Sanitize() + ` USING (true)`,
			}},
		{"a sandbox session opened from another workspace than the one it copies",
			"sessions_opened_from_session_id_fkey: 1 rows of sessions point at a row of sessions in another workspace",
			[]string{`UPDATE sessions SET opened_from_session_id = md5('session-beta-admin')::uuid WHERE id = md5('session-acme-sandbox')::uuid`}},
	}
	for _, leak := range leaks {
		problems, _ := runUpgradeCheck(t, pool, leak.sql)
		if !slices.Contains(problems, leak.want) {
			t.Errorf("with %s the check said:\n%s\nwant the line %q", leak.name, strings.Join(problems, "\n"), leak.want)
		}
	}
}

// runUpgradeCheck runs tests/upgrade/check.sql as tests/upgrade-test.sh does for a snapshot of the
// whole database without files, after the statements given, in a transaction it rolls back. It
// returns the problems and, for each help center, how many tables the check read as its reader.
func runUpgradeCheck(t *testing.T, pool *pgxpool.Pool, before []string) ([]string, map[string]int) {
	t.Helper()
	ctx := context.Background()
	contents, err := os.ReadFile(upgradeCheckFile)
	if err != nil {
		t.Fatal(err)
	}
	// Up to psql's output settings: the rest prints the snapshot and fails on a problem, which would
	// end the transaction before the problems can be read.
	check, _, found := strings.Cut(string(contents), `\pset`)
	if !found {
		t.Fatalf("%s has no \\pset line to stop at", upgradeCheckFile)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for _, statement := range append(before,
		`SET LOCAL upgrade.mode = 'snapshot'`, `SET LOCAL upgrade.workspace = ''`, `SET LOCAL upgrade.allow = 'allow'`,
		`CREATE TEMP TABLE input (kind text, a text, b text, c text) ON COMMIT DROP`,
		`INSERT INTO input (kind) VALUES ('nofiles')`, check) {
		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatalf("%v\n%.300s", err, statement)
		}
	}
	rows, err := tx.Query(ctx, `SELECT problem FROM problems ORDER BY problem`)
	if err != nil {
		t.Fatal(err)
	}
	problems, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	checked := map[string]int{}
	rows, err = tx.Query(ctx, `SELECT help_center_id::text, tables FROM help_center_checked`)
	if err != nil {
		t.Fatal(err)
	}
	counts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		ID     string
		Tables int
	}])
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range counts {
		checked[count.ID] = count.Tables
	}
	return problems, checked
}
