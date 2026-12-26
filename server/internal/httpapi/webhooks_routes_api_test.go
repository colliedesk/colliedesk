package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels/pipeline"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/standardwebhooks"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/colliedesk/colliedesk/server/internal/webhooks"
	"github.com/jackc/pgx/v5/pgxpool"
)

// hookReceiver is the other system: a local HTTP server that keeps what it got and answers status.
type hookReceiver struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	got    []*http.Request
	bodies []string
}

func newHookReceiver(t *testing.T) *hookReceiver {
	t.Helper()
	r := &hookReceiver{status: http.StatusOK}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.got, r.bodies = append(r.got, req.Clone(context.Background())), append(r.bodies, string(body))
		w.WriteHeader(r.status)
		_, _ = w.Write([]byte("the receiver's own page"))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *hookReceiver) answer(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = status
}

func (r *hookReceiver) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.bodies)
}

// verifies says whether request i was signed with secret.
func (r *hookReceiver) verifies(i int, secret string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	header := r.got[i].Header
	seconds, _ := strconv.ParseInt(header.Get("webhook-timestamp"), 10, 64)
	return standardwebhooks.Verify(secret, header.Get("webhook-id"), header.Get("webhook-timestamp"), header.Get("webhook-signature"), []byte(r.bodies[i]), time.Unix(seconds, 0)) == nil
}

// hookDesk is a server that keeps secrets and may reach this machine, with one workspace.
type hookDesk struct {
	api       http.Handler
	service   *auth.Service
	pool      *pgxpool.Pool
	admin, ws string
	ahead     *time.Duration
}

func hookConfig(ahead *time.Duration) func(*httpapi.Config) {
	return func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI.AllowPrivateBaseURLs = true
		config.Now = func() time.Time { return time.Now().UTC().Add(*ahead) }
	}
}

func newHookDesk(t *testing.T, name string) hookDesk {
	t.Helper()
	ahead := new(time.Duration)
	api, service, pool, _ := testAPIWithConfig(t, hookConfig(ahead))
	d := hookDesk{api: api, service: service, pool: pool, ahead: ahead}
	d.admin = createSession(t, api, service, name, "admin@"+strings.ToLower(strings.ReplaceAll(name, " ", "-"))+".example.com")
	d.ws = workspaceID(t, api, d.admin)
	return d
}

type madeWebhook struct {
	Webhook domain.Webhook `json:"webhook"`
	Secret  string         `json:"secret"`
}

func makeWebhook(t *testing.T, api http.Handler, token, address string, extra ...map[string]any) madeWebhook {
	t.Helper()
	body := map[string]any{"name": "CRM", "url": address, "events": allWebhookEvents}
	for _, more := range extra {
		for key, value := range more {
			body[key] = value
		}
	}
	response := request(t, api, http.MethodPost, "/api/v1/webhooks", body, token, nil)
	wantResponse(t, response, http.StatusCreated, "")
	var made madeWebhook
	decode(t, response, &made)
	return made
}

func deliveriesOf(t *testing.T, api http.Handler, token, id, query string) []domain.WebhookDelivery {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/webhooks/"+id+"/deliveries"+query, nil, token, nil)
	wantResponse(t, response, http.StatusOK, "")
	var page struct {
		Items []domain.WebhookDelivery `json:"items"`
	}
	decode(t, response, &page)
	return page.Items
}

