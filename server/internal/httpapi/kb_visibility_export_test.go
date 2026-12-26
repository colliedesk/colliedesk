package httpapi_test

import (
	"net/http"
	"net/url"
	"testing"
)

// The export says who may read each article and collection: its own setting and what its collections make
// of it, so an article kept from customers never looks public in a copy built from the file.
func TestTheExportSaysWhoCanReadEachArticleAndCollection(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Visibility Export", "admin@visibility-export.example.com")
	other := createSession(t, api, service, "Visibility Export Other", "admin@visibility-export-other.example.com")

	type visibility struct{ own, effective string }
	collections, articles := map[string]visibility{}, map[string]visibility{}
	collection := func(token, name, own, parent string) kbVisibleCollection {
		t.Helper()
		body := map[string]any{"name": name, "visibility": own}
		if parent != "" {
			body["parent_id"] = parent
		}
		var created kbVisibleCollection
		kbCall(t, api, http.MethodPost, "/api/v1/kb/collections", body, token, http.StatusCreated, &created)
		return created
	}
	article := func(token, title, own string, in ...string) kbVisibleArticle {
		t.Helper()
		var created kbVisibleArticle
		kbCall(t, api, http.MethodPost, "/api/v1/kb/articles", map[string]any{"title": title, "body_md": "Text.", "status": "published",
			"visibility": own, "collection_id": in[0], "collection_ids": in}, token, http.StatusCreated, &created)
		return created
	}

	open := collection(admin, "Guides", "everyone", "")
	collections["Guides"] = visibility{"everyone", "everyone"}
	customers := collection(admin, "Customers", "signed_in", "")
	collections["Customers"] = visibility{"signed_in", "signed_in"}
	chat := collection(admin, "Chat notes", "help_chat", "")
	collections["Chat notes"] = visibility{"help_chat", "help_chat"}
	team := collection(admin, "Team", "agents", "")
	collections["Team"] = visibility{"agents", "agents"}
	inside := collection(admin, "Inside the team", "everyone", team.ID)
	collections["Inside the team"] = visibility{"everyone", "agents"}
	// A collection in the trash still names the parent it goes back to, so that parent still counts.
	binned := collection(admin, "Binned", "everyone", team.ID)
	collections["Binned"] = visibility{"everyone", "agents"}
	// So do its parents that are in the trash themselves, two levels and three: a collection goes there only
	// once it is empty, so the inner one always went first.
	oldTeam := collection(admin, "Old team", "agents", "")
	collections["Old team"] = visibility{"agents", "agents"}
	oldInside := collection(admin, "Inside the old team", "everyone", oldTeam.ID)
	collections["Inside the old team"] = visibility{"everyone", "agents"}
	oldBook := collection(admin, "Old book", "signed_in", "")
	collections["Old book"] = visibility{"signed_in", "signed_in"}
	oldChapter := collection(admin, "Old chapter", "everyone", oldBook.ID)
	collections["Old chapter"] = visibility{"everyone", "signed_in"}
	oldPart := collection(admin, "Old part", "help_chat", oldChapter.ID)
	collections["Old part"] = visibility{"help_chat", "agents"}

	article(admin, "For everyone", "everyone", open.ID)
	articles["For everyone"] = visibility{"everyone", "everyone"}
	article(admin, "For signed-in customers", "signed_in", open.ID)
	articles["For signed-in customers"] = visibility{"signed_in", "signed_in"}
	article(admin, "For help chat", "help_chat", open.ID)
	articles["For help chat"] = visibility{"help_chat", "help_chat"}
	article(admin, "For agents", "agents", open.ID)
	articles["For agents"] = visibility{"agents", "agents"}
	article(admin, "Restricted by its collection", "everyone", customers.ID)
	articles["Restricted by its collection"] = visibility{"everyone", "signed_in"}
	article(admin, "Restricted by another collection", "everyone", open.ID, chat.ID)
	articles["Restricted by another collection"] = visibility{"everyone", "help_chat"}
	article(admin, "Restricted by a parent", "everyone", inside.ID)
	articles["Restricted by a parent"] = visibility{"everyone", "agents"}
	article(admin, "Signed-in in a chat collection", "signed_in", chat.ID)
	articles["Signed-in in a chat collection"] = visibility{"signed_in", "agents"}
	trashed := article(admin, "In the trash", "agents", open.ID)
	articles["In the trash"] = visibility{"agents", "agents"}

	kbCall(t, api, http.MethodDelete, "/api/v1/kb/articles/"+trashed.ID+"?updated_at="+url.QueryEscape(trashed.UpdatedAt), nil, admin, http.StatusNoContent, nil)
	for _, gone := range []kbVisibleCollection{binned, oldInside, oldTeam, oldPart, oldChapter, oldBook} {
		kbCall(t, api, http.MethodDelete, "/api/v1/kb/collections/"+gone.ID+"?updated_at="+url.QueryEscape(gone.UpdatedAt), nil, admin, http.StatusNoContent, nil)
	}
	article(other, "Another team's", "agents", collection(other, "Theirs", "agents", "").ID)

	exported := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", exported.Code, exported.Body.String())
	}
	entries := unzip(t, exported.Body.Bytes())
	for _, file := range []struct {
		name, key string
		want      map[string]visibility
	}{{"kb-collections.ndjson", "name", collections}, {"kb-articles.ndjson", "title", articles}} {
		records := ndjsonLines(t, entries[file.name])
		if len(records) != len(file.want) {
			t.Errorf("%s has %d lines, want %d: %v", file.name, len(records), len(file.want), records)
		}
		for _, record := range records {
			name, _ := record[file.key].(string)
			want, known := file.want[name]
			if !known {
				t.Errorf("%s has %q, which this workspace never wrote", file.name, name)
			}
			if record["visibility"] != want.own || record["effective_visibility"] != want.effective {
				t.Errorf("%s %q visibility=%v effective_visibility=%v, want %s and %s", file.name, name, record["visibility"], record["effective_visibility"], want.own, want.effective)
			}
		}
	}
}
