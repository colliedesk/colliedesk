package httpapi

import "net/http"

// getAutoAnswerReadiness answers GET /api/v1/ai/draft/readiness: which knowledge base articles AI would
// answer by itself (shadow auto-answer, #281), from people's labels across the workspace.
func (a *API) getAutoAnswerReadiness(response http.ResponseWriter, request *http.Request) {
	readiness, err := a.store.AutoAnswerReadinessOf(request.Context(), principal(request).Workspace.ID, a.now())
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, readiness)
}