// send runs one pass of the delivery worker over the server's store.
func sendWebhooks(t *testing.T, api http.Handler, ahead time.Duration) {
	t.Helper()
	worker := webhooks.Worker{Store: api.(*httpapi.Server).Store(), Sender: webhooks.NewSender(true, nil, nil), Origin: testOrigin,
		Now: func() time.Time { return time.Now().UTC().Add(ahead + 2*time.Second) }}
	if err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func withKey(t *testing.T, api http.Handler, path string, body any, token, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := newRequest(t, http.MethodPost, path, body, token, nil)
	req.Header.Set("Idempotency-Key", key)
	return serve(api, req)
}

func TestAWebhookSecretIsSealedAndRotatesWithoutAGap(t *testing.T) {
	d := newHookDesk(t, "Secret Desk")
	crm := newHookReceiver(t)
	body := map[string]any{"name": "CRM", "url": crm.URL, "events": allWebhookEvents}
	response := withKey(t, d.api, "/api/v1/webhooks", body, d.admin, "hook-1")
	wantResponse(t, response, http.StatusCreated, "")
	var made madeWebhook
	decode(t, response, &made)
	if !strings.HasPrefix(made.Secret, "whsec_") {
		t.Fatalf("secret = %q", made.Secret)
	}
	// A repeat, and every read, answer without it; the database holds it sealed only.
	again := withKey(t, d.api, "/api/v1/webhooks", body, d.admin, "hook-1")
	wantResponse(t, again, http.StatusOK, "")
	listed := request(t, d.api, http.MethodGet, "/api/v1/webhooks", nil, d.admin, nil)
	stored := queryString(t, d.pool, `SELECT (SELECT string_agg(row_to_json(w)::text||encode(w.sealed_secret,'escape'),'') FROM webhooks w)
		||coalesce((SELECT string_agg(row_to_json(k)::text,'') FROM request_idempotency_keys k),'')`)
	for name, text := range map[string]string{"a repeated create": again.Body.String(), "the list": listed.Body.String(), "the database": stored} {
		if strings.Contains(text, strings.TrimPrefix(made.Secret, "whsec_")) {
			t.Errorf("%s holds the secret", name)
		}
	}

	path := "/api/v1/webhooks/" + made.Webhook.ID
	wantResponse(t, request(t, d.api, http.MethodPost, path+"/test", nil, d.admin, nil), http.StatusCreated, "")
	response = request(t, d.api, http.MethodPost, path+"/secret", nil, d.admin, nil)
	wantResponse(t, response, http.StatusCreated, "")
	var rotated struct {
		Secret         string    `json:"secret"`
		OldSecretUntil time.Time `json:"old_secret_until"`
	}
	decode(t, response, &rotated)
	if rotated.Secret == made.Secret || time.Until(rotated.OldSecretUntil) < 23*time.Hour {
		t.Fatalf("rotated = %+v", rotated)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, path+"/test", nil, d.admin, nil), http.StatusCreated, "")
	*d.ahead = 25 * time.Hour
	wantResponse(t, request(t, d.api, http.MethodPost, path+"/test", nil, d.admin, nil), http.StatusCreated, "")
	for i, want := range [][2]bool{{true, false}, {true, true}, {false, true}} {
		if got := [2]bool{crm.verifies(i, made.Secret), crm.verifies(i, rotated.Secret)}; got != want {
			t.Errorf("try %d verifies with old, new = %v, want %v", i+1, got, want)
		}
	}
}

