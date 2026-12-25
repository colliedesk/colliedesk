package httpapi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// logTimeOperation is the Idempotency-Key operation of logging time.
const logTimeOperation = "time_entry"

// timeViewer is the caller as the time entries see them: they edit their own, and with
// workspace:update anyone's.
func timeViewer(request *http.Request) store.TimeViewer {
	who := principal(request)
	return store.TimeViewer{AgentID: who.Agent.ID, CanWrite: who.Can(auth.PermConversationsUpdate), Manage: who.Can(auth.PermWorkspaceUpdate)}
}

func (a *API) listTimeEntries(response http.ResponseWriter, request *http.Request) {
	identity := principal(request)
	conversationID := request.PathValue("id")
	deleted := false
	if query := request.URL.Query(); query.Has("deleted") {
		value, err := strconv.ParseBool(query.Get("deleted"))
		if err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "deleted is true (the deleted entries) or false.")
			return
		}
		deleted = value
	}
	if _, err := a.store.GetConversation(request.Context(), identity.Workspace.ID, conversationID); err != nil {
		writeStoreError(response, err)
		return
	}
	items, count, err := a.store.ListTimeEntries(request.Context(), identity.Workspace.ID, conversationID, deleted, timeViewer(request))
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items, "deleted_count": count})
}

// timeEntryInput is the body of logging and changing time; a field left out is nil.
type timeEntryInput struct {
	Minutes    *float64 `json:"minutes"`
	Note       *string  `json:"note"`
	Billable   *bool    `json:"billable"`
	ExecutedAt *string  `json:"executed_at"`
}

// timeEntryFix says how to send a time entry that is accepted.
var timeEntryFix = fmt.Sprintf("minutes is a whole number from 1 to %d, note is text of at most %d characters, "+
	"billable is true or false, and executed_at is an RFC 3339 time from 1970 on, at most %d hours ahead.",
	domain.MaxTimeEntryMinutes, domain.MaxTimeEntryNote, int(domain.MaxTimeEntryAhead/time.Hour))

// readTimeEntry decodes and checks the body; it answers the refusal itself.
func (a *API) readTimeEntry(response http.ResponseWriter, request *http.Request) (timeEntryInput, store.TimeEntryChange, bool) {
	var input timeEntryInput
	var change store.TimeEntryChange
	refuse := func(message string) (timeEntryInput, store.TimeEntryChange, bool) {
		writeError(response, http.StatusBadRequest, "invalid_request", message+" "+timeEntryFix)
		return input, change, false
	}
	if err := decodeJSON(request, &input); err != nil {
		return refuse("The body is not a time entry.")
	}
	if minutes := input.Minutes; minutes != nil {
		if *minutes != math.Trunc(*minutes) || *minutes < 1 || *minutes > domain.MaxTimeEntryMinutes {
			return refuse("Those minutes are not accepted.")
		}
		whole := int(*minutes)
		change.Minutes = &whole
	}
	if input.Note != nil {
		if utf8.RuneCountInString(*input.Note) > domain.MaxTimeEntryNote || strings.ContainsRune(*input.Note, 0) {
			return refuse("The note is too long.")
		}
		change.Note = input.Note
	}
	change.Billable = input.Billable
	if input.ExecutedAt != nil {
		executed, err := time.Parse(time.RFC3339Nano, *input.ExecutedAt)
		if err != nil || executed.Before(time.Unix(0, 0)) || executed.After(a.now().Add(domain.MaxTimeEntryAhead)) {
			return refuse("That executed_at is not accepted.")
		}
		executed = executed.UTC()
		change.ExecutedAt = &executed
	}
	return input, change, true
}

// refuseUnlessLogging answers 403 permission_missing for a call that may not log or change time.
func (a *API) refuseUnlessLogging(response http.ResponseWriter, request *http.Request) bool {
	who := principal(request)
	if who.Can(auth.PermConversationsUpdate) {
		return false
	}
	a.writePermissionMissing(response, request, who, auth.PermConversationsUpdate)
	return true
}

