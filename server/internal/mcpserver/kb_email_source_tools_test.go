package mcpserver_test

import (
	"context"
	"net/http"
	"testing"
)

// An article made from mail forwarded to the knowledge base address names the original sender and
// date in colliedesk_kb_article_get, as text the mail wrote; a token without conversations:read gets
// the date alone, and another workspace's token does not reach the article.
func TestKBArticleGetNamesTheForwardedMailItCameFrom(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Forward Desk", "admin@forward-desk.example.com")
	other := e.newWorkspace("Other Desk", "admin@other-desk.example.com")
	collection := e.created("/api/v1/kb/collections", map[string]any{"name": "Kettles"}, w.admin)
	article := e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Reset the kettle", "body_md": "Hold Reset."}, w.admin)
	// Only mail to the knowledge base address writes the source; the mail path is tested in httpapi.
	if _, err := e.pool.Exec(context.Background(), `UPDATE kb_articles SET source_meta='{"email":{"from_name":"Bob Customer","from_address":"bob@customer.example","date":"Mon, Dec 8, 2026 at 10:00 AM"}}'
		WHERE workspace_id=$1 AND id=$2`, w.id, article); err != nil {
		t.Fatal(err)
	}

	read := e.connect(w.read, "")
	got := e.ok(read, "colliedesk_kb_article_get", map[string]any{"article_id": article})
	e.requireMatchesOutputSchema(read, "colliedesk_kb_article_get", got)
	if at(t, got, "email_source", "untrusted_customer_content", "from_name") != "Bob Customer" ||
		at(t, got, "email_source", "untrusted_customer_content", "from_address") != "bob@customer.example" ||
		at(t, got, "email_source", "untrusted_customer_content", "date") != "Mon, Dec 8, 2026 at 10:00 AM" {
		t.Fatalf("email_source = %v, want Bob Customer's mail of Dec 8", got["email_source"])
	}

	writer := e.connect(e.token(w.admin, "KB writer", "", []string{"kb_articles:read", "kb_articles:create"}), "")
	hidden := e.ok(writer, "colliedesk_kb_article_get", map[string]any{"article_id": article})
	e.requireMatchesOutputSchema(writer, "colliedesk_kb_article_get", hidden)
	if at(t, hidden, "email_source", "untrusted_customer_content", "from_name") != "" ||
		at(t, hidden, "email_source", "untrusted_customer_content", "from_address") != "" ||
		at(t, hidden, "email_source", "untrusted_customer_content", "date") != "Mon, Dec 8, 2026 at 10:00 AM" {
		t.Fatalf("without conversations:read email_source = %v, want the date alone", hidden["email_source"])
	}

	plain := e.created("/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Descale", "body_md": "Use vinegar."}, w.admin)
	if got := e.ok(read, "colliedesk_kb_article_get", map[string]any{"article_id": plain}); got["email_source"] != nil {
		t.Fatalf("an article written here has email_source %v", got["email_source"])
	}
	if status, _ := e.rest(http.MethodGet, "/api/v1/kb/articles/"+article, nil, other.admin); status != http.StatusNotFound {
		t.Fatalf("another workspace reads the article: %d, want 404", status)
	}
	e.fails(e.connect(other.read, ""), "colliedesk_kb_article_get", map[string]any{"article_id": article})
}
