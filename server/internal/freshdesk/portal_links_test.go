package freshdesk_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

type carriedLinks struct {
	header, footer, social string
	linkback               *string
	version                int64
}

func (e *importEnv) siteLinks(t *testing.T) carriedLinks {
	t.Helper()
	var got carriedLinks
	err := e.pool.QueryRow(context.Background(), `SELECT header_links::text, footer_links::text, social_links::text, linkback_url, content_version
		FROM help_centers WHERE workspace_id=$1 AND primary_help_center`, e.workspaceID).Scan(&got.header, &got.footer, &got.social, &got.linkback, &got.version)
	if err != nil {
		t.Fatalf("read links: %v", err)
	}
	return got
}

func notCopiedReason(section *freshdesk.PortalHomeReport, address string) string {
	for _, link := range section.NotCopied {
		if link.URL == address {
			return link.Reason
		}
	}
	return ""
}

// The fixture's header link, three https footer links, two social accounts and the logo's link are
// carried over; the http link, the Freshdesk credit and the links to the old portal's own pages are
// not, and the report says why. A rerun finds every group set and changes nothing.
func TestImportCarriesTheOldPortalsHeaderFooterAndSocialLinks(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = portalHomeFixture(t)
	report := env.linkRun(t)
	section := report.PortalHome
	if section == nil || section.Status != freshdesk.StatusOK || section.Links == nil {
		t.Fatalf("section = %+v", section)
	}
	if got := *section.Links; got.Header != 1 || got.Footer != 3 || got.Social != 2 || got.Linkback != "https://acme.example" || len(got.AlreadySet) != 0 {
		t.Fatalf("links report = %+v", got)
	}
	saved := env.siteLinks(t)
	var header, footer []map[string]string
	var social map[string]*string
	for _, item := range []struct {
		text   string
		target any
	}{{saved.header, &header}, {saved.footer, &footer}, {saved.social, &social}} {
		if err := json.Unmarshal([]byte(item.text), item.target); err != nil {
			t.Fatal(err)
		}
	}
	if len(header) != 1 || header[0]["label"] != "Pricing" || header[0]["url"] != "https://acme.example/pricing" {
		t.Errorf("header links = %v", header)
	}
	if len(footer) != 3 || footer[0]["label"] != "Privacy policy" || footer[2]["url"] != "https://status.acme.example/" {
		t.Errorf("footer links = %v", footer)
	}
	if social["x"] == nil || *social["x"] != "https://twitter.com/acme" || social["linkedin"] == nil || social["github"] != nil {
		t.Errorf("social links = %v", social)
	}
	if saved.linkback == nil || *saved.linkback != "https://acme.example" {
		t.Errorf("linkback = %v", saved.linkback)
	}
	for address, reason := range map[string]string{
		"http://blog.acme.example/": "not https",
		"https://freshdesk.com/helpdesk-software?utm_source=portal&utm_medium=reflink&utm_campaign=portal_reflink": "Freshdesk's own link",
	} {
		if got := notCopiedReason(section, address); !strings.Contains(got, reason) {
			t.Errorf("%s not copied for %q, want %q", address, got, reason)
		}
	}
	for _, link := range section.NotCopied {
		// The old portal's own pages (/support/login) are the tabs' to list (portal-tabs.go).
		if strings.HasPrefix(link.URL, "mailto:") || strings.Contains(link.URL, "middle.example") || strings.Contains(link.URL, "script.example") ||
			link.URL == "/support/login" && link.Reason != "Colliedesk has no such page" {
			t.Errorf("listed a link it should leave alone: %+v", link)
		}
	}
	for _, want := range []string{"- Links carried over to the help center: 1 in the header, 3 in the footer, 2 social accounts.",
		"Blog (http://blog.acme.example/): not https"} {
		if !strings.Contains(report.Markdown(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, report.Markdown())
		}
	}

	again := env.linkRun(t).PortalHome
	if again.Links == nil || again.Links.Header != 0 || again.Links.Footer != 0 || again.Links.Social != 0 || again.Links.Linkback != "" ||
		strings.Join(again.Links.AlreadySet, ",") != "header_links,footer_links,social_links,linkback_url" {
		t.Fatalf("rerun links = %+v", again.Links)
	}
	if after := env.siteLinks(t); after.version != saved.version || after.footer != saved.footer {
		t.Errorf("rerun changed the help center: version %d → %d", saved.version, after.version)
	}
}

