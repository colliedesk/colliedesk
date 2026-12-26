package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/netguard"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/webhooks"
	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
)

const (
	webhookTestsPerMinute = 10
	webhookResendLimit    = 100
)

func writeWebhookError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrWebhookNotFound):
		writeError(response, http.StatusNotFound, "not_found", "No webhook with that id in this workspace.")
	case errors.Is(err, domain.ErrWebhookLimit):
		writeError(response, http.StatusConflict, "webhook_limit", "This workspace has 10 webhooks already. Delete one first.")
	case errors.Is(err, domain.ErrWebhookChanged):
		writeError(response, http.StatusConflict, "changed_elsewhere", "This webhook changed after you read it. Nothing was changed; read it again, then make your change.")
	case errors.Is(err, domain.ErrWebhookOff):
		writeError(response, http.StatusConflict, "webhook_off", "This webhook is off. Turn it on, then send again.")
	case errors.Is(err, store.ErrSealKeysMissing):
		writeError(response, http.StatusConflict, "no_secret_store", "This server cannot keep a signing secret yet. Ask whoever runs it to add its secret key (docs: self-host, environment variables).")
	default:
		writeStoreError(response, err)
	}
}

func webhookID(response http.ResponseWriter, request *http.Request) (string, bool) {
	id := strings.ToLower(request.PathValue("id"))
	if !contactIDPattern.MatchString(id) {
		writeWebhookError(response, domain.ErrWebhookNotFound)
		return "", false
	}
	return id, true
}

// webhookFields is what a person typed for a webhook, checked and trimmed; nil fields were not sent.
type webhookFields struct {
	Name   *string
	URL    *string
	Events []string
}

// checkWebhookFields trims and checks each field sent, and answers 400 naming every bad one.
func (a *API) checkWebhookFields(response http.ResponseWriter, fields *webhookFields) bool {
	problems, code, message := map[string]string{}, "invalid_request", ""
	if fields.Name != nil {
		name := strings.TrimSpace(*fields.Name)
		fields.Name = &name
		if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n") {
			problems["name"] = "Give the webhook a name of 1 to 80 characters on one line."
		}
	}
	if fields.URL != nil {
		address := strings.TrimSpace(*fields.URL)
		fields.URL = &address
		if urlCode, problem := a.checkWebhookURL(address); problem != "" {
			problems["url"], code, message = problem, urlCode, problem
		}
	}
	if fields.Events != nil {
		var events []string
		for _, event := range domain.WebhookEvents {
			if slices.Contains(fields.Events, event) {
				events = append(events, event)
			}
		}
		unknown := slices.ContainsFunc(fields.Events, func(event string) bool { return !slices.Contains(domain.WebhookEvents, event) })
		fields.Events = events
		if len(events) == 0 || unknown {
			problems["events"] = "Pick at least one of " + strings.Join(domain.WebhookEvents, ", ") + "."
		}
	}
	if len(problems) == 0 {
		return true
	}
	if message == "" {
		message = problems["name"]
		if message == "" {
			message = problems["events"]
		}
	}
	writeErrorWith(response, http.StatusBadRequest, code, message, map[string]any{"fields": problems})
	return false
}

// checkWebhookURL says what is wrong with an address, with its error code. Where the operator allows
// private addresses (self-hosted), http and addresses inside the network are fine; every connection is
// checked again after DNS (webhooks.NewSender).
func (a *API) checkWebhookURL(address string) (code, problem string) {
	if len(address) > 2000 {
		return "invalid_url", "The address is too long: it can have at most 2,000 characters."
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "invalid_url", "Use the full address of the receiver, for example https://hooks.example.com/colliedesk."
	}
	if parsed.User != nil || strings.Contains(address, "#") {
		return "invalid_url", "Leave the user name, password and #fragment out of the address."
	}
	if a.config.AI.AllowPrivateBaseURLs {
		return "", ""
	}
	blocked, insecure := netguard.CheckURL(parsed)
	switch {
	case blocked:
		return "blocked_address", "That address is in a private network or on the server itself, so Colliedesk will not send to it. Use a public address."
	case insecure:
		return "invalid_url", "Use an https address: what is sent must not cross the network in clear."
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.Atoi(port); err != nil || number > 65535 || (number != 443 && number < 1024) {
			return "invalid_url", "Use port 443, or a port from 1024 up."
		}
	}
	return "", ""
}

