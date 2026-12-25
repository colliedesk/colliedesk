package httpapi_test

import (
	"context"
	"io"
	"mime/quotedprintable"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// A checkout started from "In your history" comes back to it.
func TestCheckoutReturnsToWhereItStarted(t *testing.T) {
	f := newBillingFixture(t)
	response := request(t, f.api, http.MethodPost, "/api/v1/billing/checkout", map[string]any{"plan": "team_monthly", "return_to": "results"}, f.adminA, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("checkout = %d %s", response.Code, response.Body.String())
	}
	calls := f.fake.callsTo("/v1/checkouts/")
	if len(calls) != 1 || calls[0].Body["success_url"] != testOrigin+"/results?view=history&checkout=success" {
		t.Fatalf("success_url = %+v", calls)
	}
	for _, bad := range []any{"elsewhere", "https://evil.example.com", 1} {
		if got := request(t, f.api, http.MethodPost, "/api/v1/billing/checkout", map[string]any{"plan": "team_monthly", "return_to": bad}, f.adminA, nil).Code; got != http.StatusBadRequest {
			t.Errorf("return_to %v = %d, want 400", bad, got)
		}
	}
	if calls = f.fake.callsTo("/v1/checkouts/"); len(calls) != 1 {
		t.Fatalf("a refused checkout reached Polar: %+v", calls)
	}
}

func paidSubscription(id, workspace string, modified time.Time) subscription {
	return subscription{ID: id, Workspace: workspace, Product: productMonthly, Status: "active", PeriodEnd: modified.Add(30 * 24 * time.Hour),
		ModifiedAt: modified, CustomerEmail: "buyer@paid.example.org", Amount: 4900, Currency: "usd"}
}

// The operator hears of every new subscription once, however many events Polar sends for it.
func TestOperatorHearsOfANewSubscriptionOnce(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	now := time.Now().UTC().Truncate(time.Second)
	sub := paidSubscription("sub_new", f.workspaceA, now)
	incomplete := sub
	incomplete.Status = "incomplete"
	f.mustDeliver(t, "wh_0", incomplete.event("subscription.created"))
	if sent := mailer.all(); len(sent) != 0 {
		t.Fatalf("an unpaid subscription told the operator: %+v", sent)
	}
	sub.ModifiedAt = now.Add(time.Second)
	f.mustDeliver(t, "wh_1", sub.event("subscription.created"))
	f.mustDeliver(t, "wh_2", sub.event("subscription.active"))
	f.mustDeliver(t, "wh_2", sub.event("subscription.active"))
	sub.ModifiedAt = now.Add(time.Minute)
	f.mustDeliver(t, "wh_3", sub.event("subscription.updated"))
	sent := mailer.all()
	if len(sent) != 1 || sent[0].To[0] != "ops@alerts.example.net" {
		t.Fatalf("sent = %+v", sent)
	}
	message := decodedMail(t, sent[0].Message)
	for _, want := range []string{"Alert Alpha", "alert-alpha", "team, monthly", "49.00 USD", "buyer@paid.example.org", "Agents: 1", "Freshdesk import: no", "Internal sign-up: no", testOrigin + "/operator"} {
		if !strings.Contains(message, want) {
			t.Errorf("the notice lacks %q:\n%s", want, message)
		}
	}
}

func TestOperatorHearsAgainWhenATeamCancelsAndBuysAgain(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	now := time.Now().UTC().Truncate(time.Second)
	first := paidSubscription("sub_first", f.workspaceA, now)
	f.mustDeliver(t, "wh_1", first.event("subscription.active"))
	ended := now.Add(time.Minute)
	first.Status, first.EndedAt, first.ModifiedAt = "canceled", &ended, ended
	f.mustDeliver(t, "wh_2", first.event("subscription.revoked"))
	second := paidSubscription("sub_second", f.workspaceA, now.Add(2*time.Minute))
	f.mustDeliver(t, "wh_3", second.event("subscription.active"))
	first.ModifiedAt = now.Add(3 * time.Minute)
	f.mustDeliver(t, "wh_4", first.event("subscription.updated"))
	if sent := mailer.all(); len(sent) != 2 || !strings.Contains(decodedMail(t, sent[1].Message), "sub_second") {
		t.Fatalf("sent = %d %+v", len(sent), sent)
	}
}

// A relay that is down does not fail the webhook, and the next event tells the operator.
func TestOperatorNoticeThatFailsIsSentLater(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	now := time.Now().UTC().Truncate(time.Second)
	sub := paidSubscription("sub_down", f.workspaceA, now)
	mailer.setFail(true)
	f.mustDeliver(t, "wh_1", sub.event("subscription.active"))
	mailer.setFail(false)
	sub.ModifiedAt = now.Add(time.Minute)
	f.mustDeliver(t, "wh_2", sub.event("subscription.updated"))
	f.mustDeliver(t, "wh_3", sub.event("subscription.updated"))
	if sent := mailer.all(); len(sent) != 1 {
		t.Fatalf("sent = %+v", sent)
	}
}

// decodedMail is a sent message with its quoted-printable body decoded.
func decodedMail(t *testing.T, message string) string {
	t.Helper()
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(message)))
	if err != nil {
		t.Fatal(err)
	}
	return string(decoded)
}

