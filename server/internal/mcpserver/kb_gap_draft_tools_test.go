package mcpserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
)

// An AI agent turns the top knowledge gap into a draft article in two calls: it lists the gaps, then
// asks for a draft of the first one. The draft names the resolved conversations it was written from,
// their subjects under untrusted_customer_content, and stays a draft: the same token, which may create
// articles but not publish them, is refused the publish and told it lacks kb_articles:publish.
func TestAnAgentDraftsAnArticleFromTheTopKnowledgeGapInTwoCalls(t *testing.T) {
	fake := &aiprovider.Fake{}
	e := newEnvWith(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI = ai.Config{Build: func(ai.Spec) (aiprovider.Provider, error) { return fake, nil }}
	})
	w := e.newWorkspace("Gap Draft Desk", "admin@gap-draft.example.com")
	admin := e.connect(w.adminTier, "")
	provider := at(t, e.ok(admin, "colliedesk_ai_provider_add", map[string]any{"kind": "anthropic", "label": "Team key", "api_key": aiToolKey, "models": []string{"claude-sonnet-5-5"}}),
		"provider", "id").(string)
	e.ok(admin, "colliedesk_ai_slot_set", map[string]any{"slot": "draft", "source": "provider", "provider_id": provider, "enabled": true})
	send := e.connect(w.send, "")
	e.ok(send, "colliedesk_kb_collection_create", map[string]any{"name": "Printing"})

	contact := e.created("/api/v1/contacts", map[string]any{"name": "Grace", "email": "grace@cust.example.com"}, w.admin)
	var resolved []string
	for _, subject := range []string{"Printer jam in tray two", "Paper jams in tray two again"} {
		conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, w.admin)
		e.incoming(w, conversation, "The printer jams on tray two. Write to buyer@cust.example.com about order 44556677.")
		e.rest(http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "Pull the paper out of tray two and close it."}, w.admin)
		e.rest(http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, w.admin)
		resolved = append(resolved, conversation)
	}
	ctx := context.Background()
	var gap string
	if err := e.pool.QueryRow(ctx, `INSERT INTO kb_gaps(workspace_id, title, query_key, askers, first_seen, last_seen)
		VALUES ($1, 'printer jam tray two', 'printer jam tray two', 2, now() - interval '3 hours', now() - interval '1 hour') RETURNING id::text`, w.id).Scan(&gap); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO kb_gap_signals(workspace_id, gap_id, kind, source_id, text, asker_key, created_at)
		VALUES ($1, $2, 'search_no_result', 's1', 'printer jam tray two', sha256('reader one'::bytea), now() - interval '1 hour')`, w.id, gap); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(e.pool).BuildAIRetrieval(ctx); err != nil {
		t.Fatal(err)
	}
	answer, _ := json.Marshal(map[string]any{"title": "Clear a paper jam in tray two", "body_md": "Open tray two and pull the paper out gently."})
	usage := aiprovider.Usage{Reported: true, InputTokens: 1500, OutputTokens: 400}
	fake.Script(aiprovider.FakeReply{Response: aiprovider.Response{Text: string(answer), JSON: string(answer), Stop: aiprovider.StopDone, Model: "claude-sonnet-5-5",
		Usage: usage, Hops: []aiprovider.Hop{{Model: "claude-sonnet-5-5", Usage: usage}}}})

	drafter := e.connect(e.token(w.admin, "Gap drafter", "", []string{"kb_articles:read", "kb_articles:create", "conversations:read"}), "")
	top := at(t, e.ok(drafter, "colliedesk_kb_gaps_list", nil), "items", 0, "id").(string)
	e.refused(e.connect(w.read, ""), "colliedesk_kb_gap_draft", map[string]any{"gap_id": top})
	draft := e.ok(drafter, "colliedesk_kb_gap_draft", map[string]any{"gap_id": top})
	e.requireMatchesOutputSchema(drafter, "colliedesk_kb_gap_draft", draft)
	if at(t, draft, "article", "status") != "draft" || at(t, draft, "article", "team_text", "title") != "Clear a paper jam in tray two" {
		t.Fatalf("draft = %v, want the model's article kept as a draft", draft)
	}
	if at(t, draft, "gap_source", "gap_id") != gap {
		t.Fatalf("gap source = %v, want gap %s", at(t, draft, "gap_source"), gap)
	}
	var used []string
	for _, source := range at(t, draft, "gap_source", "conversations").([]any) {
		used = append(used, at(t, source, "conversation_id").(string))
		if at(t, source, "display_ref") == "" || !strings.Contains(at(t, source, "untrusted_customer_content", "subject").(string), "ray two") {
			t.Fatalf("source %v, want its code and its subject under untrusted_customer_content", source)
		}
	}
	slices.Sort(used)
	slices.Sort(resolved)
	if !slices.Equal(used, resolved) {
		t.Fatalf("conversations used = %v, want the two resolved ones %v", used, resolved)
	}
	// Read later, the draft still names the gap and the conversations it was written from.
	draftID := at(t, draft, "article", "id")
	read := e.ok(drafter, "colliedesk_kb_article_get", map[string]any{"article_id": draftID})
	e.requireMatchesOutputSchema(drafter, "colliedesk_kb_article_get", read)
	if at(t, read, "gap_source", "gap_id") != gap || len(at(t, read, "gap_source", "conversations").([]any)) != len(resolved) {
		t.Fatalf("article read = %v, want gap %s and its %d conversations", read["gap_source"], gap, len(resolved))
	}
	// Publishing is a person's (or a wider token's) decision: the drafter's token is refused, by name.
	if message := e.refused(drafter, "colliedesk_kb_articles_publish", map[string]any{"article_ids": []any{draftID}}); !strings.Contains(message, "kb_articles:publish") {
		t.Fatalf("publish with the drafter's token: %q, want the refusal to name kb_articles:publish", message)
	}
	if status := at(t, e.ok(send, "colliedesk_kb_article_get", map[string]any{"article_id": draftID}), "article", "status"); status != "draft" {
		t.Fatalf("article status after the refused publish = %v, want draft", status)
	}
	for _, request := range fake.Requests() {
		if raw, _ := json.Marshal(request); strings.Contains(string(raw), "buyer@cust.example.com") || strings.Contains(string(raw), "44556677") {
			t.Fatalf("the model was sent the customer's email or order number: %s", raw)
		}
	}
}

// An agent that asks for a draft of a gap that is not in its workspace hears that the id is wrong and
// how to find the right one, even while reply drafts are off: it is never sent to change a setting
// for a mistake in its own call. A gap that is there still says that reply drafts are off.
func TestDraftingAnUnknownGapSaysToListTheGapsWhateverTheAISetting(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Gap Mistake Desk", "admin@gap-mistake.example.com")
	other := e.newWorkspace("Gap Other Desk", "admin@gap-other.example.com")
	send := e.connect(w.send, "")
	e.ok(send, "colliedesk_kb_collection_create", map[string]any{"name": "Printing"})
	ctx := context.Background()
	gapOf := func(workspaceID string) string {
		var gap string
		if err := e.pool.QueryRow(ctx, `INSERT INTO kb_gaps(workspace_id, title, query_key, askers, first_seen, last_seen)
			VALUES ($1, 'printer jam', 'printer jam', 1, now(), now()) RETURNING id::text`, workspaceID).Scan(&gap); err != nil {
			t.Fatal(err)
		}
		return gap
	}
	mine, theirs := gapOf(w.id), gapOf(other.id)

	for _, id := range []string{"6f1c2b9e-0d4a-4c1e-9a77-3e5b8d2f1a60", theirs} {
		message := e.fails(send, "colliedesk_kb_gap_draft", map[string]any{"gap_id": id})
		if !strings.Contains(message, "colliedesk_kb_gaps_list") || strings.Contains(message, "Built-in AI") {
			t.Errorf("draft of gap %s with reply drafts off: %q, want a not-found that says to list the gaps", id, message)
		}
	}
	if message := e.fails(send, "colliedesk_kb_gap_draft", map[string]any{"gap_id": mine}); !strings.Contains(message, "turns it on in Settings → Built-in AI") {
		t.Errorf("draft of a gap that is there with reply drafts off: %q, want the setting to turn on", message)
	}
}
