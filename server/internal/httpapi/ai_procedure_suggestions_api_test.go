package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
)

// newSuggestionDesk is a procedure desk on a server provider, with reply drafts on in both workspaces.
func newSuggestionDesk(t *testing.T) procedureDesk {
	t.Helper()
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		lookupConfig(true)(config)
		config.AI.Server = &ai.ServerProvider{Kind: aiprovider.KindAnthropic, Label: "Colliedesk AI", APIKey: "server-key",
			Models: map[string][]string{ai.SlotDraft: {"claude-sonnet-5-5"}}, Prices: map[string]ai.Price{"claude-sonnet-5-5": {Input: 2, Output: 10}}}
	})
	desk := lookupDesk{api: api, pool: pool, billing: lookuptest.New(t, nil)}
	desk.adminA = createSession(t, api, service, "Suggest A", "admin@suggest-a.example.com")
	desk.adminB = createSession(t, api, service, "Suggest B", "admin@suggest-b.example.com")
	desk.workspaceA = workspaceID(t, api, desk.adminA)
	for _, token := range []string{desk.adminA, desk.adminB} {
		wantResponse(t, request(t, api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "server", "enabled": true}, token, nil), http.StatusOK, "")
	}
	return procedureDesk{lookupDesk: desk, agentA: joinAsAgent(t, api, desk.adminA, "agent@suggest-a.example.com")}
}

// suggested writes a suggestion of workspace A from one conversation whose subject is secret.
func (d procedureDesk) suggested(t *testing.T) ai.Procedure {
	t.Helper()
	var id string
	if err := d.pool.QueryRow(context.Background(), `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Jane','jane@customer.example') RETURNING id),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,id,'Secret refund subject','resolved' FROM k RETURNING id),
		p AS (INSERT INTO ai_procedures(workspace_id,name,use_when,steps,origin,warnings)
			VALUES($1,'Refunds','The customer asks for money back.','Write to refunds@vendor.example.','history',
			'[{"kind":"email","value":"refunds@vendor.example"}]') RETURNING id),
		s AS (INSERT INTO ai_procedure_sources(workspace_id,procedure_id,conversation_id) SELECT $1,p.id,c.id FROM p,c),
		v AS (INSERT INTO ai_procedure_versions(workspace_id,procedure_id,version,kind,name,use_when,steps,hand_off_when,tools)
			SELECT $1,p.id,1,'create','Refunds','The customer asks for money back.','Write to refunds@vendor.example.','','[]' FROM p)
		SELECT id::text FROM p`, d.workspaceA).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return d.get(t, d.adminA, id)
}

func TestASuggestedProcedureGoesLiveOnlyWithAConfirmationThroughTheAPI(t *testing.T) {
	desk := newSuggestionDesk(t)
	p := desk.suggested(t)
	if p.Origin != "history" || !p.NeedsConfirmation || p.LiveVersion != nil || len(p.Warnings) != 1 || len(p.SourceConversations) != 1 ||
		p.SourceConversations[0].Subject == nil || *p.SourceConversations[0].Subject != "Secret refund subject" {
		t.Fatalf("procedure = %+v", p)
	}
	wantResponse(t, desk.change(t, desk.adminA, p, map[string]any{"live": true}), http.StatusBadRequest, "confirm_needed")
	wantResponse(t, desk.change(t, desk.adminA, p, map[string]any{"live": true, "confirm_live": false}), http.StatusBadRequest, "confirm_needed")
	token := issueToken(t, desk.api, desk.adminA, "admin", "admin").Token
	wantResponse(t, desk.change(t, token, p, map[string]any{"live": true}), http.StatusBadRequest, "confirm_needed")
	live := desk.procedure(t, desk.change(t, token, p, map[string]any{"live": true, "confirm_live": true}), http.StatusOK)
	if live.LiveVersion == nil || live.NeedsConfirmation {
		t.Fatalf("procedure = %+v", live)
	}
}

