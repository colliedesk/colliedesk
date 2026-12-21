package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

// signedInFixture is a workspace whose help center takes requests, with a public article, one kept for
// signed-in customers (with an image and a file), an everyone article in a collection kept for signed-in
// customers, and one kept for signed-in customers in a collection for help chat (so agents only).
type signedInFixture struct {
	api, site       http.Handler
	pool            *pgxpool.Pool
	admin, base     string
	plainPage       string
	kept            kbKeptArticle
	member, mixed   kbArticleView
	members         kbCollectionView
	memberPage      string
	relay           *recordingRelay
	secrets, never  []string
	sessionClient   string
	workspaceDomain string
}

func signedInAPI(t *testing.T) (http.Handler, *auth.Service, *pgxpool.Pool) {
	t.Helper()
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.Attachments = storage; mailingConfig(config) })
	return api, service, pool
}

func newSignedInFixture(t *testing.T, api http.Handler, service *auth.Service, pool *pgxpool.Pool, name, email, word string) signedInFixture {
	t.Helper()
	f := signedInFixture{api: api, site: helpCenterSite(api), pool: pool, relay: &recordingRelay{}}
	f.admin = createSession(t, api, service, name, email)
	f.base = "/help/" + workspaceSlug(t, api, f.admin)
	turnRequestsOn(t, api, f.admin)
	guides := kbCollection(t, api, f.admin, map[string]any{"name": "Guides"})
	plain := kbArticle(t, api, f.admin, map[string]any{"collection_id": guides.ID, "title": "Change your password", "status": "published", "body_md": "Open settings."})
	f.plainPage = fmt.Sprintf("%s/a/%d-%s", f.base, plain.Number, plain.Slug)
	f.kept = publishKeptArticle(t, api, f.admin, f.base, guides.ID, "signed_in", "Member pricing", "okapi"+word, 1)
	f.members = kbCollection(t, api, f.admin, map[string]any{"name": "Members " + word, "visibility": "signed_in"})
	f.member = kbArticle(t, api, f.admin, map[string]any{"collection_id": f.members.ID, "title": "Member onboarding", "status": "published", "body_md": "tapir" + word})
	f.memberPage = fmt.Sprintf("%s/a/%d-%s", f.base, f.member.Number, f.member.Slug)
	chat := kbCollection(t, api, f.admin, map[string]any{"name": "Chat shelf", "visibility": "help_chat"})
	f.mixed = kbArticle(t, api, f.admin, map[string]any{"collection_id": chat.ID, "title": "Mixed note", "status": "published", "body_md": "lynx" + word, "visibility": "signed_in"})
	f.secrets = []string{"okapi" + word, "tapir" + word, "Member pricing", "Member onboarding", "Members " + word, f.kept.fileID, f.kept.image}
	f.never = []string{"lynx" + word, "Mixed note"}
	return f
}

// signIn sends a request from address and confirms it from its email, which signs the browser in to My
// requests: the session cookie.
func (f signedInFixture) signIn(t *testing.T, address, client string) *http.Cookie {
	t.Helper()
	fields := map[string]string{"email": address, "subject": "Question about pricing", "description": "Which plan fits?"}
	wantSeeOther(t, postRequest(f.site, f.base+"/requests/new", fields, nil, testOrigin, client), f.base+"/requests/sent")
	mails := sendRequestEmails(t, f.pool, f.relay)
	if len(mails) != 1 {
		t.Fatalf("emails = %d, want 1", len(mails))
	}
	confirmed := postPage(f.site, linkPath(t, mails[0]), url.Values{}, testOrigin, client)
	if confirmed.Code != http.StatusSeeOther {
		t.Fatalf("confirm: %d %s", confirmed.Code, confirmed.Body.String())
	}
	return cookieOf(t, confirmed)
}

