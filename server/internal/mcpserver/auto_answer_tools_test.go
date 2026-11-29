package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// An AI agent reads in one call which articles AI would answer by itself, by title, from its own
// workspace only (#281).
func TestAutoAnswerReadinessToolNamesTheArticlesOfItsWorkspace(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace("Shadow Desk", "admin@shadow-a.example.com")
	b := e.newWorkspace("Other Shadow Desk", "admin@shadow-b.example.com")
	collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Help"}, a.admin)
	article := e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Printer paper jams", "body_md": "Open tray two.", "status": "published"}, a.admin)
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@shadow.example"}, a.admin)
	if _, err := e.pool.Exec(context.Background(), `WITH c AS (
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,$2,'Jam '||g FROM generate_series(1,3) g RETURNING id),
		dr AS (
			INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_excluded,outcome,similarity,decided_at)
			SELECT $1,id,'ready',true,'x',now()-interval '1 day',true,true,false,'workspace_not_ready','sent_unchanged',1,now()-interval '23 hours' FROM c RETURNING id)
		INSERT INTO ai_draft_sources(workspace_id,draft_id,kb_article_id,created_at) SELECT $1,id,$3,now() FROM dr`, a.id, contact, article); err != nil {
		t.Fatal(err)
	}
	reader := e.token(a.admin, "AI reader", "", []string{"ai_settings:read"})
	session := e.connect(reader, "")
	out := e.ok(session, "colliedesk_ai_auto_answer_readiness_get", map[string]any{})
	e.requireMatchesOutputSchema(session, "colliedesk_ai_auto_answer_readiness_get", out)
	readiness := out["readiness"].(map[string]any)
	workspace := readiness["workspace"].(map[string]any)
	articles := readiness["articles"].([]any)
	if workspace["gate"] != "open" || workspace["source"] != "none" || len(articles) != 1 || articles[0].(map[string]any)["title"] != "Printer paper jams" ||
		articles[0].(map[string]any)["sent_as_written"].(float64) != 3 || articles[0].(map[string]any)["gate"] != "closed" {
		t.Fatalf("readiness = %v", readiness)
	}
	other := e.ok(e.connect(b.adminTier, ""), "colliedesk_ai_auto_answer_readiness_get", map[string]any{})["readiness"].(map[string]any)
	if len(other["articles"].([]any)) != 0 {
		t.Fatalf("B reads A's readiness: %v", other)
	}
	// A token without ai_settings:read is told which permission it needs.
	narrow := e.token(a.admin, "Inbox reader", "", []string{"conversations:read"})
	if status, _ := e.rest(http.MethodGet, "/api/v1/ai/draft/readiness", nil, narrow); status != http.StatusForbidden {
		t.Fatalf("read token status = %d", status)
	}
	if message := e.fails(e.connect(narrow, ""), "colliedesk_ai_auto_answer_readiness_get", map[string]any{}); message == "" {
		t.Fatal("a refused call says nothing")
	}
}