func TestAWebhookKeepsNoSecretWithoutAKeyRing(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Keyless", "admin@keyless.example.com")
	var list struct {
		CanStoreSecrets bool `json:"can_store_secrets"`
		Limit           int  `json:"limit"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/webhooks", nil, admin, nil), &list)
	if list.CanStoreSecrets || list.Limit != 10 {
		t.Errorf("list = %+v", list)
	}
	response := request(t, api, http.MethodPost, "/api/v1/webhooks", map[string]any{"name": "CRM", "url": "https://hooks.example.com/x", "events": allWebhookEvents}, admin, nil)
	wantResponse(t, response, http.StatusConflict, "no_secret_store")
	if strings.Contains(response.Body.String(), "MAILBOX") {
		t.Errorf("a screen names a server variable: %s", response.Body.String())
	}
}

func TestAPrivateAddressIsRefusedWhenSaved(t *testing.T) {
	api, service, _, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
	})
	admin := createSession(t, api, service, "Guarded", "admin@guarded.example.com")
	made := makeWebhook(t, api, admin, "https://hooks.example.com:8443/x?key=1")
	for address, code := range map[string]string{
		"https://127.0.0.1/x": "blocked_address", "https://localhost:8443/x": "blocked_address", "https://n8n.localhost/x": "blocked_address",
		"https://169.254.169.254/latest": "blocked_address", "https://[::1]/x": "blocked_address", "https://10.0.0.5/x": "blocked_address",
		"http://hooks.example.com/x": "invalid_url", "ftp://hooks.example.com/x": "invalid_url", "hooks.example.com": "invalid_url",
		"https://user:pw@hooks.example.com/x": "invalid_url", "https://hooks.example.com/x#top": "invalid_url", "https://hooks.example.com:22/x": "invalid_url",
		"https://hooks.example.com/" + strings.Repeat("a", 2000): "invalid_url",
	} {
		for _, call := range []struct {
			method, path string
			body         map[string]any
		}{
			{http.MethodPost, "/api/v1/webhooks", map[string]any{"name": "CRM", "url": address, "events": allWebhookEvents}},
			{http.MethodPatch, "/api/v1/webhooks/" + made.Webhook.ID, map[string]any{"url": address, "updated_at": made.Webhook.UpdatedAt}},
		} {
			response := request(t, api, call.method, call.path, call.body, admin, nil)
			wantResponse(t, response, http.StatusBadRequest, code)
			var failed struct {
				Error struct {
					Fields map[string]string `json:"fields"`
				} `json:"error"`
			}
			decode(t, response, &failed)
			if failed.Error.Fields["url"] == "" {
				t.Errorf("%s %s: no message for the url field: %s", call.method, address, response.Body.String())
			}
		}
	}
	response := request(t, api, http.MethodPost, "/api/v1/webhooks", map[string]any{"name": " ", "url": "https://hooks.example.com/x", "events": []string{"ticket.made"}}, admin, nil)
	wantResponse(t, response, http.StatusBadRequest, "invalid_request")
	if !strings.Contains(response.Body.String(), `"name"`) || !strings.Contains(response.Body.String(), `"events"`) {
		t.Errorf("fields = %s", response.Body.String())
	}

	// The operator's switch for private addresses, self-hosted, covers webhooks.
	open := newHookDesk(t, "Inside")
	makeWebhook(t, open.api, open.admin, "http://127.0.0.1:5678/webhook/colliedesk")
	long := request(t, api, http.MethodPost, "/api/v1/webhooks",
		map[string]any{"name": "CRM", "url": "https://hooks.example.com/" + strings.Repeat("a", 2000), "events": allWebhookEvents}, admin, nil)
	if !strings.Contains(long.Body.String(), "at most 2,000 characters") {
		t.Errorf("an address over 2,000 characters: %s, want its length named", long.Body.String())
	}
}

func TestAWorkspaceHasAtMostTenWebhooksAndChangesAreNotLost(t *testing.T) {
	d := newHookDesk(t, "Limits")
	first := makeWebhook(t, d.api, d.admin, "https://hooks.example.com/0")
	for i := 1; i < 10; i++ {
		makeWebhook(t, d.api, d.admin, "https://hooks.example.com/"+strconv.Itoa(i))
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/webhooks", map[string]any{"name": "One more", "url": "https://hooks.example.com/x", "events": allWebhookEvents}, d.admin, nil)
	wantResponse(t, response, http.StatusConflict, "webhook_limit")

	path := "/api/v1/webhooks/" + first.Webhook.ID
	response = request(t, d.api, http.MethodPatch, path, map[string]any{"enabled": false, "updated_at": first.Webhook.UpdatedAt}, d.admin, nil)
	wantResponse(t, response, http.StatusOK, "")
	var off domain.Webhook
	decode(t, response, &off)
	if off.Enabled || off.OffReason == nil || *off.OffReason != "person" || off.OffAt == nil {
		t.Errorf("off = %+v", off)
	}
	response = request(t, d.api, http.MethodPatch, path, map[string]any{"name": "Stale", "updated_at": first.Webhook.UpdatedAt}, d.admin, nil)
	wantResponse(t, response, http.StatusConflict, "changed_elsewhere")
	response = request(t, d.api, http.MethodPatch, path, map[string]any{"enabled": true, "events": []string{"conversation.created"}, "updated_at": off.UpdatedAt}, d.admin, nil)
	wantResponse(t, response, http.StatusOK, "")
	var on domain.Webhook
	decode(t, response, &on)
	if !on.Enabled || on.OffReason != nil || on.OffAt != nil || on.Name != "CRM" || !slices.Equal(on.Events, []string{"conversation.created"}) {
		t.Errorf("on = %+v", on)
	}
	wantResponse(t, request(t, d.api, http.MethodDelete, path, nil, d.admin, nil), http.StatusNoContent, "")
	wantResponse(t, request(t, d.api, http.MethodDelete, path, nil, d.admin, nil), http.StatusNotFound, "not_found")
}

func TestTheTestButtonSaysWhatTheServerAnswered(t *testing.T) {
	d := newHookDesk(t, "Test Button")
	crm := newHookReceiver(t)
	made := makeWebhook(t, d.api, d.admin, crm.URL)
	test := func(address string) domain.WebhookDelivery {
		t.Helper()
		response := request(t, d.api, http.MethodPost, "/api/v1/webhooks/"+address+"/test", nil, d.admin, nil)
		wantResponse(t, response, http.StatusCreated, "")
		var answer struct {
			Delivery domain.WebhookDelivery `json:"delivery"`
		}
		decode(t, response, &answer)
		return answer.Delivery
	}
	sent := test(made.Webhook.ID)
	if sent.Status != "sent" || sent.Type != "webhook.test" || sent.Conversation != nil || len(sent.Log) != 1 || *sent.Log[0].Code != 200 || sent.Body == nil || *sent.Body != crm.sent()[0] || !crm.verifies(0, made.Secret) {
		t.Errorf("sent = %+v", sent)
	}
	var event domain.WebhookEvent
	if err := json.Unmarshal([]byte(*sent.Body), &event); err != nil || event.Type != "webhook.test" || event.ID != sent.EventID || event.Data.Conversation.Subject == "" {
		t.Errorf("sample = %s %v", *sent.Body, err)
	}
	crm.answer(http.StatusInternalServerError)
	failed := test(made.Webhook.ID)
	if failed.Status != "failed" || *failed.Log[0].Code != 500 || failed.NextAttemptAt != nil {
		t.Errorf("failed = %+v", failed)
	}
	// A failed test says nothing about the webhook, and a test is never tried again by itself.
	sendWebhooks(t, d.api, 2*time.Hour)
	var list struct {
		Items []domain.Webhook `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/webhooks", nil, d.admin, nil), &list)
	if len(crm.sent()) != 2 || list.Items[0].FailingSince != nil || !list.Items[0].Enabled {
		t.Errorf("%d requests, webhook = %+v", len(crm.sent()), list.Items[0])
	}
	nobody := makeWebhook(t, d.api, d.admin, "http://127.0.0.1:1/x")
	unreachable := test(nobody.Webhook.ID)
	if unreachable.Status != "failed" || unreachable.Log[0].Code != nil || unreachable.Log[0].Error == nil || *unreachable.Log[0].Error != "unreachable" {
		t.Errorf("unreachable = %+v", unreachable.Log)
	}
	// Ten a minute in a workspace.
	for range 7 {
		test(made.Webhook.ID)
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/webhooks/"+made.Webhook.ID+"/test", nil, d.admin, nil)
	wantResponse(t, response, http.StatusTooManyRequests, "rate_limited")
	if seconds, err := strconv.Atoi(response.Header().Get("Retry-After")); err != nil || seconds < 1 || seconds > 61 {
		t.Errorf("Retry-After = %q", response.Header().Get("Retry-After"))
	}
}

func TestResendKeepsTheEventId(t *testing.T) {
	d := newHookDesk(t, "Resend")
	crm := newHookReceiver(t)
	made := makeWebhook(t, d.api, d.admin, crm.URL)
	path := "/api/v1/webhooks/" + made.Webhook.ID
	contact := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@customer.example"})
	for _, subject := range []string{"one", "two"} {
		create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject})
	}
	wantResponse(t, request(t, d.api, http.MethodPost, path+"/test", nil, d.admin, nil), http.StatusCreated, "")
	// Turned off before the worker ran: what waited is kept, not sent.
	var off domain.Webhook
	decode(t, request(t, d.api, http.MethodPatch, path, map[string]any{"enabled": false, "updated_at": made.Webhook.UpdatedAt}, d.admin, nil), &off)
	waiting := deliveriesOf(t, d.api, d.admin, made.Webhook.ID, "?status=not_sent,failed")
	if len(waiting) != 2 || *waiting[0].Reason != "turned_off" || waiting[0].Body != nil || len(deliveriesOf(t, d.api, d.admin, made.Webhook.ID, "?status=sent")) != 1 {
		t.Fatalf("waiting = %+v", waiting)
	}
	resend := func(body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		return request(t, d.api, http.MethodPost, path+"/deliveries/resend", body, d.admin, nil)
	}
	wantResponse(t, resend(map[string]any{"all_failed": true}), http.StatusConflict, "webhook_off")
	wantResponse(t, request(t, d.api, http.MethodPatch, path, map[string]any{"enabled": true, "updated_at": off.UpdatedAt}, d.admin, nil), http.StatusOK, "")
	for _, wrong := range []map[string]any{{}, {"all_failed": false}, {"all_failed": true, "delivery_ids": []string{waiting[0].ID}}, {"delivery_ids": []string{"nope"}}} {
		wantResponse(t, resend(wrong), http.StatusBadRequest, "invalid_request")
	}
	queued := func(response *httptest.ResponseRecorder) int {
		t.Helper()
		wantResponse(t, response, http.StatusCreated, "")
		var answer struct {
			Queued int `json:"queued"`
		}
		decode(t, response, &answer)
		return answer.Queued
	}
	// All failed leaves tests out.
	if n := queued(resend(map[string]any{"all_failed": true})); n != 2 {
		t.Fatalf("queued = %d", n)
	}
	sendWebhooks(t, d.api, 0)
	sent := deliveriesOf(t, d.api, d.admin, made.Webhook.ID, "?status=sent")
	if len(crm.sent()) != 3 || len(sent) != 3 {
		t.Fatalf("%d requests, %d sent", len(crm.sent()), len(sent))
	}
	before := sent[slices.IndexFunc(sent, func(one domain.WebhookDelivery) bool { return one.Type == "conversation.created" })]
	if n := queued(resend(map[string]any{"delivery_ids": []string{before.ID}})); n != 1 {
		t.Fatalf("queued = %d", n)
	}
	sendWebhooks(t, d.api, 0)
	got := crm.sent()
	if len(got) != 4 || got[3] != *before.Body || !strings.Contains(got[3], before.EventID) || crm.got[3].Header.Get("webhook-id") != before.EventID {
		t.Errorf("sent again: %d requests, event %s", len(got), before.EventID)
	}
}

