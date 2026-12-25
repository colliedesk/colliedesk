package mcpserver_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestSendTokenManagesSavedRepliesWithHistoryTrashAndRestore(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Macro Desk", "admin@macro.example.com")
	session := e.connect(w.send, "")

	created := e.ok(session, "colliedesk_saved_reply_create", map[string]any{"title": "Refund", "body": "Hi {{customer.name}}, we refunded you."})
	id, _ := at(t, created, "saved_reply", "id").(string)
	if id == "" || at(t, created, "saved_reply", "team_text", "title") != "Refund" {
		t.Fatalf("create = %v", created)
	}
	listed := e.ok(session, "colliedesk_saved_replies_list", nil)
	replies := listed["saved_replies"].([]any)
	if len(replies) != 1 || at(t, replies[0], "team_text", "body") != "Hi {{customer.name}}, we refunded you." || at(t, replies[0], "last_change", "via_token") != "test send" {
		t.Fatalf("list = %v", listed)
	}
	seen := at(t, replies[0], "updated_at").(string)

	updated := e.ok(session, "colliedesk_saved_reply_update", map[string]any{"saved_reply_id": id, "updated_at": seen, "body": "Hi {{customer.name}}, your refund is on its way."})
	if at(t, updated, "saved_reply", "last_change", "version") != float64(2) {
		t.Fatalf("update = %v", updated)
	}
	if message := e.fails(session, "colliedesk_saved_reply_update", map[string]any{"saved_reply_id": id, "updated_at": seen, "body": "Overwrite"}); !strings.Contains(message, "changed by someone else") {
		t.Errorf("update with a stale updated_at: %q", message)
	}

	got := e.ok(session, "colliedesk_saved_reply_get", map[string]any{"title": "refund"})
	if at(t, got, "saved_reply", "id") != id || at(t, got, "in_trash") != false {
		t.Fatalf("get by title = %v", got)
	}

	if message := e.fails(session, "colliedesk_saved_reply_trash", map[string]any{"saved_reply_id": id, "action": "delete", "updated_at": seen}); !strings.Contains(message, "changed by someone else") {
		t.Errorf("delete with a stale updated_at: %q", message)
	}
	deleted := e.ok(session, "colliedesk_saved_reply_trash", map[string]any{"saved_reply_id": id, "action": "delete", "updated_at": at(t, got, "saved_reply", "updated_at")})
	if at(t, deleted, "in_trash") != true || !strings.Contains(deleted["next"].(string), "colliedesk_saved_reply_trash") || !strings.Contains(deleted["next"].(string), "restore") {
		t.Fatalf("delete = %v", deleted)
	}
	if replies := e.ok(session, "colliedesk_saved_replies_list", nil)["saved_replies"].([]any); len(replies) != 0 {
		t.Fatalf("a deleted reply is listed: %v", replies)
	}
	if message := e.fails(session, "colliedesk_saved_replies_list", map[string]any{"limit": 5}); !strings.Contains(message, "trash true") {
		t.Errorf("limit without trash: %q", message)
	}
	trash := e.ok(session, "colliedesk_saved_replies_list", map[string]any{"trash": true})["saved_replies"].([]any)
	if len(trash) != 1 || at(t, trash[0], "id") != id || at(t, trash[0], "purges_at") == nil {
		t.Fatalf("trash = %v", trash)
	}
	if got := e.ok(session, "colliedesk_saved_reply_get", map[string]any{"saved_reply_id": id}); at(t, got, "in_trash") != true {
		t.Errorf("get of a trashed reply = %v, want in_trash", got)
	}

	back := e.ok(session, "colliedesk_saved_reply_trash", map[string]any{"saved_reply_id": id, "action": "restore", "updated_at": at(t, trash[0], "updated_at")})
	if at(t, back, "in_trash") != false || at(t, back, "saved_reply_id") != id || at(t, back, "saved_reply", "id") != id {
		t.Fatalf("restore = %v", back)
	}
	current := e.ok(session, "colliedesk_saved_reply_get", map[string]any{"saved_reply_id": id})
	restored := e.ok(session, "colliedesk_saved_reply_version_restore", map[string]any{"saved_reply_id": id, "version": 1, "updated_at": at(t, current, "saved_reply", "updated_at")})
	if at(t, restored, "saved_reply", "team_text", "body") != "Hi {{customer.name}}, we refunded you." {
		t.Fatalf("restore version 1 = %v", restored)
	}

	history := e.ok(session, "colliedesk_saved_reply_history", map[string]any{"saved_reply_id": id})["versions"].([]any)
	var kinds []string
	for _, version := range history {
		kinds = append(kinds, at(t, version, "kind").(string))
	}
	if strings.Join(kinds, ",") != "restore,undelete,delete,edit,create" || at(t, history[0], "restored_from_version") != float64(1) || at(t, history[3], "team_text", "body") != "Hi {{customer.name}}, your refund is on its way." {
		t.Fatalf("history = %v", history)
	}
}

