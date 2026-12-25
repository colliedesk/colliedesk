package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type themeLinksView struct {
	HeaderLinks []map[string]string `json:"header_links"`
	FooterLinks []map[string]string `json:"footer_links"`
	SocialLinks map[string]*string  `json:"social_links"`
}

func siteLinks(header, footer int) ([]map[string]any, []map[string]any) {
	var h, f []map[string]any
	for i := range header {
		h = append(h, map[string]any{"label": fmt.Sprintf("Head %d", i+1), "url": fmt.Sprintf("https://acme.example/head-%d", i+1)})
	}
	for i := range footer {
		f = append(f, map[string]any{"label": fmt.Sprintf("Foot %d", i+1), "url": fmt.Sprintf("https://acme.example/foot-%d", i+1)})
	}
	return h, f
}

// An admin sets header, footer and social links; a save that leaves them out keeps them (a page or an
// agent written before they existed cannot remove them), and null or [] removes them.
func TestHelpCenterThemeSiteLinksRoundTripAndKeepWhenLeftOut(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Links Trip", "admin@links-trip.example.com")

	var before themeLinksView
	kbCall(t, api, http.MethodGet, themePath, nil, admin, http.StatusOK, &before)
	if before.HeaderLinks == nil || len(before.HeaderLinks) != 0 || before.FooterLinks == nil || len(before.FooterLinks) != 0 || len(before.SocialLinks) != 6 || before.SocialLinks["x"] != nil {
		t.Fatalf("default links = %+v", before)
	}
	header, footer := siteLinks(5, 10)
	header[0]["label"] = "  Pricing  "
	body := map[string]any{"custom_css": "", "header_links": header, "footer_links": footer,
		"social_links": map[string]any{"x": "https://twitter.com/acme", "linkedin": "https://www.linkedin.com/company/acme", "github": " "}}
	var saved themeLinksView
	kbCall(t, api, http.MethodPut, themePath, body, admin, http.StatusOK, &saved)
	if len(saved.HeaderLinks) != 5 || saved.HeaderLinks[0]["label"] != "Pricing" || len(saved.FooterLinks) != 10 ||
		saved.FooterLinks[9]["url"] != "https://acme.example/foot-10" || *saved.SocialLinks["x"] != "https://twitter.com/acme" || saved.SocialLinks["github"] != nil {
		t.Fatalf("saved links = %+v", saved)
	}

	var kept themeLinksView
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "logo_alt": "Acme"}, admin, http.StatusOK, &kept)
	if len(kept.HeaderLinks) != 5 || len(kept.FooterLinks) != 10 || kept.SocialLinks["linkedin"] == nil {
		t.Fatalf("a save without the links removed them: %+v", kept)
	}

	var cleared themeLinksView
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "header_links": nil, "footer_links": []any{}, "social_links": nil}, admin, http.StatusOK, &cleared)
	if len(cleared.HeaderLinks) != 0 || cleared.HeaderLinks == nil || len(cleared.FooterLinks) != 0 || cleared.SocialLinks["x"] != nil || cleared.SocialLinks["linkedin"] != nil {
		t.Fatalf("cleared links = %+v", cleared)
	}
}

