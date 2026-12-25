// Package historymail writes the emails around "In your history" (#350): the operator's notice of a
// new subscription, and the emails a team gets when its history is ready and before a renewal
// (docs/internals/lifecycle-emails.md: they are not part of the trial series).
package historymail

import (
	"fmt"
	"strings"
)

// Paid is what the operator hears of a new subscription.
type Paid struct {
	Workspace, Slug, Plan, Subscription string
	// Amount is the price of one period, like "49.00 USD"; empty when the payment provider did not say.
	Amount          string
	Buyer           string
	Agents          int
	FreshdeskImport bool
	RenewsOn        string
	Internal        bool
	ConsoleURL      string
}

// Amount writes a price in minor units, like 4900 usd as "49.00 USD"; empty without one.
func Amount(minor int64, currency string) string {
	if minor == 0 || currency == "" {
		return ""
	}
	return fmt.Sprintf("%d.%02d %s", minor/100, minor%100, strings.ToUpper(currency))
}

// PaidNotice is the operator's email about a new subscription.
func PaidNotice(p Paid) (subject, body string) {
	yes := func(value bool) string {
		if value {
			return "yes"
		}
		return "no"
	}
	dash := func(value string) string {
		if value == "" {
			return "-"
		}
		return value
	}
	subject = "Colliedesk: new subscription, " + p.Workspace + " (" + p.Plan + ")"
	body = fmt.Sprintf(`A workspace started to pay.

Workspace: %s
Slug: %s
Plan: %s
Amount a period: %s
Buyer email: %s
Agents: %d
Freshdesk import: %s
Freshdesk renews on: %s
Internal sign-up: %s
Polar subscription: %s

Operator console: %s
`, p.Workspace, p.Slug, p.Plan, dash(p.Amount), dash(p.Buyer), p.Agents, yes(p.FreshdeskImport), dash(p.RenewsOn), yes(p.Internal), p.Subscription, p.ConsoleURL)
	return subject, body
}

// PlanName writes the plan bought: the checkout plan's period when the product is known, like
// "team, monthly", else the plan.
func PlanName(checkoutPlan, plan string) string {
	for _, period := range []string{"monthly", "yearly"} {
		if strings.HasSuffix(checkoutPlan, "_"+period) {
			return plan + ", " + period
		}
	}
	return plan
}

// ConsoleURL is where the operator console is: its own host, or /operator on the app's.
func ConsoleURL(origin, operatorOrigin string) string {
	if operatorOrigin != "" {
		return operatorOrigin
	}
	return strings.TrimRight(origin, "/") + "/operator"
}
