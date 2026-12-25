package mcpserver_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
)

// sandboxOf creates the sandbox of the workspace whose admin session is given, fills it and returns the
// sandbox's id with an agent token made inside it, as its connect screen makes one.
func (e *env) sandboxOf(admin string) (string, string) {
	e.t.Helper()
	ctx := context.Background()
	who, err := e.service.Authenticate(ctx, admin, false)
	if err != nil {
		e.t.Fatal(err)
	}
	ref, _, err := e.service.CreateSandbox(ctx, who)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := (&sandbox.Service{DB: database.New(e.pool)}).Seed(ctx, ref.ID, who.Agent.Email); err != nil {
		e.t.Fatal(err)
	}
	// The caller is a full session, so the link signs in to the sandbox with the caller's own role.
	link, err := e.service.OpenSandbox(ctx, who)
	if err != nil {
		e.t.Fatal(err)
	}
	parsed, err := url.Parse(link.URL)
	if err != nil {
		e.t.Fatal(err)
	}
	status, redeemed := e.rest(http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": strings.TrimPrefix(parsed.Fragment, "handoff=")}, "")
	if status != http.StatusOK {
		e.t.Fatalf("redeem status=%d body=%v", status, redeemed)
	}
	return ref.ID, e.token(redeemed["token"].(string), "sandbox agent", "", sendPermissions)
}

// What an AI agent does in a sandbox is practice: none of it reaches the funnel.
func TestNothingDoneInASandboxReachesTheFunnel(t *testing.T) {
	funnel := &recordingFunnel{}
	e := newEnvMCP(t, func(config *httpapi.Config) { config.Funnel = funnel }, nil,
		func(config *mcpserver.Config) { config.Funnel = funnel })
	w := e.newWorkspace("Practice Desk", "admin@practice.example.com")
	_, token := e.sandboxOf(w.admin)
	funnel.take()

	session := e.connectTraced(mcpserver.Path, token, "trace-sandbox-001")
	e.ok(session, "colliedesk_whoami", nil)
	found := e.ok(session, "colliedesk_inbox_search", map[string]any{"status": "open"})
	first := found["conversations"].([]any)[0].(map[string]any)
	read := e.ok(session, "colliedesk_conversation_get", map[string]any{"conversation_id": first["id"]})
	e.ok(session, "colliedesk_reply_send", map[string]any{"conversation_id": first["id"], "body": "We are on it.",
		"seen_reply_number": read["latest_reply_number"]})

	if events := funnel.take(); len(events) != 0 {
		t.Errorf("a sandbox recorded %+v, want nothing", events)
	}
}
