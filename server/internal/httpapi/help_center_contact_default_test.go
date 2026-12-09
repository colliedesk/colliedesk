package httpapi_test

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// contactTheme is the contact part of GET /help-center/theme.
type contactTheme struct {
	ContactURL     *string `json:"contact_url"`
	ContactOff     bool    `json:"contact_off"`
	ContactDefault *string `json:"contact_default"`
}

func readContactTheme(t *testing.T, api http.Handler, token, query string) contactTheme {
	t.Helper()
	var theme contactTheme
	kbCall(t, api, http.MethodGet, "/api/v1/help-center/theme"+query, nil, token, http.StatusOK, &theme)
	return theme
}

func createEmailChannel(t *testing.T, api http.Handler, token, name, address string) string {
	t.Helper()
	body := map[string]any{"type": "email", "config": map[string]any{"support_address": address}}
	if name != "" {
		body["name"] = name
	}
	created := request(t, api, http.MethodPost, "/api/v1/channels", body, token, nil)
	if created.Code != http.StatusCreated {
		t.Fatalf("create email channel %s: status=%d body=%s", address, created.Code, created.Body.String())
	}
	var channel channelBody
	decode(t, created, &channel)
	return channel.ID
}

// A help center that sets no contact link links the support address of the workspace's default email
// channel on every page: the footer, "Still need help?" and a search that found nothing. Of several
// email channels the default one wins; one turned off or removed gives no link. contact_off hides the
// link everywhere, the phone number still shows, and a save that leaves contact_off out keeps it.
func TestTheContactLinkDefaultsToTheSupportAddressAndCanBeTurnedOff(t *testing.T) {
	api, service, pool, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Default Contact", "admin@default-contact.example.com")
	slug, workspace := workspaceSlug(t, api, admin), workspaceID(t, api, admin)
	enableHelpCenter(t, api, admin, "Default contact help", true)
	collection := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Reset your password", "status": "published", "body_md": "Open Settings."})
	base := "/help/" + slug
	pages := []struct {
		path   string
		status int
	}{{base, http.StatusOK}, {base + "/c/guides", http.StatusOK}, {base + "/a/1-reset-your-password", http.StatusOK},
		{base + "/search?q=nothing", http.StatusOK}, {base + "/a/99-gone", http.StatusNotFound}}
	read := func(path string, status int) string {
		t.Helper()
		page := visit(site, path, "192.0.2.170")
		if page.Code != status {
			t.Fatalf("%s status=%d, want %d", path, page.Code, status)
		}
		return html.UnescapeString(page.Body.String())
	}

	// No email channel: no default and no link.
	if theme := readContactTheme(t, api, admin, ""); theme.ContactDefault != nil || theme.ContactOff {
		t.Fatalf("theme without email = %+v, want no default", theme)
	}
	if body := read(base+"/search?q=nothing", http.StatusOK); strings.Contains(body, "search-contact") || strings.Contains(body, "mailto:") {
		t.Fatalf("a help center with no email channel links a contact:\n%s", body)
	}

	help := createEmailChannel(t, api, admin, "", "help@default-contact.example.com")
	billing := createEmailChannel(t, api, admin, "Billing", "billing@default-contact.example.com")
	if theme := readContactTheme(t, api, admin, ""); theme.ContactDefault == nil || *theme.ContactDefault != "mailto:help@default-contact.example.com" || theme.ContactURL != nil {
		t.Fatalf("theme = %+v, want the default channel's address as contact_default", theme)
	}
	for _, page := range pages {
		if body := read(page.path, page.status); !strings.Contains(body, `<a href="mailto:help@default-contact.example.com">`) {
			t.Errorf("%s has no default contact link in its footer:\n%s", page.path, body)
		}
	}
	if body := read(base+"/a/1-reset-your-password", http.StatusOK); !strings.Contains(body, `href="mailto:help@default-contact.example.com?subject=`) {
		t.Errorf("Still need help? lacks the default address:\n%s", body)
	}
	if link := searchContactLink(read(base+"/search?q=nothing", http.StatusOK)); !strings.Contains(link, `href="mailto:help@default-contact.example.com?subject=`) {
		t.Errorf("empty search link = %s, want the default address", link)
	}

	// The default channel decides; a changed address changes the pages at once, never a 304.
	before := visit(site, base, "192.0.2.170")
	makeDefault(t, pool, workspace, billing)
	after := visit(site, base, "192.0.2.170", "If-None-Match", before.Header().Get("ETag"))
	if after.Code != http.StatusOK || !strings.Contains(after.Body.String(), "mailto:billing@default-contact.example.com") || strings.Contains(after.Body.String(), "mailto:help@") {
		t.Fatalf("after the default changed: status=%d, want 200 with the billing address", after.Code)
	}
	makeDefault(t, pool, workspace, help)

	// The default channel turned off: no link.
	if off := request(t, api, http.MethodPatch, "/api/v1/channels/"+help, map[string]any{"enabled": false}, admin, nil); off.Code != http.StatusOK {
		t.Fatalf("turn the channel off: %d %s", off.Code, off.Body.String())
	}
	if body := read(base, http.StatusOK); strings.Contains(body, "mailto:") {
		t.Fatalf("a default channel that is off is still linked:\n%s", body)
	}
	if theme := readContactTheme(t, api, admin, ""); theme.ContactDefault != nil {
		t.Fatalf("contact_default with the channel off = %v", *theme.ContactDefault)
	}
	request(t, api, http.MethodPatch, "/api/v1/channels/"+help, map[string]any{"enabled": true}, admin, nil)

	// Off: no page has a contact link, the phone number stays.
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_off": true, "contact_url": "https://default-contact.example/support",
		"contact_phone": "+1 555 0100", "custom_css": nil}, admin, http.StatusOK, nil)
	for _, page := range pages {
		body := read(page.path, page.status)
		if strings.Contains(body, "mailto:") || strings.Contains(body, "default-contact.example/support") || strings.Contains(body, "search-contact") {
			t.Errorf("%s still links a contact with the link off:\n%s", page.path, body)
		}
		if !strings.Contains(body, "tel:+15550100") {
			t.Errorf("%s lost the phone number with the link off", page.path)
		}
	}
	// Left out, it stays off; null turns it back on.
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"custom_css": nil}, admin, http.StatusOK, nil)
	if theme := readContactTheme(t, api, admin, ""); !theme.ContactOff || theme.ContactDefault == nil {
		t.Fatalf("a save without contact_off = %+v, want it kept on and the default still named", theme)
	}
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_off": nil, "custom_css": nil}, admin, http.StatusOK, nil)
	if theme := readContactTheme(t, api, admin, ""); theme.ContactOff {
		t.Fatalf("contact_off null = %+v, want the link back on", theme)
	}
	if body := read(base, http.StatusOK); !strings.Contains(body, `<a href="mailto:help@default-contact.example.com">`) {
		t.Fatalf("the link did not come back:\n%s", body)
	}
	// The preview shows the candidate's switch, and the saved one when it is left out.
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_off": true, "custom_css": nil}, admin, http.StatusOK, nil)
	var preview struct {
		HTML string `json:"html"`
	}
	kbCall(t, api, http.MethodPost, "/api/v1/help-center/theme/preview", map[string]any{"page": "home", "theme": map[string]any{}}, admin, http.StatusOK, &preview)
	if strings.Contains(preview.HTML, "mailto:") {
		t.Errorf("a preview that leaves contact_off out shows a link the saved switch hides")
	}
	kbCall(t, api, http.MethodPost, "/api/v1/help-center/theme/preview", map[string]any{"page": "home", "theme": map[string]any{"contact_off": false}}, admin, http.StatusOK, &preview)
	if !strings.Contains(preview.HTML, "mailto:help@default-contact.example.com") {
		t.Errorf("a preview with contact_off false lacks the default link")
	}
	// The export keeps the switch.
	exported := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export status=%d", exported.Code)
	}
	if centers := ndjsonLines(t, unzip(t, exported.Body.Bytes())["help-center.ndjson"]); len(centers) != 1 || centers[0]["contact_off"] != true {
		t.Fatalf("help-center.ndjson = %v, want contact_off true", centers)
	}
}

