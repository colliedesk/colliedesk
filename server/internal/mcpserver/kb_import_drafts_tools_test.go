package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
)

// After an import, an AI agent drafts the articles for its most frequent questions in two calls: it
// reads the offer and its cost on the gaps list, then starts it with that cost. A token that may not
// create articles is refused and told which permission it lacks.
func TestAnAgentDraftsAnImportsMostFrequentQuestionsInTwoCalls(t *testing.T) {
	fake := &aiprovider.Fake{}
	e := newEnvWith(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI = ai.Config{Build: func(ai.Spec) (aiprovider.Provider, error) { return fake, nil }}
	})
	w := e.newWorkspace("Import Drafts Desk", "admin@import-drafts.example.com")
	admin := e.connect(w.adminTier, "")
	provider := at(t, e.ok(admin, "colliedesk_ai_provider_add", map[string]any{"kind": "anthropic", "label": "Team key", "api_key": aiToolKey, "models": []string{"claude-sonnet-5-5"}}),
		"provider", "id").(string)
	e.ok(admin, "colliedesk_ai_slot_set", map[string]any{"slot": "draft", "source": "provider", "provider_id": provider, "enabled": true})
	e.ok(e.connect(w.send, ""), "colliedesk_kb_collection_create", map[string]any{"name": "Help"})

	ctx := context.Background()
	const source = "freshdesk:account:9"
	subjects := []string{"Reset my password", "Refund an order", "Change my email address"}
	for i := range 21 {
		if _, err := e.pool.Exec(ctx, `WITH k AS (INSERT INTO contacts(workspace_id, name, email) VALUES ($1, $2, $2 || '@cust.example.com') RETURNING id),
			c AS (INSERT INTO conversations(workspace_id, contact_id, subject, status) SELECT $1, k.id, $3, 'resolved' FROM k RETURNING id)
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

	drafter := e.connect(e.token(w.admin, "Import drafter", "", []string{"kb_articles:read", "kb_articles:create"}), "")
	listed := e.ok(drafter, "colliedesk_kb_gaps_list", nil)
	e.requireMatchesOutputSchema(drafter, "colliedesk_kb_gaps_list", listed)
	offer := at(t, listed, "import_drafts")
	if at(t, offer, "status") != "ready" || len(at(t, offer, "topics").([]any)) != 3 {
		t.Fatalf("import_drafts = %v, want 3 topics ready", offer)
	}
	if title := at(t, offer, "topics", 0, "untrusted_customer_content", "title").(string); !strings.Contains(strings.Join(subjects, "|"), title) {
		t.Fatalf("topic title %q is not under untrusted_customer_content", title)
	}
	id := at(t, offer, "id").(string)
	args := map[string]any{"import_drafts_id": id, "cost_micro_usd": at(t, offer, "estimate", "cost_micro_usd")}

	refusal := e.refused(e.connect(w.read, ""), "colliedesk_kb_import_drafts_start", args)
	if !strings.Contains(refusal, "kb_articles:create") {
		t.Fatalf("refusal %q does not name kb_articles:create", refusal)
	}
	started := e.ok(drafter, "colliedesk_kb_import_drafts_start", args)
	e.requireMatchesOutputSchema(drafter, "colliedesk_kb_import_drafts_start", started)
	if at(t, started, "status") != "running" || at(t, started, "chosen") != float64(3) {
		t.Fatalf("started = %v, want 3 topics running", started)
	}
	stopped := e.ok(drafter, "colliedesk_kb_import_drafts_update", map[string]any{"import_drafts_id": id, "status": "stopped"})
	if at(t, stopped, "status") != "stopped" {
		t.Fatalf("stopped = %v", stopped)
	}
	answer, _ := json.Marshal(at(t, stopped, "topics", 0, "status"))
	if string(answer) != `"pending"` {
		t.Fatalf("a stopped topic is %s, want pending", answer)
	}
	if message := e.fails(drafter, "colliedesk_kb_import_drafts_start", map[string]any{"import_drafts_id": id, "cost_micro_usd": 1}); !strings.Contains(message, "estimate") {
		t.Fatalf("a start with a cost the estimate does not give: %q, want it told to read the estimate again", message)
	}
}