// A link the pages cannot show safely is refused with a field error naming it, and nothing is saved.
func TestHelpCenterThemeRefusesABadSiteLinkByField(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Links Refused", "admin@links-refused.example.com")
	header, footer := siteLinks(1, 1)
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "header_links": header}, admin, http.StatusOK, nil)

	six, eleven := siteLinks(6, 11)
	long := strings.Repeat("a", 41)
	for _, c := range []struct {
		name  string
		body  map[string]any
		field string
	}{
		{"javascript", map[string]any{"header_links": []any{map[string]any{"label": "Run", "url": "javascript:alert(1)"}}}, "header_links.0.url"},
		{"http", map[string]any{"footer_links": append(footer, map[string]any{"label": "Old", "url": "http://acme.example/"})}, "footer_links.1.url"},
		{"mailto", map[string]any{"header_links": []any{map[string]any{"label": "Mail", "url": "mailto:help@acme.example"}}}, "header_links.0.url"},
		{"empty label", map[string]any{"header_links": []any{map[string]any{"label": "  ", "url": "https://acme.example/"}}}, "header_links.0.label"},
		{"long label", map[string]any{"footer_links": []any{map[string]any{"label": long, "url": "https://acme.example/"}}}, "footer_links.0.label"},
		{"control character", map[string]any{"header_links": []any{map[string]any{"label": "Tab\x07", "url": "https://acme.example/"}}}, "header_links.0.label"},
		{"sixth header link", map[string]any{"header_links": six}, "header_links"},
		{"eleventh footer link", map[string]any{"footer_links": eleven}, "footer_links"},
		{"social on another host", map[string]any{"social_links": map[string]any{"x": "https://example.com/acme"}}, "social_links.x"},
		{"social over http", map[string]any{"social_links": map[string]any{"youtube": "http://youtube.com/acme"}}, "social_links.youtube"},
		// A host that only ends with the network's name is someone else's site.
		{"social on a look-alike host", map[string]any{"social_links": map[string]any{"github": "https://notgithub.com/acme"}}, "social_links.github"},
		{"x on a look-alike host", map[string]any{"social_links": map[string]any{"x": "https://evilx.com/acme"}}, "social_links.x"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.body["custom_css"] = ""
			// A body that breaks the contract's own limits is sent unvalidated, as an old or careless client would.
			response := request(t, api, http.MethodPut, themePath, c.body, admin, nil)
			if response.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			refused := themeRefused(t, response.Body, "validation_failed")
			if refused.Error.Fields[c.field] == "" {
				t.Fatalf("fields = %v, want %s", refused.Error.Fields, c.field)
			}
			checked := request(t, api, http.MethodPost, themePath+"/check", c.body, admin, nil)
			if checked.Code != http.StatusUnprocessableEntity || themeRefused(t, checked.Body, "validation_failed").Error.Fields[c.field] == "" {
				t.Fatalf("check status=%d body=%s", checked.Code, checked.Body.String())
			}
		})
	}
	refused := themeRefused(t, request(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "social_links": map[string]any{"x": "https://example.com/acme"}}, admin, nil).Body, "validation_failed")
	if refused.Error.Fields["social_links.x"] != "An X address is on x.com or twitter.com." {
		t.Fatalf("social message = %q", refused.Error.Fields["social_links.x"])
	}
	// A subdomain of the network's host is the network's.
	kbCall(t, api, http.MethodPost, themePath+"/check", map[string]any{"social_links": map[string]any{"github": "https://www.github.com/acme", "x": "https://mobile.twitter.com/acme"}}, admin, http.StatusOK, nil)
	// A link or a social object of the wrong shape is a 400 that names the field and says how to fix it,
	// on the save, the check and the preview alike.
	linkShape := "header_links: each link is an object of label and url, both text."
	footerShape := "footer_links: each link is an object of label and url, both text."
	socialShape := "social_links: an object of x, linkedin, facebook, youtube, github and instagram, each an https address or null."
	for _, c := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"social_links": map[string]any{"mastodon": "https://mastodon.social/@acme"}}, socialShape},
		{map[string]any{"social_links": map[string]any{"x": 5}}, socialShape},
		{map[string]any{"header_links": []any{map[string]any{"label": "A", "url": "https://acme.example/", "target": "_blank"}}}, linkShape},
		{map[string]any{"header_links": "https://acme.example/"}, linkShape},
		{map[string]any{"footer_links": []any{map[string]any{"label": 7, "url": "https://acme.example/"}}}, footerShape},
	} {
		c.body["custom_css"] = ""
		for _, call := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPut, themePath, c.body},
			{http.MethodPost, themePath + "/check", c.body},
			{http.MethodPost, previewPath, map[string]any{"page": "home", "theme": c.body}},
		} {
			response := request(t, api, call.method, call.path, call.body, admin, nil)
			var refused struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &refused) != nil ||
				refused.Error.Code != "invalid_request" || refused.Error.Message != c.want {
				t.Errorf("%s %s %v: status=%d body=%s, want 400 %q", call.method, call.path, c.body, response.Code, response.Body.String(), c.want)
			}
		}
	}
	var after themeLinksView
	kbCall(t, api, http.MethodGet, themePath, nil, admin, http.StatusOK, &after)
	if len(after.HeaderLinks) != 1 || after.HeaderLinks[0]["label"] != "Head 1" || len(after.FooterLinks) != 0 {
		t.Fatalf("links after refusals = %+v", after)
	}
}

