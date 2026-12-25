package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/ai"
)

// AI backtests (docs/user/ai-backtest.md): an estimate, a confirmed start, the report, its rows side by
// side, a stop and a delete. The worker writes and grades the drafts; these handlers only read and queue.

func (a *API) listAIBacktests(response http.ResponseWriter, request *http.Request) {
	workspaceID := principal(request).Workspace.ID
	runs, err := a.ai.BacktestRuns(request.Context(), workspaceID)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	var first *ai.BacktestFirstRun
	if len(runs) == 0 {
		if first, err = a.ai.BacktestFirstRunState(request.Context(), workspaceID); err != nil {
			writeBacktestError(response, err)
			return
		}
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": runs, "first_run": first})
}

func backtestInputFromQuery(request *http.Request) (ai.BacktestInput, bool) {
	query := request.URL.Query()
	input := ai.BacktestInput{Knowledge: query.Get("knowledge")}
	if size := query.Get("sample_size"); size != "" {
		n, err := strconv.Atoi(size)
		if err != nil {
			return input, false
		}
		input.SampleSize = n
	}
	if source := query.Get("judge_source"); source != "" {
		input.Judge = &ai.BacktestModelInput{Source: source, ProviderID: query.Get("judge_provider_id"), Model: query.Get("judge_model")}
	}
	// draft=<source>:<provider_id>:<model>, once per model of a comparison (a model may hold a colon).
	for _, draft := range query["draft"] {
		parts := strings.SplitN(draft, ":", 3)
		if len(parts) != 3 {
			return input, false
		}
		input.Drafts = append(input.Drafts, ai.BacktestModelInput{Source: parts[0], ProviderID: parts[1], Model: parts[2]})
	}
	input.SampleOf, input.Purpose = query.Get("sample_of"), query.Get("purpose")
	input.Procedures = query["procedures"]
	return input, true
}

func (a *API) estimateAIBacktest(response http.ResponseWriter, request *http.Request) {
	input, ok := backtestInputFromQuery(request)
	if !ok {
		writeError(response, http.StatusBadRequest, "invalid_request",
			"sample_size is a number from 1 to 1000; each draft is source:provider_id:model (server::model for the server's provider).")
		return
	}
	estimate, err := a.ai.EstimateBacktest(request.Context(), principal(request).Workspace.ID, input)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, estimate)
}

func (a *API) startAIBacktest(response http.ResponseWriter, request *http.Request) {
	var input struct {
		ai.BacktestInput
		Confirm bool `json:"confirm"`
		// Raw, to tell a null estimate (none was priced) from one left out.
		EstimateRaw json.RawMessage `json:"estimate_micro_usd"`
	}
	var estimate *int64
	err := decodeJSON(request, &input)
	if err == nil && len(input.EstimateRaw) > 0 {
		err = json.Unmarshal(input.EstimateRaw, &estimate)
	}
	if err != nil || !input.Confirm || len(input.EstimateRaw) == 0 {
		writeError(response, http.StatusBadRequest, "invalid_request",
			"Read the estimate first (GET /api/v1/ai/backtests/estimate), show it to the person, then send the same input with confirm true "+
				"and its estimate_micro_usd (null when it had none).")
		return
	}
	who := principal(request)
	fingerprint := []string{strconv.Itoa(input.SampleSize), input.Knowledge}
	if input.Judge != nil {
		fingerprint = append(fingerprint, input.Judge.Source, input.Judge.ProviderID, input.Judge.Model)
	}
	for _, draft := range input.Drafts {
		fingerprint = append(fingerprint, "draft", draft.Source, draft.ProviderID, draft.Model)
	}
	fingerprint = append(fingerprint, "sample_of", input.SampleOf)
	if input.Purpose != "" {
		fingerprint = append(fingerprint, "purpose", input.Purpose)
	}
	for _, procedure := range input.Procedures {
		fingerprint = append(fingerprint, "procedure", procedure)
	}
	if estimate != nil {
		fingerprint = append(fingerprint, strconv.FormatInt(*estimate, 10))
	}
	a.createOnce(response, request, startAIBacktestOperation, fingerprint, func(ctx context.Context) (any, error) {
		run, err := a.ai.StartBacktest(ctx, who.Workspace.ID, aiActor(request), input.BacktestInput, "manual", estimate)
		if err != nil {
			writeBacktestError(response, err)
			return nil, errAnswered
		}
		return run, nil
	})
}

func (a *API) getAIBacktest(response http.ResponseWriter, request *http.Request) {
	run, err := a.ai.BacktestRunByID(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, run)
}

