package mcpserver_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// kbPNG is a real 1 × 1 PNG: the upload reads its header and stores it as it is.
var kbPNG = func() []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		panic(err)
	}
	return out.Bytes()
}()

func TestSendTokenWritesTheKnowledgeBaseWithHistoryTrashAndImages(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("KB Tools Desk", "admin@kb-tools.example.com")
	session := e.connect(w.send, "")

	collection := e.ok(session, "colliedesk_kb_collection_create", map[string]any{"name": "Getting started"})
	collectionID := at(t, collection, "collection", "id").(string)
	child := e.ok(session, "colliedesk_kb_collection_create", map[string]any{"name": "Accounts", "parent_id": collectionID})
	childID := at(t, child, "collection", "id").(string)
	moved := e.ok(session, "colliedesk_kb_collection_update", map[string]any{"collection_id": childID, "updated_at": at(t, child, "collection", "updated_at"), "move_to_top": true})
	if at(t, moved, "collection", "parent_id") != nil {
		t.Fatalf("move to top = %v", moved)
	}

	upload := e.ok(session, "colliedesk_kb_image_upload", map[string]any{"data_base64": base64.StdEncoding.EncodeToString(kbPNG)})
	imageURL := at(t, upload, "image", "url").(string)
	imageID := at(t, upload, "image", "id").(string)
	shown := e.call(session, "colliedesk_kb_image_get", map[string]any{"image_id": imageID})
	if shown.IsError {
		t.Fatalf("image get failed: %s", text(shown))
	}
	var image *mcp.ImageContent
	for _, content := range shown.Content {
		if block, ok := content.(*mcp.ImageContent); ok {
			image = block
		}
	}
	if image == nil || image.MIMEType != "image/png" || !bytes.Equal(image.Data, kbPNG) {
		t.Fatalf("image content = %+v", shown.Content)
	}
	e.requireMatchesOutputSchema(session, "colliedesk_kb_image_get", structured(t, shown))

	created := e.ok(session, "colliedesk_kb_article_create", map[string]any{"collection_id": collectionID, "title": "Reset your password",
		"body": "Open **Settings**.\n\n![Screen](" + imageURL + ")", "status": "published"})
	articleID := at(t, created, "article", "id").(string)
	if at(t, created, "article", "number") != float64(1) || at(t, created, "article", "status") != "published" || at(t, created, "article", "last_change", "via_token") != "test send" {
		t.Fatalf("create = %v", created)
	}
	// The article's public address is the one to put in a reply: the help center's own, then /a/<number>-<slug>.
	center := at(t, e.ok(session, "colliedesk_help_center_get", nil), "help_center", "url").(string)
	address := center + "/a/1-reset-your-password"
	if !strings.HasPrefix(center, "https://desk.example.com/help/") || at(t, created, "article", "url") != address {
		t.Fatalf("article url = %v, help center = %q, want %q", at(t, created, "article", "url"), center, address)
	}
	seen := at(t, created, "article", "updated_at")
	updated := e.ok(session, "colliedesk_kb_article_update", map[string]any{"article_id": articleID, "updated_at": seen, "body": "Open **Settings**, then *Password*.", "status": "draft"})
	if at(t, updated, "article", "status") != "draft" || at(t, updated, "article", "team_text", "body") != "Open **Settings**, then *Password*." {
		t.Fatalf("update = %v", updated)
	}
	if message := e.fails(session, "colliedesk_kb_article_update", map[string]any{"article_id": articleID, "updated_at": seen, "title": "Overwrite"}); !strings.Contains(message, "changed by someone else") {
		t.Errorf("stale update: %q", message)
	}
	found := e.ok(session, "colliedesk_kb_articles_search", map[string]any{"query": "password"})["articles"].([]any)
	if len(found) != 1 || at(t, found[0], "team_text", "title") != "Reset your password" || at(t, found[0], "url") != address {
		t.Fatalf("search = %v", found)
	}
	restored := e.ok(session, "colliedesk_kb_article_version_restore", map[string]any{"article_id": articleID, "version": 1, "updated_at": at(t, updated, "article", "updated_at")})
	if !strings.HasPrefix(at(t, restored, "article", "team_text", "body").(string), "Open **Settings**.\n\n![Screen]") {
		t.Fatalf("restore = %v", restored)
	}
	deleted := e.ok(session, "colliedesk_kb_article_trash", map[string]any{"action": "delete", "article_id": articleID, "updated_at": at(t, restored, "article", "updated_at")})
	if !strings.Contains(deleted["next"].(string), "colliedesk_kb_article_trash") {
		t.Fatalf("delete = %v", deleted)
	}
	trash := e.ok(session, "colliedesk_kb_articles_search", map[string]any{"trash": true})["articles"].([]any)
	if len(trash) != 1 || at(t, trash[0], "purges_at") == nil {
		t.Fatalf("trash = %v", trash)
	}
	if got := e.ok(session, "colliedesk_kb_article_get", map[string]any{"article_id": articleID}); at(t, got, "article", "in_trash") != true || at(t, got, "article", "url") != address {
		t.Fatalf("get of a trashed article = %v", got)
	}
	if message := e.fails(session, "colliedesk_kb_articles_search", map[string]any{"trash": true, "query": "password"}); !strings.Contains(message, "trash true") {
		t.Errorf("trash with a search filter: %q", message)
	}
	back := e.ok(session, "colliedesk_kb_article_trash", map[string]any{"action": "restore", "article_id": articleID, "updated_at": at(t, trash[0], "updated_at")})
	if at(t, back, "in_trash") != false || at(t, back, "article_id") != articleID || at(t, back, "article", "in_trash") != false {
		t.Fatalf("restore = %v", back)
	}
	history := e.ok(session, "colliedesk_kb_article_history", map[string]any{"article_id": articleID})["versions"].([]any)
	var kinds []string
	for _, version := range history {
		kinds = append(kinds, at(t, version, "kind").(string))
	}
	if strings.Join(kinds, ",") != "undelete,delete,restore,edit,create" {
		t.Fatalf("history = %v", kinds)
	}
	whole := e.ok(session, "colliedesk_kb_article_history", map[string]any{"article_id": articleID, "version": 2})["versions"].([]any)
	if len(whole) != 1 || at(t, whole[0], "status") != "draft" {
		t.Fatalf("version 2 = %v", whole)
	}

	e.ok(session, "colliedesk_kb_collection_delete", map[string]any{"collection_id": childID, "updated_at": at(t, moved, "collection", "updated_at")})
	collections := e.ok(session, "colliedesk_kb_collections_list", map[string]any{"trash": true})["collections"].([]any)
	if len(collections) != 1 || at(t, collections[0], "id") != childID {
		t.Fatalf("collection trash = %v", collections)
	}
	e.ok(session, "colliedesk_kb_collection_undelete", map[string]any{"collection_id": childID, "updated_at": at(t, collections[0], "updated_at")})
	if listed := e.ok(session, "colliedesk_kb_collections_list", nil)["collections"].([]any); len(listed) != 2 {
		t.Fatalf("collections = %v", listed)
	}
	if center := e.ok(session, "colliedesk_help_center_get", nil); at(t, center, "help_center", "enabled") != false {
		t.Fatalf("help center = %v", center)
	}
}