func TestLowerTiersProposeSavedReplyChangesThroughTheTools(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Proposal Tools Desk", "admin@proposal-tools.example.com")
	id := e.created("/api/v1/saved-replies", map[string]any{"title": "Closing", "body": "Thanks."}, w.admin)
	_, list := e.rest(http.MethodGet, "/api/v1/saved-replies", nil, w.admin)
	seen := at(t, list["items"].([]any)[0], "updated_at").(string)

	refusedWithoutPermission(t, e, w.draft, "colliedesk_saved_reply_update", map[string]any{"saved_reply_id": id, "updated_at": seen, "body": "Thanks a lot."})
	refusedWithoutPermission(t, e, w.read, "colliedesk_saved_reply_create", map[string]any{"title": "Greeting", "body": "Hello."})
	refusedWithoutPermission(t, e, w.draft, "colliedesk_saved_reply_trash", map[string]any{"saved_reply_id": id, "action": "delete", "updated_at": seen})
	refusedWithoutPermission(t, e, w.read, "colliedesk_saved_reply_version_restore", map[string]any{"saved_reply_id": id, "version": 1, "updated_at": seen})

	_, after := e.rest(http.MethodGet, "/api/v1/saved-replies", nil, w.admin)
	if items := after["items"].([]any); len(items) != 1 || at(t, items[0], "body") != "Thanks." {
		t.Fatalf("refused calls changed the saved replies: %v", items)
	}
	// Reading needs only saved_replies:read.
	read := e.connect(w.read, "")
	e.ok(read, "colliedesk_saved_replies_list", nil)
	e.ok(read, "colliedesk_saved_reply_history", map[string]any{"saved_reply_id": id})
	e.ok(read, "colliedesk_saved_replies_list", map[string]any{"trash": true})
}

func TestSavedReplyToolsStayInTheirWorkspace(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Own Macros", "admin@own-macros.example.com")
	other := e.newWorkspace("Other Macros", "admin@other-macros.example.com")
	theirs := e.created("/api/v1/saved-replies", map[string]any{"title": "Their secret", "body": "other-workspace text"}, other.admin)
	session := e.connect(w.send, "")

	if replies := e.ok(session, "colliedesk_saved_replies_list", nil)["saved_replies"].([]any); len(replies) != 0 {
		t.Fatalf("list shows another workspace's replies: %v", replies)
	}
	for _, attempt := range []struct {
		tool string
		args map[string]any
	}{
		{"colliedesk_saved_reply_get", map[string]any{"saved_reply_id": theirs}},
		{"colliedesk_saved_reply_history", map[string]any{"saved_reply_id": theirs}},
		{"colliedesk_saved_reply_update", map[string]any{"saved_reply_id": theirs, "updated_at": "2026-10-17T09:00:00Z", "body": "x"}},
		{"colliedesk_saved_reply_trash", map[string]any{"saved_reply_id": theirs, "action": "delete", "updated_at": "2026-10-17T09:00:00Z"}},
		{"colliedesk_saved_reply_trash", map[string]any{"saved_reply_id": theirs, "action": "restore", "updated_at": "2026-10-17T09:00:00Z"}},
		{"colliedesk_saved_reply_version_restore", map[string]any{"saved_reply_id": theirs, "version": 1, "updated_at": "2026-10-17T09:00:00Z"}},
	} {
		if message := e.fails(session, attempt.tool, attempt.args); !strings.Contains(message, "No saved reply") {
			t.Errorf("%s %v on another workspace's reply: %q", attempt.tool, attempt.args["action"], message)
		}
	}
	if _, body := e.rest(http.MethodGet, "/api/v1/saved-replies/"+theirs+"/versions", nil, other.admin); len(body["items"].([]any)) != 1 {
		t.Fatalf("the other workspace's history changed: %v", body)
	}
}

func TestSavedReplyHistoryAndTrashToolsReturnOnePageWithBodiesCut(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Long Macros", "admin@long-macros.example.com")
	long := strings.Repeat("Long text. ", 300)
	id := e.created("/api/v1/saved-replies", map[string]any{"title": "Long", "body": long}, w.admin)
	session := e.connect(w.read, "")
	for _, body := range []string{"Short 2", "Short 3"} {
		current := e.ok(session, "colliedesk_saved_reply_get", map[string]any{"saved_reply_id": id})
		e.ok(e.connect(w.send, ""), "colliedesk_saved_reply_update", map[string]any{"saved_reply_id": id, "updated_at": at(t, current, "saved_reply", "updated_at"), "body": body})
	}

	page := e.ok(session, "colliedesk_saved_reply_history", map[string]any{"saved_reply_id": id, "limit": 2})
	versions := page["versions"].([]any)
	if len(versions) != 2 || at(t, page, "next_before_version") != float64(2) {
		t.Fatalf("first page = %v", page)
	}
	older := e.ok(session, "colliedesk_saved_reply_history", map[string]any{"saved_reply_id": id, "before_version": 2})["versions"].([]any)
	body := at(t, older[0], "team_text", "body").(string)
	if len(older) != 1 || len([]rune(body)) != 2000 || at(t, older[0], "body_truncated") != true {
		t.Fatalf("version 1 in a page = %d runes, truncated %v; want cut at 2000", len([]rune(body)), at(t, older[0], "body_truncated"))
	}
	one := e.ok(session, "colliedesk_saved_reply_history", map[string]any{"saved_reply_id": id, "version": 1})["versions"].([]any)
	if len(one) != 1 || at(t, one[0], "team_text", "body") != long || at(t, one[0], "body_truncated") != false {
		t.Fatalf("one version asked for by number must come whole: %v", one)
	}
}
