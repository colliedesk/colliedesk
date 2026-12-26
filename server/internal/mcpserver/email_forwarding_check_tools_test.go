package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

type countingMailer struct{ sent atomic.Int32 }

func (m *countingMailer) Send(context.Context, string, string, []string, []byte) error {
	m.sent.Add(1)
	return nil
}

// An AI agent that guided the forwarding checks it with one call and reads the outcome in the channel's
// settings. It needs channels:update, and another workspace's channel is not found.
func TestAnAgentChecksTheForwardingAndReadsWhetherItCameBack(t *testing.T) {
	mailer := &countingMailer{}
	e := newEnvWith(t, func(config *httpapi.Config) {
		config.Email.MailFromDomain = "mail.colliedesk.test"
		config.AlertMailer = mailer
	})
	w := e.newWorkspace("Forward Tools", "admin@forward-tools.example.com")
	other := e.newWorkspace("Other Forward", "admin@other-forward.example.com")
	for _, item := range []workspace{w, other} {
		if status, body := e.rest(http.MethodPut, "/api/v1/channels/email", map[string]any{"support_address": "support@" + item.id + ".example.com"}, item.admin); status != http.StatusOK {
			t.Fatalf("connect email: status=%d body=%v", status, body)
		}
	}
	session, stranger := e.connect(w.adminTier, ""), e.connect(other.adminTier, "")
	channel := e.ok(session, "colliedesk_email_channel_get", nil)["email_channel"].(map[string]any)
	id := channel["channel_id"].(string)
	if check := channel["forwarding_check"].(map[string]any); check["available"] != true || check["sent_at"] != nil {
		t.Fatalf("before a check = %v, want available and nothing sent", check)
	}
	if sent := e.ok(session, "colliedesk_email_forwarding_check_send", map[string]any{"channel_id": id}); sent["sent_to"] != "support@"+w.id+".example.com" {
		t.Fatalf("check = %v, want it sent to the support address", sent)
	}
	check := e.ok(session, "colliedesk_email_channel_get", nil)["email_channel"].(map[string]any)["forwarding_check"].(map[string]any)
	if check["sent_at"] == nil || check["arrived_at"] != nil {
		t.Fatalf("after a check = %v, want sent and not back", check)
	}
	if message := e.fails(stranger, "colliedesk_email_forwarding_check_send", map[string]any{"channel_id": id}); !strings.Contains(message, "No email channel") {
		t.Fatalf("another workspace's channel: %q", message)
	}
	if got := mailer.sent.Load(); got != 1 {
		t.Fatalf("%d emails, want one", got)
	}
}