func TestNoMessageTextIsSentUnlessTurnedOn(t *testing.T) {
	d := newHookDesk(t, "Text Desk")
	secret := connectEmail(t, d.api, d.admin, "support@text-desk.example.com")
	plain, full := newHookReceiver(t), newHookReceiver(t)
	without := makeWebhook(t, d.api, d.admin, plain.URL)
	with := makeWebhook(t, d.api, d.admin, full.URL, map[string]any{"include_message": true})
	conversation := mailIn(t, d.api, secret, "t-1", []string{"From: kim@customer.example", "Subject: Order"}, "BAIT-FIRST please help")
	mailIn(t, d.api, secret, "t-2", []string{"From: kim@customer.example", "Subject: Re: Order", "In-Reply-To: <t-1@customer.example>"}, "BAIT-REPLY is here")
	messages := "/api/v1/conversations/" + conversation + "/messages"
	wantResponse(t, request(t, d.api, http.MethodPost, messages, map[string]any{"kind": "note", "body": "BAIT-NOTE"}, d.admin, nil), http.StatusCreated, "")
	request(t, d.api, http.MethodPost, messages, map[string]any{"kind": "outgoing", "body": "BAIT-ANSWER"}, d.admin, nil)
	okRequest(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, d.admin)
	sendWebhooks(t, d.api, 0)

	quiet := strings.Join(plain.sent(), "\n")
	stored := queryString(t, d.pool, `SELECT coalesce(string_agg(row_to_json(x)::text,''),'') FROM webhook_deliveries x WHERE webhook_id=$1`, without.Webhook.ID)
	if len(plain.sent()) != 3 || strings.Contains(quiet, "BAIT") || strings.Contains(stored, "BAIT") {
		t.Errorf("%d events without text: %s\n%s", len(plain.sent()), quiet, stored)
	}
	loud := strings.Join(full.sent(), "\n")
	stored = queryString(t, d.pool, `SELECT coalesce(string_agg(row_to_json(x)::text,''),'') FROM webhook_deliveries x WHERE webhook_id=$1`, with.Webhook.ID)
	for name, text := range map[string]string{"bodies": loud, "log": stored} {
		if strings.Count(text, "BAIT-REPLY") != 1 || strings.Contains(text, "BAIT-FIRST") || strings.Contains(text, "BAIT-NOTE") || strings.Contains(text, "BAIT-ANSWER") {
			t.Errorf("%s of the webhook that includes text: %s", name, text)
		}
	}
	for _, body := range full.sent() {
		var event domain.WebhookEvent
		if err := json.Unmarshal([]byte(body), &event); err != nil {
			t.Fatal(err)
		}
		if replied := event.Type == "conversation.customer_replied"; replied != (event.Data.Message != nil && event.Data.Message.Body != nil && *event.Data.Message.Truncated == false) {
			t.Errorf("%s message = %+v", event.Type, event.Data.Message)
		}
	}
}