// visitAs loads a help center address with the session cookie (nil for none) and headers.
func visitAs(site http.Handler, path, client string, cookie *http.Cookie, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr, req.Host = client+":4242", testOriginHost
	for index := 0; index+1 < len(header); index += 2 {
		req.Header.Set(header[index], header[index+1])
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serve(site, req)
}

func wantPrivate(t *testing.T, response *httptest.ResponseRecorder, path string) {
	t.Helper()
	header := response.Result().Header
	if header.Get("Cache-Control") != "private, no-store" || header.Get("ETag") != "" || header.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("GET %s as a signed-in visitor: Cache-Control=%q ETag=%q X-Robots-Tag=%q, want private, no-store, none, noindex",
			path, header.Get("Cache-Control"), header.Get("ETag"), header.Get("X-Robots-Tag"))
	}
}

// An article or a collection kept for signed-in customers never reaches a visitor who did not sign in,
// nor a public address anyone may read: no page, list, search, suggestion, related list, sitemap.xml,
// llms.txt, .md copy, structured data, image, file or vote, and its address is the same 404 as a missing
// one, with the same sign-in box. Signed in, the customer reads it everywhere a person reads, each answer
// private and never stored; sitemap.xml, llms.txt and the .md copy still leave it out, and signed_in with
// help_chat stays agents only. Signed out, it is gone again.
func TestSignedInArticleNeverReachesAPublicAddress(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Signed Alpha", "admin@signed-alpha.example.com", "word")
	site, base, client := f.site, f.base, "192.0.2.160"
	all := append(append([]string{}, f.secrets...), f.never...)
	anonymous := []string{base, base + "/c/guides", base + "/c/", f.plainPage, f.plainPage + ".md", base + "/sitemap.xml", base + "/llms.txt",
		base + "/search?q=okapiword", base + "/search?q=tapirword", base + "/search?q=member", base + "/search/suggest?q=member"}
	for _, path := range anonymous {
		response := visit(site, path, client)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, response.Code)
		}
		body := response.Body.String()
		for _, secret := range all {
			if strings.Contains(body, secret) && !(strings.Contains(path, "q=") && strings.Contains(strings.ToLower(path), strings.ToLower(secret))) {
				t.Errorf("GET %s shows %q to a visitor who did not sign in", path, secret)
			}
		}
	}
	missingPath := fmt.Sprintf("%s/a/%d-gone", base, f.mixed.Number+100)
	missing := visit(site, missingPath, client)
	wantPage(t, missing, http.StatusNotFound, []string{"Is this page for signed-in customers?", `name="return_path" value="` + missingPath + `"`,
		`action="` + base + `/requests"`}, nil)
	for _, path := range []string{f.kept.page, f.memberPage, fmt.Sprintf("%s/a/%d-%s", base, f.mixed.Number, f.mixed.Slug)} {
		response := visit(site, path, client)
		if response.Code != http.StatusNotFound || strings.ReplaceAll(response.Body.String(), path, missingPath) != missing.Body.String() {
			t.Errorf("GET %s = %d, want the 404 of a missing article with its sign-in box; body=%s", path, response.Code, response.Body.String())
		}
	}
	if response := visit(site, f.kept.page+".md", client); response.Code != http.StatusNotFound {
		t.Errorf("the .md copy of a signed-in article = %d, want 404", response.Code)
	}
	for _, path := range []string{f.kept.image, f.kept.file, base + "/c/members-word"} {
		if response := visit(site, path, client); response.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, response.Code)
		}
	}
	if response := postVote(site, f.kept.page+"/vote", url.Values{"helpful": {"yes"}}, testOrigin, "192.0.2.161"); response.Code != http.StatusNotFound {
		t.Errorf("an anonymous vote on a signed-in article = %d, want 404", response.Code)
	}
	plainTag := visit(site, f.plainPage, client).Header().Get("ETag")

	cookie := f.signIn(t, "jane@example.com", client)
	for _, c := range []struct {
		path  string
		holds []string
	}{
		{f.kept.page, []string{"okapiword", "Signed-in customers", "sheet.pdf"}},
		{f.memberPage, []string{"tapirword"}},
		{base, []string{"Members word"}},
		{base + "/c/guides", []string{"Member pricing"}},
		{base + "/search?q=okapiword", []string{"Member pricing", "Signed-in customers"}},
		{base + "/search/suggest?q=member", []string{"Member"}},
		{f.plainPage, []string{"Change your password"}},
	} {
		response := visitAs(site, c.path, client, cookie, "If-None-Match", plainTag)
		wantPage(t, response, http.StatusOK, c.holds, f.never)
		wantPrivate(t, response, c.path)
		if strings.Contains(response.Body.String(), "application/ld+json") || strings.Contains(response.Body.String(), `property="og:`) {
			t.Errorf("GET %s as a signed-in visitor has structured data or Open Graph tags", c.path)
		}
	}
	for _, path := range []string{f.kept.image, f.kept.file} {
		response := visitAs(site, path, client, cookie)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s signed in = %d", path, response.Code)
		}
		wantPrivate(t, response, path)
	}
	for _, path := range []string{base + "/sitemap.xml", base + "/llms.txt", f.plainPage + ".md"} {
		wantPage(t, visitAs(site, path, client, cookie), http.StatusOK, nil, all)
	}
	if response := visitAs(site, f.kept.page+".md", client, cookie); response.Code != http.StatusNotFound {
		t.Errorf("the .md copy of a signed-in article for a signed-in visitor = %d, want 404", response.Code)
	}
	if response := visitAs(site, fmt.Sprintf("%s/a/%d-%s", base, f.mixed.Number, f.mixed.Slug), client, cookie); response.Code != http.StatusNotFound {
		t.Errorf("signed_in in a help chat collection = %d for a signed-in visitor, want 404 (agents only)", response.Code)
	}
	if response := postVote(site, f.kept.page+"/vote", url.Values{"helpful": {"yes"}}, testOrigin, client, cookie); response.Code != http.StatusSeeOther {
		t.Errorf("a signed-in vote on a signed-in article = %d, want 303", response.Code)
	}

	wantSeeOther(t, postPage(site, base+"/requests/sign-out", url.Values{}, testOrigin, client, cookie), base+"/requests")
	if response := visitAs(site, f.kept.page, client, cookie); response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "okapiword") {
		t.Errorf("after signing out the signed-in article = %d", response.Code)
	}
}

