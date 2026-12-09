package freshdesk

import (
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The fixture is the home page of a portal with Freshdesk's default theme: the parser reads its head's
// tokens and the links of its header (masthead and tab bar) and footer (with the credit line), in
// order, and nothing of the page's content, a comment, a script or a template.
func TestParsePortalHomeReadsTheHeaderAndFooterLinks(t *testing.T) {
	file, err := os.Open("testdata/portal-home.html")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	page := parsePortalHome(file)
	if page.Google != "Ab3dEf6hIj9lMn2pQr5tUv8xYz1-Ab3dEf6hIj9lMn2" || page.Bing != "0A1B2C3D4E5F60718293A4B5C6D7E8F9" {
		t.Errorf("tokens = %q, %q", page.Google, page.Bing)
	}
	want := []portalAnchor{
		{portalHeader, "https://acme.example", "Acme", true},
		{portalHeader, "https://acme.example/pricing", "Pricing", false},
		{portalHeader, "/support/login", "Login", false},
		{portalHeader, "/support/signup", "Sign up", false},
		{portalHeader, "/support/home", "Home", false},
		{portalHeader, "/support/solutions", "Solutions", false},
		{portalHeader, "/support/tickets", "Tickets", false},
		{portalFooter, "/support/home", "Home", false},
		{portalFooter, "/support/solutions", "Solutions", false},
		{portalFooter, "mailto:help@acme.example", "Contact us", false},
		{portalFooter, "/support/tickets/new", "Submit a ticket", false},
		{portalFooter, "https://acme.example/privacy", "Privacy policy", false},
		{portalFooter, "https://acme.example/terms", "Terms of service", false},
		{portalFooter, "https://status.acme.example/", "System status", false},
		{portalFooter, "http://blog.acme.example/", "Blog", false},
		{portalFooter, "https://twitter.com/acme", "", true},
		{portalFooter, "https://www.linkedin.com/company/acme", "LinkedIn", false},
		{portalFooter, "https://freshdesk.com/helpdesk-software?utm_source=portal&utm_medium=reflink&utm_campaign=portal_reflink", "Help Desk Software", false},
	}
	if !reflect.DeepEqual(page.Anchors, want) {
		t.Errorf("anchors:\n got %+v\nwant %+v", page.Anchors, want)
	}
}

// A page without the default theme's classes still has <header> and <footer>; a link's text falls back
// to aria-label, title, then an image's alt; whitespace collapses; the head's rule is unchanged.
func TestParsePortalHomeFallbacks(t *testing.T) {
	page := parsePortalHome(strings.NewReader(`<html><head><title>x</title></head><body>` +
		`<meta name="google-site-verification" content="Ab3dEf6hIj9lMn2pQr5tUv8xYz1-Ab3dEf6hIj9lMn2">` +
		`<header><nav><ul><li><a href="/support/home">  Start
		 here </a></li><li><a href="/fr/support/solutions" aria-label="Base de connaissances"><span class="icon"></span></a></li></ul></nav></header>` +
		`<main><a href="https://x.example/">no</a></main>` +
		`<footer><a href="https://github.com/acme"><img src="gh.svg" alt="GitHub"></a><a href="https://x.com/acme"><svg><title>X</title></svg></a></footer></body></html>`))
	if page.Google != "" {
		t.Errorf("a meta tag in the body was read: %q", page.Google)
	}
	want := []portalAnchor{
		{portalHeader, "/support/home", "Start here", false},
		{portalHeader, "/fr/support/solutions", "Base de connaissances", false},
		{portalFooter, "https://github.com/acme", "GitHub", true},
		{portalFooter, "https://x.com/acme", "X", true},
	}
	if !reflect.DeepEqual(page.Anchors, want) {
		t.Errorf("anchors:\n got %+v\nwant %+v", page.Anchors, want)
	}
}

func TestPortalPageOfNamesTheOldPortalsPages(t *testing.T) {
	base, _ := url.Parse("https://acme.freshdesk.com")
	c := &client{base: base}
	for href, want := range map[string]string{
		"/support/home": "home", "/support/home?lang=fr": "home", "/fr/support/solutions": "solutions", "/pt-BR/support/solutions/123": "solutions",
		"https://acme.freshdesk.com/support/tickets/new": "tickets", "/support/discussions": "discussions", "https://support.acme.example/en/support/home": "home",
		"https://help.acme.example/": "", "mailto:help@acme.example": "", "/support": "", "javascript:alert(1)": "",
	} {
		if got := c.portalPageOf(href); got != want {
			t.Errorf("portalPageOf(%q) = %q, want %q", href, got, want)
		}
	}
}