func TestAChatSubjectIsTheOnlyCustomerTextSent(t *testing.T) {
	ahead := new(time.Duration)
	api, service, pool, _ := testAPIWithConfig(t, hookConfig(ahead))
	d := zaloDesk{api: api, pool: pool, oaA: strconv.FormatInt(500000+time.Now().UnixNano()%100000, 10)}
	d.adminA = createSession(t, api, service, "Chat Text", "admin@chat-text.example.com")
	d.channelA = d.connect(t, d.adminA, d.oaA, "oa-secret-a")
	crm := newHookReceiver(t)
	makeWebhook(t, api, d.adminA, crm.URL)
	journal := pipeline.New(api.(*httpapi.Server).Store(), nil)
	first := "My order has not arrived. " + strings.Repeat("It was due last week. ", 10) + "BAIT-LATER"
	for id, text := range []string{first, "BAIT-SECOND anything new?"} {
		if response := d.deliver(t, d.oaA, "c-"+strconv.Itoa(id), text, "oa-secret-a"); response.Code != http.StatusOK {
			t.Fatal(response.Body.String())
		}
		if _, err := journal.ProcessDue(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	sendWebhooks(t, api, 0)
	all := strings.Join(crm.sent(), "\n")
	if len(crm.sent()) != 2 || !strings.Contains(all, "My order has not arrived.") || strings.Contains(all, "BAIT") {
		t.Errorf("sent %d: %s", len(crm.sent()), all)
	}
}

func TestWebhooksNeverCrossWorkspaces(t *testing.T) {
	d := newHookDesk(t, "Alpha Hooks")
	beta := createSession(t, d.api, d.service, "Beta Hooks", "admin@beta-hooks.example.com")
	crm := newHookReceiver(t)
	made := makeWebhook(t, d.api, d.admin, crm.URL)
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/webhooks/"+made.Webhook.ID+"/test", nil, d.admin, nil), http.StatusCreated, "")
	log := deliveriesOf(t, d.api, d.admin, made.Webhook.ID, "")
	path := "/api/v1/webhooks/" + made.Webhook.ID
	for _, call := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, path, map[string]any{"name": "Mine", "updated_at": made.Webhook.UpdatedAt}},
		{http.MethodDelete, path, nil},
		{http.MethodPost, path + "/secret", nil},
		{http.MethodPost, path + "/test", nil},
		{http.MethodGet, path + "/deliveries", nil},
		{http.MethodPost, path + "/deliveries/resend", map[string]any{"delivery_ids": []string{log[0].ID}}},
		{http.MethodPost, path + "/deliveries/resend", map[string]any{"all_failed": true}},
	} {
		wantResponse(t, request(t, d.api, call.method, call.path, call.body, beta, nil), http.StatusNotFound, "not_found")
	}
	// Beta's own webhook cannot send Alpha's deliveries again, and Beta's events reach only Beta's.
	other := newHookReceiver(t)
	theirs := makeWebhook(t, d.api, beta, other.URL)
	response := request(t, d.api, http.MethodPost, "/api/v1/webhooks/"+theirs.Webhook.ID+"/deliveries/resend", map[string]any{"delivery_ids": []string{log[0].ID}}, beta, nil)
	wantResponse(t, response, http.StatusCreated, "")
	if !strings.Contains(response.Body.String(), `"queued":0`) {
		t.Errorf("Beta sent Alpha's delivery again: %s", response.Body.String())
	}
	contact := create(t, d.api, beta, "/api/v1/contacts", map[string]any{"name": "Bo", "email": "bo@beta.example"})
	create(t, d.api, beta, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Beta only"})
	sendWebhooks(t, d.api, 0)
	if len(crm.sent()) != 1 || len(other.sent()) != 1 || !strings.Contains(other.sent()[0], "Beta only") {
		t.Errorf("Alpha got %d, Beta got %v", len(crm.sent()), other.sent())
	}
	listed := request(t, d.api, http.MethodGet, "/api/v1/webhooks", nil, beta, nil)
	if strings.Contains(listed.Body.String(), made.Webhook.ID) {
		t.Errorf("Beta lists Alpha's webhook: %s", listed.Body.String())
	}
}

func TestWebhooksNeedTheirPermission(t *testing.T) {
	d := newHookDesk(t, "Permission Hooks")
	made := makeWebhook(t, d.api, d.admin, "https://hooks.example.com/x")
	agent := joinAsAgent(t, d.api, d.admin, "ben@permission-hooks.example.com")
	sending := issueToken(t, d.api, d.admin, "send token", "send").Token
	path := "/api/v1/webhooks/" + made.Webhook.ID
	for _, call := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/webhooks"}, {http.MethodPost, "/api/v1/webhooks"}, {http.MethodPatch, path}, {http.MethodDelete, path},
		{http.MethodPost, path + "/secret"}, {http.MethodPost, path + "/test"}, {http.MethodGet, path + "/deliveries"}, {http.MethodPost, path + "/deliveries/resend"},
	} {
		for who, token := range map[string]string{"an agent": agent, "a send token": sending} {
			response := request(t, d.api, call.method, call.path, map[string]any{}, token, nil)
			if missing, names, _ := permissionMissing(t, response); !missing || !slices.Equal(names, []string{"workspace:update"}) {
				t.Errorf("%s %s %s: %d %s", who, call.method, call.path, response.Code, response.Body.String())
			}
		}
	}
	admin := issueToken(t, d.api, d.admin, "admin token", "admin").Token
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/webhooks", nil, admin, nil), http.StatusOK, "")

	// A person who may change settings but not read conversations sees the list and keeps the switches
	// that carry no customer's words; what would show or point those words somewhere is refused.
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Settings only", "permissions": []string{"workspace:update"}}, d.admin, nil),
		http.StatusCreated, "")
	var invited struct {
		URL string `json:"url"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "set@permission-hooks.example.com", "roles": []string{"Settings only"}}, d.admin,
		http.StatusCreated, &invited)
	var session struct {
		Token string `json:"token"`
	}
	decode(t, request(t, d.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, invited.URL)}, "", nil), &session)
	for _, call := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/webhooks"}, {http.MethodPatch, path}, {http.MethodGet, path + "/deliveries"}, {http.MethodPost, path + "/deliveries/resend"},
	} {
		response := request(t, d.api, call.method, call.path, map[string]any{}, session.Token, nil)
		if missing, names, _ := permissionMissing(t, response); !missing || !slices.Equal(names, []string{"conversations:read", "messages:read"}) {
			t.Errorf("settings only, %s %s: %d %s", call.method, call.path, response.Code, response.Body.String())
		}
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/webhooks", nil, session.Token, nil), http.StatusOK, "")
	wantResponse(t, withKey(t, d.api, path+"/secret", map[string]any{}, session.Token, "settings-only-rotate"), http.StatusCreated, "")
	wantResponse(t, request(t, d.api, http.MethodDelete, path, nil, session.Token, nil), http.StatusNoContent, "")
}

func TestASandboxHasNoWebhooks(t *testing.T) {
	desk := newSandboxDesk(t, hookConfig(new(time.Duration)))
	desk.create(t)
	inside := desk.enter(t, desk.admin)
	body := map[string]any{"name": "CRM", "url": "https://hooks.example.com/x", "events": allWebhookEvents}
	response := request(t, desk.api, http.MethodPost, "/api/v1/webhooks", body, inside, nil)
	wantResponse(t, response, http.StatusConflict, "sandbox_refused")
	id := "00000000-0000-0000-0000-000000000001"
	for _, call := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/webhooks/" + id}, {http.MethodPost, "/api/v1/webhooks/" + id + "/secret"},
		{http.MethodPost, "/api/v1/webhooks/" + id + "/test"}, {http.MethodPost, "/api/v1/webhooks/" + id + "/deliveries/resend"},
	} {
		wantResponse(t, request(t, desk.api, call.method, call.path, map[string]any{}, inside, nil), http.StatusConflict, "sandbox_refused")
	}
	// The database refuses one too, whatever path writes it.
	_, err := desk.pool.Exec(context.Background(), `INSERT INTO webhooks(workspace_id,name,url,events,sealed_secret,sealed_key_id)
		SELECT id,'x','https://hooks.example.com/x',ARRAY['conversation.created'],'\x00','k1' FROM workspaces WHERE sandbox_of IS NOT NULL`)
	if err == nil || !strings.Contains(err.Error(), "a sandbox workspace has none") {
		t.Errorf("a webhook of a sandbox was stored: %v", err)
	}
}

func TestNoWebhookSecretOrAddressIsLogged(t *testing.T) {
	logs := captureLogs(t)
	d := newHookDesk(t, "Quiet Logs")
	crm := newHookReceiver(t)
	secure := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(secure.Close)
	var secrets []string
	var ids []string
	for _, address := range []string{crm.URL + "/in-the-address", "http://127.0.0.1:1/in-the-address", secure.URL + "/in-the-address"} {
		made := makeWebhook(t, d.api, d.admin, address)
		secrets, ids = append(secrets, strings.TrimPrefix(made.Secret, "whsec_")), append(ids, made.Webhook.ID)
		wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/webhooks/"+made.Webhook.ID+"/test", nil, d.admin, nil), http.StatusCreated, "")
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/webhooks/"+ids[0]+"/secret", nil, d.admin, nil)
	var rotated struct {
		Secret string `json:"secret"`
	}
	decode(t, response, &rotated)
	secrets = append(secrets, strings.TrimPrefix(rotated.Secret, "whsec_"))
	contact := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@customer.example"})
	create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "one"})
	crm.answer(http.StatusInternalServerError)
	sendWebhooks(t, d.api, 0)
	// A secret that no longer opens is reported, without it.
	if _, err := d.pool.Exec(context.Background(), `UPDATE webhooks SET sealed_secret='\x0102' WHERE id=$1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	sendWebhooks(t, d.api, 2*time.Minute)
	if !strings.Contains(logs.String(), "webhook delivery not read") {
		t.Errorf("the failure to open a secret is not logged: %s", logs.String())
	}
	for _, private := range append(secrets, "in-the-address", strings.TrimPrefix(crm.URL, "http://"), strings.TrimPrefix(secure.URL, "https://"), "127.0.0.1:1/") {
		if strings.Contains(logs.String(), private) {
			t.Errorf("the log holds %q", private)
		}
	}
}

