package httpapi

import (
	"net/http"

	"github.com/colliedesk/colliedesk/server/internal/netguard"
)

// getAutoAnswerReadiness answers GET /api/v1/ai/draft/readiness: which knowledge base articles AI would
// answer by itself (shadow auto-answer, #281), from people's labels across the workspace.
func (a *API) getAutoAnswerReadiness(response http.ResponseWriter, request *http.Request) {
	readiness, err := a.store.AutoAnswerReadinessOf(request.Context(), principal(request).Workspace.ID, a.now(), a.config.Email.TrustedAuthServID != "", netguard.LinkableOrigin(a.config.Origin, a.config.AI.AllowPrivateBaseURLs))
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, readiness)
}

// stopAIDraftAutoSend answers POST …/ai-drafts/{draftId}/auto-send/stop: Stop, or Use draft.
func (a *API) stopAIDraftAutoSend(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Reason string `json:"reason"`
	}
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &input); err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "Send nothing, or reason stopped or used_or_discarded.")
			return
		}
	}
	draft, err := a.ai.StopAutoSend(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), request.PathValue("draftId"), input.Reason)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, draft)
}

// setAIDraftCheck answers PUT …/ai-drafts/{draftId}/check: a person's right or wrong on a reply AI sent.
func (a *API) setAIDraftCheck(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Verdict string `json:"verdict"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send verdict right or wrong.")
		return
	}
	check, err := a.ai.SetAutoAnswerCheck(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), request.PathValue("draftId"), input.Verdict)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, check)
}

// removeAIDraftCheck answers DELETE …/ai-drafts/{draftId}/check: takes the check, and its label, back.
func (a *API) removeAIDraftCheck(response http.ResponseWriter, request *http.Request) {
	if err := a.ai.RemoveAutoAnswerCheck(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), request.PathValue("draftId")); err != nil {
		writeAIError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}