// Links an admin set are never replaced, group by group: a help center with footer links of its own
// still gets the header and social links, and the old footer links are listed as not copied.
func TestImportKeepsTheLinksAnAdminSet(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	if _, err := env.pool.Exec(context.Background(), `UPDATE help_centers SET footer_links='[{"label":"Ours","url":"https://ours.example/"}]',
		linkback_url='https://ours.example/' WHERE workspace_id=$1`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	env.fake.portalPage = portalHomeFixture(t)
	section := env.linkRun(t).PortalHome
	if got := section.Links; got == nil || got.Header != 1 || got.Footer != 0 || got.Social != 2 || got.Linkback != "" ||
		strings.Join(got.AlreadySet, ",") != "footer_links,linkback_url" {
		t.Fatalf("links report = %+v", section.Links)
	}
	saved := env.siteLinks(t)
	if saved.footer != `[{"url": "https://ours.example/", "label": "Ours"}]` || *saved.linkback != "https://ours.example/" {
		t.Fatalf("footer = %s linkback = %v", saved.footer, *saved.linkback)
	}
	if reason := notCopiedReason(section, "https://acme.example/privacy"); !strings.Contains(reason, "already has footer links") {
		t.Errorf("privacy link reason = %q", reason)
	}
}

// More links than the help center holds: the first 5 header links are carried, the rest listed; an
// icon of no known network has no label and is listed; a second X account is listed.
func TestImportListsTheLinksTheHelpCenterHasNoRoomFor(t *testing.T) {
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	var extra strings.Builder
	for _, name := range []string{"One", "Two", "Three", "Four", "Five", "Six"} {
		extra.WriteString(`<a href="https://acme.example/` + strings.ToLower(name) + `">` + name + `</a>`)
	}
	extra.WriteString(`<a href="https://mastodon.example/@acme"><svg></svg></a><a href="https://x.com/acme-two">X</a>`)
	// The menu again, as a portal repeats it for phones, and a menu button: neither takes a place nor is listed.
	extra.WriteString(`<a href="https://acme.example/one">One</a><a href="javascript:void(0)">Menu</a>`)
	page := strings.Replace(portalHomeFixture(t), `<a href="https://acme.example/pricing">Pricing</a>`, extra.String(), 1)
	env.fake.portalPage = page
	section := env.linkRun(t).PortalHome
	if section.Links == nil || section.Links.Header != 5 {
		t.Fatalf("links report = %+v", section.Links)
	}
	for _, link := range section.NotCopied {
		if link.URL == "https://acme.example/one" || strings.HasPrefix(link.URL, "javascript:") {
			t.Errorf("listed a repeated link or a menu button: %+v", link)
		}
	}
	for address, reason := range map[string]string{
		"https://acme.example/six":       "more than 5 header links",
		"https://mastodon.example/@acme": "no text to show",
		"https://twitter.com/acme":       "one X account",
	} {
		if got := notCopiedReason(section, address); !strings.Contains(got, reason) {
			t.Errorf("%s not copied for %q, want %q", address, got, reason)
		}
	}
}

// The old footer's link to the team's contact page becomes the help center's contact link (#804), not
// also a footer link; an http one the contact link refused is listed once, not twice.
func TestImportNeverRepeatsTheContactLinkAsAFooterLink(t *testing.T) {
	contactPage := strings.Replace(portalHomeFixture(t), `<a href="mailto:help@acme.example">Contact us</a>`, `<a href="https://acme.example/contact">Contact us</a>`, 1)
	env := newImportEnv(t).withSolutions()
	env.setHelpCenter(t, true)
	env.fake.portalPage = contactPage
	section := env.linkRun(t).PortalHome
	if section.Contact == nil || section.Contact.State != freshdesk.ContactCarried || section.Links == nil || section.Links.Footer != 3 {
		t.Fatalf("contact = %+v, links = %+v", section.Contact, section.Links)
	}
	if footer := env.siteLinks(t).footer; strings.Contains(footer, "acme.example/contact") {
		t.Errorf("the contact link is a footer link too: %s", footer)
	}
	if reason := notCopiedReason(section, "https://acme.example/contact"); reason != "" {
		t.Errorf("the carried contact link is listed as not copied: %q", reason)
	}

	plain := newImportEnv(t).withSolutions()
	plain.setHelpCenter(t, true)
	plain.fake.portalPage = strings.Replace(contactPage, `https://acme.example/contact`, `http://acme.example/contact`, 1)
	section = plain.linkRun(t).PortalHome
	listed := 0
	for _, link := range section.NotCopied {
		if link.URL == "http://acme.example/contact" {
			listed++
		}
	}
	if section.Contact.State != freshdesk.ContactInvalid || listed != 1 {
		t.Errorf("http contact = %+v, listed %d times: %+v", section.Contact, listed, section.NotCopied)
	}

	// A help center with a contact link of its own keeps it; the old contact page is listed with the
	// reason, once, and is no footer link either.
	kept := newImportEnv(t).withSolutions()
	kept.setHelpCenter(t, true)
	if _, err := kept.pool.Exec(context.Background(), `UPDATE help_centers SET contact_url='mailto:team@acme.example' WHERE workspace_id=$1`, kept.workspaceID); err != nil {
		t.Fatal(err)
	}
	kept.fake.portalPage = contactPage
	section = kept.linkRun(t).PortalHome
	listed = 0
	for _, link := range section.NotCopied {
		if link.URL == "https://acme.example/contact" {
			listed++
		}
	}
	if section.Contact.State != freshdesk.ContactAlreadySet || listed != 1 || !strings.Contains(notCopiedReason(section, "https://acme.example/contact"), "already has a contact link") {
		t.Errorf("kept contact = %+v, listed %d times: %+v", section.Contact, listed, section.NotCopied)
	}
	if footer := kept.siteLinks(t).footer; strings.Contains(footer, "acme.example/contact") {
		t.Errorf("the old contact page is a footer link: %s", footer)
	}
}
