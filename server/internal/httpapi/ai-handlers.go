package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// AI settings (docs/user/ai.md). The handlers read and change the workspace's providers and features;
// the checks that call a provider run here and wait for its answer, bounded by the service.

func aiActor(request *http.Request) ai.Actor {
	who := principal(request)
	actor := ai.Actor{AgentID: who.Agent.ID}
	if who.IsToken() {
		actor.TokenID = who.SessionID
	}
	return actor
}

func (a *API) getAISettings(response http.ResponseWriter, request *http.Request) {
	settings, err := a.ai.Settings(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, settings)
}

func (a *API) addAIProvider(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Kind    string   `json:"kind"`
		Label   string   `json:"label"`
		BaseURL string   `json:"base_url"`
		APIKey  string   `json:"api_key"`
		Models  []string `json:"models"`
		// Routing is OpenRouter's routing by data policy.
		Routing *ai.ProviderRouting `json:"routing"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send kind (anthropic or openai_compatible), label, models, api_key and, for openai_compatible, base_url and, on OpenRouter, routing.")
		return
	}
	// The provider's key never enters the fingerprint (it is a secret, and a fingerprint is a plain hash): a
	// label is unique in the workspace, so the label, kind, address, models and routing already name one provider.
	fingerprint := append([]string{input.Kind, input.Label, input.BaseURL}, input.Models...)
	if input.Routing != nil {
		routing, _ := json.Marshal(input.Routing)
		fingerprint = append(fingerprint, "routing:"+string(routing))
	}
	a.createOnce(response, request, addAIProviderOperation, fingerprint, func(ctx context.Context) (any, error) {
		provider, err := a.ai.AddProvider(ctx, principal(request).Workspace.ID, aiActor(request),
			ai.ProviderInput{Kind: input.Kind, Label: input.Label, BaseURL: input.BaseURL, APIKey: input.APIKey, Models: input.Models, Routing: input.Routing})
		if err != nil {
			writeAIError(response, err)
			return nil, errAnswered
		}
		return provider, nil
	})
}

// listAIModels lists the models a provider's key may use, before the provider is saved, so a person
// picks them instead of typing ids. Nothing is stored.
func (a *API) listAIModels(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Kind    string `json:"kind"`
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send kind (anthropic or openai_compatible), api_key and, for openai_compatible, base_url.")
		return
	}
	models, err := a.ai.ListModels(request.Context(), principal(request).Workspace.ID, ai.ModelsInput{Kind: input.Kind, BaseURL: input.BaseURL, APIKey: input.APIKey})
	var check *ai.CheckError
	if errors.As(err, &check) {
		writeJSON(response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(response, map[string]any{
			"code": "ai_check_failed", "check_error_code": string(check.Code), "message": aiModelsMessage(check),
		})})
		return
	}
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"models": models})
}

// aiModelsMessage says why the models could not be listed. A server that keeps no list is common
// (some OpenAI-compatible servers), so the way on is to type the model names.
func aiModelsMessage(check *ai.CheckError) string {
	switch check.Code {
	case "model_not_found", "bad_request", "invalid_response":
		return "This provider does not list its models. Type the model names instead."
	case "auth":
		return "The provider refused this key. Copy it again from the provider's console."
	case "permission":
		return "This key may not list the provider's models. Type the model names instead."
	}
	return strings.Replace(aiCheckMessage(check), " Nothing was saved.", "", 1)
}

func (a *API) updateAIProvider(response http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(io.LimitReader(request.Body, domain.MaxAgentRequestBody+1))
	var input struct {
		Label   *string             `json:"label"`
		Models  *[]string           `json:"models"`
		Routing *ai.ProviderRouting `json:"routing"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err != nil || len(body) > domain.MaxAgentRequestBody || decoder.Decode(&input) != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send label, models or, on OpenRouter, routing. A provider's base URL never changes: add the new address as another provider, with its key.")
		return
	}
	who := principal(request)
	provider, err := a.ai.UpdateProvider(request.Context(), who.Workspace.ID, aiActor(request), request.PathValue("id"),
		// The route needs ai_settings:update, which is also what letting data reach looser providers takes.
		ai.ProviderChange{Label: input.Label, Models: input.Models, Routing: input.Routing, MayLoosen: true})
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, provider)
}

