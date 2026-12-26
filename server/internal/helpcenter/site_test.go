package helpcenter

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// servedFont is how site.css names a font of static/fonts.
var servedFont = regexp.MustCompile(`url\("fonts/[a-z0-9-]+\.woff2"\)`)

// The help center is the customer's own site (#125): no template or style may name the product, and
// no page may carry an inline script or style. The one script a page may load is a channel type's own
// file (the chat), by address, only where the type asks for it, and the help center's own search script ({{.SuggestScript}}); the JSON-LD data block is no script a
// browser runs.
func TestTemplatesCarryNoBrandingScriptOrInlineStyle(t *testing.T) {
	check := func(path string, data []byte) {
		text := strings.ReplaceAll(strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(string(data), `<script src="{{.Script}}" defer></script>`, ""), `<script src="{{.SuggestScript}}" defer></script>`, "")), `<script type="application/ld+json">`, "")
		// site.css may name its own heading fonts, which the help center serves beside it; nothing else.
		if path == "static/site.css" {
			text = servedFont.ReplaceAllString(text, "")
		}
		for _, banned := range []string{"colliedesk", "hc labs", "powered by", "<script", "style=", "<style", "@import", "url("} {
			if strings.Contains(text, banned) {
				t.Errorf("%s holds %q", path, banned)
			}
		}
	}
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		check(path, data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The brand style sheet is generated from a theme, every font of it included.
	for font := range domain.ThemeFontStacks {
		theme := brandedTheme()
		theme.BodyFont, theme.HeadingFont = &font, &font
		check("brand style sheet with "+font, brandCSS(theme))
	}
	parsePages()
}

func TestAddresses(t *testing.T) {
	cases := []struct{ origin, domain, slug, want string }{
		{"https://desk.example.com/", "", "acme", "https://desk.example.com/help/acme"},
		{"https://app.example.com", "help.example.com", "acme", "https://acme.help.example.com/help"},
		{"http://127.0.0.1:8080", "help.test", "acme", "http://acme.help.test:8080/help"},
		// A slug that cannot be a host name stays on the path address.
		{"https://app.example.com", "help.example.com", "www", "https://app.example.com/help/www"},
	}
	for _, c := range cases {
		if got := URL(c.origin, c.domain, c.slug); got != c.want {
			t.Errorf("URL(%q, %q, %q) = %q, want %q", c.origin, c.domain, c.slug, got, c.want)
		}
	}
	if got := ArticleURL("https://d.example", "", "acme", "", 12, "réinitialiser-mot-de-passe"); got != "https://d.example/help/acme/a/12-r%C3%A9initialiser-mot-de-passe" {
		t.Errorf("ArticleURL = %q", got)
	}
	// An active custom domain wins over both other addresses, with the origin's scheme and port.
	for _, c := range []struct{ origin, domain, slug, custom, want string }{
		{"https://desk.example.com", "", "acme", "help.acme.example", "https://help.acme.example"},
		{"https://app.example.com", "help.example.com", "acme", "help.acme.example", "https://help.acme.example"},
		{"http://127.0.0.1:8080", "help.test", "www", "help.acme.test", "http://help.acme.test:8080"},
	} {
		if got := SiteURL(c.origin, c.domain, c.slug, c.custom); got != c.want {
			t.Errorf("SiteURL(%q, %q, %q, %q) = %q, want %q", c.origin, c.domain, c.slug, c.custom, got, c.want)
		}
	}
	if got := ArticleURL("https://d.example", "help.example.com", "acme", "help.acme.example", 3, "start"); got != "https://help.acme.example/a/3-start" {
		t.Errorf("ArticleURL with a custom domain = %q", got)
	}
	// A help center's own address: the primary's, /<handle> below it (on the primary's custom domain
	// when that is active), or its own custom domain once active. A trial reads no custom domain.
	for _, c := range []struct {
		site domain.HelpCenterSite
		want string
	}{
		{domain.HelpCenterSite{Slug: "acme"}, "https://app.example.com/help/acme"},
		{domain.HelpCenterSite{Slug: "acme", CustomHost: "help.acme.example"}, "https://help.acme.example"},
		{domain.HelpCenterSite{Slug: "acme", Handle: "printers"}, "https://app.example.com/help/acme/printers"},
		{domain.HelpCenterSite{Slug: "acme", Handle: "printers", PrimaryHost: "help.acme.example"}, "https://help.acme.example/printers"},
		{domain.HelpCenterSite{Slug: "acme", Handle: "printers", PrimaryHost: "help.acme.example", CustomHost: "printers.acme.example"}, "https://printers.acme.example"},
	} {
		if got := HelpCenterAddress("https://app.example.com", "", c.site); got != c.want {
			t.Errorf("HelpCenterAddress(%+v) = %q, want %q", c.site, got, c.want)
		}
	}
	if got := HelpCenterAddress("https://app.example.com", "help.example.com", domain.HelpCenterSite{Slug: "acme", Handle: "printers"}); got != "https://acme.help.example.com/help/printers" {
		t.Errorf("HelpCenterAddress on a workspace host = %q", got)
	}
	for host, want := range map[string]string{"acme.help.example.com": "acme", "ACME.help.example.com:443": "acme", "acme.help.example.com.": "acme",
		"app.help.example.com": "", "a.b.help.example.com": "", "help.example.com": "", "acme.example.com": "", "xn--abc.help.example.com": ""} {
		if got, _ := hostSlug(host, "help.example.com", "desk.example.com"); got != want {
			t.Errorf("hostSlug(%q) = %q, want %q", host, got, want)
		}
	}
	if _, ok := hostSlug("desk.example.com", "example.com", "desk.example.com"); ok {
		t.Error("the server's own host was taken for a help center")
	}
	for value, ok := range map[string]bool{"": true, "help.example.com": true, " Help.Example.com. ": true, "localhost": false, "a b.com": false, "-x.com": false} {
		if _, err := DomainFromEnv(func(string) string { return value }); (err == nil) != ok {
			t.Errorf("DomainFromEnv(%q) error = %v", value, err)
		}
	}
}

// Every link a visitor taps on a phone is at least 44 px tall (2.75rem).
func TestTouchTargetsAreAtLeast44Pixels(t *testing.T) {
	style, err := files.ReadFile("static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, selector := range []string{".brand {", ".crumbs a {", ".crumbs-fold summary {", ".card-tab a {", ".card-list a {", ".chips a {", ".card-more {", ".index-rail a {", ".contents-list a {", ".result-title {", ".foot a {", ".pager a {", ".meta a {", ".site-link {"} {
		start := strings.Index(string(style), selector)
		if start < 0 {
			t.Errorf("no rule %s", selector)
			continue
		}
		rule := string(style[start:])
		rule = rule[:strings.Index(rule, "}")]
		if !strings.Contains(rule, "min-height: 2.75rem") {
			t.Errorf("%s} has no min-height: 2.75rem", rule)
		}
	}
}
