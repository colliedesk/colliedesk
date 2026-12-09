package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// maxDisplayNameRunes bounds a display name after trimming; it is a label in lists, not a signature.
const maxDisplayNameRunes = 80

// normalizeDisplayName trims raw and reports whether the result may be stored. An empty result is
// valid: it clears the name, and the email address is shown again. Control characters and the
// text-direction overrides are refused, so a name cannot break a line or reorder the text around it.
func normalizeDisplayName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxDisplayNameRunes {
		return "", false
	}
	for _, r := range name {
		if unicode.IsControl(r) || (r >= '‪' && r <= '‮') || (r >= '⁦' && r <= '⁩') {
			return "", false
		}
	}
	return name, true
}

const displayNameInvalid = "display_name must be a string of at most 80 characters without control characters; send an empty string to clear it."

const publicNameInvalid = "public_name must be a string of at most 80 characters without control characters; send null or an empty string to clear it."

// publicNameEmail refuses an address as a public name: customers see it on the help center.
const publicNameEmail = "A public name is shown to customers; write a name, not an email address."

// publicNameOf reads a public_name field: absent is not set, null or an empty string clears it, and a
// name is checked as a display name is and may not hold "@". The message says why it is refused.
func publicNameOf(raw json.RawMessage) (store.Optional[string], string) {
	if raw == nil {
		return store.Optional[string]{}, ""
	}
	if string(raw) == "null" {
		return store.Optional[string]{Set: true}, ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return store.Optional[string]{}, publicNameInvalid
	}
	name, ok := normalizeDisplayName(value)
	if !ok {
		return store.Optional[string]{}, publicNameInvalid
	}
	if strings.Contains(name, "@") {
		return store.Optional[string]{}, publicNameEmail
	}
	if name == "" {
		return store.Optional[string]{Set: true}, ""
	}
	return store.Optional[string]{Set: true, Value: &name}, ""
}

// updateAgentDisplayName sets the display name and the public name of the agent the session or token
// belongs to; a field left out stays as it is.
func (a *API) updateAgentDisplayName(response http.ResponseWriter, request *http.Request) {
	var input struct {
		DisplayName *string         `json:"display_name"`
		PublicName  json.RawMessage `json:"public_name"`
	}
	if err := decodeJSON(request, &input); err != nil || (input.DisplayName == nil && input.PublicName == nil) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send display_name, public_name or both. "+displayNameInvalid)
		return
	}
	if input.DisplayName != nil {
		name, ok := normalizeDisplayName(*input.DisplayName)
		if !ok {
			writeError(response, http.StatusBadRequest, "invalid_request", displayNameInvalid)
			return
		}
		input.DisplayName = &name
	}
	publicName, refusal := publicNameOf(input.PublicName)
	if refusal != "" {
		writeError(response, http.StatusBadRequest, "invalid_request", refusal)
		return
	}
	identity := principal(request)
	agent, err := a.store.UpdateAgentDisplayName(request.Context(), identity.Workspace.ID, identity.Agent.ID, input.DisplayName, publicName)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, agent)
}
