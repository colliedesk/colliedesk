package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/lookup"
)

// Lookup servers (docs/user/ai.md, "Look up customer data"): the MCP servers reply drafts read from.

func (a *API) listAILookupServers(response http.ResponseWriter, request *http.Request) {
	list, err := a.ai.LookupServers(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeLookupError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, list)
}

func (a *API) addAILookupServer(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Label      string `json:"label"`
		URL        string `json:"url"`
		AuthKind   string `json:"auth_kind"`
		HeaderName string `json:"header_name"`
		Credential string `json:"credential"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send label, url, auth_kind (none, bearer or header) and, to sign in, credential and for header its header_name.")
		return
	}
	// The credential never enters the fingerprint (it is a secret, and a fingerprint is a plain hash): a
	// label is unique in the workspace, so the label and address already name one server.
	fingerprint := []string{input.Label, input.URL, input.AuthKind, input.HeaderName}
	a.createOnce(response, request, addAILookupServerOperation, fingerprint, func(ctx context.Context) (any, error) {
		server, err := a.ai.AddLookupServer(ctx, principal(request).Workspace.ID, aiActor(request), ai.LookupServerInput{
			Label: input.Label, URL: input.URL, AuthKind: input.AuthKind, HeaderName: input.HeaderName, Credential: input.Credential})
		if err != nil {
			writeLookupError(response, err)
			return nil, errAnswered
		}
		return server, nil
	})
}

func (a *API) updateAILookupServer(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Label   *string `json:"label"`
		Enabled *bool   `json:"enabled"`
		Tools   *[]struct {
			Name             string  `json:"name"`
			Fingerprint      string  `json:"fingerprint"`
			CustomerArgument *string `json:"customer_argument"`
			AnyCustomer      bool    `json:"any_customer"`
		} `json:"tools"`
		Reviewed []struct {
			Name        string `json:"name"`
			Fingerprint string `json:"fingerprint"`
		} `json:"reviewed"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request",
			"Send label, enabled, tools (the whole allowed list, each with name, fingerprint and customer_argument or any_customer) or reviewed. A server's url never changes: add the new address as another server.")
		return
	}
	change := ai.LookupServerChange{Label: input.Label, Enabled: input.Enabled}
	if input.Tools != nil {
		choices := []ai.LookupToolChoice{}
		for _, tool := range *input.Tools {
			choices = append(choices, ai.LookupToolChoice(tool))
		}
		change.Tools = &choices
	}
	for _, seen := range input.Reviewed {
		change.Reviewed = append(change.Reviewed, ai.LookupToolSeen(seen))
	}
	server, err := a.ai.UpdateLookupServer(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), change)
	if err != nil {
		writeLookupError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, server)
}

func (a *API) setAILookupServerCredential(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Credential string `json:"credential"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send credential, the server's new credential.")
		return
	}
	server, err := a.ai.SetLookupCredential(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), input.Credential)
	if err != nil {
		writeLookupError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, server)
}

func (a *API) checkAILookupServer(response http.ResponseWriter, request *http.Request) {
	server, err := a.ai.CheckLookupServer(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"))
	if err != nil {
		writeLookupError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, server)
}

func (a *API) removeAILookupServer(response http.ResponseWriter, request *http.Request) {
	if err := a.ai.RemoveLookupServer(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id")); err != nil {
		writeLookupError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (a *API) listAILookupCalls(response http.ResponseWriter, request *http.Request) {
	limit := ai.MaxLookupCallsPage
	if value := request.URL.Query().Get("limit"); value != "" {
		limit, _ = strconv.Atoi(value)
	}
	calls, next, err := a.ai.LookupCalls(request.Context(), principal(request).Workspace.ID, request.URL.Query().Get("before"), limit)
	if err != nil {
		writeLookupError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": calls, "next_before": next})
}

// lookupCheckMessage says what to do about a server that could not be read.
func lookupCheckMessage(code lookup.Code) string {
	why := map[lookup.Code]string{
		lookup.Timeout:         "The server did not answer in time.",
		lookup.Unreachable:     "The server could not be reached. Check the address and that it is running.",
		lookup.BlockedAddress:  "That address is on a private network. A lookup server must be public, unless the server operator allows private addresses.",
		lookup.Auth:            "The server refused the credential.",
		lookup.InvalidResponse: "The address did not answer as an MCP server over Streamable HTTP. Use the address of its MCP endpoint; a redirect is not followed.",
		lookup.TooLarge:        "The server's answer is too large.",
		lookup.ToolError:       "The server answered with an error.",
	}
	return why[code] + " Nothing was saved."
}

func writeLookupError(response http.ResponseWriter, err error) {
	var check *ai.LookupCheckError
	var tool *ai.LookupToolError
	switch {
	case errors.As(err, &check):
		writeJSON(response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(response, map[string]any{
			"code": "lookup_check_failed", "check_error_code": string(check.Code), "message": lookupCheckMessage(check.Code),
		})})
	case errors.As(err, &tool):
		status, code := http.StatusBadRequest, "invalid_request"
		if tool.Changed {
			status, code = http.StatusConflict, "lookup_tool_changed"
		}
		writeJSON(response, status, map[string]any{"error": errorBody(response, map[string]any{"code": code, "message": tool.Message, "tool": tool.Tool})})
	case errors.Is(err, ai.ErrLookupNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No lookup server with that id in this workspace.")
	case errors.Is(err, ai.ErrLookupLimit):
		writeError(response, http.StatusConflict, "lookup_server_limit", "A workspace can have 5 lookup servers. Remove one to add another.")
	case errors.Is(err, ai.ErrLookupNameTaken):
		writeError(response, http.StatusConflict, "lookup_server_name_taken", "Another lookup server of this workspace has that name.")
	case errors.Is(err, ai.ErrLookupToolLimit):
		writeError(response, http.StatusConflict, "lookup_tool_limit", "A workspace can allow 10 lookup tools over all its servers. Turn one off first. Nothing changed.")
	case errors.Is(err, ai.ErrLookupNoCredential):
		writeError(response, http.StatusConflict, "lookup_no_credential", "This server was added without a credential. To sign in to it, remove it and add it again.")
	case errors.Is(err, ai.ErrKeysMissing):
		logMissingSettings("ai_provider_keys", "MAILBOX_TOKEN_KEYS")
		writeError(response, http.StatusConflict, "secret_keys_missing", "This server cannot store credentials yet: its key that encrypts them is not set up, so ask whoever runs it. Nothing was saved.")
	default:
		writeAIError(response, err)
	}
}
