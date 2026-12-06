package mcpserver_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/timerules"
)

// An AI agent manages arrival rules as a person does: adds one naming the assignee and tag by id and
// reading them back by name, changes it with the updated_at it read, sees a stale write refused with
// how to fix it, deletes it and restores it. A read token lists but does not write; another
// workspace's rule is not found.
func TestAnAgentManagesArrivalRules(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Rules Desk", "admin@rules-mcp.example.com")
	other := e.newWorkspace("Other Desk", "admin@other-rules-mcp.example.com")
	_, tag := e.rest("POST", "/api/v1/tags", map[string]any{"name": "billing"}, w.admin)
	_, me := e.rest("GET", "/api/v1/auth/me", nil, w.admin)
	admin := e.connect(w.adminTier, "")

	saved := e.ok(admin, "colliedesk_rule_save", map[string]any{"name": "Billing", "conditions": []any{map[string]any{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"assignee_id": at(t, me, "agent", "id"), "tag_ids": []any{tag["id"]}, "priority": "high"}})
	rule := at(t, saved, "rule").(map[string]any)
	id := rule["id"].(string)
	if at(t, rule, "actions", "assignee", "name") == "" || at(t, rule, "actions", "tags", 0, "name") != "billing" || at(t, rule, "position") != float64(1) {
		t.Fatalf("saved rule = %v", rule)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"name": "Half"}); !strings.Contains(message, "name, conditions and actions") {
		t.Errorf("a new rule without conditions: %q", message)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"rule_id": id, "enabled": false}); !strings.Contains(message, "updated_at") {
		t.Errorf("a change without updated_at: %q", message)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"rule_id": id, "updated_at": "2026-01-01T00:00:00Z", "enabled": false}); !strings.Contains(message, "colliedesk_rules_list") &&
		!strings.Contains(strings.ToLower(message), "changed") {
		t.Errorf("a stale change: %q", message)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"name": "Bad", "conditions": []any{map[string]any{"field": "from", "value": "nobody"}},
		"actions": map[string]any{"priority": "high"}}); strings.Count(message, "conditions.0.value") != 1 {
		t.Errorf("an invalid condition, named once: %q", message)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"name": "Nobody", "conditions": []any{map[string]any{"field": "subject", "value": "x"}},
		"actions": map[string]any{"assignee_id": "00000000-0000-4000-8000-000000000001", "tag_ids": []any{"00000000-0000-4000-8000-000000000002"}}}); !strings.Contains(message, "colliedesk_agents_list") ||
		!strings.Contains(message, "colliedesk_tags_list") {
		t.Errorf("an assignee or tag of nobody says which tool lists them: %q", message)
	}
	changed := e.ok(admin, "colliedesk_rule_save", map[string]any{"rule_id": id, "updated_at": rule["updated_at"], "enabled": false})
	if at(t, changed, "rule", "enabled") != false {
		t.Fatalf("changed = %v", changed)
	}
	// Changing one action keeps the others.
	changed = e.ok(admin, "colliedesk_rule_save", map[string]any{"rule_id": id, "updated_at": at(t, changed, "rule", "updated_at"), "actions": map[string]any{"priority": "low"}})
	if at(t, changed, "rule", "actions", "priority") != "low" || at(t, changed, "rule", "actions", "assignee", "name") == "" || at(t, changed, "rule", "actions", "tags", 0, "name") != "billing" {
		t.Fatalf("after changing the priority = %v", changed)
	}

	reader := e.connect(w.read, "")
	if rules := at(t, e.ok(reader, "colliedesk_rules_list", nil), "rules").([]any); len(rules) != 1 {
		t.Fatalf("listed %d rules", len(rules))
	}
	e.refused(reader, "colliedesk_rule_trash", map[string]any{"rule_id": id, "action": "delete"})

	deleted := e.ok(admin, "colliedesk_rule_trash", map[string]any{"rule_id": id, "action": "delete"})
	if at(t, deleted, "rule", "deleted_at") == nil {
		t.Fatalf("deleted = %v", deleted)
	}
	if trash := at(t, e.ok(admin, "colliedesk_rules_list", map[string]any{"trash": true}), "rules").([]any); len(trash) != 1 {
		t.Fatalf("trash = %v", trash)
	}
	if message := e.fails(e.connect(other.adminTier, ""), "colliedesk_rule_trash", map[string]any{"rule_id": id, "action": "restore"}); !strings.Contains(message, "No rule with that id") {
		t.Errorf("another workspace restoring: %q", message)
	}
	restored := e.ok(admin, "colliedesk_rule_trash", map[string]any{"rule_id": id, "action": "restore"})
	if at(t, restored, "rule", "deleted_at") != nil || at(t, restored, "rule", "position") != float64(1) {
		t.Fatalf("restored = %v", restored)
	}
}