// One workspace's switch and default reach neither another workspace's theme nor its pages, and a
// second help center of the workspace keeps a switch of its own.
func TestTheContactSwitchAndDefaultStayInTheirWorkspaceAndHelpCenter(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	a := createSession(t, api, service, "Contact A", "admin@contact-a.example.com")
	b := createSession(t, api, service, "Contact B", "admin@contact-b.example.com")
	enableHelpCenter(t, api, a, "A help", true)
	enableHelpCenter(t, api, b, "B help", true)
	createEmailChannel(t, api, a, "", "help@contact-a.example.com")
	hardware := createHelpCenter(t, api, a, "Hardware", "hardware")
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_off": true, "custom_css": nil}, a, http.StatusOK, nil)

	if theme := readContactTheme(t, api, b, ""); theme.ContactOff || theme.ContactDefault != nil {
		t.Fatalf("workspace B sees %+v, want neither A's switch nor A's address", theme)
	}
	if body := visit(site, "/help/"+workspaceSlug(t, api, b), "192.0.2.171").Body.String(); strings.Contains(body, "contact-a.example.com") {
		t.Fatalf("B's help center links A's address")
	}
	// B cannot name A's help center.
	if got := request(t, api, http.MethodGet, "/api/v1/help-center/theme?help_center_id="+hardware.ID, nil, b, nil); got.Code != http.StatusNotFound {
		t.Fatalf("B reading A's help center theme = %d, want 404", got.Code)
	}
	if theme := readContactTheme(t, api, a, "?help_center_id="+hardware.ID); theme.ContactOff || theme.ContactDefault == nil {
		t.Fatalf("A's second help center = %+v, want its own switch (on) and the workspace's default", theme)
	}
	if body := visit(site, "/help/"+workspaceSlug(t, api, a)+"/hardware", "192.0.2.171").Body.String(); !strings.Contains(body, "mailto:help@contact-a.example.com") {
		t.Fatalf("A's second help center lost its contact link with the primary's switch off")
	}
}

