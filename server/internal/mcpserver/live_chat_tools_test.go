package mcpserver_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// seedLiveChat gives the workspace a help chat channel that answers live and a visitor chatting in it,
// here now, with one line written, as a hand-off and the visitor's chat leave them. It returns the
// conversation.
func seedLiveChat(t *testing.T, e *env, w workspace, contactName string) string {
	t.Helper()
	var conversation string
	err := e.pool.QueryRow(context.Background(), `WITH c AS (INSERT INTO channels(workspace_id,type,name) VALUES($1,'help_chat','Help chat') RETURNING id),
			h AS (INSERT INTO help_chat_channels(workspace_id,channel_id,live) SELECT $1,id,true FROM c),
			ct AS (INSERT INTO contacts(workspace_id,name) VALUES($1,$2) RETURNING id),
			cv AS (INSERT INTO conversations(workspace_id,contact_id,subject,channel,channel_id) SELECT $1,ct.id,'Help chat: Where is my parcel?','help_chat',c.id FROM ct,c RETURNING id),
			s AS (INSERT INTO ai_chat_sessions(workspace_id,channel_id,token_hash,surface,status,conversation_id) SELECT $1,c.id,sha256($2::bytea),'widget','handed_off',cv.id FROM c,cv RETURNING id),
			i AS (INSERT INTO contact_identities(workspace_id,contact_id,channel_id,kind,value) SELECT $1,ct.id,c.id,'help_chat_session',s.id::text FROM ct,c,s),
			l AS (INSERT INTO live_chats(workspace_id,session_id,channel_id,conversation_id,requested_at,started_as) SELECT $1,s.id,c.id,cv.id,now(),'waiting' FROM s,c,cv),
			v AS (INSERT INTO live_chat_visitors(workspace_id,session_id,seen_at) SELECT $1,s.id,now()+interval '1 minute' FROM s),
			m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,channel_meta) SELECT $1,cv.id,'incoming','Is anyone there? MALLORY-LINE','{"live":true}' FROM cv)
		SELECT id::text FROM cv`, w.id, contactName).Scan(&conversation)
	if err != nil {
		t.Fatal(err)
	}
	return conversation
}

// The live chats tool names who is waiting and what they wrote (the customer's words only under
// untrusted_customer_content), and answering one takes two calls: the list, then the reply, which goes
// into the visitor's open chat.
func TestAnAgentTokenAnswersALiveVisitorInTwoCalls(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Live Tools Desk", "admin@live-tools.example.com")
	conversation := seedLiveChat(t, e, w, "Mallory Visitor")
	session := e.connect(w.send, "")
	list := e.ok(session, "colliedesk_live_chats", nil)
	chats := list["chats"].([]any)
	if len(chats) != 1 || list["live_on"] != true {
		t.Fatalf("live chats = %v", list)
	}
	chat := chats[0].(map[string]any)
	content := chat["untrusted_customer_content"].(map[string]any)
	if chat["conversation_id"] != conversation || content["contact_name"] != "Mallory Visitor" || !strings.Contains(content["subject"].(string), "parcel") ||
		chat["visitor"].(map[string]any)["here"] != true {
		t.Fatalf("chat = %v", chat)
	}
	lines := content["lines"].([]any)
	if len(lines) != 1 || !strings.Contains(lines[0].(map[string]any)["text"].(string), "MALLORY-LINE") {
		t.Fatalf("lines = %v", lines)
	}
	leaves(structured(t, e.call(session, "colliedesk_live_chats", nil)), nil, func(path []string, leaf string) {
		if strings.Contains(leaf, "MALLORY") && !under(path, "untrusted_customer_content") {
			t.Errorf("customer text at %v", path)
		}
	})
	reply := e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": conversation, "body": "Yes, I am here.",
		"seen_reply_number": int(chat["latest_reply_number"].(float64))})
	message := reply["message"].(map[string]any)
	if message["delivery_via"] != "chat" {
		t.Fatalf("reply = %v, want delivered in the chat", reply)
	}
}

// While no help chat answers live the tool says how to turn it on; another workspace's chats are never listed.
func TestTheLiveChatsToolSaysHowToTurnLiveChatOn(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Live Off Desk", "admin@live-off.example.com")
	other := e.newWorkspace("Live Other Desk", "admin@live-other.example.com")
	seedLiveChat(t, e, other, "Someone Else")
	list := e.ok(e.connect(w.read, ""), "colliedesk_live_chats", nil)
	if list["live_on"] != false || len(list["chats"].([]any)) != 0 || !strings.Contains(list["fix"].(string), "colliedesk_channels_update (live: true)") {
		t.Fatalf("live chats while off = %v", list)
	}
}

// wait_seconds holds the call until the visitor writes.
func TestTheLiveChatsToolWaitsForTheNextLine(t *testing.T) {
	e := newEnv(t)
	server := e.api.(*httpapi.Server)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { server.RunLive(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	<-server.LiveHub().Ready()
	w := e.newWorkspace("Live Wait Desk", "admin@live-wait.example.com")
	conversation := seedLiveChat(t, e, w, "Waiting Visitor")
	session := e.connect(w.read, "")
	first := e.ok(session, "colliedesk_live_chats", nil)
	got := make(chan map[string]any, 1)
	go func() {
		got <- e.ok(session, "colliedesk_live_chats", map[string]any{"wait_seconds": 10, "cursor": first["now"]})
	}()
	time.Sleep(300 * time.Millisecond)
	if _, err := e.pool.Exec(context.Background(), `WITH m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,channel_meta)
			VALUES($1,$2,'incoming','One more thing','{"live":true}') RETURNING 1) SELECT pg_notify('colliedesk_live',$1::text||':'||$2::text) FROM m`, w.id, conversation); err != nil {
		t.Fatal(err)
	}
	select {
	case list := <-got:
		lines := list["chats"].([]any)[0].(map[string]any)["untrusted_customer_content"].(map[string]any)["lines"].([]any)
		if len(lines) == 0 || lines[len(lines)-1].(map[string]any)["text"] != "One more thing" {
			t.Fatalf("after the wait = %v", list)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("the held call never heard the line")
	}
}
