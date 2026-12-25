package store

import (
	"context"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/jackc/pgx/v5"
)

// timeRulesDueBudget is one listing of the time rule worker's round (docs/internals/performance.md,
// "Rules after a wait"): it runs each minute on every server, so it stays cheap however many
// conversations wait.
const timeRulesDueBudget = 100 * time.Millisecond

// The worker's listing in its worst steady state: 50,000 open and pending conversations whose waits
// began over the last 30 days, so most are long past due; 100 enabled rules after a wait of 1 to 48
// hours, every one with a body condition, each scanned a minute ago; what came due since then already
// has its run. The listing finds nothing to do, and reads only what came due since each rule's mark.
// Then 100 more rules just turned on, which cannot be due before their hours.
func TestTimeRulesDueLatencyBudget(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	db := database.New(pool)
	var workspaceID string
	if err := db.Privileged(ctx, database.PrivilegeCreateWorkspace, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('time-rules-budget','Time rules budget') RETURNING id::text`).Scan(&workspaceID)
	}); err != nil {
		t.Fatal(err)
	}
	seeding := time.Now()
	var contactID string
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Budget','budget@customer.example') RETURNING id::text`, workspaceID).Scan(&contactID)
	}); err != nil {
		t.Fatal(err)
	}
	// In transactions of 5,000: each new conversation takes the workspace's next number from one row,
	// and one transaction updating that row 50,000 times slows down with every version it leaves.
	for from := 1; from <= 50000; from += 5000 {
		if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO conversations(workspace_id,contact_id,subject,status,last_public_kind,last_public_at,wait_started_at)
				SELECT $1,$2,'Budget '||g,CASE WHEN g%5=0 THEN 'pending' ELSE 'open' END,'incoming',
					now()-(g*52||' seconds')::interval,now()-(g*52||' seconds')::interval
				FROM generate_series($3::int,$3::int+4999) g`, workspaceID, contactID, from)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO arrival_rules(workspace_id,name,position,match,conditions,priority,trigger,wait_state,wait_hours,
				active_since,due_scanned_until)
			SELECT $1,'Rule '||n,n,'all',
				jsonb_build_array(jsonb_build_object('field','waited','value','x'),jsonb_build_object('field','body','value','absent '||n)),'high','time',
				(ARRAY['waiting_on_team','pending','open_unassigned'])[n%3+1],n%48+1,now()-interval '30 days',now()-interval '1 minute'
			FROM generate_series(1,100) n`, workspaceID); err != nil {
			return err
		}
		// What came due in the last ten minutes, and later, already ran.
		_, err := tx.Exec(ctx, `INSERT INTO conversation_rule_runs(workspace_id,conversation_id,rule_id,rule_name,outcome,wait_state,wait_hours,wait_started_at)
			SELECT r.workspace_id,c.id,r.id,r.name,'applied',r.wait_state,r.wait_hours,c.wait_started_at
			FROM arrival_rules r JOIN conversations c ON c.workspace_id=r.workspace_id
			WHERE r.workspace_id=$1 AND c.wait_started_at > now()-make_interval(hours => r.wait_hours)-interval '10 minutes'`, workspaceID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded in %s", time.Since(seeding))
	if _, err := pool.Exec(ctx, `ANALYZE conversations; ANALYZE arrival_rules; ANALYZE conversation_rule_runs`); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	listing := func() time.Duration {
		started := time.Now()
		due, err := s.TimeRulesDue(ctx, time.Now(), 200)
		if err != nil {
			t.Fatal(err)
		}
		elapsed := time.Since(started)
		if len(due) != 0 {
			t.Fatalf("listed %d due; everything due already ran", len(due))
		}
		return elapsed
	}
	fastest := listing()
	for run := 1; run < 3 && fastest > timeRulesDueBudget; run++ {
		fastest = min(fastest, listing())
	}
	t.Logf("time rule listing over 50,000 waiting conversations and 100 rules %s", fastest)
	if fastest > timeRulesDueBudget {
		t.Fatalf("time rule listing %s exceeds %s", fastest, timeRulesDueBudget)
	}

	// 100 more rules just created, turned on or restored: no mark yet, and nothing due before their
	// hours have passed since then, so they read nothing.
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO arrival_rules(workspace_id,name,position,match,conditions,priority,trigger,wait_state,wait_hours,active_since)
			SELECT $1,'New rule '||n,100+n,'all',
				jsonb_build_array(jsonb_build_object('field','waited','value','x'),jsonb_build_object('field','body','value','absent '||n)),'high','time',
				(ARRAY['waiting_on_team','pending','open_unassigned'])[n%3+1],n%48+1,now()
			FROM generate_series(1,100) n`, workspaceID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE arrival_rules`); err != nil {
		t.Fatal(err)
	}
	fastest = listing()
	for run := 1; run < 3 && fastest > timeRulesDueBudget; run++ {
		fastest = min(fastest, listing())
	}
	t.Logf("time rule listing with 100 more rules not yet due %s", fastest)
	if fastest > timeRulesDueBudget {
		t.Fatalf("time rule listing with rules not yet due %s exceeds %s", fastest, timeRulesDueBudget)
	}
}
