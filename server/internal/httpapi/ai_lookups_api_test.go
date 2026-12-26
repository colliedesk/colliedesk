package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/lookup/lookuptest"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/jackc/pgx/v5/pgxpool"
)

const lookupCanary = "lk-canary-DO-NOT-PRINT-7h2m"

type lookupTool struct {
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	ReadOnly         bool    `json:"read_only"`
	Fingerprint      string  `json:"fingerprint"`
	Allowed          bool    `json:"allowed"`
	CustomerArgument *string `json:"customer_argument"`
	AnyCustomer      bool    `json:"any_customer"`
	ChangedAt        *string `json:"changed_at"`
	BlockedReason    *string `json:"blocked_reason"`
}

type lookupServer struct {
	ID             string       `json:"id"`
	Label          string       `json:"label"`
	Enabled        bool         `json:"enabled"`
	CredentialHint *string      `json:"credential_hint"`
	CheckStatus    string       `json:"check_status"`
	CheckErrorCode *string      `json:"check_error_code"`
	Tools          []lookupTool `json:"tools"`
}

func (s lookupServer) tool(t *testing.T, name string) lookupTool {
	t.Helper()
	for _, tool := range s.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("no tool %s in %+v", name, s.Tools)
	return lookupTool{}
}

func (s lookupServer) names() []string {
	names := []string{}
	for _, tool := range s.Tools {
		names = append(names, tool.Name)
	}
	return names
}

type lookupList struct {
	Servers      []lookupServer `json:"servers"`
	ServerLimit  int            `json:"server_limit"`
	ToolLimit    int            `json:"tool_limit"`
	AllowedTools int            `json:"allowed_tools"`
}

type lookupDesk struct {
	api            http.Handler
	pool           *pgxpool.Pool
	adminA, adminB string
	workspaceA     string
	billing        *lookuptest.Server
}

// lookupConfig lets the desk reach the stand-in, which is on loopback.
func lookupConfig(private bool) func(*httpapi.Config) {
	return func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI = fakeAIConfig(&aiprovider.Fake{})
		config.AI.AllowPrivateBaseURLs = private
	}
}

func newLookupDesk(t *testing.T) lookupDesk {
	t.Helper()
	api, service, pool, _ := testAPIWithConfig(t, lookupConfig(true))
	desk := lookupDesk{api: api, pool: pool, billing: lookuptest.New(t, nil)}
	desk.adminA = createSession(t, api, service, "Lookup Desk A", "admin@lookup-a.example.com")
	desk.adminB = createSession(t, api, service, "Lookup Desk B", "admin@lookup-b.example.com")
	desk.workspaceA = workspaceID(t, api, desk.adminA)
	desk.billing.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true})
	desk.billing.Add(lookuptest.Tool{Name: "cancel_subscription"})
	return desk
}

func (d lookupDesk) server(t *testing.T, response *httptest.ResponseRecorder, status int) lookupServer {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status %d, want %d: %s", response.Code, status, response.Body.String())
	}
	var server lookupServer
	decode(t, response, &server)
	return server
}

func (d lookupDesk) add(t *testing.T, token, label string) lookupServer {
	t.Helper()
	return d.server(t, request(t, d.api, http.MethodPost, "/api/v1/ai/lookup-servers",
		map[string]any{"label": label, "url": d.billing.URL(), "auth_kind": "none"}, token, nil), http.StatusCreated)
}

func (d lookupDesk) patch(t *testing.T, id string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodPatch, "/api/v1/ai/lookup-servers/"+id, body, d.adminA, nil)
}

func (d lookupDesk) check(t *testing.T, id string) lookupServer {
	t.Helper()
	return d.server(t, request(t, d.api, http.MethodPost, "/api/v1/ai/lookup-servers/"+id+"/check", nil, d.adminA, nil), http.StatusOK)
}

func (d lookupDesk) list(t *testing.T, token string) lookupList {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/lookup-servers", nil, token, nil)
	wantResponse(t, response, http.StatusOK, "")
	var list lookupList
	decode(t, response, &list)
	return list
}

