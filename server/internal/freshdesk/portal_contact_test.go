package freshdesk_test

import (
	"context"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

func (e *importEnv) contactURL(t *testing.T) (contact *string, off bool, version int64) {
	t.Helper()
	err := e.pool.QueryRow(context.Background(), `SELECT contact_url, contact_off, content_version FROM help_centers WHERE workspace_id=$1 AND primary_help_center`,
		e.workspaceID).Scan(&contact, &off, &version)
	if err != nil {
		t.Fatalf("read contact link: %v", err)
	}
	return contact, off, version
}

// The old footer's mail to the support address becomes the help center's contact link, once: a rerun
// finds it set and changes nothing. The old ticket form is the request form's, listed while the form
// is off (this server sends no email here).
func TestImportCarriesTheOldPortalsContactAddress(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = portalHomeFixture(t)
	report := env.linkRun(t)
	section := report.PortalHome
	if section == nil || section.Contact == nil || section.Contact.State != freshdesk.ContactCarried || section.Contact.Kind != freshdesk.ContactMailto {
		t.Fatalf("section = %+v contact = %+v", section, section.Contact)
	}
	contact, off, version := env.contactURL(t)
	if contact == nil || *contact != "mailto:help@acme.example" || off {
		t.Fatalf("contact_url = %v off = %v", contact, off)
	}
	form := 0
	for _, link := range section.NotCopied {
		if link.URL == "/support/tickets/new" && link.Label == "Submit a ticket" && strings.Contains(link.Reason, "request form") {
			form++
		}
	}
	if form != 1 {
		t.Errorf("request form listed %d times in %+v", form, section.NotCopied)
	}
	if !strings.Contains(report.Markdown(), "- Contact link: the old email address was carried over to the help center") {
		t.Errorf("markdown:\n%s", report.Markdown())
	}
	again := env.linkRun(t).PortalHome
	if again == nil || again.Contact.State != freshdesk.ContactAlreadySet {
		t.Fatalf("rerun contact = %+v", again.Contact)
	}
	if _, _, after := env.contactURL(t); after != version {
		t.Errorf("rerun content_version %d, before %d", after, version)
	}
}

// A contact link the admin set, or turned off, is never replaced or turned on.
func TestImportKeepsAContactLinkAlreadySetAndTheSwitch(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET contact_url='https://acme.example/help', contact_off=true WHERE workspace_id=$1`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	env.fake.portalPage = portalHomeFixture(t)
	section := env.linkRun(t).PortalHome
	if section == nil || section.Contact.State != freshdesk.ContactAlreadySet {
		t.Fatalf("contact = %+v", section.Contact)
	}
	if contact, off, _ := env.contactURL(t); contact == nil || *contact != "https://acme.example/help" || !off {
		t.Fatalf("contact_url = %v off = %v", contact, off)
	}
}

// Without a mail, the team's own contact page on its site is carried; an http one is listed, not
// carried; a portal with neither says so.
func TestImportCarriesAContactPageAndSaysWhenThereIsNone(t *testing.T) {
	withoutMail := strings.Replace(portalHomeFixture(t), `<a href="mailto:help@acme.example">Contact us</a>`, `<a href="https://acme.example/contact">Contact us</a>`, 1)
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = withoutMail
	section := env.linkRun(t).PortalHome
	if section.Contact.State != freshdesk.ContactCarried || section.Contact.Kind != freshdesk.ContactHTTPS {
		t.Fatalf("contact = %+v", section.Contact)
	}
	if contact, _, _ := env.contactURL(t); contact == nil || *contact != "https://acme.example/contact" {
		t.Fatalf("contact_url = %v", contact)
	}

	plain := newImportEnv(t).withSolutions()
	plain.setHelpCenter(t, true)
	plain.fake.portalPage = strings.Replace(withoutMail, `https://acme.example/contact`, `http://acme.example/contact`, 1)
	section = plain.linkRun(t).PortalHome
	if section.Contact.State != freshdesk.ContactInvalid {
		t.Fatalf("http contact = %+v", section.Contact)
	}
	listed := false
	for _, link := range section.NotCopied {
		listed = listed || link.URL == "http://acme.example/contact" && link.Reason == "not https"
	}
	if contact, _, _ := plain.contactURL(t); contact != nil || !listed {
		t.Fatalf("contact_url = %v, not copied = %+v", contact, section.NotCopied)
	}

	none := newImportEnv(t).withSolutions()
	none.setHelpCenter(t, true)
	none.fake.portalPage = strings.Replace(withoutMail, `>Contact us</a>`, `>About us</a>`, 1)
	if section := none.linkRun(t).PortalHome; section.Contact.State != freshdesk.ContactNotFound {
		t.Fatalf("no contact = %+v", section.Contact)
	}
}

// A mail to Freshdesk's own mailbox is listed, never carried: the help center keeps its default, the
// email channel's support address. Another contact link on the page is still carried.
func TestImportNeverCarriesFreshdesksOwnMailbox(t *testing.T) {
	mailbox := strings.Replace(portalHomeFixture(t), `mailto:help@acme.example`, `mailto:Support@Acme.Freshdesk.com?subject=Hi`, 1)
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = mailbox
	report := env.linkRun(t)
	section := report.PortalHome
	if section.Contact.State != freshdesk.ContactInvalid {
		t.Fatalf("contact = %+v", section.Contact)
	}
	listed := false
	for _, link := range section.NotCopied {
		listed = listed || strings.HasPrefix(link.URL, "mailto:Support@Acme.Freshdesk.com") && strings.Contains(link.Reason, "Freshdesk's own mailbox")
	}
	if contact, _, _ := env.contactURL(t); contact != nil || !listed {
		t.Fatalf("contact_url = %v, not copied = %+v", contact, section.NotCopied)
	}
	if markdown := report.Markdown(); !strings.Contains(markdown, "- Contact link: found, but not carried over (see Not copied)") {
		t.Errorf("markdown:\n%s", markdown)
	}

	page := newImportEnv(t).withSolutions()
	page.setHelpCenter(t, true)
	page.fake.portalPage = strings.Replace(mailbox, `</footer>`, `<a href="https://acme.example/contact">Contact us</a></footer>`, 1)
	if section := page.linkRun(t).PortalHome; section.Contact.State != freshdesk.ContactCarried || section.Contact.Kind != freshdesk.ContactHTTPS {
		t.Fatalf("contact with a page too = %+v", section.Contact)
	}
	if contact, _, _ := page.contactURL(t); contact == nil || *contact != "https://acme.example/contact" {
		t.Fatalf("contact_url = %v", contact)
	}
}
