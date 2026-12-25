package database

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The reader of a help center reads the name of an article's author and nothing else of the team: the
// agents who wrote an article that help center holds, and only their display and public names. An
// author whose articles are all on another help center, a member who wrote nothing and every agent of
// another workspace stay out of reach, and no column holding an address can be read at all (#822).
func TestAHelpCenterReaderReadsOnlyTheNamesOfItsOwnAuthors(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	s := seedHelpCenters(t, pool)
	db := New(pool)
	agent := func(workspace, email, name string, article string) string {
		t.Helper()
		var id string
		if err := db.InWorkspace(ctx, workspace, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,$2,$3,'agent') RETURNING id::text`,
				workspace, email, name).Scan(&id); err != nil {
				return err
			}
			if article == "" {
				return nil
			}
			_, err := tx.Exec(ctx, `UPDATE kb_articles SET author_agent_id=$3 WHERE workspace_id=$1 AND id=$2`, workspace, article, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	var betaArticle string
	if err := db.InWorkspace(ctx, s.ids.b, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id::text FROM kb_articles WHERE workspace_id=$1 AND number=1`, s.ids.b).Scan(&betaArticle)
	}); err != nil {
		t.Fatal(err)
	}
	primaryAuthor := agent(s.ids.a, "pia@alpha.example", "Pia Primary", s.first)
	secondAuthor := agent(s.ids.a, "sam@alpha.example", "Sam Second", s.secondOnly)
	agent(s.ids.a, "nora@alpha.example", "Nora Nothing", "")
	agent(s.ids.b, "bea@beta.example", "Bea Beta", betaArticle)

	names := func(helpCenter string) []string {
		t.Helper()
		var got []string
		if err := db.InHelpCenter(ctx, s.ids.a, helpCenter, func(tx pgx.Tx) error {
			// Deliberately unfiltered: row-level security alone must scope it.
			rows, err := tx.Query(ctx, `SELECT id::text||' '||display_name||' '||COALESCE(public_name,'') FROM agents ORDER BY display_name`)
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
	if got, want := names(s.primary), []string{primaryAuthor + " Pia Primary "}; !slices.Equal(got, want) {
		t.Errorf("reader of the primary reads agents %q, want %q", got, want)
	}
	// The primary's article is also listed on the second help center, so its author is read there too.
	if got, want := names(s.second), []string{primaryAuthor + " Pia Primary ", secondAuthor + " Sam Second "}; !slices.Equal(got, want) {
		t.Errorf("reader of the second help center reads agents %q, want %q", got, want)
	}
	for _, column := range []string{"email", "role", "deactivated_at", "*"} {
		err := db.InHelpCenter(ctx, s.ids.a, s.primary, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT `+column+` FROM agents`)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("reader reading agents.%s: %v, want permission denied", column, err)
		}
	}
	err := db.InHelpCenter(ctx, s.ids.a, s.primary, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE agents SET public_name='x'`)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Errorf("reader writing agents: %v, want permission denied", err)
	}
}
