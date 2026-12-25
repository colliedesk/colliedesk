package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

type timeEntryView struct {
	ID             string  `json:"id"`
	ConversationID string  `json:"conversation_id"`
	AgentID        *string `json:"agent_id"`
	AgentName      string  `json:"agent_name"`
	Minutes        int     `json:"minutes"`
	Note           string  `json:"note"`
	Billable       bool    `json:"billable"`
	ExecutedAt     string  `json:"executed_at"`
	UpdatedAt      *string `json:"updated_at"`
	TokenLabel     *string `json:"token_label"`
	Imported       bool    `json:"imported"`
	Editable       bool    `json:"editable"`
}

type timeList struct {
	Items        []timeEntryView `json:"items"`
	DeletedCount int             `json:"deleted_count"`
}

func (f teamFixture) timeConversation(t *testing.T, subject string) string {
	t.Helper()
	return create(t, f.api, f.admin, "/api/v1/conversations", map[string]any{"contact_id": f.contactID, "subject": subject})
}

// timeCall sends one time-entry request and decodes the entry of a 2xx answer.
func timeCall(t *testing.T, api http.Handler, token, method, path string, body any) (int, timeEntryView, apiError) {
	t.Helper()
	response := request(t, api, method, path, body, token, nil)
	var entry timeEntryView
	var failure apiError
	if response.Code < 300 {
		decode(t, response, &entry)
	} else {
		decode(t, response, &failure)
	}
	return response.Code, entry, failure
}

func logTime(t *testing.T, api http.Handler, token, conversation string, body map[string]any) timeEntryView {
	t.Helper()
	code, entry, failure := timeCall(t, api, token, http.MethodPost, "/api/v1/conversations/"+conversation+"/time-entries", body)
	if code != http.StatusCreated {
		t.Fatalf("log time %v status=%d error=%+v", body, code, failure.Error)
	}
	return entry
}

func listTime(t *testing.T, api http.Handler, token, conversation, query string) timeList {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/conversations/"+conversation+"/time-entries"+query, nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list time status=%d body=%s", response.Code, response.Body.String())
	}
	var list timeList
	decode(t, response, &list)
	return list
}

func TestLogEditDeleteAndRestoreTime(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.timeConversation(t, "Refund")
	base := "/api/v1/conversations/" + conversation + "/time-entries"

	before := time.Now().Add(-time.Minute)
	first := logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 30})
	if first.Minutes != 30 || !first.Billable || first.Note != "" || first.Imported || !first.Editable ||
		first.UpdatedAt != nil || first.TokenLabel != nil || first.AgentID == nil || *first.AgentID != f.annID ||
		first.AgentName == "" || first.ConversationID != conversation {
		t.Fatalf("logged %+v, want 30 billable minutes of Ann now", first)
	}
	if at, err := time.Parse(time.RFC3339, first.ExecutedAt); err != nil || at.Before(before) || at.After(time.Now().Add(time.Minute)) {
		t.Fatalf("executed_at=%q (%v), want now", first.ExecutedAt, err)
	}
	second := logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 15, "note": "Call", "billable": false, "executed_at": "2026-05-04T09:00:00+07:00"})
	if second.ExecutedAt != "2026-05-04T02:00:00Z" || second.Billable || second.Note != "Call" {
		t.Fatalf("logged %+v, want the given time in UTC, not billable", second)
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); len(list.Items) != 2 || list.Items[0].ID != second.ID || list.DeletedCount != 0 {
		t.Fatalf("list=%+v, want both oldest first and none deleted", list)
	}

	code, changed, failure := timeCall(t, f.api, f.ann, http.MethodPatch, base+"/"+first.ID, map[string]any{"minutes": 45, "note": "Longer", "billable": false})
	if code != http.StatusOK || changed.Minutes != 45 || changed.Note != "Longer" || changed.Billable || changed.UpdatedAt == nil ||
		changed.ExecutedAt != first.ExecutedAt {
		t.Fatalf("patch status=%d entry=%+v error=%+v", code, changed, failure.Error)
	}

	for attempt := range 2 {
		code, deleted, failure := timeCall(t, f.api, f.ann, http.MethodDelete, base+"/"+first.ID, nil)
		if code != http.StatusOK || deleted.ID != first.ID {
			t.Fatalf("delete #%d status=%d entry=%+v error=%+v", attempt+1, code, deleted, failure.Error)
		}
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); len(list.Items) != 1 || list.Items[0].ID != second.ID || list.DeletedCount != 1 {
		t.Fatalf("list after delete=%+v, want only the second and 1 deleted", list)
	}
	if list := listTime(t, f.api, f.ann, conversation, "?deleted=true"); len(list.Items) != 1 || list.Items[0].ID != first.ID || list.DeletedCount != 1 {
		t.Fatalf("deleted list=%+v, want the first", list)
	}
	// A deleted entry is not changed; restoring is the way back.
	if code, _, _ := timeCall(t, f.api, f.ann, http.MethodPatch, base+"/"+first.ID, map[string]any{"minutes": 1}); code != http.StatusNotFound {
		t.Fatalf("patch of a deleted entry status=%d, want 404", code)
	}
	for attempt := range 2 {
		code, restored, failure := timeCall(t, f.api, f.ann, http.MethodPost, base+"/"+first.ID+"/restore", nil)
		if code != http.StatusOK || restored.ID != first.ID || restored.Minutes != 45 {
			t.Fatalf("restore #%d status=%d entry=%+v error=%+v", attempt+1, code, restored, failure.Error)
		}
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); len(list.Items) != 2 || list.DeletedCount != 0 {
		t.Fatalf("list after restore=%+v", list)
	}

	// The workspace export holds what is not deleted, with when it changed and the token's label.
	if code, _, _ := timeCall(t, f.api, f.ann, http.MethodDelete, base+"/"+second.ID, nil); code != http.StatusOK {
		t.Fatalf("delete second status=%d", code)
	}
	exported := exportedTimeEntries(t, f.api, f.admin)
	if len(exported) != 1 || exported[0]["id"] != first.ID || exported[0]["updated_at"] == nil {
		t.Fatalf("export=%+v, want only the first, with updated_at", exported)
	}
	if label, present := exported[0]["token_label"]; !present || label != nil {
		t.Fatalf("export token_label=%v present=%v, want null", label, present)
	}
	for _, key := range []string{"imported", "editable"} {
		if _, present := exported[0][key]; present {
			t.Errorf("export holds %q, which is the reader's view and not data", key)
		}
	}
}

