package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/emailoutbox"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/kbreviewmail"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/colliedesk/colliedesk/server/internal/mentionmail"
	"github.com/colliedesk/colliedesk/server/internal/requestmail"
	"github.com/colliedesk/colliedesk/server/internal/sla"
)

// outside counts what leaves the server: the mail relay under the mail gate, the relay under the outbox
// worker, the payment provider and the email domain provider.
type outside struct {
	mu     sync.Mutex
	gated  int
	outbox relayStandIn
	polar  *fakePolarAPI
	resend *fakeResend
}

func (o *outside) Send(context.Context, string, []string, []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.gated++
	return nil
}

func (o *outside) counts() map[string]int {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.polar.mu.Lock()
	defer o.polar.mu.Unlock()
	o.resend.mu.Lock()
	defer o.resend.mu.Unlock()
	return map[string]int{"server mail": o.gated, "replies": len(o.outbox.messages), "payment provider": len(o.polar.calls), "domain provider": len(o.resend.calls)}
}

// The same day's work, done in the sandbox and then in the workspace: nothing of the first leaves the
// server, and the second shows the counters do count. It fails without any one of the three guards: the
// outbox trigger with the claim's exclusion, the mail gate, or the refused routes.
func TestASandboxSendsNothing(t *testing.T) {
	world := &outside{polar: newFakePolarAPI(t)}
	resendFake, resendServer := newFakeResend(t)
	world.resend = resendFake
	gate := &mailgate.Gate{SMTP: world}
	var mu sync.Mutex
	now := time.Now().UTC().Truncate(time.Second)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	wait := func(by time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(by)
	}
	api, service, pool, dns := testAPIWithConfig(t, func(config *httpapi.Config) {
		platformConfig(config)
		resendDomainConfig(resendFake, resendServer)(config)
		config.Now = clock
		config.Billing = world.polar.config()
		config.AlertMailer = gate
	})
	d := sandboxDesk{api: api, service: service, pool: pool, admin: createSession(t, api, service, "Acme Desk", "admin@acme.example.com")}
	gate.DB = database.New(d.pool)
	connectEmail(t, d.api, d.admin, "support@acme.example.com")
	// A paying team: the trial's limits on who may be written to are not what this test is about.
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO workspace_comp_plans(workspace_id,plan,granted_by,granted_at) VALUES($1,'team','test',now())`,
		workspaceID(t, d.api, d.admin)); err != nil {
		t.Fatal(err)
	}
	store := d.api.(*httpapi.Server).Store()

	// Everything the server's workers send, run once.
	drain := func() {
		t.Helper()
		ctx := context.Background()
		wait(2 * time.Hour)
		if _, err := store.SendDueSatisfactionSurveys(ctx, clock(), 100); err != nil {
			t.Fatal(err)
		}
		from := "noreply@mail.colliedesk.test"
		if _, err := (sla.Alerts{Store: store, Mailer: gate, From: from, Origin: testOrigin, Now: clock}).RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := (mentionmail.Sender{Store: store, Mailer: gate, From: from, Origin: testOrigin}).RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := (kbreviewmail.Sender{Store: store, Mailer: gate, From: from, Origin: testOrigin}).RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := (requestmail.Sender{Store: store, Mailer: gate, From: from}).RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		worker := emailoutbox.New(store, &world.outbox, emailoutbox.Options{FromPolicy: email.FromPolicyAny, MailFromDomain: "mail.colliedesk.test",
			ReceivesPlatformReplies: true, AppOrigin: testOrigin, Now: clock})
		if _, err := worker.ProcessDue(ctx); err != nil {
			t.Fatal(err)
		}
	}

	work := func(session string) {
		t.Helper()
		ask := func(method, path string, body any) *httptest.ResponseRecorder {
			response := request(t, d.api, method, path, body, session, nil)
			if response.Code >= http.StatusMultipleChoices {
				t.Logf("%s %s = %d %s", method, path, response.Code, response.Body.String())
			}
			return response
		}
		must := func(method, path string, body any, want int) *httptest.ResponseRecorder {
			t.Helper()
			response := ask(method, path, body)
			if response.Code != want {
				t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body.String())
			}
			return response
		}
		agents := must(http.MethodGet, "/api/v1/agents", nil, http.StatusOK)
		var list struct {
			Items []struct {
				ID    string `json:"id"`
				Email string `json:"email"`
			} `json:"items"`
		}
		decode(t, agents, &list)
		var other string
		for _, agent := range list.Items {
			if agent.Email == "second@acme.example.com" {
				other = agent.ID
			}
		}
		if other == "" {
			t.Fatal("no colleague")
		}
		minutes := map[string]any{"first_response_minutes": 1, "resolution_minutes": 2}
		days := []any{}
		for _, day := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
			days = append(days, map[string]any{"day": day, "open": true, "from": "00:00", "to": "23:59"})
		}
		must(http.MethodPut, "/api/v1/response-targets", map[string]any{"enabled": true, "hours": days, "holidays": []any{}, "channel_ids": []any{},
			"targets": map[string]any{"urgent": minutes, "high": minutes, "normal": minutes, "low": minutes}, "warn_before_minutes": 0, "alert_email": true}, http.StatusOK)
		started := create(t, d.api, session, "/api/v1/conversations", map[string]any{
			"contact": map[string]any{"name": "Ada", "email": "ada@customer.example.com"}, "subject": "Your order", "body": "It is on its way."})
		reply(t, d.api, session, started, "Here is the tracking link.")
		grace := create(t, d.api, session, "/api/v1/contacts", map[string]any{"name": "Grace", "email": "grace@customer.example.com"})
		waiting := create(t, d.api, session, "/api/v1/conversations", map[string]any{"contact_id": grace, "subject": "Waiting"})
		must(http.MethodPatch, "/api/v1/conversations/"+waiting, map[string]any{"assignee_id": other}, http.StatusOK)
		must(http.MethodPost, "/api/v1/conversations/"+started+"/messages", map[string]any{"kind": "note", "body": "Please look", "mentions": []string{other}}, http.StatusCreated)
		must(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{started}, "changes": map[string]any{"status": "resolved"}}, http.StatusOK)
		collection := create(t, d.api, session, "/api/v1/kb/collections", map[string]any{"name": "Orders"})
		article := create(t, d.api, session, "/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Returns", "body_md": "Send it back."})
		must(http.MethodPost, "/api/v1/kb/articles/"+article+"/reviews", map[string]any{"reviewer_ids": []string{other}}, http.StatusCreated)
	}

	// What reaches a payment or domain provider.
	providers := func(session string) {
		t.Helper()
		for _, call := range []struct {
			path string
			body any
		}{
			{"/api/v1/billing/checkout", map[string]any{"plan": "team_monthly"}},
			{"/api/v1/billing/migration-request", map[string]any{"tool": "freshdesk", "freshdesk_address": "acme.freshdesk.com", "times": "Mornings"}},
			{"/api/v1/channels/email/domain-verification", nil},
		} {
			response := request(t, d.api, http.MethodPost, call.path, call.body, session, nil)
			t.Logf("POST %s = %d %s", call.path, response.Code, response.Body.String())
		}
	}

	// The colleague belongs to the workspace and works in the sandbox too.
	colleague := d.invite(t, "second@acme.example.com", "admin")
	d.create(t)
	sandbox := d.enter(t, d.admin)
	d.enter(t, colleague)
	drain()
	before := world.counts()
	work(sandbox)
	providers(sandbox)
	drain()
	for door, count := range world.counts() {
		if count != before[door] {
			t.Errorf("the sandbox sent %d through: %s", count-before[door], door)
		}
	}

	before = world.counts()
	work(d.admin)
	// A complimentary plan has nothing to buy.
	if _, err := d.pool.Exec(context.Background(), `DELETE FROM workspace_comp_plans WHERE granted_by='test'`); err != nil {
		t.Fatal(err)
	}
	channel := providerState(t, d.api, d.admin).Channel
	dns.set(channel.DNSRecordName, channel.DNSRecordValue)
	providers(d.admin)
	drain()
	for door, count := range world.counts() {
		if count == before[door] {
			t.Errorf("the workspace sent nothing through %q, so this test would not see the sandbox do it", door)
		}
	}
}
