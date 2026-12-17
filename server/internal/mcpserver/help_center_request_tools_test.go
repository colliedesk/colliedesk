package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// An AI agent turns a help center's request pages on in one call and reads whether they are on, with
// the requests waiting for their confirmation, in one more. Without contacts:read the waiting requests'
// addresses are left out, and the rest still answers; another workspace's requests never show.
func TestAnAgentTurnsHelpCenterRequestsOnAndReadsTheWaitingOnes(t *testing.T) {
	e := newEnvWith(t, func(config *httpapi.Config) {
		config.Email.SMTP, config.Email.MailFromDomain = email.SMTPConfig{Host: "smtp.test.invalid", Port: 587, StartTLS: true}, "mail.requests.example"
	})
	w := e.newWorkspace("Requests Tools", "admin@requests-tools.example.com")
	other := e.newWorkspace("Requests Tools Other", "admin@requests-tools-other.example.com")
	admin := e.connect(w.adminTier, "")
	on := e.ok(admin, "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "Tools help", "locale": "en", "request_form": true})
	e.requireMatchesOutputSchema(admin, "colliedesk_help_center_update", on)
	if at(t, on, "help_center", "request_form") != true {
		t.Fatalf("after turning requests on: %v", on)
	}
	e.ok(e.connect(other.adminTier, ""), "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "Other", "locale": "en", "request_form": true})
	for _, seed := range []struct{ workspace, email string }{{w.id, "hana@kumo.example.com"}, {other.id, "secret@other.example.com"}} {
		if _, err := e.pool.Exec(context.Background(), `INSERT INTO help_center_requests(workspace_id,help_center_id,channel_id,email,subject,description,dedupe_hash,locale,page_address,site_title,expires_at)
			VALUES($1,primary_help_center_id($1),(SELECT id FROM channels WHERE workspace_id=$1 AND type='help_center_request'),$2::text,'Invoice is wrong','d',sha256(convert_to($2::text,'UTF8')),'en','https://x','t',now()+interval '7 days')`,
			seed.workspace, seed.email); err != nil {
			t.Fatal(err)
		}
	}
	got := e.ok(admin, "colliedesk_help_center_get", map[string]any{})
	e.requireMatchesOutputSchema(admin, "colliedesk_help_center_get", got)
	if got["pending_requests_count"] != float64(1) || !strings.Contains(stringify(got), "hana@kumo.example.com") ||
		strings.Contains(stringify(got), "secret@other.example.com") || at(t, got, "help_center", "request_form") != true {
		t.Fatalf("help center get = %v", got)
	}
	reader := e.connect(e.token(w.admin, "help center only", "", []string{"help_center:read"}), "")
	limited := e.ok(reader, "colliedesk_help_center_get", map[string]any{})
	if _, shown := limited["pending_requests"]; shown || at(t, limited, "help_center", "request_form") != true {
		t.Fatalf("without contacts:read: %v", limited)
	}
	if message := e.fails(e.connect(w.read, ""), "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "x", "locale": "en", "request_form": false}); message == "" {
		t.Fatal("a read token turned requests off")
	}
	_, body := e.rest(http.MethodGet, "/api/v1/help-center", nil, w.admin)
	if body["request_form"] != true {
		t.Fatalf("REST says %v", body)
	}
}
