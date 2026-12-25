package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
)

// Procedures (docs/user/ai-procedures.md): how reply drafts handle each kind of request.

func (a *API) listAIProcedures(response http.ResponseWriter, request *http.Request) {
	trash := false
	if value := request.URL.Query().Get("trash"); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "trash is true or false.")
			return
		}
		trash = parsed
	}
	list, err := a.ai.Procedures(request.Context(), principal(request).Workspace.ID, trash)
	if err != nil {
		writeProcedureError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, list)
}

func (a *API) getAIProcedure(response http.ResponseWriter, request *http.Request) {
	procedure, err := a.ai.GetProcedure(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if err != nil {
		writeProcedureError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, procedure)
}

func (a *API) createAIProcedure(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Name        string                `json:"name"`
		UseWhen     string                `json:"use_when"`
		Steps       string                `json:"steps"`
		HandOffWhen string                `json:"hand_off_when"`
		Tools       []ai.ProcedureToolRef `json:"tools"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send name, use_when and steps, and optionally hand_off_when and tools (each with server_id and tool).")
		return
	}
	fingerprint := []string{input.Name, input.UseWhen, input.Steps, input.HandOffWhen}
	for _, tool := range input.Tools {
		fingerprint = append(fingerprint, tool.ServerID, tool.Tool)
	}
	a.createOnce(response, request, addAIProcedureOperation, fingerprint, func(ctx context.Context) (any, error) {
		procedure, err := a.ai.CreateProcedure(ctx, principal(request).Workspace.ID, aiActor(request), ai.ProcedureInput{
			Name: input.Name, UseWhen: input.UseWhen, Steps: input.Steps, HandOffWhen: input.HandOffWhen, Tools: input.Tools})
		if err != nil {
			writeProcedureError(response, err)
			return nil, errAnswered
		}
		return procedure, nil
	})
}

func (a *API) updateAIProcedure(response http.ResponseWriter, request *http.Request) {
	var input struct {
		UpdatedAt   time.Time              `json:"updated_at"`
		Name        *string                `json:"name"`
		UseWhen     *string                `json:"use_when"`
		Steps       *string                `json:"steps"`
		HandOffWhen *string                `json:"hand_off_when"`
		Tools       *[]ai.ProcedureToolRef `json:"tools"`
		Live        *bool                  `json:"live"`
	}
	if err := decodeJSON(request, &input); err != nil || input.UpdatedAt.IsZero() {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send updated_at as you read it, and what to change: name, use_when, steps, hand_off_when, tools or live.")
		return
	}
	procedure, err := a.ai.UpdateProcedure(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), ai.ProcedureEdit{
		Seen: input.UpdatedAt, Name: input.Name, UseWhen: input.UseWhen, Steps: input.Steps, HandOffWhen: input.HandOffWhen,
		Tools: input.Tools, Live: input.Live})
	if err != nil {
		writeProcedureError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, procedure)
}

func (a *API) deleteAIProcedure(response http.ResponseWriter, request *http.Request) {
	seen, err := time.Parse(time.RFC3339Nano, request.URL.Query().Get("updated_at"))
	if err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send updated_at as you read it, in the query.")
		return
	}
	if err := a.ai.DeleteProcedure(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), seen); err != nil {
		writeProcedureError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

// procedureSeen reads the body of the two restores.
func procedureSeen(response http.ResponseWriter, request *http.Request) (time.Time, bool) {
	var input struct {
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := decodeJSON(request, &input); err != nil || input.UpdatedAt.IsZero() {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send updated_at as you read it.")
		return time.Time{}, false
	}
	return input.UpdatedAt, true
}

func (a *API) restoreAIProcedure(response http.ResponseWriter, request *http.Request) {
	seen, ok := procedureSeen(response, request)
	if !ok {
		return
	}
	id := request.PathValue("id")
	fingerprint := []string{id, seen.UTC().Format(time.RFC3339Nano)}
	a.runOnce(response, request, http.StatusOK, restoreAIProcedureOperation, fingerprint, func(ctx context.Context) (any, error) {
		procedure, err := a.ai.RestoreProcedure(ctx, principal(request).Workspace.ID, aiActor(request), id, seen)
		if err != nil {
			writeProcedureError(response, err)
			return nil, errAnswered
		}
		return procedure, nil
	})
}

func (a *API) listAIProcedureVersions(response http.ResponseWriter, request *http.Request) {
	limit, ok := queryNumber(response, request, "limit", 50, 1, 200)
	if !ok {
		return
	}
	before, ok := queryNumber(response, request, "before_version", 0, 1, 1<<30)
	if !ok {
		return
	}
	versions, next, err := a.ai.ProcedureVersions(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), limit, before)
	if err != nil {
		writeProcedureError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": versions, "next_before_version": next})
}

// queryNumber reads an optional whole number between min and max from the query.
func queryNumber(response http.ResponseWriter, request *http.Request, name string, missing, min, max int) (int, bool) {
	value := request.URL.Query().Get(name)
	if value == "" {
		return missing, true
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < min || number > max {
		writeError(response, http.StatusBadRequest, "invalid_request", name+" is a whole number from "+strconv.Itoa(min)+" to "+strconv.Itoa(max)+".")
		return 0, false
	}
	return number, true
}

func (a *API) restoreAIProcedureVersion(response http.ResponseWriter, request *http.Request) {
	version, err := strconv.Atoi(request.PathValue("version"))
	if err != nil || version < 1 || version > 1<<30 {
		writeError(response, http.StatusNotFound, "not_found", "The procedure has no version with that number.")
		return
	}
	seen, ok := procedureSeen(response, request)
	if !ok {
		return
	}
	id := request.PathValue("id")
	fingerprint := []string{id, strconv.Itoa(version), seen.UTC().Format(time.RFC3339Nano)}
	a.runOnce(response, request, http.StatusOK, restoreAIProcedureVersionOperation, fingerprint, func(ctx context.Context) (any, error) {
		procedure, err := a.ai.RestoreProcedureVersion(ctx, principal(request).Workspace.ID, aiActor(request), id, version, seen)
		if err != nil {
			writeProcedureError(response, err)
			return nil, errAnswered
		}
		return procedure, nil
	})
}

func (a *API) listAIProcedureDrafts(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	outcome := query.Get("outcome")
	if outcome == "" {
		outcome = "all"
	}
	if !slices.Contains(ai.ProcedureDraftOutcomes, outcome) {
		writeError(response, http.StatusBadRequest, "invalid_request", "outcome is all, sent, corrected, handed_off or resolved.")
		return
	}
	limit, ok := queryNumber(response, request, "limit", ai.DefaultProcedureDraftPage, 1, ai.MaxProcedureDraftPage)
	if !ok {
		return
	}
	drafts, next, err := a.ai.ProcedureDrafts(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), outcome, query.Get("before"), limit)
	if errors.Is(err, ai.ErrDraftCursor) {
		writeError(response, http.StatusBadRequest, "invalid_request", "before is the next_before of the page you read.")
		return
	}
	if err != nil {
		writeProcedureError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": drafts, "next_before": next})
}

func writeProcedureError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ai.ErrProcedureNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No procedure with that id in this workspace.")
	case errors.Is(err, ai.ErrProcedureNotLive):
		writeError(response, http.StatusConflict, "procedure_not_live", "That procedure is not live. Make it live, pick another, or leave procedure_id out.")
	case errors.Is(err, ai.ErrProcedureVersionNotFound):
		writeError(response, http.StatusNotFound, "not_found", "The procedure has no version with that number.")
	case errors.Is(err, ai.ErrProcedureChanged):
		writeError(response, http.StatusConflict, "changed_elsewhere", "The procedure was changed since you read it. Read it again, then send your change.")
	case errors.Is(err, ai.ErrProcedureNameTaken):
		writeError(response, http.StatusConflict, "procedure_name_taken", "Another procedure of this workspace has that name. Pick another name.")
	case errors.Is(err, ai.ErrProcedureLimit):
		writeError(response, http.StatusConflict, "procedure_limit", "A workspace can have 50 procedures outside the trash. Move one you do not need to the trash first, then try again. Nothing changed.")
	case errors.Is(err, ai.ErrProcedureLiveLimit):
		writeError(response, http.StatusConflict, "procedure_live_limit", "20 procedures can be live at once. Turn one off first. Nothing changed.")
	default:
		writeAIError(response, err)
	}
}
