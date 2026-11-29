package mcpserver_test

import (
	"context"
	"net/http"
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
