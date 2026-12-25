package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The web app says which workspace its tab shows. Where the sandbox and the workspace share one address
// they share the cookie, so a tab left in the sandbox would otherwise act on the real workspace.
func TestATabOpenedInAnotherWorkspaceActsOnNothing(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	connectEmail(t, d.api, d.admin, "support@acme.example.com")
	contact := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Real Customer", "email": "real@customer.example.com"})
	conversation := create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Real order"})
	real := workspaceID(t, d.api, d.admin)
	other := queryString(t, d.pool, `SELECT id::text FROM workspaces WHERE sandbox_of=$1`, real)

	// send makes the request a browser makes on the workspace's cookie; tab is the header, "-" for none.
	send := func(method, path string, body any, tab, key string) *httptest.ResponseRecorder {
		t.Helper()
		req := newRequest(t, method, path, body, "", &http.Cookie{Name: "colliedesk_session", Value: d.admin})
		req.Header.Set("Origin", testOrigin)
		if tab != "-" {
			req.Header.Set("X-Workspace-Id", tab)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		return serve(d.api, req)
	}
	written := func() string {
		return queryString(t, d.pool, `SELECT (SELECT count(*) FROM messages WHERE workspace_id=$1)::text || ' messages, ' ||
			(SELECT count(*) FROM channel_outbox WHERE workspace_id=$1)::text || ' queued'`, real)
	}
	before := written()
	messages := "/api/v1/conversations/" + conversation + "/messages"
	reply := map[string]any{"kind": "outgoing", "body": "Practice reply."}

	for _, tab := range []string{other, "not-a-workspace", ""} {
		for _, refused := range []*httptest.ResponseRecorder{
			send(http.MethodGet, "/api/v1/conversations", nil, tab, ""),
			send(http.MethodPost, messages, reply, tab, "press-1"),
		} {
			wantResponse(t, refused, http.StatusConflict, "workspace_changed")
			if cookie := cookieSet(refused, "colliedesk_session"); cookie != nil {
				t.Errorf("tab %q: the refusal set the session cookie %v", tab, cookie)
			}
		}
	}
	if after := written(); after != before {
		t.Fatalf("a tab of another workspace wrote: %s, was %s", after, before)
	}
	// A token's call is held to the header too.
	token := issueToken(t, d.api, d.admin, "bot", "send").Token
	asToken := newRequest(t, http.MethodGet, "/api/v1/conversations", nil, token, nil)
	asToken.Header.Set("X-Workspace-Id", other)
	wantResponse(t, serve(d.api, asToken), http.StatusConflict, "workspace_changed")

	wantResponse(t, send(http.MethodGet, "/api/v1/conversations", nil, "-", ""), http.StatusOK, "")
	wantResponse(t, send(http.MethodGet, "/api/v1/conversations", nil, real, ""), http.StatusOK, "")
	// The refused press used up nothing: the same key sends once the tab is the workspace's.
	wantResponse(t, send(http.MethodPost, messages, reply, real, "press-1"), http.StatusCreated, "")
	if after := written(); after == before {
		t.Fatalf("the reply of the right tab wrote nothing: %s", after)
	}
	// Signing out works from any tab.
	wantResponse(t, send(http.MethodPost, "/api/v1/auth/logout", nil, other, ""), http.StatusNoContent, "")
}
