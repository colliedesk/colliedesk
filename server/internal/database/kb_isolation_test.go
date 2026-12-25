package database

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// seedKB gives the workspace two collections, an article listed in both with a version, a translation, an image linked
// to the article, a file attached to it, a closed vote with its reset, and help center settings, each named after the workspace.
func seedKB(t *testing.T, ctx context.Context, tx pgx.Tx, workspaceID, name string) {
	t.Helper()
	sha := fmt.Sprintf("%064x", len(name))
	_, err := tx.Exec(ctx, `WITH c AS (INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,$2,'docs') RETURNING id),
		a AS (INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md) SELECT $1,id,1,$2,'a','text' FROM c RETURNING id,collection_id),
		v AS (INSERT INTO kb_article_versions(workspace_id,article_id,version,kind,title,slug,body_md,status,collection_id)
			SELECT $1,id,1,'create',$2,'a','text','draft',collection_id FROM a RETURNING 1),
		c2 AS (INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,$2,'more') RETURNING id),
		x AS (INSERT INTO kb_article_collections(workspace_id,article_id,collection_id) SELECT $1,a.id,c2.id FROM a,c2 RETURNING 1),
		tr AS (INSERT INTO kb_article_translations(workspace_id,article_id,locale,title,body_md,slug) SELECT $1,id,'de',$2,'text','t' FROM a RETURNING 1),
		d AS (INSERT INTO kb_article_drafts(workspace_id,article_id,title,slug,body_md) SELECT $1,id,$2,'a','next' FROM a RETURNING 1),
		i AS (INSERT INTO kb_media(workspace_id,storage_key,sha256,size,content_type) VALUES($1,$1::text||'/00/'||$3,$3,10,'image/png') RETURNING id),
		l AS (INSERT INTO kb_article_media(workspace_id,article_id,media_id,current) SELECT $1,a.id,i.id,true FROM a,i RETURNING 1),
		b AS (INSERT INTO kb_media_batches(workspace_id,action,media_ids) SELECT $1,'trash',ARRAY[i.id] FROM i RETURNING 1),
		r AS (INSERT INTO kb_media_replacements(workspace_id,from_media_id,to_media_id) SELECT $1,i.id,gen_random_uuid() FROM i RETURNING 1),
		u AS (INSERT INTO kb_media_uploads(workspace_id,size,expires_at) VALUES($1,100,now()+interval '1 day') RETURNING 1),
		f AS (INSERT INTO kb_media(workspace_id,kind,storage_key,sha256,size,content_type,name,text)
			VALUES($1,'file',$1::text||'/0f/'||$4,$4,10,'application/pdf','form.pdf',$2) RETURNING id),
		fa AS (INSERT INTO kb_article_attachments(workspace_id,article_id,media_id,position) SELECT $1,a.id,f.id,0 FROM a,f RETURNING 1),
		vr AS (INSERT INTO kb_article_vote_resets(workspace_id,article_id,helpful,not_helpful) SELECT $1,id,1,0 FROM a RETURNING id,article_id),
		vo AS (INSERT INTO kb_article_votes(workspace_id,article_id,voter,address,helpful,reset_id) SELECT $1,article_id,sha256($2::bytea),sha256($3::bytea),true,id FROM vr RETURNING 1),
		vv AS (INSERT INTO kb_article_vote_versions(workspace_id,article_id,version) SELECT $1,id,1 FROM a RETURNING 1),
		em AS (INSERT INTO kb_email_articles(workspace_id,message_id,article_id) SELECT $1,'forward@example.com',id FROM a RETURNING 1),
		ed AS (INSERT INTO kb_email_drops(workspace_id,reason,hour,"limit",count,first_at,last_at) VALUES($1,'workspace_hourly_cap',date_trunc('hour',now(),'UTC'),100,1,now(),now()) RETURNING 1)
		INSERT INTO help_centers(workspace_id,title) VALUES($1,$2)`, workspaceID, name, sha, fmt.Sprintf("f%063x", len(name)))
	if err != nil {
		t.Fatalf("seed knowledge base of %s: %v", name, err)
	}
}

var kbTables = []string{"kb_collections", "kb_articles", "kb_article_versions", "kb_article_translations", "kb_article_collections", "kb_article_drafts", "kb_media", "kb_article_media", "kb_article_attachments", "kb_media_batches", "kb_media_replacements", "kb_media_uploads", "kb_article_vote_resets", "kb_article_votes", "kb_article_vote_versions", "help_centers",
	"kb_collection_help_centers", "kb_email_articles", "kb_email_drops"}

