package mcpserver_test

import (
	"context"
	"strings"
	"testing"
)

// An AI agent sees a conversation kept in sync with Freshdesk (#98) before it writes: conversation_get
// says synced_from freshdesk and what to do; reply_send is refused naming the tool and the import that
// end it. Another conversation, or one of another workspace with the same Freshdesk number, is not synced.
func TestAnAgentSeesAConversationKeptInSyncBeforeItReplies(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Synced From Desk", "admin@synced-from.example.com")
	other := e.newWorkspace("Synced From Other", "admin@synced-from-other.example.com")
	ctx := context.Background()
	conversation := func(in workspace, subject, number string) string {
		t.Helper()
		contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada-" + number + "@customer.example"}, in.admin)
		id := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject}, in.admin)
		if number != "" {
			if _, err := e.pool.Exec(ctx, `UPDATE conversations SET origin=jsonb_build_object('system','freshdesk','external_id',$2::text) WHERE id=$1`, id, number); err != nil {
				t.Fatal(err)
			}
			if _, err := e.pool.Exec(ctx, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,'freshdesk:account:4242','ticket',$2,$3,'done')`,
				in.id, number, id); err != nil {
				t.Fatal(err)
			}
		}
		e.incoming(in, id, "My printer jams.")
		return id
	}
	var job string
	if err := e.pool.QueryRow(ctx, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,report,started_at,full_pass_finished_at)
		VALUES($1,'import','freshdesk','synced.freshdesk.com','freshdesk:account:4242','syncing','sync','{"keep_in_sync":true}','OK','{}',now(),now()) RETURNING id::text`,
		w.id).Scan(&job); err != nil {
		t.Fatal(err)
	}
	synced, own := conversation(w, "Printer jams", "901"), conversation(w, "Made here", "")
	elsewhere := conversation(other, "Same Freshdesk number", "901")
	session := e.connect(w.adminTier, "")
	got := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": synced})
	if got["synced_from"] != "freshdesk" || !strings.Contains(got["hint"].(string), "colliedesk_import_switch") {
		t.Fatalf("a synced conversation = synced_from %v, hint %v", got["synced_from"], got["hint"])
	}
	e.requireMatchesOutputSchema(session, "colliedesk_conversation_get", got)
	if got := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": own}); got["synced_from"] != nil {
		t.Fatalf("a conversation made in Colliedesk = synced_from %v", got["synced_from"])
	}
	if got := e.ok(e.connect(other.adminTier, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": elsewhere}); got["synced_from"] != nil {
		t.Fatalf("another workspace's conversation = synced_from %v", got["synced_from"])
	}
	if message := e.fails(e.connect(other.adminTier, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": synced}); !strings.Contains(message, "No conversation") {
		t.Fatalf("another workspace reads the synced conversation: %q", message)
	}
	message := e.fails(session, "colliedesk_reply_send", map[string]any{"conversation_id": synced, "body": "Open tray two.", "seen_reply_number": 0})
	if !strings.Contains(message, "colliedesk_import_switch (import_id "+job+")") || !strings.Contains(message, "colliedesk_note_add") || strings.Contains(message, "{id}") {
		t.Fatalf("reply_send on a synced conversation: %q", message)
	}
	if n := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": synced}); len(n["messages"].([]any)) != 1 {
		t.Fatalf("a refused reply was written: %v", n["messages"])
	}
}
