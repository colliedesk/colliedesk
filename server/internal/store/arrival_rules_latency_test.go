package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/jackc/pgx/v5"
)

const (
	// arrivalRulesHotPathBudget is what the rules add to a message that opens a conversation
	// (docs/internals/performance.md, "Arrival rules on the message path").
	arrivalRulesHotPathBudget = 5 * time.Millisecond
	// arrivalRulesListBudget is GET /api/v1/rules: the page a person opens.
	arrivalRulesListBudget = 200 * time.Millisecond
)

var errRollBack = errors.New("roll back")

// The rules on the message path, at the most a workspace may have: 100 enabled rules of 10 conditions
// each, every one read against a 64 KB body, the last one matching, with 5,000 runs already stored.
// The list a person opens counts the matches of every rule over 50,000 runs.
func TestArrivalRulesHotPathLatencyBudget(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	db := database.New(pool)
	var workspaceID, conversationID string
	if err := db.Privileged(ctx, database.PrivilegeCreateWorkspace, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('rules-budget','Rules budget') RETURNING id::text`).Scan(&workspaceID)
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Budget','budget@customer.example') RETURNING id)
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,id,'Budget' FROM ct RETURNING id::text`, workspaceID).Scan(&conversationID); err != nil {
			return err
		}
		// Every condition but the last rule's misses only on its last value, so all ten are read; the
		// body condition sits last and scans the whole body.
		if _, err := tx.Exec(ctx, `INSERT INTO arrival_rules(workspace_id,name,position,match,conditions,priority)
			SELECT $1,'Rule '||n,n,'all',
				(SELECT jsonb_agg(c) FROM (SELECT jsonb_build_object('field','subject','value','invoice') c FROM generate_series(1,8)
					UNION ALL SELECT jsonb_build_object('field','from_domain','value','customer.example')
					UNION ALL SELECT jsonb_build_object('field','body','value',CASE WHEN n=100 THEN 'needle' ELSE 'absent '||n END)) x),
				'high'
			FROM generate_series(1,100) n`, workspaceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO conversation_rule_runs(workspace_id,conversation_id,rule_id,rule_name,ran_at,outcome,applied,skipped)
			SELECT $1,$2,r.id,r.name,now()-(g||' minutes')::interval,'applied','[{"action":"priority","priority":"high"}]','[]'
			FROM arrival_rules r, generate_series(1,50) g WHERE r.workspace_id=$1`, workspaceID, conversationID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE arrival_rules; ANALYZE conversation_rule_runs`); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	message := arrivalrules.Message{From: "kim@eu.customer.example", Subject: "Invoice 42",
		Body: strings.Repeat("The kettle from order 4521 stopped working again, absent any warning; sent back on 19 May. ", 64<<10/80) + "needle"}
	message.Body = message.Body[len(message.Body)-arrivalrules.MaxBody+100:]

	measure := func() time.Duration {
		durations := make([]time.Duration, 40)
		for i := range durations {
			err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
				started := time.Now()
				if _, err := s.applyArrivalRules(ctx, tx, workspaceID, conversationID, "open", message); err != nil {
					return err
				}
				durations[i] = time.Since(started)
				return errRollBack
			})
			if !errors.Is(err, errRollBack) {
				t.Fatal(err)
			}
		}
		slices.Sort(durations)
		return durations[len(durations)*95/100]
	}
	p95 := measure()
	for run := 1; run < 3 && p95 > arrivalRulesHotPathBudget; run++ {
		p95 = min(p95, measure())
	}
	t.Logf("rules on the message path p95 %s", p95)
	if p95 > arrivalRulesHotPathBudget {
		t.Fatalf("rules on the message path p95 %s exceeds %s", p95, arrivalRulesHotPathBudget)
	}
	// The last rule matched: it set the priority (rolled back above, so check once for real).
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := s.applyArrivalRules(ctx, tx, workspaceID, conversationID, "open", message)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var priority string
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT priority FROM conversations WHERE workspace_id=$1 AND id=$2::uuid`, workspaceID, conversationID).Scan(&priority)
	}); err != nil || priority != "high" {
		t.Fatalf("the 100th rule did not apply: %q %v", priority, err)
	}

	// The list: 100 rules over 50,000 runs, each counted in the last 30 days.
	if err := db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO conversation_rule_runs(workspace_id,conversation_id,rule_id,rule_name,ran_at,outcome,applied,skipped)
			SELECT $1,$2,r.id,r.name,now()-((g%60)||' days')::interval,'applied','[]','[]'
			FROM arrival_rules r, generate_series(1,450) g WHERE r.workspace_id=$1`, workspaceID, conversationID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE conversation_rule_runs`); err != nil {
		t.Fatal(err)
	}
	list := func() time.Duration {
		started := time.Now()
		rules, err := s.ListArrivalRules(ctx, workspaceID)
		if err != nil || len(rules) != 100 {
			t.Fatalf("list = %d, %v", len(rules), err)
		}
		return time.Since(started)
	}
	fastest := list()
	for run := 1; run < 3 && fastest > arrivalRulesListBudget; run++ {
		fastest = min(fastest, list())
	}
	t.Logf("rule list over 50,000 runs %s", fastest)
	if fastest > arrivalRulesListBudget {
		t.Fatalf("rule list %s exceeds %s", fastest, arrivalRulesListBudget)
	}
}
