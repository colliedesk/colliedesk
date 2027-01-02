package webhooks_test

import (
	"context"
	"encoding/base64"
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
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/standardwebhooks"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/colliedesk/colliedesk/server/internal/webhooks"
	"github.com/jackc/pgx/v5"
)

const origin = "https://app.colliedesk.example"

type request struct {
	Header http.Header
	Body   string
}

// receiver is the other system: a real HTTP server on this machine that keeps what it got.
type receiver struct {
	*httptest.Server
	mu       sync.Mutex
	got      []request
	answer   func(int) (int, http.Header)
	hold     chan struct{}
	released sync.Once
}

func newReceiver(t *testing.T, answer func(n int) (int, http.Header)) *receiver {
	t.Helper()
	r := &receiver{answer: answer}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got = append(r.got, request{Header: req.Header.Clone(), Body: string(body)})
		n := len(r.got)
		r.mu.Unlock()
		if r.hold != nil {
			<-r.hold
		}
		status, header := http.StatusOK, http.Header(nil)
		if r.answer != nil {
			status, header = r.answer(n)
		}
		for name, values := range header {
			w.Header()[name] = values
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte("the receiver's own page"))
	}))
	t.Cleanup(func() {
		r.release()
		r.Close()
	})
	return r
}

func always(status int) func(int) (int, http.Header) {
	return func(int) (int, http.Header) { return status, nil }
}

func (r *receiver) release() {
	if r.hold != nil {
		r.released.Do(func() { close(r.hold) })
	}
}

func (r *receiver) requests() []request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

type sentMail struct{ To, Raw string }

type recordingMailer struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *recordingMailer) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, address := range to {
		m.sent = append(m.sent, sentMail{To: address, Raw: string(message)})
	}
	return nil
}

type env struct {
	db     *database.DB
	store  *store.Store
	mailer *recordingMailer
	ws     string
	allow  map[string]bool

	mu  sync.Mutex
	now time.Time
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) at(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = now
}

func newEnv(t *testing.T) *env {
	t.Helper()
	keys, err := tokenseal.ParseKeys("k1:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{db: database.New(databasetest.Pool(t)), mailer: &recordingMailer{}, allow: map[string]bool{}}
	e.store = store.NewWithDB(e.db).WithSealKeys(keys).WithClock(e.clock)
	// The triggers stamp rows with the database's clock, so the fake one starts just after it.
	e.at(time.Now().UTC().Add(2 * time.Second).Truncate(time.Second))
	created, _, err := auth.NewWithDB(e.db, origin).CreateWorkspace(context.Background(), "Acme", "admin@acme.example")
	if err != nil {
		t.Fatal(err)
	}
	e.ws = created.ID
	return e
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := e.db.Privileged(context.Background(), database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) text(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var value string
	if err := e.db.Privileged(context.Background(), database.PrivilegeMigrate, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&value)
	}); err != nil {
		t.Fatal(err)
	}
	return value
}

// hook adds a webhook for every event at address, which the worker may dial although it is local.
func (e *env) hook(t *testing.T, address string, events ...string) (domain.Webhook, string) {
	t.Helper()
	if len(events) == 0 {
		events = domain.WebhookEvents
	}
	e.allow[strings.TrimPrefix(address, "http://")] = true
	hook, secret, err := e.store.CreateWebhook(context.Background(), e.ws, "", store.NewWebhook{Name: "CRM", URL: address, Events: events})
	if err != nil {
		t.Fatal(err)
	}
	return hook, secret
}

// open creates conversations, each of which queues conversation.created, and returns the last one's id.
func (e *env) open(t *testing.T, subjects ...string) string {
	t.Helper()
	var id string
	for _, subject := range subjects {
		id = e.text(t, `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Cleo',gen_random_uuid()||'@customer.example') RETURNING id)
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,k.id,$2 FROM k RETURNING id::text`, e.ws, subject)
	}
	return id
}

func (e *env) worker() webhooks.Worker {
	return webhooks.Worker{Store: e.store, Sender: webhooks.NewSender(false, e.allow, nil), Origin: origin, Mailer: e.mailer,
		From: "noreply@mail.colliedesk.example", Now: e.clock}
}

// run is one pass of a worker at now.
func (e *env) run(t *testing.T, now time.Time) {
	t.Helper()
	e.at(now)
	if err := e.worker().RunOnce(context.Background()); err != nil {
		t.Fatalf("pass at %s: %v", now.Format(time.RFC3339), err)
	}
}