// The export holds a workspace's webhooks, as the list shows them, never their secrets or delivery log.
func TestTheExportHoldsWebhooksWithoutSecrets(t *testing.T) {
	d := newHookDesk(t, "Export Hooks")
	beta := createSession(t, d.api, d.service, "Other Export", "admin@other-export.example.com")
	made := makeWebhook(t, d.api, d.admin, "https://hooks.example.com/kept", map[string]any{"include_message": true})
	makeWebhook(t, d.api, beta, "https://hooks.example.com/theirs")
	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.admin, nil)
	wantResponse(t, response, http.StatusOK, "")
	entries := unzip(t, response.Body.Bytes())
	lines := ndjsonLines(t, entries["webhooks.ndjson"])
	if len(lines) != 1 {
		t.Fatalf("webhooks.ndjson = %v", lines)
	}
	got := asText(t, lines[0])
	for _, word := range []string{made.Webhook.ID, "https://hooks.example.com/kept", `"include_message":true`, `"enabled":true`, `"conversation.created"`, `"created_by_agent_id"`, `"created_at"`} {
		if !strings.Contains(got, word) {
			t.Errorf("record = %s, want %s", got, word)
		}
	}
	all := ""
	for _, content := range entries {
		all += string(content)
	}
	for _, private := range []string{strings.TrimPrefix(made.Secret, "whsec_"), "sealed", "hooks.example.com/theirs"} {
		if strings.Contains(all, private) {
			t.Errorf("the export holds %q", private)
		}
	}
	if !strings.Contains(string(entries["manifest.json"]), `"webhooks": 1`) && !strings.Contains(string(entries["manifest.json"]), `"webhooks":1`) {
		t.Errorf("manifest = %s", entries["manifest.json"])
	}
}