// The sweep tells the operator what the webhook could not, once; a subscription from before this, one
// just written and an old one are left alone.
func TestMissedSubscriptionsAreToldByTheSweep(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	server, ok := f.api.(*httpapi.Server)
	if !ok {
		t.Fatalf("api is a %T", f.api)
	}
	now := time.Now().UTC()
	insert := func(id string, updated time.Time, told any) {
		t.Helper()
		if _, err := f.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,polar_subscription_id,plan,polar_customer_id,status,current_period_end,source_modified_at,updated_at,operator_told_at,first_active_at)
			VALUES($1,$2,'team','cus','active',$3,$4,$4,$5,$4)`, f.workspaceA, id, now.Add(30*24*time.Hour), updated, told); err != nil {
			t.Fatal(err)
		}
	}
	insert("sub_before_deploy", now.Add(-time.Hour), now)
	insert("sub_just_written", now.Add(-time.Minute), nil)
	insert("sub_old", now.Add(-8*24*time.Hour), nil)
	insert("sub_missed", now.Add(-time.Hour), nil)

	mailer.setFail(true)
	server.TellOperatorOfMissedSubscriptions(context.Background())
	mailer.setFail(false)
	server.TellOperatorOfMissedSubscriptions(context.Background())
	server.TellOperatorOfMissedSubscriptions(context.Background())
	sent := mailer.all()
	if len(sent) != 1 || !strings.Contains(decodedMail(t, sent[0].Message), "sub_missed") {
		t.Fatalf("sent = %d %+v", len(sent), sent)
	}
}

// A subscription that waited in Polar (a trial, a payment to confirm) is new when it starts to pay.
func TestOperatorIsToldWhenATrialingSubscriptionStartsToPay(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	now := time.Now().UTC().Truncate(time.Second)
	trial := paidSubscription("sub_trial", f.workspaceA, now.Add(-14*24*time.Hour))
	trial.Status = "trialing"
	f.mustDeliver(t, "wh_trial", trial.event("subscription.created"))
	if sent := mailer.all(); len(sent) != 0 {
		t.Fatalf("told before it pays: %d", len(sent))
	}
	f.mustDeliver(t, "wh_active", paidSubscription("sub_trial", f.workspaceA, now).event("subscription.active"))
	if sent := mailer.all(); len(sent) != 1 {
		t.Fatalf("starts to pay after 14 days: %d notices, want 1", len(sent))
	}
}

// A sale the image before this one wrote while both ran has no first_active_at: the sweep still tells it.
func TestOperatorIsToldOfASaleTheOldImageWrote(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	server, ok := f.api.(*httpapi.Server)
	if !ok {
		t.Fatalf("api is a %T", f.api)
	}
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,polar_subscription_id,plan,polar_customer_id,status,current_period_end,source_modified_at,updated_at)
		VALUES($1,'sub_overlap','team','cus','active',$2,$3,$3)`, f.workspaceA, now.Add(30*24*time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	server.TellOperatorOfMissedSubscriptions(context.Background())
	if sent := mailer.all(); len(sent) != 1 {
		t.Fatalf("the sweep sent %d notices, want 1", len(sent))
	}
}

// A subscription older than a week is not new: an operator address set up later tells nothing about it,
// neither at its next renewal nor in the sweep.
func TestOperatorIsNotToldOfAnOldSubscription(t *testing.T) {
	f, mailer := newAlertFixture(t, "ops@alerts.example.net")
	server, ok := f.api.(*httpapi.Server)
	if !ok {
		t.Fatalf("api is a %T", f.api)
	}
	now := time.Now().UTC().Truncate(time.Second)
	old := now.Add(-60 * 24 * time.Hour)
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,polar_subscription_id,plan,polar_customer_id,status,current_period_end,source_modified_at,updated_at,first_active_at)
		VALUES($1,'sub_60d','team','cus','active',$2,$3,$3,$3)`, f.workspaceA, now, old); err != nil {
		t.Fatal(err)
	}
	// The same for one the image before this one wrote while both ran: it has no first_active_at.
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO workspace_billing(workspace_id,polar_subscription_id,plan,polar_customer_id,status,current_period_end,source_modified_at,updated_at)
		VALUES($1,'sub_old_image','team','cus','active',$2,$3,$3)`, f.workspaceA, now, old); err != nil {
		t.Fatal(err)
	}
	f.mustDeliver(t, "wh_renew_old_image", paidSubscription("sub_old_image", f.workspaceA, now).event("subscription.updated"))
	f.mustDeliver(t, "wh_renew", paidSubscription("sub_60d", f.workspaceA, now).event("subscription.updated"))
	if _, err := f.pool.Exec(context.Background(), `UPDATE workspace_billing SET updated_at=$1 WHERE polar_subscription_id='sub_60d'`, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	server.TellOperatorOfMissedSubscriptions(context.Background())
	if sent := mailer.all(); len(sent) != 0 {
		t.Fatalf("a 60 day old subscription was told: %s", decodedMail(t, sent[0].Message))
	}
}
