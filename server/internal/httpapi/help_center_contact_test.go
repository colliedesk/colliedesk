package httpapi_test

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A search that finds nothing offers the team's contact link under "No results": a mailto: link starts
// an email about the words searched for, a contact page opens as it is, and with no contact link set up
// there is no block. The link reads "Contact us" in the page's language, never the workspace's name,
// which readers of the help center may not know. Every page with the header, a missing one included, keeps the contact link in its
// footer.
func TestASearchWithNoResultsOffersTheTeamsContactLink(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Contact Desk", "admin@contact.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Contact help", true)
	collection := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Reset your password", "status": "published", "body_md": "Open Settings."})
	base := "/help/" + slug
	words := `refund & "café" order`
	empty := base + "/search?q=" + url.QueryEscape(words)
	read := func(path string, status int) string {
		t.Helper()
		page := visit(site, path, "192.0.2.160")
		if page.Code != status {
			t.Fatalf("%s status=%d, want %d", path, page.Code, status)
		}
		return html.UnescapeString(page.Body.String())
	}

	// Nothing set up: no block.
	if body := read(empty, http.StatusOK); strings.Contains(body, "search-contact") {
		t.Fatalf("an empty search offers a contact that is not set up:\n%s", body)
	}

	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_url": "mailto:help@contact.example", "custom_css": nil}, admin, http.StatusOK, nil)
	body := read(empty, http.StatusOK)
	for _, want := range []string{
		`<section class="search-contact" aria-labelledby="search-contact-title">`,
		`<h2 id="search-contact-title" class="search-contact-title">Can’t find it?</h2>`,
		`<a class="search-contact-link" href="mailto:help@contact.example?subject=Can%E2%80%99t%20find%3A%20refund%20%26%20%22caf%C3%A9%22%20order">Contact us</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty search lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(searchContactLink(body), "Contact Desk") {
		t.Errorf("the empty-search link names the workspace: %s", searchContactLink(body))
	}
	// A search with results needs no block.
	if body := read(base+"/search?q=password", http.StatusOK); strings.Contains(body, "search-contact") {
		t.Fatalf("a search with results offers the contact block:\n%s", body)
	}

	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_url": "https://contact.example/support", "custom_css": nil}, admin, http.StatusOK, nil)
	if body := read(empty, http.StatusOK); !strings.Contains(body, `<a class="search-contact-link" href="https://contact.example/support">Contact us</a>`) {
		t.Fatalf("empty search lacks the contact page:\n%s", body)
	}
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "de", "visible": true}}}, admin, http.StatusOK, nil)
	if body := read(base+"/de/search?q="+url.QueryEscape(words), http.StatusOK); !strings.Contains(body, `<a class="search-contact-link" href="https://contact.example/support">Kontakt</a>`) {
		t.Fatalf("German empty search lacks its contact link:\n%s", searchContactLink(body))
	}

	// The footer of every page carries the contact link.
	for _, page := range []struct {
		path   string
		status int
	}{{base, http.StatusOK}, {base + "/c/guides", http.StatusOK}, {base + "/a/1-reset-your-password", http.StatusOK},
		{empty, http.StatusOK}, {base + "/a/99-gone", http.StatusNotFound}} {
		if body := read(page.path, page.status); !strings.Contains(body, `<a href="https://contact.example/support">Contact us</a>`) {
			t.Errorf("%s has no contact link in its footer:\n%s", page.path, body)
		}
	}
}

// searchContactLink is the empty-search contact anchor of body, "" when it has none.
func searchContactLink(body string) string {
	start := strings.Index(body, `<a class="search-contact-link"`)
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</a>")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end+len("</a>")]
}