func (a *API) createTimeEntry(response http.ResponseWriter, request *http.Request) {
	if a.refuseUnlessLogging(response, request) {
		return
	}
	input, change, ok := a.readTimeEntry(response, request)
	if !ok {
		return
	}
	if change.Minutes == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "minutes is required. "+timeEntryFix)
		return
	}
	who := principal(request)
	conversationID := request.PathValue("id")
	entry := store.NewTimeEntry{Minutes: *change.Minutes, Billable: true, ExecutedAt: a.now().UTC()}
	if change.Note != nil {
		entry.Note = *change.Note
	}
	if change.Billable != nil {
		entry.Billable = *change.Billable
	}
	if change.ExecutedAt != nil {
		entry.ExecutedAt = *change.ExecutedAt
	}
	if who.IsToken() {
		entry.TokenID = &who.SessionID
	}
	executed := ""
	if input.ExecutedAt != nil {
		executed = *input.ExecutedAt
	}
	a.createOnce(response, request, logTimeOperation,
		[]string{conversationID, strconv.Itoa(entry.Minutes), entry.Note, strconv.FormatBool(entry.Billable), executed},
		func(ctx context.Context) (any, error) {
			made, err := a.store.LogTime(ctx, who.Workspace.ID, conversationID, entry, timeViewer(request))
			if err != nil {
				writeTimeError(response, err)
				return nil, errAnswered
			}
			return made, nil
		})
}

// timeIDs are the conversation and entry of the path; false after answering 404 for ids that are none.
func timeIDs(response http.ResponseWriter, request *http.Request) (string, string, bool) {
	conversationID, entryID := request.PathValue("id"), request.PathValue("entryId")
	if !isUUID(conversationID) || !isUUID(entryID) {
		writeError(response, http.StatusNotFound, "not_found", "That time entry is not on this conversation.")
		return "", "", false
	}
	return conversationID, entryID, true
}

func writeTimeError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotYourTimeEntry):
		writeError(response, http.StatusForbidden, "not_your_time_entry", "Only the person who logged this time or an admin can change it.")
	case errors.Is(err, domain.ErrTimeEntryDeleted):
		writeError(response, http.StatusNotFound, "time_entry_deleted",
			"This time entry was deleted. Restore it first (POST /api/v1/conversations/{id}/time-entries/{entryId}/restore).")
	default:
		writeStoreError(response, err)
	}
}

func (a *API) updateTimeEntry(response http.ResponseWriter, request *http.Request) {
	if a.refuseUnlessLogging(response, request) {
		return
	}
	conversationID, entryID, ok := timeIDs(response, request)
	if !ok {
		return
	}
	_, change, ok := a.readTimeEntry(response, request)
	if !ok {
		return
	}
	if change == (store.TimeEntryChange{}) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send at least one of minutes, note, billable or executed_at.")
		return
	}
	entry, err := a.store.UpdateTimeEntry(request.Context(), principal(request).Workspace.ID, conversationID, entryID, change, timeViewer(request))
	if err != nil {
		writeTimeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, entry)
}

func (a *API) deleteTimeEntry(response http.ResponseWriter, request *http.Request) {
	if a.refuseUnlessLogging(response, request) {
		return
	}
	conversationID, entryID, ok := timeIDs(response, request)
	if !ok {
		return
	}
	entry, err := a.store.DeleteTimeEntry(request.Context(), principal(request).Workspace.ID, conversationID, entryID, timeViewer(request))
	if err != nil {
		writeTimeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, entry)
}

func (a *API) restoreTimeEntry(response http.ResponseWriter, request *http.Request) {
	if a.refuseUnlessLogging(response, request) {
		return
	}
	conversationID, entryID, ok := timeIDs(response, request)
	if !ok {
		return
	}
	entry, err := a.store.RestoreTimeEntry(request.Context(), principal(request).Workspace.ID, conversationID, entryID, timeViewer(request))
	if err != nil {
		writeTimeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, entry)
}
