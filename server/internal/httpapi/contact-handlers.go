package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

func (a *API) createContact(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := decodeJSON(request, &input); err != nil || strings.TrimSpace(input.Name) == "" || !strings.Contains(input.Email, "@") {
		writeError(response, http.StatusBadRequest, "invalid_request", "Name and a valid email are required.")
		return
	}
	a.createOnce(response, request, createContactOperation, []string{input.Name, input.Email}, func(ctx context.Context) (any, error) {
		contact, err := a.store.CreateContact(ctx, principal(request).Workspace.ID, input.Name, input.Email)
		if err != nil {
			writeStoreError(response, err)
			return nil, errAnswered
		}
		return contact, nil
	})
}

func (a *API) getContact(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	// Something that is not an id names no customer: 404, the same answer as for a missing one.
	if !isUUID(id) {
		writeError(response, http.StatusNotFound, "not_found", "The requested resource was not found.")
		return
	}
	contact, err := a.store.GetContact(request.Context(), principal(request).Workspace.ID, id)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, contact)
}

const (
	// maxContactIDs bounds the ids= filter of the contact list.
	maxContactIDs = 100
	// maxContactLimit bounds the limit= parameter of the contact list.
	maxContactLimit = 200
)

var contactIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (a *API) listContacts(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	filter := store.ContactFilter{Search: query.Get("search")}
	if query.Has("ids") {
		ids, problem := parseContactIDs(query.Get("ids"))
		if problem != "" {
			writeError(response, http.StatusBadRequest, "invalid_request", problem)
			return
		}
		filter.IDs = ids
	}
	if query.Has("limit") {
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > maxContactLimit {
			writeError(response, http.StatusBadRequest, "invalid_request", fmt.Sprintf("limit must be a whole number from 1 to %d.", maxContactLimit))
			return
		}
		filter.Limit = limit
	}
	contacts, hasMore, err := a.store.ListContacts(request.Context(), principal(request).Workspace.ID, filter)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	body := map[string]any{"items": contacts}
	if filter.Limit > 0 {
		body["has_more"] = hasMore
	}
	writeJSON(response, http.StatusOK, body)
}

// parseContactIDs reads a comma-separated list of contact ids as uuids. The first bad entry makes the
// whole list invalid; problem then says which and why, for the client.
func parseContactIDs(raw string) (ids []pgtype.UUID, problem string) {
	entries := strings.Split(strings.ToLower(raw), ",")
	if len(entries) > maxContactIDs {
		return nil, fmt.Sprintf("ids takes at most %d contact ids, got %d.", maxContactIDs, len(entries))
	}
	ids = make([]pgtype.UUID, len(entries))
	for index, entry := range entries {
		if entry == "" {
			return nil, "ids has an empty entry. Give contact ids (UUIDs) separated by single commas."
		}
		if !contactIDPattern.MatchString(entry) || ids[index].Scan(entry) != nil {
			return nil, fmt.Sprintf("ids must be contact ids (UUIDs) separated by commas; %q is not one.", shorten(entry, 40))
		}
	}
	return ids, ""
}

// maxContactName and maxCompanyName bound a contact's name and company, as the MCP tools do.
const (
	maxContactName = 200
	maxCompanyName = 200
)

func (a *API) updateContact(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Name         *string         `json:"name"`
		Organization json.RawMessage `json:"organization"`
	}
	refuse := func(message string) {
		writeError(response, http.StatusBadRequest, "invalid_request", message)
	}
	if err := decodeJSON(request, &input); err != nil || (input.Name == nil && input.Organization == nil) {
		refuse(fmt.Sprintf("Send name (1 to %d characters) or organization (at most %d, null to clear), or both.", maxContactName, maxCompanyName))
		return
	}
	var name, organization *string
	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" || utf8.RuneCountInString(trimmed) > maxContactName {
			refuse(fmt.Sprintf("A name of 1 to %d characters is required.", maxContactName))
			return
		}
		name = &trimmed
	}
	if input.Organization != nil {
		var company *string
		if err := json.Unmarshal(input.Organization, &company); err != nil {
			refuse("organization is text, or null to clear it.")
			return
		}
		cleared := ""
		if company != nil {
			cleared = strings.TrimSpace(*company)
		}
		if utf8.RuneCountInString(cleared) > maxCompanyName || strings.ContainsRune(cleared, 0) {
			refuse(fmt.Sprintf("organization is at most %d characters.", maxCompanyName))
			return
		}
		organization = &cleared
	}
	contact, err := a.store.UpdateContact(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), name, organization)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, contact)
}

func (a *API) mergeContact(response http.ResponseWriter, request *http.Request) {
	var input struct {
		ContactID string `json:"contact_id"`
	}
	if err := decodeJSON(request, &input); err != nil || !contactIDPattern.MatchString(strings.ToLower(input.ContactID)) {
		writeError(response, http.StatusBadRequest, "invalid_request", "contact_id must name the duplicate contact (a UUID).")
		return
	}
	identity := principal(request)
	actor := store.Actor{AgentID: identity.Agent.ID}
	if identity.IsToken() {
		actor.TokenID = identity.SessionID
	}
	merge, err := a.store.MergeContacts(request.Context(), identity.Workspace.ID, strings.ToLower(request.PathValue("id")), strings.ToLower(input.ContactID), actor)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, merge)
}

func (a *API) unmergeContact(response http.ResponseWriter, request *http.Request) {
	identity := principal(request)
	merge, err := a.store.UndoContactMerge(request.Context(), identity.Workspace.ID, request.PathValue("id"), request.PathValue("mergeId"), identity.Agent.ID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, merge)
}

// shorten cuts text to at most limit bytes (at a character boundary) for an error message.
func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "..."
}
