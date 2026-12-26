package mcpserver_test

import (
	"context"
	"strings"
	"testing"
)

// An agent that answers a conversation finds the address its customer can open in two calls: the
// conversation names its help center, and the search answers each article's address there (#928).
func TestAnAgentLinksAnArticleOnTheConversationsHelpCenter(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Link Desk", "admin@link-desk.example.com")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Hardware"}, w.admin)
	e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Replace a cable", "status": "published", "body_md": "Unplug it."}, w.admin)
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@cust.example.com"}, w.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "cable"}, w.admin)
	exec(`UPDATE help_centers SET enabled=true WHERE workspace_id=$1`, w.id)
	exec(`INSERT INTO help_centers (workspace_id, handle, name, primary_help_center, enabled, title, locale) VALUES ($1, 'hardware', 'Hardware', false, true, 'Hardware', 'en')`, w.id)
	exec(`UPDATE kb_collection_help_centers SET help_center_id=(SELECT id FROM help_centers WHERE workspace_id=$1 AND handle='hardware') WHERE workspace_id=$1`, w.id)
	exec(`UPDATE conversations SET help_center_id=(SELECT id FROM help_centers WHERE workspace_id=$1 AND handle='hardware') WHERE id=$2`, w.id, conversation)

	j := &agentJourney{e: e, session: e.connectTo(w.read, "")}
	read := j.call("colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	if name := at(t, read, "conversation", "help_center", "name"); name != "Hardware" {
		t.Errorf("help_center.name = %v", name)
	}
	found := j.call("colliedesk_kb_articles_search", map[string]any{"query": "cable", "link_help_center_id": at(t, read, "conversation", "help_center", "id")})
	if link, _ := at(t, found, "articles", 0, "link", "url").(string); !strings.Contains(link, "/hardware/a/1-replace-a-cable") {
		t.Errorf("link.url = %q", link)
	}
	primary := j.call("colliedesk_kb_articles_search", map[string]any{"query": "cable", "link_help_center_id": "primary"})
	if reason := at(t, primary, "articles", 0, "link", "reason"); reason != "not_shown" {
		t.Errorf("link.reason on the primary = %v", reason)
	}
}