func TestKnowledgeBaseTablesAreScopedByRowLevelSecurity(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	ids := seedTwoWorkspaces(t, pool)
	db := New(pool)
	for workspace, name := range map[string]string{ids.a: "Alpha", ids.b: "Beta"} {
		if err := db.InWorkspace(ctx, workspace, func(tx pgx.Tx) error { seedKB(t, ctx, tx, workspace, name); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, workspace := range []string{ids.a, ids.b} {
		err := db.InWorkspace(ctx, workspace, func(tx pgx.Tx) error {
			for _, table := range kbTables {
				// Deliberately unfiltered: row-level security alone must scope it.
				rows, err := tx.Query(ctx, `SELECT DISTINCT workspace_id::text FROM `+table)
				if err != nil {
					return err
				}
				got, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					return err
				}
				if !slices.Equal(got, []string{workspace}) {
					t.Errorf("%s in workspace %s sees rows of %v", table, workspace, got)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Writing into another workspace is refused, and a link cannot join two workspaces.
	err := db.InWorkspace(ctx, ids.a, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,'Smuggled','smuggled')`, ids.b)
		return err
	})
	if err == nil {
		t.Fatal("workspace alpha inserted a collection into workspace beta")
	}
	_, err = pool.Exec(ctx, `INSERT INTO kb_article_media(workspace_id,article_id,media_id)
		SELECT $1,a.id,i.id FROM kb_articles a, kb_media i WHERE a.workspace_id=$1 AND i.workspace_id=$2`, ids.a, ids.b)
	if err == nil {
		t.Fatal("an article of alpha was linked to media of beta")
	}
	_, err = pool.Exec(ctx, `INSERT INTO kb_article_collections(workspace_id,article_id,collection_id)
		SELECT $1,a.id,c.id FROM kb_articles a, kb_collections c WHERE a.workspace_id=$1 AND c.workspace_id=$2`, ids.a, ids.b)
	if err == nil {
		t.Fatal("an article of alpha was listed in a collection of beta")
	}
	single := singleConnection(t, pool)
	role := pgx.Identifier{policyRole(t, pool)}.Sanitize()
	tx, err := single.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+role); err != nil {
		t.Fatal(err)
	}
	for _, table := range kbTables {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s without workspace context = %d (%v), want 0", table, count, err)
		}
	}
}

func TestKnowledgeBaseVersionsAreAppendOnlyForTheAppRole(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	ids := seedTwoWorkspaces(t, pool)
	db := New(pool)
	if err := db.InWorkspace(ctx, ids.a, func(tx pgx.Tx) error { seedKB(t, ctx, tx, ids.a, "Alpha"); return nil }); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`UPDATE kb_article_versions SET title='rewritten'`, `DELETE FROM kb_article_versions`} {
		err := db.InWorkspace(ctx, ids.a, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement)
			return err
		})
		if err == nil {
			t.Errorf("%s ran as the app role", statement)
		}
	}
}

// A reset keeps the counts an article's page showed before it; the app role adds one and never changes
// or deletes it, so the earlier counts stay readable.
func TestArticleVoteResetsAreAppendOnlyForTheAppRole(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	ids := seedTwoWorkspaces(t, pool)
	db := New(pool)
	if err := db.InWorkspace(ctx, ids.a, func(tx pgx.Tx) error { seedKB(t, ctx, tx, ids.a, "Alpha"); return nil }); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`UPDATE kb_article_vote_resets SET helpful=0`, `DELETE FROM kb_article_vote_resets`} {
		err := db.InWorkspace(ctx, ids.a, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement)
			return err
		})
		if err == nil {
			t.Errorf("%s ran as the app role", statement)
		}
	}
}

// Media count toward the plan with their original bytes and a video's poster; a thumbnail only takes
// disk, so it counts in stored_storage_bytes alone. Setting, changing and dropping a poster or a
// thumbnail moves the counters by the difference, and deleting every row brings them back to zero.
func TestKnowledgeBaseMediaCountTowardStorage(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	ids := seedTwoWorkspaces(t, pool)
	db := New(pool)
	exec := func(statement string) {
		t.Helper()
		if err := db.InWorkspace(ctx, ids.a, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement, ids.a)
			return err
		}); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	stored := func(step string, wantCounted, wantAll int64) {
		t.Helper()
		var counted, all int64
		if err := pool.QueryRow(ctx, `SELECT counted_storage_bytes,stored_storage_bytes FROM workspaces WHERE id=$1`, ids.a).Scan(&counted, &all); err != nil {
			t.Fatal(err)
		}
		if counted != wantCounted || all != wantAll {
			t.Fatalf("%s: counted=%d stored=%d, want %d and %d", step, counted, all, wantCounted, wantAll)
		}
	}
	exec(`INSERT INTO kb_media(workspace_id,storage_key,sha256,size,content_type,counted) VALUES
		($1,'k1',repeat('a',64),100,'image/png',true),($1,'k2',repeat('b',64),40,'image/png',false)`)
	stored("after insert", 100, 140)
	exec(`UPDATE kb_media SET thumb_storage_key='t1', thumb_size=7 WHERE storage_key IN ('k1','k2') AND workspace_id=$1`)
	stored("after thumbnails", 100, 154)
	exec(`INSERT INTO kb_media(workspace_id,kind,storage_key,sha256,size,content_type) VALUES ($1,'video','v1',repeat('c',64),1000,'video/mp4')`)
	stored("after video", 1100, 1154)
	exec(`UPDATE kb_media SET poster_storage_key='p1', poster_size=50, poster_content_type='image/jpeg', thumb_storage_key='pt1', thumb_size=5 WHERE storage_key='v1' AND workspace_id=$1`)
	stored("after poster", 1150, 1209)
	exec(`UPDATE kb_media SET poster_storage_key='p2', poster_size=30 WHERE storage_key='v1' AND workspace_id=$1`)
	stored("after poster change", 1130, 1189)
	exec(`UPDATE kb_media SET counted=false WHERE storage_key='k1' AND workspace_id=$1`)
	stored("after uncounting", 1030, 1189)
	exec(`DELETE FROM kb_media WHERE storage_key='k1' AND workspace_id=$1`)
	stored("after delete", 1030, 1082)
	exec(`DELETE FROM kb_media WHERE workspace_id=$1`)
	stored("after deleting all", 0, 0)
}