func TestTokensWithoutKnowledgeBasePermissionsAreRefused(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("KB Proposal Desk", "admin@kb-proposal.example.com")
	collectionID := e.created("/api/v1/kb/collections", map[string]any{"name": "Docs"}, w.admin)
	read := e.connect(w.read, "")

	e.refused(read, "colliedesk_kb_article_create", map[string]any{"collection_id": collectionID, "title": "Proposed", "body": "Text"})
	if found := e.ok(read, "colliedesk_kb_articles_search", nil)["articles"].([]any); len(found) != 0 {
		t.Fatalf("a refused call wrote %v", found)
	}
	e.refused(read, "colliedesk_kb_image_upload", map[string]any{"data_base64": base64.StdEncoding.EncodeToString(kbPNG)})
	send := e.connect(w.send, "")
	e.refused(send, "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "Help", "locale": "en"})
	admin := e.connect(w.adminTier, "")
	if center := e.ok(admin, "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "Help", "locale": "en"}); at(t, center, "help_center", "enabled") != true {
		t.Fatalf("admin token help center = %v", center)
	}
}

func TestKnowledgeBaseToolsStayInTheirWorkspace(t *testing.T) {
	e := newEnv(t)
	alpha := e.newWorkspace("KB Alpha Tools", "admin@kb-alpha-tools.example.com")
	beta := e.newWorkspace("KB Beta Tools", "admin@kb-beta-tools.example.com")
	collectionID := e.created("/api/v1/kb/collections", map[string]any{"name": "Alpha"}, alpha.admin)
	articleID := e.created("/api/v1/kb/articles", map[string]any{"collection_id": collectionID, "title": "Alpha secret", "body_md": "x"}, alpha.admin)
	session := e.connect(beta.send, "")
	if message := e.fails(session, "colliedesk_kb_article_get", map[string]any{"article_id": articleID}); !strings.Contains(message, "No knowledge base article") {
		t.Errorf("beta reads alpha's article: %q", message)
	}
	if message := e.fails(session, "colliedesk_kb_collection_delete", map[string]any{"collection_id": collectionID, "updated_at": "2026-10-20T00:00:00Z"}); !strings.Contains(message, "No knowledge base collection") {
		t.Errorf("beta deletes alpha's collection: %q", message)
	}
	if found := e.ok(session, "colliedesk_kb_articles_search", map[string]any{"query": "secret"})["articles"].([]any); len(found) != 0 {
		t.Errorf("beta search found %v", found)
	}
	if message := e.fails(session, "colliedesk_kb_article_create", map[string]any{"collection_id": collectionID, "title": "Smuggled", "body": "x"}); message == "" {
		t.Error("beta wrote into alpha's collection")
	}
}
