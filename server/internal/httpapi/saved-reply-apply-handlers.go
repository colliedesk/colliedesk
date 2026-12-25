package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Macros (#117, docs/user/saved-replies.md "Macros: actions with a saved reply"): a saved reply's actions
// applied to a conversation in one call, with the reply sent first, and undone.

type applySavedReplyInput struct {
	Reply *struct {
		Body            *string  `json:"body"`
		CC              []string `json:"cc"`
		SeenReplyNumber *int     `json:"seen_reply_number"`
	} `json:"reply"`
	MessageID *string `json:"message_id"`
}

// writeSavedReplyApplyError maps the refusals of an application and its undo. sent says the reply went
// out before the actions failed, so the answer says it stays sent.
func writeSavedReplyApplyError(response http.ResponseWriter, err error, sent bool) {
	if sent {
		err = &replySentError{err}
	}
	var after *replySentError
	switch {
	case errors.As(err, &after):
		// The reply went out: say so first, whatever stopped the actions, so nobody sends it again.
		writeError(response, http.StatusConflict, "actions_not_applied", "The reply was sent and stays sent, but the actions were not applied: "+
			after.reason()+" Apply them again without reply (POST .../apply with an empty body); do not send the reply again.")
	case errors.Is(err, domain.ErrSavedReplyNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No saved reply with that id in this workspace. List them with GET /api/v1/saved-replies.")
	case errors.Is(err, domain.ErrSavedReplyTrashed):
		writeError(response, http.StatusUnprocessableEntity, "saved_reply_trashed", "This saved reply is in the trash. Restore it (POST /api/v1/saved-replies/{id}/restore) before applying it. Nothing was sent or changed.")
	case errors.Is(err, domain.ErrSavedReplyApplicationNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No saved reply application with that id in this workspace. List them with GET /api/v1/conversations/{id}/saved-reply-applications.")
	case errors.Is(err, store.ErrSavedReplyMessageNotFound):
		writeError(response, http.StatusNotFound, "not_found", "message_id names no reply sent in this conversation: send the reply first, or send reply instead of message_id.")
	case errors.Is(err, store.ErrSavedReplyMessageNotAReply):
		writeError(response, http.StatusUnprocessableEntity, "not_a_reply", "message_id names a private note or a customer message: a saved reply's actions go with a reply. Send the reply, then apply with its id, or apply with {} for the actions alone. Nothing was changed.")
	case errors.Is(err, store.ErrConversationNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No conversation with that id in this workspace.")
	default:
		writeStoreError(response, err)
	}
}

// replySentError is a failure of the actions after the reply went out.
type replySentError struct{ err error }

func (e *replySentError) Error() string { return e.err.Error() }
func (e *replySentError) Unwrap() error { return e.err }
func (e *replySentError) reason() string {
	var missing *domain.RequiredFieldsError
	switch {
	case errors.As(e.err, &missing):
		return missing.Error()
	case errors.Is(e.err, store.ErrConversationSpam):
		return "the conversation is in Spam, which keeps its status."
	case errors.Is(e.err, domain.ErrSavedReplyTrashed):
		return "the saved reply was moved to the trash meanwhile."
	case errors.Is(e.err, domain.ErrSavedReplyNotFound), errors.Is(e.err, store.ErrConversationNotFound):
		return "the saved reply or the conversation is gone."
	}
	return "another change was in progress at the same time."
}

// writeApplyRefusal answers a refusal of an application or its undo: a status that would tell the
// customer is a missing messages:send, as on PATCH /conversations/{id}; the rest as
// writeSavedReplyApplyError.
func (a *API) writeApplyRefusal(response http.ResponseWriter, request *http.Request, err error, sent bool) {
	var tells *store.StatusTellsError
	if !sent && errors.As(err, &tells) {
		a.writePermissionMissingHint(response, request, principal(request),
			"This status tells the customer ("+tells.ChannelName+"), which is writing to them. Nothing was changed: apply a saved reply without that status, or ask someone who may write to customers.",
			auth.PermMessagesSend)
		return
	}
	writeSavedReplyApplyError(response, err, sent)
}

func (a *API) applySavedReply(response http.ResponseWriter, request *http.Request) {
	conversationID, replyID := request.PathValue("id"), request.PathValue("replyId")
	raw, err := io.ReadAll(io.LimitReader(request.Body, 1<<20))
	var input applySavedReplyInput
	if err == nil && len(bytes.TrimSpace(raw)) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&input)
	}
	if err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send {} to apply the actions, {\"reply\": {\"body\", \"cc\"}} to send a reply first, or {\"message_id\"} of a reply already sent.")
		return
	}
	if input.Reply != nil && input.MessageID != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send reply or message_id, not both: reply sends a new reply, message_id names one already sent.")
		return
	}
	if input.Reply != nil && ((input.Reply.Body != nil && strings.TrimSpace(*input.Reply.Body) == "") || (input.Reply.SeenReplyNumber != nil && *input.Reply.SeenReplyNumber < 0)) {
		writeError(response, http.StatusBadRequest, "invalid_request", "reply.body is the text to send; leave it out to send the saved reply's text.")
		return
	}
	who := principal(request)
	if input.Reply != nil && !who.Can(auth.PermMessagesSend) {
		a.writePermissionMissingHint(response, request, who, "Apply without reply to change only the conversation, and leave the words for a person with POST /api/v1/conversations/{id}/reply-drafts (colliedesk_reply_draft).", auth.PermMessagesSend)
		return
	}
	messageID := ""
	if input.MessageID != nil {
		if !uuidShape.MatchString(*input.MessageID) {
			writeSavedReplyApplyError(response, store.ErrSavedReplyMessageNotFound, false)
			return
		}
		messageID = *input.MessageID
	}
	// A conversation or reply of another workspace is refused before anything is sent.
	if _, err := a.store.GetConversation(request.Context(), who.Workspace.ID, conversationID); err != nil {
		writeSavedReplyApplyError(response, store.ErrConversationNotFound, false)
		return
	}
	key, ok := idempotencyKey(request)
	if !ok {
		writeInvalidIdempotencyKey(response)
		return
	}
	fingerprint := []string{conversationID, replyID, string(bytes.TrimSpace(raw))}
	a.runOnce(response, request, http.StatusOK, applySavedReplyOperation, fingerprint, func(ctx context.Context) (any, error) {
		text, err := a.store.SavedReplyReplyText(ctx, who.Workspace.ID, conversationID, replyID, who.Agent.ID)
		if err != nil {
			writeSavedReplyApplyError(response, err, false)
			return nil, errAnswered
		}
		var message *domain.Message
		if input.Reply != nil {
			body := text
			if input.Reply.Body != nil {
				body = *input.Reply.Body
			}
			if strings.TrimSpace(body) == "" {
				writeError(response, http.StatusBadRequest, "invalid_request", "The saved reply's text is empty for this conversation (a variable in it has no value here). Send reply.body with the words to send. Nothing was sent or changed.")
				return nil, errAnswered
			}
			cc, refusal := a.cleanCC(ctx, who.Workspace.ID, "outgoing", input.Reply.CC)
			if refusal != nil {
				a.writeUploadError(response, refusal)
				return nil, errAnswered
			}
			// The reply's own key comes from this request's, so a retry after a failure never sends it twice.
			replyKey := ""
			if key != "" {
				replyKey = "saved-reply-apply:" + store.RequestFingerprint(who.Agent.ID, key)
			}
			actor, _ := messageActor(who, "outgoing")
			item, replayed, err := a.store.CreateReplyOnce(ctx, who.Workspace.ID, conversationID, replyKey, actor, "outgoing", body, cc, input.Reply.SeenReplyNumber)
			if a.writeReplyConflict(response, who, err) || writeKeyReused(response, err) {
				return nil, errAnswered
			}
			if err != nil {
				writeStoreError(response, err)
				return nil, errAnswered
			}
			if !replayed {
				a.recordReply(who, "outgoing")
			}
			if !who.IsToken() {
				item.BodyHTML = a.presentMessageHTML(who.Workspace.ID, item.BodyHTML)
			}
			message, messageID = &item, item.ID
		}
		application, err := a.store.ApplySavedReply(ctx, who.Workspace.ID, savedReplyActor(ctx, who), store.SavedReplyApply{
			ConversationID: conversationID, SavedReplyID: replyID, MessageID: messageID, MayTell: who.Can(auth.PermMessagesSend)})
		if err != nil {
			a.writeApplyRefusal(response, request, err, message != nil)
			return nil, errAnswered
		}
		application.Message = message
		return application, nil
	})
}

func (a *API) listSavedReplyApplications(response http.ResponseWriter, request *http.Request) {
	items, err := a.store.SavedReplyApplications(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if err != nil {
		writeSavedReplyApplyError(response, err, false)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items})
}

func (a *API) undoSavedReplyApplication(response http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	who := principal(request)
	a.runOnce(response, request, http.StatusOK, undoSavedReplyApplicationOperation, []string{id}, func(ctx context.Context) (any, error) {
		application, err := a.store.UndoSavedReplyApplication(ctx, who.Workspace.ID, savedReplyActor(ctx, who), id, who.Can(auth.PermMessagesSend))
		if err != nil {
			a.writeApplyRefusal(response, request, err, false)
			return nil, errAnswered
		}
		return application, nil
	})
}