func (a *API) listWebhooks(response http.ResponseWriter, request *http.Request) {
	items, err := a.store.ListWebhooks(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeWebhookError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items, "limit": domain.MaxWebhooks, "can_store_secrets": a.store.CanStoreWebhookSecrets()})
}

func (a *API) createWebhook(response http.ResponseWriter, request *http.Request) {
	var body struct {
		Name           string   `json:"name"`
		URL            string   `json:"url"`
		Events         []string `json:"events"`
		IncludeMessage bool     `json:"include_message"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "A webhook is a JSON object with name, url, events and include_message.")
		return
	}
	fields := webhookFields{Name: &body.Name, URL: &body.URL, Events: append([]string{}, body.Events...)}
	if !a.checkWebhookFields(response, &fields) {
		return
	}
	who := principal(request)
	input := store.NewWebhook{Name: *fields.Name, URL: *fields.URL, Events: fields.Events, IncludeMessage: body.IncludeMessage}
	key := []string{input.Name, input.URL, strings.Join(input.Events, ","), strconv.FormatBool(input.IncludeMessage)}
	a.createOnce(response, request, createWebhookOperation, key, func(ctx context.Context) (any, error) {
		hook, secret, err := a.store.CreateWebhook(ctx, who.Workspace.ID, who.Agent.ID, input)
		if err != nil {
			writeWebhookError(response, err)
			return nil, errAnswered
		}
		return shownOnce{shown: map[string]any{"webhook": hook, "secret": secret}, kept: map[string]any{"webhook": hook}}, nil
	})
}

func (a *API) updateWebhook(response http.ResponseWriter, request *http.Request) {
	id, ok := webhookID(response, request)
	if !ok {
		return
	}
	var body struct {
		UpdatedAt      *time.Time `json:"updated_at"`
		Name           *string    `json:"name"`
		URL            *string    `json:"url"`
		Events         []string   `json:"events"`
		IncludeMessage *bool      `json:"include_message"`
		Enabled        *bool      `json:"enabled"`
	}
	if err := decodeJSON(request, &body); err != nil || body.UpdatedAt == nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send updated_at as you read it, with what to change: name, url, events, include_message or enabled.")
		return
	}
	fields := webhookFields{Name: body.Name, URL: body.URL, Events: body.Events}
	if !a.checkWebhookFields(response, &fields) {
		return
	}
	hook, err := a.store.UpdateWebhook(request.Context(), principal(request).Workspace.ID, id, store.WebhookChange{
		Seen: *body.UpdatedAt, Name: fields.Name, URL: fields.URL, Events: fields.Events, IncludeMessage: body.IncludeMessage, Enabled: body.Enabled})
	if err != nil {
		writeWebhookError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, hook)
}

func (a *API) deleteWebhook(response http.ResponseWriter, request *http.Request) {
	id, ok := webhookID(response, request)
	if !ok {
		return
	}
	if err := a.store.DeleteWebhook(request.Context(), principal(request).Workspace.ID, id); err != nil {
		writeWebhookError(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (a *API) rotateWebhookSecret(response http.ResponseWriter, request *http.Request) {
	id, ok := webhookID(response, request)
	if !ok {
		return
	}
	who := principal(request)
	a.createOnce(response, request, rotateWebhookSecretOperation, []string{id}, func(ctx context.Context) (any, error) {
		secret, until, err := a.store.RotateWebhookSecret(ctx, who.Workspace.ID, id)
		if err != nil {
			writeWebhookError(response, err)
			return nil, errAnswered
		}
		return shownOnce{shown: map[string]any{"secret": secret, "old_secret_until": until}, kept: map[string]any{"old_secret_until": until}}, nil
	})
}

// testWebhook sends a sample event once, now, and answers with how it went.
func (a *API) testWebhook(response http.ResponseWriter, request *http.Request) {
	id, ok := webhookID(response, request)
	if !ok {
		return
	}
	who := principal(request)
	a.createOnce(response, request, testWebhookOperation, []string{id}, func(ctx context.Context) (any, error) {
		// Ten a minute, so the button cannot be used to probe ports.
		if allowed, wait := a.webhookTests.allow(who.Workspace.ID, a.now()); !allowed {
			response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeError(response, http.StatusTooManyRequests, "rate_limited", "At most 10 webhook tests a minute in a workspace; try again shortly.")
			return nil, errAnswered
		}
		// The try is recorded even when the person leaves before the receiver answers.
		ctx = context.WithoutCancel(ctx)
		desk := func(slug string) string {
			return workspacehost.Origin(a.config.Origin, a.config.HelpCenterDomain, slug)
		}
		claim, err := a.store.ClaimWebhookTest(ctx, who.Workspace.ID, id, time.Minute, desk)
		if err != nil {
			writeWebhookError(response, err)
			return nil, errAnswered
		}
		webhooks.Worker{Store: a.store, Sender: a.webhookSender, Origin: a.config.Origin, HelpCenterDomain: a.config.HelpCenterDomain, Now: a.now}.Deliver(ctx, claim)
		delivery, err := a.store.WebhookDelivery(ctx, who.Workspace.ID, claim.DeliveryID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"delivery": delivery}, nil
	})
}

func (a *API) listWebhookDeliveries(response http.ResponseWriter, request *http.Request) {
	id, ok := webhookID(response, request)
	if !ok {
		return
	}
	query := request.URL.Query()
	var statuses []string
	for _, value := range query["status"] {
		statuses = append(statuses, strings.Split(value, ",")...)
	}
	for _, status := range statuses {
		if !slices.Contains([]string{domain.WebhookQueued, domain.WebhookSent, domain.WebhookFailed, domain.WebhookNotSent}, status) {
			writeError(response, http.StatusBadRequest, "invalid_request", "status is queued, sent, failed or not_sent; join several with commas.")
			return
		}
	}
	page := 1
	if value := query.Get("page"); value != "" {
		var err error
		if page, err = strconv.Atoi(value); err != nil || page < 1 || page > 100000 {
			writeError(response, http.StatusBadRequest, "invalid_request", "page is 1 or more.")
			return
		}
	}
	items, more, err := a.store.WebhookDeliveries(request.Context(), principal(request).Workspace.ID, id, statuses, page)
	if err != nil {
		writeWebhookError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": items, "page": page, "has_more": more})
}

func (a *API) resendWebhookDeliveries(response http.ResponseWriter, request *http.Request) {
	id, ok := webhookID(response, request)
	if !ok {
		return
	}
	var body struct {
		DeliveryIDs []string `json:"delivery_ids"`
		AllFailed   bool     `json:"all_failed"`
	}
	if err := decodeJSON(request, &body); err != nil || body.AllFailed == (len(body.DeliveryIDs) > 0) || len(body.DeliveryIDs) > webhookResendLimit ||
		slices.ContainsFunc(body.DeliveryIDs, func(one string) bool { return !contactIDPattern.MatchString(strings.ToLower(one)) }) {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send delivery_ids (1 to 100 ids from the log) or all_failed: true, not both.")
		return
	}
	ids := make([]string, len(body.DeliveryIDs))
	for i, one := range body.DeliveryIDs {
		ids[i] = strings.ToLower(one)
	}
	who := principal(request)
	a.createOnce(response, request, resendWebhookOperation, append([]string{id, strconv.FormatBool(body.AllFailed)}, ids...), func(ctx context.Context) (any, error) {
		queued, err := a.store.ResendWebhookDeliveries(ctx, who.Workspace.ID, id, ids, body.AllFailed)
		if err != nil {
			writeWebhookError(response, err)
			return nil, errAnswered
		}
		return map[string]any{"queued": queued}, nil
	})
}