// log is the webhook's deliveries, oldest first.
func (e *env) log(t *testing.T, hook domain.Webhook) []domain.WebhookDelivery {
	t.Helper()
	items, _, err := e.store.WebhookDeliveries(context.Background(), e.ws, hook.ID, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(items)
	return items
}

func (e *env) reload(t *testing.T, hook domain.Webhook) domain.Webhook {
	t.Helper()
	got, err := e.store.Webhook(context.Background(), e.ws, hook.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func states(items []domain.WebhookDelivery) string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Status
		if item.Reason != nil {
			out[i] += ":" + *item.Reason
		}
	}
	return strings.Join(out, " ")
}

func TestADeliveryIsSignedAsStandardWebhooks(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	hook, secret := e.hook(t, crm.URL)
	conversation := e.open(t, "Refund please")
	start := e.clock()
	e.run(t, start)

	got := crm.requests()
	if len(got) != 1 {
		t.Fatalf("requests = %d", len(got))
	}
	header, body := got[0].Header, got[0].Body
	id, timestamp, signature := header.Get("webhook-id"), header.Get("webhook-timestamp"), header.Get("webhook-signature")
	if header.Get("Content-Type") != "application/json" || header.Get("User-Agent") != "Colliedesk-Webhooks" || timestamp != strconv.FormatInt(start.Unix(), 10) {
		t.Errorf("headers = %v", header)
	}
	if err := standardwebhooks.Verify(secret, id, timestamp, signature, []byte(body), start); err != nil {
		t.Fatalf("signature: %v", err)
	}
	if standardwebhooks.Verify(secret, id, timestamp, signature, []byte(body+" "), start) == nil {
		t.Error("a changed body verified")
	}
	if standardwebhooks.Verify(secret, id, timestamp, signature, []byte(body), start.Add(6*time.Minute)) == nil {
		t.Error("a replay six minutes later verified")
	}
	var event domain.WebhookEvent
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		t.Fatal(err)
	}
	conversationRead := event.Data.Conversation
	if event.ID != id || event.Type != "conversation.created" || event.Version != 1 || event.Workspace.ID != e.ws || event.Workspace.Name != "Acme" ||
		conversationRead.ID != conversation || conversationRead.Subject != "Refund please" || conversationRead.Contact.Name != "Cleo" ||
		conversationRead.URL != origin+"/conversations/"+conversation || !strings.HasPrefix(conversationRead.Ref, "#") || event.Data.Changes != nil {
		t.Errorf("event = %s", body)
	}
	log := e.log(t, hook)
	if states(log) != "sent" || log[0].EventID != id || log[0].Body == nil || *log[0].Body != body || log[0].Conversation == nil || log[0].Conversation.ID != conversation ||
		len(log[0].Log) != 1 || log[0].Log[0].Code == nil || *log[0].Log[0].Code != 200 || log[0].Log[0].Error != nil || log[0].NextAttemptAt != nil {
		t.Errorf("log = %+v", log)
	}
	if after := e.reload(t, hook); after.LastSuccessAt == nil || after.FailingSince != nil || after.Waiting != 0 {
		t.Errorf("webhook = %+v", after)
	}
}

func TestRetriesBackOffAndSendTheSameBody(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, always(http.StatusInternalServerError))
	hook, secret := e.hook(t, crm.URL)
	e.open(t, "Refund please")
	now := e.clock()
	e.run(t, now)
	for n, wait := range []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour, 10 * time.Hour, 10 * time.Hour} {
		e.run(t, now.Add(wait-time.Second))
		if len(crm.requests()) != n+1 {
			t.Fatalf("try %d went out before its wait of %s", n+2, wait)
		}
		now = now.Add(wait)
		e.run(t, now)
		if len(crm.requests()) != n+2 {
			t.Fatalf("try %d did not go out after %s", n+2, wait)
		}
	}
	e.run(t, now.Add(24*time.Hour))
	got := crm.requests()
	if len(got) != 8 {
		t.Fatalf("tries = %d, want 8", len(got))
	}
	for i, one := range got[1:] {
		if one.Body != got[0].Body || one.Header.Get("webhook-id") != got[0].Header.Get("webhook-id") || one.Header.Get("webhook-timestamp") == got[0].Header.Get("webhook-timestamp") {
			t.Errorf("try %d: another body or id, or the first timestamp again", i+2)
		}
		sent, _ := strconv.ParseInt(one.Header.Get("webhook-timestamp"), 10, 64)
		if err := standardwebhooks.Verify(secret, one.Header.Get("webhook-id"), one.Header.Get("webhook-timestamp"), one.Header.Get("webhook-signature"), []byte(one.Body), time.Unix(sent, 0)); err != nil {
			t.Errorf("try %d signature: %v", i+2, err)
		}
	}
	log := e.log(t, hook)
	if states(log) != "failed:exhausted" || log[0].Attempts != 8 || len(log[0].Log) != 8 || *log[0].Log[7].Code != 500 {
		t.Errorf("log = %+v", log)
	}
}

