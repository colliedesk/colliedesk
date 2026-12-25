package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
)

type procedureDesk struct {
	lookupDesk
	// agentA answers customers in workspace A: reads procedures, does not set them up.
	agentA string
}

func newProcedureDesk(t *testing.T) procedureDesk {
	t.Helper()
	desk := newLookupDesk(t)
	agent := joinAsAgent(t, desk.api, desk.adminA, "agent@lookup-a.example.com")
	return procedureDesk{lookupDesk: desk, agentA: agent}
}

func procedureBody(name string, tools ...ai.ProcedureToolRef) map[string]any {
	body := map[string]any{"name": name, "use_when": "The customer asks about " + name + ".",
		"steps": "Check the plan, then answer.", "hand_off_when": "The customer asks for money back."}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	return body
}

func (d procedureDesk) procedure(t *testing.T, response *httptest.ResponseRecorder, status int) ai.Procedure {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status %d, want %d: %s", response.Code, status, response.Body.String())
	}
	var procedure ai.Procedure
	decode(t, response, &procedure)
	return procedure
}

func (d procedureDesk) createProcedure(t *testing.T, token, name string, tools ...ai.ProcedureToolRef) ai.Procedure {
	t.Helper()
	return d.procedure(t, request(t, d.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody(name, tools...), token, nil), http.StatusCreated)
}

func (d procedureDesk) change(t *testing.T, token string, p ai.Procedure, fields map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"updated_at": p.UpdatedAt}
	for key, value := range fields {
		body[key] = value
	}
	return request(t, d.api, http.MethodPatch, "/api/v1/ai/procedures/"+p.ID, body, token, nil)
}

func (d procedureDesk) patched(t *testing.T, p ai.Procedure, fields map[string]any) ai.Procedure {
	t.Helper()
	return d.procedure(t, d.change(t, d.adminA, p, fields), http.StatusOK)
}

func (d procedureDesk) get(t *testing.T, token, id string) ai.Procedure {
	t.Helper()
	return d.procedure(t, request(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+id, nil, token, nil), http.StatusOK)
}

func (d procedureDesk) procedures(t *testing.T, token, query string) ai.ProcedureList {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/procedures"+query, nil, token, nil)
	wantResponse(t, response, http.StatusOK, "")
	var list ai.ProcedureList
	decode(t, response, &list)
	return list
}

func (d procedureDesk) versions(t *testing.T, id string) []ai.ProcedureVersion {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/procedures/"+id+"/versions", nil, d.adminA, nil)
	wantResponse(t, response, http.StatusOK, "")
	var page struct {
		Items []ai.ProcedureVersion `json:"items"`
	}
	decode(t, response, &page)
	return page.Items
}

func (d procedureDesk) trash(t *testing.T, p ai.Procedure) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodDelete, "/api/v1/ai/procedures/"+p.ID+"?updated_at="+url.QueryEscape(p.UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00")), nil, d.adminA, nil)
}

func (d procedureDesk) undelete(t *testing.T, id string, updatedAt any) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodPost, "/api/v1/ai/procedures/"+id+"/restore", map[string]any{"updated_at": updatedAt}, d.adminA, nil)
}

