package webhooks_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/standardwebhooks"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// team makes another workspace and points the helpers at it.
func (e *env) team(t *testing.T, name string) {
	t.Helper()
	workspace, _, err := auth.NewWithDB(e.db, origin).CreateWorkspace(context.Background(), name, strings.ToLower(name)+"@teams.example.com")
	if err != nil {
		t.Fatal(err)
	}
	e.ws = workspace.ID
}

func (e *env) claim(t *testing.T, now time.Time, limit int) []store.WebhookClaim {
	t.Helper()
	claims, err := e.store.ClaimDueWebhooks(context.Background(), now, limit, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return claims
}

// ended records a try that took ms: sent when ok, else queued again a minute later.
func (e *env) ended(t *testing.T, claim store.WebhookClaim, now time.Time, ms int, ok bool) {
	t.Helper()
	outcome := store.WebhookOutcome{Attempt: domain.WebhookAttempt{At: now, MS: ms}, Status: domain.WebhookSent}
	if !ok {
		failure := "timeout"
		outcome.Attempt.Error, outcome.Status, outcome.Next = &failure, domain.WebhookQueued, now.Add(time.Minute)
	}
	if err := e.store.FinishWebhookDelivery(context.Background(), claim, outcome); err != nil {
		t.Fatal(err)
	}
}

func TestHangingWebhooksOfOtherWorkspacesDoNotStarveAHealthyOne(t *testing.T) {
	e := newEnv(t)
	first := e.ws
	hanging := map[string]bool{}
	// One each: the cap inside a workspace alone would let all eight hang at once.
	for i := range 8 {
		e.team(t, fmt.Sprintf("Hanging%d", i))
		hook, _ := e.hook(t, "https://hang.example.com/x")
		hanging[hook.ID] = true
		for range 4 {
			e.open(t, "x")
		}
	}
	e.ws = first
	healthy, _ := e.hook(t, "https://ok.example.com/x")
	e.open(t, "healthy")
	now := time.Now().UTC().Add(time.Minute)
	claims := e.claim(t, now, 8)
	for _, claim := range claims {
		if hanging[claim.WebhookID] {
			e.ended(t, claim, now, 10_000, false)
		}
	}

	now = now.Add(2 * time.Minute)
	slow, served := 0, false
	for _, claim := range e.claim(t, now, 8) {
		if hanging[claim.WebhookID] {
			slow++
			continue
		}
		served = claim.WebhookID == healthy.ID
		e.ended(t, claim, now, 40, true)
	}
	if !served || slow > 4 {
		t.Fatalf("after one round: healthy served = %v, hanging in flight = %d; want it served and at most 4", served, slow)
	}
	e.open(t, "healthy again")
	now = now.Add(time.Second)
	if claims := e.claim(t, now, 8); len(claims) != 1 || claims[0].WebhookID != healthy.ID {
		t.Fatalf("while the hanging ones are held: claims = %+v, want the healthy webhook only", claims)
	}
}

func TestWebhooksTakeTurns(t *testing.T) {
	e := newEnv(t)
	busy, _ := e.hook(t, "https://busy.example.com/x")
	for range 3 {
		e.open(t, "x")
	}
	e.team(t, "Quiet")
	quiet, _ := e.hook(t, "https://quiet.example.com/x")
	e.open(t, "x")
	now := time.Now().UTC().Add(time.Minute)
	first := e.claim(t, now, 1)
	if len(first) != 1 || first[0].WebhookID != busy.ID {
		t.Fatalf("first claim = %+v, want the older backlog", first)
	}
	e.ended(t, first[0], now, 40, true)
	if second := e.claim(t, now.Add(time.Second), 1); len(second) != 1 || second[0].WebhookID != quiet.ID {
		t.Fatalf("second claim = %+v, want the webhook that was never served", second)
	}
}

func TestAWorkspaceHasAtMostTwoDeliveriesInFlight(t *testing.T) {
	e := newEnv(t)
	for range 3 {
		e.hook(t, "https://ok.example.com/x")
	}
	e.open(t, "x")
	now := time.Now().UTC().Add(time.Minute)
	if claims := e.claim(t, now, 8); len(claims) != 2 {
		t.Fatalf("claimed %d of one workspace, want 2", len(claims))
	}
	if claims := e.claim(t, now, 8); len(claims) != 0 {
		t.Fatalf("claimed %d more while 2 are held", len(claims))
	}
}

func TestAnExpiredLeaseRecordsNothing(t *testing.T) {
	e := newEnv(t)
	hook, _ := e.hook(t, "https://ok.example.com/x")
	e.open(t, "x")
	now := time.Now().UTC().Add(time.Minute)
	old := e.claim(t, now, 1)
	again := e.claim(t, now.Add(2*time.Minute), 1)
	if len(old) != 1 || len(again) != 1 {
		t.Fatalf("claims = %d and %d, want one each", len(old), len(again))
	}
	e.ended(t, old[0], now, 40, true)
	if d := e.log(t, hook)[0]; d.Status != domain.WebhookQueued || len(d.Log) != 0 {
		t.Fatalf("after the stale result: %s with %d tries, want queued and none", d.Status, len(d.Log))
	}
}

func TestSendAllFailedLeavesTheTestsOut(t *testing.T) {
	e := newEnv(t)
	hook, _ := e.hook(t, "https://ok.example.com/x")
	e.open(t, "x")
	if _, err := e.store.ClaimWebhookTest(context.Background(), e.ws, hook.ID, time.Minute, func(string) string { return origin }); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE webhook_deliveries SET status='failed',reason='exhausted',claim_token=NULL,locked_until=NULL`)
	n, err := e.store.ResendWebhookDeliveries(context.Background(), e.ws, hook.ID, nil, true)
	if err != nil || n != 1 {
		t.Fatalf("queued %d (%v), want the event without the test", n, err)
	}
}

func TestATestThatCannotBeReadIsFailedAtOnce(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	hook, _ := e.hook(t, crm.URL)
	e.exec(t, `UPDATE webhooks SET sealed_secret='\x01' WHERE id=$1`, hook.ID)
	claim, err := e.store.ClaimWebhookTest(context.Background(), e.ws, hook.ID, time.Minute, func(string) string { return origin })
	if err != nil {
		t.Fatal(err)
	}
	e.worker().Deliver(context.Background(), claim)
	d := e.log(t, hook)[0]
	if d.Status != domain.WebhookFailed || d.NextAttemptAt != nil || len(d.Log) != 1 || d.Log[0].Error == nil || *d.Log[0].Error != "internal" {
		t.Fatalf("test delivery = %s next=%v log=%+v, want failed once with the error internal", d.Status, d.NextAttemptAt, d.Log)
	}
}

func TestTellingAndExpiringDoNotWaitForTheBacklog(t *testing.T) {
	e := newEnv(t)
	hang := newReceiver(t, nil)
	hang.hold = make(chan struct{})
	e.hook(t, hang.URL)
	e.open(t, "x")
	start := time.Now().UTC().Add(time.Minute)
	e.at(start)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.worker().Run(ctx, 50*time.Millisecond)
	}()
	defer func() { cancel(); hang.release(); <-done }()
	waitFor(t, "the hanging try", func() bool { return len(hang.requests()) == 1 })

	off, _ := e.hook(t, "https://off.example.com/x")
	// In one transaction: the running worker would try an event it can see before it is made old, and what was tried
	// once does not expire.
	if err := e.db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		for _, step := range []struct{ sql, id string }{
			{`WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Cleo','cleo@customer.example') RETURNING id)
				INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,k.id,'y' FROM k`, e.ws},
			{`UPDATE webhook_deliveries SET next_attempt_at=now()-interval '4 days' WHERE webhook_id=$1`, off.ID},
			{`UPDATE webhooks SET enabled=false,off_reason='failing',off_at=now(),failing_since=now()-interval '4 days' WHERE id=$1`, off.ID},
		} {
			if _, err := tx.Exec(ctx, step.sql, step.id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the email and the expiry", func() bool {
		e.mailer.mu.Lock()
		defer e.mailer.mu.Unlock()
		return len(e.mailer.sent) > 0 && e.log(t, off)[0].Status == domain.WebhookNotSent
	})
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no " + what + " after 5 seconds")
		}
	}
}

func TestTurningOffTheCustomerTextAppliesToRetriesAndSendAgain(t *testing.T) {
	e := newEnv(t)
	failsFirst := newReceiver(t, func(n int) (int, http.Header) {
		if n == 1 {
			return 500, nil
		}
		return 200, nil
	})
	takes := newReceiver(t, nil)
	include := func(hook domain.Webhook, on bool) {
		t.Helper()
		current := e.reload(t, hook)
		if _, err := e.store.UpdateWebhook(context.Background(), e.ws, hook.ID, store.WebhookChange{Seen: current.UpdatedAt, IncludeMessage: &on}); err != nil {
			t.Fatal(err)
		}
	}
	retried, _ := e.hook(t, failsFirst.URL, domain.WebhookCustomerReplied)
	resent, _ := e.hook(t, takes.URL, domain.WebhookCustomerReplied)
	include(retried, true)
	include(resent, true)
	c := e.open(t, "S")
	e.exec(t, `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'incoming','first')`, e.ws, c)
	e.exec(t, `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'incoming','CUSTOMERWORDS')`, e.ws, c)
	now := e.clock().Add(time.Second)
	e.run(t, now)
	include(retried, false)
	include(resent, false)
	if _, err := e.store.ResendWebhookDeliveries(context.Background(), e.ws, resent.ID, []string{e.log(t, resent)[0].ID}, false); err != nil {
		t.Fatal(err)
	}
	e.run(t, now.Add(2*time.Minute))
	for name, receiver := range map[string]*receiver{"a retry": failsFirst, "send again": takes} {
		got := receiver.requests()
		if len(got) != 2 {
			t.Fatalf("%s: %d requests, want 2", name, len(got))
		}
		if body := got[1].Body; strings.Contains(body, "CUSTOMERWORDS") || strings.Contains(body, `"truncated"`) || !strings.Contains(body, `"message":{"id":`) {
			t.Errorf("%s after the switch went off sent %s", name, body)
		}
	}
	for _, hook := range []domain.Webhook{retried, resent} {
		if body := e.log(t, hook)[0].Body; body == nil || strings.Contains(*body, "CUSTOMERWORDS") {
			t.Errorf("the log of %s still says what the customer wrote", hook.ID)
		}
	}
}

func TestASecondRotationKeepsTheSecretTheReceiverStillUses(t *testing.T) {
	e := newEnv(t)
	crm := newReceiver(t, nil)
	hook, first := e.hook(t, crm.URL)
	secrets := []string{first}
	for range 2 {
		secret, _, err := e.store.RotateWebhookSecret(context.Background(), e.ws, hook.ID)
		if err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, secret)
	}
	verifies := func(at time.Time) []bool {
		t.Helper()
		e.at(at)
		e.open(t, "x")
		e.run(t, at)
		got := crm.requests()
		g := got[len(got)-1]
		var ok []bool
		for _, secret := range secrets {
			ok = append(ok, standardwebhooks.Verify(secret, g.Header.Get("webhook-id"), g.Header.Get("webhook-timestamp"), g.Header.Get("webhook-signature"), []byte(g.Body), at) == nil)
		}
		return ok
	}
	now := time.Now().UTC().Add(time.Second)
	if ok := verifies(now); !ok[0] || !ok[1] || !ok[2] {
		t.Errorf("within a day of two rotations, secrets verify = %v, want all three", ok)
	}
	if ok := verifies(now.Add(25 * time.Hour)); ok[0] || ok[1] || !ok[2] {
		t.Errorf("a day later, secrets verify = %v, want the newest only", ok)
	}
}

// A try lasts until the whole answer is read: a receiver that sends its status at once and then
// trickles the rest holds its slot all that time, so it is slow like one that does not answer.
func TestAReceiverThatTricklesItsAnswerIsSlow(t *testing.T) {
	e := newEnv(t)
	trickle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		for range 22 {
			_, _ = w.Write([]byte("x"))
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer trickle.Close()
	hook, _ := e.hook(t, trickle.URL)
	e.open(t, "x")
	e.run(t, time.Now().UTC().Add(time.Second))
	d := e.log(t, hook)[0]
	marked := e.text(t, `SELECT (slow_at IS NOT NULL)::text FROM webhooks WHERE id=$1`, hook.ID)
	if d.Status != domain.WebhookSent || len(d.Log) != 1 || d.Log[0].MS < 2000 || marked != "true" {
		t.Fatalf("delivery %s log=%+v slow=%s, want sent after at least 2000 ms and marked slow", d.Status, d.Log, marked)
	}
}

// Inside one workspace too: its slow webhooks hold one of its two places, so the third is served.
func TestHangingWebhooksDoNotDelayTheSameTeamsHealthyOne(t *testing.T) {
	e := newEnv(t)
	hanging := map[string]bool{}
	for range 2 {
		hook, _ := e.hook(t, "https://hang.example.com/x")
		hanging[hook.ID] = true
	}
	e.open(t, "x", "y", "z")
	now := time.Now().UTC().Add(time.Minute)
	first := e.claim(t, now, 8)
	for _, claim := range first {
		e.ended(t, claim, now, 10_000, false)
	}
	healthy, _ := e.hook(t, "https://ok.example.com/x")
	// Each round one hanging try is held and another waits; the healthy webhook was served last.
	for round := range 3 {
		e.open(t, "new")
		now = time.Now().UTC().Add(time.Duration(round+2) * 2 * time.Minute)
		served, slow := 0, 0
		for _, claim := range e.claim(t, now, 8) {
			if hanging[claim.WebhookID] {
				slow++
				continue
			}
			if claim.WebhookID == healthy.ID {
				served++
				e.ended(t, claim, now, 40, true)
			}
		}
		if served != 1 || slow > 1 {
			t.Fatalf("round %d: healthy served %d times, hanging in flight %d; want 1 and at most 1", round, served, slow)
		}
		e.open(t, "while one hangs")
		if claims := e.claim(t, now.Add(time.Second), 8); len(claims) != 1 || claims[0].WebhookID != healthy.ID {
			t.Fatalf("round %d, while a hanging one is held: claims = %+v, want the healthy webhook only", round, claims)
		} else {
			e.ended(t, claims[0], now.Add(time.Second), 40, true)
		}
	}
}
