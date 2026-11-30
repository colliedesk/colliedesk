package mcpserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// An agent makes the help chat live in one call, as the page's switch does: the help chat is added,
// AI chat and the help center are turned on, and the answer names the help center and the AI. A token
// that may only read is refused with the permission it lacks; live false pauses the channel alone.
func TestOneToolCallMakesTheHelpChatLive(t *testing.T) {
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	e := newEnvWith(t, func(config *httpapi.Config) {
		config.AI = ai.Config{Build: func(ai.Spec) (aiprovider.Provider, error) { return fake, nil }}
		config.AI.Server = &ai.ServerProvider{Kind: aiprovider.KindAnthropic, Label: "Colliedesk AI", APIKey: "server-key",
			Models: map[string][]string{ai.SlotChat: {"claude-haiku-5-5"}}}
	})
	w := e.newWorkspace("Help Chat Tools", "admin@help-chat-tools.example.com")
	collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Orders"}, w.admin)
	e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Shipping times", "status": "published", "body_md": "Orders ship in 2 days."}, w.admin)
	if _, err := store.New(e.pool).BuildAIRetrieval(context.Background()); err != nil {
		t.Fatal(err)
	}

	reader := e.connect(w.read, "")
	before := e.ok(reader, "colliedesk_help_chat_get", nil)
	if at(t, before, "help_chat", "live") != false || at(t, before, "help_chat", "articles") != float64(1) || at(t, before, "help_chat", "help_center", "name") == "" ||
		at(t, before, "help_chat", "ai", "label") != "Colliedesk AI" || at(t, before, "help_chat", "defaults", "suggestions", 0) != "Shipping times" {
		t.Fatalf("before = %v", before)
	}
	e.refused(reader, "colliedesk_help_chat_live_set", map[string]any{"live": true})

	admin := e.connect(w.adminTier, "")
	live := e.ok(admin, "colliedesk_help_chat_live_set", map[string]any{"live": true})
	if at(t, live, "help_chat", "live") != true || at(t, live, "changed", "channel_created") != true || at(t, live, "changed", "ai_chat_turned_on") != true ||
		at(t, live, "changed", "help_center_turned_on") != true || at(t, live, "help_chat", "channels", 0, "name") != "Help chat" {
		t.Fatalf("live = %v", live)
	}
	status, setup := e.rest(http.MethodGet, "/api/v1/help-chat", nil, w.admin)
	if status != http.StatusOK || setup["live"] != true {
		t.Fatalf("after one call: %d %v", status, setup)
	}
	// Undo with the whole changed the call answered, as the description says.
	undone := e.ok(admin, "colliedesk_help_chat_live_set", map[string]any{"live": false, "restore": live["changed"]})
	if at(t, undone, "changed", "channel_turned_off") != true || at(t, undone, "changed", "ai_chat_turned_off") != true ||
		at(t, undone, "changed", "help_center_turned_off") != true {
		t.Fatalf("undone = %v", undone)
	}
	e.ok(admin, "colliedesk_help_chat_live_set", map[string]any{"live": true})
	paused := e.ok(admin, "colliedesk_help_chat_live_set", map[string]any{"live": false})
	if at(t, paused, "changed", "channel_turned_off") != true || at(t, paused, "changed", "ai_chat_turned_off") != false || at(t, paused, "help_chat", "live") != false {
		t.Fatalf("paused = %v", paused)
	}
	// Another workspace's help chat is not found, and the message says where to find one.
	other := e.newWorkspace("Help Chat Other", "admin@help-chat-other.example.com")
	otherLive := e.ok(e.connect(other.adminTier, ""), "colliedesk_help_chat_live_set", map[string]any{"live": false})
	if at(t, otherLive, "help_chat", "channel") != nil {
		t.Fatalf("other = %v", otherLive)
	}
	channel := at(t, live, "help_chat", "channel", "id").(string)
	if message := e.fails(e.connect(other.adminTier, ""), "colliedesk_help_chat_get", map[string]any{"channel_id": channel}); !strings.Contains(message, "No help chat of this workspace") {
		t.Fatalf("another workspace's channel: %q", message)
	}
}