// A support address that is not one plain address once written as a link (mail.ParseAddress takes
// "help?bcc=x@…", a mailto: link of it would carry a bcc) gives no default and no link.
func TestASupportAddressThatIsNotOnePlainAddressGivesNoContactLink(t *testing.T) {
	api, service, pool, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Odd Contact", "admin@odd-contact.example.com")
	enableHelpCenter(t, api, admin, "Odd contact help", true)
	channel := createEmailChannel(t, api, admin, "", "help@odd-contact.example.com")
	if _, err := pool.Exec(context.Background(), `UPDATE email_channels SET support_address='help?bcc=x@odd-contact.example.com' WHERE channel_id=$1`, channel); err != nil {
		t.Fatal(err)
	}
	if theme := readContactTheme(t, api, admin, ""); theme.ContactDefault != nil {
		t.Fatalf("contact_default = %q, want none", *theme.ContactDefault)
	}
	if body := visit(site, "/help/"+workspaceSlug(t, api, admin)+"/search?q=nothing", "192.0.2.172").Body.String(); strings.Contains(body, "mailto:") || strings.Contains(body, "bcc") {
		t.Fatalf("the help center links the odd address:\n%s", body)
	}
}

// makeDefault makes channel the workspace's default email channel, as no route does yet.
func makeDefault(t *testing.T, pool *pgxpool.Pool, workspace, channel string) {
	t.Helper()
	for _, sql := range []string{`UPDATE channels SET is_default=false WHERE workspace_id=$1 AND type='email' AND id<>$2`,
		`UPDATE channels SET is_default=true WHERE workspace_id=$1 AND id=$2`} {
		if _, err := pool.Exec(context.Background(), sql, workspace, channel); err != nil {
			t.Fatal(err)
		}
	}
}

