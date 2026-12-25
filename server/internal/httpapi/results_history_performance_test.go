package httpapi_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/results"
)

const (
	historyReadBudget  = 100 * time.Millisecond
	historyReadWarmup  = 10
	historyReadSamples = 200
)

// TestResultsHistoryLatencyBudget times GET /api/v1/results/history (docs/internals/performance.md "In
// your history budget"): 5,000 imported tickets, 20 questions asked by 100 of them each, half with a
// published article, and a backtest of 200 scored rows, beside a second workspace of the same size, on
// one connection and without parallel query.
func TestResultsHistoryLatencyBudget(t *testing.T) {
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.MaxConns = 1
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	tokenA := createSession(t, api, service, "History Budget A", "admin-a@history-budget.example.com")
	tokenB := createSession(t, api, service, "History Budget B", "admin-b@history-budget.example.com")
	for _, token := range []string{tokenA, tokenB} {
		seedHistoryBudget(t, pool, workspaceID(t, api, token))
	}
	runResultsWorker(t, pool)
	ctx := context.Background()
	for _, table := range []string{"conversations", "messages", "import_items", "kb_gaps", "kb_gap_signals", "kb_articles", "results_snapshots",
		"results_members", "ai_backtest_rows"} {
		if _, err := pool.Exec(ctx, `ANALYZE `+table); err != nil {
			t.Fatal(err)
		}
	}
	read := func() time.Duration {
		started := time.Now()
		response := request(t, api, http.MethodGet, "/api/v1/results/history", nil, tokenA, nil)
		elapsed := time.Since(started)
		var page results.HistoryPage
		decode(t, response, &page)
		if response.Code != http.StatusOK || page.State != "ready" || page.Totals.Tickets == nil || page.Totals.Tickets.Count != 5000 || len(page.Questions) != 20 ||
			page.Drafts.State != "ready" {
			t.Fatalf("the fixture must hold the whole history: %d %s", response.Code, response.Body.String())
		}
		return elapsed
	}
	for range historyReadWarmup {
		read()
	}
	p95 := bestOf(3, historyReadBudget, func() time.Duration {
		durations := make([]time.Duration, historyReadSamples)
		for index := range durations {
			durations[index] = read()
		}
		slices.Sort(durations)
		return durations[historyReadSamples*95/100-1]
	})
	t.Logf("results history p95=%s", p95)
	if p95 > historyReadBudget {
		t.Fatalf("results history p95 exceeds %s: %s", historyReadBudget, p95)
	}
}

// seedHistoryBudget writes a finished import of 5,000 solved tickets with a reply, the questions half of
// them ask, and a finished backtest of 200 of them.
func seedHistoryBudget(t *testing.T, pool *pgxpool.Pool, workspace string) {
	t.Helper()
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, workspace); err != nil {
			t.Fatalf("seed history: %v", err)
		}
	}
	const source = "'freshdesk:account:1'"
	exec(`WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1::uuid,'Budget Person','budget-'||$1::text||'@history.example') RETURNING id),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status,created_at,updated_at,origin)
			SELECT $1,ct.id,'Budget question '||g,'resolved',now()-interval '80 days'+g*interval '20 minutes',now()-interval '80 days'+g*interval '20 minutes',
				jsonb_build_object('system','freshdesk','external_id',g::text) FROM ct, generate_series(1,5000) g
			RETURNING id,created_at),
		mi AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,c.id,'incoming','My printer jams.',c.created_at FROM c RETURNING 1),
		mo AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,c.id,'outgoing','Pull the paper out.',c.created_at+interval '10 minutes' FROM c RETURNING 1)
		INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) SELECT $1,` + source + `,'ticket',c.id::text,c.id,'done' FROM c`)
	exec(`INSERT INTO kb_collections(workspace_id,name,slug) VALUES($1,'Budget','budget')`)
	exec(`INSERT INTO kb_articles(workspace_id,collection_id,number,title,slug,body_md,status,published_at)
		SELECT $1,(SELECT id FROM kb_collections WHERE workspace_id=$1 AND slug='budget'),g,'Article '||g,'article-'||g,'Open tray two.','published',now()
		FROM generate_series(1,10) g`)
	exec(`INSERT INTO kb_gaps(workspace_id,title,query_key,status,fixed_by_article_id,askers,first_seen,last_seen)
		SELECT $1,'Question '||g,'question '||g,CASE WHEN g<=10 THEN 'fixed' ELSE 'open' END,
			(SELECT id FROM kb_articles WHERE workspace_id=$1 AND number=g),100,now()-interval '80 days',now()
		FROM generate_series(1,20) g`)
	exec(`INSERT INTO kb_gap_signals(workspace_id,gap_id,kind,source_id,text,asker_key,created_at)
		SELECT $1,g.id,'recurring_topic',c.id::text,g.title,sha256(c.id::text::bytea),c.created_at
		FROM (SELECT id,created_at,row_number() OVER (ORDER BY created_at,id) AS n FROM conversations WHERE workspace_id=$1) c
		JOIN (SELECT id,title,row_number() OVER (ORDER BY query_key) AS n FROM kb_gaps WHERE workspace_id=$1) g ON g.n=1+(c.n%20)
		WHERE c.n<=2000`)
	exec(`INSERT INTO results_state(workspace_id,baseline_source,baseline_anchor_at,baseline_import_status) VALUES($1,` + source + `,now(),'OK')
		ON CONFLICT (workspace_id) DO UPDATE SET baseline_source=EXCLUDED.baseline_source, baseline_anchor_at=EXCLUDED.baseline_anchor_at, baseline_import_status='OK'`)
	exec(`INSERT INTO kb_import_reads(workspace_id,source,window_from,window_to,conversations,read_at)
		VALUES($1,` + source + `,now()-interval '90 days',now(),5000,now())`)
	exec(`WITH run AS (INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,
			draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at)
		VALUES($1,'finished','manual','as_of_reply',200,200,200,200,'server','Colliedesk AI','claude-haiku-5-5','low','server','Colliedesk AI',
			'claude-haiku-5-5','grade-1',now(),now()) RETURNING id)
		INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,draft_text,reply_needed,has_missing_info,score,scored_at)
		SELECT $1,run.id,m.conversation_id,row_number() OVER (ORDER BY m.conversation_id),m.id,m.created_at,'scored','Open tray two.',true,false,
			(ARRAY['close','partly','off'])[1+abs(hashtext(m.id::text))%3],now()
		FROM run, (SELECT id,conversation_id,created_at FROM messages WHERE workspace_id=$1 AND kind='outgoing' ORDER BY conversation_id LIMIT 200) m`)
}
