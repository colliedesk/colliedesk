package mcpserver_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/results"
)

// An AI agent reads the team report in one call, with names beside ids, gets the CSV with csv true,
// lists the conversations behind a count with inbox_search's report, is told how to fix a bad period,
// and never reads or opens another workspace's.
func TestTeamReportToolCountsAndOpensTheConversations(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `UPDATE workspaces SET status_history_since=now()-interval '400 days' WHERE id=$1`, f.w.id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE conversations SET created_at=now()-interval '1 hour' WHERE id=ANY($1::uuid[])`, []string{f.c1, f.c2}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ conversation, kind, after string }{{f.c1, "incoming", "0"}, {f.c1, "outgoing", "10 minutes"}, {f.c2, "incoming", "0"}} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
			SELECT workspace_id,id,$2,'Text',created_at + $3::interval FROM conversations WHERE id=$1`, step.conversation, step.kind, step.after); err != nil {
			t.Fatal(err)
		}
	}
	// Before the first count of the history the file is refused with when to try again, not zeros.
	if message := e.fails(e.connect(f.w.read, ""), "colliedesk_results_report", map[string]any{"csv": true}); !strings.Contains(message, "still counting") {
		t.Errorf("csv before the first count says %q", message)
	}
	worker := results.NewWorker(database.New(e.pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	session := e.connect(f.w.read, "")
	out := e.ok(session, "colliedesk_results_report", nil)
	if at(t, out, "report", "ready") != true || at(t, out, "report", "total", "created") != float64(2) || at(t, out, "report", "total", "answered") != float64(1) ||
		at(t, out, "report", "total", "waiting") != float64(1) || !strings.Contains(out["next"].(string), "colliedesk_inbox_search") {
		t.Fatalf("report = %v", out)
	}
	e.requireMatchesOutputSchema(session, "colliedesk_results_report", out)
	from, _ := at(t, out, "report", "from").(string)
	to, _ := at(t, out, "report", "to").(string)
	for _, row := range at(t, out, "report", "by_agent").([]any) {
		if agent, _ := row.(map[string]any)["agent"].(map[string]any); agent != nil && (agent["id"] == "" || agent["name"] == "") {
			t.Errorf("agent row without a name: %v", row)
		}
	}

	file := e.ok(session, "colliedesk_results_report", map[string]any{"csv": true, "from": from, "to": to})
	e.requireMatchesOutputSchema(session, "colliedesk_results_report", file)
	text, _ := file["csv"].(string)
	if !strings.HasPrefix(text, "group,name,active,created,") || !strings.Contains(text, "\ntotal,Total,") || file["download_path"] != "/api/v1/results/report/export.csv?from="+from+"&to="+to {
		t.Fatalf("csv = %v", file)
	}

	waiting := e.ok(session, "colliedesk_inbox_search", map[string]any{"report": "waiting:" + from + ":" + to})
	if ids := conversationIDs(t, waiting); len(ids) != 1 || ids[0] != f.c2 {
		t.Errorf("waiting = %v, want %s", ids, f.c2)
	}
	if message := e.fails(session, "colliedesk_results_report", map[string]any{"from": "2020-01-01", "to": to}); !strings.Contains(message, "366 days") {
		t.Errorf("a period of years says %q, want how to fix it", message)
	}

	// The other workspace counts only its own and opens none of this one's.
	other := e.connect(f.other.read, "")
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if theirs := e.ok(other, "colliedesk_results_report", nil); at(t, theirs, "report", "total", "created") == float64(2) {
		t.Errorf("another workspace's report counts this one's: %v", theirs)
	}
	if ids := conversationIDs(t, e.ok(other, "colliedesk_inbox_search", map[string]any{"report": "waiting:" + from + ":" + to})); len(ids) != 0 {
		t.Errorf("another workspace opened %v", ids)
	}
}