func TestOnlyTheAuthorOrAnAdminChangesATimeEntry(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.timeConversation(t, "Ownership")
	base := "/api/v1/conversations/" + conversation + "/time-entries"
	anns := logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 10})
	// An imported entry that matched no member, one that matched Ann, and one an import brought as Ann's.
	workspace := workspaceID(t, f.api, f.admin)
	unmatched := seedTimeEntry(t, f, workspace, conversation, nil, 0)
	annImported := seedTimeEntry(t, f, workspace, conversation, &f.annID, 2000)
	seedSQL(t, f.pool, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
		VALUES($1,'freshdesk:account:1','time_entry','9',$2,'done')`, workspace, annImported)

	for _, item := range listTime(t, f.api, f.bob, conversation, "").Items {
		if item.Editable {
			t.Errorf("bob may edit %+v", item)
		}
	}
	for _, path := range []string{anns.ID, unmatched} {
		for _, call := range []struct{ method, suffix string }{
			{http.MethodPatch, ""}, {http.MethodDelete, ""}, {http.MethodPost, "/restore"},
		} {
			var body any
			if call.method == http.MethodPatch {
				body = map[string]any{"minutes": 5}
			}
			code, _, failure := timeCall(t, f.api, f.bob, call.method, base+"/"+path+call.suffix, body)
			if code != http.StatusForbidden || failure.Error.Code != "not_your_time_entry" {
				t.Errorf("bob %s %s%s status=%d error=%+v, want 403 not_your_time_entry", call.method, path, call.suffix, code, failure.Error)
			}
		}
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); list.DeletedCount != 0 || len(list.Items) != 3 {
		t.Fatalf("after bob's tries list=%+v, want the three unchanged", list)
	}
	byID := map[string]timeEntryView{}
	for _, item := range listTime(t, f.api, f.ann, conversation, "").Items {
		byID[item.ID] = item
	}
	if !byID[anns.ID].Editable || byID[unmatched].Editable || !byID[annImported].Editable || !byID[annImported].Imported || byID[anns.ID].Imported {
		t.Fatalf("what Ann may edit and what was imported = %+v", byID)
	}
	// An imported entry's minutes may be 0 or over a day; a note is still changeable without touching them.
	code, changed, failure := timeCall(t, f.api, f.ann, http.MethodPatch, base+"/"+annImported, map[string]any{"note": "checked"})
	if code != http.StatusOK || changed.Minutes != 2000 || changed.Note != "checked" || !changed.Imported {
		t.Fatalf("note on a long imported entry: status=%d entry=%+v error=%+v", code, changed, failure.Error)
	}
	// An admin changes anyone's.
	for _, path := range []string{anns.ID, unmatched} {
		if code, _, failure := timeCall(t, f.api, f.admin, http.MethodPatch, base+"/"+path, map[string]any{"minutes": 5}); code != http.StatusOK {
			t.Errorf("admin patch %s status=%d error=%+v", path, code, failure.Error)
		}
		if code, _, _ := timeCall(t, f.api, f.admin, http.MethodDelete, base+"/"+path, nil); code != http.StatusOK {
			t.Errorf("admin delete %s", path)
		}
		if code, _, _ := timeCall(t, f.api, f.admin, http.MethodPost, base+"/"+path+"/restore", nil); code != http.StatusOK {
			t.Errorf("admin restore %s", path)
		}
	}

	// A token logs as its person, carries its label, and needs conversations:update.
	writer := issueTokenWith(t, f.api, f.ann, map[string]any{"label": "Claude time", "permissions": []string{"conversations:read", "conversations:update"}})
	viaToken := logTime(t, f.api, writer.Token, conversation, map[string]any{"minutes": 20})
	if viaToken.AgentID == nil || *viaToken.AgentID != f.annID || viaToken.TokenLabel == nil || *viaToken.TokenLabel != "Claude time" || !viaToken.Editable {
		t.Fatalf("logged by token=%+v, want Ann's with the token's label", viaToken)
	}
	reader := customToken(t, f.api, f.ann, "Claude reads time", "conversations:read")
	for _, call := range []struct{ method, path string }{
		{http.MethodPost, base}, {http.MethodPatch, base + "/" + viaToken.ID}, {http.MethodDelete, base + "/" + viaToken.ID},
		{http.MethodPost, base + "/" + viaToken.ID + "/restore"},
	} {
		if code, _, _ := timeCall(t, f.api, reader, call.method, call.path, map[string]any{"minutes": 3}); code != http.StatusForbidden {
			t.Errorf("read-only token %s %s status=%d, want 403", call.method, call.path, code)
		}
	}
	if list := listTime(t, f.api, reader, conversation, ""); len(list.Items) != 4 || list.Items[0].Editable {
		t.Errorf("read-only token list=%+v, want nothing editable", list)
	}
}

// seedTimeEntry writes an entry as an importer would and returns its id.
func seedTimeEntry(t *testing.T, f teamFixture, workspace, conversation string, agent *string, minutes int) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO time_entries(workspace_id,conversation_id,agent_id,agent_name,minutes,note,billable,executed_at)
		VALUES($1,$2,$3,'Former Agent',$4,'',true,'2026-05-01T10:00:00Z') RETURNING id::text`, workspace, conversation, agent, minutes).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTimeEntryRefusals(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.timeConversation(t, "Refusals")
	base := "/api/v1/conversations/" + conversation + "/time-entries"
	entry := logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 10})
	bad := map[string]map[string]any{
		"no minutes":     {},
		"zero":           {"minutes": 0},
		"negative":       {"minutes": -5},
		"over a day":     {"minutes": 1441},
		"a fraction":     {"minutes": 1.5},
		"minutes a word": {"minutes": "30"},
		"a long note":    {"minutes": 5, "note": strings.Repeat("é", 2001)},
		"far ahead":      {"minutes": 5, "executed_at": time.Now().Add(25 * time.Hour).Format(time.RFC3339)},
		"not a time":     {"minutes": 5, "executed_at": "yesterday"},
		"a year of two":  {"minutes": 5, "executed_at": "0026-05-02T10:00:00Z"},
		"before 1970":    {"minutes": 5, "executed_at": "1969-12-31T23:59:59Z"},
		"unknown field":  {"minutes": 5, "agent_id": f.bobID},
	}
	for name, body := range bad {
		code, _, failure := timeCall(t, f.api, f.ann, http.MethodPost, base, body)
		if code != http.StatusBadRequest || failure.Error.Message == "" {
			t.Errorf("%s: POST status=%d error=%+v, want 400 with a fix", name, code, failure.Error)
		}
		if name == "no minutes" {
			continue
		}
		if code, _, _ := timeCall(t, f.api, f.ann, http.MethodPatch, base+"/"+entry.ID, body); code != http.StatusBadRequest {
			t.Errorf("%s: PATCH status=%d, want 400", name, code)
		}
	}
	if code, _, _ := timeCall(t, f.api, f.ann, http.MethodPatch, base+"/"+entry.ID, map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("an empty PATCH status=%d, want 400", code)
	}
	for _, minutes := range []int{1, 1440} {
		logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": minutes, "note": strings.Repeat("é", 2000)})
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); len(list.Items) != 3 || list.Items[0].Minutes == 0 {
		t.Fatalf("list=%d items, want only the three good ones", len(list.Items))
	}
	if response := request(t, f.api, http.MethodGet, base+"?deleted=maybe", nil, f.ann, nil); response.Code != http.StatusBadRequest {
		t.Errorf("deleted=maybe status=%d, want 400", response.Code)
	}
	for _, path := range []string{base + "/not-an-id", base + "/00000000-0000-0000-0000-000000000000"} {
		if code, _, _ := timeCall(t, f.api, f.ann, http.MethodDelete, path, nil); code != http.StatusNotFound {
			t.Errorf("DELETE %s status=%d, want 404", path, code)
		}
	}
}

