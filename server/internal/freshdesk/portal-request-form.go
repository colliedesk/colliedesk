package freshdesk

import (
	"context"
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// A Freshdesk portal whose header or footer links its ticket pages ("Submit a ticket" at
// /support/tickets/new, the Tickets tab, "Check ticket status" at /support/tickets) took requests on
// the help center. The import turns on the primary help center's request form (Submit a request and My
// requests) where it has none yet: a request form channel that exists, on or off, is never changed, so
// a re-run or a sync never turns back on what an admin turned off. The form needs the server to send
// email (the confirmation link); without it nothing is created and the report says so. Those links are
// not copied as header or footer links: the help center's header links Submit a request and My
// requests itself while the form is on. Undo leaves the form as it is, like every other setting of the
// old portal's look.

// requestFormPath is where an admin turns the request form on or off in the web app.
const requestFormPath = "Knowledge base -> Settings -> Help center (Customer requests)"

// requestFormOffReason is why an old portal's ticket link is listed while the help center's request
// form is off.
const requestFormOffReason = "the help center's request form is off: turn on Customer requests in " + requestFormPath

// requestFormNeedsEmailReason is why an old portal's ticket link is listed when the server cannot send
// the form's confirmation email.
const requestFormNeedsEmailReason = "the help center's request form needs this server to send email (SMTP and MAIL_FROM_DOMAIN, docs/self-host/email.md)"

// PortalSettingNeedsEmail: the old portal had a ticket form, but this server cannot send email, so the
// request form was not turned on.
const PortalSettingNeedsEmail = "needs_email"

// ticketAnchors are the links of the old header and footer to the old portal's ticket pages, each once
// (a portal that repeats its menu for phones names a link twice).
func (c *client) ticketAnchors(page portalPage) []portalAnchor {
	var found []portalAnchor
	seen := map[string]bool{}
	for _, anchor := range page.Anchors {
		if c.portalPageOf(anchor.Href) != "tickets" || seen[anchor.Text+" "+anchor.Href] {
			continue
		}
		seen[anchor.Text+" "+anchor.Href] = true
		found = append(found, anchor)
	}
	return found
}

// carryOverRequestForm turns on the primary help center's request form when the old portal's header or
// footer linked its ticket pages and the help center has no request form yet, and reports what it did.
// The old ticket links are listed as not copied only while the form is off.
func (r *run) carryOverRequestForm(ctx context.Context, page portalPage, readErr error) error {
	section := r.portalHome
	report := &PortalSettingReport{State: PortalSettingUnverified}
	section.RequestForm = report
	if readErr != nil {
		report.Detail = "not checked; the old home page could not be read. Turn it on in " + requestFormPath + " if the old help center had a ticket form."
		return nil
	}
	anchors := r.client.ticketAnchors(page)
	if len(anchors) == 0 {
		report.State = PortalSettingNotShown
		report.Detail = "left off; the old home page links no ticket form. Turn it on in " + requestFormPath + " if your customers used one."
		return nil
	}
	var on bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		state, err := store.CarryOverHelpCenterRequestForm(ctx, tx, r.workspaceID, r.opts.SystemMail)
		if err != nil {
			return err
		}
		report.State = state
		if state == store.RequestFormNeedsEmail {
			return nil
		}
		on, err = store.HelpCenterRequestFormOn(ctx, tx, r.workspaceID, "")
		return err
	})
	if err != nil {
		return fmt.Errorf("carry over the help center's request form: %w", err)
	}
	labels := ticketLabels(anchors)
	switch {
	case report.State == store.RequestFormTurnedOn:
		report.State = PortalSettingTurnedOn
		report.Detail = fmt.Sprintf("turned on, as the old help center had a ticket form (%s); the help center's header links Submit a request and My requests in their place.", labels)
	case report.State == store.RequestFormNeedsEmail:
		report.State = PortalSettingNeedsEmail
		report.Detail = fmt.Sprintf("not turned on, though the old help center had a ticket form (%s): this server cannot send email. Set SMTP and MAIL_FROM_DOMAIN (docs/self-host/email.md), then turn it on in %s.", labels, requestFormPath)
	case on:
		report.State = PortalSettingAlreadySet
		report.Detail = fmt.Sprintf("already on; the help center's header links Submit a request and My requests in place of the old ticket links (%s).", labels)
	default:
		report.State = PortalSettingAlreadySet
		report.Detail = fmt.Sprintf("kept off, as set in Colliedesk before, though the old help center had a ticket form (%s). Turn it on in %s.", labels, requestFormPath)
	}
	if on {
		return nil
	}
	reason := requestFormOffReason
	if report.State == PortalSettingNeedsEmail {
		reason = requestFormNeedsEmailReason
	}
	for _, anchor := range anchors {
		section.notCopied(anchor.Text, anchor.Href, reason)
	}
	return nil
}

// ticketLabels names the old ticket links for the report: their texts, quoted, each once.
func ticketLabels(anchors []portalAnchor) string {
	var names []string
	seen := map[string]bool{}
	for _, anchor := range anchors {
		label := anchor.Text
		if label == "" {
			label = anchor.Href
		}
		if !seen[label] {
			seen[label] = true
			names = append(names, fmt.Sprintf("%q", label))
		}
	}
	return strings.Join(names, ", ")
}
