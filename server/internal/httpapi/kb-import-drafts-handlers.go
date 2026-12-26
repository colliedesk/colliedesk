package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// startKBImportDrafts drafts the chosen topics of an import's offer, one task each, once the caller
// confirmed their cost (docs/internals/knowledge-base.md "Drafts after an import").
func (a *API) startKBImportDrafts(response http.ResponseWriter, request *http.Request) {
	var input struct {
		GapIDs       []string        `json:"gap_ids"`
		CollectionID string          `json:"collection_id"`
		Cost         json.RawMessage `json:"cost_micro_usd"`
	}
	if err := decodeJSON(request, &input); err != nil || len(input.Cost) == 0 || len(input.GapIDs) > domain.KBImportDraftsMax {
		writeError(response, http.StatusBadRequest, "invalid_request",
			"Send cost_micro_usd as import_drafts.estimate gave it for the topics you draft (null when it has no price), and optional gap_ids (1 to 10 topics) and collection_id.")
		return
	}
	var cost *int64
	if string(input.Cost) != "null" {
		var value int64
		if err := json.Unmarshal(input.Cost, &value); err != nil || value < 0 {
			writeError(response, http.StatusBadRequest, "invalid_request", "cost_micro_usd is a whole number of millionths of a US dollar, or null.")
			return
		}
		cost = &value
	}
	for index, id := range input.GapIDs {
		if slices.Contains(input.GapIDs[:index], id) {
			writeError(response, http.StatusBadRequest, "invalid_request", "gap_ids names "+id+" twice; name each topic once.")
			return
		}
		if !contactIDPattern.MatchString(id) {
			writeError(response, http.StatusBadRequest, "invalid_request", "gap_ids are topic gap ids from import_drafts.topics of GET /api/v1/kb/gaps.")
			return
		}
	}
	who := principal(request)
	id := request.PathValue("id")
	drafts, err := a.store.KBImportDrafts(request.Context(), who.Workspace.ID, id)
	if err != nil {
		writeKBImportDraftsError(response, err)
		return
	}
	chosen := input.CollectionID
	if chosen == "" && drafts.CollectionID != nil {
		// The collection an earlier start used, while it is still live; else the first one.
		if collections, err := a.store.ListKBCollections(request.Context(), who.Workspace.ID); err == nil &&
			slices.ContainsFunc(collections, func(c domain.KBCollection) bool { return c.ID == *drafts.CollectionID }) {
			chosen = *drafts.CollectionID
		}
	}
	// The offer was found above, so only the collection can be wrong here.
	collectionID, ok := a.gapDraftCollection(response, request, chosen, func() error { return nil })
	if !ok {
		return
	}
	gaps := slices.Clone(input.GapIDs)
	slices.Sort(gaps)
	costKey := "null"
	if cost != nil {
		costKey = strconv.FormatInt(*cost, 10)
	}
	a.runOnce(response, request, http.StatusAccepted, startKBImportDraftsOperation, []string{id, collectionID, costKey, strings.Join(gaps, ",")}, func(ctx context.Context) (any, error) {
		started, err := a.ai.StartKBImportDrafts(ctx, who.Workspace.ID, aiActor(request), id, input.GapIDs, collectionID, cost)
		if err != nil {
			writeKBImportDraftsError(response, err)
			return nil, errAnswered
		}
		return started, nil
	})
}

// updateKBImportDrafts stops a running offer, or folds it on Knowledge gaps and shows it again.
func (a *API) updateKBImportDrafts(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Status *string `json:"status"`
		Hidden *bool   `json:"hidden"`
	}
	if err := decodeJSON(request, &input); err != nil || (input.Status == nil && input.Hidden == nil) || (input.Status != nil && *input.Status != domain.KBImportDraftsStopped) {
		writeError(response, http.StatusBadRequest, "invalid_request", `Send status "stopped" to stop the drafts, hidden true or false to fold the offer or show it, or both.`)
		return
	}
	drafts, err := a.ai.UpdateKBImportDrafts(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), input.Status != nil, input.Hidden)
	if err != nil {
		writeKBImportDraftsError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, drafts)
}

func writeKBImportDraftsError(response http.ResponseWriter, err error) {
	var changed *ai.KBImportDraftsEstimateChanged
	var short *ai.KBImportDraftsAllowanceShort
	switch {
	case errors.Is(err, domain.ErrKBImportDraftsNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No offer of drafts after an import with that id in this workspace. GET /api/v1/kb/gaps shows it as import_drafts.")
	case errors.As(err, &changed):
		writeJSON(response, http.StatusConflict, map[string]any{"error": errorBody(response, map[string]any{"code": "estimate_changed",
			"message": "The model or the prices changed since the estimate was read. Show the new estimate and start again with its cost."}), "estimate": changed.Estimate})
	case errors.As(err, &short):
		writeJSON(response, http.StatusPaymentRequired, map[string]any{"error": errorBody(response, map[string]any{"code": "ai_allowance_reached",
			"message": "This month's included AI pays for " + itoa(short.Fits) + " of these drafts. Choose that many topics in gap_ids, or wait for next month."}),
			"fits": short.Fits, "estimate": short.Estimate})
	case errors.Is(err, ai.ErrKBImportDraftsRunning):
		writeError(response, http.StatusConflict, "already_running", "These drafts are being written. Wait for them, or stop them with PATCH /api/v1/kb/gaps/import-drafts/{id} and status stopped.")
	case errors.Is(err, ai.ErrFeatureOff):
		writeError(response, http.StatusConflict, "ai_feature_off", "The drafts are written by the reply drafts feature's model, and it has none. "+
			"An admin picks one in Settings → Built-in AI → Reply drafts.")
	default:
		writeAIError(response, err)
	}
}
