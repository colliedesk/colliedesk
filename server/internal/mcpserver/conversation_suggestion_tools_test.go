package mcpserver_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// suggestedTicket is a customer's ticket the rule "Sales → Ana" assigned to Ana, with a suggestion that
// says what the customer needs and names Sam.
func (e *env) suggestedTicket(w workspace) (conversation, suggestion, ana, sam string) {
	e.t.Helper()
	one := func(into *string, sql string, args ...any) {
		e.t.Helper()
		if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(into); err != nil {
			e.t.Fatal(err)
		}
	}
	one(&ana, `INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,'ana@needs.example.com','Ana Sales','agent') RETURNING id::text`, w.id)
	one(&sam, `INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,'sam@needs.example.com','Sam Rivera','agent') RETURNING id::text`, w.id)
	one(&conversation, `WITH ct AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Kim','kim@customer.example') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject,channel,assignee_id) SELECT $1,id,'Invoice screen','email',$2 FROM ct RETURNING id::text`, w.id, ana)
	var run string
	one(&run, `INSERT INTO conversation_rule_runs(workspace_id,conversation_id,rule_name,outcome,applied)
		VALUES($1,$2,'Sales → Ana','applied',jsonb_build_array(jsonb_build_object('action','assign','agent',jsonb_build_object('id',$3::text,'name','Ana Sales')))) RETURNING id::text`, w.id, conversation, ana)
	e.incoming(w, conversation, "The invoice screen shows no photos. Please also split the shipping fee.")
	one(&suggestion, `INSERT INTO ai_triage_suggestions(workspace_id,conversation_id,status,automatic,needs,assignee_agent_id,reason,ready_at)
		VALUES($1,$2,'ready',true,'["The invoice screen shows no photos","Split the shipping fee"]',$3,'Both are changes to the product; Sam answered this customer lately.',now()) RETURNING id::text`,
		w.id, conversation, sam)
	return conversation, suggestion, ana, sam
}

