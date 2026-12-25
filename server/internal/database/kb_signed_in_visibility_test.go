package database

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

const kbSignedInVisibilityMigration = "20261221090000-kb-signed-in-visibility.up.sql"

// shownArticles returns the ids kb_help_center_shown_articles returns to a reader of helpCenter, as a
// visitor who signed in or not.
func shownArticles(t *testing.T, db *DB, workspace, helpCenter string, signedIn bool, view string) map[string]bool {
	t.Helper()
	ctx := context.Background()
	if signedIn {
		ctx = WithSignedInVisitor(ctx)
	}
	seen := map[string]bool{}
	err := db.InHelpCenter(ctx, workspace, helpCenter, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT a.id::text FROM `+view+` v JOIN kb_articles a ON a.workspace_id=v.workspace_id AND a.id=v.id`)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, id := range got {
			seen[id] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

// An article or collection kept for signed-in customers is on the help center only for a visitor who
// signed in, never in help chat, and mixed with help chat it is agents only. The public view, and the
// shown view for a visitor who did not sign in, read exactly what they read before. Rolled back, every
// signed_in row becomes agents, never everyone.
func TestSignedInVisibilityShowsOnlyToSignedInVisitorsAndRollsBackToAgents(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s := seedHelpCenters(t, pool)
	db := New(pool)
	var signedIn, inSigned, mixed, signedCollection string
	err := db.InWorkspace(ctx, s.ids.a, func(tx pgx.Tx) error {
		row := func(sql string, args ...any) string {
			t.Helper()
			var id string
			if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			return id
		}
		ws := s.ids.a
		signedCollection = row(`INSERT INTO kb_collections(workspace_id,name,slug,visibility) VALUES($1,'Members','members','signed_in') RETURNING id::text`, ws)
		chat := row(`INSERT INTO kb_collections(workspace_id,name,slug,visibility) VALUES($1,'Chat','chat','help_chat') RETURNING id::text`, ws)
		signedIn = row(`INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,visibility) VALUES($1,$2,10,'Own','own','text','signed_in') RETURNING id::text`, ws, s.docs)
		inSigned = row(`INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md) VALUES($1,$2,11,'In','in','text') RETURNING id::text`, ws, signedCollection)
		mixed = row(`INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,visibility) VALUES($1,$2,12,'Mixed','mixed','text','signed_in') RETURNING id::text`, ws, chat)
		row(`INSERT INTO kb_article_translations(workspace_id,article_id,locale,title,body_md,slug) VALUES($1,$2,'fr','Propre','text','p') RETURNING article_id::text`, ws, signedIn)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE kb_articles SET status='published', published_at=now()`,
		`UPDATE kb_article_translations SET status='published', published_at=now()`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	public := shownArticles(t, db, s.ids.a, s.primary, false, "kb_help_center_public_articles")
	if !public[s.first] || public[signedIn] || public[inSigned] || public[mixed] {
		t.Errorf("the public view reads %v; want article 1 and none kept for signed-in customers", public)
	}
	if anonymous := shownArticles(t, db, s.ids.a, s.primary, false, "kb_help_center_shown_articles"); !maps.Equal(anonymous, public) {
		t.Errorf("a visitor who did not sign in reads %v; want the public view's %v", anonymous, public)
	}
	if signedPublic := shownArticles(t, db, s.ids.a, s.primary, true, "kb_help_center_public_articles"); !maps.Equal(signedPublic, public) {
		t.Errorf("the public view for a signed-in visitor reads %v; want %v", signedPublic, public)
	}
	signed := shownArticles(t, db, s.ids.a, s.primary, true, "kb_help_center_shown_articles")
	want := maps.Clone(public)
	want[signedIn], want[inSigned] = true, true
	if !maps.Equal(signed, want) {
		t.Errorf("a signed-in visitor reads %v; want %v (mixed with help chat is agents only)", slices.Sorted(maps.Keys(signed)), slices.Sorted(maps.Keys(want)))
	}
	var otherPrimary string
	if err := db.InWorkspace(ctx, s.ids.b, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT primary_help_center_id($1)::text`, s.ids.b).Scan(&otherPrimary)
	}); err != nil {
		t.Fatal(err)
	}
	if other := shownArticles(t, db, s.ids.b, otherPrimary, true, "kb_help_center_shown_articles"); other[signedIn] || other[inSigned] {
		t.Errorf("a signed-in visitor of another workspace reads %v", other)
	}
	if chat := helpChatArticles(t, db, s.ids.a, s.primary, true); chat[signedIn] || chat[inSigned] || chat[mixed] {
		t.Errorf("help chat reads %v; want no article kept for signed-in customers", chat)
	}
	// Help chat begun with a signed-in context still never reads them.
	err = db.InHelpChat(WithSignedInVisitor(ctx), s.ids.a, s.primary, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM kb_help_center_shown_articles WHERE id=ANY($1::uuid[])`, []string{signedIn, inSigned}).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("a help chat transaction with a signed-in visitor reads %d articles kept for signed-in customers", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var translations int
	err = db.InHelpCenter(WithSignedInVisitor(ctx), s.ids.a, s.primary, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM kb_help_center_shown_translations WHERE article_id=$1`, signedIn).Scan(&translations)
	})
	if err != nil || translations != 1 {
		t.Errorf("a signed-in visitor reads %d translations of the signed-in article, err=%v; want 1", translations, err)
	}
	names := map[string]string{}
	err = db.InWorkspace(ctx, s.ids.a, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, kb_visibility_name(visibility_rank) FROM kb_article_visibility WHERE id=ANY($1::uuid[])`, []string{signedIn, inSigned, mixed, s.first})
		if err != nil {
			return err
		}
		var id, name string
		_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil })
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if names[signedIn] != "signed_in" || names[inSigned] != "signed_in" || names[mixed] != "agents" || names[s.first] != "everyone" {
		t.Errorf("effective visibilities %v; want signed_in, signed_in, agents for signed_in with help_chat, and everyone for article 1", names)
	}

	if err := rollbackThrough(ctx, pool, kbSignedInVisibilityMigration); err != nil {
		t.Fatalf("down: %v", err)
	}
	var articles, collections int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM kb_articles WHERE id=ANY($1::uuid[]) AND visibility='agents'),
		(SELECT count(*) FROM kb_collections WHERE id=$2 AND visibility='agents')`, []string{signedIn, mixed}, signedCollection).Scan(&articles, &collections); err != nil {
		t.Fatal(err)
	}
	if articles != 2 || collections != 1 {
		t.Errorf("after the down migration %d articles and %d collections kept for signed-in customers are agents only; want 2 and 1", articles, collections)
	}
	if after := shownArticles(t, db, s.ids.a, s.primary, false, "kb_help_center_public_articles"); !maps.Equal(after, public) {
		t.Errorf("after the down migration the public view reads %v; want %v", after, public)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
