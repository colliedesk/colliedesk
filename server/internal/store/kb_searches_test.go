package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func searchRow(t *testing.T, pool *pgxpool.Pool, id int64) (query, key string, results int, opened string) {
	t.Helper()
	err := pool.QueryRow(context.Background(), `SELECT query, query_key, results, COALESCE(opened_article_id::text, '')
		FROM kb_searches WHERE id=$1`, id).Scan(&query, &key, &results, &opened)
	if err != nil {
		t.Fatal(err)
	}
	return query, key, results, opened
}

// primaryHelpCenter makes the primary help center of workspace, as the team's first visit to the help
// center settings does, and returns its id: a public search is kept only on a help center.
func primaryHelpCenter(t *testing.T, pool *pgxpool.Pool, workspace string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `SELECT ensure_primary_help_center($1)::text`, workspace).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// secondHelpCenter adds a help center with handle to workspace and returns its id.
func secondHelpCenter(t *testing.T, pool *pgxpool.Pool, workspace, handle string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `INSERT INTO help_centers (workspace_id, handle, primary_help_center, enabled, title, locale)
		VALUES ($1, $2, false, true, $2, 'en') RETURNING id::text`, workspace, handle).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A reader's search is kept masked: an email address and a run of six or more digits never reach the
// table, neither in the words nor in the key they are grouped by.
func TestASearchIsStoredWithoutTheEmailAddressOrTheLongNumberInIt(t *testing.T) {
	pool := databasetest.Pool(t)
	s := store.New(pool)
	workspace := testWorkspace(t, pool, "kb-search-mask")
	primaryHelpCenter(t, pool, workspace)
	id, err := s.LogKBSearch(context.Background(), workspace, "", "Refund for Anna.Lee@example.com order 12345678", 0)
	if err != nil || id == 0 {
		t.Fatalf("log search = %d, %v", id, err)
	}
	query, key, results, opened := searchRow(t, pool, id)
	if query != "Refund for [email removed] order [number removed]" || key != "refund for [email removed] order [number removed]" {
		t.Fatalf("stored query=%q key=%q, want both masked", query, key)
	}
	if results != 0 || opened != "" {
		t.Fatalf("results=%d opened=%q, want 0 and nothing", results, opened)
	}
}

// One workspace keeps at most KBSearchesPerMinute searches a minute, over all its help centers: the
// next ones are not stored, on any of them, and another workspace still logs its own. The searches
// are written as each help center's reader, who sees only its own help center's rows.
func TestAWorkspaceLogsAtMostItsSearchesPerMinute(t *testing.T) {
	pool := databasetest.Pool(t)
	s := store.New(pool)
	ctx := context.Background()
	busy, quiet := testWorkspace(t, pool, "kb-search-busy"), testWorkspace(t, pool, "kb-search-quiet")
	primaryHelpCenter(t, pool, busy)
	second := secondHelpCenter(t, pool, busy, "second")
	primaryHelpCenter(t, pool, quiet)
	for index := range 120 {
		if id, err := s.LogKBSearch(ctx, busy, "", fmt.Sprintf("word %d", index), 1); err != nil || id == 0 {
			t.Fatalf("search %d = %d, %v; want it stored", index, id, err)
		}
	}
	for _, helpCenter := range []string{"", second} {
		if id, err := s.LogKBSearch(ctx, busy, helpCenter, "one more", 1); err != nil || id != 0 {
			t.Fatalf("search past the cap on help center %q = %d, %v; want 0 and no error", helpCenter, id, err)
		}
	}
	if id, err := s.LogKBSearch(ctx, quiet, "", "one more", 1); err != nil || id == 0 {
		t.Fatalf("another workspace's search = %d, %v; want it stored", id, err)
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM kb_searches WHERE workspace_id=$1`, busy).Scan(&stored); err != nil || stored != 120 {
		t.Fatalf("stored %d, %v; want 120", stored, err)
	}
}

// A workspace without a help center keeps no search, and a public search never makes one: the log
// and the open answer as for a search that was not kept.
func TestAWorkspaceWithoutAHelpCenterKeepsNoSearch(t *testing.T) {
	pool := databasetest.Pool(t)
	s := store.New(pool)
	ctx := context.Background()
	workspace := testWorkspace(t, pool, "kb-search-no-help-center")
	if id, err := s.LogKBSearch(ctx, workspace, "", "cable colours", 0); err != nil || id != 0 {
		t.Fatalf("search without a help center = %d, %v; want 0 and no error", id, err)
	}
	if err := s.OpenKBSearch(ctx, workspace, "", 1, "00000000-0000-0000-0000-000000000001"); err != nil {
		t.Fatalf("open without a help center: %v", err)
	}
	var searches, helpCenters int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM kb_searches WHERE workspace_id=$1),
		(SELECT count(*) FROM help_centers WHERE workspace_id=$1)`, workspace).Scan(&searches, &helpCenters); err != nil {
		t.Fatal(err)
	}
	if searches != 0 || helpCenters != 0 {
		t.Fatalf("searches=%d help centers=%d; want none of either", searches, helpCenters)
	}
}