func TestSuggestionSourcesShowSubjectsOnlyToThoseWhoReadConversations(t *testing.T) {
	desk := newSuggestionDesk(t)
	p := desk.suggested(t)
	kbCall(t, desk.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Procedure readers", "permissions": []string{"ai_assist:read"}},
		desk.adminA, http.StatusCreated, nil)
	var invited struct {
		URL string `json:"url"`
	}
	kbCall(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "reader@suggest-a.example.com", "roles": []string{"Procedure readers"}},
		desk.adminA, http.StatusCreated, &invited)
	var session struct {
		Token string `json:"token"`
	}
	decode(t, request(t, desk.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, invited.URL)}, "", nil), &session)
	reader := session.Token
	for _, body := range []string{
		request(t, desk.api, http.MethodGet, "/api/v1/ai/procedures", nil, reader, nil).Body.String(),
		request(t, desk.api, http.MethodGet, "/api/v1/ai/procedures/"+p.ID, nil, reader, nil).Body.String(),
	} {
		if strings.Contains(body, "Secret refund subject") || !strings.Contains(body, p.SourceConversations[0].ConversationID) {
			t.Fatalf("a reader without conversations got: %s", body)
		}
	}
	if got := desk.get(t, desk.agentA, p.ID); got.SourceConversations[0].Subject == nil {
		t.Fatal("an agent does not see the subject")
	}
}

func TestSuggestionsNeverCrossWorkspaces(t *testing.T) {
	desk := newSuggestionDesk(t)
	// B has no history: its run ends at once, and A can neither see nor stop it.
	response := request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures/suggestions",
		map[string]any{"confirm": true, "estimate_micro_usd": 0}, desk.adminB, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
	var theirs ai.SuggestionRun
	decode(t, response, &theirs)
	if theirs.State != "too_few" {
		t.Fatalf("run = %+v", theirs)
	}
	stop := request(t, desk.api, http.MethodPatch, "/api/v1/ai/procedures/suggestions/"+theirs.ID, map[string]any{"state": "cancelled"}, desk.adminA, nil)
	wantResponse(t, stop, http.StatusNotFound, "not_found")
	if list := desk.procedures(t, desk.adminA, ""); list.Suggestion != nil {
		t.Fatalf("A sees B's run: %+v", list.Suggestion)
	}
	estimate := request(t, desk.api, http.MethodGet, "/api/v1/ai/procedures/suggestions/estimate", nil, desk.adminA, nil)
	wantResponse(t, estimate, http.StatusOK, "")
	wantResponse(t, request(t, desk.api, http.MethodPatch, "/api/v1/ai/procedures/suggestions/"+theirs.ID, map[string]any{"state": "cancelled"}, desk.adminB, nil),
		http.StatusConflict, "suggestion_ended")
}

func TestStartingSuggestionsIsConfirmedRetriedOnceAndForAdmins(t *testing.T) {
	desk := newSuggestionDesk(t)
	path := "/api/v1/ai/procedures/suggestions"
	for _, body := range []any{map[string]any{}, map[string]any{"confirm": false, "estimate_micro_usd": 0}, map[string]any{"confirm": true}} {
		wantResponse(t, request(t, desk.api, http.MethodPost, path, body, desk.adminA, nil), http.StatusBadRequest, "invalid_request")
	}
	confirmed := map[string]any{"confirm": true, "estimate_micro_usd": 0}
	wantResponse(t, request(t, desk.api, http.MethodPost, path, confirmed, desk.agentA, nil), http.StatusForbidden, "permission_missing")
	wantResponse(t, request(t, desk.api, http.MethodGet, path+"/estimate", nil, desk.agentA, nil), http.StatusForbidden, "permission_missing")
	first := postWithKey(t, desk.api, desk.adminA, path, "suggest-key-0001", confirmed)
	second := postWithKey(t, desk.api, desk.adminA, path, "suggest-key-0001", confirmed)
	var one, two ai.SuggestionRun
	decode(t, first, &one)
	decode(t, second, &two)
	if first.Code != http.StatusCreated || second.Code != http.StatusOK || one.ID != two.ID {
		t.Fatalf("codes %d %d: %s / %s", first.Code, second.Code, first.Body.String(), second.Body.String())
	}
}