// contactSearchLink is the counted contact link under a reader's search that found nothing.
var contactSearchLink = regexp.MustCompile(`<a class="search-contact-link" href="([^"]+)" rel="nofollow">`)

func (d searchSite) emptySearch(t *testing.T, root, query, client string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	response := visit(d.site, root+"/search?q="+url.QueryEscape(query), client, append([]string{"User-Agent", browserAgent}, header...)...)
	wantPage(t, response, http.StatusOK, nil, nil)
	return response
}

func countedContactLink(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	match := contactSearchLink.FindStringSubmatch(response.Body.String())
	if match == nil {
		t.Fatalf("no counted contact link in %s", searchContactLink(response.Body.String()))
	}
	return html.UnescapeString(match[1])
}

func contactedSearches(t *testing.T, pool *pgxpool.Pool, workspace string) (count int, at []time.Time) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT contacted_at FROM kb_searches WHERE workspace_id=$1 AND contacted_at IS NOT NULL ORDER BY id`, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var when time.Time
		if err := rows.Scan(&when); err != nil {
			t.Fatal(err)
		}
		at = append(at, when)
	}
	return len(at), at
}

// A reader's click on the contact link under a search that found nothing goes through the help
// center's /search/contact, which counts the first click of that search and moves the reader, with a
// 303 and no body, to the help center's own contact link with the words as the subject: never an
// address the request names. The search report counts it.
func TestAContactClickUnderAnEmptySearchIsCountedOnceThenOpensTheContactLink(t *testing.T) {
	api, service, pool, _ := testAPIWithStorage(t)
	d := newSearchSite(t, api, pool, createSession(t, api, service, "Contact Count", "admin@contact-count.example.com"))
	root := "/help/" + d.slug
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_url": "mailto:help@contact-count.example", "custom_css": nil}, d.admin, http.StatusOK, nil)

	link := countedContactLink(t, d.emptySearch(t, root, "refund & café", "192.0.2.180"))
	if !strings.HasPrefix(link, root+"/search/contact?s=") || !strings.Contains(link, "&q=refund+%26+caf%C3%A9") {
		t.Fatalf("counted link = %s", link)
	}
	clicked := visit(d.site, link, "192.0.2.180", "User-Agent", browserAgent)
	want := "mailto:help@contact-count.example?subject=Can%E2%80%99t%20find%3A%20refund%20%26%20caf%C3%A9"
	if clicked.Code != http.StatusSeeOther || clicked.Header().Get("Location") != want || clicked.Body.Len() != 0 {
		t.Fatalf("click = %d to %q (body %q), want 303 to %s", clicked.Code, clicked.Header().Get("Location"), clicked.Body.String(), want)
	}
	for header, value := range map[string]string{"Cache-Control": "no-store", "X-Robots-Tag": "noindex", "X-Frame-Options": "DENY"} {
		if clicked.Header().Get(header) != value {
			t.Errorf("%s = %q, want %q", header, clicked.Header().Get(header), value)
		}
	}
	if !strings.Contains(clicked.Header().Get("Content-Security-Policy"), "script-src 'none'") && !strings.Contains(clicked.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("click policy = %q, want the help center's", clicked.Header().Get("Content-Security-Policy"))
	}
	count, first := contactedSearches(t, pool, d.id)
	if count != 1 {
		t.Fatalf("contacted searches = %d, want 1", count)
	}
	// A second click opens the link again and counts nothing more.
	visit(d.site, link, "192.0.2.180", "User-Agent", browserAgent)
	if again, at := contactedSearches(t, pool, d.id); again != 1 || !at[0].Equal(first[0]) {
		t.Fatalf("second click: contacted=%d at %v, want the first click kept", again, at)
	}
	// The destination never comes from the request.
	moved := visit(d.site, root+"/search/contact?q=x&url=https://evil.example&next=https://evil.example", "192.0.2.180", "User-Agent", browserAgent)
	if moved.Code != http.StatusSeeOther || !strings.HasPrefix(moved.Header().Get("Location"), "mailto:help@contact-count.example?") {
		t.Fatalf("click with other parameters = %d to %q", moved.Code, moved.Header().Get("Location"))
	}
	// A contact page opens as it is; another language writes its own subject.
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, d.admin, http.StatusOK, nil)
	french := visit(d.site, root+"/fr/search/contact?q=remboursement", "192.0.2.180", "User-Agent", browserAgent)
	if french.Code != http.StatusSeeOther || french.Header().Get("Location") != "mailto:help@contact-count.example?subject=Introuvable%20%3A%20remboursement" {
		t.Fatalf("French click = %d to %q", french.Code, french.Header().Get("Location"))
	}
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_url": "https://contact-count.example/support", "custom_css": nil}, d.admin, http.StatusOK, nil)
	if page := visit(d.site, root+"/search/contact?q=refund", "192.0.2.180", "User-Agent", browserAgent); page.Header().Get("Location") != "https://contact-count.example/support" {
		t.Fatalf("contact page click to %q", page.Header().Get("Location"))
	}

	// The report counts the click on the words that found nothing.
	var report struct {
		NoResults []struct {
			Query     string `json:"query"`
			Contacted int    `json:"contacted"`
		} `json:"no_results"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/kb/searches/report", nil, d.admin, http.StatusOK, &report)
	if len(report.NoResults) != 1 || report.NoResults[0].Contacted != 1 {
		t.Fatalf("no_results = %+v, want one group with one contact click", report.NoResults)
	}

	// Off: the route is the help center's 404 and counts nothing.
	link = countedContactLink(t, d.emptySearch(t, root, "warranty", "192.0.2.181"))
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_off": true, "custom_css": nil}, d.admin, http.StatusOK, nil)
	if off := visit(d.site, link, "192.0.2.181", "User-Agent", browserAgent); off.Code != http.StatusNotFound || off.Header().Get("Location") != "" {
		t.Fatalf("click with the link off = %d to %q, want 404", off.Code, off.Header().Get("Location"))
	}
	if count, _ := contactedSearches(t, pool, d.id); count != 1 {
		t.Fatalf("contacted searches = %d after a click with the link off, want 1", count)
	}
}

