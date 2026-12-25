package httpapi_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	backtestReportBudget  = 50 * time.Millisecond
	backtestReportWarmup  = 10
	backtestReportSamples = 200
)

// TestBacktestReportLatencyBudget times what the backtest report page reads (docs/internals/performance.md
// "Backtest report budget"): the run's report (GET /api/v1/ai/backtests/{id}: its counts, totals, scores
// per tag and type, causes and sorting), the first page of its rows (GET …/rows) and of its sorted
// conversations (GET …/sorted), on the largest run a workspace can have, 1,000 scored and sorted
// conversations across 30 tags and 30 types, compared with two more models (the report's group reads all
// three), beside a second workspace with a run as large.
func TestBacktestReportLatencyBudget(t *testing.T) {
	fake := &aiprovider.Fake{}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.AI = fakeAIConfig(fake) })
	tokenA := createSession(t, api, service, "Backtest Budget A", "admin-a@backtest-budget.example.com")
	tokenB := createSession(t, api, service, "Backtest Budget B", "admin-b@backtest-budget.example.com")
	workspaceA := workspaceID(t, api, tokenA)
	runA := seedBacktestReport(t, pool, workspaceA, 1000, 30)
	followProcedures(t, pool, workspaceA, 20)
	seedBacktestReport(t, pool, workspaceID(t, api, tokenB), 1000, 30)
	ctx := context.Background()
	for _, table := range []string{"conversations", "messages", "ai_backtest_runs", "ai_backtest_rows", "ai_backtest_sources", "ai_backtest_sorted", "conversation_tags"} {
		if _, err := pool.Exec(ctx, `ANALYZE `+table); err != nil {
			t.Fatal(err)
		}
	}
	backtests := api.(*httpapi.Server).AI()
	read := func() time.Duration {
		started := time.Now()
		run, err := backtests.BacktestRunByID(ctx, workspaceA, runA)
		if err != nil {
			t.Fatal(err)
		}
		page, err := backtests.BacktestRows(ctx, workspaceA, runA, ai.BacktestRowFilter{})
		if err != nil {
			t.Fatal(err)
		}
		sorted, err := backtests.BacktestSorted(ctx, workspaceA, runA, ai.BacktestSortedFilter{Match: "missed"})
		if err != nil {
			t.Fatal(err)
		}
		elapsed := time.Since(started)
		if run.Counts.Scored != 1000 || len(run.ByTag) != 30 || len(run.ByCause) == 0 || page.Total != 1000 || len(page.Items) != 25 || run.Sorting == nil ||
			run.Sorting.Sorted != 1000 || run.Sorting.Types == nil || len(run.Sorting.Types.ByType) != 30 || len(sorted.Items) != 50 || len(run.ByType) != 30 ||
			len(run.Group) != 3 || len(run.Group[2].ByTag) != 30 || len(run.ByProcedure) != 20 || run.ByProcedure[0].Chosen != 50 {
			t.Fatalf("the fixture must hold the whole run: scored=%d tags=%d rows=%d/%d", run.Counts.Scored, len(run.ByTag), len(page.Items), page.Total)
		}
		return elapsed
	}
	for range backtestReportWarmup {
		read()
	}
	p95 := bestOf(3, backtestReportBudget, func() time.Duration {
		durations := make([]time.Duration, backtestReportSamples)
		for index := range durations {
			durations[index] = read()
		}
		slices.Sort(durations)
		return durations[backtestReportSamples*95/100-1]
	})
	t.Logf("backtest report + first rows page p95=%s", p95)
	if p95 > backtestReportBudget {
		t.Fatalf("backtest report p95 exceeds %s: %s", backtestReportBudget, p95)
	}
}

// followProcedures makes the workspace's runs ones that used count procedures, their rows spread
// evenly over them.
func followProcedures(t *testing.T, pool *pgxpool.Pool, workspace string, count int) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE ai_backtest_runs SET procedures=(SELECT jsonb_agg(jsonb_build_object('id',md5('budget-'||n)::uuid::text,'version',1,
		'name','Procedure '||n) ORDER BY n) FROM generate_series(1,$2::int) n) WHERE workspace_id=$1`, workspace, count); err != nil {
		t.Fatalf("seed the runs' procedures: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE ai_backtest_rows SET procedure_id=md5('budget-'||(1+position%$2::int))::uuid,procedure_version=1,handed_off=position%7=0
		WHERE workspace_id=$1`, workspace, count); err != nil {
		t.Fatalf("seed the rows' procedures: %v", err)
	}
}

