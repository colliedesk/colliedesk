package database

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TestTheHelpCenterReaderLogsSearchesOnlyOnItsOwnHelpCenter: the public site keeps a search and the
// article opened from it as the reader of the help center it serves (#787). The reader adds a row of
// that help center only, never one naming another help center or workspace, never reads the stored
// words, and records an open only on its own help center's rows; the per-minute cap still counts the
// whole workspace, and a search that found nothing still queues a gap.
func TestTheHelpCenterReaderLogsSearchesOnlyOnItsOwnHelpCenter(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s := seedHelpCenters(t, pool)
	db := New(pool)
	var otherPrimary string
	if err := db.InWorkspace(ctx, s.ids.b, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT ensure_primary_help_center($1)::text`, s.ids.b).Scan(&otherPrimary)
	}); err != nil {
		t.Fatal(err)
	}
	// A search of the second help center and one of the other workspace, kept as the app role.
	var onSecond int64
	if err := db.InWorkspace(ctx, s.ids.a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
			VALUES($1,$2,'second words','second words',1) RETURNING id`, s.ids.a, s.second).Scan(&onSecond)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InWorkspace(ctx, s.ids.b, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
			VALUES($1,$2,'beta words','beta words',1)`, s.ids.b, otherPrimary)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	asReader := func(fn func(tx pgx.Tx) error) error { return db.InHelpCenter(ctx, s.ids.a, s.primary, fn) }
	refused := func(what string, err error) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s = %v, want a permission or row-level security refusal (42501)", what, err)
		}
	}

	// Its own help center: kept, and a search that found nothing queues a gap.
	var kept int64
	if err := asReader(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
			VALUES($1,$2,'reset password','reset password',0) RETURNING id`, s.ids.a, s.primary).Scan(&kept)
	}); err != nil {
		t.Fatalf("the reader keeps a search of its own help center: %v", err)
	}

	for what, args := range map[string][2]string{
		"a search naming another help center of the workspace": {s.ids.a, s.second},
		"a search naming another workspace":                    {s.ids.b, s.primary},
		"a search naming another workspace's help center":      {s.ids.b, otherPrimary},
	} {
		refused(what, asReader(func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
				VALUES($1,$2,'words','words',1)`, args[0], args[1])
			return err
		}))
	}
	for what, insert := range map[string]string{
		"a search with an opened article": `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results,opened_article_id)
			VALUES($1,$2,'w','w',1,$3)`,
		"a search with a contact click": `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results,contacted_at)
			VALUES($1,$2,'w','w',0,now())`,
		"a search with its own time": `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results,created_at)
			VALUES($1,$2,'w','w',1,now() - interval '1 day')`,
		"a search with its own id": `INSERT INTO kb_searches(id,workspace_id,help_center_id,query,query_key,results)
			OVERRIDING SYSTEM VALUE VALUES(1000000,$1,$2,'w','w',1)`,
	} {
		refused(what, asReader(func(tx pgx.Tx) error {
			args := []any{s.ids.a, s.primary}
			if what == "a search with an opened article" {
				args = append(args, s.first)
			}
			_, err := tx.Exec(ctx, insert, args...)
			return err
		}))
	}
	refused("reading the stored words", asReader(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT query FROM kb_searches`)
		return err
	}))
	refused("reading the folded words", asReader(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT query_key FROM kb_searches`)
		return err
	}))
	refused("changing the stored words", asReader(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE kb_searches SET query='x' WHERE id=$1`, kept)
		return err
	}))

	// An open is recorded on its own help center's row only.
	opened := func(id int64) int64 {
		t.Helper()
		var updated int64
		if err := asReader(func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE kb_searches SET opened_article_id=$2 WHERE id=$1 AND opened_article_id IS NULL`, id, s.first)
			updated = tag.RowsAffected()
			return err
		}); err != nil {
			t.Fatalf("record an open of search %d: %v", id, err)
		}
		return updated
	}
	if got := opened(onSecond); got != 0 {
		t.Errorf("the reader recorded an open on another help center's search: %d rows", got)
	}
	if got := opened(kept); got != 1 {
		t.Errorf("the reader recorded an open on its own search: %d rows, want 1", got)
	}

	// The cap counts the whole workspace, both help centers, and nothing of another workspace.
	var count int
	if err := asReader(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT kb_searches_in_last_minute()`).Scan(&count)
	}); err != nil {
		t.Fatalf("count the workspace's searches of the minute as the reader: %v", err)
	}
	if count != 2 {
		t.Errorf("searches of the minute counted as the reader = %d, want 2 (both help centers of the workspace)", count)
	}

	// The search that found nothing is queued for gaps, in its own workspace.
	var queued int
	if err := db.InWorkspace(ctx, s.ids.a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM kb_gap_pending WHERE kind='search_no_result' AND source_id=$1::bigint::text`,
			kept).Scan(&queued)
	}); err != nil {
		t.Fatal(err)
	}
	if queued != 1 {
		t.Errorf("gap queue entries for the reader's search that found nothing = %d, want 1", queued)
	}

	// Written outside a workspace transaction (an owner fixture, a restore), a search queues nothing
	// and is not refused.
	var outside int64
	if err := pool.QueryRow(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
		VALUES($1,$2,'restored','restored',0) RETURNING id`, s.ids.a, s.primary).Scan(&outside); err != nil {
		t.Fatalf("an owner insert: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM kb_gap_pending WHERE kind='search_no_result' AND source_id=$1::bigint::text`,
		outside).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Errorf("an owner insert queued %d gaps, want 0", queued)
	}
}