func TestAProcedureIsVersionedAndEditsWaitUntilMadeLive(t *testing.T) {
	desk := newProcedureDesk(t)
	made := desk.createProcedure(t, desk.adminA, "Refunds")
	if made.Version != 1 || made.LiveVersion != nil || made.Name != "Refunds" || made.LastChange == nil || made.LastChange.Kind != "create" {
		t.Fatalf("a new procedure = %+v", made)
	}

	live := desk.patched(t, made, map[string]any{"live": true})
	if live.LiveVersion == nil || *live.LiveVersion != 1 || live.Version != 1 {
		t.Fatalf("made live = %+v", live)
	}
	edited := desk.patched(t, live, map[string]any{"steps": "Ask for the order number."})
	if edited.Version != 2 || edited.LiveVersion == nil || *edited.LiveVersion != 1 {
		t.Fatalf("an edit changed what runs: %+v", edited)
	}
	wantResponse(t, desk.change(t, desk.adminA, live, map[string]any{"name": "Stale"}), http.StatusConflict, "changed_elsewhere")

	promoted := desk.patched(t, edited, map[string]any{"live": true, "steps": "Ask for the order number, then check."})
	if promoted.Version != 3 || *promoted.LiveVersion != 3 {
		t.Fatalf("live follows the newest version after the change: %+v", promoted)
	}
	off := desk.patched(t, promoted, map[string]any{"live": false})
	if off.LiveVersion != nil || off.Version != 3 {
		t.Fatalf("turned off = %+v", off)
	}

	versions := desk.versions(t, made.ID)
	if len(versions) != 3 || versions[0].Version != 3 || versions[2].Steps != "Check the plan, then answer." {
		t.Fatalf("history = %+v", versions)
	}
	response := request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures/"+made.ID+"/versions/1/restore",
		map[string]any{"updated_at": off.UpdatedAt}, desk.adminA, nil)
	restored := desk.procedure(t, response, http.StatusOK)
	if restored.Version != 4 || restored.Steps != "Check the plan, then answer." || restored.LiveVersion != nil ||
		restored.LastChange.Kind != "restore" || *restored.LastChange.RestoredFromVersion != 1 {
		t.Fatalf("restored = %+v", restored)
	}
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures/"+made.ID+"/versions/9/restore",
		map[string]any{"updated_at": restored.UpdatedAt}, desk.adminA, nil), http.StatusNotFound, "not_found")

	var settings ai.Settings
	decode(t, request(t, desk.api, http.MethodGet, "/api/v1/ai", nil, desk.adminA, nil), &settings)
	kinds := []string{}
	for _, event := range settings.Events {
		if strings.HasPrefix(event.Kind, "procedure_") {
			kinds = append(kinds, event.Kind)
			var detail map[string]any
			if err := json.Unmarshal(event.Detail, &detail); err != nil || detail["name"] != "Refunds" {
				t.Fatalf("event detail %s", event.Detail)
			}
		}
	}
	// Newest first: off, made live at version 3, made live at version 1.
	if strings.Join(kinds, " ") != "procedure_off procedure_live procedure_live" {
		t.Fatalf("history of turning on and off = %v", kinds)
	}
}

func TestADeletedProcedureStopsAndComesBackNotLive(t *testing.T) {
	desk := newProcedureDesk(t)
	p := desk.createProcedure(t, desk.adminA, "Shipping")
	p = desk.patched(t, p, map[string]any{"live": true})
	stale := p
	stale.UpdatedAt = stale.UpdatedAt.Add(-1)
	wantResponse(t, desk.trash(t, stale), http.StatusConflict, "changed_elsewhere")
	if response := desk.trash(t, p); response.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", response.Code, response.Body.String())
	}
	if items := desk.procedures(t, desk.adminA, "").Items; len(items) != 0 {
		t.Fatalf("a deleted procedure is listed: %+v", items)
	}
	trashed := desk.procedures(t, desk.adminA, "?trash=true").Items
	if len(trashed) != 1 || trashed[0].LiveVersion != nil || trashed[0].DeletedAt == nil || trashed[0].PurgesAt == nil {
		t.Fatalf("trash = %+v", trashed)
	}
	if got := desk.get(t, desk.adminA, p.ID); got.DeletedAt == nil {
		t.Fatal("a trashed procedure reads as live")
	}
	wantResponse(t, desk.change(t, desk.adminA, trashed[0], map[string]any{"name": "No"}), http.StatusNotFound, "not_found")

	// Its name is free while it is in the trash; restoring then collides.
	desk.createProcedure(t, desk.adminA, "shipping")
	wantResponse(t, desk.undelete(t, p.ID, trashed[0].UpdatedAt), http.StatusConflict, "procedure_name_taken")
	other := desk.procedures(t, desk.adminA, "").Items[0]
	if response := desk.trash(t, other); response.Code != http.StatusNoContent {
		t.Fatalf("delete the other: %d %s", response.Code, response.Body.String())
	}
	back := desk.procedure(t, desk.undelete(t, p.ID, trashed[0].UpdatedAt), http.StatusOK)
	if back.DeletedAt != nil || back.LiveVersion != nil || back.LastChange.Kind != "undelete" {
		t.Fatalf("restored from the trash = %+v", back)
	}
	wantResponse(t, desk.undelete(t, p.ID, back.UpdatedAt), http.StatusNotFound, "not_found")
}

