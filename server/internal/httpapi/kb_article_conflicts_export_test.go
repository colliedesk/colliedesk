package httpapi_test

import (
	"encoding/json"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

// flagKBArticleAt is flagKBArticle with the time the worker flagged the article, so the export order is known.
func flagKBArticleAt(t *testing.T, pool *pgxpool.Pool, conversation, article, reason string, at time.Time) string {
	t.Helper()
	message := queryString(t, pool, `SELECT id::text FROM messages WHERE conversation_id=$1 AND kind='outgoing' ORDER BY created_at DESC, id DESC LIMIT 1`, conversation)
	return queryString(t, pool, `INSERT INTO kb_article_conflicts (workspace_id, article_id, message_id, reason, created_at)
		SELECT workspace_id, $2, id, $3, $4 FROM messages WHERE id=$1 RETURNING id::text`, message, article, reason, at)
}

// The export keeps every out-of-date flag of an article, open and cleared, with who cleared it and the
// AI agent's token they cleared it with, and never a flag of another workspace.
func TestTheExportKeepsEveryOutOfDateFlagAndWhoClearedIt(t *testing.T) {
	clock := &testClock{now: time.Date(2026, time.November, 23, 9, 0, 0, 0, time.UTC)}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.Now = clock.Now })
	admin := createSession(t, api, service, "Conflict Export", "admin@conflict-export.example.com")
	adminID := agentID(t, api, admin)
	collection := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	reset := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Reset your password", "status": "published", "body_md": "The reset link works for 24 hours."})
	plans := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Change a plan", "status": "published", "body_md": "Open Billing."})
	contact := create(t, api, admin, "/api/v1/contacts", map[string]any{"name": "Ada", "email": "ada@conflict-export.example.com"})
	first := create(t, api, admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Plan change"})
	reply(t, api, admin, first, "Plans change under Account, not Billing.")
	second := create(t, api, admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Reset link expired"})
	reply(t, api, admin, second, "The reset link works for 48 hours.")
	// With no flag yet the file has no line, and the manifest still counts it: 0.
	exportedKBArticleConflicts(t, api, admin, 0)
	open := flagKBArticleAt(t, pool, first, plans.ID, `The reply says "Account", the article says "Billing".`, time.Date(2026, time.November, 23, 8, 0, 0, 0, time.UTC))
	cleared := flagKBArticleAt(t, pool, second, reset.ID, `The reply says "48 hours", the article says "24 hours".`, time.Date(2026, time.November, 23, 8, 30, 0, 0, time.UTC))

	editor := issueTokenWith(t, api, admin, map[string]any{"label": "Editor", "permissions": []string{"kb_articles:read", "kb_articles:update"}})
	clock.set(time.Date(2026, time.November, 23, 10, 30, 0, 0, time.UTC))
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+reset.ID+"/conflicts/clear", nil, editor.Token, http.StatusOK, nil)

	// Another workspace's flag never reaches this export.
	otherAdmin := createSession(t, api, service, "Conflict Export Other", "admin@conflict-export-other.example.com")
	otherCollection := kbCollection(t, api, otherAdmin, map[string]any{"name": "Guides"})
	otherArticle := kbArticle(t, api, otherAdmin, map[string]any{"collection_id": otherCollection.ID, "title": "Refunds", "status": "published", "body_md": "Within 14 days."})
	otherContact := create(t, api, otherAdmin, "/api/v1/contacts", map[string]any{"name": "Bo", "email": "bo@conflict-export-other.example.com"})
	otherConversation := create(t, api, otherAdmin, "/api/v1/conversations", map[string]any{"contact_id": otherContact, "subject": "Refund"})
	reply(t, api, otherAdmin, otherConversation, "Refunds take 30 days.")
	otherFlag := flagKBArticleAt(t, pool, otherConversation, otherArticle.ID, `The reply says "30 days", the article says "14 days".`, time.Date(2026, time.November, 23, 8, 15, 0, 0, time.UTC))

	openMessage := queryString(t, pool, `SELECT message_id::text FROM kb_article_conflicts WHERE id=$1`, open)
	clearedMessage := queryString(t, pool, `SELECT message_id::text FROM kb_article_conflicts WHERE id=$1`, cleared)
	wantKeys := []string{"article_id", "cleared_at", "cleared_by_agent_id", "cleared_by_token_id", "cleared_by_token_label", "created_at", "id", "message_id", "reason"}

	flags := exportedKBArticleConflicts(t, api, admin, 2)
	for _, flag := range flags {
		if flag["id"] == otherFlag {
			t.Fatalf("export has another workspace's flag: %+v", flag)
		}
		keys := make([]string, 0, len(flag))
		for key := range flag {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) != len(wantKeys) {
			t.Fatalf("flag keys = %v, want %v", keys, wantKeys)
		}
		for i := range keys {
			if keys[i] != wantKeys[i] {
				t.Fatalf("flag keys = %v, want %v", keys, wantKeys)
			}
		}
	}
	gotOpen, gotCleared := flags[0], flags[1]
	if gotOpen["id"] != open || gotOpen["article_id"] != plans.ID || gotOpen["message_id"] != openMessage ||
		gotOpen["reason"] != `The reply says "Account", the article says "Billing".` || gotOpen["created_at"] != "2026-11-23T08:00:00Z" ||
		gotOpen["cleared_at"] != nil || gotOpen["cleared_by_agent_id"] != nil || gotOpen["cleared_by_token_id"] != nil || gotOpen["cleared_by_token_label"] != nil {
		t.Fatalf("first flag = %+v, want the open flag of the plan article, flagged first", gotOpen)
	}
	if gotCleared["id"] != cleared || gotCleared["article_id"] != reset.ID || gotCleared["message_id"] != clearedMessage ||
		gotCleared["reason"] != `The reply says "48 hours", the article says "24 hours".` || gotCleared["created_at"] != "2026-11-23T08:30:00Z" ||
		gotCleared["cleared_at"] != "2026-11-23T10:30:00Z" || gotCleared["cleared_by_agent_id"] != adminID ||
		gotCleared["cleared_by_token_id"] != editor.Session.ID || gotCleared["cleared_by_token_label"] != "Editor" {
		t.Fatalf("second flag = %+v, want the reset flag cleared at 10:30 by the admin through the Editor token", gotCleared)
	}

	// The other workspace exports its own flag only.
	if theirs := exportedKBArticleConflicts(t, api, otherAdmin, 1); theirs[0]["id"] != otherFlag {
		t.Fatalf("other workspace's flags = %+v, want only its own", theirs)
	}

	// A token removed for good leaves the label of the token that cleared the flag.
	if _, err := pool.Exec(t.Context(), `DELETE FROM sessions WHERE id=$1`, editor.Session.ID); err != nil {
		t.Fatal(err)
	}
	flags = exportedKBArticleConflicts(t, api, admin, 2)
	if flags[1]["id"] != cleared || flags[1]["cleared_by_token_id"] != nil || flags[1]["cleared_by_token_label"] != "Editor" || flags[1]["cleared_by_agent_id"] != adminID {
		t.Fatalf("cleared flag after its token was removed = %+v, want no token id and the Editor label", flags[1])
	}
}

// exportedKBArticleConflicts exports the workspace and returns kb-article-conflicts.ndjson, checking it
// has want lines and that the manifest counts them.
func exportedKBArticleConflicts(t *testing.T, api http.Handler, token string, want int) []map[string]any {
	t.Helper()
	exported := request(t, api, http.MethodGet, "/api/v1/export", nil, token, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", exported.Code, exported.Body.String())
	}
	entries := unzip(t, exported.Body.Bytes())
	// A file with no record is not written, like every other record file.
	file, ok := entries["kb-article-conflicts.ndjson"]
	if !ok && want > 0 {
		t.Fatal("export has no kb-article-conflicts.ndjson")
	}
	flags := ndjsonLines(t, file)
	if len(flags) != want {
		t.Fatalf("kb-article-conflicts.ndjson = %+v, want %d flags", flags, want)
	}
	var manifest struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if count, ok := manifest.Counts["kb_article_conflicts"]; !ok || count != want {
		t.Fatalf("manifest counts kb_article_conflicts = %d (present %v), want %d", count, ok, want)
	}
	return flags
}