// TestTheSearchLogFunctionsKeepToTheirWorkspaceWhenRestoredWithoutOwners: restored with --no-owner, the
// cap's count and the gap trigger belong to the restoring superuser, whom row security does not bind.
// Each still keeps to the workspace in app.workspace_id: the count sees no other workspace's searches,
// and a search written outside a workspace transaction queues no gap.
func TestTheSearchLogFunctionsKeepToTheirWorkspaceWhenRestoredWithoutOwners(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var super bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil {
		t.Fatal(err)
	}
	if !super {
		t.Skip("the test database user is not a superuser, so it cannot stand in for a --no-owner restore")
	}
	s := seedHelpCenters(t, pool)
	db := New(pool)
	var otherPrimary string
	if err := db.InWorkspace(ctx, s.ids.b, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT ensure_primary_help_center($1)::text`, s.ids.b).Scan(&otherPrimary); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
			VALUES($1,$2,'beta words','beta words',1)`, s.ids.b, otherPrimary)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER FUNCTION kb_searches_in_last_minute() OWNER TO CURRENT_USER;
		ALTER FUNCTION kb_gap_search_logged() OWNER TO CURRENT_USER`); err != nil {
		t.Fatal(err)
	}

	var kept int64
	var count int
	if err := db.InHelpCenter(ctx, s.ids.a, s.primary, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
			VALUES($1,$2,'reset password','reset password',0) RETURNING id`, s.ids.a, s.primary).Scan(&kept); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT kb_searches_in_last_minute()`).Scan(&count)
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("searches of the minute counted by a superuser-owned function = %d, want 1 (this workspace's only)", count)
	}

	var outside int64
	if err := pool.QueryRow(ctx, `INSERT INTO kb_searches(workspace_id,help_center_id,query,query_key,results)
		VALUES($1,$2,'restored','restored',0) RETURNING id`, s.ids.a, s.primary).Scan(&outside); err != nil {
		t.Fatal(err)
	}
	queued := func(id int64) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM kb_gap_pending WHERE kind='search_no_result' AND source_id=$1::bigint::text`,
			id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := queued(kept); got != 1 {
		t.Errorf("the reader's search that found nothing queued %d gaps, want 1", got)
	}
	if got := queued(outside); got != 0 {
		t.Errorf("a search written outside a workspace transaction queued %d gaps under a superuser-owned trigger, want 0", got)
	}
}