func TestTimeEntriesNeverCrossWorkspaces(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.timeConversation(t, "Alpha only")
	other := f.timeConversation(t, "Alpha second")
	base := "/api/v1/conversations/" + conversation + "/time-entries"
	entry := logTime(t, f.api, f.ann, conversation, map[string]any{"minutes": 10})

	for _, call := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, base, nil},
		{http.MethodPost, base, map[string]any{"minutes": 5}},
		{http.MethodPatch, base + "/" + entry.ID, map[string]any{"minutes": 99}},
		{http.MethodDelete, base + "/" + entry.ID, nil},
		{http.MethodPost, base + "/" + entry.ID + "/restore", nil},
		// The same entry through another conversation of its own workspace.
		{http.MethodPatch, "/api/v1/conversations/" + other + "/time-entries/" + entry.ID, map[string]any{"minutes": 99}},
		{http.MethodDelete, "/api/v1/conversations/" + other + "/time-entries/" + entry.ID, nil},
	} {
		token := f.otherAdmin
		if strings.Contains(call.path, other) {
			token = f.admin
		}
		code, _, failure := timeCall(t, f.api, token, call.method, call.path, call.body)
		if code != http.StatusNotFound {
			t.Errorf("%s %s status=%d error=%+v, want 404", call.method, call.path, code, failure.Error)
		}
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); len(list.Items) != 1 || list.Items[0].Minutes != 10 || list.DeletedCount != 0 {
		t.Fatalf("list=%+v, want the entry untouched", list)
	}
	// Another workspace's deletes are not counted here.
	if code, _, _ := timeCall(t, f.api, f.ann, http.MethodDelete, base+"/"+entry.ID, nil); code != http.StatusOK {
		t.Fatal("delete")
	}
	otherContact := create(t, f.api, f.otherAdmin, "/api/v1/contacts", map[string]any{"name": "Theirs", "email": "theirs@other.example.com"})
	theirs := create(t, f.api, f.otherAdmin, "/api/v1/conversations", map[string]any{"contact_id": otherContact, "subject": "Theirs"})
	if list := listTime(t, f.api, f.otherAdmin, theirs, ""); list.DeletedCount != 0 || len(list.Items) != 0 {
		t.Fatalf("the other workspace sees %+v", list)
	}
}