func TestProcedureNamesAndLimits(t *testing.T) {
	desk := newProcedureDesk(t)
	first := desk.createProcedure(t, desk.adminA, "Kind 01")
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("kind 01"), desk.adminA, nil),
		http.StatusConflict, "procedure_name_taken")
	for _, bad := range []map[string]any{
		{"name": "", "use_when": "x", "steps": "y"},
		{"name": strings.Repeat("n", 81), "use_when": "x", "steps": "y"},
		{"name": "ok", "use_when": "", "steps": "y"},
		{"name": "ok", "use_when": strings.Repeat("u", 301), "steps": "y"},
		{"name": "ok", "use_when": "x", "steps": ""},
		{"name": "ok", "use_when": "x", "steps": strings.Repeat("s", 8001)},
		{"name": "ok", "use_when": "x", "steps": "y", "hand_off_when": strings.Repeat("h", 1001)},
		{"name": "ok", "use_when": "x", "steps": "y", "surprise": true},
	} {
		wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures", bad, desk.adminA, nil), http.StatusBadRequest, "invalid_request")
	}

	made := []ai.Procedure{first}
	for i := 2; i <= 50; i++ {
		made = append(made, desk.createProcedure(t, desk.adminA, fmt.Sprintf("Kind %02d", i)))
	}
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("One more"), desk.adminA, nil),
		http.StatusConflict, "procedure_limit")
	// The trash does not count: trashing one makes room, and bringing it back needs room again.
	full := func(response *httptest.ResponseRecorder) {
		t.Helper()
		wantResponse(t, response, http.StatusConflict, "procedure_limit")
		if !strings.Contains(response.Body.String(), "to the trash first") {
			t.Fatalf("the refusal does not say what to do: %s", response.Body.String())
		}
	}
	wantResponse(t, desk.trash(t, made[49]), http.StatusNoContent, "")
	made[49] = desk.createProcedure(t, desk.adminA, "One more")
	trashed := desk.procedures(t, desk.adminA, "?trash=true").Items[0]
	full(desk.undelete(t, trashed.ID, trashed.UpdatedAt))
	wantResponse(t, desk.trash(t, made[48]), http.StatusNoContent, "")
	made[48] = desk.procedure(t, desk.undelete(t, trashed.ID, trashed.UpdatedAt), http.StatusOK)
	for i := 0; i < 20; i++ {
		desk.patched(t, made[i], map[string]any{"live": true})
	}
	wantResponse(t, desk.change(t, desk.adminA, made[20], map[string]any{"live": true}), http.StatusConflict, "procedure_live_limit")
	// An edit that stays not live is fine, and so is making a live one live again.
	live := desk.get(t, desk.adminA, made[0].ID)
	desk.patched(t, live, map[string]any{"live": true})
	list := desk.procedures(t, desk.adminA, "")
	if len(list.Items) != 50 || list.Limit != 50 || list.LiveLimit != 20 || list.Items[0].Name != "Kind 01" {
		t.Fatalf("list = %d items, limit %d/%d", len(list.Items), list.Limit, list.LiveLimit)
	}
}

