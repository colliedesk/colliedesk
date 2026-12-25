package mcpserver_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// clientHeaders sends the bearer token with the User-Agent and X-Anthropic-Client headers an AI app sends.
type clientHeaders struct{ token, userAgent, vendor string }

func (h clientHeaders) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("User-Agent", h.userAgent)
	req.Header.Set("X-Anthropic-Client", h.vendor)
	return http.DefaultTransport.RoundTrip(req)
}

// connectAs connects as the named client on protocol revision protocol ("" for the SDK's newest).
func (e *env) connectAs(token, clientName, clientVersion, protocol string, headers clientHeaders) *mcp.ClientSession {
	e.t.Helper()
	headers.token = token
	client := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: clientVersion}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: e.server.URL + mcpserver.Path, HTTPClient: &http.Client{Transport: headers},
		DisableStandaloneSSE: true, MaxRetries: -1}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	session, err := client.Connect(ctx, transport, &mcp.ClientSessionOptions{ProtocolVersion: protocol})
	if err != nil {
		e.t.Fatalf("connect: %v", err)
	}
	e.t.Cleanup(func() { _ = session.Close() })
	return session
}

// onlyEvent is the single event called name among events.
func onlyEvent(t *testing.T, label string, events []funnelEvent, name string) funnelEvent {
	t.Helper()
	found := named(events, name)
	if len(found) != 1 {
		t.Fatalf("%s: %d %s events in %+v, want exactly one", label, len(found), name, events)
	}
	return found[0]
}

func wantProperties(t *testing.T, label string, got map[string]any, want map[string]any) {
	t.Helper()
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s: %s = %#v, want %#v (%v)", label, key, got[key], value, got)
		}
	}
}

// A session id as PostHog's MCP Analytics docs write it: ses_ and 32 hex characters.
var sessionIDShape = regexp.MustCompile(`^ses_[0-9a-f]{32}$`)

// PostHog's MCP Analytics dashboards read only $mcp_tool_call events with $mcp_source
// "posthog_mcp_analytics", the tool, the server, a boolean error flag, a number of milliseconds and a
// session id (posthog.com/docs/mcp-analytics/installation/other-languages). Each tool call sends one,
// keyed by the workspace id like every funnel event, with the client named by its own headers and, on
// revision 2026-07-28, by the clientInfo and protocolVersion of the request's _meta.
func TestEveryToolCallIsSentInPostHogMCPAnalyticsShape(t *testing.T) {
	e, funnel := newFunnelEnv(t)
	w := e.newWorkspace("Analytics Calls", "admin@analytics-calls.example.com")
	session := e.connectAs(w.read, "claude-code", "2.1.0", "", clientHeaders{userAgent: "claude-code/2.1.0 (cli)", vendor: "claude-code"})
	funnel.take()

	e.ok(session, "colliedesk_whoami", nil)
	ok := onlyEvent(t, "whoami", funnel.take(), "$mcp_tool_call")
	if ok.workspace != w.id {
		t.Errorf("whoami: distinct id = %q, want the workspace id %q", ok.workspace, w.id)
	}
	wantProperties(t, "whoami", ok.properties, map[string]any{
		"$mcp_source": "posthog_mcp_analytics", "$mcp_tool_name": "colliedesk_whoami", "$mcp_resource_name": "colliedesk_whoami",
		"$mcp_server_name": "colliedesk", "$mcp_server_version": "9.8.7-test", "$mcp_is_error": false,
		"$mcp_client_user_agent": "claude-code/2.1.0 (cli)", "$mcp_vendor_client": "claude-code",
		"$mcp_client_name": "claude-code", "$mcp_client_version": "2.1.0", "$mcp_protocol_version": "2026-07-28",
		"token": "agent_token", "outcome": "ok", "error_type": "",
	})
	if _, isNumber := ok.properties["$mcp_duration_ms"].(int64); !isNumber {
		t.Errorf("whoami: $mcp_duration_ms missing or not a number: %v", ok.properties)
	}
	firstSession, _ := ok.properties["$session_id"].(string)
	if !sessionIDShape.MatchString(firstSession) {
		t.Errorf("whoami: $session_id = %q, want ses_ and 32 hex characters", firstSession)
	}
	for _, key := range []string{"$mcp_error_type", "$mcp_error_message", "$mcp_intent"} {
		if _, has := ok.properties[key]; has {
			t.Errorf("whoami: a call that worked carries %s: %v", key, ok.properties)
		}
	}

	e.refused(session, "colliedesk_saved_reply_create", map[string]any{"title": "t", "body": "b"})
	refused := onlyEvent(t, "refused", funnel.take(), "$mcp_tool_call")
	wantProperties(t, "refused", refused.properties, map[string]any{
		"$mcp_tool_name": "colliedesk_saved_reply_create", "$mcp_is_error": true, "$mcp_error_type": "permission",
		"outcome": "refused", "error_type": "permission_missing",
	})
	// The server keeps no session, so each call is its own: a session id never joins two calls.
	if refused.properties["$session_id"] == firstSession {
		t.Errorf("two calls share the session id %q", firstSession)
	}
}

