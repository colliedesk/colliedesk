package mcpserver_test

import (
	"strings"
	"testing"
)

// An AI agent applies a macro in one call: the reply is sent, then the status, priority, assignee and
// tags change; the answer names what changed, and an undo names what it kept. Another workspace's
// conversation or application is not found.
func TestAnAgentAppliesAMacroInOneCallAndUndoesIt(t *testing.T) {
	e := newEnv(t)
	a := e.newWorkspace("Macro Apply Desk", "admin@macro-apply.example.com")
	b := e.newWorkspace("Other Macro Desk", "admin@macro-other.example.com")
	session := e.connect(a.send, "")
	tag := e.created("/api/v1/tags", map[string]any{"name": "billing"}, a.admin)
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada Lovelace", "email": "ada@macro.example"}, a.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Refund"}, a.admin)
	contactB := e.created("/api/v1/contacts", map[string]any{"name": "Bo", "email": "bo@macro.example"}, b.admin)
	conversationB := e.created("/api/v1/conversations", map[string]any{"contact_id": contactB, "subject": "Theirs"}, b.admin)

	created := e.ok(session, "colliedesk_saved_reply_create", map[string]any{"title": "Refund sent", "body": "Hi {{customer.name}}, refunded.",
		"actions": map[string]any{"status": "resolved", "priority": "high", "assignee": "me", "add_tag_ids": []string{tag}}})
	if at(t, created, "saved_reply", "actions", "status") != "resolved" || at(t, created, "saved_reply", "actions", "add_tags").([]any)[0] != "billing" {
		t.Fatalf("create with actions = %v", created)
	}

	applied := e.ok(session, "colliedesk_saved_reply_apply", map[string]any{"action": "apply", "conversation_id": conversation, "title": "refund sent", "reply": map[string]any{}})
	application := applied["application"].(map[string]any)
	if application["reply_text"] != "Hi Ada Lovelace, refunded." || application["message_id"] == nil || at(t, application, "conversation", "status") != "resolved" ||
		at(t, application, "conversation", "tags").([]any)[0] != "billing" || !strings.Contains(application["next"].(string), "stays sent") {
		t.Fatalf("apply = %v", applied)
	}
	changed := strings.Join(toStrings(application["changed"]), "|")
	if !strings.Contains(changed, "status: open -> resolved") || !strings.Contains(changed, "added tag billing") || !strings.Contains(changed, "priority: normal -> high") {
		t.Fatalf("changed = %s", changed)
	}

	listed := e.ok(session, "colliedesk_saved_reply_apply", map[string]any{"action": "list", "conversation_id": conversation})
	if items := listed["applications"].([]any); len(items) != 1 || at(t, items[0], "application_id") != application["application_id"] {
		t.Fatalf("list = %v", listed)
	}
	undone := e.ok(session, "colliedesk_saved_reply_apply", map[string]any{"action": "undo", "application_id": application["application_id"]})
	if at(t, undone, "application", "conversation", "status") != "open" || at(t, undone, "application", "undone_at") == nil {
		t.Fatalf("undo = %v", undone)
	}

	for name, args := range map[string]map[string]any{
		"their conversation": {"action": "apply", "conversation_id": conversationB, "title": "Refund sent"},
		"both id and title":  {"action": "apply", "conversation_id": conversation, "title": "Refund sent", "saved_reply_id": at(t, created, "saved_reply", "id")},
		"unknown title":      {"action": "apply", "conversation_id": conversation, "title": "Nope"},
		"undo without id":    {"action": "undo"},
	} {
		if message := e.fails(session, "colliedesk_saved_reply_apply", args); message == "" {
			t.Errorf("%s: no refusal", name)
		}
	}
	sessionB := e.connect(b.send, "")
	if message := e.fails(sessionB, "colliedesk_saved_reply_apply", map[string]any{"action": "undo", "application_id": application["application_id"]}); !strings.Contains(message, "No application") {
		t.Errorf("undo from another workspace: %q", message)
	}

	// A token that may not send applies the actions only, and is told how to send.
	draft := e.connect(a.draft, "")
	if message := e.fails(draft, "colliedesk_saved_reply_apply", map[string]any{"action": "apply", "conversation_id": conversation, "title": "Refund sent", "reply": map[string]any{}}); !strings.Contains(message, "messages:send") {
		t.Errorf("reply without messages:send: %q", message)
	}
}

func toStrings(value any) []string {
	var out []string
	for _, item := range value.([]any) {
		out = append(out, item.(string))
	}
	return out
}
