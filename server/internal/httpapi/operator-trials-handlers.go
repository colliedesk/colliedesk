package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/configerr"
	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The operator console's Trials screen (#242): the cloud sign-ups in the trial email sequence, their
// activation by sign-up week, the emails sent and the E3 drafts an operator sends or discards, and a pause.

const (
	defaultTrialsLimit = 50
	maxTrialsLimit     = 200
	defaultPauseHours  = 48
	maxPauseHours      = 720
	activationWeeks    = 12
	maxActivationWeeks = 104
)

// lifecycleService is the trial email service this server runs, or one that only reads when it sends none.
func (a *API) lifecycleService() *lifecycle.Service {
	if a.config.Lifecycle != nil {
		return a.config.Lifecycle
	}
	return lifecycle.New(lifecycle.Config{DB: a.db, Store: a.store, Now: a.now})
}

func listLimit(response http.ResponseWriter, request *http.Request) (int, bool) {
	limit := defaultTrialsLimit
	if value := request.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > maxTrialsLimit {
			writeError(response, http.StatusBadRequest, "invalid_request", "limit must be a whole number from 1 to 200.")
			return 0, false
		}
		limit = parsed
	}
	return limit, true
}

func (a *API) listOperatorTrials(response http.ResponseWriter, request *http.Request) {
	limit, ok := listLimit(response, request)
	if !ok {
		return
	}
	trials, err := a.lifecycleService().Trials(request.Context(), limit)
	if err != nil {
		writeInternalError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": trials})
}

func (a *API) getOperatorTrialActivation(response http.ResponseWriter, request *http.Request) {
	today := a.now().UTC().Truncate(24 * time.Hour)
	to, from := today, today.AddDate(0, 0, -7*activationWeeks)
	for name, target := range map[string]*time.Time{"from": &from, "to": &to} {
		if value := request.URL.Query().Get(name); value != "" {
			parsed, err := time.Parse(time.DateOnly, value)
			if err != nil {
				writeError(response, http.StatusBadRequest, "invalid_request", name+" must be a date, YYYY-MM-DD.")
				return
			}
			*target = parsed
		}
	}
	if to.Before(from) || to.Sub(from) > 7*maxActivationWeeks*24*time.Hour {
		writeError(response, http.StatusBadRequest, "invalid_request", "from must be on or before to, at most 104 weeks apart.")
		return
	}
	report, err := a.lifecycleService().Activation(request.Context(), from, to)
	if err != nil {
		writeInternalError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, report)
}

// trialWorkspace reads the workspace_id of the path; false after answering 404 for one that is not an id.
func trialWorkspace(response http.ResponseWriter, request *http.Request) (string, bool) {
	id := request.PathValue("workspace_id")
	if !isUUID(id) {
		writeError(response, http.StatusNotFound, "not_found", "No cloud sign-up has this workspace id.")
		return "", false
	}
	return id, true
}

func writeLifecycleError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, lifecycle.ErrNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No cloud sign-up has this workspace id.")
	case errors.Is(err, lifecycle.ErrNotDrafted):
		writeError(response, http.StatusConflict, "not_drafted", "This email is not a draft: it was sent, discarded or never drafted. List the drafts with status drafted.")
	case errors.Is(err, lifecycle.ErrNoMailer):
		writeError(response, http.StatusServiceUnavailable, "mail_unavailable", "Trial emails cannot be sent from this server: set lifecycle.from and outbound email.")
	case errors.Is(err, lifecycle.ErrNotSendable):
		writeError(response, http.StatusConflict, "not_sendable", "This workspace gets no more trial emails: it paid, or its recipient turned them off. Discard the draft.")
	case errors.Is(err, lifecycle.ErrSendFailed):
		writeError(response, http.StatusBadGateway, "mail_failed", "The mail relay did not take the email; it stays a draft. Try again.")
	default:
		writeInternalError(response, err)
	}
}

func (a *API) pauseOperatorTrialEmails(response http.ResponseWriter, request *http.Request) {
	id, ok := trialWorkspace(response, request)
	if !ok {
		return
	}
	var input struct {
		Hours *int `json:"hours"`
	}
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &input); err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "Send hours, a whole number from 1 to 720, or no body for 48 hours.")
			return
		}
	}
	hours := defaultPauseHours
	if input.Hours != nil {
		if *input.Hours < 1 || *input.Hours > maxPauseHours {
			writeError(response, http.StatusBadRequest, "invalid_request", "hours must be from 1 to 720.")
			return
		}
		hours = *input.Hours
	}
	until, err := a.lifecycleService().Pause(request.Context(), id, time.Duration(hours)*time.Hour, "operator")
	if err != nil {
		writeLifecycleError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"workspace_id": id, "paused_until": until})
}