// A session of one workspace's help center, or of another help center, never reads what another keeps
// for its signed-in customers, whatever cookie name carries it. With Customer requests off nobody reads
// it, the old session included, and the article and the collection say why.
func TestSignedInSessionOfAnotherWorkspaceOrWithRequestsOffReadsNothing(t *testing.T) {
	api, service, pool := signedInAPI(t)
	a := newSignedInFixture(t, api, service, pool, "Signed Alpha", "admin@signed-alpha.example.com", "alpha")
	b := newSignedInFixture(t, api, service, pool, "Signed Bravo", "admin@signed-bravo.example.com", "bravo")
	cookieA := a.signIn(t, "jane@example.com", "192.0.2.170")
	cookieB := b.signIn(t, "jane@example.com", "192.0.2.171")
	wantPage(t, visitAs(b.site, b.kept.page, "192.0.2.171", cookieB), http.StatusOK, []string{"okapibravo"}, nil)
	forged := &http.Cookie{Name: cookieB.Name, Value: cookieA.Value}
	if response := visitAs(b.site, b.kept.page, "192.0.2.172", forged); response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "okapibravo") {
		t.Errorf("workspace A's session under B's cookie name opens B's signed-in article: %d", response.Code)
	}
	if response := visitAs(a.site, b.kept.page, "192.0.2.172", cookieA); response.Code != http.StatusNotFound {
		t.Errorf("workspace A's session opens B's signed-in article: %d", response.Code)
	}

	kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Alpha help", "locale": "en", "request_form": false}, a.admin, http.StatusOK, nil)
	if response := visitAs(a.site, a.kept.page, "192.0.2.170", cookieA); response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "okapialpha") {
		t.Errorf("with Customer requests off the signed-in article = %d for the old session", response.Code)
	}
	if strings.Contains(visit(a.site, a.base+"/a/999999-gone", "192.0.2.173").Body.String(), "signed-in customers?") {
		t.Error("with Customer requests off a missing page still offers to sign in")
	}
	var article struct {
		VisibilityWarning *string `json:"visibility_warning"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+a.kept.article.ID, nil, a.admin, http.StatusOK, &article)
	if article.VisibilityWarning == nil || *article.VisibilityWarning != "Nobody can sign in to Alpha help yet: turn on Customer requests." {
		t.Errorf("article visibility_warning = %v, want why nobody can read it", article.VisibilityWarning)
	}
	var collections struct {
		Items []struct {
			ID                            string  `json:"id"`
			VisibilityWarning             *string `json:"visibility_warning"`
			VisibilityWarningHelpCenterID *string `json:"visibility_warning_help_center_id"`
		} `json:"items"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/collections", nil, a.admin, http.StatusOK, &collections)
	for _, item := range collections.Items {
		if item.ID == a.members.ID && (item.VisibilityWarning == nil || item.VisibilityWarningHelpCenterID == nil) {
			t.Errorf("collection visibility_warning = %v, help center %v with Customer requests off", item.VisibilityWarning, item.VisibilityWarningHelpCenterID)
		}
		if item.ID != a.members.ID && item.VisibilityWarning != nil {
			t.Errorf("collection %s warns %q", item.ID, *item.VisibilityWarning)
		}
	}
	var list struct {
		Items []struct {
			ID                string  `json:"id"`
			VisibilityWarning *string `json:"visibility_warning"`
		} `json:"items"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles?visibility=signed_in", nil, a.admin, http.StatusOK, &list)
	if len(list.Items) != 2 {
		t.Fatalf("visibility=signed_in lists %d articles, want 2 (own and through its collection)", len(list.Items))
	}
	for _, item := range list.Items {
		if item.VisibilityWarning == nil {
			t.Errorf("list item %s has no visibility_warning with Customer requests off", item.ID)
		}
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles?visibility=signed_in", nil, b.admin, http.StatusOK, &list)
	for _, item := range list.Items {
		if item.VisibilityWarning != nil {
			t.Errorf("workspace B, Customer requests on: list item %s warns %q", item.ID, *item.VisibilityWarning)
		}
		if item.ID == a.kept.article.ID || item.ID == a.member.ID {
			t.Errorf("workspace B lists workspace A's article %s", item.ID)
		}
	}
}

// A sign-in link asked from a missing page's box leads back to that page once used; one asked with an
// address of another site, or none, leads to My requests.
func TestSignInReturnsToTheArticle(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Signed Return", "admin@signed-return.example.com", "back")
	kept := strings.TrimPrefix(f.kept.page, f.base)
	for index, c := range []struct{ returnPath, check, want string }{
		{f.kept.page, "?page=" + url.QueryEscape(kept), f.kept.page},
		{"//evil.example/a/1", "", f.base + "/requests"},
		{"https://evil.example" + f.kept.page, "", f.base + "/requests"},
		{"/help/other-workspace/a/1-x", "", f.base + "/requests"},
		{"", "", f.base + "/requests"},
	} {
		// Each address sends one request first: a sign-in link goes only to an address with requests, and
		// one address gets 3 emails an hour.
		address, client := fmt.Sprintf("jane%d@example.com", index), fmt.Sprintf("192.0.2.%d", 181+index)
		f.signIn(t, address, client)
		asked := postPage(f.site, f.base+"/requests", url.Values{"email": {address}, "return_path": {c.returnPath}}, testOrigin, client)
		wantSeeOther(t, asked, f.base+"/requests/check"+c.check)
		if c.check != "" {
			wantPage(t, visit(f.site, f.base+"/requests/check"+c.check, client), http.StatusOK,
				[]string{"The link opens the page you were looking for.", `Wrong address? <a href="` + f.kept.page + `">Enter it again</a>.`}, nil)
		}
		mails := sendRequestEmails(t, f.pool, f.relay)
		if len(mails) != 1 {
			t.Fatalf("sign-in emails = %d, want 1", len(mails))
		}
		used := postPage(f.site, linkPath(t, mails[0]), url.Values{}, testOrigin, client)
		wantSeeOther(t, used, c.want)
		if c.want == f.kept.page {
			wantPage(t, visitAs(f.site, f.kept.page, client, cookieOf(t, used)), http.StatusOK, []string{"okapiback"}, nil)
		}
	}
}

// hrefs are the addresses a page links to.
var hrefs = regexp.MustCompile(`(?:href|src)="([^"]+)"`)

