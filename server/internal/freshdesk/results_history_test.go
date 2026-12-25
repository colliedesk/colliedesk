package freshdesk_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// addHistoryWork gives the history of addHistory the team's work: one reply on every ticket of the last 90
// days but the three "Help" ones, and time entries on six password tickets (12, 12, 6, 6, 30 and 12 minutes).
func addHistoryWork(env *importEnv) {
	env.fake.change(func(c *fakeChanges) {
		for _, ticket := range c.newTickets {
			id := ticket["id"].(int)
			if subject := ticket["subject"].(string); subject == "Help" {
				continue
			}
			at := ticket["created_at"].(string)
			c.conversations[fmt.Sprint(id)] = []map[string]any{{"id": 10000 + id, "body": "<p>Here is how.</p>", "body_text": "Here is how.",
				"incoming": false, "private": false, "user_id": 101, "source": 0, "ticket_id": id, "attachments": []any{}, "created_at": at, "updated_at": at}}
		}
		for i, spent := range []string{"00:12", "00:12", "00:06", "00:06", "00:30", "00:12"} {
			at := c.newTickets[i]["created_at"].(string)
			c.timeEntries = append(c.timeEntries, map[string]any{"id": 9000 + i, "billable": true, "note": "", "timer_running": false, "agent_id": 101,
				"ticket_id": c.newTickets[i]["id"], "time_spent": spent, "executed_at": at, "start_time": at, "created_at": at, "updated_at": at})
		}
	})
}

// seedBacktest stores a finished backtest that scored 10 close, 6 partly and 4 off among the password tickets
// and the one-off ones.
func seedBacktest(t *testing.T, env *importEnv) string {
	t.Helper()
	ctx := context.Background()
	var run string
	if err := env.pool.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at)
		VALUES($1,'finished','manual','current',20,20,41,41,'server','AI','model','low','server','AI','model','v1',now(),now()) RETURNING id::text`,
		env.workspaceID).Scan(&run); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		source := 100 + i
		if i >= 12 {
			source = 129 + i - 12
		}
		score := "close"
		switch {
		case i >= 16:
			score = "off"
		case i >= 10:
			score = "partly"
		}
		conversation := env.target(t, "ticket", fmt.Sprint(source))
		if _, err := env.pool.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,score,has_missing_info)
			SELECT $1,$2,$3,$4,m.id,now(),'scored',$5,false FROM messages m WHERE m.workspace_id=$1 AND m.conversation_id=$3 AND m.kind='outgoing' LIMIT 1`,
			env.workspaceID, run, conversation, i+1, score); err != nil {
			t.Fatal(err)
		}
	}
	return run
}