func (a *API) resumeOperatorTrialEmails(response http.ResponseWriter, request *http.Request) {
	id, ok := trialWorkspace(response, request)
	if !ok {
		return
	}
	if err := a.lifecycleService().Resume(request.Context(), id); err != nil {
		writeLifecycleError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"workspace_id": id, "paused_until": nil})
}

var lifecycleStatuses = []string{"drafted", "sent", "rejected", "discarded"}

func (a *API) listOperatorLifecycleEmails(response http.ResponseWriter, request *http.Request) {
	limit, ok := listLimit(response, request)
	if !ok {
		return
	}
	status, workspace := request.URL.Query().Get("status"), request.URL.Query().Get("workspace_id")
	if status != "" && !slices.Contains(lifecycleStatuses, status) {
		writeError(response, http.StatusBadRequest, "invalid_request", "status must be drafted, sent, rejected or discarded.")
		return
	}
	if workspace != "" {
		if !isUUID(workspace) {
			writeError(response, http.StatusBadRequest, "invalid_request", "workspace_id must be a workspace id.")
			return
		}
	}
	emails, err := a.lifecycleService().Emails(request.Context(), status, workspace, limit)
	if err != nil {
		writeInternalError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": emails})
}

// lifecycleKey reads the key of the path; false after answering 404 for one that is not an email key.
func lifecycleKey(response http.ResponseWriter, request *http.Request) (string, bool) {
	key := request.PathValue("key")
	if !slices.Contains(lifecycle.Keys, key) {
		writeError(response, http.StatusNotFound, "not_found", "No trial email has this key; the keys are E0 to E9, P1, P3, P7 and paid_d14.")
		return "", false
	}
	return key, true
}

func (a *API) sendOperatorLifecycleEmail(response http.ResponseWriter, request *http.Request) {
	id, ok := trialWorkspace(response, request)
	if !ok {
		return
	}
	key, ok := lifecycleKey(response, request)
	if !ok {
		return
	}
	var input struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &input); err != nil {
			writeError(response, http.StatusBadRequest, "invalid_request", "Send subject and body to change the draft, or no body to send it as drafted.")
			return
		}
	}
	if len([]rune(input.Subject)) > 200 || len([]rune(input.Body)) > 20000 || oneLine(input.Subject, 200) != input.Subject {
		writeError(response, http.StatusBadRequest, "invalid_request", "subject is one line of at most 200 characters; body at most 20,000.")
		return
	}
	a.lifecycleOnce(response, request, "lifecycle-send", []string{id, key, input.Subject, input.Body}, func(ctx context.Context) (any, error) {
		return a.lifecycleService().SendDraft(ctx, id, key, input.Subject, input.Body)
	})
}

func (a *API) discardOperatorLifecycleEmail(response http.ResponseWriter, request *http.Request) {
	id, ok := trialWorkspace(response, request)
	if !ok {
		return
	}
	key, ok := lifecycleKey(response, request)
	if !ok {
		return
	}
	a.lifecycleOnce(response, request, "lifecycle-discard", []string{id, key}, func(ctx context.Context) (any, error) {
		return a.lifecycleService().Discard(ctx, id, key)
	})
}

// lifecycleOnce runs a send or a discard once per Idempotency-Key of the operator: a repeat answers 200 with
// what the first answered and sends nothing again. Without a key it runs as asked.
func (a *API) lifecycleOnce(response http.ResponseWriter, request *http.Request, operation string, input []string, run func(context.Context) (any, error)) {
	key, ok := idempotencyKey(request)
	if !ok {
		writeInvalidIdempotencyKey(response)
		return
	}
	if key == "" || a.config.Operators == nil {
		out, err := run(request.Context())
		if err != nil {
			writeLifecycleError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, out)
		return
	}
	var first any
	var failed error
	stored, replayed, err := a.config.Operators.Once(request.Context(), operatorPrincipal(request).Operator.ID, operation, key,
		[]byte(store.RequestFingerprint(input...)), func(ctx context.Context) (any, error) {
			first, failed = run(ctx)
			return first, failed
		})
	switch {
	case failed != nil:
		writeLifecycleError(response, failed)
	case errors.Is(err, auth.ErrOperatorKeyReused):
		writeSaid(response, http.StatusUnprocessableEntity, "idempotency_key_reused", configerr.Say("idempotency_key_reused", nil))
	case errors.Is(err, auth.ErrOperatorKeyInFlight):
		writeSaid(response, http.StatusConflict, "request_in_progress", configerr.Say("request_in_progress", nil))
	case err != nil:
		writeInternalError(response, err)
	case replayed:
		response.Header().Set("Content-Type", "application/json")
		response.WriteHeader(http.StatusOK)
		_, _ = response.Write(stored)
	default:
		writeJSON(response, http.StatusOK, first)
	}
}