// A crawler that never signs in walks the help center from its home, sitemap.xml and llms.txt, every
// link it finds below the help center and every .md copy, and never reads a word of what is kept for
// signed-in customers.
func TestACrawlerNeverReadsWhatIsKeptForSignedInCustomers(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Signed Crawl", "admin@signed-crawl.example.com", "crawl")
	all := append(append([]string{}, f.secrets...), f.never...)
	queue := []string{f.base, f.base + "/sitemap.xml", f.base + "/llms.txt", f.base + "/c/"}
	seen := map[string]bool{}
	for len(queue) > 0 && len(seen) < 200 {
		path := queue[0]
		queue = queue[1:]
		if seen[path] {
			continue
		}
		seen[path] = true
		response := visit(f.site, path, "192.0.2.190")
		body := response.Body.String()
		for _, secret := range all {
			if strings.Contains(body, secret) {
				t.Errorf("a crawler reads %q on %s", secret, path)
			}
		}
		for _, match := range hrefs.FindAllStringSubmatch(body, -1) {
			link := strings.TrimPrefix(match[1], testOrigin)
			if parsed, err := url.Parse(link); err == nil && strings.HasPrefix(parsed.Path, f.base) && !strings.Contains(parsed.Path, "/requests") {
				queue = append(queue, parsed.Path)
				if strings.Contains(parsed.Path, "/a/") && !strings.HasSuffix(parsed.Path, ".md") {
					queue = append(queue, parsed.Path+".md")
				}
			}
		}
		for _, line := range strings.Fields(body) {
			if strings.HasPrefix(line, "<loc>") {
				if parsed, err := url.Parse(strings.TrimSuffix(strings.TrimPrefix(line, "<loc>"), "</loc>")); err == nil {
					queue = append(queue, parsed.Path)
				}
			}
		}
	}
	if len(seen) < 6 {
		t.Fatalf("the crawler read %d addresses; the walk found nothing to read", len(seen))
	}
}