func TestRetryAfterIsKept(t *testing.T) {
	for name, test := range map[string]struct {
		status, seconds int
		wait            time.Duration
	}{
		"429 with 30 minutes":  {http.StatusTooManyRequests, 1800, 30 * time.Minute},
		"503 capped at 1 hour": {http.StatusServiceUnavailable, 7200, time.Hour},
		"500 does not count":   {http.StatusInternalServerError, 1800, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			crm := newReceiver(t, func(n int) (int, http.Header) {
				if n == 1 {
					return test.status, http.Header{"Retry-After": {strconv.Itoa(test.seconds)}}
				}
				return http.StatusOK, nil
			})
			e.hook(t, crm.URL)
			e.open(t, "Refund please")
			start := e.clock()
			e.run(t, start)
			e.run(t, start.Add(test.wait-time.Second))
			if len(crm.requests()) != 1 {
				t.Fatal("sent again too soon")
			}
			e.run(t, start.Add(test.wait))
			if len(crm.requests()) != 2 {
				t.Fatalf("not sent again after %s", test.wait)
			}
		})
	}
}

func TestANameThatResolvesToAPrivateAddressIsBlocked(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	// A name, not an address: only the check at connect time, after DNS, can see where it leads.
	named := strings.Replace(crm.URL, "127.0.0.1", "localhost", 1)
	hook, _, err := e.store.CreateWebhook(context.Background(), e.ws, "", store.NewWebhook{Name: "CRM", URL: named, Events: domain.WebhookEvents})
	if err != nil {
		t.Fatal(err)
	}
	e.open(t, "Refund please")
	e.run(t, e.clock())
	log := e.log(t, hook)
	if len(crm.requests()) != 0 || states(log) != "queued" || len(log[0].Log) != 1 || log[0].Log[0].Error == nil || *log[0].Log[0].Error != "blocked_address" || log[0].Log[0].Code != nil {
		t.Errorf("requests = %d, log = %+v", len(crm.requests()), log)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	e := newEnv(t)
	inside := newReceiver(t, nil)
	crm := newReceiver(t, func(int) (int, http.Header) { return http.StatusFound, http.Header{"Location": {inside.URL}} })
	e.allow[strings.TrimPrefix(inside.URL, "http://")] = true
	hook, _ := e.hook(t, crm.URL)
	e.open(t, "Refund please")
	e.run(t, e.clock())
	log := e.log(t, hook)
	if len(inside.requests()) != 0 || states(log) != "queued" || *log[0].Log[0].Code != 302 || log[0].Log[0].Error == nil || *log[0].Log[0].Error != "redirect" {
		t.Errorf("followed %d, log = %+v", len(inside.requests()), log)
	}
}

func TestAHangingServerDoesNotHoldUpOthers(t *testing.T) {
	e := newEnv(t)
	hanging := newReceiver(t, nil)
	hanging.hold = make(chan struct{})
	crm := newReceiver(t, nil)
	e.hook(t, hanging.URL)
	e.hook(t, crm.URL)
	e.open(t, "one", "two", "three")
	finished := make(chan error)
	go func() { finished <- e.worker().RunOnce(context.Background()) }()
	deadline := time.After(5 * time.Second)
	// The hanging server's first request may be the last of the four to arrive.
	for len(crm.requests()) < 3 || len(hanging.requests()) == 0 {
		select {
		case <-deadline:
			t.Fatalf("while one server hung, the other webhook got %d of 3 and the hanging one %d", len(crm.requests()), len(hanging.requests()))
		case <-time.After(20 * time.Millisecond):
		}
	}
	if len(hanging.requests()) != 1 {
		t.Errorf("the hanging server has %d requests at once, want 1", len(hanging.requests()))
	}
	hanging.release()
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if len(hanging.requests()) != 3 {
		t.Errorf("the released server got %d of 3", len(hanging.requests()))
	}
}

func TestAWebhookFailingForDaysTurnsOffAndTellsAdminsOnce(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, always(http.StatusInternalServerError))
	hook, _ := e.hook(t, crm.URL)
	e.exec(t, `INSERT INTO agents(workspace_id,email,role) VALUES($1,'agent@acme.example','agent')`, e.ws)
	start := e.clock()
	for range 12 {
		e.open(t, "Refund please")
	}
	e.at(start.Add(time.Second))
	e.run(t, e.clock())
	if after := e.reload(t, hook); !after.Enabled || after.FailingSince == nil || len(crm.requests()) != 12 || len(e.mailer.sent) != 0 {
		t.Fatalf("after 12 failures within a minute: %+v, %d requests, %d emails", after, len(crm.requests()), len(e.mailer.sent))
	}
	later := start.Add(72*time.Hour + time.Minute)
	e.run(t, later)
	after := e.reload(t, hook)
	if after.Enabled || after.OffReason == nil || *after.OffReason != "failing" || after.OffAt == nil || after.Waiting != 0 || len(crm.requests()) != 13 {
		t.Fatalf("after three days: %+v, %d requests", after, len(crm.requests()))
	}
	for _, delivery := range e.log(t, hook) {
		if delivery.Status != "not_sent" || *delivery.Reason != "turned_off" {
			t.Fatalf("delivery = %s", states(e.log(t, hook)))
		}
	}
	e.run(t, later.Add(time.Hour))
	if len(e.mailer.sent) != 1 || e.mailer.sent[0].To != "admin@acme.example" {
		t.Fatalf("emails = %+v", e.mailer.sent)
	}
	raw := e.mailer.sent[0].Raw
	if !strings.Contains(raw, "CRM") || !strings.Contains(raw, origin+"/settings/webhooks") || strings.Contains(raw, crm.URL) {
		t.Errorf("email = %s", raw)
	}
}

