package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The team's side of the help center's AI chat: the month's use, the chats and their transcripts.
// The chat's own pages and calls live below the help center (channels.HelpCenterRoute).

func (a *API) getAIChatUsage(response http.ResponseWriter, request *http.Request) {
	month, err := a.ai.ParseMonth(request.URL.Query().Get("month"))
	if err != nil {
		writeAIError(response, err)
		return
	}
	usage, err := a.ai.ChatUsage(request.Context(), principal(request).Workspace.ID, month)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, usage)
}

func (a *API) listAIChatSessions(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	filter := ai.ChatSessionFilter{ChannelID: query.Get("channel_id"), Status: query.Get("status"), ConversationID: query.Get("conversation_id"), Cursor: query.Get("cursor")}
	switch filter.Status {
	case "", ai.ChatOpen, ai.ChatEnded, ai.ChatHandedOff:
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "status is open, ended or handed_off.")
		return
	}
	switch query.Get("feedback") {
	case "":
	case "not_helpful":
		filter.NotHelpful = true
	default:
		writeError(response, http.StatusBadRequest, "invalid_request", "feedback is not_helpful.")
		return
	}
	page, err := a.ai.ChatSessions(request.Context(), principal(request).Workspace.ID, filter)
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func (a *API) getAIChatSession(response http.ResponseWriter, request *http.Request) {
	chat, err := a.ai.ChatSession(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if errors.Is(err, ai.ErrChatNotFound) {
		writeError(response, http.StatusNotFound, "not_found", "No chat with that id in this workspace.")
		return
	}
	if err != nil {
		writeAIError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, chat)
}

func (a *API) deleteAIChatSession(response http.ResponseWriter, request *http.Request) {
	err := a.ai.DeleteChatSession(request.Context(), principal(request).Workspace.ID, aiActor(request), request.PathValue("id"))
	if errors.Is(err, ai.ErrChatNotFound) {
		writeError(response, http.StatusNotFound, "not_found", "No chat with that id in this workspace.")
		return
	}
	if err != nil {
		writeAIError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

// previewAIChat answers a question as the help center's chat would, for a member of the team testing it
// (Settings → Help chat, the test chat), before the chat is live too. Nothing is shown to customers or
// stored but the call's usage.
func (a *API) previewAIChat(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Question  string `json:"question"`
		ChannelID string `json:"channel_id"`
		Locale    string `json:"locale"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send question and, to try one channel's instructions, channel_id; to ask in another language of the help center, locale.")
		return
	}
	who := principal(request)
	ctx := request.Context()
	surface := ai.ChatSurface{WorkspaceName: who.Workspace.Name}
	primary, err := a.store.PrimaryHelpCenterID(ctx, who.Workspace.ID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	// A channel named is tried on its own help center; none named, the primary's channel.
	kit := channelRouteKit{api: a, kind: helpchat.Type}
	at := channels.HelpCenter{WorkspaceID: who.Workspace.ID, HelpCenterID: primary, Primary: true}
	if input.ChannelID != "" && uuidShape.MatchString(input.ChannelID) {
		named, err := a.store.GetChannel(ctx, who.Workspace.ID, input.ChannelID)
		if err != nil && !errors.Is(err, channels.ErrNotFound) {
			writeStoreError(response, err)
			return
		}
		if err == nil && named.HelpCenterID != "" {
			at = channels.HelpCenter{WorkspaceID: who.Workspace.ID, HelpCenterID: named.HelpCenterID}
		}
	}
	channel, found, err := kit.Channel(ctx, at, input.ChannelID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	if input.ChannelID != "" && !found {
		writeError(response, http.StatusNotFound, "not_found", "No help chat channel with that id in this workspace.")
		return
	}
	surface.HelpCenterID = at.HelpCenterID
	locale, ok := a.previewLocale(response, request, at.HelpCenterID, input.Locale)
	if !ok {
		return
	}
	if found {
		config, err := a.store.ChannelConfigOf(ctx, channel)
		if err != nil {
			writeStoreError(response, err)
			return
		}
		if value, ok := config.(helpchat.Surface); ok {
			surface.ChannelID, surface.Instructions = channel.ID, value.Instructions
		}
	}
	// A press sent again (its Idempotency-Key) answers what the first one got: one paid answer per press.
	a.runOnce(response, request, http.StatusOK, previewAIChatOperation, []string{input.Question, input.ChannelID, locale}, func(ctx context.Context) (any, error) {
		result, err := a.ai.ChatPreview(ctx, who.Workspace.ID, aiActor(request), surface, input.Question, locale)
		var failed *ai.ChatPreviewError
		switch {
		case errors.Is(err, ai.ErrNoChatModel):
			a.writeNoChatModel(ctx, response, who.Workspace.ID)
		case errors.Is(err, ai.ErrChatBusy):
			response.Header().Set("Retry-After", "5")
			writeError(response, http.StatusTooManyRequests, "rate_limited", "Too many chat answers at once. Try again in a moment.")
		case errors.As(err, &failed):
			writeError(response, http.StatusBadGateway, "ai_failed", "The AI did not answer ("+failed.Code+"). Try again.")
		case err != nil:
			writeAIError(response, err)
		default:
			return result, nil
		}
		return nil, errAnswered
	})
}

// previewLocale checks the test chat's language: one the help center shows ("" its primary one, which
// it answers as ""). It reports false once it answered.
func (a *API) previewLocale(response http.ResponseWriter, request *http.Request, helpCenterID, locale string) (string, bool) {
	if locale == "" {
		return "", true
	}
	var languages []string
	err := a.store.InWorkspace(request.Context(), principal(request).Workspace.ID, func(tx pgx.Tx) error {
		var err error
		_, languages, err = store.HelpChatHelpCenterIn(request.Context(), tx, principal(request).Workspace.ID, helpCenterID)
		return err
	})
	if err != nil {
		writeStoreError(response, err)
		return "", false
	}
	for index, language := range languages {
		if strings.EqualFold(language, locale) {
			if index == 0 {
				return "", true
			}
			return language, true
		}
	}
	writeError(response, http.StatusBadRequest, "invalid_request", "locale is one of the help center's languages: "+strings.Join(languages, ", ")+".")
	return "", false
}

// writeNoChatModel answers 409 no_ai_model with what fixes it.
func (a *API) writeNoChatModel(ctx context.Context, response http.ResponseWriter, workspaceID string) {
	fix := ai.FixProvider
	_ = a.store.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		choice, err := a.ai.ChatChoiceIn(ctx, tx, workspaceID)
		if err == nil && choice.Fix != "" {
			fix = choice.Fix
		}
		return err
	})
	blocker := noAIModelBlocker(fix)
	writeError(response, http.StatusConflict, blocker.Code, strings.TrimSuffix(blocker.Message, " Nothing changed."))
}
