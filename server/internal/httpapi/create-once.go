package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// errAnswered means a create already wrote its refusal to the response; nothing is remembered for its key.
var errAnswered = errors.New("the create already answered")

// The operations whose Idempotency-Key is remembered; one key names one request of each.
const (
	createKBArticleOperation             = "kb_article"
	draftKBGapArticleOperation           = "kb_gap_draft"
	startKBImportDraftsOperation         = "kb_import_drafts_start"
	startKBGapArticleOperation           = "kb_gap_article"
	makeKBReplyArticleOperation          = "kb_reply_article"
	createKBTranslationOperation         = "kb_translation"
	restoreKBTranslationOperation        = "kb_translation_restore"
	restoreKBTranslationVersionOperation = "kb_translation_version_restore"
	publishKBArticleDraftOperation       = "kb_article_draft_publish"
	publishKBTranslationDraftOperation   = "kb_translation_draft_publish"
	createSavedReplyOperation            = "saved_reply"
	applySavedReplyOperation             = "saved_reply_apply"
	undoSavedReplyApplicationOperation   = "saved_reply_apply_undo"
	createKBTemplateOperation            = "kb_template"
	restoreKBTemplateOperation           = "kb_template_restore"
	restoreKBTemplateVersionOperation    = "kb_template_version_restore"
	sendTestMessageOperation             = "test_message"
	sendForwardingCheckOperation         = "forwarding_check"
	createInviteOperation                = "invite"
	createInvitesOperation               = "invite_bulk"
	resendInviteOperation                = "invite_resend"
	createAgentTokenOperation            = "agent_token"
	createConversationOperation          = "conversation"
	createContactOperation               = "contact"
	createTagOperation                   = "tag"
	createSavedViewOperation             = "saved_view"
	createConversationFieldOperation     = "conversation_field"
	createGroupOperation                 = "group"
	createArrivalRuleOperation           = "arrival_rule"
	createWebhookOperation               = "webhook"
	rotateWebhookSecretOperation         = "webhook_secret"
	testWebhookOperation                 = "webhook_test"
	resendWebhookOperation               = "webhook_resend"
	restoreArrivalRuleOperation          = "arrival_rule_restore"
	createKBCollectionOperation          = "kb_collection"
	createHelpCenterOperation            = "help_center"
	createChannelOperation               = "channel"
	addAIProviderOperation               = "ai_provider"
	addAILookupServerOperation           = "ai_lookup_server"
	problemReportOperation               = "problem_report"
	previewImportOperation               = "import_preview"
	previewAIChatOperation               = "ai_chat_preview"
	decideIntakeOperation                = "intake_decide"
	requeueIntakeOperation               = "intake_requeue"
	moveMessagesOperation                = "message_move"
	undoMessageMoveOperation             = "message_move_undo"
	intakeEvaluationOperation            = "intake_evaluation"
	allowOAuthOperation                  = "oauth_allow"
	resetKBVotesOperation                = "kb_votes_reset"
	clearKBConflictsOperation            = "kb_conflicts_clear"
	createKBReviewOperation              = "kb_review"
	approveKBReviewOperation             = "kb_review_approve"
	requestKBReviewChangesOperation      = "kb_review_changes"
	withdrawKBReviewOperation            = "kb_review_withdraw"
	approveKBReviewsOperation            = "kb_reviews_approve"
	publishKBArticlesOperation           = "kb_articles_publish"
	kbArticlesBulkOperation              = "kb_articles_bulk"
	kbBulkUndoOperation                  = "kb_articles_bulk_undo"
	importKBImageOperation               = "kb_image_import"
	startAIBacktestOperation             = "ai_backtest"
	addAIProcedureOperation              = "ai_procedure"
	restoreAIProcedureOperation          = "ai_procedure_restore"
	restoreAIProcedureVersionOperation   = "ai_procedure_version_restore"
	startAIProcedureSuggestionsOperation = "ai_procedure_suggestions"
	syncImportNowOperation               = "import_sync_now"
	switchImportOperation                = "import_switch"
)

// shownOnce is a create's answer that holds a secret shown once (an invite link, a token): the first
// request answers shown, and its key remembers only kept, so the secret is never stored to answer a repeat.
type shownOnce struct{ shown, kept any }

// createOnce answers a create request that may carry an Idempotency-Key: the first request runs create and
// answers 201 with what it made; a repeat with the same key and input answers 200 with that same answer and
// runs nothing; the key with other input answers 422. input is what makes two requests the same one; the
// author is added to it. create writes its own refusals and returns errAnswered after doing so.
func (a *API) createOnce(response http.ResponseWriter, request *http.Request, operation string, input []string, create func(context.Context) (any, error)) {
	a.runOnce(response, request, http.StatusCreated, operation, input, create)
}

// runOnce is createOnce for a request whose first answer is first instead of 201, such as 202 for a job
// that goes on in the background; repeats still answer 200.
func (a *API) runOnce(response http.ResponseWriter, request *http.Request, first int, operation string, input []string, create func(context.Context) (any, error)) {
	key, ok := idempotencyKey(request)
	if !ok {
		writeInvalidIdempotencyKey(response)
		return
	}
	who := principal(request)
	fingerprint := store.RequestFingerprint(append([]string{who.Agent.ID}, input...)...)
	var shown any
	answer, replayed, err := a.store.CreateOnce(request.Context(), who.Workspace.ID, operation, key, fingerprint, func(ctx context.Context) (any, error) {
		made, err := create(ctx)
		if once, ok := made.(shownOnce); ok {
			shown = once.shown
			return once.kept, err
		}
		return made, err
	})
	switch {
	case errors.Is(err, errAnswered):
		return
	case errors.Is(err, store.ErrRequestKeyReused):
		writeError(response, http.StatusUnprocessableEntity, "idempotency_key_reused",
			"This Idempotency-Key was already used for another request. Send a new key for a new one.")
		return
	case errors.Is(err, store.ErrRequestInProgress):
		writeError(response, http.StatusConflict, "request_in_progress",
			"A request with this Idempotency-Key is still running. Try again in a moment to get its answer.")
		return
	case err != nil:
		writeInternalError(response, err)
		return
	}
	if replayed {
		writeJSON(response, http.StatusOK, json.RawMessage(answer))
		return
	}
	if shown != nil {
		writeJSON(response, first, shown)
		return
	}
	writeJSON(response, first, json.RawMessage(answer))
}