// Only a reader's click on a search that found nothing, signed for this workspace and made on this help
// center, counts: a bot, a HEAD, a search with results, a forged signature, another workspace's search
// and another help center's search change nothing, and each still opens this help center's link.
func TestAContactClickCountsOnlyAReadersEmptySearchOfThisHelpCenter(t *testing.T) {
	api, service, pool, _ := testAPIWithStorage(t)
	a := newSearchSite(t, api, pool, createSession(t, api, service, "Contact Only A", "admin@contact-only-a.example.com"))
	b := newSearchSite(t, api, pool, createSession(t, api, service, "Contact Only B", "admin@contact-only-b.example.com"))
	for _, d := range []searchSite{a, b} {
		kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"contact_url": "mailto:help@" + d.slug + ".example", "custom_css": nil}, d.admin, http.StatusOK, nil)
	}
	rootA, rootB := "/help/"+a.slug, "/help/"+b.slug
	hardware := createHelpCenter(t, api, a.admin, "Hardware", "hardware")
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/theme?help_center_id="+hardware.ID, map[string]any{"contact_url": "mailto:hardware@" + a.slug + ".example", "custom_css": nil}, a.admin, http.StatusOK, nil)

	value := func(link string) string {
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		return parsed.Query().Get("s")
	}
	emptyA := value(countedContactLink(t, a.emptySearch(t, rootA, "nothing here", "192.0.2.190")))
	emptyB := value(countedContactLink(t, b.emptySearch(t, rootB, "nothing here", "192.0.2.191")))
	emptyHardware := value(countedContactLink(t, a.emptySearch(t, rootA+"/hardware", "nothing there", "192.0.2.192")))
	withResults := value(a.searchLinkFor(t, "password", "192.0.2.193"))
	forged := regexp.MustCompile(`\.[^.]+$`).ReplaceAllString(emptyA, ".AAAAAAAAAAAAAAAA")
	// A search older than a day: the click still opens the link and counts nothing.
	old := value(countedContactLink(t, a.emptySearch(t, rootA, "long ago", "192.0.2.195")))
	oldID, _, _ := strings.Cut(old, ".")
	if _, err := pool.Exec(context.Background(), `UPDATE kb_searches SET created_at=now() - interval '25 hours' WHERE workspace_id=$1 AND id=$2`, a.id, oldID); err != nil {
		t.Fatal(err)
	}

	for _, try := range []struct {
		name, path, location string
		header               []string
		method               string
	}{
		{"a bot", rootA + "/search/contact?s=" + emptyA, "mailto:help@" + a.slug + ".example", []string{"User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"}, http.MethodGet},
		{"a prefetch", rootA + "/search/contact?s=" + emptyA, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent, "Sec-Purpose", "prefetch"}, http.MethodGet},
		{"a HEAD", rootA + "/search/contact?s=" + emptyA, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodHead},
		{"a team member", rootA + "/search/contact?s=" + emptyA, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent, "Cookie", "colliedesk_session=" + a.admin}, http.MethodGet},
		{"a search with results", rootA + "/search/contact?s=" + withResults, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
		{"a search older than a day", rootA + "/search/contact?s=" + old, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
		{"a forged signature", rootA + "/search/contact?s=" + forged, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
		{"B's search on A", rootA + "/search/contact?s=" + emptyB, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
		{"A's search on B", rootB + "/search/contact?s=" + emptyA, "mailto:help@" + b.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
		{"the primary's search on Hardware", rootA + "/hardware/search/contact?s=" + emptyA, "mailto:hardware@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
		{"Hardware's search on the primary", rootA + "/search/contact?s=" + emptyHardware, "mailto:help@" + a.slug + ".example", []string{"User-Agent", browserAgent}, http.MethodGet},
	} {
		req := httptest.NewRequest(try.method, try.path, nil)
		req.RemoteAddr, req.Host = "192.0.2.194:4242", testOriginHost
		for index := 0; index+1 < len(try.header); index += 2 {
			req.Header.Set(try.header[index], try.header[index+1])
		}
		response := serve(a.site, req)
		if response.Code != http.StatusSeeOther || response.Header().Get("Location") != try.location {
			t.Fatalf("%s: %d to %q, want 303 to %s", try.name, response.Code, response.Header().Get("Location"), try.location)
		}
		for _, d := range []searchSite{a, b} {
			if count, _ := contactedSearches(t, pool, d.id); count != 0 {
				t.Fatalf("%s counted a click in %s", try.name, d.slug)
			}
		}
	}
	// A write is not taken.
	post := httptest.NewRequest(http.MethodPost, rootA+"/search/contact?s="+emptyA, nil)
	post.RemoteAddr, post.Host = "192.0.2.194:4242", testOriginHost
	if response := serve(a.site, post); response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", response.Code)
	}
	// Each help center's own reader click counts on its own search.
	visit(a.site, rootA+"/hardware/search/contact?s="+emptyHardware, "192.0.2.195", "User-Agent", browserAgent)
	visit(a.site, rootA+"/search/contact?s="+emptyA, "192.0.2.195", "User-Agent", browserAgent)
	if count, _ := contactedSearches(t, pool, a.id); count != 2 {
		t.Fatalf("A's contacted searches = %d, want 2", count)
	}
}