func bound(tool lookupTool) map[string]any {
	return map[string]any{"name": tool.Name, "fingerprint": tool.Fingerprint, "customer_argument": "email"}
}

func seen(tool lookupTool) map[string]any {
	return map[string]any{"name": tool.Name, "fingerprint": tool.Fingerprint}
}

func allow(tools ...map[string]any) map[string]any {
	return map[string]any{"tools": append([]map[string]any{}, tools...)}
}

// wantLookupError checks the code and, for a refused tool choice, which tool it names.
func wantLookupError(t *testing.T, response *httptest.ResponseRecorder, status int, code, tool string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Tool    string `json:"tool"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != status || body.Error.Code != code || body.Error.Tool != tool || body.Error.Message == "" {
		t.Fatalf("got %d %s, want %d %s naming %q", response.Code, response.Body.String(), status, code, tool)
	}
}

func TestAddingAServerSavesNothingWhenItsCheckFails(t *testing.T) {
	desk := newLookupDesk(t)
	input := map[string]any{"label": "Billing", "url": desk.billing.URL(), "auth_kind": "bearer", "credential": lookupCanary}
	post := func(body map[string]any, key string) *httptest.ResponseRecorder {
		req := newRequest(t, http.MethodPost, "/api/v1/ai/lookup-servers", body, desk.adminA, nil)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		return serve(desk.api, req)
	}
	for status, code := range map[int]string{http.StatusInternalServerError: "unreachable", http.StatusUnauthorized: "auth"} {
		desk.billing.Fail(status)
		response := post(input, "")
		wantResponse(t, response, http.StatusUnprocessableEntity, "lookup_check_failed")
		if !strings.Contains(response.Body.String(), `"check_error_code":"`+code+`"`) || strings.Contains(response.Body.String(), lookupCanary) {
			t.Fatalf("HTTP %d: %s", status, response.Body.String())
		}
	}
	if n := queryString(t, desk.pool, `SELECT (SELECT count(*) FROM ai_lookup_servers)::text || (SELECT count(*) FROM ai_settings_events)::text`); n != "00" {
		t.Fatalf("a failed check saved something: %s", n)
	}
	desk.billing.Fail(0)
	added := desk.server(t, post(input, "add-billing"), http.StatusCreated)
	if added.CheckStatus != "ok" || !added.Enabled || added.CredentialHint == nil || *added.CredentialHint != "7h2m" {
		t.Fatalf("added = %+v", added)
	}
	read, write := added.tool(t, "get_subscription"), added.tool(t, "cancel_subscription")
	if read.Allowed || !read.ReadOnly || read.BlockedReason != nil || read.Fingerprint == "" || write.Allowed || write.BlockedReason == nil || *write.BlockedReason != "not_read_only" {
		t.Fatalf("tools = %+v", added.Tools)
	}
	desk.billing.WaitClosed(t)
	requests, _ := desk.billing.Requests()
	if last := requests[len(requests)-1].Header.Get("Authorization"); last != "Bearer "+lookupCanary {
		t.Fatalf("Authorization = %q", last)
	}
	again := desk.server(t, post(input, "add-billing"), http.StatusOK)
	if after, _ := desk.billing.Requests(); again.ID != added.ID || len(after) != len(requests) {
		t.Fatalf("a repeat added %s (was %s) after %d requests", again.ID, added.ID, len(after)-len(requests))
	}
	wantResponse(t, post(input, ""), http.StatusConflict, "lookup_server_name_taken")
	for i := range 4 {
		desk.add(t, desk.adminA, "Server "+strconv.Itoa(i))
	}
	wantResponse(t, post(map[string]any{"label": "Sixth", "url": desk.billing.URL(), "auth_kind": "none"}, ""), http.StatusConflict, "lookup_server_limit")

	for name, bad := range map[string]map[string]any{
		"no name":           {"label": " ", "url": desk.billing.URL(), "auth_kind": "none"},
		"bearer without":    {"label": "x", "url": desk.billing.URL(), "auth_kind": "bearer"},
		"none with":         {"label": "x", "url": desk.billing.URL(), "auth_kind": "none", "credential": "k"},
		"header without":    {"label": "x", "url": desk.billing.URL(), "auth_kind": "header", "credential": "k"},
		"Host header":       {"label": "x", "url": desk.billing.URL(), "auth_kind": "header", "header_name": "Host", "credential": "k"},
		"Content header":    {"label": "x", "url": desk.billing.URL(), "auth_kind": "header", "header_name": "content-type", "credential": "k"},
		"Mcp header":        {"label": "x", "url": desk.billing.URL(), "auth_kind": "header", "header_name": "Mcp-Session-Id", "credential": "k"},
		"not a header name": {"label": "x", "url": desk.billing.URL(), "auth_kind": "header", "header_name": "X Key", "credential": "k"},
		"control character": {"label": "x", "url": desk.billing.URL(), "auth_kind": "bearer", "credential": "k\r\nHost: evil"},
		"no such kind":      {"label": "x", "url": desk.billing.URL(), "auth_kind": "basic"},
	} {
		if response := post(bad, ""); response.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, response.Code, response.Body.String())
		}
	}
	events := queryString(t, desk.pool, `SELECT string_agg(kind || detail::text, ' ' ORDER BY seq) FROM ai_settings_events`)
	stored := queryString(t, desk.pool, `SELECT count(*)::text FROM ai_lookup_servers WHERE position($1::bytea in sealed_credential) > 0`, []byte(lookupCanary))
	listed := request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-servers", nil, desk.adminA, nil).Body.String()
	if !strings.HasPrefix(events, `lookup_server_added{"label": "Billing"}`) || strings.Contains(events, lookupCanary) || stored != "0" || strings.Contains(listed, lookupCanary) {
		t.Fatalf("events %s, stored in clear %s", events, stored)
	}
	if list := desk.list(t, desk.adminA); len(list.Servers) != 5 || list.ServerLimit != 5 || list.ToolLimit != 10 || list.AllowedTools != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestOnlyReadOnlyToolsCanBeAllowed(t *testing.T) {
	desk := newLookupDesk(t)
	integer := map[string]any{"type": "object", "properties": map[string]any{"account": map[string]any{"type": "integer"}}}
	either := map[string]any{"type": "object", "properties": map[string]any{"email": map[string]any{"type": "string"}},
		"anyOf": []any{map[string]any{"required": []any{"email"}}}}
	desk.billing.Add(lookuptest.Tool{Name: "get_account", ReadOnly: true, Schema: integer})
	desk.billing.Add(lookuptest.Tool{Name: "get_either", ReadOnly: true, Schema: either})
	added := desk.add(t, desk.adminA, "Billing")
	if reason := added.tool(t, "get_either").BlockedReason; reason == nil || *reason != "schema_unsupported" {
		t.Fatalf("get_either: %+v", added.tool(t, "get_either"))
	}
	read := added.tool(t, "get_subscription")
	neither := map[string]any{"name": read.Name, "fingerprint": read.Fingerprint}
	unknownField := map[string]any{"name": read.Name, "fingerprint": read.Fingerprint, "customer_argument": "address"}
	number := added.tool(t, "get_account")
	for name, choice := range map[string]map[string]any{
		"not read-only": bound(added.tool(t, "cancel_subscription")), "no choice": neither, "no such argument": unknownField,
		"not a string": {"name": number.Name, "fingerprint": number.Fingerprint, "customer_argument": "account"},
		"unsupported":  bound(added.tool(t, "get_either")),
	} {
		t.Run(name, func(t *testing.T) {
			// A good choice beside a refused one changes nothing either.
			body := allow(choice)
			if choice["name"] != read.Name {
				body = allow(bound(read), choice)
			}
			wantLookupError(t, desk.patch(t, added.ID, body), http.StatusBadRequest, "invalid_request", choice["name"].(string))
		})
	}
	wantResponse(t, desk.patch(t, added.ID, allow(bound(read), bound(read))), http.StatusBadRequest, "invalid_request")
	if list := desk.list(t, desk.adminA); list.AllowedTools != 0 {
		t.Fatalf("a refused change allowed %d", list.AllowedTools)
	}
	changed := desk.server(t, desk.patch(t, added.ID, allow(bound(read),
		map[string]any{"name": number.Name, "fingerprint": number.Fingerprint, "any_customer": true})), http.StatusOK)
	got, anyone := changed.tool(t, "get_subscription"), changed.tool(t, "get_account")
	if !got.Allowed || got.CustomerArgument == nil || *got.CustomerArgument != "email" || got.AnyCustomer || !anyone.Allowed || !anyone.AnyCustomer || anyone.CustomerArgument != nil {
		t.Fatalf("allowed = %+v %+v", got, anyone)
	}
	if list := desk.list(t, desk.adminA); list.AllowedTools != 2 {
		t.Fatalf("allowed tools = %d", list.AllowedTools)
	}
	off := desk.server(t, desk.patch(t, added.ID, allow()), http.StatusOK)
	if off.tool(t, "get_subscription").Allowed || off.tool(t, "get_account").Allowed {
		t.Fatal("an empty list leaves tools allowed")
	}
	if events := queryString(t, desk.pool, `SELECT string_agg(detail::text, ' ' ORDER BY seq) FROM ai_settings_events WHERE kind='lookup_tools_changed'`); events !=
		`{"label": "Billing", "allowed": ["get_account", "get_subscription"], "stopped": []} {"label": "Billing", "allowed": [], "stopped": ["get_account", "get_subscription"]}` {
		t.Fatalf("events = %s", events)
	}

	// Ten allowed tools in the workspace, over every server.
	for i := range 10 {
		desk.billing.Add(lookuptest.Tool{Name: "get_" + strconv.Itoa(i), ReadOnly: true})
	}
	second := desk.add(t, desk.adminA, "Second")
	var ten []map[string]any
	for i := range 10 {
		ten = append(ten, bound(second.tool(t, "get_"+strconv.Itoa(i))))
	}
	desk.server(t, desk.patch(t, second.ID, allow(ten...)), http.StatusOK)
	wantResponse(t, desk.patch(t, added.ID, allow(bound(read))), http.StatusConflict, "lookup_tool_limit")
}

func TestAllowingAToolNeedsTheOneThatWasRead(t *testing.T) {
	desk := newLookupDesk(t)
	desk.billing.Add(lookuptest.Tool{Name: "get_orders", ReadOnly: true})
	desk.billing.Add(lookuptest.Tool{Name: "get_unused", ReadOnly: true})
	added := desk.add(t, desk.adminA, "Billing")
	sub, orders := added.tool(t, "get_subscription"), added.tool(t, "get_orders")
	stale := bound(sub)
	stale["fingerprint"] = orders.Fingerprint
	wantLookupError(t, desk.patch(t, added.ID, allow(stale)), http.StatusConflict, "lookup_tool_changed", "get_subscription")
	wantLookupError(t, desk.patch(t, added.ID, allow(map[string]any{"name": "get_nothing", "fingerprint": "x", "any_customer": true})),
		http.StatusConflict, "lookup_tool_changed", "get_nothing")
	desk.server(t, desk.patch(t, added.ID, allow(bound(sub), bound(orders))), http.StatusOK)

	desk.billing.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Description: "Also emails the customer"})
	desk.billing.Remove("get_orders", "get_unused")
	checked := desk.check(t, added.ID)
	changed, gone := checked.tool(t, "get_subscription"), checked.tool(t, "get_orders")
	if changed.Allowed || changed.ChangedAt == nil || changed.Description != "Also emails the customer" || changed.Fingerprint == sub.Fingerprint {
		t.Fatalf("changed = %+v", changed)
	}
	if gone.Allowed || gone.ChangedAt == nil || gone.BlockedReason == nil || *gone.BlockedReason != "not_offered" {
		t.Fatalf("gone = %+v", gone)
	}
	// Changed tools come first; one that vanished and was never allowed is forgotten.
	if names := checked.names(); strings.Join(names, " ") != "get_orders get_subscription cancel_subscription" {
		t.Fatalf("tools = %v", names)
	}
	wantLookupError(t, desk.patch(t, added.ID, allow(bound(sub))), http.StatusConflict, "lookup_tool_changed", "get_subscription")
	wantLookupError(t, desk.patch(t, added.ID, allow(bound(gone))), http.StatusConflict, "lookup_tool_changed", "get_orders")

	// A warning goes only for what the person saw.
	kept := desk.server(t, desk.patch(t, added.ID, map[string]any{"label": "Billing 2", "tools": []any{}}), http.StatusOK)
	if kept.tool(t, "get_subscription").ChangedAt == nil || kept.tool(t, "get_orders").ChangedAt == nil {
		t.Fatalf("an unseen warning was cleared: %+v", kept.Tools)
	}
	wantLookupError(t, desk.patch(t, added.ID, map[string]any{"reviewed": []any{seen(gone), seen(sub)}}), http.StatusConflict, "lookup_tool_changed", "get_subscription")
	if now := desk.list(t, desk.adminA).Servers[0]; len(now.Tools) != 3 || now.tool(t, "get_orders").ChangedAt == nil {
		t.Fatalf("a refused review changed something: %+v", now.Tools)
	}
	reviewed := desk.server(t, desk.patch(t, added.ID, map[string]any{"reviewed": []any{seen(gone), seen(changed)}}), http.StatusOK)
	if names := reviewed.names(); strings.Join(names, " ") != "cancel_subscription get_subscription" ||
		reviewed.tool(t, "get_subscription").ChangedAt != nil || reviewed.tool(t, "get_subscription").Allowed {
		t.Fatalf("after review: %+v", reviewed.Tools)
	}
	again := desk.server(t, desk.patch(t, added.ID, allow(bound(changed))), http.StatusOK)
	if got := again.tool(t, "get_subscription"); !got.Allowed || got.ChangedAt != nil {
		t.Fatalf("allowed again = %+v", got)
	}

	// A tool that comes back is one to allow again.
	desk.billing.Remove("get_subscription")
	desk.check(t, added.ID)
	desk.billing.Add(lookuptest.Tool{Name: "get_subscription", ReadOnly: true, Description: "Also emails the customer"})
	back := desk.check(t, added.ID).tool(t, "get_subscription")
	if back.Allowed || back.ChangedAt == nil || back.BlockedReason != nil {
		t.Fatalf("back = %+v", back)
	}
	reasons := queryString(t, desk.pool, `SELECT string_agg((detail->>'reason') || ':' || (detail->'stopped'->>0), ' ' ORDER BY seq)
		FROM ai_settings_events WHERE kind='lookup_tools_changed' AND detail ? 'reason'`)
	if reasons != "changed:get_subscription not_offered:get_orders not_offered:get_subscription" {
		t.Fatalf("reasons = %s", reasons)
	}
}

func TestCheckingAServerRecordsWhatItFound(t *testing.T) {
	desk := newLookupDesk(t)
	added := desk.add(t, desk.adminA, "Billing")
	desk.server(t, desk.patch(t, added.ID, allow(bound(added.tool(t, "get_subscription")))), http.StatusOK)
	desk.billing.Fail(http.StatusServiceUnavailable)
	failing := desk.check(t, added.ID)
	if failing.CheckStatus != "failing" || failing.CheckErrorCode == nil || *failing.CheckErrorCode != "unreachable" || !failing.tool(t, "get_subscription").Allowed {
		t.Fatalf("failing = %+v", failing)
	}
	desk.billing.Fail(0)
	if ok := desk.check(t, added.ID); ok.CheckStatus != "ok" || ok.CheckErrorCode != nil || !ok.tool(t, "get_subscription").Allowed {
		t.Fatalf("ok = %+v", ok)
	}
	off := desk.server(t, desk.patch(t, added.ID, map[string]any{"enabled": false, "label": "Old billing"}), http.StatusOK)
	if off.Enabled || off.Label != "Old billing" || !off.tool(t, "get_subscription").Allowed {
		t.Fatalf("off = %+v", off)
	}
	if detail := queryString(t, desk.pool, `SELECT detail::text FROM ai_settings_events WHERE kind='lookup_server_changed'`); detail !=
		`{"to": {"label": "Old billing", "enabled": false}, "from": {"label": "Billing", "enabled": true}, "label": "Old billing"}` {
		t.Fatalf("detail = %s", detail)
	}
}

func TestReplacingALookupCredentialChecksItFirst(t *testing.T) {
	desk := newLookupDesk(t)
	open := desk.add(t, desk.adminA, "Open")
	wantResponse(t, request(t, desk.api, http.MethodPut, "/api/v1/ai/lookup-servers/"+open.ID+"/credential", map[string]any{"credential": "k"}, desk.adminA, nil),
		http.StatusConflict, "lookup_no_credential")
	keyed := desk.server(t, request(t, desk.api, http.MethodPost, "/api/v1/ai/lookup-servers",
		map[string]any{"label": "Keyed", "url": desk.billing.URL(), "auth_kind": "header", "header_name": "X-Api-Key", "credential": "first-1111"}, desk.adminA, nil), http.StatusCreated)
	put := func(value string) *httptest.ResponseRecorder {
		return request(t, desk.api, http.MethodPut, "/api/v1/ai/lookup-servers/"+keyed.ID+"/credential", map[string]any{"credential": value}, desk.adminA, nil)
	}
	desk.billing.Fail(http.StatusForbidden)
	wantResponse(t, put("second-2222"), http.StatusUnprocessableEntity, "lookup_check_failed")
	desk.billing.Fail(0)
	desk.check(t, keyed.ID)
	desk.billing.WaitClosed(t)
	requests, _ := desk.billing.Requests()
	if got := requests[len(requests)-1].Header.Get("X-Api-Key"); got != "first-1111" {
		t.Fatalf("a failed replacement changed the credential to %q", got)
	}
	if replaced := desk.server(t, put(lookupCanary), http.StatusOK); replaced.CredentialHint == nil || *replaced.CredentialHint != "7h2m" {
		t.Fatalf("replaced = %+v", replaced)
	}
	desk.check(t, keyed.ID)
	desk.billing.WaitClosed(t)
	requests, _ = desk.billing.Requests()
	if got := requests[len(requests)-1].Header.Get("X-Api-Key"); got != lookupCanary {
		t.Fatalf("X-Api-Key = %q", got)
	}
	if detail := queryString(t, desk.pool, `SELECT detail::text FROM ai_settings_events WHERE kind='lookup_credential_changed'`); detail !=
		`{"label": "Keyed", "to_hint": "7h2m", "from_hint": "1111"}` {
		t.Fatalf("detail = %s", detail)
	}
}

func TestRemovingALookupServerKeepsItsLog(t *testing.T) {
	desk := newLookupDesk(t)
	added := desk.add(t, desk.adminA, "Billing")
	for i, status := range []string{"ok", "error", "ok"} {
		code := any(nil)
		if status == "error" {
			code = "timeout"
		}
		queryString(t, desk.pool, `INSERT INTO ai_lookup_calls(workspace_id,server_id,server_label,tool,any_customer,sent,automatic,status,error_code,started_at,finished_at,latency_ms)
			VALUES($1,$2,'Billing',$3,false,true,false,$4,$5,now()-make_interval(mins=>10-$6::int),now(),12) RETURNING id::text`,
			desk.workspaceA, added.ID, "tool_"+strconv.Itoa(i), status, code, i)
	}
	if stats := request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-servers", nil, desk.adminA, nil).Body.String(); !strings.Contains(stats, `"calls_30d":3,"failed_30d":1`) {
		t.Fatalf("stats = %s", stats)
	}
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/ai/lookup-servers/"+added.ID, nil, desk.adminA, nil), http.StatusNoContent, "")
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/ai/lookup-servers/"+added.ID, nil, desk.adminA, nil), http.StatusNotFound, "not_found")
	if n := queryString(t, desk.pool, `SELECT (SELECT count(*) FROM ai_lookup_servers)::text || (SELECT count(*) FROM ai_lookup_tools)::text || (SELECT count(*) FROM ai_settings_events WHERE kind='lookup_server_removed')::text`); n != "001" {
		t.Fatalf("after removing: %s", n)
	}
	type page struct {
		Items []struct {
			ID             string  `json:"id"`
			ServerLabel    string  `json:"server_label"`
			Tool           string  `json:"tool"`
			ErrorCode      *string `json:"error_code"`
			ConversationID *string `json:"conversation_id"`
		} `json:"items"`
		NextBefore *string `json:"next_before"`
	}
	read := func(query string) page {
		response := request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-calls"+query, nil, desk.adminA, nil)
		wantResponse(t, response, http.StatusOK, "")
		var got page
		decode(t, response, &got)
		return got
	}
	first := read("?limit=2")
	if len(first.Items) != 2 || first.Items[0].Tool != "tool_2" || first.Items[1].Tool != "tool_1" || first.NextBefore == nil || *first.NextBefore != first.Items[1].ID {
		t.Fatalf("first = %+v", first)
	}
	if rest := read("?limit=2&before=" + *first.NextBefore); len(rest.Items) != 1 || rest.Items[0].Tool != "tool_0" || rest.NextBefore != nil || rest.Items[0].ServerLabel != "Billing" {
		t.Fatalf("rest = %+v", rest)
	}
	for _, query := range []string{"?limit=51", "?limit=0", "?before=nope"} {
		wantResponse(t, request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-calls"+query, nil, desk.adminA, nil), http.StatusBadRequest, "invalid_request")
	}
}

func TestLookupServersNeverCrossWorkspaces(t *testing.T) {
	desk := newLookupDesk(t)
	other := desk.add(t, desk.adminB, "B billing")
	call := queryString(t, desk.pool, `INSERT INTO ai_lookup_calls(workspace_id,server_id,server_label,tool,any_customer,sent,automatic,status,started_at,finished_at)
		SELECT workspace_id,id,label,'get_subscription',false,true,false,'ok',now(),now() FROM ai_lookup_servers RETURNING id::text`)
	desk.billing.WaitClosed(t)
	before, _ := desk.billing.Requests()
	path := "/api/v1/ai/lookup-servers/" + other.ID
	for _, attempt := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, path, map[string]any{"label": "taken over"}},
		{http.MethodPatch, path, allow(bound(other.tool(t, "get_subscription")))},
		{http.MethodPut, path + "/credential", map[string]any{"credential": "k"}},
		{http.MethodPost, path + "/check", nil},
		{http.MethodDelete, path, nil},
	} {
		wantResponse(t, request(t, desk.api, attempt.method, attempt.path, attempt.body, desk.adminA, nil), http.StatusNotFound, "not_found")
	}
	if list := desk.list(t, desk.adminA); len(list.Servers) != 0 || list.AllowedTools != 0 {
		t.Fatalf("A sees %+v", list)
	}
	for _, query := range []string{"", "?before=" + call} {
		if body := request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-calls"+query, nil, desk.adminA, nil).Body.String(); strings.TrimSpace(body) != `{"items":[],"next_before":null}` {
			t.Fatalf("A reads B's log%s: %s", query, body)
		}
	}
	// The same label in another workspace is free, and B's server is as it was, never dialled for A.
	if after, _ := desk.billing.Requests(); len(after) != len(before) {
		t.Fatal("A reached B's server")
	}
	desk.add(t, desk.adminA, "B billing")
	if list := desk.list(t, desk.adminB); len(list.Servers) != 1 || list.Servers[0].Label != "B billing" || list.Servers[0].tool(t, "get_subscription").Allowed {
		t.Fatalf("B = %+v", list)
	}
}

func TestLookupServerNeedsItsPermissions(t *testing.T) {
	desk := newLookupDesk(t)
	added := desk.add(t, desk.adminA, "Billing")
	agent := joinAsAgent(t, desk.api, desk.adminA, "agent@lookup-a.example.com")
	draft := issueToken(t, desk.api, desk.adminA, "drafts", "draft").Token
	desk.list(t, agent)
	wantResponse(t, request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-calls", nil, agent, nil), http.StatusOK, "")
	path := "/api/v1/ai/lookup-servers/" + added.ID
	for _, token := range []string{agent, draft} {
		for permission, attempts := range map[string][]struct {
			method, path string
			body         any
		}{
			"ai_settings:manage_credentials": {
				{http.MethodPost, "/api/v1/ai/lookup-servers", map[string]any{"label": "x", "url": desk.billing.URL(), "auth_kind": "none"}},
				{http.MethodPut, path + "/credential", map[string]any{"credential": "k"}},
			},
			"ai_settings:update": {{http.MethodPatch, path, map[string]any{"enabled": false}}, {http.MethodPost, path + "/check", nil}, {http.MethodDelete, path, nil}},
		} {
			for _, attempt := range attempts {
				refused(t, desk.api, attempt.method, attempt.path, attempt.body, token, permission)
			}
		}
	}
}

func TestTheAddressFollowsThePrivateSwitch(t *testing.T) {
	api, service, _, _ := testAPIWithConfig(t, lookupConfig(false))
	admin := createSession(t, api, service, "Guarded Desk", "admin@guarded.example.com")
	stand := lookuptest.New(t, nil)
	post := func(address string) *httptest.ResponseRecorder {
		return request(t, api, http.MethodPost, "/api/v1/ai/lookup-servers", map[string]any{"label": "x", "url": address, "auth_kind": "none"}, admin, nil)
	}
	for _, address := range []string{stand.URL(), "https://127.0.0.1/mcp", "https://localhost/mcp", "http://10.0.0.7/mcp",
		// Passes the check of the address as typed: only the guard on the connection, after DNS, refuses it.
		"https://localhost./mcp"} {
		response := post(address)
		wantResponse(t, response, http.StatusUnprocessableEntity, "lookup_check_failed")
		if !strings.Contains(response.Body.String(), `"check_error_code":"blocked_address"`) {
			t.Fatalf("%s: %s", address, response.Body.String())
		}
	}
	if requests, _ := stand.Requests(); len(requests) != 0 {
		t.Fatal("a private address was reached")
	}
	for _, address := range []string{"http://lookup.example.com/mcp", "https://user:pass@lookup.example.com/mcp", "https://lookup.example.com/mcp?key=1",
		"https://lookup.example.com/mcp#x", "ftp://lookup.example.com/mcp", "lookup.example.com/mcp"} {
		wantResponse(t, post(address), http.StatusBadRequest, "invalid_request")
	}
	wantResponse(t, post("https://lookup.invalid/mcp"), http.StatusUnprocessableEntity, "lookup_check_failed")
}

func TestASandboxConnectsNoLookupServer(t *testing.T) {
	desk := newSandboxDesk(t, lookupConfig(true))
	stand := lookuptest.New(t, nil)
	desk.create(t)
	inside := desk.enter(t, desk.admin)
	id := "00000000-0000-4000-8000-000000000000"
	for _, attempt := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/ai/lookup-servers", map[string]any{"label": "x", "url": stand.URL(), "auth_kind": "none"}},
		{http.MethodPatch, "/api/v1/ai/lookup-servers/" + id, map[string]any{"enabled": true}},
		{http.MethodPut, "/api/v1/ai/lookup-servers/" + id + "/credential", map[string]any{"credential": "k"}},
		{http.MethodPost, "/api/v1/ai/lookup-servers/" + id + "/check", nil},
	} {
		wantResponse(t, request(t, desk.api, attempt.method, attempt.path, attempt.body, inside, nil), http.StatusConflict, "sandbox_refused")
	}
	if requests, _ := stand.Requests(); len(requests) != 0 {
		t.Fatal("a sandbox reached a lookup server")
	}
	wantResponse(t, request(t, desk.api, http.MethodGet, "/api/v1/ai/lookup-servers", nil, inside, nil), http.StatusOK, "")
}