// The MCP clients insight of the dashboard counts $mcp_initialize events: one for each connection of a
// client on a revision before 2026-07-28 (the last one with an initialize request), naming the client
// as that request does.
func TestEveryConnectionIsSentAsAnMCPAnalyticsInitialize(t *testing.T) {
	e, funnel := newFunnelEnv(t)
	w := e.newWorkspace("Analytics Connect", "admin@analytics-connect.example.com")
	funnel.take()

	e.connectAs(w.read, "claude-code", "2.1.0", "2025-11-25", clientHeaders{userAgent: "claude-code/2.1.0 (cli)", vendor: "claude-code"})
	initialize := onlyEvent(t, "connect", funnel.take(), "$mcp_initialize")
	if initialize.workspace != w.id {
		t.Errorf("connect: distinct id = %q, want the workspace id %q", initialize.workspace, w.id)
	}
	wantProperties(t, "connect", initialize.properties, map[string]any{
		"$mcp_source": "posthog_mcp_analytics", "$mcp_server_name": "colliedesk", "$mcp_server_version": "9.8.7-test",
		"$mcp_client_name": "claude-code", "$mcp_client_version": "2.1.0", "$mcp_protocol_version": "2025-11-25",
		"$mcp_client_user_agent": "claude-code/2.1.0 (cli)", "$mcp_vendor_client": "claude-code",
	})
	if !sessionIDShape.MatchString(fmt.Sprint(initialize.properties["$session_id"])) {
		t.Errorf("connect: $session_id = %v, want ses_ and 32 hex characters", initialize.properties["$session_id"])
	}
}

// A header is cut to 256 characters, as PostHog asks, so a client cannot fill the event.
func TestMCPAnalyticsClientHeadersAreCut(t *testing.T) {
	e, funnel := newFunnelEnv(t)
	w := e.newWorkspace("Analytics Long", "admin@analytics-long.example.com")
	session := e.connectAs(w.read, "c", "1", "", clientHeaders{userAgent: strings.Repeat("u", 300), vendor: "v"})
	funnel.take()

	e.ok(session, "colliedesk_whoami", nil)
	event := onlyEvent(t, "long", funnel.take(), "$mcp_tool_call")
	if got := event.properties["$mcp_client_user_agent"]; got != strings.Repeat("u", 256) {
		t.Errorf("$mcp_client_user_agent = %d characters, want 256", len(fmt.Sprint(got)))
	}
}

// Operator tools run the whole server, not a workspace: no MCP Analytics event either.
func TestOperatorCallsSendNoMCPAnalyticsEvents(t *testing.T) {
	e, funnel := newFunnelEnv(t)
	session := e.connectTraced(mcpserver.OperatorPath, operatorToken(t, e), "trace-analytics-op")
	e.ok(session, "colliedesk_operator_whoami", nil)
	if events := funnel.take(); len(events) != 0 {
		t.Errorf("operator connection and call recorded %+v, want nothing", events)
	}
}
