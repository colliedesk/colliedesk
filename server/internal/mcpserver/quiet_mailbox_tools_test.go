package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/mailboxquiet"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// An AI agent learns that a support address stopped receiving mail with one call: the channel is
// needs_attention / no_recent_mail and its message names the address and what to check. Another
// workspace's agent sees nothing of it.
func TestAnAgentSeesAQuietMailboxInOneCallAndNotAnotherWorkspacesOne(t *testing.T) {
	e := newEnvWith(t, func(config *httpapi.Config) {
		config.Email = email.Config{SMTP: email.SMTPConfig{Host: "smtp.test.invalid", Port: 587, StartTLS: true}, FromPolicy: email.FromPolicyAny,
			HostedMailDomain: "desk.colliedesk.test", PlatformInboundSecret: "platform-inbound-secret-0123456789abcdef", TrustedAuthServID: "mx.example.net"}
	})
	w := e.newWorkspace("Quiet Tools Desk", "admin@quiet-tools.example.com")
	other := e.newWorkspace("Other Quiet Desk", "admin@other-quiet.example.com")
	for _, item := range []workspace{w, other} {
		if status, body := e.rest(http.MethodPut, "/api/v1/channels/email", map[string]any{"support_address": "support@" + item.id + ".example.com"}, item.admin); status != http.StatusOK {
			t.Fatalf("connect email: status=%d body=%v", status, body)
		}
	}
	channelOf := func(token string) string {
		_, channels := e.rest(http.MethodGet, "/api/v1/channels", nil, token)
		for _, item := range channels["items"].([]any) {
			if channel := item.(map[string]any); channel["type"] == "email" {
				return channel["id"].(string)
			}
		}
		t.Fatal("no email channel")
		return ""
	}
	quiet, busy := channelOf(w.admin), channelOf(other.admin)
	// Mail every day for a week and the week before, the last email 25 hours ago, in the first workspace.
	// The second workspace's mail is as old, but its mailbox has been empty before: it is never quiet.
	for _, mailbox := range []struct {
		id   string
		days int
	}{{quiet, 8}, {busy, 2}} {
		if _, err := e.pool.Exec(context.Background(), `INSERT INTO channel_inbound_events(workspace_id,channel_id,state,raw,received_at)
			SELECT workspace_id,id,'processed','{}',now()-interval '25 hours'-d*interval '24 hours' FROM channels, generate_series(0,$2::int-1) d WHERE id=$1`, mailbox.id, mailbox.days); err != nil {
			t.Fatal(err)
		}
	}
	worker := mailboxquiet.Worker{Store: store.New(e.pool)}
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	session := e.connect(w.read, "")
	listed := stringify(e.ok(session, "colliedesk_channels_list", nil))
	if !strings.Contains(listed, "no_recent_mail") || !strings.Contains(listed, "No email has arrived at support@"+w.id+".example.com since ") {
		t.Fatalf("channels_list = %s", listed)
	}
	one := stringify(e.ok(session, "colliedesk_channels_get", map[string]any{"channel_id": quiet}))
	if !strings.Contains(one, "no_recent_mail") || !strings.Contains(one, "needs_attention") {
		t.Fatalf("channels_get = %s", one)
	}
	otherList := stringify(e.ok(e.connect(other.read, ""), "colliedesk_channels_list", nil))
	if strings.Contains(otherList, "no_recent_mail") || strings.Contains(otherList, w.id) {
		t.Fatalf("the other workspace's channels_list = %s", otherList)
	}
	if message := e.fails(session, "colliedesk_channels_get", map[string]any{"channel_id": busy}); message == "" {
		t.Fatal("another workspace's channel was readable")
	}
}