func TestLoggingTimeTwiceWithOneKeyLogsOnce(t *testing.T) {
	f := newTeamFixture(t)
	conversation := f.timeConversation(t, "Retried")
	path := "/api/v1/conversations/" + conversation + "/time-entries"
	send := func(token, key string, body map[string]any) (int, timeEntryView) {
		t.Helper()
		req := newRequest(t, http.MethodPost, path, body, token, nil)
		req.Header.Set("Idempotency-Key", key)
		response := serve(f.api, req)
		var entry timeEntryView
		decode(t, response, &entry)
		return response.Code, entry
	}
	code, first := send(f.ann, "log-1", map[string]any{"minutes": 30})
	if code != http.StatusCreated {
		t.Fatalf("first status=%d", code)
	}
	code, again := send(f.ann, "log-1", map[string]any{"minutes": 30})
	if code != http.StatusOK || again.ID != first.ID {
		t.Fatalf("repeat status=%d id=%s, want 200 %s", code, again.ID, first.ID)
	}
	if code, _ := send(f.ann, "log-1", map[string]any{"minutes": 31}); code != http.StatusUnprocessableEntity {
		t.Fatalf("other input status=%d, want 422", code)
	}
	// Another day is other work, not a retry.
	if code, _ := send(f.ann, "log-1", map[string]any{"minutes": 30, "executed_at": "2026-05-02T10:00:00Z"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("other executed_at status=%d, want 422", code)
	}
	if list := listTime(t, f.api, f.ann, conversation, ""); len(list.Items) != 1 {
		t.Fatalf("list=%+v, want one entry", list)
	}
}

// exportedTimeEntries are the time entries of every conversation of the workspace export.
func exportedTimeEntries(t *testing.T, api http.Handler, admin string) []map[string]any {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", response.Code, response.Body.String())
	}
	var entries []map[string]any
	for _, line := range ndjsonLines(t, unzip(t, response.Body.Bytes())["conversations.ndjson"]) {
		for _, item := range line["time_entries"].([]any) {
			entries = append(entries, item.(map[string]any))
		}
	}
	return entries
}