func TestGoneTurnsItOffAtOnce(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, always(http.StatusGone))
	hook, _ := e.hook(t, crm.URL)
	e.open(t, "one", "two")
	e.run(t, e.clock())
	after := e.reload(t, hook)
	if after.Enabled || *after.OffReason != "gone" || len(crm.requests()) != 1 || states(e.log(t, hook)) != "failed:gone not_sent:turned_off" || len(e.mailer.sent) != 0 {
		t.Errorf("webhook = %+v, %d requests, log = %s, %d emails", after, len(crm.requests()), states(e.log(t, hook)), len(e.mailer.sent))
	}
	e.open(t, "three")
	if n := len(e.log(t, hook)); n != 2 {
		t.Errorf("a webhook that is off queued more: %d", n)
	}
}

func TestTwoWorkersSendOnce(t *testing.T) {
	e := newEnv(t)
	first, second := newReceiver(t, nil), newReceiver(t, nil)
	e.hook(t, first.URL)
	e.hook(t, second.URL)
	for range 15 {
		e.open(t, "Refund please")
	}
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			if err := e.worker().RunOnce(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	for name, one := range map[string]*receiver{"first": first, "second": second} {
		seen := map[string]bool{}
		for _, got := range one.requests() {
			seen[got.Header.Get("webhook-id")] = true
		}
		if len(one.requests()) != 15 || len(seen) != 15 {
			t.Errorf("%s: %d requests of %d events", name, len(one.requests()), len(seen))
		}
	}
}

func TestABacklogIsDrainedInOnePass(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	e.hook(t, crm.URL)
	for range 25 {
		e.open(t, "Refund please")
	}
	e.run(t, e.clock())
	if len(crm.requests()) != 25 {
		t.Errorf("one pass sent %d of 25", len(crm.requests()))
	}
}

func TestACrashBeforeSendingKeepsTheSameBody(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	e.hook(t, crm.URL)
	conversation := e.open(t, "Before")
	ctx := context.Background()
	claims, err := e.store.ClaimDueWebhooks(ctx, e.clock(), 8, time.Minute)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims = %v %v", claims, err)
	}
	loaded, err := e.store.LoadWebhookSend(ctx, claims[0], func(string) string { return origin })
	if err != nil || loaded == nil {
		t.Fatal(loaded, err)
	}
	// The process dies here. The conversation moves on before another picks the delivery up.
	e.exec(t, `UPDATE conversations SET subject='After' WHERE id=$1`, conversation)
	e.run(t, e.clock().Add(30*time.Second))
	if len(crm.requests()) != 0 {
		t.Fatal("sent while the lease held")
	}
	e.run(t, e.clock().Add(31*time.Second))
	got := crm.requests()
	if len(got) != 1 || got[0].Body != string(loaded.Body) || !strings.Contains(got[0].Body, "Before") {
		t.Errorf("requests = %+v, want the body fixed before the crash", got)
	}
}

