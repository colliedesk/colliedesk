package httpapi

import (
	"context"
	"log/slog"

	"github.com/colliedesk/colliedesk/server/internal/historymail"
	"github.com/colliedesk/colliedesk/server/internal/polar"
)

// billing-paid-notice.go tells the operator of each new subscription once (#350), as soon as Polar says
// it is active. The history mail worker sends the ones this missed (a relay down, a row the reconcile
// wrote).

// newSubscription is what is known of a subscription to tell: the webhook knows its price and buyer,
// the sweep only what was stored.
type newSubscription struct {
	workspaceID, id, plan, productID, buyer, amount string
}

func (a *API) tellOperatorOfSubscription(ctx context.Context, workspaceID string, sub *polar.Subscription, plan string) {
	if !a.operatorAlertReady() {
		slog.Warn("new subscription not told: no operator alert is configured (set billing.alert_email, smtp.host and mail_from.domain with collie config or the operator console)", "subscription_id", sub.ID)
		return
	}
	a.tellOperator(ctx, newSubscription{workspaceID: workspaceID, id: sub.ID, plan: plan, productID: sub.ProductID,
		buyer: sub.CustomerEmail, amount: historymail.Amount(sub.Amount, sub.Currency)})
}

// TellOperatorOfMissedSubscriptions sends the notices the webhook could not; the history mail worker
// runs it.
func (a *API) TellOperatorOfMissedSubscriptions(ctx context.Context) {
	if !a.operatorAlertReady() {
		return
	}
	pending, err := a.store.PendingOperatorNotices(ctx, a.now())
	if err != nil {
		slog.Error("tell the operator of missed subscriptions", "error", err)
		return
	}
	for _, sub := range pending {
		a.tellOperator(ctx, newSubscription{workspaceID: sub.WorkspaceID, id: sub.SubscriptionID, plan: sub.Plan, productID: sub.ProductID})
	}
}

// tellOperator claims the notice and sends it, giving the claim back when the send fails. The payment is
// applied whatever happens here, so failures are only logged.
func (a *API) tellOperator(ctx context.Context, sub newSubscription) {
	claimed, err := a.store.ClaimOperatorNotice(ctx, sub.workspaceID, sub.id, a.now())
	if err != nil || !claimed {
		if err != nil {
			slog.Error("claim the operator notice", "error", err, "subscription_id", sub.id)
		}
		return
	}
	facts, err := a.store.ReadOperatorNoticeFacts(ctx, sub.workspaceID)
	if err == nil {
		buyer := sub.buyer
		if buyer == "" {
			buyer = facts.OwnerEmail
		}
		internal := a.hot().InternalSignups
		subject, body := historymail.PaidNotice(historymail.Paid{Workspace: facts.Workspace, Slug: facts.Slug,
			Plan: historymail.PlanName(a.config.Billing.Products.CheckoutPlanOf(sub.productID), sub.plan), Subscription: sub.id,
			Amount: sub.amount, Buyer: buyer, Agents: facts.Agents, FreshdeskImport: facts.FreshdeskImport,
			RenewsOn: facts.RenewsOn, Internal: internal.Match(buyer, "") || internal.Match(facts.OwnerEmail, ""),
			ConsoleURL: historymail.ConsoleURL(a.config.Origin, a.config.OperatorOrigin)})
		err = a.sendOperatorAlert(ctx, subject, body)
	}
	if err != nil {
		slog.Error("tell the operator of the subscription", "error", err, "subscription_id", sub.id)
		if err := a.store.ReturnOperatorNotice(context.WithoutCancel(ctx), sub.workspaceID, sub.id); err != nil {
			slog.Error("return the operator notice", "error", err, "subscription_id", sub.id)
		}
	}
}
