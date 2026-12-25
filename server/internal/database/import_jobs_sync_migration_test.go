package database

import (
	"context"
	"testing"
)

const importJobsSyncMigration = "20261206122801-import-jobs-sync.up.sql"

// An import from before the sync (#98) reads as one that does not keep in sync after the upgrade, and the
// active job of a workspace still blocks a second. Rolling back ends every sync, with its key erased,
// so an older server finds no state or phase it does not know; then the upgrade runs again.
func TestImportJobsSyncMigrationUpgradesAndRollsBack(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	migrateBefore(t, pool, importJobsSyncMigration)
	var workspace, running string
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('sync-upgrade','Sync upgrade') RETURNING id::text`).Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,sealed_key,sealed_key_id,started_at)
		VALUES($1,'import','freshdesk','acme.freshdesk.com','freshdesk:account:777','running','full','\x01','k1',now()) RETURNING id::text`, workspace).Scan(&running); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var accepted bool
	var switched, watermark *string
	if err := pool.QueryRow(ctx, `SELECT switch_accepted_incomplete, switched_at::text, sync_watermark::text FROM import_jobs WHERE id=$1`, running).
		Scan(&accepted, &switched, &watermark); err != nil || accepted || switched != nil || watermark != nil {
		t.Fatalf("an old import after the upgrade: accepted=%v switched=%v watermark=%v %v", accepted, switched, watermark, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO import_jobs(workspace_id,kind,source,domain,state,phase) VALUES($1,'import','freshdesk','acme.freshdesk.com','syncing','sync')`,
		workspace); err == nil {
		t.Fatal("a second active job (syncing) was taken beside a running one")
	}
	if _, err := pool.Exec(ctx, `UPDATE import_jobs SET state='syncing', phase='sync', options='{"keep_in_sync":true}', sync_watermark=now() WHERE id=$1`, running); err != nil {
		t.Fatalf("a sync keeps its key: %v", err)
	}
	var other, paused string
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('sync-upgrade-2','Sync upgrade 2') RETURNING id::text`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,sealed_key,sealed_key_id,started_at,switched_at)
		VALUES($1,'import','freshdesk','beta.freshdesk.com','freshdesk:account:888','sync_paused','switch','\x01','k1',now(),now()) RETURNING id::text`, other).Scan(&paused); err != nil {
		t.Fatalf("a switch that found something missing keeps its key: %v", err)
	}

	if err := rollbackThrough(ctx, pool, importJobsSyncMigration); err != nil {
		t.Fatalf("roll back: %v", err)
	}
	rows, err := pool.Query(ctx, `SELECT state, phase, sealed_key IS NULL, finished_at IS NOT NULL FROM import_jobs WHERE id IN ($1,$2)`, running, paused)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ended := 0
	for rows.Next() {
		var state, phase string
		var erased, finished bool
		if err := rows.Scan(&state, &phase, &erased, &finished); err != nil {
			t.Fatal(err)
		}
		if state != "finished" || phase != "full" || !erased || !finished {
			t.Fatalf("a sync after the rollback: state %s phase %s key erased %v finished %v", state, phase, erased, finished)
		}
		ended++
	}
	if ended != 2 {
		t.Fatalf("%d syncs after the rollback, want 2", ended)
	}
	rows.Close()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("upgrade again: %v", err)
	}
}
