package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

func (a *API) listConversationFields(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	var archived *bool
	counts := false
	switch query.Get("archived") {
	case "":
	case "true", "false":
		value := query.Get("archived") == "true"
		archived = &value
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "archived must be true or false.")
		return
	}
	switch query.Get("counts") {
	case "", "false":
	case "true":
		counts = true
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "counts must be true or false.")
		return
	}
	fields, err := a.store.ListConversationFields(request.Context(), principal(request).Workspace.ID, archived, counts)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": fields, "limit": domain.MaxFieldsInUse})
}

func (a *API) createConversationField(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Name            string   `json:"name"`
		Type            string   `json:"type"`
		RequiredOnClose bool     `json:"required_on_close"`
		Options         []string `json:"options"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "A field takes a name, a type (text, number, dropdown or date), required_on_close and, for a dropdown, options.")
		return
	}
	who := principal(request)
	fingerprint := []string{input.Name, input.Type, strings.Join(input.Options, "\x00")}
	if input.RequiredOnClose {
		fingerprint = append(fingerprint, "required")
	}
	a.createOnce(response, request, createConversationFieldOperation, fingerprint, func(ctx context.Context) (any, error) {
		field, err := a.store.CreateConversationField(ctx, who.Workspace.ID, who.Agent.ID, store.ConversationFieldInput{
			Name: input.Name, Type: input.Type, RequiredOnClose: input.RequiredOnClose, Options: input.Options})
		if err != nil {
			writeStoreError(response, err)
			return nil, errAnswered
		}
		return field, nil
	})
}

func (a *API) updateConversationField(response http.ResponseWriter, request *http.Request) {
	var input struct {
		UpdatedAt       *time.Time      `json:"updated_at"`
		Name            *string         `json:"name"`
		Type            json.RawMessage `json:"type"`
		RequiredOnClose *bool           `json:"required_on_close"`
		Position        *int            `json:"position"`
		Archived        *bool           `json:"archived"`
		Options         *[]struct {
			ID       string `json:"id"`
			Label    string `json:"label"`
			Archived *bool  `json:"archived"`
		} `json:"options"`
	}
	err := decodeJSON(request, &input)
	if err == nil && len(input.Type) > 0 {
		writeError(response, http.StatusBadRequest, "invalid_request", "A field keeps its type: add a new field with the type you want and archive this one.")
		return
	}
	if err != nil || input.UpdatedAt == nil || (input.Name == nil && input.RequiredOnClose == nil && input.Position == nil && input.Archived == nil && input.Options == nil) ||
		(input.Position != nil && *input.Position < 0) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send the updated_at you last read, and a new name, required_on_close, position (0 or more), archived or options.")
		return
	}
	change := store.ConversationFieldChange{Seen: *input.UpdatedAt, Name: input.Name, RequiredOnClose: input.RequiredOnClose, Position: input.Position, Archived: input.Archived}
	if input.Options != nil {
		change.Options = make([]store.FieldOptionChange, 0, len(*input.Options))
		for _, option := range *input.Options {
			change.Options = append(change.Options, store.FieldOptionChange{ID: strings.ToLower(option.ID), Label: option.Label, Archived: option.Archived})
		}
	}
	who := principal(request)
	field, err := a.store.UpdateConversationField(request.Context(), who.Workspace.ID, who.Agent.ID, strings.ToLower(request.PathValue("id")), change)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, field)
}

func (a *API) deleteConversationField(response http.ResponseWriter, request *http.Request) {
	if err := a.store.DeleteConversationField(request.Context(), principal(request).Workspace.ID, strings.ToLower(request.PathValue("id"))); err != nil {
		writeStoreError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (a *API) listConversationFieldValues(response http.ResponseWriter, request *http.Request) {
	values, err := a.store.ConversationFields(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, values)
}

// fieldValueChanges reads `fields` of a conversation change: each {"id", "value"}, value a string or null.
func fieldValueChanges(raw json.RawMessage) ([]store.FieldValueChange, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	refused := &domain.FieldValueError{Message: `fields is a list of {"id": "<field id>", "value": "<text>" or null}; a number or a date is written as text, such as "1024" or "2026-12-31".`}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, refused
	}
	if len(items) > domain.MaxFieldsPerCall {
		return nil, &domain.FieldValueError{Message: "fields takes at most 100 values in one call."}
	}
	changes := make([]store.FieldValueChange, 0, len(items))
	for _, item := range items {
		var change store.FieldValueChange
		id, hasID := item["id"]
		value, hasValue := item["value"]
		if len(item) != 2 || !hasID || !hasValue || json.Unmarshal(id, &change.FieldID) != nil || json.Unmarshal(value, &change.Value) != nil {
			return nil, refused
		}
		changes = append(changes, change)
	}
	return changes, nil
}

// writeFieldError answers the refusals of conversation fields, and reports whether err was one.
func writeFieldError(response http.ResponseWriter, err error) bool {
	var missing *domain.RequiredFieldsError
	var invalid *domain.FieldValueError
	switch {
	case errors.As(err, &missing):
		writeErrorWith(response, http.StatusConflict, "required_fields_missing", missing.Error(), map[string]any{"missing": missing.Missing})
	case errors.As(err, &invalid):
		writeError(response, http.StatusBadRequest, "invalid_request", invalid.Message)
	case errors.Is(err, domain.ErrFieldNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No field with that id in this workspace. List them with GET /api/v1/conversation-fields.")
	case errors.Is(err, domain.ErrFieldNameTaken):
		writeError(response, http.StatusConflict, "field_name_taken", "A field with this name is in use already. Names are compared ignoring case; pick another name.")
	case errors.Is(err, domain.ErrFieldLimit):
		writeError(response, http.StatusConflict, "field_limit", "A workspace keeps at most 100 fields in use and 300 with archived ones. Archive a field you no longer use first.")
	case errors.Is(err, domain.ErrFieldInUse):
		writeError(response, http.StatusConflict, "field_in_use", "A conversation holds a value of this field, or a saved view filters by it. Archive it instead (PATCH with archived: true): its values are kept.")
	case errors.Is(err, domain.ErrFieldChanged):
		writeError(response, http.StatusConflict, "changed_elsewhere", "Someone changed this field after you read it. Nothing was changed; read it again, then make your change.")
	default:
		return false
	}
	return true
}
