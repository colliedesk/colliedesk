package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

const unknownID = "6f1c2b9e-0d4a-4c1e-9a77-3e5b8d2f1a60"

// refusalOf is the code and message of a refusal: two ids nobody may tell apart answer the same one.
func refusalOf(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	decode(t, response, &body)
	return body.Error.Code + ": " + body.Error.Message
}

// An id that names nothing in the workspace is a mistake in the request, and it says so whether the
// feature is on or off: a caller is never sent to change a setting for a wrong id. A conversation of
// another workspace reads exactly like one that does not exist.
func TestAnUnknownConversationIsNotFoundWhateverTheAISetting(t *testing.T) {
	d := newDraftDesk(t)
	provider := map[string]string{
		d.adminA: queryString(t, d.pool, `SELECT id::text FROM ai_providers WHERE workspace_id=$1`, d.workspaceA),
		d.adminB: queryString(t, d.pool, `SELECT id::text FROM ai_providers WHERE workspace_id=$1`, d.workspaceB),
	}
	turn := func(on bool) {
		t.Helper()
		for admin, id := range provider {
			for _, slot := range []string{"draft", "triage"} {
				input := map[string]any{"source": "none", "enabled": false}
				if on {
					input = map[string]any{"source": "provider", "provider_id": id, "enabled": true}
				}
				wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/ai/slots/"+slot, input, admin, nil), http.StatusOK, "")
			}
		}
	}
	stored := func() string {
		return queryString(t, d.pool, `SELECT (SELECT count(*) FROM ai_drafts)::text || ' drafts, ' || (SELECT count(*) FROM ai_triage_suggestions)::text || ' suggestions, ' ||
			(SELECT count(*) FROM ai_tasks)::text || ' tasks'`)
	}
	calls := len(d.fake.Requests())
	for _, on := range []bool{false, true} {
		turn(on)
		before := stored()
		for _, route := range []string{"ai-drafts", "ai-triage"} {
			ask := func(conversation string) *httptest.ResponseRecorder {
				return request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/"+route, map[string]any{}, d.adminA, nil)
			}
			unknown := ask(unknownID)
			if unknown.Code != http.StatusNotFound {
				t.Errorf("AI on %v, %s of an unknown conversation = %d %s, want 404", on, route, unknown.Code, unknown.Body.String())
			}
			theirs := ask(d.convoB)
			if theirs.Code != http.StatusNotFound || refusalOf(t, theirs) != refusalOf(t, unknown) {
				t.Errorf("AI on %v, %s of another workspace's conversation = %d %s, want the answer of an unknown one: %s", on, route, theirs.Code, theirs.Body.String(), unknown.Body.String())
			}
		}
		if after := stored(); after != before {
			t.Errorf("AI on %v: %s → %s; want nothing stored for a refusal", on, before, after)
		}
	}
	turn(false)
	for _, route := range []string{"ai-drafts", "ai-triage"} {
		// A conversation that is there still says the setting is off.
		wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/conversations/"+d.conversationA+"/"+route, map[string]any{}, d.adminA, nil), http.StatusConflict, "ai_feature_off")
	}
	if asked := len(d.fake.Requests()) - calls; asked != 0 {
		t.Errorf("provider calls = %d, want none for refusals", asked)
	}
}

// The procedure a draft is asked to follow is an id too: a wrong one is not found with drafts off.
func TestAnUnknownProcedureOfADraftIsNotFoundWhateverTheAISetting(t *testing.T) {
	d := newDraftDesk(t)
	var theirs struct{ ID string }
	created := request(t, d.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("Of B"), d.adminB, nil)
	wantResponse(t, created, http.StatusCreated, "")
	decode(t, created, &theirs)
	if theirs.ID == "" {
		t.Fatalf("no procedure id in %s", created.Body.String())
	}
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "none", "enabled": false}, d.adminA, nil), http.StatusOK, "")
	ask := func(procedure string) *httptest.ResponseRecorder {
		return request(t, d.api, http.MethodPost, "/api/v1/conversations/"+d.conversationA+"/ai-drafts", map[string]any{"procedure_id": procedure}, d.adminA, nil)
	}
	unknown := ask(unknownID)
	wantResponse(t, unknown, http.StatusNotFound, "not_found")
	if other := ask(theirs.ID); other.Code != http.StatusNotFound || refusalOf(t, other) != refusalOf(t, unknown) {
		t.Errorf("another workspace's procedure = %d %s, want the answer of an unknown one: %s", other.Code, other.Body.String(), unknown.Body.String())
	}
	wantResponse(t, ask("none"), http.StatusConflict, "ai_feature_off")
}

