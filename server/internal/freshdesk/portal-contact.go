package freshdesk

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The old portal's footer (or header) links where readers contact the team: a mail to the support
// address, or the team's own contact page. The first one the help center accepts becomes its contact
// link (Knowledge base -> Settings -> Brand) where it has none; the old request form has no page here.

// What became of the old portal's contact link.
const (
	ContactCarried    = "carried"
	ContactAlreadySet = "already_set"
	ContactNotFound   = "not_found"
	ContactInvalid    = "invalid"
)

// The kinds of contact link.
const (
	ContactMailto = "mailto"
	ContactHTTPS  = "https"
)

// PortalContactReport says what became of the old portal's contact link. Kind is set when one was
// found and could be used (carried or already_set).
type PortalContactReport struct {
	State string `json:"state"`
	Kind  string `json:"kind,omitempty"`
}

// requestFormReason says why the old portal's "Submit a ticket" page is not carried over.
const requestFormReason = "Colliedesk has no request form; customers write to your support address (a request form is #290)"

// contactWords are the texts that make a link to another site the team's contact page: Freshdesk's own
// and the help center's contact link in every language it is written in.
func contactWords() []string {
	return append([]string{"contact us", "contact", "submit a ticket"}, helpcenter.ContactWords()...)
}

// contactCandidate is the contact link an anchor of the old header or footer gives, the kind of it, and
// why it cannot be used ("" when it can); ok is false for an anchor that is no contact link.
func (c *client) contactCandidate(anchor portalAnchor, words []string) (address, kind, problem string, ok bool) {
	href := anchor.Href
	if len(href) > len("mailto:") && strings.EqualFold(href[:len("mailto:")], "mailto:") {
		// A subject or body the old link added is dropped: the help center writes its own.
		address, _, _ = strings.Cut(href, "?")
		address, _, _ = strings.Cut(address, "#")
		address = "mailto:" + address[len("mailto:"):]
		// Freshdesk's own mailbox (support@acme.freshdesk.com) stops with the account: the help
		// center's default, the email channel's support address, is the one to keep.
		_, domain, _ := strings.Cut(address, "@")
		if domain = strings.ToLower(domain); domain == "freshdesk.com" || strings.HasSuffix(domain, ".freshdesk.com") {
			return address, ContactMailto, freshdeskMailboxReason, true
		}
		return address, ContactMailto, themeContactProblem(address), true
	}
	parsed, err := url.Parse(href)
	if err != nil || parsed.Host == "" || c.portalPageOf(href) != "" {
		return "", "", "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if strings.EqualFold(host, c.base.Hostname()) || host == "freshdesk.com" || strings.HasSuffix(host, ".freshdesk.com") {
		return "", "", "", false
	}
	text := strings.ToLower(anchor.Text)
	named := false
	for _, word := range words {
		named = named || text == strings.ToLower(word)
	}
	if !named {
		return "", "", "", false
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return href, ContactHTTPS, "not https", true
	}
	return href, ContactHTTPS, themeContactProblem(href), true
}

// themeContactProblem is why the help center's contact link cannot hold address, or "".
func themeContactProblem(address string) string {
	if _, err := domain.CleanTheme(domain.HelpCenterTheme{ContactURL: &address}); err != nil {
		return "not an address the help center's contact link accepts"
	}
	return ""
}

// carryOverContact sets the help center's contact link from the old portal's header or footer where
// the help center has none: the first mail to one plain address, else the first link to the team's own
// contact page on another site. The request form is listed, not copied.
func (r *run) carryOverContact(ctx context.Context, page portalPage, readErr error) error {
	section := r.portalHome
	if readErr != nil {
		return nil
	}
	contact := &PortalContactReport{State: ContactNotFound}
	section.Contact = contact
	words := contactWords()
	var mail, other, refused *portalAnchor
	var mailAddress, otherAddress string
	for index := range page.Anchors {
		anchor := &page.Anchors[index]
		if name := r.client.portalPageOf(anchor.Href); name == "tickets" && strings.Contains(strings.ToLower(anchor.Href), "/tickets/new") {
			section.notCopied(anchor.Text, anchor.Href, requestFormReason)
			continue
		}
		address, kind, problem, ok := r.client.contactCandidate(*anchor, words)
		switch {
		case !ok:
		case problem != "":
			if refused == nil {
				refused = anchor
				section.notCopied(anchor.Text, anchor.Href, problem)
			}
		case kind == ContactMailto && mail == nil:
			mail, mailAddress = anchor, address
		case kind == ContactHTTPS && other == nil:
			other, otherAddress = anchor, address
		}
	}
	address, kind, chosen := mailAddress, ContactMailto, mail
	if mail == nil {
		address, kind, chosen = otherAddress, ContactHTTPS, other
	}
	if chosen != nil {
		section.contactHref = chosen.Href
	}
	if address == "" {
		if refused != nil {
			contact.State = ContactInvalid
		}
		return nil
	}
	var set bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		var err error
		set, err = store.CarryOverHelpCenterContact(ctx, tx, r.workspaceID, address)
		return err
	})
	if err != nil {
		return fmt.Errorf("carry over help center contact link: %w", err)
	}
	contact.State, contact.Kind = ContactAlreadySet, kind
	if set {
		contact.State = ContactCarried
	} else if kind == ContactHTTPS {
		// The old contact page is no footer link either (contactHref): listed, so it is not lost.
		section.notCopied(chosen.Text, chosen.Href, "the help center already has a contact link of its own")
	}
	return nil
}

// freshdeskMailboxReason is why a mail to a Freshdesk address is listed, not carried.
const freshdeskMailboxReason = "Freshdesk's own mailbox: the help center links the email channel's support address instead"

func writePortalContact(b *strings.Builder, contact *PortalContactReport) {
	if contact == nil {
		return
	}
	sentence := "none in the old help center's header or footer"
	switch contact.State {
	case ContactCarried:
		sentence = "the old email address was carried over to the help center"
		if contact.Kind == ContactHTTPS {
			sentence = "the old contact page was carried over to the help center"
		}
	case ContactAlreadySet:
		sentence = "the help center already has one, so it was kept"
	case ContactInvalid:
		sentence = "found, but not carried over (see Not copied)"
	}
	fmt.Fprintf(b, "- Contact link: %s\n", sentence)
}
