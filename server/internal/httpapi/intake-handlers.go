package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels/pipeline"
	"github.com/colliedesk/colliedesk/server/internal/intake"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The intake queue of chat channels (docs/user/channels.md "Intake queue"): what customers said in one
// go, decided by the channel's rules, AI or a person. Every route needs a session or a token of the
// workspace; reading what customers wrote needs messages:read.

const intakeDecideRoute = "/api/v1/intake/gatherings/{id}/decide"

func (a *API) intakeService() *intake.Service {
	return intake.New(a.store, a.pipeline, a.now)
}

func writeIntakeError(response http.ResponseWriter, err error) {
	var conflict *intake.ConflictError
	switch {
	case errors.As(err, &conflict):
		body := map[string]any{"code": "gathering_decided", "message": "This card was decided otherwise meanwhile; nothing changed.",
			"state": conflict.Outcome.State, "decided_by": nil, "decided_by_agent_id": nil, "conversation_id": nil}
		if conflict.Changed {
			body["code"], body["message"] = "gathering_changed",
				"The customer added messages to this card since you read it; nothing was decided. Read the card again (its item_count) and decide."
		}
		if conflict.Outcome.DecidedBy != "" {
			body["decided_by"] = conflict.Outcome.DecidedBy
		}
		if conflict.Outcome.DecidedByAgentID != "" {
			body["decided_by_agent_id"] = conflict.Outcome.DecidedByAgentID
		}
		if conflict.Outcome.ConversationID != "" {
			body["conversation_id"] = conflict.Outcome.ConversationID
		}
		writeJSON(response, http.StatusConflict, map[string]any{"error": errorBody(response, body)})
	case errors.Is(err, store.ErrGatheringNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No intake card with that id in this workspace.")
	case errors.Is(err, intake.ErrNotASuggestion):
		writeError(response, http.StatusBadRequest, "invalid_request", "follows_decision_id is not an AI suggestion of this card.")
	case errors.Is(err, store.ErrNotACandidate):
		writeError(response, http.StatusBadRequest, "invalid_request", "conversation_id is not one this card may join: it is of another place, customer or channel, or merged away. Nothing was decided.")
	case errors.Is(err, intake.ErrInvalid):
		writeError(response, http.StatusBadRequest, "invalid_request", "Send action create, attach with conversation_id, or ignore.")
	case errors.Is(err, pipeline.ErrNotAnOpenCommand):
		writeError(response, http.StatusBadRequest, "invalid_request", "command is one of the channel's commands that opens a request.")
	case errors.Is(err, store.ErrBadCursor):
		writeError(response, http.StatusBadRequest, "invalid_request", "The cursor is not one this server handed out.")
	default:
		writeStoreError(response, err)
	}
}

func (a *API) listIntakeGatherings(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	list := query.Get("state")
	if list == "" {
		list = store.IntakeListReview
	}
	switch list {
	case store.IntakeListReview, store.IntakeListDeciding, store.IntakeListIgnored, store.IntakeListDecided:
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "state is review, deciding, ignored or decided.")
		return
	}
	channel := query.Get("channel_id")
	if channel != "" && !uuidShape.MatchString(channel) {
		writeError(response, http.StatusBadRequest, "invalid_request", "channel_id is a channel's id.")
		return
	}
	scope := query.Get("scope")
	if scope != "" && !scopeShape.MatchString(scope) {
		writeError(response, http.StatusBadRequest, "invalid_request", "scope is a scope of the channel's type.")
		return
	}
	decidedBy := query.Get("decided_by")
	switch decidedBy {
	case "", store.DecidedByRules, store.DecidedByAI, store.DecidedByAgent:
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "decided_by is rules, ai or agent.")
		return
	}
	detail, most := false, store.MaxIntakePage
	switch query.Get("detail") {
	case "", "false":
	case "true":
		detail, most = true, store.MaxIntakeDetailPage
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "detail is true or false.")
		return
	}
	limit := 0
	if raw := query.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > most {
			writeError(response, http.StatusBadRequest, "invalid_request", "limit is a number from 1 to 50, or to 10 with detail.")
			return
		}
		limit = value
	}
	if detail {
		page, err := a.store.IntakeGatheringDetails(request.Context(), principal(request).Workspace.ID, list, channel, scope, decidedBy, query.Get("cursor"), limit, a.now())
		if err != nil {
			writeIntakeError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, page)
		return
	}
	page, err := a.store.IntakeGatherings(request.Context(), principal(request).Workspace.ID, list, channel, scope, decidedBy, query.Get("cursor"), limit)
	if err != nil {
		writeIntakeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func (a *API) getIntakeGathering(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	if !uuidShape.MatchString(id) {
		writeIntakeError(response, store.ErrGatheringNotFound)
		return
	}
	detail, err := a.store.IntakeGatheringByID(request.Context(), principal(request).Workspace.ID, id, a.now())
	if err != nil {
		writeIntakeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, detail)
}

// getIntakeGatheringFile streams one file of an item on a card, so a person sees the picture or video a
// customer sent before deciding the card. Like an attachment it is a download, never a page; a file the
// channel could not fetch, or not yet, is 404.
func (a *API) getIntakeGatheringFile(response http.ResponseWriter, request *http.Request) {
	workspaceID := principal(request).Workspace.ID
	index, err := strconv.Atoi(request.PathValue("index"))
	if err != nil || index < 0 || index > 999 {
		writeIntakeError(response, store.ErrGatheringNotFound)
		return
	}
	file, err := a.store.IntakeGatheringFile(request.Context(), workspaceID, request.PathValue("id"), request.PathValue("itemId"), index)
	if err != nil && !errors.Is(err, store.ErrGatheringNotFound) {
		writeIntakeError(response, err)
		return
	}
	a.streamDownload(response, request, err == nil && file.Status == "stored" && file.Key != "", workspaceID, request.PathValue("itemId"), file.Name, file.Size, file.SHA256, file.Key)
}

func (a *API) decideIntakeGathering(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	if !uuidShape.MatchString(id) {
		writeIntakeError(response, store.ErrGatheringNotFound)
		return
	}
	_, input, ok := readIntakeDecision(response, request)
	if !ok {
		return
	}
	who := principal(request)
	// Opening a conversation may tell the customer it was received: that needs messages:send.
	needs := auth.PermConversationsUpdate
	if input.Action == intake.Create {
		needs = auth.PermMessagesSend
	}
	if !who.Can(needs) {
		a.writePermissionMissing(response, request, who, needs)
		return
	}
	actor := store.ChannelActor{AgentID: who.Agent.ID}
	if who.IsToken() {
		actor.TokenID = who.SessionID
	}
	fingerprint := []string{input.Action, input.ConversationID, input.Command, input.Subject, input.IgnoreReason, input.FollowsDecisionID}
	if input.ItemCount != nil {
		fingerprint = append(fingerprint, strconv.Itoa(*input.ItemCount))
	}
	a.decideOnce(response, request, decideIntakeOperation, fingerprint, func(ctx context.Context) error {
		_, err := a.intakeService().Decide(ctx, who.Workspace.ID, id, intake.Decision{Action: input.Action, ConversationID: input.ConversationID,
			Command: input.Command, Subject: input.Subject, IgnoreReason: input.IgnoreReason, FollowsDecisionID: input.FollowsDecisionID, ItemCount: input.ItemCount},
			store.DecidedByAgent, actor)
		return err
	})
}

// decideOnce runs a decision on the card of the request's path under its Idempotency-Key and answers the
// card as it stands: a press sent again answers what the first one got and decides nothing more. A token
// that may decide cards but not read messages gets it without what the customer wrote, as reading the card
// would refuse it; which of the two it gets is part of the input, so a repeat never shows more.
func (a *API) decideOnce(response http.ResponseWriter, request *http.Request, operation string, input []string, decide func(context.Context) error) {
	who := principal(request)
	hidden := !who.Can(auth.PermMessagesRead)
	a.runOnce(response, request, http.StatusOK, operation, append([]string{request.PathValue("id"), strconv.FormatBool(hidden)}, input...), func(ctx context.Context) (any, error) {
		if err := decide(ctx); err != nil {
			writeIntakeError(response, err)
			return nil, errAnswered
		}
		card, err := a.store.IntakeGatheringByID(ctx, who.Workspace.ID, request.PathValue("id"), a.now())
		if err != nil {
			writeIntakeError(response, err)
			return nil, errAnswered
		}
		if hidden {
			card = withoutCustomerText(card)
		}
		return card, nil
	})
}

// withoutCustomerText keeps of a card how it stands and drops what the customer wrote and who they are:
// the lane names the sender, and the conversations it may join carry customers' subjects and names.
func withoutCustomerText(detail store.IntakeGatheringDetail) store.IntakeGatheringDetail {
	detail.Preview, detail.Sender, detail.Items, detail.LaneKey = "", store.ChatSender{}, []store.ChatItem{}, ""
	detail.Candidates, detail.Context, detail.TeamReply = []store.IntakeCandidate{}, []store.ChatItem{}, nil
	if detail.Place != nil {
		detail.Place = &store.IntakePlace{Kind: detail.Place.Kind}
	}
	if detail.Suggestion != nil {
		suggestion := *detail.Suggestion
		suggestion.Subject, suggestion.Reason, suggestion.TargetSubject, suggestion.RunnerUpSubject = nil, nil, nil, nil
		detail.Suggestion = &suggestion
	}
	if detail.AIDecision != nil {
		decision := *detail.AIDecision
		decision.Reason = nil
		detail.AIDecision = &decision
	}
	decisions := make([]store.IntakeDecisionView, len(detail.Decisions))
	for i, decision := range detail.Decisions {
		decision.Subject, decision.Reason = nil, nil
		decisions[i] = decision
	}
	detail.Decisions = decisions
	return detail
}

type intakeDecisionInput struct {
	Action         string `json:"action"`
	ConversationID string `json:"conversation_id"`
	Command        string `json:"command"`
	Subject        string `json:"subject"`
	IgnoreReason   string `json:"ignore_reason"`
	// FollowsDecisionID is the AI suggestion of the card the decision follows.
	FollowsDecisionID string `json:"follows_decision_id"`
	// ItemCount is how many messages of the card the decider read.
	ItemCount *int `json:"item_count"`
}

// ignoreReasons are why a person may say a card is set aside.
var ignoreReasons = []string{"chat", "handled_in_chat", "duplicate", "other"}

func readIntakeDecision(response http.ResponseWriter, request *http.Request) ([]byte, intakeDecisionInput, bool) {
	var input intakeDecisionInput
	body, err := readJSONBody(request, &input)
	switch {
	case err != nil:
	case input.Action != intake.Create && input.Action != intake.Attach && input.Action != intake.Ignore:
	case input.Action == intake.Attach && !uuidShape.MatchString(input.ConversationID):
	case input.Action != intake.Attach && input.ConversationID != "":
	case input.Action != intake.Create && (input.Command != "" || input.Subject != ""):
	case input.IgnoreReason != "" && (input.Action != intake.Ignore || !slices.Contains(ignoreReasons, input.IgnoreReason)):
	case len([]rune(input.Subject)) > 200 || len(input.Command) > 40:
	case input.ItemCount != nil && *input.ItemCount < 1:
		writeError(response, http.StatusBadRequest, "invalid_request", "item_count is how many messages of the card you read: 1 or more.")
		return nil, input, false
	case input.FollowsDecisionID != "" && !uuidShape.MatchString(input.FollowsDecisionID):
		writeError(response, http.StatusBadRequest, "invalid_request", "follows_decision_id is not an AI suggestion of this card.")
		return nil, input, false
	default:
		return body, input, true
	}
	writeError(response, http.StatusBadRequest, "invalid_request",
		"Send action: create (with an optional command and subject), attach with conversation_id, or ignore (with an optional ignore_reason: chat, handled_in_chat, duplicate or other).")
	return nil, input, false
}

func (a *API) requeueIntakeGathering(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	if !uuidShape.MatchString(id) {
		writeIntakeError(response, store.ErrGatheringNotFound)
		return
	}
	who := principal(request)
	actor := store.ChannelActor{AgentID: who.Agent.ID}
	if who.IsToken() {
		actor.TokenID = who.SessionID
	}
	a.decideOnce(response, request, requeueIntakeOperation, nil, func(ctx context.Context) error {
		_, err := a.intakeService().Requeue(ctx, who.Workspace.ID, id, actor)
		return err
	})
}

func (a *API) getIntakeSummary(response http.ResponseWriter, request *http.Request) {
	summary, err := a.store.IntakeSummaryOf(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeIntakeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, summary)
}

func (a *API) getIntakeStats(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	channel := query.Get("channel_id")
	if channel != "" && !uuidShape.MatchString(channel) {
		writeError(response, http.StatusBadRequest, "invalid_request", "channel_id is a channel's id.")
		return
	}
	days := 7
	if raw := query.Get("days"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 90 {
			writeError(response, http.StatusBadRequest, "invalid_request", "days is a number from 1 to 90.")
			return
		}
		days = value
	}
	stats, err := a.store.IntakeStatsOf(request.Context(), principal(request).Workspace.ID, channel, days, a.now())
	if err != nil {
		writeIntakeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, stats)
}

func (a *API) getConversationIntake(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	if !uuidShape.MatchString(id) {
		writeError(response, http.StatusNotFound, "not_found", "Conversation not found.")
		return
	}
	found, err := a.store.ConversationIntakeOf(request.Context(), principal(request).Workspace.ID, id)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, found)
}

// scopeShape is a scope's name as types declare them.
var scopeShape = regexp.MustCompile(`^[a-z_]{1,40}$`)
