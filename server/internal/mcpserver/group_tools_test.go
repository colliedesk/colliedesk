package mcpserver_test

import (
	"context"
	"strings"
	"testing"
)

// An agent makes a group with its people in one call, puts work in it and finds it, by names alone.
func TestAnAgentWorksGroupsByName(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Group Tools", "admin@group-tools.example.com")
	teammate := func(name, email string) string {
		var id string
		if err := e.pool.QueryRow(context.Background(), `INSERT INTO agents(workspace_id,email,display_name,role) VALUES($1,$2,$3,'agent') RETURNING id::text`,
			w.id, email, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	lan := teammate("Lan Pham", "lan@group-tools.example.com")
	teammate("Bo Tran", "bo@group-tools.example.com")
	teammate("Sam Lee", "sam.one@group-tools.example.com")
	teammate("Sam Lee", "sam.two@group-tools.example.com")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@customer.example.com"}, w.admin)
	invoice := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Invoice"}, w.admin)
	crash := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Crash"}, w.admin)

	other := e.newWorkspace("Group Tools Other", "admin@group-tools-other.example.com")
	e.created("/api/v1/groups", map[string]any{"name": "Theirs"}, other.admin)

	agent := e.connect(w.adminTier, "")
	ask := func(tool string, arguments map[string]any) string {
		t.Helper()
		out := e.ok(agent, tool, arguments)
		e.requireMatchesOutputSchema(agent, tool, out)
		return asJSON(t, out)
	}
	refused := func(tool string, arguments map[string]any, words ...string) {
		t.Helper()
		failure := e.fails(agent, tool, arguments)
		for _, word := range words {
			if !strings.Contains(failure, word) {
				t.Fatalf("%s %v = %q, want it to say %q", tool, arguments, failure, word)
			}
		}
	}
	has := func(got string, words ...string) {
		t.Helper()
		for _, word := range words {
			if !strings.Contains(got, word) {
				t.Fatalf("got %s, want %s", got, word)
			}
		}
	}

	refused("colliedesk_group_save", map[string]any{"action": "create", "name": "Billing", "members": []string{"Sam Lee"}},
		"More than one team member", "sam.one@group-tools.example.com", "sam.two@group-tools.example.com")
	has(ask("colliedesk_group_save", map[string]any{"action": "create", "name": "Billing", "description": "Invoices", "members": []string{"Lan Pham", "bo@group-tools.example.com"}}),
		`"name":"Billing"`, `"member_count":2`, `"Lan Pham"`, `"Bo Tran"`)
	ask("colliedesk_group_save", map[string]any{"action": "create", "name": "Technical", "members": []string{"me"}})
	listed := ask("colliedesk_groups_list", map[string]any{})
	has(listed, `"Billing"`, `"Technical"`, `"mine":true`)
	if strings.Contains(listed, "Theirs") {
		t.Fatalf("list = %s", listed)
	}

	has(ask("colliedesk_conversation_update", map[string]any{"conversation_id": invoice, "group": "billing", "assignee": "lan@group-tools.example.com"}),
		`"group":{"archived":false,`, `"name":"Billing"`, `"Lan Pham"`)
	has(ask("colliedesk_conversation_get", map[string]any{"conversation_id": invoice}), `"name":"Billing"`)
	// Lan is not in Technical: the move takes the conversation off them, and the answer says so.
	has(ask("colliedesk_conversation_update", map[string]any{"conversation_id": invoice, "group": "Technical"}),
		`"assignee":null`, "Lan Pham is not in it, so it is unassigned")
	ask("colliedesk_conversation_update", map[string]any{"conversation_id": crash, "assignee": lan})
	has(ask("colliedesk_conversations_bulk_update", map[string]any{"conversation_ids": []string{invoice, crash}, "group": "Technical"}),
		`"updated":2`, `"unassigned":1`)
	refused("colliedesk_conversation_update", map[string]any{"conversation_id": crash, "group": "Theirs"}, "No group is named", "Billing", "Technical")
	refused("colliedesk_inbox_search", map[string]any{"group": "Theirs"}, "No group is named")

	has(ask("colliedesk_inbox_search", map[string]any{"group": "Technical", "assignee": "unassigned"}), `"count":2`, `"name":"Technical"`)
	has(ask("colliedesk_inbox_search", map[string]any{"group": "mine"}), `"count":2`)
	ask("colliedesk_conversation_update", map[string]any{"conversation_id": crash, "group": "none"})
	has(ask("colliedesk_inbox_search", map[string]any{"group": []string{"none", "Billing"}}), `"count":1`, "Crash")

	rule := ask("colliedesk_rule_save", map[string]any{"name": "Invoices", "conditions": []map[string]any{{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"group": "Billing"}})
	has(rule, `"group":{`, `"name":"Billing"`)

	// The whole list, then one in and one out; rename in the same tool.
	has(ask("colliedesk_group_save", map[string]any{"action": "edit", "group": "Billing", "members": []string{"Lan Pham", "sam.one@group-tools.example.com"}}),
		`"member_count":2`, `"sam.one@group-tools.example.com"`)
	has(ask("colliedesk_group_save", map[string]any{"action": "edit", "group": "Billing", "name": "Money", "add_members": []string{"Bo Tran"}, "remove_members": []string{"Sam Lee"}}),
		`"name":"Money"`, `"member_count":2`, `"Bo Tran"`)

	refused("colliedesk_group_save", map[string]any{"action": "delete", "group": "Money"}, "Archive it instead", "colliedesk_group_save (action archive)")
	has(ask("colliedesk_group_save", map[string]any{"action": "archive", "group": "Money"}), `"archived":true`)
	// An archived group takes nothing new, and the refusal says how to bring it back.
	for tool, arguments := range map[string]map[string]any{
		"colliedesk_conversation_update":       {"conversation_id": crash, "group": "Money"},
		"colliedesk_conversations_bulk_update": {"conversation_ids": []string{crash}, "group": "Money"},
		"colliedesk_rule_save":                 {"name": "Old", "conditions": []map[string]any{{"field": "subject", "value": "old"}}, "actions": map[string]any{"group": "Money"}},
	} {
		refused(tool, arguments, `"Money" is archived`, "colliedesk_group_save (action restore)")
	}
	if got := ask("colliedesk_groups_list", map[string]any{}); strings.Contains(got, "Money") {
		t.Fatalf("list = %s", got)
	}
	has(ask("colliedesk_groups_list", map[string]any{"include_archived": true, "counts": true}), `"Money"`, `"open_conversations":`)
	has(ask("colliedesk_group_save", map[string]any{"action": "restore", "group": "Money"}), `"archived":false`)
	ask("colliedesk_group_save", map[string]any{"action": "create", "name": "Spare"})
	has(ask("colliedesk_group_save", map[string]any{"action": "delete", "group": "Spare"}), `"deleted":"Spare"`)
}

// An agent saves a view by group, and a view by group the team saved keeps the list readable.
func TestAnAgentSavesAndListsViewsByGroup(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Group Views", "admin@group-views.example.com")
	group := e.created("/api/v1/groups", map[string]any{"name": "Billing"}, w.admin)
	agent := e.connect(w.adminTier, "")
	saved := e.ok(agent, "colliedesk_saved_view_create", map[string]any{"name": "By agent", "scope": "shared", "filters": map[string]any{"group": []string{group, "none"}}})
	e.requireMatchesOutputSchema(agent, "colliedesk_saved_view_create", saved)
	e.created("/api/v1/saved-views", map[string]any{"name": "By team", "scope": "shared", "filters": map[string]any{"group": []string{"mine"}}}, w.admin)
	listed := e.ok(agent, "colliedesk_saved_views_list", map[string]any{})
	e.requireMatchesOutputSchema(agent, "colliedesk_saved_views_list", listed)
}
