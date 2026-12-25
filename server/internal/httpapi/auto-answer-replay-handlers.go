package httpapi

import (
	"errors"
	"net/http"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// getAIBacktestAutoAnswer answers GET /api/v1/ai/backtests/{id}/auto-answer: a replay of past conversations
// as auto-answer reads it (#281, docs/user/ai-backtest.md "Auto-answer on replay"): drafted, sendable as
// written, handed to a person, wrong, and whether this run opens AI sending by itself.
func (a *API) getAIBacktestAutoAnswer(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	if !isUUID(id) {
		writeError(response, http.StatusNotFound, "not_found", "No backtest with that id in this workspace.")
		return
	}
	replay, err := a.store.AutoAnswerReplayOf(request.Context(), principal(request).Workspace.ID, id)
	if errors.Is(err, store.ErrReplayNotFound) {
		// The same answer for a run that never existed and for another workspace's.
		writeError(response, http.StatusNotFound, "not_found", "No backtest with that id in this workspace.")
		return
	}
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, replay)
}
