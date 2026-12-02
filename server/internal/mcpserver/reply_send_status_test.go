package mcpserver_test

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// statusOf is the conversation's status as the REST API gives it to the workspace's admin.
func statusOf(t *testing.T, e *env, w workspace, conversationID string) string {
	t.Helper()
	return restConversation(t, e, w, conversationID)["status"].(string)
}

// Send and resolve is one call for an agent, as it is one press for a person (#269): the reply goes,
// then the status is set.
func TestReplySendSetsTheStatusOnceTheReplyIsSent(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	session := e.connect(f.w.send, "")

	out := e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "Refund on its way.", "seen_reply_number": 0, "status": "resolved"})
	if out["status"] != "resolved" || out["status_not_set"] != nil {
		t.Errorf("result = %v, want status resolved and no status_not_set", out)
	}
	if got := statusOf(t, e, f.w, f.c2); got != "resolved" {
		t.Errorf("status = %q, want resolved", got)
	}
	if kinds := messageKinds(t, e, f.w, f.c2); !slices.Equal(kinds, []string{"outgoing"}) {
		t.Errorf("timeline = %v, want one reply", kinds)
	}

	out = e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": f.c3, "body": "Can you send a screenshot?", "seen_reply_number": 0, "status": "pending"})
	if out["status"] != "pending" || statusOf(t, e, f.w, f.c3) != "pending" {
		t.Errorf("pending: result %v, stored %q", out, statusOf(t, e, f.w, f.c3))
	}

	// Without status the conversation keeps the one it had, and the result says nothing about it.
	before := statusOf(t, e, f.w, f.c1)
	out = e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": f.c1, "body": "Still looking.", "seen_reply_number": 0})
	if _, has := out["status"]; has || statusOf(t, e, f.w, f.c1) != before {
		t.Errorf("without status: result %v, stored %q, want %q kept", out, statusOf(t, e, f.w, f.c1), before)
	}

	// A status the tool does not set is refused by the schema before anything is sent.
	message := e.fails(session, "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "x", "seen_reply_number": 1, "status": "closed"})
	if !strings.Contains(message, "status") {
		t.Errorf("status closed: %q, want the schema refusal to name status", message)
	}
	if kinds := messageKinds(t, e, f.w, f.c2); len(kinds) != 1 {
		t.Errorf("a refused status sent a reply: %v", kinds)
	}
}

// A token that may send but not change a conversation is refused before the reply goes: a reply sent
// without the status asked for is a partial success, and a partial success is a failure.
func TestReplySendWithAStatusIsRefusedBeforeSendingWithoutConversationsUpdate(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	noUpdate := slices.DeleteFunc(slices.Clone(sendPermissions), func(permission string) bool { return permission == "conversations:update" })
	session := e.connect(e.token(f.w.admin, "send only", "", noUpdate), "")

	message := e.fails(session, "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "Refund on its way.", "seen_reply_number": 0, "status": "resolved"})
	for _, want := range []string{"conversations:update", "Nothing was sent", "without status"} {
		if !strings.Contains(message, want) {
			t.Errorf("refusal %q lacks %q", message, want)
		}
	}
	if kinds := messageKinds(t, e, f.w, f.c2); len(kinds) != 0 {
		t.Fatalf("a refused call sent a reply: %v", kinds)
	}
	if got := statusOf(t, e, f.w, f.c2); got != "open" {
		t.Errorf("status = %q, want open", got)
	}
	// The same token still replies without a status.
	e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "Refund on its way.", "seen_reply_number": 0})
	if kinds := messageKinds(t, e, f.w, f.c2); len(kinds) != 1 || statusOf(t, e, f.w, f.c2) != "open" {
		t.Errorf("reply without status: timeline %v, status %q", kinds, statusOf(t, e, f.w, f.c2))
	}
}