// signed_in and help_chat keep an article from different people: moving between them, either way, lets
// someone new see it, so it needs kb_articles:publish; Everyone to Signed-in customers only narrows it.
// An article for signed-in customers in a help chat collection is agents only, and says which
// collection does it.
func TestSignedInAndHelpChatAreEachARaiseFromTheOther(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Signed Lattice", "admin@signed-lattice.example.com")
	editor := customToken(t, api, admin, "Editor", "kb_articles:read", "kb_articles:update")
	guides := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	chat := kbCollection(t, api, admin, map[string]any{"name": "Returns", "visibility": "help_chat"})
	article := kbArticle(t, api, admin, map[string]any{"collection_id": guides.ID, "title": "Member pricing", "body_md": "Prices.", "status": "published"})

	var narrowed kbVisibleArticle
	kbCall(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": article.UpdatedAt, "visibility": "signed_in"}, editor, http.StatusOK, &narrowed)
	if narrowed.EffectiveVisibility != "signed_in" {
		t.Fatalf("everyone to signed_in by an editor = %+v", narrowed)
	}
	refused(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": narrowed.UpdatedAt, "visibility": "help_chat"}, editor, "kb_articles:publish")
	refused(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": narrowed.UpdatedAt, "visibility": "everyone"}, editor, "kb_articles:publish")
	var chatOnly kbVisibleArticle
	kbCall(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": narrowed.UpdatedAt, "visibility": "help_chat"}, admin, http.StatusOK, &chatOnly)
	refused(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": chatOnly.UpdatedAt, "visibility": "signed_in"}, editor, "kb_articles:publish")
	refused(t, api, http.MethodPatch, "/api/v1/kb/collections/"+chat.ID, map[string]any{"updated_at": chat.UpdatedAt, "visibility": "signed_in"}, editor, "kb_articles:publish")

	mixed := kbArticle(t, api, admin, map[string]any{"collection_id": chat.ID, "title": "Return labels", "body_md": "Print it.", "status": "published", "visibility": "signed_in"})
	got := kbVisibleArticleGet(t, api, admin, mixed.ID)
	if got.EffectiveVisibility != "agents" || got.VisibilityFrom == nil || got.VisibilityFrom.Name != "Returns" || got.VisibilityFrom.Visibility != "help_chat" {
		t.Fatalf("signed_in in a help chat collection = %+v from %+v, want agents because of Returns", got, got.VisibilityFrom)
	}
	// Everyone, listed in a signed_in collection and a help_chat one: neither alone makes it agents only,
	// so the answer names both.
	members := kbCollection(t, api, admin, map[string]any{"name": "Members", "visibility": "signed_in"})
	both := kbArticle(t, api, admin, map[string]any{"collection_id": members.ID, "collection_ids": []string{members.ID, chat.ID}, "title": "Member returns",
		"body_md": "Both.", "status": "published"})
	var twice struct {
		EffectiveVisibility string `json:"effective_visibility"`
		VisibilityFrom      *struct {
			Name       string `json:"name"`
			Visibility string `json:"visibility"`
		} `json:"visibility_from"`
		VisibilityFromAlso *struct {
			Name       string `json:"name"`
			Visibility string `json:"visibility"`
		} `json:"visibility_from_also"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+both.ID, nil, admin, http.StatusOK, &twice)
	if twice.EffectiveVisibility != "agents" || twice.VisibilityFrom == nil || twice.VisibilityFrom.Name != "Members" || twice.VisibilityFrom.Visibility != "signed_in" ||
		twice.VisibilityFromAlso == nil || twice.VisibilityFromAlso.Name != "Returns" || twice.VisibilityFromAlso.Visibility != "help_chat" {
		t.Errorf("everyone in Members (signed_in) and Returns (help_chat) = %s from %+v also %+v, want agents from Members and Returns",
			twice.EffectiveVisibility, twice.VisibilityFrom, twice.VisibilityFromAlso)
	}
	if got := kbVisibleArticleGet(t, api, admin, mixed.ID); got.VisibilityFrom == nil {
		t.Error("mixed lost its visibility_from")
	}
	var one struct {
		VisibilityFromAlso *struct{} `json:"visibility_from_also"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+mixed.ID, nil, admin, http.StatusOK, &one)
	if one.VisibilityFromAlso != nil {
		t.Error("signed_in in a help_chat collection names a second collection; its own visibility and Returns explain it")
	}
	if ids := kbListByVisibility(t, api, admin, "agents"); !slices.Contains(ids, mixed.ID) {
		t.Errorf("visibility=agents lists %v, want the mixed article", ids)
	}
	if ids := kbListByVisibility(t, api, admin, "signed_in"); slices.Contains(ids, mixed.ID) {
		t.Errorf("visibility=signed_in lists the mixed article: %v", ids)
	}
}

// An old Freshdesk address of an article or a folder now kept for signed-in customers (a folder for
// logged-in users): a visitor who did not sign in gets the missing page with its sign-in box, whose link
// leads back to the old address; a signed-in customer moves to the page, never permanently. An address
// nobody imported still goes to the search.
func TestAnOldAddressOfASignedInArticleOffersToSignIn(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Signed Legacy", "admin@signed-legacy.example.com", "old")
	slug := strings.TrimPrefix(f.base, "/help/")
	ledgerRow(t, pool, slug, "freshdesk:account:1", "kb_article", "7401", f.kept.article.ID, "done", "2026-10-20 10:00:00+00")
	ledgerRow(t, pool, slug, "freshdesk:account:1", "kb_folder", "2401", f.members.ID, "done", "2026-10-20 10:00:00+00")
	for _, old := range []string{f.base + "/support/solutions/articles/7401-member-pricing", f.base + "/support/solutions/folders/2401"} {
		response := visit(f.site, old, "192.0.2.195")
		wantPage(t, response, http.StatusNotFound, []string{"Is this page for signed-in customers?", `name="return_path" value="` + old + `"`}, f.secrets)
	}
	wantMove(t, f.site, f.base+"/support/solutions/articles/7999-nothing-here", http.StatusFound, testOrigin+f.base+"/search?q=nothing+here")

	cookie := f.signIn(t, "jane@example.com", "192.0.2.196")
	moved := visitAs(f.site, f.base+"/support/solutions/articles/7401-member-pricing", "192.0.2.196", cookie)
	if moved.Code != http.StatusFound || moved.Header().Get("Location") != testOrigin+f.kept.page {
		t.Fatalf("a signed-in customer's old address = %d %q, want 302 to %s", moved.Code, moved.Header().Get("Location"), f.kept.page)
	}
	wantPrivate(t, moved, "the old address")
}

// The related articles a signed-in customer saw on a public article are theirs: a visitor who did not
// sign in, opening the same article next, gets the list without the article kept for signed-in
// customers (the list is kept per audience).
func TestRelatedArticlesOfASignedInVisitorNeverReachTheNextVisitor(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Signed Related", "admin@signed-related.example.com", "rel")
	cookie := f.signIn(t, "jane@example.com", "192.0.2.200")
	wantPage(t, visitAs(f.site, f.plainPage, "192.0.2.200", cookie), http.StatusOK, []string{"Member pricing"}, nil)
	wantPage(t, visit(f.site, f.plainPage, "192.0.2.201"), http.StatusOK, nil, f.secrets)
}

// A session whose address belongs to a contact merged into another stops counting: the customer no
// longer reads what is kept for signed-in customers.
func TestASessionOfAMergedContactReadsNothingKeptForSignedInCustomers(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Signed Merged", "admin@signed-merged.example.com", "merged")
	cookie := f.signIn(t, "jane@example.com", "192.0.2.205")
	wantPage(t, visitAs(f.site, f.kept.page, "192.0.2.205", cookie), http.StatusOK, []string{"okapimerged"}, nil)
	if _, err := pool.Exec(context.Background(), `WITH kept AS (INSERT INTO contacts(workspace_id,name,email)
			SELECT workspace_id,'Jane Doe','jane.doe@example.com' FROM contacts WHERE email='jane@example.com' RETURNING id, workspace_id)
		UPDATE contacts c SET merged_into_id=kept.id FROM kept WHERE c.workspace_id=kept.workspace_id AND c.email='jane@example.com'`); err != nil {
		t.Fatal(err)
	}
	if response := visitAs(f.site, f.kept.page, "192.0.2.205", cookie); response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "okapimerged") {
		t.Errorf("the session of a merged contact still reads the signed-in article: %d", response.Code)
	}
}

// In a collection that needs approval, moving a published article between signed_in and help_chat,
// either way and by any path (its own visibility, its collection's, a new parent), shows it to someone
// new: refused without an approved review of its text, like any raise.
func TestMovingBetweenSignedInAndHelpChatNeedsAnApprovedReview(t *testing.T) {
	api, service := testAPI(t)
	admin := createSession(t, api, service, "Signed Reviews", "admin@signed-reviews.example.com")
	docs := kbCollection(t, api, admin, map[string]any{"name": "Docs"})
	members := kbCollection(t, api, admin, map[string]any{"name": "Members", "visibility": "signed_in"})
	chat := kbCollection(t, api, admin, map[string]any{"name": "Chat notes", "visibility": "help_chat"})
	inner := kbCollection(t, api, admin, map[string]any{"name": "Inner", "parent_id": members.ID})
	signed := kbArticle(t, api, admin, map[string]any{"collection_id": docs.ID, "title": "Member pricing", "body_md": "Prices.", "status": "published", "visibility": "signed_in"})
	chatty := kbArticle(t, api, admin, map[string]any{"collection_id": docs.ID, "title": "Delivery", "body_md": "Two days.", "status": "published", "visibility": "help_chat"})
	inMembers := kbArticle(t, api, admin, map[string]any{"collection_id": members.ID, "title": "Member onboarding", "body_md": "Welcome.", "status": "published"})
	inChat := kbArticle(t, api, admin, map[string]any{"collection_id": chat.ID, "title": "Returns", "body_md": "Send it back.", "status": "published"})
	inInner := kbArticle(t, api, admin, map[string]any{"collection_id": inner.ID, "title": "Inner note", "body_md": "Deep.", "status": "published"})
	for _, collection := range []*kbCollectionView{&docs, &members, &chat, &inner} {
		kbRequireApproval(t, api, admin, collection)
	}
	refusal := func(id string) string {
		return "1 article would be shown to more people without an approved review: " + id + ". Send each for review and approve it first."
	}
	kbRaiseRefused(t, api, http.MethodPatch, "/api/v1/kb/articles/"+signed.ID, map[string]any{"updated_at": signed.UpdatedAt, "visibility": "help_chat"}, admin, refusal(signed.ID))
	kbRaiseRefused(t, api, http.MethodPatch, "/api/v1/kb/articles/"+chatty.ID, map[string]any{"updated_at": chatty.UpdatedAt, "visibility": "signed_in"}, admin, refusal(chatty.ID))
	kbRaiseRefused(t, api, http.MethodPatch, "/api/v1/kb/collections/"+members.ID, map[string]any{"updated_at": members.UpdatedAt, "visibility": "help_chat"}, admin,
		"2 articles would be shown to more people without an approved review: "+strings.Join(sortedIDs(inMembers.ID, inInner.ID), ", ")+". Send each for review and approve it first.")
	kbRaiseRefused(t, api, http.MethodPatch, "/api/v1/kb/collections/"+chat.ID, map[string]any{"updated_at": chat.UpdatedAt, "visibility": "signed_in"}, admin, refusal(inChat.ID))
	kbRaiseRefused(t, api, http.MethodPatch, "/api/v1/kb/collections/"+inner.ID, map[string]any{"updated_at": inner.UpdatedAt, "parent_id": chat.ID}, admin, refusal(inInner.ID))
	for id, want := range map[string]string{signed.ID: "signed_in", chatty.ID: "help_chat", inMembers.ID: "signed_in", inChat.ID: "help_chat", inInner.ID: "signed_in"} {
		if got := kbVisibleArticleGet(t, api, admin, id); got.EffectiveVisibility != want {
			t.Errorf("after the refused moves article %s is %s, want %s", id, got.EffectiveVisibility, want)
		}
	}
}

func sortedIDs(ids ...string) []string {
	slices.Sort(ids)
	return ids
}
