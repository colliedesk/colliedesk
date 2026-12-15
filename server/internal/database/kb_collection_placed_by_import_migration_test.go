package database

import (
	"context"
	"testing"
)

const kbCollectionPlacedByImportMigration = "20261209700000-kb-collection-placed-by-import.up.sql"

// Placements made before the column are the import's only where nobody could have chosen them since:
// a category's collection an in-app import made, unchanged since the account's first import job, on the
// primary or on a help center the ledger lists as one the import added. A collection changed after the
// job (a person's "Shown on" save moves updated_at), one no import made, and one a command line import
// made (no job) stay a person's; another workspace's job never counts.
func TestKBCollectionPlacedByImportMigrationMarksOnlyPlacementsNobodyChose(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := rollbackThrough(ctx, pool, kbCollectionPlacedByImportMigration); err != nil {
		t.Fatalf("roll back: %v", err)
	}
	ids := seedTwoWorkspaces(t, pool)
	statements := []string{
		`INSERT INTO help_centers(workspace_id,primary_help_center,name,handle,title,locale,enabled,updated_at)
			VALUES($1,false,'Hardware store','hardware-store','','en',true,now()),($1,false,'Partners','partners','','en',true,now())`,
		`INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,created_at)
			VALUES($1,'import','freshdesk','acme.freshdesk.com','freshdesk:account:777','finished','full','2026-11-01T00:00:00Z'),
				($1,'import','freshdesk','acme.freshdesk.com','freshdesk:account:777','finished','full','2026-11-20T00:00:00Z'),
				($1,'import','freshdesk','other.freshdesk.com','freshdesk:account:888','finished','full','2020-01-01T00:00:00Z')`,
		// Untouched, edited after the first job, never imported, and saved by a person ("Shown on") after
		// the first job, before a later run added Partners.
		`INSERT INTO kb_collections(id,workspace_id,name,slug,position,created_at,updated_at) VALUES
			('30000000-0000-4000-8000-000000000001',$1,'Untouched','untouched',0,'2024-01-01T00:00:00Z','2024-01-01T00:00:00Z'),
			('30000000-0000-4000-8000-000000000002',$1,'Edited','edited',1,'2024-01-01T00:00:00Z','2026-11-02T00:00:00Z'),
			('30000000-0000-4000-8000-000000000003',$1,'Own','own',2,'2024-01-01T00:00:00Z','2024-01-01T00:00:00Z'),
			('30000000-0000-4000-8000-000000000004',$1,'Saved','saved',3,'2024-01-01T00:00:00Z','2026-11-05T00:00:00Z'),
			('30000000-0000-4000-8000-000000000006',$1,'Failed','failed',4,'2024-01-01T00:00:00Z','2024-01-01T00:00:00Z')`,
		`INSERT INTO kb_collection_help_centers(workspace_id,collection_id,help_center_id,position)
			SELECT $1, c.id, h.id, 0 FROM kb_collections c, help_centers h
			WHERE c.workspace_id=$1 AND h.workspace_id=$1 AND h.handle='hardware-store' AND c.slug IN ('untouched','edited','saved')
			UNION ALL SELECT $1, c.id, h.id, 0 FROM kb_collections c, help_centers h
			WHERE c.workspace_id=$1 AND h.workspace_id=$1 AND h.handle='partners' AND c.slug IN ('untouched','saved')`,
		`INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status,meta)
			SELECT $1,'freshdesk:account:777','kb_category',c.slug,c.id,'done',
				jsonb_build_object('help_centers', jsonb_build_array((SELECT id::text FROM help_centers WHERE workspace_id=$1 AND handle=CASE WHEN c.slug='saved' THEN 'partners' ELSE 'hardware-store' END)))
			FROM kb_collections c WHERE c.workspace_id=$1 AND c.slug IN ('untouched','edited','saved')`,
		// A category whose import failed: its ledger row is not done, so the collection is not the import's.
		`INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
			SELECT $1,'freshdesk:account:777','kb_category','failed',c.id,'failed' FROM kb_collections c WHERE c.workspace_id=$1 AND c.slug='failed'`,
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement, ids.a); err != nil {
			t.Fatalf("seed alpha: %v\n%s", err, statement)
		}
	}
	// Beta imported the same account from the command line: no job of its own.
	for _, statement := range []string{
		`INSERT INTO kb_collections(id,workspace_id,name,slug,position,created_at,updated_at) VALUES
			('30000000-0000-4000-8000-000000000005',$1,'Untouched','untouched',0,'2024-01-01T00:00:00Z','2024-01-01T00:00:00Z')`,
		`INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
			VALUES($1,'freshdesk:account:777','kb_category','untouched','30000000-0000-4000-8000-000000000005','done')`,
	} {
		if _, err := pool.Exec(ctx, statement, ids.b); err != nil {
			t.Fatalf("seed beta: %v\n%s", err, statement)
		}
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	placements := `SELECT string_agg(c.name||'@'||COALESCE(h.handle,'primary')||'='||CASE WHEN p.placed_by_import THEN 'import' ELSE 'person' END,
			', ' ORDER BY c.position, h.primary_help_center DESC, h.handle)
		FROM kb_collection_help_centers p JOIN kb_collections c ON c.workspace_id=p.workspace_id AND c.id=p.collection_id
		JOIN help_centers h ON h.workspace_id=p.workspace_id AND h.id=p.help_center_id WHERE p.workspace_id=$1`
	if got, want := query(t, pool, placements, ids.a),
		"Untouched@primary=import, Untouched@hardware-store=import, Untouched@partners=person, "+
			"Edited@primary=person, Edited@hardware-store=person, Own@primary=person, "+
			"Saved@primary=person, Saved@hardware-store=person, Saved@partners=person, Failed@primary=person"; got != want {
		t.Fatalf("alpha placements\n got %s\nwant %s", got, want)
	}
	if got := query(t, pool, placements, ids.b); got != "Untouched@primary=person" {
		t.Fatalf("beta placements = %s", got)
	}
	if err := rollbackThrough(ctx, pool, kbCollectionPlacedByImportMigration); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
}
