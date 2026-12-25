package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// results-history-handlers.go is "In your history" of the Results page (#350): what the imported tickets
// add up to, and the few things the team types about it.

const (
	historyMinutesMessage = "minutes_per_reply is the minutes your team takes to write one reply, a number from 0.1 to 480; null takes your number back."
	historyRenewsMessage  = "old_desk_renews_on is the date your old help desk renews, like 2027-03-01, today or later in the workspace's timezone; null removes it."
	historyStepMessage    = `switch_step is {"key": "answers", "invite", "domain" or "cancel", "skipped": true or false}; the import and email steps follow the workspace and cannot be skipped.`
	historyEmptyMessage   = "Send at least one of minutes_per_reply, old_desk_renews_on, old_desk_cancelled or switch_step."
)

func (a *API) getResultsHistory(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	page, err := a.store.ReadResultsHistory(request.Context(), who.Workspace.ID,
		results.HistoryViewer{Now: a.now(), Titles: who.Can(auth.PermKBArticlesRead)})
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func (a *API) updateResultsHistory(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	change, message := historyChange(request)
	if message != "" {
		writeError(response, http.StatusBadRequest, "invalid_request", message)
		return
	}
	err := a.store.UpdateResultsHistory(request.Context(), who.Workspace.ID, who.Agent.ID, change, a.now())
	if errors.Is(err, store.ErrHistoryRenewalPast) {
		writeError(response, http.StatusBadRequest, "invalid_request", historyRenewsMessage)
		return
	}
	if err != nil {
		writeStoreError(response, err)
		return
	}
	a.getResultsHistory(response, request)
}

// historyChange reads the body; a field left out is left as it is, and null takes a typed value back.
// The second result says how to fix a refused body.
func historyChange(request *http.Request) (store.HistoryChange, string) {
	var change store.HistoryChange
	var input map[string]json.RawMessage
	if err := decodeJSON(request, &input); err != nil || len(input) == 0 {
		return change, historyEmptyMessage
	}
	for field, raw := range input {
		switch field {
		case "minutes_per_reply":
			if err := json.Unmarshal(raw, &change.Minutes); err != nil || (change.Minutes != nil && (*change.Minutes < 0.1 || *change.Minutes > 480)) {
				return change, historyMinutesMessage
			}
			change.SetMinutes = true
		case "old_desk_renews_on":
			var date *string
			if err := json.Unmarshal(raw, &date); err != nil {
				return change, historyRenewsMessage
			}
			if date != nil {
				parsed, err := time.Parse(time.DateOnly, *date)
				if err != nil {
					return change, historyRenewsMessage
				}
				change.RenewsOn = &parsed
			}
			change.SetRenews = true
		case "old_desk_cancelled":
			if err := json.Unmarshal(raw, &change.Cancelled); err != nil || change.Cancelled == nil {
				return change, "old_desk_cancelled is true once you cancelled your old help desk, false to take that back."
			}
		case "switch_step":
			var step struct {
				Key     string `json:"key"`
				Skipped *bool  `json:"skipped"`
			}
			if err := json.Unmarshal(raw, &step); err != nil || step.Skipped == nil || !slices.Contains(store.HistorySkippableSteps, step.Key) {
				return change, historyStepMessage
			}
			change.Step, change.Skipped = step.Key, *step.Skipped
		default:
			return change, historyEmptyMessage
		}
	}
	return change, ""
}