// What an article is made from is looked up before anyone is told to make a collection or to pick
// another: without a live collection, or with a wrong collection_id, a gap or a reply that is not in
// the workspace is not found, and only one that is there says what is wrong with the collection.
func TestAnArticleFromAnUnknownSourceIsNotFoundWhateverTheCollections(t *testing.T) {
	d := newGapDraftDesk(t)
	messageOf := func(conversation string) string {
		return queryString(t, d.pool, `SELECT id::text FROM messages WHERE conversation_id=$1 AND kind='outgoing' AND notice_kind IS NULL ORDER BY created_at LIMIT 1`, conversation)
	}
	reply := messageOf(d.solvedA)
	solvedB := queryString(t, d.pool, `SELECT c.id::text FROM conversations c JOIN messages m ON m.conversation_id=c.id AND m.kind='outgoing' AND m.notice_kind IS NULL
		WHERE c.workspace_id=$1 LIMIT 1`, d.workspaceB)
	replyB := messageOf(solvedB)
	gapB := queryString(t, d.pool, `INSERT INTO kb_gaps(workspace_id, title, query_key, askers, first_seen, last_seen)
		VALUES ($1, 'printer', 'printer', 1, now(), now()) RETURNING id::text`, d.workspaceB)
	fromReply := func(conversation, message string) string {
		return "/api/v1/conversations/" + conversation + "/messages/" + message + "/article"
	}
	routes := []struct {
		name, known, unknown string
		others               []string
	}{
		{"AI draft from a gap", d.draftPath(), "/api/v1/kb/gaps/" + unknownID + "/draft", []string{"/api/v1/kb/gaps/" + gapB + "/draft", "/api/v1/kb/gaps/not-a-gap/draft"}},
		{"article from a gap", "/api/v1/kb/gaps/" + d.gap + "/article", "/api/v1/kb/gaps/" + unknownID + "/article", []string{"/api/v1/kb/gaps/" + gapB + "/article", "/api/v1/kb/gaps/not-a-gap/article"}},
		{"article from a reply", fromReply(d.solvedA, reply), fromReply(unknownID, unknownID), []string{fromReply(solvedB, replyB)}},
		{"article from a reply of the conversation", fromReply(d.solvedA, reply), fromReply(d.solvedA, unknownID), []string{fromReply(d.solvedA, replyB)}},
	}
	collectionB := queryString(t, d.pool, `SELECT id::text FROM kb_collections WHERE workspace_id=$1`, d.workspaceB)
	articles := func() string { return queryString(t, d.pool, `SELECT count(*)::text FROM kb_articles`) }
	before := articles()
	check := func(state string, body map[string]any) {
		t.Helper()
		for _, route := range routes {
			unknown := postWithKey(t, d.api, d.adminA, route.unknown, "mistake-1", body)
			if unknown.Code != http.StatusNotFound {
				t.Errorf("%s, %s: unknown id = %d %s, want 404", state, route.name, unknown.Code, unknown.Body.String())
			}
			for _, path := range route.others {
				if other := request(t, d.api, http.MethodPost, path, body, d.adminA, nil); other.Code != http.StatusNotFound || refusalOf(t, other) != refusalOf(t, unknown) {
					t.Errorf("%s, %s: %s = %d %s, want the answer of an unknown id: %s", state, route.name, path, other.Code, other.Body.String(), unknown.Body.String())
				}
			}
			wantResponse(t, request(t, d.api, http.MethodPost, route.known, body, d.adminA, nil), http.StatusBadRequest, "invalid_request")
		}
	}
	check("a collection of another workspace", map[string]any{"collection_id": collectionB})
	// A press answered before keeps its answer: its key is read before the source is looked up again.
	first := postWithKey(t, d.api, d.adminA, "/api/v1/kb/gaps/"+d.gap+"/article", "press-1", map[string]any{})
	wantResponse(t, first, http.StatusCreated, "")
	before = articles()
	again := postWithKey(t, d.api, d.adminA, "/api/v1/kb/gaps/"+d.gap+"/article", "press-1", map[string]any{})
	if again.Code != http.StatusOK || articles() != before {
		t.Errorf("the same press again = %d, articles %s → %s; want 200 and no second article", again.Code, before, articles())
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE kb_collections SET deleted_at=now() WHERE workspace_id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	check("no live collection", map[string]any{})
	if held := queryString(t, d.pool, `SELECT count(*)::text FROM request_idempotency_keys WHERE key='mistake-1'`); held != "0" {
		t.Errorf("idempotency keys held after the refusals = %s, want 0", held)
	}
	if len(d.articleRequests()) != 0 || articles() != before {
		t.Errorf("article calls = %d, articles %s → %s; want nothing sent or written for a refusal", len(d.articleRequests()), before, articles())
	}
}

// A server that cannot store keys says so for a provider that is there; a wrong id is still not found.
func TestAnUnknownProvidersKeyIsNotFoundOnAServerThatCannotStoreKeys(t *testing.T) {
	fake := &aiprovider.Fake{}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.AI = fakeAIConfig(fake) })
	admin := createSession(t, api, service, "No Ring A", "admin@noring-a.example.com")
	adminB := createSession(t, api, service, "No Ring B", "admin@noring-b.example.com")
	// A provider without a key, as a server that allows private addresses keeps one.
	provider := func(owner string) string {
		return queryString(t, pool, `INSERT INTO ai_providers(workspace_id,kind,label,base_url,auth_kind,models,check_status,checked_at)
			VALUES($1,'openai_compatible','Local','http://localhost:11434/v1','none','{llama3.1}','ok',now()) RETURNING id::text`, workspaceID(t, api, owner))
	}
	mine, theirs := provider(admin), provider(adminB)
	setKey := func(id string) *httptest.ResponseRecorder {
		return request(t, api, http.MethodPut, "/api/v1/ai/providers/"+id+"/key", map[string]any{"api_key": "sk-new-0001"}, admin, nil)
	}
	unknown := setKey(unknownID)
	wantResponse(t, unknown, http.StatusNotFound, "not_found")
	if other := setKey(theirs); other.Code != http.StatusNotFound || refusalOf(t, other) != refusalOf(t, unknown) {
		t.Errorf("another workspace's provider = %d %s, want the answer of an unknown one: %s", other.Code, other.Body.String(), unknown.Body.String())
	}
	wantResponse(t, setKey(mine), http.StatusConflict, "secret_keys_missing")
	if len(fake.Requests()) != 0 {
		t.Errorf("provider calls = %d, want none", len(fake.Requests()))
	}
}