func runResults(t *testing.T, env *importEnv) {
	t.Helper()
	worker := results.NewWorker(database.New(env.pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type historyCounted struct {
	path, result string
	count        int
}

// countsOf finds every number of the history that says it opens a list.
func countsOf(value any, path string, out *[]historyCounted) {
	switch v := value.(type) {
	case map[string]any:
		if result, ok := v["result"].(string); ok {
			count, has := v["count"].(float64)
			if !has {
				count = v["tickets"].(float64)
			}
			*out = append(*out, historyCounted{path: path, result: result, count: int(count)})
		}
		for key, child := range v {
			countsOf(child, path+"."+key, out)
		}
	case []any:
		for i, child := range v {
			countsOf(child, fmt.Sprintf("%s.%d", path, i), out)
		}
	}
}

func apiJSON(t *testing.T, api http.Handler, path, token string) map[string]any {
	t.Helper()
	body, status := get(api, path, token)
	if status != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, status, body)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func historyAt(t *testing.T, value map[string]any, path string) any {
	t.Helper()
	var current any = value
	for _, key := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			t.Fatalf("no %s in the history: %v is not an object", path, current)
		}
		current = object[key]
	}
	return current
}

// The history adds up a real-shaped Freshdesk import, and every number opens exactly the conversations it
// counts (#350).
func TestHistoryAddsUpWhatTheImportHolds(t *testing.T) {
	env := newImportEnv(t)
	ctx := context.Background()
	addHistory(env)
	addHistoryWork(env)
	s := store.New(env.pool)
	collection, err := s.CreateKBCollection(ctx, env.workspaceID, store.Actor{}, store.KBCollectionInput{Name: "Help"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateKBArticle(ctx, env.workspaceID, store.Actor{}, store.KBArticleInput{CollectionID: collection.ID, Title: "Cannot reset my password",
		BodyMD: "Open Settings.", Status: "published"}); err != nil {
		t.Fatal(err)
	}
	// The old help desk had this article before customers asked: it is still asked.
	if _, err := env.pool.Exec(ctx, `UPDATE kb_articles SET created_at='2020-01-01', published_at='2020-01-01' WHERE workspace_id=$1 AND title='Cannot reset my password'`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	env.mustRun(t)
	groupGaps(t, env)
	var invoiceGap string
	if err := env.pool.QueryRow(ctx, `SELECT id::text FROM kb_gaps WHERE workspace_id=$1 AND title ILIKE 'Hoá đơn%'`, env.workspaceID).Scan(&invoiceGap); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateKBArticle(ctx, env.workspaceID, store.Actor{}, store.KBArticleInput{CollectionID: collection.ID, Title: "Your invoice amount",
		BodyMD: "Check the plan.", Status: "draft", GapID: invoiceGap}); err != nil {
		t.Fatal(err)
	}
	run := seedBacktest(t, env)
	runResults(t, env)

	api := httpapi.New(env.pool, httpapi.Config{Origin: testOrigin, Attachments: env.storage})
	token := redeem(t, api, env.pairingURL)
	history := apiJSON(t, api, "/api/v1/results/history", token)

	for path, want := range map[string]any{
		"state": "ready", "source_name": "Freshdesk", "window.days": 90.0,
		"minutes.value": 12.0, "minutes.from": "time_entries", "minutes.sample.count": 6.0,
		// The 8 invoice tickets have the draft. The 13 password ones have an article that is still asked, so no
		// hours are promised for it: they are the drafts part's.
		"articles.state": "ready", "articles.tickets.count": 8.0, "articles.tickets_a_month": 3.0, "articles.hours_a_month": 0.6,
		// The refunds have neither; "Help" has no reply.
		"articles.uncovered.count": 5.0,
		"drafts.state":             "ready", "drafts.backtest_id": run, "drafts.scored.count": 20.0, "drafts.close.count": 10.0, "drafts.partly.count": 6.0,
		"drafts.off.count": 4.0, "drafts.close_percent": 50.0, "drafts.tickets.count": 33.0, "drafts.tickets_a_month": 6.0, "drafts.hours_a_month": 0.6,
		"hours_a_month":        1.2,
		"totals.tickets.count": 44.0, "totals.questions": 4.0, "totals.repeat_tickets.count": 29.0, "totals.drafts_ready": 1.0,
		"totals.articles_still_asked": 1.0, "totals.still_asked_tickets.count": 13.0, "questions_total": 4.0,
	} {
		if got := historyAt(t, history, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	questions := []string{}
	for _, raw := range history["questions"].([]any) {
		q := raw.(map[string]any)
		article := "-"
		if a, ok := q["article"].(map[string]any); ok {
			article = a["title"].(string) + "/" + a["status"].(string)
		}
		questions = append(questions, fmt.Sprintf("%v|%v|%v|%s", q["title"], q["tickets"], q["state"], article))
	}
	if len(questions) != 4 || questions[0] != "Cannot reset my password|13|article|Cannot reset my password/published" ||
		!strings.HasPrefix(questions[1], "Hoá đơn") || !strings.HasSuffix(questions[1], "|8|draft|Your invoice amount/draft") ||
		questions[2] != "Refund for a cancelled order|5|none|-" || questions[3] != "Help|3|none|-" {
		t.Errorf("questions = %q", questions)
	}
	if t.Failed() {
		t.FailNow()
	}

	var counted []historyCounted
	countsOf(history, "history", &counted)
	if len(counted) < 16 {
		t.Fatalf("only %d numbers open a list: %+v", len(counted), counted)
	}
	for _, number := range counted {
		list := apiJSON(t, api, "/api/v1/conversations?page_size=100&result="+number.result, token)
		items := list["items"].([]any)
		var ids []string
		for _, item := range items {
			ids = append(ids, item.(map[string]any)["id"].(string))
		}
		slices.Sort(ids)
		if len(items) != number.count || len(slices.Compact(ids)) != number.count {
			t.Errorf("%s says %d and opens %d conversations (%s)", number.path, number.count, len(items), number.result)
		}
	}
}
