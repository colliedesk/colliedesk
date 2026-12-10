package mcpserver_test

import (
	"context"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// An AI agent learns, in the same call that names the knowledge base address, which mail to it was
// dropped over an hourly cap: the reason, the member by name, the cap and the count. It sees only its
// own workspace's.
func TestTheEmailChannelToolListsKnowledgeBaseMailDroppedOverACap(t *testing.T) {
	hosted := newEnvWith(t, func(config *httpapi.Config) {
		config.Email.HostedMailDomain = "desk.colliedesk.test"
		config.Email.PlatformInboundSecret = "platform-inbound-secret-0123456789abcdef"
		config.Email.TrustedAuthServID = "mx.example.net"
	})
	w := hosted.newWorkspace("KB Drops Tools", "admin@kb-drops-tools.example.com")
	other := hosted.newWorkspace("KB Drops Other", "admin@kb-drops-other.example.com")
	for _, ws := range []workspace{w, other} {
		if _, err := hosted.pool.Exec(context.Background(), `INSERT INTO kb_email_drops(workspace_id,reason,sender_agent_id,hour,"limit",count,first_at,last_at)
			SELECT $1,'sender_hourly_cap',a.id,date_trunc('hour',now(),'UTC'),20,7,now(),now() FROM agents a WHERE a.workspace_id=$1`, ws.id); err != nil {
			t.Fatal(err)
		}
	}
	session := hosted.connect(w.adminTier, "")
	got := hosted.ok(session, "colliedesk_email_channel_get", nil)
	drops, _ := at(t, got, "email_channel", "kb_address_drops").([]any)
	if len(drops) != 1 {
		t.Fatalf("kb_address_drops = %v, want the workspace's one row", at(t, got, "email_channel", "kb_address_drops"))
	}
	drop, _ := drops[0].(map[string]any)
	sender, _ := drop["sender"].(map[string]any)
	if drop["reason"] != "sender_hourly_cap" || drop["limit"] != float64(20) || drop["count"] != float64(7) || sender == nil || sender["name"] == "" || sender["id"] == "" {
		t.Fatalf("drop = %v, want sender_hourly_cap of the admin by name, limit 20, count 7", drop)
	}

	plain := newEnv(t)
	own := plain.newWorkspace("KB Drops Plain", "admin@kb-drops-plain.example.com")
	got = plain.ok(plain.connect(own.adminTier, ""), "colliedesk_email_channel_get", nil)
	if channel, _ := got["email_channel"].(map[string]any); channel == nil {
		t.Fatalf("no email_channel in %v", got)
	} else if drops, present := channel["kb_address_drops"]; !present || drops != nil {
		t.Fatalf("kb_address_drops on a server without hosted mail = %v (present %v), want null", drops, present)
	}
}
