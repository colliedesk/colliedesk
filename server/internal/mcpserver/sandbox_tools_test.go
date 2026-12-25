package mcpserver_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

// An agent makes the workspace's sandbox, hands the person its link, works there and resets or deletes it.
func TestSandboxTools(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Tool Desk", "admin@tool.example.com")
	admin := e.connect(e.token(w.admin, "admin agent", "", []string{"team:create_tokens", "workspace:update"}), "")

	opened := e.ok(admin, "colliedesk_sandbox_open", nil)
	sandbox := opened["sandbox"].(map[string]any)
	if sandbox["name"] != "Tool Desk sandbox" || sandbox["conversations"].(float64) == 0 || opened["created"] != true {
		t.Fatalf("opened = %v", opened)
	}
	link, _ := opened["link"].(string)
	if !strings.Contains(link, "/sign-in#handoff=") || !strings.Contains(opened["next"].(string), "AI & agents") ||
		!strings.Contains(opened["next"].(string), "colliedesk-sandbox") || !strings.Contains(opened["next"].(string), "not the browser sign-in") {
		t.Errorf("link = %q next = %q", link, opened["next"])
	}
	if again := e.ok(admin, "colliedesk_sandbox_open", nil); again["created"] != false {
		t.Errorf("again = %v", again)
	}

	reset := e.ok(admin, "colliedesk_sandbox_reset", nil)
	if reset["deleted"] != false || reset["sandbox"] == nil {
		t.Errorf("reset = %v", reset)
	}
	deleted := e.ok(admin, "colliedesk_sandbox_reset", map[string]any{"delete": true})
	if deleted["deleted"] != true {
		t.Errorf("deleted = %v", deleted)
	}
	if message := e.fails(admin, "colliedesk_sandbox_reset", nil); !strings.Contains(message, "colliedesk_sandbox_open") {
		t.Errorf("reset with none = %q", message)
	}

	// Without the right to change the workspace an agent opens a sandbox that is there and makes none.
	reader := e.connect(e.token(w.admin, "narrow agent", "", []string{"team:create_tokens"}), "")
	if message := e.fails(reader, "colliedesk_sandbox_open", nil); !strings.Contains(message, "workspace:update") {
		t.Errorf("make without the right = %q", message)
	}
	e.ok(admin, "colliedesk_sandbox_open", nil)
	if found := e.ok(reader, "colliedesk_sandbox_open", nil); found["created"] != false || found["link"] == nil {
		t.Errorf("open an existing one = %v", found)
	}
}

// Inside a sandbox an agent is told so, and that what it sends reaches nobody.
func TestASandboxTellsTheAgentItIsOne(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Told Desk", "admin@told.example.com")
	_, token := e.sandboxOf(w.admin)
	session := e.connectTraced(mcpserver.Path, token, "trace-sandbox-002")

	who := e.ok(session, "colliedesk_whoami", nil)
	if who["sandbox"] != true || !strings.Contains(who["sandbox_meaning"].(string), "reach nobody") {
		t.Errorf("whoami = sandbox %v %v", who["sandbox"], who["sandbox_meaning"])
	}
	found := e.ok(session, "colliedesk_inbox_search", map[string]any{"status": "open"})
	first := found["conversations"].([]any)[0].(map[string]any)
	read := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": first["id"]})
	sent := e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": first["id"], "body": "We are on it.",
		"seen_reply_number": read["latest_reply_number"]})
	message := sent["message"].(map[string]any)
	if message["delivery"] != "sent" || message["simulated"] != true {
		t.Errorf("reply = %v", message)
	}
	started := e.ok(session, "colliedesk_conversation_start", map[string]any{"new_contact": map[string]any{"name": "New", "email": "new@customer.example.com"}, "subject": "Hello", "body": "Hi."})
	if first := started["message"].(map[string]any); first["simulated"] != true {
		t.Errorf("started = %v", first)
	}
	again := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": first["id"]})
	simulated := false
	for _, item := range again["messages"].([]any) {
		if item.(map[string]any)["simulated"] == true {
			simulated = true
		}
	}
	if !simulated {
		t.Errorf("conversation_get says nothing was simulated: %v", again["messages"])
	}

	// A workspace that is no sandbox says nothing of the sort.
	plain := e.connectTraced(mcpserver.Path, e.token(w.admin, "plain", "", sendPermissions), "trace-sandbox-003")
	if who := e.ok(plain, "colliedesk_whoami", nil); who["sandbox"] != false {
		t.Errorf("whoami outside = %v", who["sandbox"])
	}
	status, _ := e.rest(http.MethodGet, "/api/v1/sandbox", nil, w.admin)
	if status != http.StatusOK {
		t.Errorf("status = %d", status)
	}
}