func (a *API) stopAIBacktest(response http.ResponseWriter, request *http.Request) {
	var input struct {
		State string `json:"state"`
	}
	if err := decodeJSON(request, &input); err != nil || input.State != ai.TaskCancelled {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send state cancelled to stop the backtest; start another with POST /api/v1/ai/backtests.")
		return
	}
	run, err := a.ai.CancelBacktest(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), aiActor(request))
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, run)
}

func (a *API) deleteAIBacktest(response http.ResponseWriter, request *http.Request) {
	if err := a.ai.DeleteBacktest(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), aiActor(request)); err != nil {
		writeBacktestError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func backtestRowFilter(request *http.Request) (ai.BacktestRowFilter, error) {
	query := request.URL.Query()
	filter := ai.BacktestRowFilter{Score: query.Get("score"), Cause: query.Get("cause"), TagID: query.Get("tag"), AutoAnswer: query.Get("auto_answer"),
		Procedure: query.Get("procedure")}
	switch query.Get("handed_off") {
	case "", "false":
	case "true":
		filter.HandedOff = true
	default:
		return filter, &ai.InvalidError{Message: "handed_off is true or false."}
	}
	var err error
	if filter.Before, err = ai.BacktestPositionCursor(query.Get("before")); err != nil {
		return filter, err
	}
	if limit := query.Get("limit"); limit != "" {
		n, convErr := strconv.Atoi(limit)
		if convErr != nil || n < 1 {
			return filter, &ai.InvalidError{Message: "limit is 1 to 100."}
		}
		filter.Limit = n
	}
	return filter, nil
}

func (a *API) listAIBacktestRows(response http.ResponseWriter, request *http.Request) {
	filter, err := backtestRowFilter(request)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	page, err := a.ai.BacktestRows(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), filter)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func (a *API) getAIBacktestRow(response http.ResponseWriter, request *http.Request) {
	filter, err := backtestRowFilter(request)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	row, err := a.ai.BacktestRow(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), request.PathValue("conversationId"), filter)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, row)
}

func (a *API) listAIBacktestSorted(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	filter := ai.BacktestSortedFilter{Automated: query.Get("automated"), Need: query.Get("need"), Match: query.Get("match")}
	var err error
	if filter.Before, err = ai.BacktestPositionCursor(query.Get("before")); err != nil {
		writeBacktestError(response, err)
		return
	}
	if limit := query.Get("limit"); limit != "" {
		n, convErr := strconv.Atoi(limit)
		if convErr != nil || n < 1 {
			writeBacktestError(response, &ai.InvalidError{Message: "limit is 1 to 100."})
			return
		}
		filter.Limit = n
	}
	page, err := a.ai.BacktestSorted(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), filter)
	if err != nil {
		writeBacktestError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func writeBacktestError(response http.ResponseWriter, err error) {
	var changed *ai.BacktestEstimateChanged
	var short *ai.BacktestAllowanceShort
	var running *ai.BacktestRunningError
	switch {
	case errors.As(err, &short):
		message := short.Error()
		writeError(response, http.StatusPaymentRequired, "ai_allowance_reached", strings.ToUpper(message[:1])+message[1:]+".")
	case errors.As(err, &changed):
		writeJSON(response, http.StatusConflict, map[string]any{"error": errorBody(response, map[string]any{"code": "backtest_estimate_changed",
			"message": "The sample or the prices changed since the estimate was read. Show the new estimate and confirm it."}), "estimate": changed.Estimate})
	case errors.As(err, &running):
		writeError(response, http.StatusConflict, "backtest_running", "A backtest is already running in this workspace: "+running.RunID+" ("+running.Model+
			"). Wait for it, or stop it with PATCH /api/v1/ai/backtests/"+running.RunID+" and state cancelled, then start again.")
	case errors.Is(err, ai.ErrBacktestEnded):
		writeError(response, http.StatusConflict, "backtest_ended", "This backtest already ended. Start another with POST /api/v1/ai/backtests.")
	case errors.Is(err, ai.ErrProcedureNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No procedure with that id outside the trash in this workspace (GET /api/v1/ai/procedures).")
	case errors.Is(err, ai.ErrBacktestNotFound):
		// The same answer for a run that never existed and for another workspace's.
		writeError(response, http.StatusNotFound, "not_found", "No backtest, or no row of it, with that id in this workspace.")
	case errors.Is(err, ai.ErrBacktestNoProvider):
		writeError(response, http.StatusConflict, "ai_feature_off", "This workspace has no AI provider yet, so nothing can write the drafts. "+
			"An admin adds one first in Settings → Built-in AI (Add provider), then picks its model for Reply drafts.")
	case errors.Is(err, ai.ErrFeatureOff):
		writeError(response, http.StatusConflict, "ai_feature_off", "A backtest drafts with the reply drafts feature's provider and model, and it has none. "+
			"An admin picks one in Settings → Built-in AI → Reply drafts.")
	default:
		writeAIError(response, err)
	}
}
