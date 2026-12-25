package helpcenter

import (
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// The files for bots and caches, and the request pages, never read as a signed-in visitor: an article
// kept for signed-in customers never reaches sitemap.xml, llms.txt, robots.txt or a .md copy.
func TestTheFilesForBotsNeverReadAsASignedInVisitor(t *testing.T) {
	for _, sub := range []string{"/robots.txt", "/sitemap.xml", "/llms.txt", "/a/12-setup.md", "/requests", "/requests/new", stylePath + "site.css"} {
		if signedInPage(sub) {
			t.Errorf("%s is read as a signed-in visitor", sub)
		}
	}
	for _, sub := range []string{"/", "/search", suggestPath, "/a/12-setup", "/a/12-setup/print", "/c/billing", "/images/x", "/media/x", filesPath + "x", "/support/solutions/articles/1"} {
		if !signedInPage(sub) {
			t.Errorf("%s is not read as a signed-in visitor", sub)
		}
	}
}

// A sign-in link leads back only to a page of the same help center: never to another site, a request
// page, a file for bots or anything that is not a path.
func TestASignInLinkLeadsBackOnlyToAPageOfItsHelpCenter(t *testing.T) {
	onPath := view{base: "/help/acme", site: domain.HelpCenterSite{Languages: []string{"fr"}}}
	onHost := view{}
	for _, c := range []struct {
		v           view
		value, want string
	}{
		{onPath, "/help/acme/a/12-setup", "/a/12-setup"},
		{onPath, "/help/acme/fr/a/12-reglage", "/fr/a/12-reglage"},
		{onPath, "/help/acme/c/billing/plans", "/c/billing/plans"},
		{onPath, "/help/acme/support/solutions/articles/7401-member-pricing", "/support/solutions/articles/7401-member-pricing"},
		{onHost, "/a/12-setup", "/a/12-setup"},
		{onHost, "/a/12-%C3%A9t%C3%A9", "/a/12-%C3%A9t%C3%A9"},
		{onPath, "/help/acme/second/a/1-x", ""},
		{onPath, "/help/acme/de/a/1-x", ""},
		{onPath, "/help/acmeother/a/1-x", ""},
		{onPath, "/help/other/a/12-setup", ""},
		{onPath, "/a/12-setup", ""},
		{onPath, "/help/acme/a/%2e%2e/%2e%2e/x", ""},
		{onHost, "/a/%2E%2E/requests", ""},
		{onHost, "/a/%2f%2fevil.example", ""},
		{onHost, "//evil.example/a/1", ""},
		{onHost, "https://evil.example/", ""},
		{onHost, "/a/1?x=https://evil.example", ""},
		{onHost, "/a/../requests", ""},
		{onHost, "/requests/new", ""},
		{onHost, "/sitemap.xml", ""},
		{onHost, "/a/12-setup.md", ""},
		{onHost, "/a/\\evil", ""},
		{onHost, "", ""},
		{onHost, "/" + string(make([]byte, 600)), ""},
	} {
		if got := returnPath(c.v, c.value); got != c.want {
			t.Errorf("returnPath(%q, %q) = %q, want %q", c.v.base, c.value, got, c.want)
		}
	}
}