func asText(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// The event names the conversation's group (#442) as it is when first sent: null without one, and still
// by name once the group is archived.
func TestTheEventNamesTheConversationsGroup(t *testing.T) {
	d := newHookDesk(t, "Group Hooks")
	secret := connectEmail(t, d.api, d.admin, "support@group-hooks.example.com")
	crm := newHookReceiver(t)
	makeWebhook(t, d.api, d.admin, crm.URL)
	var group struct {
		ID        string `json:"id"`
		UpdatedAt string `json:"updated_at"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/groups", map[string]any{"name": "Billing"}, d.admin, http.StatusCreated, &group)
	billing := group.ID
	lastGroup := func(step string) string {
		t.Helper()
		sendWebhooks(t, d.api, 0)
		got := crm.sent()
		var event struct {
			Data struct {
				Conversation map[string]json.RawMessage `json:"conversation"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(got[len(got)-1]), &event); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		group, ok := event.Data.Conversation["group"]
		if !ok {
			t.Fatalf("%s: no group key in %s", step, got[len(got)-1])
		}
		return string(group)
	}
	named := `{"id":"` + billing + `","name":"Billing"}`
	id := mailIn(t, d.api, secret, "g-1", []string{"From: kim@customer.example", "Subject: Order"}, "Hi.")
	if got := lastGroup("without a group"); got != "null" {
		t.Errorf("without a group: %s, want null", got)
	}
	path := "/api/v1/conversations/" + id
	okRequest(t, d.api, http.MethodPatch, path, map[string]any{"group_id": billing}, d.admin)
	okRequest(t, d.api, http.MethodPatch, path, map[string]any{"status": "pending", "notify": false}, d.admin)
	if got := lastGroup("in a group"); got != named {
		t.Errorf("in a group: %s, want %s", got, named)
	}
	okRequest(t, d.api, http.MethodPatch, "/api/v1/groups/"+billing, map[string]any{"archived": true, "updated_at": group.UpdatedAt}, d.admin)
	okRequest(t, d.api, http.MethodPatch, path, map[string]any{"status": "resolved", "notify": false}, d.admin)
	if got := lastGroup("in an archived group"); got != named {
		t.Errorf("in an archived group: %s, want %s", got, named)
	}
}
