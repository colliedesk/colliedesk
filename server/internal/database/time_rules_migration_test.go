package database

import (
	"context"
	"testing"
)

const timeRulesMigration = "20261206011114-time-rules.up.sql"

// A rollback keeps a rule after a wait as a rule an older image never runs; upgrading again makes it a
// rule after a wait once more, with its wait, counting from the upgrade when it is on.
func TestARuleAfterAWaitSurvivesARollbackAndAnUpgradeAgain(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `SELECT set_config('app.privileged','on',false)`); err != nil {
		t.Fatal(err)
	}
	var workspace string
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('time-rollback','Time rollback') RETURNING id::text`).Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO arrival_rules(workspace_id,name,enabled,position,match,conditions,priority,trigger,wait_state,wait_hours,active_since,due_scanned_until) VALUES
		($1,'Late',true,1,'all','[{"field":"waited","value":"pending:24"},{"field":"subject","value":"invoice"}]','high','time','pending',24,now()-interval '9 days',now()),
		($1,'Off',false,2,'all','[{"field":"waited","value":"open_unassigned:3"}]','low','time','open_unassigned',3,NULL,NULL)`, workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO arrival_rules(workspace_id,name,position,match,conditions,priority) VALUES
		($1,'Arrival','3','any','[{"field":"subject","value":"refund"}]','urgent')`, workspace); err != nil {
		t.Fatal(err)
	}
	for applied := true; applied; {
		if err := rollbackLatest(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, timeRulesMigration).Scan(&applied); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("upgrade again after the rollback: %v", err)
	}
	if _, err := pool.Exec(ctx, `SELECT set_config('app.privileged','on',false)`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT name,trigger,COALESCE(wait_state,''),COALESCE(wait_hours,0),
			active_since IS NOT NULL AND active_since > now()-interval '1 hour',active_since IS NULL,due_scanned_until IS NULL
		FROM arrival_rules WHERE workspace_id=$1 ORDER BY position`, workspace)
	if err != nil {
		t.Fatal(err)
	}
	type rule struct {
		name, trigger, state               string
		hours                              int
		countsFromNow, neverOn, noScanMark bool
	}
	var got []rule
	for rows.Next() {
		var r rule
		if err := rows.Scan(&r.name, &r.trigger, &r.state, &r.hours, &r.countsFromNow, &r.neverOn, &r.noScanMark); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []rule{
		{"Late", "time", "pending", 24, true, false, true},
		{"Off", "time", "open_unassigned", 3, false, true, true},
		{"Arrival", "arrival", "", 0, false, true, true},
	}
	if len(got) != len(want) {
		t.Fatalf("rules after the upgrade again = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rule %d after the upgrade again = %+v, want %+v", i, got[i], want[i])
		}
	}
}
