package mcpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// analytics sends each tool call and each connection of a workspace in the shape PostHog's MCP
// Analytics reads ($mcp_tool_call, $mcp_initialize with $mcp_source "posthog_mcp_analytics"; see
// posthog.com/docs/mcp-analytics/installation/other-languages), through the same funnel as
// mcp_tool_called, so it is sent from Colliedesk Cloud only and the same opt-outs turn it off. It never
// carries the arguments, the answer, an error's text or an intent: those can hold a customer's words.
// A nil funnel sends nothing.
type analytics struct {
	funnel  httpapi.FunnelRecorder
	version string
}

// serverName names this server on every event; PostHog tells servers apart by it.
const serverName = "colliedesk"

// headerLimit is the longest header value PostHog takes.
const headerLimit = 256

// descriptionLimit is the longest tool description PostHog takes.
const descriptionLimit = 2048

func (a analytics) common(who caller) map[string]any {
	properties := map[string]any{
		"$mcp_source":         "posthog_mcp_analytics",
		"$mcp_server_name":    serverName,
		"$mcp_server_version": a.version,
		// The server keeps no session (Streamable HTTP, stateless), so each request is its own session.
		"$session_id": newSessionID(),
	}
	if who.userAgent != "" {
		properties["$mcp_client_user_agent"] = who.userAgent
	}
	if who.vendor != "" {
		properties["$mcp_vendor_client"] = who.vendor
	}
	return properties
}

// toolCall sends one $mcp_tool_call for a call to a tool this server has.
func (a analytics) toolCall(who caller, request *mcp.CallToolRequest, spec Spec, e ending, took time.Duration) {
	if a.funnel == nil || who.workspace == "" || who.sandbox {
		return
	}
	properties := a.common(who)
	if request != nil && request.Params != nil {
		clientFromMeta(request.Params.GetMeta(), properties)
	}
	properties["$mcp_tool_name"] = spec.Name
	properties["$mcp_resource_name"] = spec.Name
	properties["$mcp_tool_description"] = truncate(spec.Description, descriptionLimit)
	properties["$mcp_is_error"] = e.outcome == outcomeRefused || e.outcome == outcomeError
	properties["$mcp_duration_ms"] = took.Milliseconds()
	properties["token"], properties["outcome"], properties["error_type"] = who.token, e.outcome, e.errorType
	if properties["$mcp_is_error"] == true {
		properties["$mcp_error_type"] = errorTypeFor(e.errorType)
	}
	a.funnel.Record("$mcp_tool_call", who.workspace, properties)
}

// initialize sends one $mcp_initialize for a connection, naming the client as it named itself.
func (a analytics) initialize(ctx context.Context, request mcp.Request, result mcp.Result) {
	who := callerOf(ctx)
	if a.funnel == nil || who.workspace == "" || who.sandbox {
		return
	}
	properties := a.common(who)
	properties["token"] = who.token
	if params, ok := request.GetParams().(*mcp.InitializeParams); ok && params != nil && params.ClientInfo != nil {
		properties["$mcp_client_name"] = truncate(params.ClientInfo.Name, headerLimit)
		properties["$mcp_client_version"] = truncate(params.ClientInfo.Version, headerLimit)
	}
	if answer, ok := result.(*mcp.InitializeResult); ok && answer != nil {
		properties["$mcp_protocol_version"] = truncate(answer.ProtocolVersion, headerLimit)
	}
	a.funnel.Record("$mcp_initialize", who.workspace, properties)
}

// clientFromMeta names the client and the protocol revision from a request's _meta, where a client on
// revision 2026-07-28 or later sends them with every request instead of an initialize handshake.
func clientFromMeta(meta map[string]any, properties map[string]any) {
	if info, ok := meta[mcp.MetaKeyClientInfo].(map[string]any); ok {
		if name, ok := info["name"].(string); ok && name != "" {
			properties["$mcp_client_name"] = truncate(name, headerLimit)
		}
		if version, ok := info["version"].(string); ok && version != "" {
			properties["$mcp_client_version"] = truncate(version, headerLimit)
		}
	}
	if version, ok := meta[mcp.MetaKeyProtocolVersion].(string); ok && version != "" {
		properties["$mcp_protocol_version"] = truncate(version, headerLimit)
	}
}

// errorTypeFor maps the fixed error type of a call to the labels PostHog's dashboards group by.
func errorTypeFor(errorType string) string {
	switch errorType {
	case "permission_missing", "forbidden", "person_only", "token_invalid", "no_bearer":
		return "permission"
	case "invalid_arguments", "rejected", "too_large":
		return "validation"
	case "not_found", "conflict", "plan_refused", "workspace_locked":
		return "api_4xx"
	case "unavailable":
		return "api_5xx"
	case "rate_limited":
		return "rate_limited"
	case "internal", "panic":
		return "internal"
	}
	return "Error"
}

// newSessionID is ses_ and 32 random hex characters.
func newSessionID() string {
	var random [16]byte
	_, _ = rand.Read(random[:])
	return "ses_" + hex.EncodeToString(random[:])
}

// truncate keeps the first limit characters of text, with no note of the cut: PostHog only stores it.
func truncate(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}
