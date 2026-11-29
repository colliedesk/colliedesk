package httpapi_test

import (
	"context"
	"net/http"
	"testing"
)

// Activation (#242) is the team answering a customer who wrote in: the reply that left Colliedesk on a
// conversation an email reached through the support address. A reply on an imported conversation is a
// first reply, never an activation; workspace B records nothing of A's.
func TestActivationNeedsAReplyToALiveEmailConversation(t *testing.T) {
	f := newLimitsFixture(t, true)
	ctx := context.Background()
	channel := queryString(t, f.pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='email' ORDER BY created_at LIMIT 1`, f.workspaceA)
	imported := queryString(t, f.pool, `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Old customer','old@customer.example') RETURNING id),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,channel_id) SELECT $1,k.id,'Imported order',$2::uuid FROM k RETURNING id)
		SELECT id::text FROM c`, f.workspaceA, channel)
	if _, err := f.pool.Exec(ctx, `INSERT INTO messages(workspace_id,conversation_id,kind,body,channel_id,origin,email_meta)
		VALUES($1,$2,'incoming','Where is my order?',$3,'{"system":"freshdesk"}','{"from":"old@customer.example"}')`, f.workspaceA, imported, channel); err != nil {
		t.Fatal(err)
	}
	if got := f.reply(t, f.adminA, imported); got.Code != http.StatusCreated {
		t.Fatalf("reply on the imported conversation: status=%d body=%s", got.Code, got.Body)
	}
	if got := onlyKind(milestonesOf(t, f.pool, f.workspaceA), "first_reply"); len(got) != 1 {
		t.Fatalf("first_reply = %+v, want the reply on the imported conversation", got)
	}
	if got := onlyKind(milestonesOf(t, f.pool, f.workspaceA), "activated"); len(got) != 0 {
		t.Fatalf("a reply on an imported conversation activated the workspace: %+v", got)
	}

	live := *f.receive(t, false, 1, "Order missing").ConversationID
	reply := request(t, f.api, http.MethodPost, "/api/v1/conversations/"+live+"/messages",
		map[string]any{"kind": "outgoing", "body": "It ships today"}, f.adminA, nil)
	if reply.Code != http.StatusCreated {
		t.Fatalf("reply: status=%d body=%s", reply.Code, reply.Body.String())
	}
	var sent struct {
		ID string `json:"id"`
	}
	decode(t, reply, &sent)
	if again := f.reply(t, f.adminA, live); again.Code != http.StatusCreated {
		t.Fatalf("second reply: status=%d", again.Code)
	}
	got := onlyKind(milestonesOf(t, f.pool, f.workspaceA), "activated")
	if len(got) != 1 || got[0].Detail["message_id"] != sent.ID || got[0].Detail["conversation_id"] != live || got[0].Source != "app" {
		t.Fatalf("activated = %+v, want one naming the reply %s on %s", got, sent.ID, live)
	}
	if got := queryString(t, f.pool, `SELECT (activated_at IS NOT NULL)::text FROM workspace_milestones WHERE workspace_id=$1`, f.workspaceA); got != "true" {
		t.Fatalf("workspace_milestones.activated_at set = %s", got)
	}
	if got := onlyKind(milestonesOf(t, f.pool, f.workspaceB), "activated"); len(got) != 0 {
		t.Fatalf("workspace B got A's activation: %+v", got)
	}
}
