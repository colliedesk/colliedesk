package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
)

// backtestEnv is a workspace with reply drafts on its own provider.
func backtestEnv(t *testing.T, name, email string) (*env, workspace) {
	t.Helper()
	fake := &aiprovider.Fake{}
	e := newEnvWith(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI = ai.Config{Build: func(ai.Spec) (aiprovider.Provider, error) { return fake, nil }}
	})
	w := e.newWorkspace(name, email)
	code, provider := e.rest(http.MethodPost, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Team key", "api_key": "sk-tools-0001",
		"models": []string{"claude-sonnet-5-5"}}, w.admin)
	if code != http.StatusCreated {
		t.Fatalf("provider: %d %v", code, provider)
	}
	id, _ := provider["id"].(string)
	if code, body := e.rest(http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": id, "enabled": true}, w.admin); code != http.StatusOK {
		t.Fatalf("slot: %d %v", code, body)
	}
	return e, w
}

// An AI agent runs a backtest in three calls: the estimate (what it sends where, and costs), the start
// once the person agreed, and the report, which names the models.
func TestAnAgentRunsABacktestInThreeCalls(t *testing.T) {
	e, w := backtestEnv(t, "Backtest Tools", "admin@backtest-tools.example.com")
	session := e.connect(w.adminTier, "")
	estimate := e.ok(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": false})
	if at(t, estimate, "estimate", "draft", "provider_label") != "Team key" || at(t, estimate, "estimate", "requested_size") != float64(200) {
		t.Fatalf("estimate = %v", estimate)
	}
	if n := count(t, e, `SELECT count(*) FROM ai_backtest_runs WHERE workspace_id=$1`, w.id); n != 0 {
		t.Fatalf("the estimate started %d runs", n)
	}
	started := e.ok(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": true, "estimate_micro_usd": at(t, estimate, "estimate", "estimate_micro_usd")})
	run, _ := at(t, started, "backtest", "id").(string)
	// An empty workspace has too few replies: the run ends at once and says how many it found.
	report := e.ok(session, "colliedesk_ai_backtest_get", nil)
	if at(t, report, "backtest", "id") != run || at(t, report, "backtest", "state") != "not_enough_replies" || at(t, report, "backtest", "draft", "model") != "claude-sonnet-5-5" ||
		at(t, report, "backtest", "counts", "sampled") != float64(0) {
		t.Fatalf("report = %v", report)
	}
	// A run that ended cannot be stopped; the refusal names the tools, never the REST API.
	result := e.call(session, "colliedesk_ai_backtest_cancel", map[string]any{"backtest_id": run})
	if !result.IsError || !strings.Contains(text(result), "colliedesk_ai_backtest_start") || strings.Contains(text(result), "/api/v1") {
		t.Fatalf("cancel an ended run: %s", text(result))
	}
	// Another workspace's id answers as an unknown one.
	other := e.newWorkspace("Other Tools", "admin@other-tools.example.com")
	result = e.call(e.connect(other.adminTier, ""), "colliedesk_ai_backtest_get", map[string]any{"backtest_id": run})
	if !result.IsError || !strings.Contains(text(result), "No backtest with that id in this workspace") {
		t.Fatalf("another workspace's run: %s", text(result))
	}
	if deleted := e.ok(session, "colliedesk_ai_backtest_delete", map[string]any{"backtest_id": run}); deleted["deleted"] != true {
		t.Fatalf("delete = %v", deleted)
	}
}

// A refused start says how to go on: a changed estimate comes back with the refusal, a missing one asks
// for it, and a run in the way is named with its stop tool.
func TestTheBacktestStartToolSaysHowToGoOn(t *testing.T) {
	e, w := backtestEnv(t, "Refusal Tools", "admin@refusal-tools.example.com")
	session := e.connect(w.adminTier, "")
	changed := e.ok(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": true, "estimate_micro_usd": 5})
	if changed["estimate_changed"] != true || at(t, changed, "estimate", "requested_size") != float64(200) {
		t.Fatalf("a changed estimate = %v", changed)
	}
	if result := e.call(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": true}); !result.IsError || !strings.Contains(text(result), "Send estimate_micro_usd") {
		t.Fatalf("no estimate: %s", text(result))
	}
	var running string
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at)
		VALUES($1,'running','manual','as_of_reply',200,0,0,0,'provider','Team key','claude-sonnet-5-5','low','provider','Team key','claude-sonnet-5-5','grade-1',now())
		RETURNING id::text`, w.id).Scan(&running); err != nil {
		t.Fatal(err)
	}
	result := e.call(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": true, "estimate_micro_usd": nil})
	if !result.IsError || !strings.Contains(text(result), running) || !strings.Contains(text(result), "colliedesk_ai_backtest_cancel") {
		t.Fatalf("a start while one runs: %s", text(result))
	}
	stopped := e.ok(session, "colliedesk_ai_backtest_cancel", map[string]any{"backtest_id": running})
	if at(t, stopped, "backtest", "state") != "cancelled" || at(t, stopped, "backtest", "stopped_by", "name") == nil {
		t.Fatalf("stopped = %v", stopped)
	}
}

// The rows tool lists a run's conversations with their subjects, and opens one side by side only with
// messages:read; a page cursor with one conversation is refused with what to do.
func TestAnAgentReadsABacktestsRows(t *testing.T) {
	e, w := backtestEnv(t, "Rows Tools", "admin@rows-tools.example.com")
	ctx := context.Background()
	var conversation, message, run string
	if err := e.pool.QueryRow(ctx, `WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Lin','lin@rows.example') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,id,'Where is my order','resolved' FROM ct RETURNING id::text`, w.id).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'outgoing','It ships today.') RETURNING id::text`,
		w.id, conversation).Scan(&message); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at)
		VALUES($1,'finished','manual','as_of_reply',200,1,1,1,'provider','Team key','claude-sonnet-5-5','low','provider','Team key','claude-sonnet-5-5','grade-1',now(),now())
		RETURNING id::text`, w.id).Scan(&run); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,draft_text,score,cause,
			reason,similarity,has_missing_info) VALUES($1,$2,$3,1,$4,now(),'scored','It ships soon.','partly','needed_lookup','Looked it up.',0.5,false)`,
		w.id, run, conversation, message); err != nil {
		t.Fatal(err)
	}
	session := e.connect(w.read, "")
	page := e.ok(session, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": run, "score": "partly"})
	items, _ := page["items"].([]any)
	if len(items) != 1 || at(t, page, "items", 0, "subject") != "Where is my order" || at(t, page, "items", 0, "cause") != "needed_lookup" {
		t.Fatalf("rows = %v", page)
	}
	row := e.ok(session, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": run, "conversation_id": conversation})
	if row["draft_text"] != "It ships soon." || row["real_reply_text"] != "It ships today." {
		t.Fatalf("row = %v", row)
	}
	if result := e.call(session, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": run, "conversation_id": conversation, "before": 1}); !result.IsError ||
		!strings.Contains(text(result), "before pages the list") {
		t.Fatalf("before with one row: %s", text(result))
	}
}

func count(t *testing.T, e *env, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An AI agent reads what a backtest's sorting pass sorted with the rows tool (part sorted): names and
// subjects, not only ids; a filter of the other part says what to send instead.
func TestAnAgentListsTheConversationsABacktestSorted(t *testing.T) {
	e, w := backtestEnv(t, "Sort Tools", "admin@sort-tools.example.com")
	ctx := context.Background()
	var conversation, run string
	if err := e.pool.QueryRow(ctx, `WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Lin','lin@sort.example') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,id,'Where is my order' FROM ct RETURNING id::text`, w.id).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at,
			sort_size,sort_considered,sort_marked_spam,sort_types,error_code)
		VALUES($1,'not_enough_replies','manual','as_of_reply',200,0,1,0,'server','Colliedesk AI','claude-haiku-5-5','low','server','Colliedesk AI',
			'claude-haiku-5-5','grade-1',now(),now(),1,1,0,'{Billing}','not_enough_replies') RETURNING id::text`, w.id).Scan(&run); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO ai_backtest_sorted(workspace_id,run_id,conversation_id,position,state,automated,need,type_expected,type_guess,reason,
			sorted_at) VALUES($1,$2,$3,1,'sorted',false,'lookup','Billing','Shipping','The customer asks where the order is.',now())`, w.id, run, conversation); err != nil {
		t.Fatal(err)
	}
	session := e.connect(w.read, "")
	got := e.ok(session, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": run, "part": "sorted", "match": "missed", "automated": false})
	if at(t, got, "items", 0, "subject") != "Where is my order" || at(t, got, "items", 0, "need") != "lookup" || at(t, got, "items", 0, "type_guess") != "Shipping" {
		t.Fatalf("sorted = %v", got)
	}
	report := e.ok(session, "colliedesk_ai_backtest_get", map[string]any{"backtest_id": run})
	if at(t, report, "backtest", "sorting", "needs", "lookup") != float64(1) || at(t, report, "backtest", "counts", "sorted") != float64(1) {
		t.Fatalf("report sorting = %v", at(t, report, "backtest", "sorting"))
	}
	for _, args := range []map[string]any{
		{"backtest_id": run, "part": "sorted", "score": "close"},
		{"backtest_id": run, "need": "lookup"},
	} {
		result := e.call(session, "colliedesk_ai_backtest_rows_list", args)
		if !result.IsError || !strings.Contains(text(result), "part") {
			t.Fatalf("%v: %s", args, text(result))
		}
	}
}

// An AI agent compares two models in three calls: the start tool for the estimate (both models priced
// apart), the start under one confirm, and the report, whose group names both.
func TestAnAgentComparesTwoModelsInThreeCalls(t *testing.T) {
	e, w := backtestEnv(t, "Compare Tools", "admin@compare-tools.example.com")
	code, provider := e.rest(http.MethodPost, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Second key", "api_key": "sk-compare-0002",
		"models": []string{"claude-haiku-5-5"}}, w.admin)
	if code != http.StatusCreated {
		t.Fatalf("provider: %d %v", code, provider)
	}
	var first string
	if err := e.pool.QueryRow(context.Background(), `SELECT provider_id::text FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, w.id).Scan(&first); err != nil {
		t.Fatal(err)
	}
	second, _ := provider["id"].(string)
	session := e.connect(w.adminTier, "")
	drafts := []any{map[string]any{"source": "provider", "provider_id": first, "model": "claude-sonnet-5-5"},
		map[string]any{"source": "provider", "provider_id": second, "model": "claude-haiku-5-5"}}
	// With no reply to replay, a comparison is refused with what to do instead.
	if result := e.call(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": false, "drafts": drafts}); !result.IsError ||
		!strings.Contains(text(result), "Leave drafts out") {
		t.Fatalf("a comparison with no reply: %s", text(result))
	}
	// 20 resolved conversations, each a customer message and an agent reply.
	if _, err := e.pool.Exec(context.Background(), `WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Ada','ada@compare.example') RETURNING id),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,ct.id,'Jam '||g,'resolved' FROM ct, generate_series(1,20) g RETURNING id),
		i AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,c.id,'incoming','It jams.',now()-interval '2 days' FROM c RETURNING 1)
		INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,c.id,'outgoing','Pull the paper.',now()-interval '1 day' FROM c`,
		w.id); err != nil {
		t.Fatal(err)
	}
	estimate := e.ok(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": false, "drafts": drafts})
	if perModel, _ := at(t, estimate, "estimate", "per_model").([]any); len(perModel) != 2 {
		t.Fatalf("estimate = %v", estimate)
	}
	started := e.ok(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": true, "drafts": drafts, "estimate_micro_usd": at(t, estimate, "estimate", "estimate_micro_usd")})
	run, _ := at(t, started, "backtest", "id").(string)
	report := e.ok(session, "colliedesk_ai_backtest_get", map[string]any{"backtest_id": run})
	group, _ := at(t, report, "backtest", "group").([]any)
	if len(group) != 2 || at(t, report, "backtest", "group", 1, "draft", "model") != "claude-haiku-5-5" ||
		at(t, report, "backtest", "group", 1, "draft", "provider_label") != "Second key" {
		t.Fatalf("group = %v", at(t, report, "backtest", "group"))
	}
	// A run again on an id of no run of this workspace says where to find one.
	result := e.call(session, "colliedesk_ai_backtest_start", map[string]any{"confirm": false, "sample_of": "00000000-0000-4000-8000-000000000999"})
	if !result.IsError || !strings.Contains(text(result), "No backtest with that sample_of id") {
		t.Fatalf("an unknown sample_of: %s", text(result))
	}
}
