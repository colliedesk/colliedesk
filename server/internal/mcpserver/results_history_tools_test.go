package mcpserver_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// After an import, an AI agent reads in one call what the imported history says about repeated
// questions and hours, sets the minutes a reply takes, and opens the tickets behind a number; another
// workspace reads nothing of it.
func TestAnAgentReadsTheHistoryInOneCall(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("History Desk", "admin@history.example.com")
	other := e.newWorkspace("Other History Desk", "admin@other-history.example.com")
	ctx := context.Background()
	const source = "freshdesk:account:9"
	subjects := []string{"Reset my password", "Refund an order", "Change my email address"}
	for i := range 24 {
		if _, err := e.pool.Exec(ctx, `WITH k AS (INSERT INTO contacts(workspace_id, name, email) VALUES ($1, $2, $2 || '@cust.example.com') RETURNING id),
			c AS (INSERT INTO conversations(workspace_id, contact_id, subject, status, created_at, updated_at)
				SELECT $1, k.id, $3, 'resolved', now()-interval '40 days', now()-interval '40 days' FROM k RETURNING id),
			m AS (INSERT INTO messages(workspace_id, conversation_id, kind, body, created_at)
				SELECT $1, c.id, kind, 'Text', now()-interval '40 days' FROM c, unnest(ARRAY['incoming','outgoing']) kind RETURNING 1)
			INSERT INTO import_items(workspace_id, source, entity, source_id, target_id, status) SELECT $1, $4, 'ticket', c.id::text, c.id, 'done' FROM c`,
			w.id, fmt.Sprintf("asker%d", i), subjects[i%3], source); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.QueueKBImportDrafts(ctx, tx, w.id, source, "OK", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(e.pool).BuildKBGaps(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO results_state(workspace_id,baseline_source,baseline_anchor_at,baseline_import_status) VALUES($1,$2,now(),'OK')
		ON CONFLICT (workspace_id) DO UPDATE SET baseline_source=EXCLUDED.baseline_source, baseline_anchor_at=EXCLUDED.baseline_anchor_at, baseline_import_status='OK'`, w.id, source); err != nil {
		t.Fatal(err)
	}
	worker := results.NewWorker(database.New(e.pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	read := e.connect(w.read, "")
	out := e.ok(read, "colliedesk_results_history_get", nil)
	e.requireMatchesOutputSchema(read, "colliedesk_results_history_get", out)
	if at(t, out, "history", "state") != "ready" || at(t, out, "history", "source_name") != "Freshdesk" || at(t, out, "history", "totals", "tickets", "count") != float64(24) {
		t.Fatalf("history = %v", out)
	}
	// Without the knowledge permission there are counts and no customer words.
	if question := at(t, out, "history", "questions", 0).(map[string]any); question["title"] != nil {
		t.Fatalf("a question's words outside untrusted_customer_content: %v", question)
	}
	reader := e.connect(e.token(w.admin, "History reader", "", []string{"results:read", "kb_articles:read", "conversations:read", "team:read", "contacts:read"}), "")
	named := e.ok(reader, "colliedesk_results_history_get", nil)
	e.requireMatchesOutputSchema(reader, "colliedesk_results_history_get", named)
	question := at(t, named, "history", "questions", 0).(map[string]any)
	if title, _ := at(t, question, "untrusted_customer_content", "title").(string); !strings.Contains(strings.Join(subjects, "|"), title) || title == "" || question["title"] != nil {
		t.Fatalf("question = %v, want its title under untrusted_customer_content only", question)
	}
	opened := e.ok(reader, "colliedesk_inbox_search", map[string]any{"result": question["result"], "limit": 50})
	if ids := conversationIDs(t, opened); float64(len(ids)) != question["tickets"] {
		t.Fatalf("the question counts %v tickets and opens %d", question["tickets"], len(ids))
	}

	// Numbers are kept a day: opening an old one says where to read it again, not that something broke.
	stale := e.fails(reader, "colliedesk_inbox_search", map[string]any{"result": "00000000-0000-4000-8000-000000000000:history.tickets"})
	if !strings.Contains(stale, "colliedesk_results_history_get") || !strings.Contains(stale, "colliedesk_results_get") || strings.Contains(stale, "internal problem") {
		t.Fatalf("an old result: %q", stale)
	}

	args := map[string]any{"minutes_per_reply": 6}
	if refusal := e.refused(read, "colliedesk_results_history_update", args); !strings.Contains(refusal, "results:share") {
		t.Fatalf("refusal %q does not name results:share", refusal)
	}
	admin := e.connect(w.adminTier, "")
	updated := e.ok(admin, "colliedesk_results_history_update", args)
	e.requireMatchesOutputSchema(admin, "colliedesk_results_history_update", updated)
	if at(t, updated, "history", "minutes", "value") != float64(6) || at(t, updated, "history", "minutes", "from") != "typed" {
		t.Fatalf("updated = %v", updated)
	}
	cleared := e.ok(admin, "colliedesk_results_history_update", map[string]any{"minutes_per_reply": nil})
	if at(t, cleared, "history", "minutes", "value") != nil {
		t.Fatalf("minutes taken back = %v", cleared)
	}
	if message := e.fails(admin, "colliedesk_results_history_update", map[string]any{}); !strings.Contains(message, "minutes_per_reply") {
		t.Fatalf("an empty update: %q, want it told what to give", message)
	}

	elsewhere := e.ok(e.connect(other.read, ""), "colliedesk_results_history_get", nil)
	if at(t, elsewhere, "history", "state") != "none" {
		t.Fatalf("another workspace's history = %v", elsewhere)
	}
}
