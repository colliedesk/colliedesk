package httpapi_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/jackc/pgx/v5/pgxpool"
)

const proceduresListBudget = 50 * time.Millisecond

// TestProceduresListLatencyBudget holds the procedures list to docs/internals/performance.md: 50
// procedures, 20 of them live, and 10,000 drafts of the last 30 days written under them, each with a
// call billed to the server, and a trial of 100 conversations for each procedure. The list with every
// number stays within 50 ms p95, without parallel query and on one connection.
func TestProceduresListLatencyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 10,000 drafts")
	}
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.MaxConns = 1
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	admin := createSession(t, api, service, "Procedure Budget", "admin@procedure-budget.example.com")
	workspace := workspaceID(t, api, admin)
	for i := range 50 {
		response := request(t, api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("Kind "+string(rune('A'+i/26))+string(rune('a'+i%26))), admin, nil)
		wantResponse(t, response, http.StatusCreated, "")
		var p ai.Procedure
		decode(t, response, &p)
		if i < 20 {
			kbCall(t, api, http.MethodPatch, "/api/v1/ai/procedures/"+p.ID, map[string]any{"updated_at": p.UpdatedAt, "live": true}, admin, http.StatusOK, nil)
		}
	}
	ctx := context.Background()
	for _, sql := range []string{
		`WITH c AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Customer','customer@budget.example') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,c.id,'Work '||g,CASE WHEN g%3=0 THEN 'resolved' ELSE 'open' END
			FROM c, generate_series(1,10000) g`,
		`WITH c AS (SELECT id,row_number() OVER (ORDER BY created_at,id) AS n FROM conversations WHERE workspace_id=$1),
			p AS (SELECT id,name,row_number() OVER (ORDER BY name) - 1 AS n FROM ai_procedures WHERE workspace_id=$1),
			task AS (INSERT INTO ai_tasks(workspace_id,kind,conversation_id,state,finished_at) SELECT $1,'draft',id,'done',now() FROM c RETURNING id,conversation_id)
		INSERT INTO ai_drafts(workspace_id,conversation_id,task_id,status,text,created_at,ready_at,procedure_pick,procedure_id,procedure_version,procedure_name,
			handed_off,outcome,decided_at,similarity)
		SELECT $1,c.id,task.id,'ready','Draft '||c.n,now()-c.n*interval '4 minutes',now()-c.n*interval '4 minutes','picked',p.id,1,p.name,c.n%11=0,
			CASE c.n%4 WHEN 0 THEN 'sent_unchanged' WHEN 1 THEN 'sent_edited' END,
			CASE WHEN c.n%4<2 THEN now() END,CASE c.n%4 WHEN 0 THEN 1 WHEN 1 THEN 0.5 END
		FROM c JOIN task ON task.conversation_id=c.id JOIN p ON p.n=c.n%50`,
		`INSERT INTO messages(workspace_id,conversation_id,kind,body) SELECT $1,id,'outgoing','Done.' FROM conversations WHERE workspace_id=$1 ORDER BY id LIMIT 5000`,
		`WITH run AS (INSERT INTO ai_backtest_runs(workspace_id,state,purpose,trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,
				draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at,started_at,finished_at,procedures)
			SELECT $1,'finished','procedures','manual','as_of_reply',100,100,100,100,'server','Colliedesk AI','claude-haiku-5-5','low','server','Colliedesk AI',
				'claude-haiku-5-5','grade-1',now(),now(),now(),jsonb_build_array(jsonb_build_object('id',id::text,'version',1,'name',name))
			FROM ai_procedures WHERE workspace_id=$1 RETURNING id,(procedures->0->>'id')::uuid AS procedure_id),
			c AS (SELECT m.conversation_id,m.id,row_number() OVER (ORDER BY m.id) AS n FROM messages m WHERE m.workspace_id=$1),
			done AS (SELECT run.id AS run_id,run.procedure_id,row_number() OVER (ORDER BY run.id) - 1 AS n FROM run)
		INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,error_code,score,has_missing_info,procedure_id,procedure_version)
		SELECT $1,done.run_id,c.conversation_id,c.n-done.n*100,c.id,now(),CASE WHEN c.n%5=0 THEN 'failed' ELSE 'scored' END,CASE WHEN c.n%5=0 THEN 'timeout' END,
			CASE WHEN c.n%5=0 THEN NULL ELSE 'close' END,CASE WHEN c.n%5>0 THEN false END,done.procedure_id,1
		FROM done JOIN c ON c.n>done.n*100 AND c.n<=(done.n+1)*100`,
		`INSERT INTO ai_usage(workspace_id,task_id,feature,billed_to,provider_kind,provider_label,model,status,started_at,finished_at,cost_micro_usd)
			SELECT workspace_id,id,'draft','server','anthropic','x','m','ok',now(),now(),300 FROM ai_tasks WHERE workspace_id=$1`,
	} {
		if _, err := pool.Exec(ctx, sql, workspace); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE conversations, messages, ai_drafts, ai_tasks, ai_usage, ai_procedures, ai_backtest_runs, ai_backtest_rows`); err != nil {
		t.Fatal(err)
	}
	read := func() (time.Duration, ai.ProcedureList) {
		started := time.Now()
		response := request(t, api, http.MethodGet, "/api/v1/ai/procedures", nil, admin, nil)
		elapsed := time.Since(started)
		wantResponse(t, response, http.StatusOK, "")
		var list ai.ProcedureList
		decode(t, response, &list)
		return elapsed, list
	}
	_, list := read()
	drafts, cost := 0, int64(0)
	for _, p := range list.Items {
		if p.LastReplay == nil || p.LastReplay.UsedFor != 100 || p.LastReplay.Scored != 80 {
			t.Fatalf("fixture is not what the budget is about: last_replay = %+v", p.LastReplay)
		}
		drafts += p.Numbers.Drafts
		if p.Numbers.CostMicroUSD != nil {
			cost += *p.Numbers.CostMicroUSD
		}
	}
	if len(list.Items) != 50 || drafts != 10000 || cost != 3000000 {
		t.Fatalf("fixture is not what the budget is about: %d procedures, %d drafts, cost %d", len(list.Items), drafts, cost)
	}
	for range 9 {
		read()
	}
	p95 := bestOf(3, proceduresListBudget, func() time.Duration {
		samples := make([]time.Duration, 40)
		for index := range samples {
			samples[index], _ = read()
		}
		slices.Sort(samples)
		return samples[len(samples)*95/100-1]
	})
	t.Logf("procedures list p95=%s", p95)
	if p95 > proceduresListBudget {
		t.Fatalf("procedures list p95 exceeds %s: %s", proceduresListBudget, p95)
	}
}
