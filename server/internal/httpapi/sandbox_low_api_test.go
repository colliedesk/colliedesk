package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

// An Admin who opens an agent's link is held to the Agent role there, and is told how to get their own
// roles back instead of being sent to ask themselves.
func TestALimitedSandboxSessionSaysToOpenItFromSettings(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	inside := d.enter(t, customToken(t, d.api, d.admin, "bot", "team:create_tokens", "conversations:read"))

	refused := request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, inside, nil)

	wantResponse(t, refused, http.StatusForbidden, "permission_missing")
	for _, want := range []string{"Agent rights", "workspace:update", "open it again from Settings in your workspace"} {
		if !strings.Contains(refused.Body.String(), want) {
			t.Errorf("answer lacks %q: %s", want, refused.Body)
		}
	}
	if strings.Contains(refused.Body.String(), "Ask someone") {
		t.Errorf("sends the Admin to ask someone: %s", refused.Body)
	}

	// Someone whose own roles lack the permission is still told who can give it.
	agent := d.invite(t, "agent@acme.example.com", "agent")
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, d.enter(t, customToken(t, d.api, agent, "bot", "team:create_tokens", "conversations:read")), nil),
		http.StatusForbidden, "permission_missing")
	plain := request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, d.enter(t, agent), nil)
	if !strings.Contains(plain.Body.String(), "Ask someone who can change roles") {
		t.Errorf("an agent: %s", plain.Body)
	}
}

// Deactivating a person ends their sessions and tokens in the sandbox for good, as in the workspace.
func TestReactivatingAPersonBringsNoSandboxSessionBack(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	agent := d.invite(t, "agent@acme.example.com", "agent")
	inside := d.enter(t, agent)
	token := issueToken(t, d.api, inside, "bot", "send").Token
	adminInside := d.enter(t, d.admin)
	id := queryString(t, d.pool, `SELECT a.id::text FROM agents a JOIN workspaces w ON w.id=a.workspace_id WHERE w.sandbox_of IS NULL AND a.email='agent@acme.example.com'`)
	live := func() string {
		return queryString(t, d.pool, `SELECT count(*)::text FROM sessions s JOIN agents a ON a.id=s.agent_id JOIN workspaces w ON w.id=s.workspace_id
			WHERE w.sandbox_of IS NOT NULL AND a.email='agent@acme.example.com' AND s.revoked_at IS NULL`)
	}
	set := func(active bool) {
		t.Helper()
		wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/agents/"+id, map[string]any{"active": active}, d.admin, nil), http.StatusOK, "")
	}
	answers := func(want int) {
		t.Helper()
		for name, credential := range map[string]string{"session": inside, "token": token} {
			if got := request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, credential, nil).Code; got != want {
				t.Errorf("sandbox %s = %d, want %d", name, got, want)
			}
		}
	}

	// Saying an active person is active ends nothing.
	set(true)
	answers(http.StatusOK)
	set(false)
	if got := live(); got != "0" {
		t.Errorf("%s sandbox sessions live after deactivation", got)
	}
	answers(http.StatusUnauthorized)
	// A revocation that did not happen then still happens before they are active again.
	if _, err := d.pool.Exec(t.Context(), `UPDATE sessions SET revoked_at=NULL WHERE agent_id IN (SELECT a.id FROM agents a
		JOIN workspaces w ON w.id=a.workspace_id WHERE w.sandbox_of IS NOT NULL AND a.email='agent@acme.example.com')`); err != nil {
		t.Fatal(err)
	}
	set(true)
	answers(http.StatusUnauthorized)
	// Someone else's session in the sandbox is untouched.
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, adminInside, nil), http.StatusOK, "")
}
