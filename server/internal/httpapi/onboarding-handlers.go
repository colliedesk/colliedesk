package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

var renewalMonthPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// setOnboardingAnswers records the About your team answers (#242). A field sent as null clears its answer,
// a field left out keeps it, and an empty object records that the team skipped the questions.
func (a *API) setOnboardingAnswers(response http.ResponseWriter, request *http.Request) {
	var input struct {
		AgentCount      json.RawMessage `json:"agent_count"`
		CurrentTool     json.RawMessage `json:"current_tool"`
		TicketsPerMonth json.RawMessage `json:"tickets_per_month"`
		RenewalMonth    json.RawMessage `json:"renewal_month"`
		Pain            json.RawMessage `json:"pain"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request",
			"Send a JSON object with any of agent_count, current_tool, tickets_per_month, renewal_month and pain; null clears an answer.")
		return
	}
	fields := map[string]string{}
	var patch store.OnboardingPatch
	patch.AgentCount = optionalAnswer(input.AgentCount, "agent_count", fields, func(value int) string {
		if value < domain.MinOnboardingAgents || value > domain.MaxOnboardingAgents {
			return fmt.Sprintf("Give a whole number from %d to %d, or null.", domain.MinOnboardingAgents, domain.MaxOnboardingAgents)
		}
		return ""
	})
	listed := func(allowed []string) func(string) string {
		return func(value string) string {
			if !slices.Contains(allowed, value) {
				return "Use one of " + strings.Join(allowed, ", ") + ", or null."
			}
			return ""
		}
	}
	patch.CurrentTool = optionalAnswer(input.CurrentTool, "current_tool", fields, listed(domain.OnboardingCurrentTools))
	patch.TicketsPerMonth = optionalAnswer(input.TicketsPerMonth, "tickets_per_month", fields, listed(domain.OnboardingTicketsPerMonth))
	patch.RenewalMonth = optionalAnswer(input.RenewalMonth, "renewal_month", fields, func(value string) string {
		if !renewalMonthPattern.MatchString(value) {
			return "Give the month as YYYY-MM, for example 2026-12, or null."
		}
		return ""
	})
	patch.Pain = optionalAnswer(input.Pain, "pain", fields, listed(domain.OnboardingPains))
	if len(fields) > 0 {
		writeJSON(response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(response, map[string]any{
			"code": "validation_failed", "message": "Check the highlighted answers.", "fields": fields})})
		return
	}
	who := principal(request)
	answers, err := a.store.SetOnboardingAnswers(request.Context(), who.Workspace.ID, patch, a.now().UTC())
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, answers)
}

// optionalAnswer reads one patched answer: absent is not set, null clears it, and a value check refuses with
// a message in fields[name].
func optionalAnswer[T any](raw json.RawMessage, name string, fields map[string]string, check func(T) string) store.Optional[T] {
	if raw == nil {
		return store.Optional[T]{}
	}
	if string(raw) == "null" {
		return store.Optional[T]{Set: true}
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		fields[name] = check(value)
		if fields[name] == "" {
			fields[name] = "This answer has the wrong type."
		}
		return store.Optional[T]{}
	}
	if message := check(value); message != "" {
		fields[name] = message
		return store.Optional[T]{}
	}
	return store.Optional[T]{Set: true, Value: &value}
}
