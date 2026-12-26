package mcpserver_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/polar"
)

// On the trial an AI agent reads that a reply cannot go, why and what lets it go in the call it makes
// anyway, before it writes; colliedesk_reply_send then says the same. Mail that counts shows nothing.
func TestAnAgentSeesThatTheTrialRefusesAReplyBeforeItWritesOne(t *testing.T) {
	e := newEnvWith(t, func(config *httpapi.Config) {
		config.Billing = polar.Config{AccessToken: "token-for-test", WebhookSecret: "secret-for-test", Products: polar.Products{TeamMonthly: "p1", TeamYearly: "p2", Founding: "p3"}}
	})
	w := e.newWorkspace("Refusal Desk", "admin@refusal.example.com")
	if status, body := e.rest(http.MethodPut, "/api/v1/channels/email", map[string]any{"support_address": "support@refusal.example.com"}, w.admin); status != http.StatusOK {
		t.Fatalf("email channel: %d %v", status, body)
	}
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@customer.example"}, w.admin)
	refused := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Typed in a form"}, w.admin)
	answerable := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Mailed"}, w.admin)
	for id, meta := range map[string]string{refused: `{"from":"ada@customer.example","via":"web_form","authentication":"none","attachments":[]}`,
		answerable: `{"from":"ada@customer.example","via":"platform","authentication":"pass","attachments":[]}`} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta) VALUES($1,$2,'incoming','Hello',$3)`, w.id, id, meta); err != nil {
			t.Fatal(err)
		}
	}
	session := e.connect(w.adminTier, "")
	got := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": refused})
	e.requireMatchesOutputSchema(session, "colliedesk_conversation_get", got)
	refusal, _ := got["trial_reply_refusal"].(map[string]any)
	if refusal["code"] != "trial_outbound_restricted" || refusal["reason"] != "address_not_confirmed" {
		t.Fatalf("trial_reply_refusal = %v", got["trial_reply_refusal"])
	}
	const why = "This customer typed their email address, so Colliedesk cannot confirm it is theirs."
	hint, _ := got["hint"].(string)
	for _, want := range []string{"colliedesk_reply_send is refused", why, "verify your sending domain in Settings or choose a plan", "colliedesk_note_add", "colliedesk_reply_draft"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint lacks %q: %s", want, hint)
		}
	}
	reply := map[string]any{"conversation_id": refused, "body": "Hi Ada.", "seen_reply_number": 0}
	if message := e.fails(session, "colliedesk_reply_send", reply); !strings.Contains(message, why) {
		t.Errorf("reply_send says %q, want the same reason", message)
	}
	for _, note := range []string{"colliedesk_note_add", "colliedesk_reply_draft"} {
		e.ok(session, note, map[string]any{"conversation_id": refused, "body": "Ada typed her address."})
	}
	got = e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": answerable})
	if hint, _ := got["hint"].(string); got["trial_reply_refusal"] != nil || strings.Contains(hint, "refused") {
		t.Fatalf("a customer who mailed: refusal %v, hint %v", got["trial_reply_refusal"], got["hint"])
	}
	reply["conversation_id"] = answerable
	e.ok(session, "colliedesk_reply_send", reply)
}
