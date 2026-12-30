package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// normalizeDisplayName trims raw and reports whether the result may be stored. An empty result is
// valid: it clears the name, and the email address is shown again. Control characters and the
// text-direction overrides are refused, so a name cannot break a line or reorder the text around it.
func normalizeDisplayName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > domain.MaxPersonNameRunes {
		return "", false
	}
	for _, r := range name {
		if unicode.IsControl(r) || (r >= '‪' && r <= '‮') || (r >= '⁦' && r <= '⁩') {
			return "", false
		}
	}
	return name, true
}

// personNameRule follows the name of a refused field.
const personNameRule = " must be a string of at most 80 characters without control characters; send an empty string to clear it."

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

// personNameInput is the first and last name a body may carry; a field left out stays as it is.
type personNameInput struct {
	FirstName *string `json:"first_name,omitempty"`
	LastName  *string `json:"last_name,omitempty"`
}

// names trims and checks both names by the rules of a display name; the message says which is refused.
func (input personNameInput) names() (store.AgentNames, string) {
	return agentNamesOf(input, nil, nil)
}

// agentNamesOf trims and checks every name a body carries; the message says which is refused and why.
func agentNamesOf(person personNameInput, display *string, public json.RawMessage) (store.AgentNames, string) {
	names := store.AgentNames{First: person.FirstName, Last: person.LastName, Display: display}
	for _, field := range []struct {
		name  string
		value **string
	}{{"first_name", &names.First}, {"last_name", &names.Last}, {"display_name", &names.Display}} {
		if *field.value == nil {
			continue
		}
		name, ok := normalizeDisplayName(**field.value)
		if !ok {
			return store.AgentNames{}, field.name + personNameRule
		}
		*field.value = &name
	}
	var refusal string
	if names.Public, refusal = publicNameOf(public); refusal != "" {
		return store.AgentNames{}, refusal
	}
	return names, ""
}

// asksName says whether the web app asks the person signed in for a name: they have none and never
// answered. A token has nobody at a screen, a sandbox only mirrors its workspace, and a role that may not
// change its own profile could give no answer.
func asksName(who auth.Principal) bool {
	return who.Can(auth.PermProfileUpdate) && !who.IsToken() && !who.Workspace.Sandbox && !who.Agent.NameAsked && who.Agent.FirstName == "" && who.Agent.DisplayName == ""
}

// updateAgentDisplayName sets the names of the agent the session or token belongs to and answers the web
// app's question for one; a field left out stays as it is.
func (a *API) updateAgentDisplayName(response http.ResponseWriter, request *http.Request) {
	var input struct {
		DisplayName *string         `json:"display_name"`
		PublicName  json.RawMessage `json:"public_name"`
		AskName     *bool           `json:"ask_name"`
		personNameInput
	}
	if err := decodeJSON(request, &input); err != nil || (input.DisplayName == nil && input.PublicName == nil && input.FirstName == nil && input.LastName == nil && input.AskName == nil) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send first_name, last_name, display_name, public_name or ask_name (true or false). A name"+personNameRule)
		return
	}
	names, refusal := agentNamesOf(input.personNameInput, input.DisplayName, input.PublicName)
	if refusal != "" {
		writeError(response, http.StatusBadRequest, "invalid_request", refusal)
		return
	}
	identity := principal(request)
	agent, err := a.store.UpdateOwnNames(request.Context(), identity.Workspace.ID, identity.Agent.ID, names, input.AskName)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, agent)
}