// seedBacktestReport writes a finished run of rows scored conversations, each with a customer message, the
// agent's reply it replayed, one of tags tags, a score, a cause when not close, and two cited sources.
func seedBacktestReport(t *testing.T, pool *pgxpool.Pool, workspace string, rows, tags int) string {
	t.Helper()
	ctx := context.Background()
	var run string
	if err := pool.QueryRow(ctx, `WITH
		ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1::uuid,'Budget Person','budget-'||$1::text||'@backtest.example') RETURNING id),
		tg AS (INSERT INTO tags(workspace_id,name) SELECT $1,'Topic '||n FROM generate_series(1,$3::int) n RETURNING id,name),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status,created_at,updated_at,origin)
			SELECT $1,ct.id,'Budget question '||g,'resolved',now()-g*interval '1 hour',now()-g*interval '1 hour',
				jsonb_build_object('system','freshdesk','external_id',g::text,'type','Type '||(1+g%30)) FROM ct, generate_series(1,$2::int) g
			RETURNING id,created_at),
		ct2 AS (INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id)
			SELECT $1,c.id,(SELECT id FROM tg ORDER BY name OFFSET (abs(hashtext(c.id::text)) % $3) LIMIT 1) FROM c RETURNING 1),
		mi AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,c.id,'incoming','My printer jams.',c.created_at FROM c RETURNING 1)
		INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,draft_provider_label,
			draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at,started_at,finished_at)
		VALUES($1,'finished','manual','as_of_reply',$2,$2,$2,$2,'server','Colliedesk AI','claude-haiku-5-5','low','server','Colliedesk AI','claude-haiku-5-5',
			'grade-1',now(),now(),now())
		RETURNING id::text`, workspace, rows, tags).Scan(&run); err != nil {
		t.Fatalf("seed backtest run: %v", err)
	}
	if _, err := pool.Exec(ctx, `WITH r AS (
			INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
			SELECT c.workspace_id,c.id,'outgoing','Pull the paper out of tray two.',c.created_at+interval '10 minutes' FROM conversations c WHERE c.workspace_id=$1
			RETURNING id,conversation_id,created_at)
		INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,draft_text,reply_needed,has_missing_info,
			source_count,score,cause,reason,similarity,draft_latency_ms,drafted_at,scored_at)
		SELECT $1,$2,r.conversation_id,row_number() OVER (ORDER BY r.created_at DESC,r.conversation_id),r.id,r.created_at,'scored',
			'Open tray two and pull the paper out.',true,false,2,(ARRAY['close','partly','off'])[1+abs(hashtext(r.id::text))%3],
			CASE WHEN abs(hashtext(r.id::text))%3=0 THEN NULL
				ELSE (ARRAY['needed_image','needed_lookup','needed_fix_status','missing_knowledge','other'])[1+abs(hashtext(r.conversation_id::text))%5] END,
			'The agent looked up the order.',0.5,1800,now(),now() FROM r`, workspace, run); err != nil {
		t.Fatalf("seed backtest rows: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_backtest_sources(workspace_id,run_id,conversation_id,position,source_conversation_id)
		SELECT b.workspace_id,b.run_id,b.conversation_id,p,b.conversation_id FROM ai_backtest_rows b, generate_series(1,2) p
		WHERE b.workspace_id=$1 AND b.run_id=$2`, workspace, run); err != nil {
		t.Fatalf("seed backtest sources: %v", err)
	}
	// The sorting pass over the same conversations, typed by the team in 30 types.
	if _, err := pool.Exec(ctx, `WITH u AS (UPDATE ai_backtest_runs SET sort_size=$3,sort_considered=$3,sort_marked_spam=4,
			sort_types=(SELECT array_agg('Type '||n) FROM generate_series(1,30) n) WHERE id=$2 RETURNING 1)
		INSERT INTO ai_backtest_sorted(workspace_id,run_id,conversation_id,position,state,automated,need,type_expected,type_guess,reason,sorted_at)
		SELECT b.workspace_id,b.run_id,b.conversation_id,b.position,'sorted',b.position%7=0,
			CASE WHEN b.position%7=0 THEN NULL ELSE (ARRAY['code_change','lookup','knowledge','operation'])[1+b.position%4] END,
			'Type '||(1+b.position%30),'Type '||(1+b.position%29),'The customer asks how to clear a jam.',now() FROM ai_backtest_rows b, u
		WHERE b.workspace_id=$1 AND b.run_id=$2`, workspace, run, rows); err != nil {
		t.Fatalf("seed backtest sorting: %v", err)
	}
	// Two more models compared on the same conversations: the report's group reads all three.
	if _, err := pool.Exec(ctx, `WITH r AS (SELECT * FROM ai_backtest_runs WHERE id=$2),
		n AS (INSERT INTO ai_backtest_runs(workspace_id,group_id,group_position,sorting_run_id,state,trigger,knowledge,requested_size,sample_size,considered,
				eligible,draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at,
				started_at,finished_at)
			SELECT r.workspace_id,r.group_id,p,r.id,'finished','manual',r.knowledge,r.requested_size,r.sample_size,r.considered,r.eligible,'server',
				'Colliedesk AI','model-'||p,'low','server','Colliedesk AI',r.judge_model,'grade-1',now(),now(),now() FROM r, generate_series(2,3) p RETURNING id)
		INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,draft_text,reply_needed,has_missing_info,
			source_count,score,cause,reason,similarity,draft_latency_ms,draft_cost_micro_usd,drafted_at,scored_at)
		SELECT b.workspace_id,n.id,b.conversation_id,b.position,b.reply_message_id,b.replay_at,b.state,b.draft_text,b.reply_needed,b.has_missing_info,
			b.source_count,b.score,b.cause,b.reason,b.similarity,b.draft_latency_ms,1500,b.drafted_at,b.scored_at FROM ai_backtest_rows b, n
		WHERE b.workspace_id=$1 AND b.run_id=$2`, workspace, run); err != nil {
		t.Fatalf("seed backtest comparison: %v", err)
	}
	return run
}