// A reply refused because someone answered first changes no status either.
func TestReplySendRefusedForAConflictKeepsTheStatus(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	if status, body := e.rest(http.MethodPost, "/api/v1/conversations/"+f.c2+"/messages", map[string]any{"kind": "outgoing", "body": "Ada already refunded you."}, f.w.admin); status != http.StatusCreated {
		t.Fatalf("person's reply status=%d body=%v", status, body)
	}
	message := e.fails(e.connect(f.w.send, ""), "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "Refund on its way.", "seen_reply_number": 0, "status": "resolved"})
	if !strings.Contains(message, "Nothing was sent") {
		t.Errorf("conflict = %q", message)
	}
	if got := statusOf(t, e, f.w, f.c2); got != "open" {
		t.Errorf("status after a refused reply = %q, want open", got)
	}
	if kinds := messageKinds(t, e, f.w, f.c2); len(kinds) != 1 {
		t.Errorf("timeline = %v, want only the person's reply", kinds)
	}
}

// A conversation already resolved takes a follow-up and stays resolved.
func TestReplySendOnAResolvedConversationLeavesItResolved(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	if status, body := e.rest(http.MethodPatch, "/api/v1/conversations/"+f.c2, map[string]any{"status": "resolved"}, f.w.admin); status != http.StatusOK {
		t.Fatalf("resolve status=%d body=%v", status, body)
	}
	out := e.ok(e.connect(f.w.send, ""), "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "One more thing.", "seen_reply_number": 0, "status": "resolved"})
	if out["status"] != "resolved" || out["status_not_set"] != nil || statusOf(t, e, f.w, f.c2) != "resolved" {
		t.Errorf("result %v, stored %q, want resolved", out, statusOf(t, e, f.w, f.c2))
	}
	if kinds := messageKinds(t, e, f.w, f.c2); !slices.Equal(kinds, []string{"outgoing"}) {
		t.Errorf("timeline = %v, want one reply", kinds)
	}
}

// When the status cannot be set after the reply went, the call does not fail (a model retries a
// failure, and the customer would get the reply twice): it returns the sent reply and says how to set
// the status.
func TestReplySendSaysTheReplyWentWhenTheStatusFailsAfterIt(t *testing.T) {
	var target atomic.Value
	target.Store("")
	e := newEnvBuilt(t, nil, func(real http.Handler) http.Handler {
		return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
			if id := target.Load().(string); id != "" && request.Method == http.MethodPatch && request.URL.Path == "/api/v1/conversations/"+id {
				http.Error(response, `{"error":{"code":"internal","message":"database unavailable"}}`, http.StatusInternalServerError)
				return
			}
			real.ServeHTTP(response, request)
		})
	})
	f := seedInbox(t, e)
	target.Store(f.c2)

	out := e.ok(e.connect(f.w.send, ""), "colliedesk_reply_send", map[string]any{"conversation_id": f.c2, "body": "Refund on its way.", "seen_reply_number": 0, "status": "resolved"})
	if at(t, out, "message", "kind") != "outgoing" {
		t.Errorf("result = %v, want the sent reply", out)
	}
	if _, has := out["status"]; has {
		t.Errorf("result claims status %v though it was not set", out["status"])
	}
	problem, _ := out["status_not_set"].(string)
	for _, want := range []string{"was sent", "colliedesk_conversation_update", "resolved", "do not send"} {
		if !strings.Contains(problem, want) {
			t.Errorf("status_not_set %q lacks %q", problem, want)
		}
	}
	if kinds := messageKinds(t, e, f.w, f.c2); !slices.Equal(kinds, []string{"outgoing"}) {
		t.Errorf("timeline = %v, want one reply", kinds)
	}
	if got := statusOf(t, e, f.w, f.c2); got != "open" {
		t.Errorf("status = %q, want open (the change failed)", got)
	}
}

// Another workspace's conversation is not found: no reply there, no status changed there.
func TestReplySendWithAStatusCannotReachAnotherWorkspace(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	message := e.fails(e.connect(f.w.send, ""), "colliedesk_reply_send", map[string]any{"conversation_id": f.otherConvID, "body": "hi", "seen_reply_number": 0, "status": "resolved"})
	if !strings.Contains(message, "No conversation") {
		t.Errorf("another workspace's conversation: %q", message)
	}
	if kinds := messageKinds(t, e, f.other, f.otherConvID); len(kinds) != 0 {
		t.Errorf("the other workspace got messages: %v", kinds)
	}
	if got := statusOf(t, e, f.other, f.otherConvID); got != "open" {
		t.Errorf("the other workspace's conversation is %q, want open", got)
	}
}