// The export holds what a suggestion is: where it came from, what to check in it, the conversations it
// was written from and the runs that wrote them; never another workspace's.
func TestTheExportCarriesSuggestionsAndTheirRuns(t *testing.T) {
	desk := newSuggestionDesk(t)
	p := desk.suggested(t)
	for _, token := range []string{desk.adminA, desk.adminB} {
		wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures/suggestions", map[string]any{"confirm": true, "estimate_micro_usd": 0}, token, nil),
			http.StatusCreated, "")
	}
	mine := desk.procedures(t, desk.adminA, "").Suggestion
	exported := request(t, desk.api, http.MethodGet, "/api/v1/export", nil, desk.adminA, nil)
	wantResponse(t, exported, http.StatusOK, "")
	files := unzip(t, exported.Body.Bytes())
	procedures, runs := string(files["ai-procedures.ndjson"]), string(files["ai-procedure-runs.ndjson"])
	for _, want := range []string{`"origin":"history"`, `"kind":"email"`, `"refunds@vendor.example"`, `"confirmed_at":null`,
		`"source_conversation_ids":["` + p.SourceConversations[0].ConversationID + `"]`} {
		if !strings.Contains(procedures, want) {
			t.Fatalf("procedures lack %s: %s", want, procedures)
		}
	}
	if strings.Count(runs, "\n") != 1 || !strings.Contains(runs, `"id":"`+mine.ID+`"`) || !strings.Contains(runs, `"state":"too_few"`) {
		t.Fatalf("runs = %s", runs)
	}
}

// Who may change AI settings but not read conversations sees no subject in any answer about a
// suggestion: not the list's, and not one of a change or a restore.
func TestNoAnswerAboutASuggestionShowsSubjectsWithoutConversationsRead(t *testing.T) {
	desk := newSuggestionDesk(t)
	p := desk.suggested(t)
	kbCall(t, desk.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "AI keepers",
		"permissions": []string{"ai_assist:read", "ai_settings:read", "ai_settings:update"}}, desk.adminA, http.StatusCreated, nil)
	var invited struct {
		URL string `json:"url"`
	}
	kbCall(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "keeper@suggest-a.example.com", "roles": []string{"AI keepers"}},
		desk.adminA, http.StatusCreated, &invited)
	var session struct {
		Token string `json:"token"`
	}
	decode(t, request(t, desk.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, invited.URL)}, "", nil), &session)
	path := "/api/v1/ai/procedures/" + p.ID
	hidden := func(what string, response *httptest.ResponseRecorder, status int) {
		t.Helper()
		if response.Code != status || !strings.Contains(response.Body.String(), "source_conversations") || strings.Contains(response.Body.String(), "Secret refund subject") {
			t.Fatalf("%s: %d %s", what, response.Code, response.Body)
		}
	}
	at := func(p ai.Procedure) string { return p.UpdatedAt.Format(time.RFC3339Nano) }
	hidden("change", desk.change(t, session.Token, p, map[string]any{"steps": "Read the order."}), http.StatusOK)
	p = desk.get(t, desk.adminA, p.ID)
	hidden("restore a version", postWithKey(t, desk.api, session.Token, path+"/versions/1/restore", "keeper-version-1", map[string]any{"updated_at": at(p)}), http.StatusOK)
	p = desk.get(t, desk.adminA, p.ID)
	wantResponse(t, request(t, desk.api, http.MethodDelete, path+"?updated_at="+url.QueryEscape(at(p)), nil, session.Token, nil), http.StatusNoContent, "")
	p = desk.get(t, desk.adminA, p.ID)
	hidden("restore from the trash", postWithKey(t, desk.api, session.Token, path+"/restore", "keeper-restore-1", map[string]any{"updated_at": at(p)}), http.StatusOK)
}

func TestSuggestionsAreRefusedWithoutRoomForAProcedure(t *testing.T) {
	desk := newSuggestionDesk(t)
	if _, err := desk.pool.Exec(context.Background(), `INSERT INTO ai_procedures(workspace_id,name,use_when,steps)
		SELECT $1,'Kind '||n,'u','s' FROM generate_series(1,50) n`, desk.workspaceA); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.pool.Exec(context.Background(), `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Jo','jo@customer.example') RETURNING id),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,id,'Solved '||g,'resolved' FROM k, generate_series(1,25) g RETURNING id)
		INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,id,'incoming','Help',now()-interval '2 days' FROM c
			UNION ALL SELECT $1,id,'outgoing','Done',now()-interval '1 day' FROM c`, desk.workspaceA); err != nil {
		t.Fatal(err)
	}
	var estimate ai.SuggestionEstimate
	decode(t, request(t, desk.api, http.MethodGet, "/api/v1/ai/procedures/suggestions/estimate", nil, desk.adminA, nil), &estimate)
	wantResponse(t, postWithKey(t, desk.api, desk.adminA, "/api/v1/ai/procedures/suggestions", "no-room-run-1",
		map[string]any{"confirm": true, "estimate_micro_usd": estimate.EstimateMicroUSD}), http.StatusConflict, "procedure_limit")
}
