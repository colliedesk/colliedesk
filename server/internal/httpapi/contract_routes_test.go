package httpapi_test

import (
	"github.com/colliedesk/colliedesk/server/internal/autofix"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

type contractCase struct {
	path   string
	body   any
	token  string
	status int
	raw    string
}

// contractRequest builds the request for a case; raw cases carry an RFC 5322 message and the inbound secret.
func contractRequest(t *testing.T, method string, item contractCase, token, secret string, cookie *http.Cookie) *http.Request {
	t.Helper()
	if item.path == webhookPath {
		return signedWebhookRequest("msg_contract_"+method, []byte(item.raw))
	}
	if item.path == githubWebhookPath {
		return signedGitHubRequest([]byte(item.raw))
	}
	if item.path == resendWebhookPath {
		return signedResendRequest("msg_contract_"+method, []byte(item.raw))
	}
	if item.raw != "" {
		return inboundRequest(t, item.raw, secret)
	}
	if item.path == kbImagesPath {
		return kbImageRequest(token, cookie)
	}
	if method == http.MethodPut && strings.HasPrefix(item.path, "/api/v1/kb/media-uploads/") {
		req := kbPartRequest(strings.TrimPrefix(item.path, "/api/v1/kb/media-uploads/"), token, contractVideoPart, 0, len(contractVideoPart)-1, len(contractVideoPart))
		if cookie != nil {
			req.Header.Del("Authorization")
			req.AddCookie(cookie)
		}
		return req
	}
	if method == http.MethodPut && strings.HasSuffix(item.path, "/poster") {
		req := kbPosterRequest(strings.TrimSuffix(strings.TrimPrefix(item.path, "/api/v1/kb/media/"), "/poster"), token, pngImage(209))
		if cookie != nil {
			req.Header.Del("Authorization")
			req.AddCookie(cookie)
		}
		return req
	}
	if (strings.HasPrefix(item.path, "/f/") || strings.HasPrefix(item.path, "/r/")) && method == http.MethodPost {
		// The customer's feedback (#281) and rating (#120) pages post a form.
		form := "v=didnt"
		if strings.HasPrefix(item.path, "/r/") {
			form = "v=bad"
		}
		req := httptest.NewRequest(method, item.path, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req
	}
	if item.path == recipientPath {
		// The MTA authenticates with the server-wide secret; an empty secret exercises the 401.
		req := newRequest(t, method, item.path, item.body, "", nil)
		if secret != "" {
			req.Header.Set("X-Colliedesk-Inbound-Secret", platformSecret)
		}
		return req
	}
	req := newRequest(t, method, item.path, item.body, token, cookie)
	if item.path == "/api/v1/oauth/authorize" && cookie == nil {
		// The consent page's Allow is checked against the page's origin for every caller.
		req.Header.Set("Origin", testOrigin)
	}
	return req
}

// sessionRoute reports whether a route is authenticated by an agent session (not public, not a channel secret).
// replyDraftsPath is the route of a written draft.
const replyDraftsPath = "/api/v1/conversations/{id}/reply-drafts"

func sessionRoute(route httpapi.Route) bool {
	return route.Permission != auth.PermissionPublic && route.Permission != auth.PermissionChannelInbound
}

func TestEveryRouteResponseMatchesOpenAPIContract(t *testing.T) {
	fixture := newContractFixture(t)
	cases := successfulContractCases(fixture)
	if len(cases) != len(httpapi.Routes()) {
		t.Fatalf("contract cases=%d, registered routes=%d", len(cases), len(httpapi.Routes()))
	}
	for _, route := range httpapi.Routes() {
		key := route.Method + " " + route.Pattern
		t.Run(key, func(t *testing.T) {
			item, ok := cases[key]
			if !ok {
				t.Fatalf("missing contract case for %s", key)
			}
			req := contractRequest(t, route.Method, item, item.token, fixture.inboundSecret, nil)
			validateContractRequest(t, req)
			response := serve(fixture.api, req)
			if response.Code != item.status {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), item.status)
			}
			validateContractResponse(t, req, response)
		})
	}
}

func TestEveryProtectedRouteReturnsContractValidUnauthorized(t *testing.T) {
	fixture := newContractFixture(t)
	cases := successfulContractCases(fixture)
	for _, route := range httpapi.Routes() {
		if route.Permission == auth.PermissionPublic {
			continue
		}
		item := cases[route.Method+" "+route.Pattern]
		req := contractRequest(t, route.Method, item, "", "", nil)
		validateContractRequest(t, req)
		response := serve(fixture.api, req)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s status=%d, want 401", route.Method, route.Pattern, response.Code)
		}
		validateContractResponse(t, req, response)
	}
}

func TestAgentGetsContractValidForbiddenOnEveryAdminRoute(t *testing.T) {
	fixture := newContractFixture(t)
	cases := successfulContractCases(fixture)
	for _, route := range httpapi.Routes() {
		access := httpapi.RouteAccessTable()[route.Method+" "+route.Pattern]
		if !sessionRoute(route) || (route.Permission != auth.PermissionOperator && (access.Anyone || access.Closed != "" || access.ByHandler ||
			slices.Contains(auth.AgentRolePermissions(), access.Permission))) {
			continue
		}
		item := cases[route.Method+" "+route.Pattern]
		req := newRequest(t, route.Method, item.path, item.body, fixture.agentToken, nil)
		validateContractRequest(t, req)
		response := serve(fixture.api, req)
		// An operator route does not know workspace credentials at all (TestOperatorRealmIsSeparate).
		if route.Permission == auth.PermissionOperator {
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s status=%d, want 401 for a workspace credential", route.Method, route.Pattern, response.Code)
			}
			validateContractResponse(t, req, response)
			continue
		}
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s %s status=%d, want 403", route.Method, route.Pattern, response.Code)
		}
		validateContractResponse(t, req, response)
	}
}

func TestCookieWriteRoutesReturnContractValidForbidden(t *testing.T) {
	fixture := newContractFixture(t)
	cases := successfulContractCases(fixture)
	cookie := &http.Cookie{Name: "colliedesk_session", Value: fixture.adminToken}
	for _, route := range httpapi.Routes() {
		if !sessionRoute(route) || route.Method == http.MethodGet {
			continue
		}
		item := cases[route.Method+" "+route.Pattern]
		useCookie := cookie
		if route.Permission == auth.PermissionOperator {
			useCookie = &http.Cookie{Name: "__Host-colliedesk_operator", Value: fixture.operatorCookie}
		}
		req := contractRequest(t, route.Method, item, "", "", useCookie)
		validateContractRequest(t, req)
		response := serve(fixture.api, req)
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s %s status=%d, want 403", route.Method, route.Pattern, response.Code)
		}
		validateContractResponse(t, req, response)
	}
}