// Each help center has its own links, and another workspace neither sees nor changes them.
func TestHelpCenterSiteLinksStayInTheirHelpCenterAndWorkspace(t *testing.T) {
	api, service := testAPI(t)
	alpha := createSession(t, api, service, "Links Alpha", "admin@links-alpha.example.com")
	beta := createSession(t, api, service, "Links Beta", "admin@links-beta.example.com")
	hardware := createHelpCenter(t, api, alpha, "Hardware", "hardware")
	on := "?help_center_id=" + hardware.ID

	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "header_links": []any{map[string]any{"label": "Primary", "url": "https://alpha.example/"}}}, alpha, http.StatusOK, nil)
	kbCall(t, api, http.MethodPut, themePath+on, map[string]any{"custom_css": "", "footer_links": []any{map[string]any{"label": "Hardware", "url": "https://alpha.example/hw"}},
		"social_links": map[string]any{"github": "https://github.com/alpha"}}, alpha, http.StatusOK, nil)

	var primary, second themeLinksView
	kbCall(t, api, http.MethodGet, themePath, nil, alpha, http.StatusOK, &primary)
	kbCall(t, api, http.MethodGet, themePath+on, nil, alpha, http.StatusOK, &second)
	if len(primary.HeaderLinks) != 1 || len(primary.FooterLinks) != 0 || primary.SocialLinks["github"] != nil {
		t.Fatalf("primary links = %+v", primary)
	}
	if len(second.HeaderLinks) != 0 || len(second.FooterLinks) != 1 || second.SocialLinks["github"] == nil {
		t.Fatalf("hardware links = %+v", second)
	}

	var seen themeLinksView
	kbCall(t, api, http.MethodGet, themePath, nil, beta, http.StatusOK, &seen)
	if len(seen.HeaderLinks) != 0 || len(seen.FooterLinks) != 0 || seen.SocialLinks["github"] != nil {
		t.Fatalf("beta sees %+v", seen)
	}
	kbCall(t, api, http.MethodGet, themePath+on, nil, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPut, themePath+on, map[string]any{"custom_css": "", "footer_links": nil}, beta, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "header_links": nil}, beta, http.StatusOK, nil)
	kbCall(t, api, http.MethodGet, themePath, nil, alpha, http.StatusOK, &primary)
	kbCall(t, api, http.MethodGet, themePath+on, nil, alpha, http.StatusOK, &second)
	if len(primary.HeaderLinks) != 1 || len(second.FooterLinks) != 1 {
		t.Fatalf("beta's saves changed alpha: primary %+v, hardware %+v", primary, second)
	}
}

