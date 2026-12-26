package mcpserver_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/colliedesk/colliedesk/server/internal/webhooks"
)

// An agent tells another system about conversations in two calls, then changes, pauses and removes the
// webhook by its name.
func TestAnAgentSetsUpAWebhookAndSendsATest(t *testing.T) {
	received := make(chan string, 10)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
	}))
	t.Cleanup(other.Close)
	e := newEnvWith(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI.AllowPrivateBaseURLs = true
	})
	w := e.newWorkspace("Hook Tools", "admin@hook-tools.example.com")
	agent := e.connect(w.adminTier, "")
	ask := func(tool string, arguments map[string]any) string {
		t.Helper()
		return asJSON(t, e.ok(agent, tool, arguments))
	}
	want := func(got string, words ...string) {
		t.Helper()
		for _, word := range words {
			if !strings.Contains(got, word) {
				t.Fatalf("got %s, want %s", got, word)
			}
		}
	}

	made := ask("colliedesk_webhook_save", map[string]any{"action": "create", "name": "CRM", "url": other.URL})
	want(made, `"secret":"whsec_`, `"conversation.customer_replied"`, `"enabled":true`)
	want(ask("colliedesk_webhook_send", map[string]any{"action": "test", "webhook": "crm"}), `"status":"sent"`, `"code":200`)
	if got := <-received; !strings.Contains(got, `"webhook.test"`) {
		t.Fatalf("received %s", got)
	}
	listed := ask("colliedesk_webhooks_get", map[string]any{})
	want(listed, `"CRM"`, `"can_store_secrets":true`)
	if strings.Contains(listed, "whsec_") {
		t.Fatalf("a read shows the secret: %s", listed)
	}

	// A real event, its delivery log and what was sent, which holds the customer's own words.
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim Customer", "email": "kim@customer.example.com"}, w.admin)
	e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Broken desk"}, w.admin)
	log := ask("colliedesk_webhooks_get", map[string]any{"webhook": "CRM", "status": []string{"queued"}})
	want(log, `"conversation.created"`, `"status":"queued"`, `"has_more":false`)
	worker := webhooks.Worker{Store: e.api.(*httpapi.Server).Store(), Sender: webhooks.NewSender(true, nil, nil), Origin: testOrigin,
		Now: func() time.Time { return time.Now().UTC().Add(2 * time.Second) }}
	if err := worker.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := <-received; !strings.Contains(got, "Broken desk") {
		t.Fatalf("received %s", got)
	}
	if log := ask("colliedesk_webhooks_get", map[string]any{"webhook": "CRM"}); strings.Contains(log, "Broken desk") {
		t.Fatalf("the log holds bodies nobody asked for: %s", log)
	}
	want(ask("colliedesk_webhooks_get", map[string]any{"webhook": "CRM", "bodies": true}), `"untrusted_customer_content":{"body":"`, "Broken desk")

	want(ask("colliedesk_webhook_save", map[string]any{"action": "edit", "webhook": "CRM", "name": "Desk CRM", "events": []string{"conversation.created"}, "include_message": true}),
		`"Desk CRM"`, `"include_message":true`)
	// What waits when it is turned off is kept, and can be sent once it is on again.
	e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Second"}, w.admin)
	want(ask("colliedesk_webhook_save", map[string]any{"action": "off", "webhook": "Desk CRM"}), `"enabled":false`, `"off_reason":"person"`)
	if refused := e.fails(agent, "colliedesk_webhook_send", map[string]any{"action": "resend", "webhook": "Desk CRM", "all_failed": true}); !strings.Contains(refused, "off") {
		t.Fatalf("resend while off = %q", refused)
	}
	want(ask("colliedesk_webhook_save", map[string]any{"action": "on", "webhook": "Desk CRM"}), `"enabled":true`)
	want(ask("colliedesk_webhook_send", map[string]any{"action": "resend", "webhook": "Desk CRM", "all_failed": true}), `"queued":1`)
	want(ask("colliedesk_webhook_save", map[string]any{"action": "rotate_secret", "webhook": "Desk CRM"}), `"secret":"whsec_`, `"old_secret_until"`)

	// A refusal says which field and why.
	if refused := e.fails(agent, "colliedesk_webhook_save", map[string]any{"action": "create", "name": "Bad", "url": "ftp://example.com"}); !strings.Contains(refused, "url:") {
		t.Fatalf("bad address = %q", refused)
	}
	if refused := e.fails(agent, "colliedesk_webhook_send", map[string]any{"action": "test", "webhook": "Nope"}); !strings.Contains(refused, "Desk CRM") {
		t.Fatalf("unknown name = %q", refused)
	}
	// Two of a name: the id picks one.
	second := e.ok(agent, "colliedesk_webhook_save", map[string]any{"action": "create", "name": "Desk CRM", "url": other.URL})["webhook"].(map[string]any)["id"].(string)
	if refused := e.fails(agent, "colliedesk_webhook_delete", map[string]any{"webhook": "Desk CRM"}); !strings.Contains(refused, second) {
		t.Fatalf("ambiguous name = %q", refused)
	}
	want(ask("colliedesk_webhook_delete", map[string]any{"webhook": second}), `"deleted":"Desk CRM"`)

	// Another workspace reaches none of it, and an agent without workspace:update is told so.
	b := e.newWorkspace("Other Hooks", "admin@other-hooks.example.com")
	foreign := e.connect(b.adminTier, "")
	if got := asJSON(t, e.ok(foreign, "colliedesk_webhooks_get", map[string]any{})); strings.Contains(got, "Desk CRM") {
		t.Fatalf("other workspace lists %s", got)
	}
	for tool, arguments := range map[string]map[string]any{
		"colliedesk_webhooks_get":   {"webhook": "Desk CRM"},
		"colliedesk_webhook_save":   {"action": "off", "webhook": "Desk CRM"},
		"colliedesk_webhook_send":   {"action": "test", "webhook": "Desk CRM"},
		"colliedesk_webhook_delete": {"webhook": "Desk CRM"},
	} {
		e.fails(foreign, tool, arguments)
	}
	if refused := e.fails(e.connect(w.send, ""), "colliedesk_webhooks_get", map[string]any{}); !strings.Contains(refused, "workspace:update") {
		t.Fatalf("a send token = %q", refused)
	}
	want(ask("colliedesk_webhook_delete", map[string]any{"webhook": "Desk CRM"}), `"deleted"`)
}
