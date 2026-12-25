package httpapi

import (
	"net/http"
)

// updateWorkspaceSatisfaction answers PATCH /api/v1/workspace/satisfaction: ratings on or off (#120). Off
// cancels the requests still waiting; the answer says how many, and whether a request can go out now.
func (a *API) updateWorkspaceSatisfaction(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(request, &input); err != nil || input.Enabled == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send {\"enabled\": true} to ask customers for a rating after a resolve, or false to stop.")
		return
	}
	settings, err := a.store.SetSatisfaction(request.Context(), principal(request).Workspace.ID, *input.Enabled)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, settings)
}