func TestAProcedureMayUseOnlyAllowedToolsAndShowsOnesTurnedOff(t *testing.T) {
	desk := newProcedureDesk(t)
	server := desk.add(t, desk.adminA, "Billing")
	ref := ai.ProcedureToolRef{ServerID: server.ID, Tool: "get_subscription"}

	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("Refunds", ref), desk.adminA, nil),
		http.StatusBadRequest, "invalid_request")
	wantResponse(t, desk.patch(t, server.ID, map[string]any{"tools": []any{bound(server.tool(t, "get_subscription"))}}), http.StatusOK, "")
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures",
		procedureBody("Refunds", ai.ProcedureToolRef{ServerID: server.ID, Tool: "cancel_subscription"}), desk.adminA, nil), http.StatusBadRequest, "invalid_request")

	p := desk.createProcedure(t, desk.adminA, "Refunds", ref)
	if len(p.Tools) != 1 || !p.Tools[0].Available || p.Tools[0].ServerLabel != "Billing" || p.Tools[0].UnavailableReason != nil {
		t.Fatalf("tools = %+v", p.Tools)
	}
	reason := func() string {
		tools := desk.get(t, desk.adminA, p.ID).Tools
		if len(tools) != 1 || tools[0].Available || tools[0].UnavailableReason == nil {
			t.Fatalf("tools = %+v", tools)
		}
		return *tools[0].UnavailableReason
	}
	wantResponse(t, desk.patch(t, server.ID, map[string]any{"tools": []any{}}), http.StatusOK, "")
	if got := reason(); got != "tool_off" {
		t.Fatalf("turned off: %q", got)
	}
	wantResponse(t, desk.patch(t, server.ID, map[string]any{"enabled": false}), http.StatusOK, "")
	if got := reason(); got != "server_off" {
		t.Fatalf("server off: %q", got)
	}
	if response := request(t, desk.api, http.MethodDelete, "/api/v1/ai/lookup-servers/"+server.ID, nil, desk.adminA, nil); response.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", response.Code)
	}
	if got := reason(); got != "server_removed" {
		t.Fatalf("server removed: %q", got)
	}
	// Still saved with the tool it had, and it may keep it while other tools are added or taken out:
	// only a tool it does not have yet must be usable.
	kept := desk.patched(t, desk.get(t, desk.adminA, p.ID), map[string]any{"name": "Refunds 2"})
	if len(kept.Tools) != 1 {
		t.Fatalf("a rename dropped the tool: %+v", kept.Tools)
	}
	other := desk.add(t, desk.adminA, "CRM")
	wantResponse(t, desk.patch(t, other.ID, map[string]any{"tools": []any{bound(other.tool(t, "get_subscription"))}}), http.StatusOK, "")
	added := desk.patched(t, kept, map[string]any{"tools": []any{ref, ai.ProcedureToolRef{ServerID: other.ID, Tool: "get_subscription"}}})
	if len(added.Tools) != 2 || added.Tools[0].Available || !added.Tools[1].Available {
		t.Fatalf("tools = %+v", added.Tools)
	}
	dropped := desk.patched(t, added, map[string]any{"tools": []any{ai.ProcedureToolRef{ServerID: other.ID, Tool: "get_subscription"}}})
	wantResponse(t, desk.change(t, desk.adminA, dropped, map[string]any{"tools": []any{ref}}), http.StatusBadRequest, "invalid_request")
}