// Every page of the help center shows the links that are set, in order, server rendered with no
// script; with none set, no element of them is there. The page's ETag changes with the links.
func TestEveryHelpCenterPageShowsTheSiteLinksThatAreSet(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Links Pages", "admin@links-pages.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Links help", true)
	guides := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	kbArticle(t, api, admin, map[string]any{"collection_id": guides.ID, "title": "Reset your password", "status": "published", "body_md": "Open Settings."})
	base := "/help/" + slug
	pages := []struct {
		name, path string
		status     int
	}{
		{"home", base, http.StatusOK},
		{"collection", base + "/c/guides", http.StatusOK},
		{"article", base + "/a/1-reset-your-password", http.StatusOK},
		{"search", base + "/search?q=nothing+matches+this", http.StatusOK},
		{"not found", base + "/a/99-gone", http.StatusNotFound},
	}
	none := []string{"foot-links", "foot-social", "masthead-tabs", "Pricing"}
	before := map[string]*httptest.ResponseRecorder{}
	for _, page := range pages {
		response := visit(site, page.path, "192.0.2.160")
		wantPage(t, response, page.status, nil, none)
		before[page.name] = response
	}

	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "",
		"header_links": []any{map[string]any{"label": "Pricing", "url": "https://acme.example/pricing"}, map[string]any{"label": "Status <page> & co", "url": "https://status.acme.example/?a=1&b=2"}},
		"footer_links": []any{map[string]any{"label": "Blog", "url": "https://acme.example/blog"}},
		"social_links": map[string]any{"instagram": "https://instagram.com/acme", "x": "https://x.com/acme"}}, admin, http.StatusOK, nil)

	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			response := visit(site, page.path, "192.0.2.160")
			wantPage(t, response, page.status, []string{
				// The header links follow Home and Solutions in the tab row under the header's first row.
				`<div class="wrap masthead-tabs">`,
				`<li><a href="https://acme.example/pricing">Pricing</a></li><li><a href="https://status.acme.example/?a=1&amp;b=2">Status &lt;page&gt; &amp; co</a></li></ul></nav>`,
				`<div class="wrap"><ul class="foot-links"><li><a href="https://acme.example/blog">Blog</a></li></ul></div>`,
				`<ul class="foot-social"><li><a href="https://x.com/acme" aria-label="X"><svg aria-hidden="true" focusable="false" viewBox="0 0 24 24"`,
				`<li><a href="https://instagram.com/acme" aria-label="Instagram"><svg aria-hidden="true"`,
			}, nil)
			body := response.Body.String()
			if strings.Index(body, `aria-label="X"`) > strings.Index(body, `aria-label="Instagram"`) {
				t.Errorf("the social icons are not in the fixed order X … Instagram")
			}
			if strings.Count(body, "<script") != strings.Count(before[page.name].Body.String(), "<script") {
				t.Errorf("the links added a script element")
			}
			if got, was := response.Header().Get("Content-Security-Policy"), before[page.name].Header().Get("Content-Security-Policy"); got != was {
				t.Errorf("Content-Security-Policy = %q, was %q", got, was)
			}
			if etag := response.Header().Get("ETag"); etag != "" && etag == before[page.name].Header().Get("ETag") {
				t.Errorf("the ETag %s did not change with the links", etag)
			}
		})
	}
}

// The preview shows the saved links when the candidate leaves them out, and the candidate's when it
// names them, as a save of the same body would.
func TestHelpCenterThemePreviewShowsTheLinksASaveWould(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Links Preview", "admin@links-preview.example.com")
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "", "footer_links": []any{map[string]any{"label": "Saved blog", "url": "https://acme.example/blog"}}}, admin, http.StatusOK, nil)

	type preview struct {
		HTML string `json:"html"`
	}
	var left, named preview
	kbCall(t, api, http.MethodPost, previewPath, map[string]any{"page": "home", "theme": map[string]any{}}, admin, http.StatusOK, &left)
	if !strings.Contains(left.HTML, ">Saved blog</a>") {
		t.Fatalf("a preview leaving footer_links out does not show the saved link")
	}
	kbCall(t, api, http.MethodPost, previewPath, map[string]any{"page": "home", "theme": map[string]any{"footer_links": []any{},
		"header_links": []any{map[string]any{"label": "Candidate", "url": "https://acme.example/new"}}}}, admin, http.StatusOK, &named)
	if strings.Contains(named.HTML, "Saved blog") || !strings.Contains(named.HTML, ">Candidate</a>") {
		t.Fatalf("a preview naming the links shows the saved ones or not its own")
	}
}

// The export carries the primary help center's links.
func TestTheExportCarriesTheHelpCenterSiteLinks(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Links Export", "admin@links-export.example.com")
	kbCall(t, api, http.MethodPut, themePath, map[string]any{"custom_css": "",
		"header_links": []any{map[string]any{"label": "Pricing", "url": "https://acme.example/pricing"}},
		"social_links": map[string]any{"facebook": "https://www.facebook.com/acme"}}, admin, http.StatusOK, nil)
	center, _ := exportedHelpCenter(t, api, admin)
	header, _ := center["header_links"].([]any)
	footer, isList := center["footer_links"].([]any)
	social, _ := center["social_links"].(map[string]any)
	if len(header) != 1 || header[0].(map[string]any)["url"] != "https://acme.example/pricing" || !isList || len(footer) != 0 ||
		social["facebook"] != "https://www.facebook.com/acme" || social["x"] != nil {
		t.Fatalf("help-center.ndjson links = %v %v %v", center["header_links"], center["footer_links"], center["social_links"])
	}
}