// An AI agent stops a reply AI is about to send, and checks one it sent, in one call each, in its own
// workspace only; a wrong check is explained when the draft was not sent by AI.
func TestAutoSendToolsStopAndCheck(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace("Send Desk", "admin@send-a.example.com")
	b := e.newWorkspace("Other Send Desk", "admin@send-b.example.com")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@send.example"}, a.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Printer jam"}, a.admin)
	var held, sent string
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_at)
		VALUES($1,$2,'ready',true,'Open tray two.',now(),true,true,true,now()+interval '5 minutes') RETURNING id::text`, a.id, conversation).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_at,
			outcome,decided_at,auto_check_wanted) VALUES($1,$2,'ready',true,'Open tray two.',now()-interval '10 minutes',true,true,true,now()-interval '5 minutes','auto_sent',now()-interval '5 minutes',true)
		RETURNING id::text`, a.id, conversation).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	session := e.connect(a.send, "")
	stopped := e.ok(session, "colliedesk_ai_draft_auto_send_stop", map[string]any{"conversation_id": conversation, "draft_id": held})
	e.requireMatchesOutputSchema(session, "colliedesk_ai_draft_auto_send_stop", stopped)
	if reason := stopped["draft"].(map[string]any)["auto_send_stopped_reason"]; reason != "stopped" {
		t.Fatalf("stopped = %v", stopped)
	}
	if message := e.fails(session, "colliedesk_ai_draft_auto_send_stop", map[string]any{"conversation_id": conversation, "draft_id": sent}); message == "" {
		t.Fatal("stopping a reply AI sent says nothing")
	}
	checked := e.ok(session, "colliedesk_ai_auto_answer_check_set", map[string]any{"conversation_id": conversation, "draft_id": sent, "verdict": "wrong"})
	e.requireMatchesOutputSchema(session, "colliedesk_ai_auto_answer_check_set", checked)
	if verdict := checked["check"].(map[string]any)["verdict"]; verdict != "wrong" {
		t.Fatalf("checked = %v", checked)
	}
	if cleared := e.ok(session, "colliedesk_ai_auto_answer_check_set", map[string]any{"conversation_id": conversation, "draft_id": sent, "verdict": "clear"}); cleared["check"] != nil {
		t.Fatalf("cleared = %v", cleared)
	}
	if message := e.fails(session, "colliedesk_ai_auto_answer_check_set", map[string]any{"conversation_id": conversation, "draft_id": held, "verdict": "right"}); message == "" {
		t.Fatal("checking a draft AI did not send says nothing")
	}
	other := e.connect(b.send, "")
	if message := e.fails(other, "colliedesk_ai_auto_answer_check_set", map[string]any{"conversation_id": conversation, "draft_id": sent, "verdict": "right"}); message == "" {
		t.Fatal("B checked A's reply")
	}
	var checks int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM ai_auto_answer_checks WHERE draft_id=$1`, sent).Scan(&checks); err != nil || checks != 0 {
		t.Fatalf("checks after B's call = %d %v", checks, err)
	}
}

// An AI agent lists what customers answered under replies AI sent, by subject and article title, in one
// call, from its own workspace only.
func TestAutoAnswerFeedbackToolListsByName(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace("Feedback Desk", "admin@feedback-a.example.com")
	b := e.newWorkspace("Other Feedback Desk", "admin@feedback-b.example.com")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@feedback.example"}, a.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Printer jam"}, a.admin)
	if _, err := e.pool.Exec(context.Background(), `WITH d AS (INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_at,
			outcome,decided_at,auto_check_wanted) VALUES($1,$2,'ready',true,'Open tray two.',now()-interval '10 minutes',true,true,true,now()-interval '5 minutes','auto_sent',now()-interval '5 minutes',true)
		RETURNING id)
		INSERT INTO ai_auto_answer_feedback(workspace_id,draft_id,token_hash,expires_at,verdict,voted_at) SELECT $1,id,sha256(random()::text::bytea),now()+interval '7 days','didnt',now() FROM d`,
		a.id, conversation); err != nil {
		t.Fatal(err)
	}
	session := e.connect(a.read, "")
	out := e.ok(session, "colliedesk_ai_auto_answer_feedback_list", map[string]any{"verdict": "didnt"})
	e.requireMatchesOutputSchema(session, "colliedesk_ai_auto_answer_feedback_list", out)
	items := out["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["subject"] != "Printer jam" || items[0].(map[string]any)["contact_name"] != "Ada" {
		t.Fatalf("items = %v", items)
	}
	if other := e.ok(e.connect(b.read, ""), "colliedesk_ai_auto_answer_feedback_list", map[string]any{})["items"].([]any); len(other) != 0 {
		t.Fatalf("B lists A's answers: %v", other)
	}
}

// An AI agent reads a replay as auto-answer reads it in one call (its four numbers, whether it opens AI
// sending by itself), lists the wrong ones with the rows tool, and is told how to fix a filter sent with
// the sorted part (#281).
func TestAnAgentReadsAReplayAsAutoAnswerReadsIt(t *testing.T) {
	e, w := backtestEnv(t, "Replay Tools", "admin@replay-tools.example.com")
	ctx := context.Background()
	var conversation, message, run string
	if err := e.pool.QueryRow(ctx, `WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Lin','lin@replay.example') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,id,'Where is my order','resolved' FROM ct RETURNING id::text`, w.id).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'outgoing','It ships today.') RETURNING id::text`,
		w.id, conversation).Scan(&message); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at,purpose)
		VALUES($1,'finished','manual','as_of_reply',400,1,1,1,'provider','Team key','claude-sonnet-5-5','low','provider','Team key','claude-sonnet-5-5','grade-1',now(),now(),
			'auto_answer_gate') RETURNING id::text`, w.id).Scan(&run); err != nil {
		t.Fatal(err)
	}
	collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Help"}, w.admin)
	article := e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Shipping times", "body_md": "Orders ship in a day.", "status": "published"}, w.admin)
	if _, err := e.pool.Exec(ctx, `WITH r AS (INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,reply_needed,
			has_missing_info,score) VALUES($1,$2,$3,1,$4,now(),'scored',true,false,'partly') RETURNING 1)
		INSERT INTO ai_backtest_sources(workspace_id,run_id,conversation_id,position,kb_article_id) SELECT $1,$2,$3,1,$5 FROM r`, w.id, run, conversation, message, article); err != nil {
		t.Fatal(err)
	}
	session := e.connect(w.read, "")
	out := e.ok(session, "colliedesk_ai_auto_answer_replay_get", map[string]any{"backtest_id": run})
	e.requireMatchesOutputSchema(session, "colliedesk_ai_auto_answer_replay_get", out)
	replay := out["replay"].(map[string]any)
	if replay["drafted"].(float64) != 1 || replay["wrong"].(float64) != 1 || replay["opens"] != false || replay["model"] != "claude-sonnet-5-5" || replay["not_a_gate"] != "" {
		t.Fatalf("replay = %v", replay)
	}
	page := e.ok(session, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": run, "auto_answer": "wrong"})
	if items, _ := page["items"].([]any); len(items) != 1 || at(t, page, "items", 0, "subject") != "Where is my order" {
		t.Fatalf("wrong rows = %v", page)
	}
	if result := e.call(session, "colliedesk_ai_backtest_rows_list", map[string]any{"backtest_id": run, "part": "sorted", "auto_answer": "wrong"}); !result.IsError ||
		!strings.Contains(text(result), "auto_answer is for the replayed conversations") {
		t.Fatalf("auto_answer with part sorted: %s", text(result))
	}
	other := e.newWorkspace("Other Replay Tools", "admin@replay-tools-b.example.com")
	if message := e.fails(e.connect(other.adminTier, ""), "colliedesk_ai_auto_answer_replay_get", map[string]any{"backtest_id": run}); !strings.Contains(message, "No backtest") {
		t.Fatalf("B reads A's replay: %s", message)
	}
}