// An AI agent adds a rule after a wait in one call (trigger time, wait {state, hours}), is told how to
// fix one without a wait or with Sent to, cannot turn it into an arrival rule, changes its wait, and
// reads on the conversation what the rule did once it ran.
func TestAnAgentManagesARuleAfterAWait(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Wait Rules Desk", "admin@wait-rules-mcp.example.com")
	admin := e.connect(w.adminTier, "")
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"name": "No wait", "trigger": "time", "actions": map[string]any{"priority": "high"}}); !strings.Contains(message, "wait {state, hours}") {
		t.Errorf("a time rule without a wait: %q", message)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"name": "Sent to", "trigger": "time", "wait": map[string]any{"state": "pending", "hours": 2},
		"conditions": []any{map[string]any{"field": "to", "value": "help@wait.example"}}, "actions": map[string]any{"priority": "high"}}); !strings.Contains(message, "conditions.0.field") {
		t.Errorf("a time rule with Sent to: %q", message)
	}
	saved := e.ok(admin, "colliedesk_rule_save", map[string]any{"name": "Late", "trigger": "time", "wait": map[string]any{"state": "waiting_on_team", "hours": 4},
		"actions": map[string]any{"priority": "urgent"}})
	rule := at(t, saved, "rule").(map[string]any)
	if rule["trigger"] != "time" || at(t, rule, "wait", "hours") != float64(4) || len(rule["conditions"].([]any)) != 0 {
		t.Fatalf("saved = %v", rule)
	}
	if message := e.fails(admin, "colliedesk_rule_save", map[string]any{"rule_id": rule["id"], "updated_at": rule["updated_at"], "trigger": "arrival"}); !strings.Contains(message, "keeps when it runs") {
		t.Errorf("changing the trigger: %q", message)
	}
	changed := e.ok(admin, "colliedesk_rule_save", map[string]any{"rule_id": rule["id"], "updated_at": rule["updated_at"], "wait": map[string]any{"state": "waiting_on_team", "hours": 1}})
	if at(t, changed, "rule", "wait", "hours") != float64(1) {
		t.Fatalf("changed = %v", changed)
	}
	listed := at(t, e.ok(admin, "colliedesk_rules_list", nil), "rules").([]any)
	if len(listed) != 1 || at(t, listed[0], "trigger") != "time" || at(t, listed[0], "wait", "state") != "waiting_on_team" {
		t.Fatalf("listed = %v", listed)
	}

	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@wait.example"}, w.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Late order"}, w.admin)
	e.incoming(w, conversation, "Where is it?")
	if ran, err := (timerules.Worker{Store: store.New(e.pool)}).RunOnce(context.Background(), time.Now().Add(2*time.Hour)); err != nil || ran != 1 {
		t.Fatalf("ran %d: %v", ran, err)
	}
	got := e.ok(admin, "colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	if at(t, got, "time_rules", 0, "name") != "Late" || at(t, got, "time_rules", 0, "wait", "state") != "waiting_on_team" || at(t, got, "conversation", "priority") != "urgent" {
		t.Fatalf("conversation_get = %v", got["time_rules"])
	}
}