func TestAnEventNeverTriedForDaysIsNotSent(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	hook, _ := e.hook(t, crm.URL)
	e.open(t, "Refund please")
	e.run(t, e.clock().Add(72*time.Hour+time.Minute))
	if len(crm.requests()) != 0 || states(e.log(t, hook)) != "not_sent:expired" {
		t.Errorf("%d requests, log = %s", len(crm.requests()), states(e.log(t, hook)))
	}
	if n, err := e.store.ResendWebhookDeliveries(context.Background(), e.ws, hook.ID, nil, true); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	e.run(t, e.clock().Add(time.Second))
	if len(crm.requests()) != 1 || states(e.log(t, hook)) != "sent" {
		t.Errorf("sent again: %d requests, log = %s", len(crm.requests()), states(e.log(t, hook)))
	}
}

func TestAnEventOfARolledBackChangeIsNeverSent(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	hook, _ := e.hook(t, crm.URL, domain.WebhookStatusChanged)
	conversation := e.open(t, "Refund please")
	ctx := context.Background()
	_ = e.db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE conversations SET status='resolved' WHERE id=$1`, conversation); err != nil {
			t.Fatal(err)
		}
		return context.Canceled
	})
	e.run(t, e.clock())
	if len(crm.requests()) != 0 || len(e.log(t, hook)) != 0 {
		t.Errorf("%d requests, log = %s", len(crm.requests()), states(e.log(t, hook)))
	}
}

func TestOldDeliveriesAreForgotten(t *testing.T) {
	e := newEnv(t)
	hook, _ := e.hook(t, "https://hooks.example.com/x")
	old := e.open(t, "old")
	kept := e.open(t, "kept")
	e.exec(t, `UPDATE webhook_deliveries SET created_at=$2 WHERE conversation_id=$1`, old, e.clock().Add(-31*24*time.Hour))
	e.exec(t, `UPDATE webhook_deliveries SET created_at=$2 WHERE conversation_id=$1`, kept, e.clock().Add(-29*24*time.Hour))
	pruned, err := e.store.PruneWebhookDeliveries(context.Background())
	log := e.log(t, hook)
	if err != nil || pruned != 1 || len(log) != 1 || log[0].Conversation.ID != kept {
		t.Errorf("pruned %d %v, log = %+v", pruned, err, log)
	}
}

func TestALockedWorkspaceSendsNothing(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	hook, _ := e.hook(t, crm.URL)
	e.open(t, "Refund please")
	e.exec(t, `UPDATE workspaces SET trial_ends_at=$2 WHERE id=$1`, e.ws, e.clock().Add(-time.Hour))
	e.store = e.store.WithPlanLimits(true)
	e.run(t, e.clock())
	if len(crm.requests()) != 0 || states(e.log(t, hook)) != "not_sent:workspace_locked" {
		t.Errorf("%d requests, log = %s", len(crm.requests()), states(e.log(t, hook)))
	}
}

// "Send again" on a delivery that waits for its next try makes that try now. One a worker holds is
// already on its way, and "send all failed" leaves the retries to their schedule.
func TestSendAgainTriesAWaitingRetryNow(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, func(n int) (int, http.Header) {
		if n == 1 {
			return 500, nil
		}
		return 200, nil
	})
	hook, _ := e.hook(t, crm.URL)
	e.open(t, "x")
	now := e.clock().Add(time.Second)
	e.run(t, now)
	waiting := e.log(t, hook)[0]
	resend := func(all bool, ids ...string) int {
		t.Helper()
		n, err := e.store.ResendWebhookDeliveries(context.Background(), e.ws, hook.ID, ids, all)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := resend(true); n != 0 {
		t.Fatalf("send all failed queued %d of a delivery that waits for its retry, want 0", n)
	}
	if n := resend(false, waiting.ID); n != 1 {
		t.Fatalf("send again queued %d of a delivery that waits for its retry, want 1", n)
	}
	e.run(t, now)
	if d := e.log(t, hook)[0]; d.Status != domain.WebhookSent || len(crm.requests()) != 2 {
		t.Fatalf("after send again: %s with %d requests, want sent at once with 2", d.Status, len(crm.requests()))
	}
	e.open(t, "y")
	held, err := e.store.ClaimDueWebhooks(context.Background(), now.Add(time.Second), 1, time.Minute)
	if err != nil || len(held) != 1 {
		t.Fatalf("claim = %v (%v), want the new event", held, err)
	}
	if n := resend(false, held[0].DeliveryID); n != 0 {
		t.Fatalf("send again queued %d of a delivery being sent, want 0", n)
	}
}