func (a *API) setAIProviderKey(response http.ResponseWriter, request *http.Request) {
	var input struct {
		APIKey string `json:"api_key"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send api_key, the provider's new key.")
		return
	}
	provider, err := a.ai.SetKey(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), input.APIKey)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, provider)
}

func (a *API) checkAIProvider(response http.ResponseWriter, request *http.Request) {
	provider, err := a.ai.CheckProvider(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, provider)
}

func (a *API) removeAIProvider(response http.ResponseWriter, request *http.Request) {
	off, err := a.ai.RemoveProvider(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"turned_off": off})
}

func (a *API) setAISlot(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Source     string `json:"source"`
		ProviderID string `json:"provider_id"`
		Model      string `json:"model"`
		// FallbackModel is intake's; "" removes it, absent keeps it.
		FallbackModel *string `json:"fallback_model"`
		Effort        string  `json:"effort"`
		Enabled       *bool   `json:"enabled"`
		// Absent: kept as they are. automatic is the older switch, mapped onto default_level.
		DefaultLevel *string         `json:"default_level"`
		Automatic    *bool           `json:"automatic"`
		AutoParts    *[]string       `json:"auto_parts"`
		MonthlyCap   json.RawMessage `json:"monthly_cap_micro_usd"`
		// ConfirmAutoSend is the yes to drafts at auto, where AI emails customers by itself (#281).
		ConfirmAutoSend bool `json:"confirm_auto_send"`
	}
	if err := decodeJSON(request, &input); err != nil || input.Enabled == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send source (server, provider or none), enabled, and optional provider_id, model and effort.")
		return
	}
	slotInput := ai.SlotInput{Source: input.Source, ProviderID: input.ProviderID, Model: input.Model, FallbackModel: input.FallbackModel, Effort: input.Effort, Enabled: *input.Enabled,
		DefaultLevel: input.DefaultLevel, Automatic: input.Automatic, AutoParts: autoParts(input.AutoParts), ConfirmAutoSend: input.ConfirmAutoSend}
	// Absent: kept; null: removed.
	if len(input.MonthlyCap) > 0 {
		slotInput.MonthlyCapSet = true
		if string(input.MonthlyCap) != "null" {
			var cap int64
			if err := json.Unmarshal(input.MonthlyCap, &cap); err != nil {
				writeError(response, http.StatusBadRequest, "invalid_request", "monthly_cap_micro_usd is a whole number of micro-dollars, or null.")
				return
			}
			slotInput.MonthlyCap = &cap
		}
	}
	slot, err := a.ai.SetSlot(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("slot"), slotInput)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, slot)
}

func autoParts(parts *[]string) []string {
	if parts == nil {
		return nil
	}
	if *parts == nil {
		return []string{}
	}
	return *parts
}

func writeAIError(response http.ResponseWriter, err error) {
	var invalid *ai.InvalidError
	var check *ai.CheckError
	var inUse *ai.InUseError
	switch {
	case errors.As(err, &invalid):
		writeError(response, http.StatusBadRequest, "invalid_request", invalid.Message)
	case errors.As(err, &check):
		writeJSON(response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(response, map[string]any{
			"code": "ai_check_failed", "check_error_code": string(check.Code), "message": aiCheckMessage(check),
		})})
	case errors.As(err, &inUse):
		writeError(response, http.StatusConflict, "ai_model_in_use", inUse.Error()+".")
	case errors.Is(err, ai.ErrNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No AI provider or feature with that name in this workspace.")
	case errors.Is(err, ai.ErrLevelNotAllowed), errors.Is(err, ai.ErrAutoSendEmailOnly):
		writeError(response, http.StatusUnprocessableEntity, "ai_level_not_allowed", "Intake runs by itself only on a channel's scope, never as the workspace's default; drafts reach auto only on an email channel or as the workspace's default.")
	case errors.Is(err, ai.ErrConfirmAutoSend):
		writeError(response, http.StatusBadRequest, "confirm_needed",
			"At auto, AI emails customers by itself the replies every cited article earned, after a 5-minute hold. Send confirm_auto_send: true to say yes; nothing changed.")
	case errors.Is(err, ai.ErrNoSenderCheck):
		writeError(response, http.StatusConflict, "sender_check_missing",
			"AI sends only to senders this server can verify, and it can verify none: the server operator sets email.trusted_authserv_id, or connect a Gmail inbox. Nothing changed.")
	case errors.Is(err, ai.ErrNoFeedbackLink):
		writeError(response, http.StatusConflict, "feedback_link",
			"Every reply AI sends links to a page where the customer says it did not help, and this server has no public address for it: "+
				"the operator sets the app's URL (APP_ORIGIN) to an address customers can open, not localhost or a private one. Nothing changed.")
	case errors.Is(err, ai.ErrWorkspaceNotReady):
		writeError(response, http.StatusConflict, "workspace_not_ready",
			"This workspace has imported history, so AI sends by itself only once a replay of 300 past conversations drafts them with none wrong. "+
				"Run that check from the AI backtest, then try again. Nothing changed.")
	case errors.Is(err, ai.ErrNoArticleReady):
		writeError(response, http.StatusConflict, "gate_closed",
			"No article is ready yet: each needs 10 drafts from it sent as written, so AI would send nothing. See GET /api/v1/ai/draft/readiness for what each still needs. Nothing changed.")
	case errors.Is(err, ai.ErrAlreadySent):
		writeError(response, http.StatusConflict, "already_sent", "AI already sent this reply, so it cannot be stopped. Reply again to correct it.")
	case errors.Is(err, ai.ErrNotHeld):
		writeError(response, http.StatusConflict, "not_held", "AI is not about to send this draft, so there is nothing to stop.")
	case errors.Is(err, ai.ErrNotAutoSent):
		writeError(response, http.StatusConflict, "not_auto_sent", "Only a reply AI sent by itself is checked; this draft was not.")
	case errors.Is(err, ai.ErrKeysMissing):
		logMissingSettings("ai_provider_keys", "MAILBOX_TOKEN_KEYS")
		writeError(response, http.StatusConflict, "secret_keys_missing", "This server cannot store API keys yet: its key that encrypts them is not set up, so ask whoever runs it. Nothing was saved.")
	case errors.Is(err, ai.ErrLimit):
		writeError(response, http.StatusConflict, "ai_provider_limit", "A workspace can have 5 AI providers. Delete one to add another.")
	case errors.Is(err, ai.ErrLabelTaken):
		writeError(response, http.StatusConflict, "ai_provider_name_taken", "Another provider of this workspace has that name.")
	case errors.Is(err, ai.ErrServerProviderOff):
		writeFeatureOff(response)
	case errors.Is(err, ai.ErrSandboxServerAI):
		writeError(response, http.StatusConflict, "sandbox_refused", "The included AI is off in a sandbox. Add your own AI key to use this here.")
	case errors.Is(err, ai.ErrNoServerProvider):
		writeError(response, http.StatusConflict, "no_server_provider", "This server has no AI provider for that feature. Add your own provider, or ask the server operator.")
	case errors.Is(err, ai.ErrFeatureOff):
		writeError(response, http.StatusConflict, "ai_feature_off", "This AI feature is off in this workspace, or its provider is gone. An admin turns it on in Settings → Built-in AI.")
	case errors.Is(err, ai.ErrDraftsRateLimited):
		response.Header().Set("Retry-After", "60")
		writeError(response, http.StatusTooManyRequests, "ai_drafts_rate_limited", "At most 30 AI drafts a minute in a workspace; try again shortly.")
	case errors.Is(err, ai.ErrDraftNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No AI draft with that id on this conversation.")
	case errors.Is(err, ai.ErrConversationNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No conversation with that id in this workspace.")
	case errors.Is(err, ai.ErrTriageNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No AI triage suggestion with that id on this conversation.")
	case errors.Is(err, ai.ErrTriageNotAutoApplied):
		writeError(response, http.StatusConflict, "ai_triage_not_auto_applied", "AI applied nothing of this suggestion by itself, so there is nothing to undo.")
	case errors.Is(err, ai.ErrTriageNothing):
		writeError(response, http.StatusConflict, "ai_triage_nothing", "This suggestion names nothing to apply: the conversation already has it, or a person set it first.")
	case errors.Is(err, ai.ErrTriageDecided):
		writeError(response, http.StatusConflict, "ai_triage_decided", "This suggestion is not ready, or was already accepted, dismissed or replaced.")
	case errors.Is(err, ai.ErrDraftNotRestorable):
		writeError(response, http.StatusConflict, "ai_draft_not_restorable", "Only an earlier written draft can be brought back: this one was sent, "+
			"was written by the built-in AI (ask for a new one), or its text was erased 90 days after it ended.")
	case errors.Is(err, ai.ErrDraftDecided):
		writeError(response, http.StatusConflict, "ai_draft_decided", "This AI draft was already sent, discarded or replaced.")
	case errors.Is(err, ai.ErrAllowanceReached):
		writeError(response, http.StatusPaymentRequired, "ai_allowance_reached", "This month's included AI is used up. Add your own provider in Settings → Built-in AI, or move to a larger plan.")
	case errors.Is(err, ai.ErrCheckRateLimited):
		response.Header().Set("Retry-After", "60")
		writeError(response, http.StatusTooManyRequests, "ai_checks_rate_limited", "At most 10 provider checks a minute in a workspace; try again shortly.")
	default:
		writeStoreError(response, err)
	}
}

// aiCheckMessage says what a failed check means and what to do; Settings shows it under the field.
func aiCheckMessage(check *ai.CheckError) string {
	switch check.Code {
	case "auth":
		return "The provider refused this key. Copy it again from the provider's console. Nothing was saved."
	case "permission":
		return "The key works but may not use " + checkedModel(check) + ". Tick another model first. Nothing was saved."
	case "model_not_found":
		return "The provider has no model " + checkedModel(check) + ", or this key may not use it. Tick another model first. Nothing was saved."
	case "blocked_address":
		return "This address is on a private network, which this server does not call for workspaces. Use a public https address, or ask the server operator to allow private addresses."
	case "quota_exhausted":
		return "The provider account is out of credit. Add credit there, then try again. Nothing was saved."
	case "timeout":
		return "The provider did not answer in time. Try again. Nothing was saved."
	case "rate_limited", "overloaded":
		return "The provider is busy right now. Try again in a minute. Nothing was saved."
	case "bad_request", "too_large":
		return "The provider refused the request for " + checkedModel(check) + "; it may not support structured output. Tick another model first. Nothing was saved."
	}
	return "The provider could not be reached or did not answer properly. Check the address and try again. Nothing was saved."
}

func (a *API) getAIUsage(response http.ResponseWriter, request *http.Request) {
	month, err := a.ai.ParseMonth(request.URL.Query().Get("month"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	usage, err := a.ai.Usage(request.Context(), principal(request).Workspace.ID, month)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, usage)
}

func (a *API) setAIAutomaticLimits(response http.ResponseWriter, request *http.Request) {
	var input struct {
		PerDay       *int `json:"per_day"`
		PerMinute    *int `json:"per_minute"`
		DraftPerDay  *int `json:"draft_per_day"`
		IntakePerDay *int `json:"intake_per_day"`
		LookupPerDay *int `json:"lookup_per_day"`
	}
	if err := decodeJSON(request, &input); err != nil || input.PerDay == nil || input.PerMinute == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send per_day (0 to 10000) and per_minute (0 to 1000), and draft_per_day, intake_per_day or lookup_per_day (0 to 10000) to change them.")
		return
	}
	limits, err := a.ai.SetAutomaticLimits(request.Context(), principal(request).Workspace.ID, aiActor(request), *input.PerDay, *input.PerMinute, input.DraftPerDay, input.IntakePerDay, input.LookupPerDay)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, limits)
}

func (a *API) createAIDraft(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Prompt      string `json:"prompt"`
		ProcedureID string `json:"procedure_id"`
	}
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &input); err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "Send prompt, what the reply should say (optional, at most 2000 characters), and optionally procedure_id: the id of a live procedure, or none.")
			return
		}
	}
	draft, err := a.ai.CreateDraft(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), input.Prompt, input.ProcedureID)
	if err != nil {
		writeProcedureError(response, err)
		return
	}
	writeJSON(response, http.StatusAccepted, draft)
}

func (a *API) listAIDrafts(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	limit := ai.DefaultDraftPage
	if value := query.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > ai.MaxDraftPage {
			writeError(response, http.StatusBadRequest, "invalid_request", "limit is 1 to "+strconv.Itoa(ai.MaxDraftPage)+" drafts.")
			return
		}
		limit = parsed
	}
	drafts, next, err := a.ai.ListDrafts(request.Context(), principal(request).Workspace.ID, request.PathValue("id"), query.Get("before"), limit)
	if errors.Is(err, ai.ErrDraftCursor) {
		writeError(response, http.StatusBadRequest, "invalid_request", "before is the next_before of the page you read: the id of a draft of this conversation.")
		return
	}
	if err != nil {
		writeAIError(response, err)
		return
	}
	var nextBefore *string
	if next != "" {
		nextBefore = &next
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": drafts, "next_before": nextBefore})
}

func (a *API) getAIDraft(response http.ResponseWriter, request *http.Request) {
	wait := 0
	if value := request.URL.Query().Get("wait"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 0 || parsed > 20 {
			writeError(response, http.StatusBadRequest, "invalid_request", "wait is 0 to 20 seconds.")
			return
		}
		wait = parsed
	}
	workspaceID, draftID := principal(request).Workspace.ID, request.PathValue("draftId")
	// A held request is woken as the draft ends. Subscribing before the read misses nothing; past the
	// hub's cap the wait reads again on a timer instead.
	var woken <-chan struct{}
	if wait > 0 && isUUID(draftID) {
		key := "draft:" + strings.ToLower(draftID)
		if ch, err := a.liveHub.Subscribe(workspaceID, key); err == nil {
			defer a.liveHub.Unsubscribe(workspaceID, key, ch)
			woken = ch
		}
	}
	draft, err := a.ai.WaitDraft(request.Context(), workspaceID, request.PathValue("id"), draftID, time.Duration(wait)*time.Second, woken)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, draft)
}

func (a *API) discardAIDraft(response http.ResponseWriter, request *http.Request) {
	draft, err := a.ai.DiscardDraft(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), request.PathValue("draftId"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, draft)
}

func (a *API) getAITriage(response http.ResponseWriter, request *http.Request) {
	triage, autoApplied, err := a.ai.LatestTriage(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"suggestion": triage, "auto_applied": autoApplied})
}

func (a *API) createAITriage(response http.ResponseWriter, request *http.Request) {
	triage, err := a.ai.CreateTriage(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusAccepted, triage)
}

// acceptAITriage applies what the person accepts of an open suggestion (the rest of it without a
// body, or with one naming nothing) to the conversation, as a person's change, and records it.
// Accepting or undoing a suggestion changes the conversation's tags, priority and assignee, as
// PATCH /api/v1/conversations/{id} does: a token also needs conversations:update for it.
var (
	aiTriageAcceptRoute = Route{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/accept", auth.PermissionSession}
	aiTriageUndoRoute   = Route{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/undo", auth.PermissionSession}
)

func (a *API) acceptAITriage(response http.ResponseWriter, request *http.Request) {
	identity := principal(request)
	var want ai.TriageSet
	// A call from MCP without arguments has no body at all.
	if request.Body == nil {
		request.Body = http.NoBody
	}
	if err := decodeJSON(request, &want); err != nil && !errors.Is(err, io.EOF) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send tag_ids, priority and assignee_agent_id to accept, each from the suggestion; no body accepts the rest of it.")
		return
	}
	triage, err := a.ai.AcceptTriage(request.Context(), identity.Workspace.ID, aiActor(request), request.PathValue("id"), request.PathValue("suggestionId"), &want)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, triage)
}

// undoAITriage takes back what AI applied of a suggestion by itself: the parts named (tags, priority,
// assignee), or all of it without a body.
func (a *API) undoAITriage(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Parts []string `json:"parts"`
	}
	if request.Body == nil {
		request.Body = http.NoBody
	}
	if err := decodeJSON(request, &input); err != nil && !errors.Is(err, io.EOF) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send parts (tags, priority, assignee) to undo some of it; no body undoes all of it.")
		return
	}
	triage, err := a.ai.UndoTriage(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), request.PathValue("suggestionId"), input.Parts)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, triage)
}

func (a *API) dismissAITriage(response http.ResponseWriter, request *http.Request) {
	triage, err := a.ai.DismissTriage(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"), request.PathValue("suggestionId"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, triage)
}

// checkedModel names the model a check asked for, as people read it in Settings.
func checkedModel(check *ai.CheckError) string {
	if check.Model == "" {
		return "the default model"
	}
	return `"` + check.Model + `"`
}