func TestProceduresNeverCrossWorkspaces(t *testing.T) {
	desk := newProcedureDesk(t)
	serverB := desk.add(t, desk.adminB, "Billing B")
	wantResponse(t, request(t, desk.api, http.MethodPatch, "/api/v1/ai/lookup-servers/"+serverB.ID,
		map[string]any{"tools": []any{bound(serverB.tool(t, "get_subscription"))}}, desk.adminB, nil), http.StatusOK, "")
	theirs := desk.createProcedure(t, desk.adminB, "B secret")

	path := "/api/v1/ai/procedures/" + theirs.ID
	for _, call := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, path, nil},
		{http.MethodPatch, path, map[string]any{"updated_at": theirs.UpdatedAt, "name": "taken over"}},
		{http.MethodPatch, path, map[string]any{"updated_at": theirs.UpdatedAt, "live": true}},
		{http.MethodDelete, path + "?updated_at=" + url.QueryEscape(theirs.UpdatedAt.Format("2006-01-02T15:04:05.999999999Z07:00")), nil},
		{http.MethodPost, path + "/restore", map[string]any{"updated_at": theirs.UpdatedAt}},
		{http.MethodGet, path + "/versions", nil},
		{http.MethodPost, path + "/versions/1/restore", map[string]any{"updated_at": theirs.UpdatedAt}},
		{http.MethodGet, path + "/drafts", nil},
	} {
		response := request(t, desk.api, call.method, call.path, call.body, desk.adminA, nil)
		wantResponse(t, response, http.StatusNotFound, "not_found")
		if strings.Contains(response.Body.String(), "B secret") {
			t.Fatalf("%s %s leaks the other workspace's name: %s", call.method, call.path, response.Body.String())
		}
	}
	// B's tool is no tool of workspace A.
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures",
		procedureBody("Mine", ai.ProcedureToolRef{ServerID: serverB.ID, Tool: "get_subscription"}), desk.adminA, nil),
		http.StatusBadRequest, "invalid_request")
	for _, query := range []string{"", "?trash=true"} {
		if body := request(t, desk.api, http.MethodGet, "/api/v1/ai/procedures"+query, nil, desk.adminA, nil).Body.String(); strings.Contains(body, "B secret") {
			t.Fatalf("A lists B's procedure: %s", body)
		}
	}
	if n := queryString(t, desk.pool, `SELECT name||' '||version||' '||COALESCE(live_version::text,'off')||' '||COALESCE(deleted_at::text,'') FROM ai_procedures WHERE id=$1`, theirs.ID); n != "B secret 1 off " {
		t.Fatalf("B's procedure changed: %q", n)
	}
}

func TestProceduresNeedTheirPermissions(t *testing.T) {
	desk := newProcedureDesk(t)
	p := desk.createProcedure(t, desk.adminA, "Refunds")
	desk.get(t, desk.agentA, p.ID)
	desk.procedures(t, desk.agentA, "")
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/procedures", procedureBody("Mine"), desk.agentA, nil), http.StatusForbidden, "permission_missing")
	wantResponse(t, desk.change(t, desk.agentA, p, map[string]any{"live": true}), http.StatusForbidden, "permission_missing")
	send := issueToken(t, desk.api, desk.adminA, "send", "send").Token
	wantResponse(t, desk.change(t, send, p, map[string]any{"live": true}), http.StatusForbidden, "permission_missing")
	admin := issueToken(t, desk.api, desk.adminA, "admin", "admin").Token
	live := desk.procedure(t, desk.change(t, admin, p, map[string]any{"live": true}), http.StatusOK)
	if live.LastChange == nil || live.LastChange.Token != nil {
		t.Fatalf("turning on adds no version: %+v", live.LastChange)
	}
	byToken := desk.procedure(t, desk.change(t, admin, live, map[string]any{"name": "Refunds, please"}), http.StatusOK)
	if byToken.LastChange.Token == nil || byToken.LastChange.Token.Label != "admin" {
		t.Fatalf("an edit by a token names it: %+v", byToken.LastChange)
	}
}

func TestCreatingAProcedureTwiceWithOneKeyMakesOne(t *testing.T) {
	desk := newProcedureDesk(t)
	first := postWithKey(t, desk.api, desk.adminA, "/api/v1/ai/procedures", "proc-key-0001", procedureBody("Once"))
	second := postWithKey(t, desk.api, desk.adminA, "/api/v1/ai/procedures", "proc-key-0001", procedureBody("Once"))
	if first.Code != http.StatusCreated || second.Code != http.StatusOK {
		t.Fatalf("codes %d %d: %s", first.Code, second.Code, second.Body.String())
	}
	var a, b ai.Procedure
	decode(t, first, &a)
	decode(t, second, &b)
	if a.ID != b.ID || len(desk.procedures(t, desk.adminA, "").Items) != 1 {
		t.Fatal("a repeated create made a second procedure")
	}
}
