package mcpserver_test

import (
	"context"
	"encoding/json"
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

// Wherever an answer carries the article's address, its description says that this is the primary help center's and
// how to get the one a customer can open: an agent reads the field, not only the tool.
func TestTheArticleAddressSaysWhichHelpCenterItIsOn(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Address Desk", "admin@address-desk.example.com")
	listed, err := e.connectTo(w.read, "?toolsets=kb").ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// An article's shape is spelled out in one tool of the list and named by the others.
	said := 0
	for _, tool := range listed.Tools {
		schema, err := json.Marshal(tool.OutputSchema)
		if err != nil {
			t.Fatal(err)
		}
		text := string(schema)
		if strings.Contains(text, "address of the article on the help center") {
			t.Errorf("%s: url does not say which help center it is on", tool.Name)
		}
		if at := strings.Index(text, "address of the article on the primary help center"); at >= 0 && strings.Contains(text[at:], "link_help_center_id") {
			said++
		}
		if tool.Name == "colliedesk_kb_articles_search" && !strings.Contains(tool.Description, "link_help_center_id") {
			t.Errorf("%s does not say how to get the address for a reply", tool.Name)
		}
	}
	if said == 0 {
		t.Fatal("no tool says that url is the primary help center's address and how to get the customer's")
	}
}