// One read answers what the customer needs, who should take it and what to do next; the next step
// follows the conversation as it changes.
func TestReadingAConversationSaysWhatTheCustomerNeedsAndTheNextStep(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Needs Desk", "admin@needs.example.com")
	conversation, suggestion, _, sam := e.suggestedTicket(w)
	session := e.connect(w.draft, "")
	read := func() map[string]any {
		return e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	}

	got := read()
	needs, _ := at(t, got, "suggestion", "untrusted_customer_content", "needs").([]any)
	if len(needs) != 2 || needs[0] != "The invoice screen shows no photos" || needs[1] != "Split the shipping fee" {
		t.Fatalf("needs = %v", needs)
	}
	if at(t, got, "suggestion", "id") != suggestion || at(t, got, "suggestion", "assigned_by_rule") != "Sales → Ana" ||
		at(t, got, "suggestion", "assignee", "id") != sam || at(t, got, "suggestion", "assignee", "name") != "Sam Rivera" {
		t.Fatalf("suggestion = %v", got["suggestion"])
	}
	step, _ := at(t, got, "suggestion", "next_step").(string)
	for _, want := range []string{"Sam Rivera", "Ana Sales", "Sales → Ana", "colliedesk_ai_triage_decide", "Ask"} {
		if !strings.Contains(step, want) {
			t.Errorf("next step to assign lacks %q: %s", want, step)
		}
	}

	reader := e.ok(e.connect(w.read, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	if step, _ := at(t, reader, "suggestion", "next_step").(string); !strings.Contains(step, "Sam Rivera") || strings.Contains(step, "colliedesk_") {
		t.Errorf("next step of a token that cannot assign names a tool it may not use: %s", step)
	}

	e.ok(session, "colliedesk_ai_triage_decide", map[string]any{"action": "accept", "conversation_id": conversation, "suggestion_id": suggestion, "assignee_agent_id": sam})
	got = read()
	open, _ := got["suggestion"].(map[string]any)
	step, _ = open["next_step"].(string)
	if open["assignee"] != nil || open["assigned_by_rule"] != nil || !strings.Contains(step, "colliedesk_reply_draft") || strings.Contains(step, "colliedesk_reply_send") || strings.Contains(step, "chat") {
		t.Fatalf("after accepting, for a token that cannot send = %v", open)
	}
	sender := e.ok(e.connect(w.send, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	if step, _ := at(t, sender, "suggestion", "next_step").(string); !strings.Contains(step, "colliedesk_reply_send only after they say yes") {
		t.Fatalf("after accepting, for a token that may send = %s", step)
	}

	// The customer writes again: the needs may be out of date, and the result says so.
	if open["newer_customer_messages"] != nil {
		t.Fatalf("newer messages before any came = %v", open)
	}
	e.incoming(w, conversation, "One more thing: export to Excel.")
	if newer := at(t, read(), "suggestion", "newer_customer_messages"); newer != float64(1) {
		t.Fatalf("newer customer messages = %v", newer)
	}

	e.ok(e.connect(w.send, ""), "colliedesk_reply_send", map[string]any{"conversation_id": conversation, "body": "Both are done.", "seen_reply_number": 0})
	step, _ = at(t, read(), "suggestion", "next_step").(string)
	if strings.Contains(step, "colliedesk_reply_send") || !strings.Contains(step, "wait") {
		t.Fatalf("next step after the team replied = %s", step)
	}
	e.ok(session, "colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "status": "resolved"})
	if solved, _ := read()["suggestion"].(map[string]any); solved["next_step"] != nil || solved["untrusted_customer_content"] == nil {
		t.Fatalf("a resolved conversation = %v", solved)
	}
}

// A chat's team may have answered in the chat itself, so the next step sends the reader there first.
func TestTheNextStepOfAChatTicketReadsTheChatFirst(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Chat Needs", "admin@needs.example.org")
	conversation, _, _, sam := e.suggestedTicket(w)
	if _, err := e.pool.Exec(context.Background(), `UPDATE conversations SET channel='zalo',assignee_id=$2,assigned_by_agent_id=$2 WHERE id=$1`, conversation, sam); err != nil {
		t.Fatal(err)
	}
	got := e.ok(e.connect(w.read, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	if step, _ := at(t, got, "suggestion", "next_step").(string); !strings.Contains(step, "colliedesk_conversation_chat_get") {
		t.Fatalf("next step = %s", step)
	}
}

// Without a suggestion, or a token that may read AI suggestions, the conversation reads as before; another
// workspace reads nothing.
func TestAConversationWithoutASuggestionToShowReadsAsBefore(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Needs Desk", "admin@needs.example.com")
	other := e.newWorkspace("Other Desk", "admin@other-needs.example.com")
	conversation, _, _, _ := e.suggestedTicket(w)
	var without []string
	for _, permission := range readPermissions {
		if permission != "ai_assist:read" {
			without = append(without, permission)
		}
	}
	limited := e.token(w.admin, "no ai", "", without)
	if got := e.ok(e.connect(limited, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": conversation}); got["suggestion"] != nil || got["conversation"] == nil {
		t.Fatalf("without ai_assist:read = %v", got)
	}
	if message := e.fails(e.connect(other.read, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": conversation}); strings.Contains(message, "invoice") {
		t.Fatalf("another workspace read it: %s", message)
	}
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM ai_triage_suggestions WHERE conversation_id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	if got := e.ok(e.connect(w.read, ""), "colliedesk_conversation_get", map[string]any{"conversation_id": conversation}); got["suggestion"] != nil {
		t.Fatalf("no suggestion = %v", got["suggestion"])
	}
}

// A client that names no toolset sees the default tools only, so every tool the next step names is one.
func TestTheNextStepNamesOnlyToolsAClientSeesByDefault(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Default Tools", "admin@needs.example.net")
	conversation, _, _, sam := e.suggestedTicket(w)
	session := e.connectTo(w.send, "")
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range listed.Tools {
		seen[tool.Name] = true
	}
	name := regexp.MustCompile(`colliedesk_[a-z_]+`)
	check := func(label string) {
		step, _ := at(t, e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": conversation}), "suggestion", "next_step").(string)
		named := name.FindAllString(step, -1)
		if len(named) == 0 {
			t.Errorf("%s: the next step names no tool: %s", label, step)
		}
		for _, tool := range named {
			if !seen[tool] {
				t.Errorf("%s: the next step names %s, which the client does not see", label, tool)
			}
		}
	}
	change := func(sql string, args ...any) {
		if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	check("a teammate to decide on")
	change(`UPDATE conversations SET channel='zalo',assignee_id=$2,assigned_by_agent_id=$2 WHERE id=$1`, conversation, sam)
	check("a chat to answer")
	change(`UPDATE conversations SET assignee_id=NULL WHERE id=$1`, conversation)
	change(`UPDATE ai_triage_suggestions SET assignee_agent_id=NULL WHERE conversation_id=$1`, conversation)
	check("nobody has it")
}

// Once a person gave the ticket to someone, the next step does not ask again who takes it: it goes on to
// the answer, then waits.
func TestTheNextStepDoesNotReopenAnAssignmentAPersonMade(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Decided Desk", "admin@decided.example.com")
	conversation, _, _, _ := e.suggestedTicket(w)
	var lee string
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,'lee@needs.example.com','Lee Park','agent') RETURNING id::text`, w.id).Scan(&lee); err != nil {
		t.Fatal(err)
	}
	session := e.connect(w.send, "")
	e.ok(session, "colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "assignee": lee})
	read := func() map[string]any {
		got, _ := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": conversation})["suggestion"].(map[string]any)
		return got
	}
	got := read()
	step, _ := got["next_step"].(string)
	if got["assignee"] != nil || got["reason"] != nil || strings.Contains(step, "Sam") || !strings.Contains(step, "Lee Park has this conversation") || !strings.Contains(step, "colliedesk_reply_send") {
		t.Fatalf("after a person assigned Lee = %v", got)
	}
	e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": conversation, "body": "Done.", "seen_reply_number": 0})
	if step, _ = read()["next_step"].(string); !strings.Contains(step, "wait for the customer") {
		t.Fatalf("after the reply = %s", step)
	}
}