func successfulContractCases(f contractFixture) map[string]contractCase {
	admin := f.adminToken
	cases := map[string]contractCase{
		"GET /api/v1/config":                                                  {"/api/v1/config", nil, "", 200, ""},
		"GET /api/v1/sandbox":                                                 {"/api/v1/sandbox", nil, admin, 200, ""},
		"PUT /api/v1/sandbox":                                                 {"/api/v1/sandbox", nil, admin, 201, ""},
		"POST /api/v1/sandbox/reset":                                          {"/api/v1/sandbox/reset", nil, admin, 200, ""},
		"POST /api/v1/sandbox/open":                                           {"/api/v1/sandbox/open", nil, admin, 200, ""},
		"DELETE /api/v1/sandbox":                                              {"/api/v1/sandbox", nil, admin, 204, ""},
		"POST /api/v1/operator/auth/redeem":                                   {"/api/v1/operator/auth/redeem", map[string]any{"token": f.operatorLink}, "", 200, ""},
		"POST /api/v1/operator/auth/totp":                                     {"/api/v1/operator/auth/totp", map[string]any{"ticket": "no-such-ticket", "code": "123456"}, "", 404, ""},
		"POST /api/v1/operator/auth/cloud":                                    {"/api/v1/operator/auth/cloud", nil, "disabled-cloud-token", 404, ""},
		"GET /api/v1/operator/auth/me":                                        {"/api/v1/operator/auth/me", nil, f.operatorToken, 200, ""},
		"POST /api/v1/operator/auth/logout":                                   {"/api/v1/operator/auth/logout", nil, f.operatorLogoutToken, 204, ""},
		"POST /api/v1/operator/tokens":                                        {"/api/v1/operator/tokens", map[string]any{"label": "contract"}, f.operatorToken, 202, ""},
		"GET /api/v1/operator/status":                                         {"/api/v1/operator/status", nil, f.operatorToken, 200, ""},
		"GET /api/v1/operator/config":                                         {"/api/v1/operator/config", nil, f.operatorToken, 200, ""},
		"PATCH /api/v1/operator/config":                                       {"/api/v1/operator/config", map[string]any{"base_version": 0, "set": map[string]any{"internal_signup.emails": "@contract.example"}}, f.operatorToken, 202, ""},
		"POST /api/v1/operator/config/check":                                  {"/api/v1/operator/config/check", map[string]any{"set": map[string]any{"internal_signup.emails": "@contract.example"}}, f.operatorToken, 200, ""},
		"GET /api/v1/operator/config/versions":                                {"/api/v1/operator/config/versions", nil, f.operatorToken, 200, ""},
		"POST /api/v1/operator/config/versions/{id}/restore":                  {"/api/v1/operator/config/versions/1/restore", map[string]any{"base_version": 1}, f.operatorToken, 202, ""},
		"POST /api/v1/operator/config/trial/confirm":                          {"/api/v1/operator/config/trial/confirm", map[string]any{"version": 1}, f.operatorToken, 202, ""},
		"POST /api/v1/operator/config/trial/revert":                           {"/api/v1/operator/config/trial/revert", map[string]any{"version": 1}, f.operatorToken, 202, ""},
		"GET /api/v1/operator/billing/products":                               {"/api/v1/operator/billing/products", nil, f.operatorToken, 200, ""},
		"POST /api/v1/operator/billing/products":                              {"/api/v1/operator/billing/products", map[string]any{"product_id": "prod_contract", "plan": "team", "period": "monthly"}, f.operatorToken, 202, ""},
		"PATCH /api/v1/operator/billing/products/{id}":                        {"/api/v1/operator/billing/products/prod_contract", map[string]any{"on_sale": false}, f.operatorToken, 202, ""},
		"GET /api/v1/operator/audit":                                          {"/api/v1/operator/audit", nil, f.operatorToken, 200, ""},
		"GET /api/v1/operator/requests":                                       {"/api/v1/operator/requests", nil, f.operatorToken, 200, ""},
		"GET /api/v1/operator/requests/{id}":                                  {"/api/v1/operator/requests/" + f.operatorRequestID, nil, f.operatorToken, 200, ""},
		"POST /api/v1/operator/requests/{id}/cancel":                          {"/api/v1/operator/requests/" + f.operatorCancelID + "/cancel", nil, f.operatorToken, 200, ""},
		"GET /api/v1/operator/operators":                                      {"/api/v1/operator/operators", nil, f.operatorToken, 200, ""},
		"POST /api/v1/operator/operators":                                     {"/api/v1/operator/operators", map[string]any{"email": "new@contract.example"}, f.operatorToken, 202, ""},
		"DELETE /api/v1/operator/operators/{id}":                              {"/api/v1/operator/operators/00000000-0000-4000-8000-000000000000", nil, f.operatorToken, 202, ""},
		"DELETE /api/v1/operator/sessions/{id}":                               {"/api/v1/operator/sessions/00000000-0000-4000-8000-000000000000", nil, f.operatorToken, 202, ""},
		"GET /api/v1/operator/trials":                                         {"/api/v1/operator/trials", nil, f.operatorToken, 200, ""},
		"GET /api/v1/operator/trials/activation":                              {"/api/v1/operator/trials/activation?from=2026-11-02&to=2026-11-29", nil, f.operatorToken, 200, ""},
		"PUT /api/v1/operator/trials/{workspace_id}/pause":                    {"/api/v1/operator/trials/00000000-0000-4000-8000-000000000000/pause", map[string]any{"hours": 48}, f.operatorToken, 202, ""},
		"DELETE /api/v1/operator/trials/{workspace_id}/pause":                 {"/api/v1/operator/trials/00000000-0000-4000-8000-000000000000/pause", nil, f.operatorToken, 202, ""},
		"GET /api/v1/operator/lifecycle-emails":                               {"/api/v1/operator/lifecycle-emails?status=drafted", nil, f.operatorToken, 200, ""},
		"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/send":    {"/api/v1/operator/lifecycle-emails/00000000-0000-4000-8000-000000000000/E3/send", map[string]any{}, f.operatorToken, 202, ""},
		"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/discard": {"/api/v1/operator/lifecycle-emails/00000000-0000-4000-8000-000000000000/E3/discard", nil, f.operatorToken, 202, ""},
		"POST /api/v1/auth/cloud/exchange":                                    {"/api/v1/auth/cloud/exchange", map[string]any{}, "disabled-cloud-token", 404, ""},
		"GET /api/v1/auth/cloud/workspaces":                                   {"/api/v1/auth/cloud/workspaces", nil, "disabled-cloud-token", 404, ""},
		"POST /api/v1/auth/cloud/signup":                                      {"/api/v1/auth/cloud/signup", map[string]any{"workspace_name": "Acme"}, "disabled-cloud-token", 404, ""},
		"POST /api/v1/auth/redeem":                                            {"/api/v1/auth/redeem", map[string]any{"token": f.redeemToken}, "", 200, ""},
		"GET /api/v1/auth/invite-preview":                                     {"/api/v1/auth/invite-preview?token=" + url.QueryEscape(f.usedInviteToken), nil, "", 200, ""},
		"POST /api/v1/auth/logout":                                            {"/api/v1/auth/logout", nil, f.logoutToken, 204, ""},
		"GET /api/v1/auth/me":                                                 {"/api/v1/auth/me", nil, admin, 200, ""},
		"GET /api/v1/auth/sessions":                                           {"/api/v1/auth/sessions", nil, admin, 200, ""},
		"DELETE /api/v1/auth/sessions/{id}":                                   {"/api/v1/auth/sessions/" + f.sessionID, nil, admin, 204, ""},
		"POST /api/v1/auth/tokens":                                            {"/api/v1/auth/tokens", map[string]any{"label": "Contract agent", "permissions": []string{"messages:read", "messages:note", "conversations:read", "conversations:update", "messages:send"}}, admin, 201, ""},
		"POST /api/v1/auth/invites":                                           {"/api/v1/auth/invites", map[string]any{"email": "new@contract.example.com", "roles": []string{"Agent"}}, admin, 201, ""},
		"GET /api/v1/auth/invites":                                            {"/api/v1/auth/invites", nil, admin, 200, ""},
		"DELETE /api/v1/auth/invites/{id}":                                    {"/api/v1/auth/invites/" + f.revocableInviteID, nil, admin, 204, ""},
		"POST /api/v1/auth/invites/bulk":                                      {"/api/v1/auth/invites/bulk", map[string]any{"emails": []string{"several@contract.example.com", "nonsense"}, "delivery": "link"}, admin, 201, ""},
		"POST /api/v1/auth/invites/{id}/resend":                               {"/api/v1/auth/invites/" + f.waitingInviteID + "/resend", map[string]any{"delivery": "link"}, admin, 201, ""},
		"PUT /api/v1/auth/invite-opened":                                      {"/api/v1/auth/invite-opened", map[string]any{"token": f.usedInviteToken}, "", 204, ""},
		"GET /api/v1/conversations":                                           {"/api/v1/conversations", nil, admin, 200, ""},
		"POST /api/v1/conversations":                                          {"/api/v1/conversations", map[string]any{"contact_id": f.contactID, "subject": "Created by contract test"}, admin, 201, ""},
		"PATCH /api/v1/conversations":                                         {"/api/v1/conversations", map[string]any{"ids": []string{f.conversationID}, "changes": map[string]any{"status": "open"}}, admin, 200, ""},
		"GET /api/v1/conversations/{id}":                                      {"/api/v1/conversations/" + f.conversationID, nil, admin, 200, ""},
		"PATCH /api/v1/conversations/{id}":                                    {"/api/v1/conversations/" + f.conversationID, map[string]any{"priority": "high"}, admin, 200, ""},
		"PUT /api/v1/conversations/spam":                                      {"/api/v1/conversations/spam", map[string]any{"ids": []string{f.conversationID}, "spam": false}, admin, 200, ""},
		"PUT /api/v1/conversations/{id}/tags/{tagId}":                         {"/api/v1/conversations/" + f.conversationID + "/tags/" + f.updateTagID, nil, admin, 200, ""},
		"DELETE /api/v1/conversations/{id}/tags/{tagId}":                      {"/api/v1/conversations/" + f.conversationID + "/tags/" + f.updateTagID, nil, admin, 200, ""},
		"GET /api/v1/conversations/{id}/messages":                             {"/api/v1/conversations/" + f.conversationID + "/messages", nil, admin, 200, ""},
		"POST /api/v1/conversations/{id}/messages":                            {"/api/v1/conversations/" + f.conversationID + "/messages", map[string]any{"kind": "note", "body": "Contract"}, admin, 201, ""},
		"PUT /api/v1/conversations/{id}/presence":                             {"/api/v1/conversations/" + f.conversationID + "/presence", map[string]any{"client_id": "contract-tab", "writing": true}, admin, 200, ""},
		"DELETE /api/v1/conversations/{id}/presence/{clientId}":               {"/api/v1/conversations/" + f.conversationID + "/presence/contract-tab", nil, admin, 204, ""},
		"GET /api/v1/contacts":                                                {"/api/v1/contacts", nil, admin, 200, ""},
		"POST /api/v1/contacts":                                               {"/api/v1/contacts", map[string]any{"name": "Created", "email": "created@contract.example.com"}, admin, 201, ""},
		"GET /api/v1/contacts/{id}":                                           {"/api/v1/contacts/" + f.contactID, nil, admin, 200, ""},
		"PATCH /api/v1/contacts/{id}":                                         {"/api/v1/contacts/" + f.contactID, map[string]any{"name": "Contract Contact"}, admin, 200, ""},
		"POST /api/v1/contacts/{id}/merges":                                   {"/api/v1/contacts/" + f.contactID + "/merges", map[string]any{"contact_id": f.mergeDuplicateID}, admin, 201, ""},
		"DELETE /api/v1/contacts/{id}/merges/{mergeId}":                       {"/api/v1/contacts/" + f.contactID + "/merges/" + f.undoMergeID, nil, admin, 200, ""},
		"GET /api/v1/agents":                                                  {"/api/v1/agents", nil, admin, 200, ""},
		"PATCH /api/v1/workspace/timezone":                                    {"/api/v1/workspace/timezone", map[string]any{"timezone": "UTC"}, admin, 200, ""},
		"PATCH /api/v1/workspace/name":                                        {"/api/v1/workspace/name", map[string]any{"name": "Contract Desk"}, admin, 200, ""},
		"PATCH /api/v1/workspace/slug":                                        {"/api/v1/workspace/slug", map[string]any{"slug": "contract-desk"}, admin, 200, ""},
		"PUT /api/v1/conversation-number-series/{series}":                     {"/api/v1/conversation-number-series/ref", map[string]any{"format": "REF-{yyyy}-{n:04}", "next": 10}, admin, 200, ""},
		"PUT /api/v1/response-targets":                                        {"/api/v1/response-targets", map[string]any{"enabled": false, "hours": []any{}, "targets": map[string]any{}}, admin, 200, ""},
		"PATCH /api/v1/agents/me/timezone":                                    {"/api/v1/agents/me/timezone", map[string]any{"timezone": "UTC"}, admin, 200, ""},
		"PATCH /api/v1/agents/me/sla-alerts":                                  {"/api/v1/agents/me/sla-alerts", map[string]any{"email": true}, admin, 200, ""},
		"PATCH /api/v1/agents/me/mention-email":                               {"/api/v1/agents/me/mention-email", map[string]any{"email": true}, admin, 200, ""},
		"GET /api/v1/mentions":                                                {"/api/v1/mentions?status=all", nil, admin, 200, ""},
		"PUT /api/v1/mentions/read":                                           {"/api/v1/mentions/read", map[string]any{"all": true}, admin, 200, ""},
		"PUT /api/v1/conversations/{id}/messages/{messageId}/mentions": {path: "/api/v1/conversations/" + f.conversationID + "/messages/" + f.noteID + "/mentions",
			body: map[string]any{"mentions": []string{f.agentID}}, token: admin, status: 200},
		"PATCH /api/v1/agents/me/display-name":                          {"/api/v1/agents/me/display-name", map[string]any{"display_name": "Contract Admin"}, admin, 200, ""},
		"PATCH /api/v1/agents/{id}":                                     {"/api/v1/agents/" + f.agentID, map[string]any{"display_name": "Contract Agent"}, admin, 200, ""},
		"GET /api/v1/tags":                                              {"/api/v1/tags", nil, admin, 200, ""},
		"GET /api/v1/results":                                           {"/api/v1/results", nil, admin, 200, ""},
		"GET /api/v1/results/report":                                    {"/api/v1/results/report", nil, admin, 200, ""},
		"GET /api/v1/results/report/export.csv":                         {"/api/v1/results/report/export.csv", nil, admin, 409, ""}, // before the first count of the history; the 200 is TestTeamReportCSV
		"GET /api/v1/results/history":                                   {"/api/v1/results/history", nil, admin, 200, ""},
		"PATCH /api/v1/results/history":                                 {"/api/v1/results/history", map[string]any{"minutes_per_reply": 6}, admin, 200, ""},
		"GET /api/v1/autofix/status":                                    {"/api/v1/autofix/status", nil, admin, 200, ""},
		"GET /api/v1/autofix/fixes":                                     {"/api/v1/autofix/fixes", nil, admin, 200, ""},
		"GET /api/v1/autofix/fixes/{id}":                                {"/api/v1/autofix/fixes/" + f.fixID, nil, admin, 200, ""},
		"GET /api/v1/conversations/{id}/fixes":                          {"/api/v1/conversations/" + f.conversationID + "/fixes", nil, admin, 200, ""},
		"PUT /api/v1/autofix/connectors/{kind}":                         {"/api/v1/autofix/connectors/claude_issue", map[string]any{"consent_version": autofix.ConsentVersion}, admin, 200, ""},
		"DELETE /api/v1/autofix/connectors/{kind}":                      {"/api/v1/autofix/connectors/claude_issue", nil, admin, 200, ""},
		"POST /api/v1/autofix/connectors/{kind}/check":                  {"/api/v1/autofix/connectors/claude_issue/check", nil, admin, 200, ""},
		"PUT /api/v1/autofix/connectors/cursor_api/key":                 {"/api/v1/autofix/connectors/cursor_api/key", map[string]any{"key": cursorCanaryKey}, admin, 200, ""},
		"DELETE /api/v1/autofix/connectors/cursor_api/key":              {"/api/v1/autofix/connectors/cursor_api/key", nil, admin, 200, ""},
		"GET /api/v1/results/share-link":                                {"/api/v1/results/share-link", nil, admin, 200, ""},
		"POST /api/v1/results/share-link":                               {"/api/v1/results/share-link", nil, admin, 201, ""},
		"DELETE /api/v1/results/share-link":                             {"/api/v1/results/share-link", nil, admin, 200, ""},
		"POST /api/v1/results/shared":                                   {"/api/v1/results/shared", map[string]any{"token": "no-such-link"}, "", 404, ""},
		"PATCH /api/v1/agents/me/results-email":                         {"/api/v1/agents/me/results-email", map[string]any{"weekly": true}, admin, 200, ""},
		"GET /api/v1/workspace/setup":                                   {"/api/v1/workspace/setup", nil, admin, 200, ""},
		"PUT /api/v1/agents/me/setup-guide":                             {"/api/v1/agents/me/setup-guide", map[string]any{"hidden": false}, admin, 200, ""},
		"PATCH /api/v1/workspace/onboarding":                            {"/api/v1/workspace/onboarding", map[string]any{"agent_count": 3, "current_tool": "helpscout"}, admin, 200, ""},
		"PUT /api/v1/workspace/setup/steps/{step}/dismissal":            {"/api/v1/workspace/setup/steps/tags/dismissal", nil, admin, 200, ""},
		"DELETE /api/v1/workspace/setup/steps/{step}/dismissal":         {"/api/v1/workspace/setup/steps/tags/dismissal", nil, admin, 200, ""},
		"PUT /api/v1/agents/me/trial-emails":                            {"/api/v1/agents/me/trial-emails", map[string]any{"subscribed": true}, admin, 200, ""},
		"PUT /api/v1/agents/me/kb-list-columns":                         {"/api/v1/agents/me/kb-list-columns", map[string]any{"columns": []any{"status", "votes"}}, admin, 200, ""},
		"PUT /api/v1/agents/me/kb-editor":                               {"/api/v1/agents/me/kb-editor", map[string]any{"editor": "markdown"}, admin, 200, ""},
		"POST /api/v1/tags":                                             {"/api/v1/tags", map[string]any{"name": "Created contract tag"}, admin, 201, ""},
		"PATCH /api/v1/tags/{id}":                                       {"/api/v1/tags/" + f.updateTagID, map[string]any{"name": "Updated contract tag"}, admin, 200, ""},
		"DELETE /api/v1/tags/{id}":                                      {"/api/v1/tags/" + f.deleteTagID, nil, admin, 204, ""},
		"GET /api/v1/saved-replies":                                     {"/api/v1/saved-replies", nil, admin, 200, ""},
		"POST /api/v1/saved-replies":                                    {"/api/v1/saved-replies", map[string]any{"title": "Created contract reply", "body": "Thanks"}, admin, 201, ""},
		"PATCH /api/v1/saved-replies/{id}":                              {"/api/v1/saved-replies/" + f.updateReplyID, map[string]any{"body": "Updated", "updated_at": f.updateReplySeen}, admin, 200, ""},
		"DELETE /api/v1/saved-replies/{id}":                             {"/api/v1/saved-replies/" + f.deleteReplyID + "?updated_at=" + url.QueryEscape(f.deleteReplySeen), nil, admin, 204, ""},
		"GET /api/v1/saved-replies/trash":                               {"/api/v1/saved-replies/trash", nil, admin, 200, ""},
		"GET /api/v1/saved-replies/{id}/versions":                       {"/api/v1/saved-replies/" + f.restoreReplyID + "/versions", nil, admin, 200, ""},
		"POST /api/v1/saved-replies/{id}/versions/{version}/restore":    {"/api/v1/saved-replies/" + f.restoreReplyID + "/versions/1/restore", map[string]any{"updated_at": f.restoreReplySeen}, admin, 200, ""},
		"POST /api/v1/saved-replies/{id}/restore":                       {"/api/v1/saved-replies/" + f.trashReplyID + "/restore", map[string]any{"updated_at": f.trashReplySeen}, admin, 200, ""},
		"POST /api/v1/conversations/{id}/saved-replies/{replyId}/apply": {"/api/v1/conversations/" + f.conversationID + "/saved-replies/" + f.restoreReplyID + "/apply", map[string]any{}, admin, 200, ""},
		"GET /api/v1/conversations/{id}/saved-reply-applications":       {"/api/v1/conversations/" + f.conversationID + "/saved-reply-applications", nil, admin, 200, ""},
		"POST /api/v1/saved-reply-applications/{id}/undo":               {"/api/v1/saved-reply-applications/00000000-0000-4000-8000-000000000000/undo", nil, admin, 404, ""},
		"GET /api/v1/groups":                                            {"/api/v1/groups?counts=true", nil, admin, 200, ""},
		"POST /api/v1/groups":                                           {"/api/v1/groups", map[string]any{"name": "Created contract group"}, admin, 201, ""},
		"PATCH /api/v1/groups/{id}":                                     {"/api/v1/groups/" + f.groupID, map[string]any{"name": "Renamed contract group", "updated_at": f.groupSeen}, admin, 200, ""},
		"DELETE /api/v1/groups/{id}":                                    {"/api/v1/groups/" + f.deleteGroupID, nil, admin, 204, ""},
		"GET /api/v1/conversation-fields":                               {"/api/v1/conversation-fields?counts=true", nil, admin, 200, ""},
		"POST /api/v1/conversation-fields":                              {"/api/v1/conversation-fields", map[string]any{"name": "Created contract field", "type": "date"}, admin, 201, ""},
		"PATCH /api/v1/conversation-fields/{id}":                        {"/api/v1/conversation-fields/" + f.fieldID, map[string]any{"name": "Renamed contract field", "updated_at": f.fieldSeen}, admin, 200, ""},
		"DELETE /api/v1/conversation-fields/{id}":                       {"/api/v1/conversation-fields/" + f.deleteFieldID, nil, admin, 204, ""},
		"GET /api/v1/conversations/{id}/fields":                         {"/api/v1/conversations/" + f.conversationID + "/fields", nil, admin, 200, ""},
		"GET /api/v1/saved-views":                                       {"/api/v1/saved-views", nil, admin, 200, ""},
		"POST /api/v1/saved-views":                                      {"/api/v1/saved-views", map[string]any{"name": "Created contract view", "scope": "personal", "filters": map[string]any{"priority": []string{"urgent"}, "sort": "waiting_longest"}}, admin, 201, ""},
		"GET /api/v1/saved-views/trash":                                 {"/api/v1/saved-views/trash", nil, admin, 200, ""},
		"PATCH /api/v1/saved-views/{id}":                                {"/api/v1/saved-views/" + f.updateViewID, map[string]any{"name": "Renamed contract view", "updated_at": f.updateViewSeen}, admin, 200, ""},
		"DELETE /api/v1/saved-views/{id}":                               {"/api/v1/saved-views/" + f.deleteViewID, nil, admin, 200, ""},
		"POST /api/v1/saved-views/{id}/restore":                         {"/api/v1/saved-views/" + f.trashViewID + "/restore", nil, admin, 200, ""},
		"GET /api/v1/rules":                                             {path: "/api/v1/rules", token: admin, status: 200},
		"GET /api/v1/webhooks":                                          {path: "/api/v1/webhooks", token: admin, status: 200},
		"POST /api/v1/webhooks": {path: "/api/v1/webhooks", body: map[string]any{"name": "Contract", "url": "http://127.0.0.1:1/new",
			"events": allWebhookEvents, "include_message": true}, token: admin, status: 201},
		"PATCH /api/v1/webhooks/{id}":                  {path: "/api/v1/webhooks/" + f.webhooks.id, body: map[string]any{"name": "Renamed", "updated_at": f.webhooks.seen}, token: admin, status: 200},
		"DELETE /api/v1/webhooks/{id}":                 {path: "/api/v1/webhooks/" + f.webhooks.deleteID, token: admin, status: 204},
		"POST /api/v1/webhooks/{id}/secret":            {path: "/api/v1/webhooks/" + f.webhooks.id + "/secret", token: admin, status: 201},
		"POST /api/v1/webhooks/{id}/test":              {path: "/api/v1/webhooks/" + f.webhooks.id + "/test", token: admin, status: 201},
		"GET /api/v1/webhooks/{id}/deliveries":         {path: "/api/v1/webhooks/" + f.webhooks.id + "/deliveries?status=failed,not_sent&page=1", token: admin, status: 200},
		"POST /api/v1/webhooks/{id}/deliveries/resend": {path: "/api/v1/webhooks/" + f.webhooks.id + "/deliveries/resend", body: map[string]any{"all_failed": true}, token: admin, status: 201},
		"GET /api/v1/rules/trash":                      {path: "/api/v1/rules/trash", token: admin, status: 200},
		"POST /api/v1/rules": {path: "/api/v1/rules", body: map[string]any{"name": "Created contract rule", "match": "any",
			"conditions": []map[string]any{{"field": "to", "value": "nobody@contract-rules.example"}}, "actions": map[string]any{"priority": "low"}}, token: admin, status: 201},
		"PATCH /api/v1/rules/{id}":                                   {path: "/api/v1/rules/" + f.rules.updateID, body: map[string]any{"enabled": false, "updated_at": f.rules.updateSeen}, token: admin, status: 200},
		"DELETE /api/v1/rules/{id}":                                  {path: "/api/v1/rules/" + f.rules.deleteID, token: admin, status: 200},
		"POST /api/v1/rules/{id}/restore":                            {path: "/api/v1/rules/" + f.rules.trashID + "/restore", token: admin, status: 200},
		"POST /api/v1/conversations/{id}/messages/{messageId}/retry": {path: "/api/v1/conversations/" + f.conversationID + "/messages/" + f.failedReplyID + "/retry", token: admin, status: 200},
		"GET /api/v1/channels/email":                                 {path: "/api/v1/channels/email", token: admin, status: 200},
		"PUT /api/v1/channels/email":                                 {path: "/api/v1/channels/email", body: map[string]any{"support_address": "support@contract-all.example.com"}, token: admin, status: 200},
		"DELETE /api/v1/channels/email":                              {path: "/api/v1/channels/email", token: f.deleteChannelToken, status: 204},
		"POST /api/v1/channels/email/domain-verification":            {path: "/api/v1/channels/email/domain-verification", token: admin, status: 200},
		"POST /api/v1/channels/email/secret":                         {path: "/api/v1/channels/email/secret", token: admin, status: 200},
		"POST /api/v1/channels/email/gmail":                          {path: "/api/v1/channels/email/gmail", token: admin, status: 200},
		"DELETE /api/v1/channels/email/gmail":                        {path: "/api/v1/channels/email/gmail", token: admin, status: 404},
		"GET /api/v1/channels/email/gmail/callback":                  {path: "/api/v1/channels/email/gmail/callback?state=unknown&code=x", status: 303},
		"GET /api/v1/autofix/settings":                               {path: "/api/v1/autofix/settings", token: admin, status: 200},
		"POST /api/v1/autofix/github/installations":                  {path: "/api/v1/autofix/github/installations", token: admin, status: 201},
		"DELETE /api/v1/autofix/github/installations/{id}":           {path: "/api/v1/autofix/github/installations/" + f.github.removableInstallation, token: admin, status: 200},
		"GET /api/v1/autofix/github/installations/{id}/repositories": {path: "/api/v1/autofix/github/installations/" + f.github.installation + "/repositories", token: admin, status: 200},
		"GET /api/v1/autofix/github/callback":                        {path: "/api/v1/autofix/github/callback?state=unknown&code=x&installation_id=1&setup_action=install", status: 303},
		"POST /api/v1/autofix/repos":                                 {path: "/api/v1/autofix/repos", body: map[string]any{"installation_id": f.github.installation, "github_repo_id": contractNewRepo, "default_connector": "copilot_issue"}, token: admin, status: 201},
		"PATCH /api/v1/autofix/repos/{id}":                           {path: "/api/v1/autofix/repos/" + f.github.repo, body: map[string]any{"default_connector": "cursor_api"}, token: admin, status: 200},
		"DELETE /api/v1/autofix/repos/{id}":                          {path: "/api/v1/autofix/repos/" + f.github.removableRepo, token: admin, status: 204},
		"PUT /api/v1/autofix/repos/{id}/include-notes":               {path: "/api/v1/autofix/repos/" + f.github.repo + "/include-notes", token: admin, status: 200},
		"DELETE /api/v1/autofix/repos/{id}/include-notes":            {path: "/api/v1/autofix/repos/" + f.github.repo + "/include-notes", token: admin, status: 200},
		"POST /api/v1/conversations/{id}/fixes/preview": {path: "/api/v1/conversations/" + f.conversationID + "/fixes/preview",
			body: map[string]any{"repo_id": f.github.repo, "connector": "claude_issue"}, token: admin, status: 200},
		// The coding agent is off in the fixture: the send is refused before anything is stored.
		"POST /api/v1/conversations/{id}/fixes": {path: "/api/v1/conversations/" + f.conversationID + "/fixes", body: map[string]any{"repo_id": f.github.repo,
			"connector": "claude_issue", "title": "Checkout broken", "body": "It fails.", "client_key": "contract-send"}, token: admin, status: 409},
		// The fixture's fix is merged: not ended (no retry), not in progress (no cancel), released and taken back.
		"POST /api/v1/autofix/fixes/{id}/retry": {path: "/api/v1/autofix/fixes/" + f.fixID + "/retry", body: map[string]any{"repo_id": f.github.repo,
			"connector": "claude_issue", "title": "Checkout broken", "body": "It fails.", "client_key": "contract-retry"}, token: admin, status: 409},
		"POST /api/v1/autofix/fixes/{id}/cancel":             {path: "/api/v1/autofix/fixes/" + f.fixID + "/cancel", token: admin, status: 409},
		"PUT /api/v1/autofix/fixes/{id}/deployed":            {path: "/api/v1/autofix/fixes/" + f.fixID + "/deployed", token: admin, status: 200},
		"DELETE /api/v1/autofix/fixes/{id}/deployed":         {path: "/api/v1/autofix/fixes/" + f.fixID + "/deployed", token: admin, status: 200},
		"PUT /api/v1/autofix/fixes/{id}/pull-request":        {path: "/api/v1/autofix/fixes/" + f.fixID + "/pull-request", body: map[string]any{"url": "https://github.com/acme/shop-web/pull/7"}, token: admin, status: 409},
		"DELETE /api/v1/autofix/fixes/{id}/pull-request":     {path: "/api/v1/autofix/fixes/" + f.fixID + "/pull-request", token: admin, status: 409},
		"POST /api/v1/webhooks/github":                       {path: githubWebhookPath, raw: `{"zen":"Design for failure.","installation":{"id":` + contractInstallationText + `}}`, status: 200},
		"POST /api/v1/channels/email/microsoft":              {path: "/api/v1/channels/email/microsoft", token: admin, status: 200},
		"DELETE /api/v1/channels/email/microsoft":            {path: "/api/v1/channels/email/microsoft", token: admin, status: 404},
		"GET /api/v1/channels/email/microsoft/callback":      {path: "/api/v1/channels/email/microsoft/callback?state=unknown&code=x", status: 303},
		"GET /api/v1/channels/email/microsoft/admin-consent": {path: "/api/v1/channels/email/microsoft/admin-consent?admin_consent=True&tenant=x&state=y", status: 200},
		"POST /api/v1/channels/email/inbound": {path: inboundPath, status: 200, raw: mail([]string{
			"From: Contract Customer <contract@customer.example>", "Subject: Contract mail", "Message-ID: <contract@customer.example>",
		}, "Contract inbound.")},
		// Routes run in order; PATCH /workspace/slug above renamed the workspace to contract-desk.
		"POST /api/v1/channels/email/inbound/recipient": {path: recipientPath, body: map[string]any{"recipient": "support@contract-desk." + hostedDomain}, status: 204},
		"GET /api/v1/billing":                           {path: "/api/v1/billing", token: admin, status: 200},
		"GET /api/v1/trial-offer":                       {path: "/api/v1/trial-offer?token=" + url.QueryEscape(f.trialOfferToken), token: admin, status: 200},
		"POST /api/v1/trial-offer/accept":               {path: "/api/v1/trial-offer/accept", body: map[string]any{"token": f.trialAcceptToken}, token: admin, status: 200},
		"POST /api/v1/billing/checkout":                 {path: "/api/v1/billing/checkout", body: map[string]any{"plan": "team_monthly"}, token: admin, status: 200},
		"POST /api/v1/billing/portal":                   {path: "/api/v1/billing/portal", token: f.portalToken, status: 200},
		"POST " + webhookPath:                           {path: webhookPath, raw: f.webhookBody, status: 200},
		"POST " + resendWebhookPath:                     {path: resendWebhookPath, raw: string(resendEvent("email.delivered", "Desk <support@contract-all.example.com>", []string{"contact@contract-all.example.com"}, "", time.Now())), status: 200},
		"GET /api/v1/founding":                          {path: "/api/v1/founding", status: 200},
		"GET /api/v1/conversations/{id}/time-entries":   {path: "/api/v1/conversations/" + f.conversationID + "/time-entries", token: admin, status: 200},
		"POST /api/v1/conversations/{id}/time-entries": {path: "/api/v1/conversations/" + f.conversationID + "/time-entries",
			body: map[string]any{"minutes": 15, "note": "Contract"}, token: admin, status: 201},
		"PATCH /api/v1/conversations/{id}/time-entries/{entryId}": {path: "/api/v1/conversations/" + f.conversationID + "/time-entries/" + f.timeEntryID,
			body: map[string]any{"minutes": 20}, token: admin, status: 200},
		"DELETE /api/v1/conversations/{id}/time-entries/{entryId}":       {path: "/api/v1/conversations/" + f.conversationID + "/time-entries/" + f.timeEntryID, token: admin, status: 200},
		"POST /api/v1/conversations/{id}/time-entries/{entryId}/restore": {path: "/api/v1/conversations/" + f.conversationID + "/time-entries/" + f.timeEntryID + "/restore", token: admin, status: 200},
		"GET /api/v1/time-entries/report":                                {path: "/api/v1/time-entries/report", token: admin, status: 200},
		"GET /api/v1/time-entries/export.csv":                            {path: "/api/v1/time-entries/export.csv", token: admin, status: 200},
		"GET /api/v1/inbox/activity":                                     {path: "/api/v1/inbox/activity?since=2026-01-01T00:00:00Z", token: admin, status: 200},
		"GET /api/v1/live-chats":                                         {path: "/api/v1/live-chats?cursor=2026-01-01T00:00:00Z", token: admin, status: 200},
		"GET /api/v1/attachments/{id}":                                   {path: "/api/v1/attachments/" + f.attachmentID, token: admin, status: 200},
		// The fixture file is text: no picture, so no thumbnail (the picture case is in attachment_thumbnail_api_test.go).
		"GET /api/v1/attachments/{id}/thumbnail":          {path: "/api/v1/attachments/" + f.attachmentID + "/thumbnail", token: admin, status: 404},
		"GET /api/v1/mail-image":                          {path: f.mailImagePath, token: admin, status: 200},
		"GET /api/v1/export":                              {path: "/api/v1/export", token: admin, status: 200},
		"POST /api/v1/export/link":                        {path: "/api/v1/export/link", token: admin, status: 201},
		"GET /api/v1/export/download/{token}":             {path: "/api/v1/export/download/not-a-link", status: 303},
		"GET /api/v1/channels/web-form":                   {path: "/api/v1/channels/web-form", token: admin, status: 200},
		"PUT /api/v1/channels/web-form":                   {path: "/api/v1/channels/web-form", body: map[string]any{"enabled": true, "allowed_origins": []string{"https://contract.example.com"}}, token: admin, status: 200},
		"GET /api/v1/channels":                            {path: "/api/v1/channels", token: admin, status: 200},
		"POST /api/v1/channels":                           {path: "/api/v1/channels", body: map[string]any{"type": "web_form", "config": map[string]any{"allowed_origins": []string{}}}, token: admin, status: 201},
		"GET /api/v1/channels/events":                     {path: "/api/v1/channels/events", token: admin, status: 200},
		"GET /api/v1/channels/{id}":                       {path: "/api/v1/channels/" + f.webFormChannelID, token: admin, status: 200},
		"PATCH /api/v1/channels/{id}":                     {path: "/api/v1/channels/" + f.webFormChannelID, body: map[string]any{"name": "Contact form"}, token: admin, status: 200},
		"DELETE /api/v1/channels/{id}":                    {path: "/api/v1/channels/" + f.emailChannelID, token: admin, status: 204},
		"PUT /api/v1/channels/{id}/credentials":           {path: "/api/v1/channels/" + f.webFormChannelID + "/credentials", body: map[string]any{"name": "token", "value": "x"}, token: admin, status: 400},
		"POST /api/v1/channels/{id}/check":                {path: "/api/v1/channels/" + f.webFormChannelID + "/check", token: admin, status: 200},
		"POST /api/v1/channels/{id}/held/replay":          {path: "/api/v1/channels/" + f.webFormChannelID + "/held/replay", body: map[string]any{}, token: admin, status: 200},
		"POST /api/v1/channels/{id}/held/discard":         {path: "/api/v1/channels/" + f.webFormChannelID + "/held/discard", body: map[string]any{}, token: admin, status: 200},
		"GET /api/v1/channels/{id}/ai":                    {path: "/api/v1/channels/" + f.webFormChannelID + "/ai", token: admin, status: 200},
		"PUT /api/v1/channels/{id}/ai/{slot}":             {path: "/api/v1/channels/" + f.webFormChannelID + "/ai/draft", body: map[string]any{"scope": "", "level": "off"}, token: admin, status: 200},
		"PUT /api/v1/ai/source-consents/{class}":          {path: "/api/v1/ai/source-consents/images", token: admin, status: 200},
		"GET /api/v1/channels/{id}/ai/intake/readiness":   {path: "/api/v1/channels/" + f.webFormChannelID + "/ai/intake/readiness?scope=group", token: admin, status: 400},
		"GET /api/v1/channels/{id}/ai/intake/evaluations": {path: "/api/v1/channels/" + f.webFormChannelID + "/ai/intake/evaluations", token: admin, status: 200},
		"POST /api/v1/channels/{id}/ai/intake/evaluations": {path: "/api/v1/channels/" + f.webFormChannelID + "/ai/intake/evaluations", token: admin, status: 400,
			body: map[string]any{"scope": "group", "model": "m", "prompt_version": "v", "dataset_sha256": strings.Repeat("a", 64),
				"counts": map[string]any{"create": map[string]any{"labels": 1, "correct": 1, "severe": 0, "light": 0}}}},
		"GET /api/v1/conversations/{id}/chat":                {path: "/api/v1/conversations/" + f.conversationID + "/chat", token: admin, status: 200},
		"GET /api/v1/channels/{id}/threads":                  {path: "/api/v1/channels/" + f.webFormChannelID + "/threads", token: admin, status: 200},
		"GET /api/v1/channels/{id}/threads/{threadId}/items": {path: "/api/v1/channels/" + f.webFormChannelID + "/threads/00000000-0000-4000-8000-000000000000/items", token: admin, status: 404},
		"GET /api/v1/channels/{id}/senders":                  {path: "/api/v1/channels/" + f.webFormChannelID + "/senders", token: admin, status: 200},
		"GET /api/v1/conversation-number-series":             {path: "/api/v1/conversation-number-series", token: admin, status: 200},
		"GET /api/v1/response-targets":                       {path: "/api/v1/response-targets", token: admin, status: 200},
		"GET /api/v1/channel-thread-items":                   {path: "/api/v1/channel-thread-items?older_than=900", token: admin, status: 200},
		"GET /api/v1/intake/gatherings":                      {path: "/api/v1/intake/gatherings?state=decided", token: admin, status: 200},
		"GET /api/v1/intake/gatherings/{id}":                 {path: "/api/v1/intake/gatherings/" + f.intakeCardID, token: admin, status: 200},
		// The fixture's card is a web form's, with no files: the bytes are read in intake_files_api_test.go.
		"GET /api/v1/intake/gatherings/{id}/items/{itemId}/files/{index}": {path: "/api/v1/intake/gatherings/" + f.intakeCardID + "/items/00000000-0000-4000-8000-000000000000/files/0", token: admin, status: 404},
		"POST /api/v1/intake/gatherings/{id}/decide":                      {path: "/api/v1/intake/gatherings/" + f.intakeCardID + "/decide", body: map[string]any{"action": "ignore"}, token: admin, status: 200},
		"POST /api/v1/intake/gatherings/{id}/requeue":                     {path: "/api/v1/intake/gatherings/" + f.intakeCardID + "/requeue", token: admin, status: 200},
		"GET /api/v1/intake/summary":                                      {path: "/api/v1/intake/summary", token: admin, status: 200},
		"GET /api/v1/intake/stats":                                        {path: "/api/v1/intake/stats?days=7", token: admin, status: 200},
		"GET /api/v1/conversations/{id}/intake":                           {path: "/api/v1/conversations/" + f.conversationID + "/intake", token: admin, status: 200},
		// Moving is shown failing the same way for every tier: a message that is not the conversation's.
		"POST /api/v1/conversations/{id}/messages/move": {path: "/api/v1/conversations/" + f.conversationID + "/messages/move",
			body: map[string]any{"message_ids": []string{"00000000-0000-4000-8000-000000000000"}, "to": map[string]any{"new": map[string]any{"subject": "Split"}}}, token: admin, status: 400},
		"GET /api/v1/conversations/{id}/message-moves":            {path: "/api/v1/conversations/" + f.conversationID + "/message-moves", token: admin, status: 200},
		"POST /api/v1/message-moves/{id}/undo":                    {path: "/api/v1/message-moves/00000000-0000-4000-8000-000000000000/undo", token: admin, status: 404},
		"POST /api/v1/billing/migration-request":                  {path: "/api/v1/billing/migration-request", body: map[string]any{"freshdesk_address": "contract.freshdesk.com"}, token: admin, status: 200},
		"DELETE /api/v1/ai/source-consents/{class}":               {path: "/api/v1/ai/source-consents/images", token: admin, status: 200},
		"GET /api/v1/channels/{id}/email":                         {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email", token: admin, status: 200},
		"GET /api/v1/channels/{id}/email/forwarding-confirmation": {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/forwarding-confirmation", token: admin, status: 404},
		"POST /api/v1/channels/{id}/email/forwarding-check":       {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/forwarding-check", token: admin, status: 201},
		"POST /api/v1/channels/{id}/email/domain-verification":    {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/domain-verification", token: admin, status: 200},
		"POST /api/v1/channels/{id}/email/secret":                 {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/secret", token: admin, status: 200},
		"POST /api/v1/channels/{id}/email/gmail":                  {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/gmail", token: admin, status: 200},
		"DELETE /api/v1/channels/{id}/email/gmail":                {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/gmail", token: admin, status: 404},
		"POST /api/v1/channels/{id}/email/microsoft":              {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/microsoft", token: admin, status: 200},
		"DELETE /api/v1/channels/{id}/email/microsoft":            {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/microsoft", token: admin, status: 404},
		"POST /api/v1/channels/{id}/email/test-message":           {path: "/api/v1/channels/" + f.secondEmailChannelID + "/email/test-message", token: admin, status: 201},
		"POST /api/v1/channels/email/test-message":                {path: "/api/v1/channels/email/test-message", token: admin, status: 201},
		"POST /api/v1/public/web-forms/{channel_id}":              {path: "/api/v1/public/web-forms/" + f.webFormChannelID, body: map[string]any{"email": "visitor@contract.example.com", "source": "site:careers"}, status: 202},
		"POST /api/v1/public/web-forms/{channel_id}/suggestions":  {path: "/api/v1/public/web-forms/" + f.webFormChannelID + "/suggestions", body: map[string]any{"subject": "Contract question", "message": "How do I export my data?"}, status: 200},
		"POST /api/v1/public/web-forms/{channel_id}/avoided":      {path: "/api/v1/public/web-forms/" + f.webFormChannelID + "/avoided", body: map[string]any{"token": "not-a-token", "article": 1}, status: 422},
		"POST /api/v1/agent-requests/{id}/approve":                {path: "/api/v1/agent-requests/" + f.approveRequestID + "/approve", token: admin, status: 410},
		"POST /api/v1/agent-requests/{id}/reject":                 {path: "/api/v1/agent-requests/" + f.rejectRequestID + "/reject", body: map[string]any{"reason": "Not now"}, token: admin, status: 410},
		"GET /api/v1/roles":                                       {path: "/api/v1/roles", token: admin, status: 200},
		"POST /api/v1/roles":                                      {path: "/api/v1/roles", body: map[string]any{"name": "Contract new", "permissions": []string{"tags:read"}}, token: admin, status: 201},
		"GET /api/v1/roles/{id}":                                  {path: "/api/v1/roles/" + f.roleID, token: admin, status: 200},
		"PATCH /api/v1/roles/{id}":                                {path: "/api/v1/roles/" + f.roleID, body: map[string]any{"description": "Edits and reads articles"}, token: admin, status: 200},
		"DELETE /api/v1/roles/{id}":                               {path: "/api/v1/roles/" + f.spareRoleID, token: admin, status: 204},
		"POST /api/v1/roles/{id}/reset":                           {path: "/api/v1/roles/Agent/reset", token: admin, status: 200},
		"POST /api/v1/roles/{id}/restore":                         {path: "/api/v1/roles/" + f.deletedRoleID + "/restore", token: admin, status: 200},
		"PUT /api/v1/agents/{id}/roles":                           {path: "/api/v1/agents/" + f.agentID + "/roles", body: map[string]any{"roles": []string{"Agent", "Contract editors"}}, token: admin, status: 200},
		"POST " + replyDraftsPath:                                 {path: "/api/v1/conversations/" + f.conversationID + "/reply-drafts", body: map[string]any{"text": "Thanks, it is fixed."}, token: admin, status: 201},
		"POST /api/v1/support/problem-reports":                    {path: "/api/v1/support/problem-reports", body: goodReport(), token: admin, status: 201},
		"GET /api/v1/imports":                                     {path: "/api/v1/imports", token: admin, status: 200},
		"GET /api/v1/imports/{id}":                                {path: "/api/v1/imports/" + f.imports.previewed, token: admin, status: 200},
		"PUT /api/v1/imports/{id}/key":                            {path: "/api/v1/imports/" + f.imports.waitingKey + "/key", body: map[string]any{"api_key": "contract-key"}, token: admin, status: 200},
		"POST /api/v1/imports/{id}/cancel":                        {path: "/api/v1/imports/" + f.imports.waitingKey + "/cancel", token: admin, status: 200},
		"POST /api/v1/imports/{id}/start":                         {path: "/api/v1/imports/" + f.imports.previewed + "/start", token: admin, status: 200},
		"POST /api/v1/imports":                                    {path: "/api/v1/imports", body: map[string]any{"source": "freshdesk", "domain": "contract.freshdesk.com", "api_key": "contract-key"}, token: admin, status: 202},
		"GET /api/v1/imports/{id}/report":                         {path: "/api/v1/imports/" + f.imports.finished + "/report", token: admin, status: 200},
		// The import started above holds the workspace: an undo now answers 409 import_running.
		"POST /api/v1/imports/{id}/undo":                       {path: "/api/v1/imports/" + f.imports.finished + "/undo", token: admin, status: 409},
		"GET /api/v1/imports/{id}/people":                      {path: "/api/v1/imports/" + f.imports.finished + "/people", token: admin, status: 200},
		"PUT /api/v1/imports/{id}/people/{externalId}/link":    {path: "/api/v1/imports/" + f.imports.finished + "/people/102/link", body: map[string]any{"agent_id": f.agentID}, token: admin, status: 200},
		"DELETE /api/v1/imports/{id}/people/{externalId}/link": {path: "/api/v1/imports/" + f.imports.finished + "/people/102/link", token: admin, status: 200},
		// An import not kept in sync is not paused, synced or switched (409 import_state); the answers of a
		// sync are checked against the contract in import_sync_api_test.go.
		"PUT /api/v1/imports/{id}/sync":                 {path: "/api/v1/imports/" + f.imports.finished + "/sync", body: map[string]any{"paused": true}, token: admin, status: 409},
		"POST /api/v1/imports/{id}/sync":                {path: "/api/v1/imports/" + f.imports.finished + "/sync", token: admin, status: 409},
		"POST /api/v1/imports/{id}/switch":              {path: "/api/v1/imports/" + f.imports.finished + "/switch", token: admin, status: 409},
		"GET /api/v1/ai":                                {path: "/api/v1/ai", token: admin, status: 200},
		"POST /api/v1/ai/providers":                     {path: "/api/v1/ai/providers", body: map[string]any{"kind": "openai_compatible", "label": "Contract router", "base_url": "https://openrouter.ai/api/v1", "api_key": "sk-contract-0002", "models": []string{"openai/gpt-5"}}, token: admin, status: 201},
		"POST /api/v1/ai/models":                        {path: "/api/v1/ai/models", body: map[string]any{"kind": "openai_compatible", "base_url": "https://openrouter.ai/api/v1", "api_key": "sk-contract-0004"}, token: admin, status: 200},
		"PATCH /api/v1/ai/providers/{id}":               {path: "/api/v1/ai/providers/" + f.aiProviderID, body: map[string]any{"label": "Contract key renamed"}, token: admin, status: 200},
		"PUT /api/v1/ai/providers/{id}/key":             {path: "/api/v1/ai/providers/" + f.aiProviderID + "/key", body: map[string]any{"api_key": "sk-contract-0003"}, token: admin, status: 200},
		"POST /api/v1/ai/providers/{id}/check":          {path: "/api/v1/ai/providers/" + f.aiProviderID + "/check", token: admin, status: 200},
		"PUT /api/v1/ai/slots/{slot}":                   {path: "/api/v1/ai/slots/triage", body: map[string]any{"source": "provider", "provider_id": f.aiDraftsProviderID, "enabled": true}, token: admin, status: 200},
		"DELETE /api/v1/ai/providers/{id}":              {path: "/api/v1/ai/providers/" + f.aiProviderID, token: admin, status: 200},
		"GET /api/v1/ai/usage":                          {path: "/api/v1/ai/usage?month=2026-10", token: admin, status: 200},
		"GET /api/v1/ai/chat/usage":                     {path: "/api/v1/ai/chat/usage", token: admin, status: 200},
		"GET /api/v1/ai/lookup-servers":                 {path: "/api/v1/ai/lookup-servers", token: admin, status: 200},
		"POST /api/v1/ai/lookup-servers":                {path: "/api/v1/ai/lookup-servers", body: map[string]any{"label": "Contract CRM", "url": f.lookupURL, "auth_kind": "none"}, token: admin, status: 201},
		"PATCH /api/v1/ai/lookup-servers/{id}":          {path: "/api/v1/ai/lookup-servers/" + f.lookupServerID, body: map[string]any{"label": "Contract billing renamed"}, token: admin, status: 200},
		"PUT /api/v1/ai/lookup-servers/{id}/credential": {path: "/api/v1/ai/lookup-servers/" + f.lookupServerID + "/credential", body: map[string]any{"credential": "lk-contract-0002"}, token: admin, status: 200},
		"POST /api/v1/ai/lookup-servers/{id}/check":     {path: "/api/v1/ai/lookup-servers/" + f.lookupServerID + "/check", token: admin, status: 200},
		"DELETE /api/v1/ai/lookup-servers/{id}":         {path: "/api/v1/ai/lookup-servers/" + f.lookupServerID, token: admin, status: 204},
		"GET /api/v1/ai/procedures":                     {path: "/api/v1/ai/procedures", token: admin, status: 200},
		"POST /api/v1/ai/procedures":                    {path: "/api/v1/ai/procedures", body: procedureBody("Contract created"), token: admin, status: 201},
		"GET /api/v1/ai/procedures/{id}":                {path: "/api/v1/ai/procedures/" + f.procedures.id, token: admin, status: 200},
		"PATCH /api/v1/ai/procedures/{id}":              {path: "/api/v1/ai/procedures/" + f.procedures.updateID, body: map[string]any{"updated_at": f.procedures.updateSeen, "live": true}, token: admin, status: 200},
		"DELETE /api/v1/ai/procedures/{id}":             {path: "/api/v1/ai/procedures/" + f.procedures.deleteID + "?updated_at=" + url.QueryEscape(f.procedures.deleteSeen), token: admin, status: 204},
		"POST /api/v1/ai/procedures/{id}/restore":       {path: "/api/v1/ai/procedures/" + f.procedures.trashID + "/restore", body: map[string]any{"updated_at": f.procedures.trashSeen}, token: admin, status: 200},
		"GET /api/v1/ai/procedures/{id}/versions":       {path: "/api/v1/ai/procedures/" + f.procedures.id + "/versions", token: admin, status: 200},
		"POST /api/v1/ai/procedures/{id}/versions/{version}/restore": {path: "/api/v1/ai/procedures/" + f.procedures.restoreID + "/versions/1/restore",
			body: map[string]any{"updated_at": f.procedures.restoreSeen}, token: admin, status: 200},
		"GET /api/v1/ai/procedures/{id}/drafts":          {path: "/api/v1/ai/procedures/" + f.procedures.id + "/drafts?outcome=all&limit=10", token: admin, status: 200},
		"GET /api/v1/ai/procedures/suggestions/estimate": {path: "/api/v1/ai/procedures/suggestions/estimate", token: admin, status: 200},
		"POST /api/v1/ai/procedures/suggestions":         {path: "/api/v1/ai/procedures/suggestions", body: map[string]any{"confirm": true, "estimate_micro_usd": nil}, token: admin, status: 201},
		"PATCH /api/v1/ai/procedures/suggestions/{id}": {path: "/api/v1/ai/procedures/suggestions/" + f.procedures.suggestionRunID,
			body: map[string]any{"state": "cancelled"}, token: admin, status: 200},
		"GET /api/v1/ai/lookup-calls":    {path: "/api/v1/ai/lookup-calls?limit=10", token: admin, status: 200},
		"GET /api/v1/ai/draft/readiness": {path: "/api/v1/ai/draft/readiness", token: admin, status: 200},
		// The fixture's draft waits for nothing and AI did not send it: the refusals say so (#281).
		"POST /api/v1/conversations/{id}/ai-drafts/{draftId}/auto-send/stop": {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID + "/auto-send/stop", token: admin, status: 409},
		"PUT /api/v1/conversations/{id}/ai-drafts/{draftId}/check": {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID + "/check",
			body: map[string]any{"verdict": "right"}, token: admin, status: 409},
		"DELETE /api/v1/conversations/{id}/ai-drafts/{draftId}/check": {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID + "/check", token: admin, status: 409},
		"GET /api/v1/ai/auto-answer/feedback":                         {path: "/api/v1/ai/auto-answer/feedback?verdict=didnt&limit=10", token: admin, status: 200},
		// An unknown link answers the page that says it no longer works.
		"GET /f/{token}":                                              {path: "/f/unknown-feedback-token", status: 404},
		"POST /f/{token}":                                             {path: "/f/unknown-feedback-token", status: 404},
		"GET /api/v1/ai/chat/sessions":                                {path: "/api/v1/ai/chat/sessions?status=handed_off", token: admin, status: 200},
		"GET /api/v1/ai/chat/sessions/{id}":                           {path: "/api/v1/ai/chat/sessions/" + f.aiChatID, token: admin, status: 200},
		"DELETE /api/v1/ai/chat/sessions/{id}":                        {path: "/api/v1/ai/chat/sessions/" + f.aiChatID, token: admin, status: 204},
		"POST /api/v1/ai/chat/preview":                                {path: "/api/v1/ai/chat/preview", body: map[string]any{"question": "Where is my order?"}, token: admin, status: 409},
		"GET /api/v1/help-chat":                                       {path: "/api/v1/help-chat", token: admin, status: 200},
		"PUT /api/v1/help-chat/live":                                  {path: "/api/v1/help-chat/live", body: map[string]any{"live": false}, token: admin, status: 200},
		"PUT /api/v1/ai/automatic-limits":                             {path: "/api/v1/ai/automatic-limits", body: map[string]any{"per_day": 200, "per_minute": 20}, token: admin, status: 200},
		"GET /api/v1/ai/backtests":                                    {path: "/api/v1/ai/backtests", token: admin, status: 200},
		"POST /api/v1/ai/backtests":                                   {path: "/api/v1/ai/backtests", body: map[string]any{"sample_size": 50, "confirm": true, "estimate_micro_usd": nil}, token: admin, status: 201},
		"GET /api/v1/ai/backtests/estimate":                           {path: "/api/v1/ai/backtests/estimate?sample_size=50&knowledge=current", token: admin, status: 200},
		"GET /api/v1/ai/backtests/{id}":                               {path: "/api/v1/ai/backtests/" + f.backtestID, token: admin, status: 200},
		"PATCH /api/v1/ai/backtests/{id}":                             {path: "/api/v1/ai/backtests/" + f.backtestID, body: map[string]any{"state": "cancelled"}, token: admin, status: 409},
		"DELETE /api/v1/ai/backtests/{id}":                            {path: "/api/v1/ai/backtests/" + f.backtestDeleteID, token: admin, status: 204},
		"GET /api/v1/ai/backtests/{id}/rows":                          {path: "/api/v1/ai/backtests/" + f.backtestID + "/rows?score=partly", token: admin, status: 200},
		"GET /api/v1/ai/backtests/{id}/rows/{conversationId}":         {path: "/api/v1/ai/backtests/" + f.backtestID + "/rows/" + f.conversationID, token: admin, status: 200},
		"GET /api/v1/ai/backtests/{id}/sorted":                        {path: "/api/v1/ai/backtests/" + f.backtestID + "/sorted?match=matched", token: admin, status: 200},
		"GET /api/v1/ai/backtests/{id}/auto-answer":                   {path: "/api/v1/ai/backtests/" + f.backtestID + "/auto-answer", token: admin, status: 200},
		"PATCH /api/v1/workspace/satisfaction":                        {path: "/api/v1/workspace/satisfaction", body: map[string]any{"enabled": true}, token: admin, status: 200},
		"GET /r/{token}":                                              {path: "/r/unknown-rating-token", status: 404},
		"POST /r/{token}":                                             {path: "/r/unknown-rating-token", status: 404},
		"POST /api/v1/conversations/{id}/ai-drafts":                   {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts", body: map[string]any{"prompt": "Another contract draft"}, token: admin, status: 202},
		"GET /api/v1/conversations/{id}/ai-drafts":                    {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts", token: admin, status: 200},
		"GET /api/v1/conversations/{id}/ai-drafts/{draftId}":          {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID, token: admin, status: 200},
		"POST /api/v1/conversations/{id}/ai-drafts/{draftId}/discard": {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID + "/discard", token: admin, status: 200},
		// Only a written draft comes back: the built-in AI's draft answers 409 ai_draft_not_restorable.
		"POST /api/v1/conversations/{id}/ai-drafts/{draftId}/restore":       {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID + "/restore", token: admin, status: 409},
		"GET /api/v1/conversations/{id}/ai-drafts/{draftId}/files/{fileId}": {path: "/api/v1/conversations/" + f.conversationID + "/ai-drafts/" + f.aiDraftID + "/files/" + f.aiDraftID, token: admin, status: 404},
		"GET /api/v1/conversations/{id}/ai-triage":                          {path: "/api/v1/conversations/" + f.conversationID + "/ai-triage", token: admin, status: 200},
		"POST /api/v1/conversations/{id}/ai-triage":                         {path: "/api/v1/conversations/" + f.aiTriageNewConversation + "/ai-triage", token: admin, status: 202},
		"POST /api/v1/conversations/{id}/ai-triage/{suggestionId}/accept":   {path: "/api/v1/conversations/" + f.conversationID + "/ai-triage/" + f.aiTriageID + "/accept", token: admin, status: 200},
		"POST /api/v1/conversations/{id}/ai-triage/{suggestionId}/dismiss":  {path: "/api/v1/conversations/" + f.aiTriageOtherConversation + "/ai-triage/" + f.aiTriageOtherID + "/dismiss", token: admin, status: 200},
		"POST /api/v1/conversations/{id}/ai-triage/{suggestionId}/undo":     {path: "/api/v1/conversations/" + f.aiTriageAutoConversation + "/ai-triage/" + f.aiTriageAutoID + "/undo", token: admin, status: 200},
		"POST /api/v1/public/forms/{workspace_slug}":                        {path: "/api/v1/public/forms/contract-desk" /* the slug set by PATCH /api/v1/workspace/slug, which runs earlier */, body: map[string]any{"email": "visitor@contract.example.com", "source": "site:updates"}, status: 202},
		"GET /api/v1/oauth/client":                                          {path: "/api/v1/oauth/client?" + url.Values{"client_id": {f.oauthClientID}, "redirect_uri": {"http://127.0.0.1:4000/callback"}}.Encode(), status: 200},
		"POST /api/v1/oauth/authorize": {path: "/api/v1/oauth/authorize", body: map[string]any{"client_id": f.oauthClientID, "redirect_uri": "http://127.0.0.1:4000/callback",
			"response_type": "code", "code_challenge": "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM", "code_challenge_method": "S256", "state": "s"}, token: admin, status: 200},
	}
	maps.Copy(cases, kbContractCases(f))
	maps.Copy(cases, kbTemplateContractCases(f))
	maps.Copy(cases, kbReviewContractCases(f))
	return cases
}
