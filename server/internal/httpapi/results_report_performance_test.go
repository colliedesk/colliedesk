package httpapi_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	reportReadMonthBudget = 50 * time.Millisecond
	reportReadYearBudget  = 100 * time.Millisecond
	reportListBudget      = 100 * time.Millisecond
	reportRefreshBudget   = 2 * time.Second
)

// TestReportStaysInBudget holds the team report to docs/internals/performance.md ("Team report budget").
// The fixture is a busy team's year: 100,000 conversations over 366 days (a customer message each, a
// reply on nine in ten, half resolved), 8 agents (one left), the admin and Unassigned, 30 tags with one or two on
// each. The report of the last 30 days is held to 50 ms p95, of 366 days to 100 ms p95 (each group: the
// total and the team, then the tags; with or without parallel workers), and the list a
// count opens (a year's resolved conversations of one agent, a page of 50) to the inbox's 100 ms p95.
// A refresh after 5,000 conversations changed (the worker's busiest minute) is held to 2 s, best of 3.
func TestReportStaysInBudget(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	token := createSession(t, api, service, "Report Budget", "admin@report-budget.example.com")
	workspace := workspaceID(t, api, token)
	ctx := context.Background()
	now := time.Now().UTC()
	seeded := time.Now()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`UPDATE workspaces SET status_history_since=$2::timestamptz - interval '400 days' WHERE id=$1`, workspace, now)
	exec(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Budget customer','budget@report.example')`, workspace)
	exec(`INSERT INTO agents(workspace_id,email,display_name,role,deactivated_at)
		SELECT $1,'agent'||g||'@report-budget.example.com','Agent '||g,'agent',CASE WHEN g=8 THEN $2::timestamptz END FROM generate_series(1,8) g`, workspace, now)
	exec(`INSERT INTO tags(workspace_id,name) SELECT $1,'tag '||g FROM generate_series(1,30) g`, workspace)
	// One conversation every ~316 seconds for 366 days, its agent by turn (one turn in nine unassigned).
	// Numbered here, in one statement: the trigger that numbers each conversation bumps one counter row
	// per insert, slow 100,000 times over. The test's own database is the only one it holds.
	exec(`INSERT INTO conversation_number_series(workspace_id,series,format,next) VALUES($1,'default','#{n}',1100001)
		ON CONFLICT (workspace_id,series) DO UPDATE SET next=excluded.next`, workspace)
	exec(`ALTER TABLE conversations DISABLE TRIGGER conversations_number`)
	exec(`WITH a AS (SELECT array_agg(id ORDER BY email) ids FROM agents WHERE workspace_id=$1 AND role='agent'),
			p AS (SELECT id FROM contacts WHERE workspace_id=$1)
		INSERT INTO conversations(workspace_id,contact_id,subject,channel,status,assignee_id,created_at,updated_at,
			number_series,number,number_year,number_format,display_ref)
		SELECT $1,p.id,'Year '||g,'email',CASE WHEN g%2=0 THEN 'resolved' ELSE 'open' END,a.ids[g%9+1],
			$2::timestamptz - g*interval '316 seconds',$2::timestamptz - g*interval '316 seconds',
			'default',1000000+g,2026,'#{n}','#'||(1000000+g)
		FROM generate_series(1,100000) g, a, p`, workspace, now)
	exec(`ALTER TABLE conversations ENABLE TRIGGER conversations_number`)
	exec(`INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id)
		SELECT c.workspace_id,c.id,t.id FROM conversations c JOIN LATERAL (SELECT id FROM tags WHERE workspace_id=c.workspace_id ORDER BY name
			OFFSET abs(hashtext(c.id::text))%30 LIMIT 1 + abs(hashtext(c.id::text))%2) t ON true WHERE c.workspace_id=$1`, workspace)
	// The newest 5,000 have their messages and status changes, for the refresh to count; the facts of the
	// rest are written as a refresh would (a reply on nine in ten within two hours, the resolved ones
	// resolved within 200 hours), so the reads have a year of them without the seed taking minutes.
	recent := `SELECT id FROM conversations WHERE workspace_id=$1 ORDER BY created_at DESC LIMIT 5000`
	exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
		SELECT $1,id,'incoming','Help',created_at FROM conversations WHERE id IN (`+recent+`)`, workspace)
	exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
		SELECT $1,id,'outgoing','On it',created_at + (abs(hashtext(id::text))%7200)*interval '1 second' FROM conversations
		WHERE id IN (`+recent+`) AND abs(hashtext(id::text))%10<>0`, workspace)
	exec(`INSERT INTO conversation_status_changes(workspace_id,conversation_id,from_status,to_status,changed_at)
		SELECT $1,id,'open','resolved',LEAST(created_at + (abs(hashtext(id::text))%200)*interval '1 hour',now()) FROM conversations
		WHERE id IN (`+recent+`) AND status='resolved'`, workspace)
	exec(`INSERT INTO report_conversations(workspace_id,conversation_id,created_at,first_incoming_at,first_reply_at,ai_answered,resolved_at,assignee_id,tag_ids)
		SELECT workspace_id,id,created_at,created_at,CASE WHEN abs(hashtext(id::text))%10<>0 THEN created_at + (abs(hashtext(id::text))%7200)*interval '1 second' END,false,
			CASE WHEN status='resolved' THEN created_at + (abs(hashtext(id::text))%200)*interval '1 hour' END,assignee_id,
			ARRAY(SELECT tag_id FROM conversation_tags t WHERE t.workspace_id=c.workspace_id AND t.conversation_id=c.id ORDER BY tag_id)
		FROM conversations c WHERE workspace_id=$1 AND id NOT IN (`+recent+`)`, workspace)
	exec(`INSERT INTO report_conversation_tags(workspace_id,conversation_id,tag_id,created_at,first_reply_seconds,ai_answered,resolved_at,resolve_seconds)
		SELECT r.workspace_id,r.conversation_id,t.tag_id,r.created_at,r.first_reply_seconds,r.ai_answered,r.resolved_at,r.resolve_seconds
		FROM report_conversations r LEFT JOIN LATERAL unnest(r.tag_ids) t(tag_id) ON true WHERE r.workspace_id=$1`, workspace)
	// The facts above have their tags: the changes the tagging queued are counted (the newest 5,000 by
	// the refresh below).
	exec(`DELETE FROM report_changes WHERE workspace_id=$1 AND conversation_id NOT IN (`+recent+`)`, workspace)
	exec(`INSERT INTO results_state(workspace_id,report_until) VALUES($1,$2::timestamptz - interval '1 hour')
		ON CONFLICT (workspace_id) DO UPDATE SET report_until=excluded.report_until`, workspace, now)
	exec(`UPDATE conversations SET updated_at=now() WHERE id IN (`+recent+`)`, workspace)
	db := database.New(pool)
	refresh := func() {
		if err := db.InWorkspace(ctx, workspace, func(tx pgx.Tx) error {
			more, err := results.RefreshReport(ctx, tx, workspace)
			if more {
				t.Error("a refresh after the first count asked for more")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	exec(`ANALYZE conversations, report_conversations, report_conversation_tags, conversation_tags, agents, tags`)
	t.Logf("seed of 100,000 conversations: %s", time.Since(seeded))

	var fastest time.Duration
	for run := range 3 {
		exec(`UPDATE conversations SET updated_at=now() WHERE id IN (`+recent+`)`, workspace)
		started := time.Now()
		refresh()
		if elapsed := time.Since(started); run == 0 || elapsed < fastest {
			fastest = elapsed
		}
	}
	t.Logf("report refresh of 5,000 changed conversations best of 3 = %s", fastest)
	if fastest > reportRefreshBudget {
		t.Errorf("report refresh exceeds %s: %s", reportRefreshBudget, fastest)
	}

	data := store.New(pool)
	p95 := func(name string, budget time.Duration, samples int, call func() error) {
		durations := make([]time.Duration, samples)
		for index := range durations {
			started := time.Now()
			if err := call(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			durations[index] = time.Since(started)
		}
		sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
		value := durations[samples*95/100-1]
		t.Logf("report %s p95 = %s", name, value)
		if value > budget {
			t.Errorf("report %s p95 exceeds %s: %s", name, budget, value)
		}
	}
	location := time.UTC
	today := now.In(location).Format(time.DateOnly)
	yearAgo := now.In(location).AddDate(0, 0, -results.ReportMaxDays+1).Format(time.DateOnly)
	// The report answers one group a call (the By tag tab asks for its own), each held to the budget.
	var month, year, yearTags results.Report
	p95("30 days", reportReadMonthBudget, 60, func() (err error) {
		month, err = data.ReadReport(ctx, workspace, "", "", results.ReportByAgent, 0, now)
		return err
	})
	p95("30 days by tag", reportReadMonthBudget, 60, func() (err error) {
		_, err = data.ReadReport(ctx, workspace, "", "", results.ReportByTag, results.MaxReportTags, now)
		return err
	})
	p95("366 days", reportReadYearBudget, 60, func() (err error) {
		year, err = data.ReadReport(ctx, workspace, yearAgo, today, results.ReportByAgent, 0, now)
		return err
	})
	p95("366 days by tag", reportReadYearBudget, 60, func() (err error) {
		yearTags, err = data.ReadReport(ctx, workspace, yearAgo, today, results.ReportByTag, results.MaxReportTags, now)
		return err
	})
	if !year.Ready || year.Total.Created < 99000 || year.Total.Resolved < 45000 || len(year.ByAgent) != 10 || year.Total.Waiting < 9000 || yearTags.TagsTotal != 30 || month.Total.Created < 7500 {
		t.Fatalf("fixture is not realistic: year %+v (%d agents, %d tags), month %+v", year.Total, len(year.ByAgent), yearTags.TagsTotal, month.Total)
	}
	agent := year.ByAgent[0].Agent.ID
	var listed store.ConversationPage
	p95("list of a count", reportListBudget, 50, func() (err error) {
		listed, err = data.ListConversations(ctx, workspace, store.ConversationFilter{
			Report: &store.ReportFilter{Metric: results.ReportResolved, From: yearAgo, To: today, AgentID: agent}, Page: 1, PageSize: 50})
		return err
	})
	if len(listed.Items) != 50 {
		t.Fatalf("list of a count has %d rows", len(listed.Items))
	}
}
