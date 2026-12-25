package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// Nothing a customer sees names the product or shows its logo (#125).

// publicRouteAudience says who reaches each route that no session or token reaches: an end customer, the
// team (the web app and the services that sign a person in) or another machine. A route missing here is a
// new public route: say who reaches it, and if it is a customer, request it in the test below. Every help
// center route (HelpCenterPublicRoutes) is a customer's.
var publicRouteAudience = map[string]string{
	"GET /f/{token}":  "customer",
	"POST /f/{token}": "customer",
	"GET /r/{token}":  "customer",
	"POST /r/{token}": "customer",

	"POST /api/v1/public/forms/{workspace_slug}":             "customer",
	"POST /api/v1/public/web-forms/{channel_id}":             "customer",
	"POST /api/v1/public/web-forms/{channel_id}/suggestions": "customer",
	"POST /api/v1/public/web-forms/{channel_id}/avoided":     "customer",

	"POST /api/v1/results/shared":                        "team",
	"POST /api/v1/operator/auth/redeem":                  "team",
	"POST /api/v1/operator/auth/totp":                    "team",
	"POST /api/v1/operator/auth/cloud":                   "team",
	"GET /api/v1/config":                                 "team",
	"GET /api/v1/oauth/client":                           "team",
	"GET /api/v1/channels/email/gmail/callback":          "team",
	"GET /api/v1/channels/email/microsoft/callback":      "team",
	"GET /api/v1/channels/email/microsoft/admin-consent": "team",
	"POST /api/v1/auth/cloud/exchange":                   "team",
	"GET /api/v1/auth/cloud/workspaces":                  "team",
	"POST /api/v1/auth/cloud/signup":                     "team",
	"POST /api/v1/auth/redeem":                           "team",
	"GET /api/v1/auth/invite-preview":                    "team",
	"PUT /api/v1/auth/invite-opened":                     "team",
	"GET /api/v1/autofix/github/callback":                "team",
	"GET /api/v1/founding":                               "team",
	"GET /api/v1/export/download/{token}":                "team",

	"POST /api/v1/channels/email/inbound":           "machine",
	"POST /api/v1/channels/email/inbound/recipient": "machine",
	"POST /api/v1/webhooks/polar":                   "machine",
	"POST /api/v1/webhooks/github":                  "machine",
	"POST /api/v1/webhooks/resend":                  "machine",
	"GET /api/v1/public/help-center/tls-ask":        "machine",
}

var (
	productName   = regexp.MustCompile(`(?i)colliedesk`)
	iconLink      = regexp.MustCompile(`<link rel="icon" href="([^"]*)">`)
	touchIconLink = regexp.MustCompile(`<link rel="apple-touch-icon" href="([^"]*)">`)
	// publicLocales are the languages the help center and the chat have words for.
	publicLocales = []string{"en", "fr", "de", "es", "it", "pt", "pt-br", "nl", "ja", "zh-cn", "ko", "vi", "pl", "sv", "ru"}
)

// publicCheck reads every answer a customer gets and notes which customer routes it came from.
type publicCheck struct {
	site http.Handler
	seen map[string]bool
	// host is the custom domain the pages are on, empty on the app's own address.
	host string
}

// check fails when the answer names the product anywhere, or when a page would make a browser take the
// app's own /favicon.ico as the tab icon. A browser asks for it only when a page names no icon and its
// policy lets images load: under default-src 'none' alone it asks nothing (measured in Chrome).
func (c publicCheck) check(t *testing.T, route, label string, response *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	if route != "" {
		c.seen[route] = true
	}
	for name, values := range response.Result().Header {
		for _, value := range values {
			if productName.MatchString(name) || productName.MatchString(value) {
				t.Errorf("%s: header %s: %s names the product", label, name, value)
			}
		}
	}
	// chat.js names the old message key once, for the widget.js a site cached before the upgrade (#944).
	body := strings.Replace(response.Body.String(), "var oldKey = 'colliedesk'; // #944", "", 1)
	if at := productName.FindStringIndex(body); at != nil {
		t.Errorf("%s: the body names the product: %s", label, body[max(0, at[0]-80):min(len(body), at[1]+80)])
	}
	if !strings.HasPrefix(response.Header().Get("Content-Type"), "text/html") {
		return response
	}
	touch := touchIconLink.FindStringSubmatch(body)
	policy := response.Header().Get("Content-Security-Policy")
	if strings.Contains(policy, "default-src 'none'") && !strings.Contains(policy, "img-src") {
		// The policy of the rating pages (/r/, /f/) blocks every image, so the browser takes no icon by
		// itself, and a page that names one logs an error on every visit.
		if touch != nil || iconLink.MatchString(body) {
			t.Errorf("%s: the page names an icon its own policy blocks", label)
		}
		return response
	}
	// iOS takes /apple-touch-icon.png of the address, the product's logo, for a page saved to the home screen
	// that names none.
	c.wantImage(t, label, "home screen icon", touch, response)
	c.wantImage(t, label, "tab icon", iconLink.FindStringSubmatch(body), response)
	return response
}

// wantImage fails unless the page named an icon of this kind (link) that answers with an image.
func (c publicCheck) wantImage(t *testing.T, label, kind string, link []string, page *httptest.ResponseRecorder) {
	t.Helper()
	if link == nil {
		t.Errorf("%s: the page names no %s, so the browser takes the app's (status %d)", label, kind, page.Code)
		return
	}
	host := c.host
	if host == "" {
		host = testOriginHost
	}
	icon := onHost(c.site, host, link[1])
	if icon.Code != http.StatusOK || !strings.HasPrefix(icon.Header().Get("Content-Type"), "image/") {
		t.Errorf("%s: %s %s answered %d %q, want an image", label, kind, link[1], icon.Code, icon.Header().Get("Content-Type"))
	}
}

func TestEveryPublicPageIsFreeOfTheProductName(t *testing.T) {
	routes := map[string]bool{}
	for key, access := range httpapi.RouteAccessTable() {
		if access.Closed != httpapi.NotForPeople {
			continue
		}
		audience := publicRouteAudience[key]
		if audience != "customer" && audience != "team" && audience != "machine" {
			t.Errorf("%s: say in publicRouteAudience who reaches it (customer, team or machine)", key)
		}
		routes[key] = true
	}
	for key := range publicRouteAudience {
		if !routes[key] {
			t.Errorf("publicRouteAudience lists %s, which is no public route", key)
		}
	}
	seen := map[string]bool{}

	t.Run("help center and chat", func(t *testing.T) { checkHelpCenterAndChat(t, seen) })
	t.Run("custom domain", func(t *testing.T) { checkCustomDomain(t, seen) })
	t.Run("web forms", func(t *testing.T) { checkWebForms(t, seen) })
	t.Run("rating page", func(t *testing.T) { checkRatingPage(t, seen) })
	t.Run("feedback page", func(t *testing.T) { checkFeedbackPage(t, seen) })

	for key, audience := range publicRouteAudience {
		if audience == "customer" && !seen[key] {
			t.Errorf("%s is a customer's route the test never requested", key)
		}
	}
	for key := range httpapi.HelpCenterPublicRoutes() {
		if !seen[key] {
			t.Errorf("%s is a help center route the test never requested", key)
		}
	}
}

func checkHelpCenterAndChat(t *testing.T, seen map[string]bool) {
	d := newLiveDesk(t, "Acme", func(config *httpapi.Config) { config.Email.MailFromDomain = "mail.example.test" })
	runLive(t, d.api)
	c := publicCheck{site: d.site, seen: seen}
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"widget_origins": []string{"https://shop.example.test"}}},
		d.admin, http.StatusOK, nil)
	get := func(route, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return c.check(t, route, "GET "+path, d.call(t, http.MethodGet, path, nil, cookies...))
	}
	send := func(route, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return c.check(t, route, method+" "+path, d.call(t, method, path, body, cookies...))
	}

	get("GET /chat", "/chat")
	get("GET /chat", "/chat?embed=1")
	get("GET /chat/chat.js", "/chat/chat.js")
	get("GET /chat/chat.css", "/chat/chat.css")
	get("GET /chat/widget.js", "/chat/widget.js")
	config := newRequest(t, http.MethodGet, d.base+"/chat/widget-config", nil, "", nil)
	config.Host = d.host
	config.Header.Set("Origin", "https://shop.example.test")
	if response := c.check(t, "GET /chat/widget-config", "widget-config", serve(d.site, config)); response.Code != http.StatusOK {
		t.Fatalf("widget-config for a listed site: %d %s", response.Code, response.Body.String())
	}
	send("POST /chat/prewarm", http.MethodPost, "/chat/prewarm", nil)
	d.fake.Script(chatReply("Orders ship in 2 days [#" + num(d.article.Number) + "]."))
	turn := send("POST /chat/turns", http.MethodPost, "/chat/turns", map[string]any{"question": "Where is my order?"})
	events, cookie := chatEvents(t, turn), chatCookie(t, turn)
	turnID := events[0].TurnID
	get("GET /chat/session", "/chat/session", cookie)
	get("GET /chat/turns/{turn_id}", "/chat/turns/"+turnID, cookie)
	send("PUT /chat/turns/{turn_id}/feedback", http.MethodPut, "/chat/turns/"+turnID+"/feedback", map[string]any{"rating": "not_helpful"}, cookie)
	send("DELETE /chat/turns/{turn_id}/feedback", http.MethodDelete, "/chat/turns/"+turnID+"/feedback", nil, cookie)
	get("GET /chat/search", "/chat/search?q=ship")
	get("GET /chat/articles/{number}", "/chat/articles/"+num(d.article.Number))
	send("POST /chat/transfer", http.MethodPost, "/chat/transfer?surface=widget", nil, cookie)
	if response := send("POST /chat/handoff", http.MethodPost, "/chat/handoff", map[string]any{}, cookie); response.Code != http.StatusCreated {
		t.Fatalf("handoff: %d %s", response.Code, response.Body.String())
	}
	get("GET /chat/live", "/chat/live", cookie)
	send("POST /chat/live/messages", http.MethodPost, "/chat/live/messages", map[string]any{"text": "Still there?"}, cookie)
	send("POST /chat/live/typing", http.MethodPost, "/chat/live/typing", map[string]any{"typing": true}, cookie)
	send("POST /chat/live/email", http.MethodPost, "/chat/live/email", map[string]any{"email": "reader@customer.example"}, cookie)
	send("POST /chat/session/end", http.MethodPost, "/chat/session/end", nil, cookie)

	article := "/a/" + num(d.article.Number) + "-shipping-times"
	for index, locale := range publicLocales {
		kbCall(t, d.api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Acme help", "locale": locale, "request_form": true},
			d.admin, http.StatusOK, nil)
		client := "198.51.100." + num(int64(index+1))
		pages := []string{"", "/c/", "/c/orders", article, article + "/print", article + ".md", "/search?q=ship", "/requests", "/requests/new", "/requests/sent",
			"/requests/confirm/" + strings.Repeat("a", 43), "/requests/sign-in/" + strings.Repeat("a", 43), "/a/999-gone", "/nothing-here", "/sitemap.xml", "/llms.txt",
			"/search/suggest?q=ship"}
		for _, page := range pages {
			c.check(t, "", locale+" "+page, visit(d.site, d.base+page, client))
		}
		c.check(t, "", locale+" home of no help center", visit(d.site, "/help/nobody-here", client))
		c.check(t, "", locale+" vote", postVote(d.site, d.base+article+"/vote", url.Values{"helpful": {"yes"}}, testOrigin, client))
	}

	// My requests, sent and confirmed, with the page it opens and the cookie it sets.
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Acme help", "locale": "en", "request_form": true},
		d.admin, http.StatusOK, nil)
	client := "192.0.2.150"
	c.check(t, "", "request sent", postRequest(d.site, d.base+"/requests/new",
		map[string]string{"email": "jane@customer.example", "subject": "Refund", "description": "When is the refund?"}, nil, testOrigin, client))
	relay := &recordingRelay{}
	mails := sendRequestEmails(t, d.pool, relay)
	if len(mails) != 1 {
		t.Fatalf("request emails = %d, want 1", len(mails))
	}
	confirm := linkPath(t, mails[0])
	c.check(t, "", "confirm page", visit(d.site, confirm, client))
	confirmed := c.check(t, "", "confirm", postPage(d.site, confirm, url.Values{}, testOrigin, client))
	session := cookieOf(t, confirmed)
	c.check(t, "", "My requests signed in", visitWith(d.site, d.base+"/requests", client, session))
	c.check(t, "", "one request", visitWith(d.site, confirmed.Header().Get("Location"), client, session))

	// The team's own favicon replaces the empty one.
	image := uploadKBImage(t, d.api, d.admin, kbPNG, http.StatusCreated)
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center/theme", map[string]any{"custom_css": "", "favicon_media_id": image.ID}, d.admin, http.StatusOK, nil)
	home := c.check(t, "", "home with a favicon", visit(d.site, d.base, "192.0.2.151"))
	if link := iconLink.FindStringSubmatch(home.Body.String()); link == nil || !strings.HasSuffix(link[1], "/_/icon/"+image.ID) {
		t.Errorf("the home page's tab icon = %v, want the team's favicon", link)
	}
}

// A help center on the team's own domain says nothing about who runs it, in its pages or its headers.
func checkCustomDomain(t *testing.T, seen map[string]bool) {
	api, service, _, dns := testAPIWithConfig(t, func(config *httpapi.Config) { config.HelpCenterDomain = "help.example.test" })
	admin := createSession(t, api, service, "Acme Domain", "admin@acme-domain.example")
	enableHelpCenter(t, api, admin, "Acme help", true)
	view := setDomain(t, api, admin, "help.acme.example", http.StatusOK)
	dns.setCNAME("help.acme.example", view.cnameTarget()+".")
	checkDomain(t, api, admin, http.StatusOK)
	c := publicCheck{site: helpCenterSite(api), seen: seen, host: "help.acme.example"}
	home := c.check(t, "", "custom domain home", onHost(c.site, "help.acme.example", "/"))
	if home.Code != http.StatusOK {
		t.Fatalf("custom domain home: %d", home.Code)
	}
	c.check(t, "", "custom domain 404", onHost(c.site, "help.acme.example", "/nothing-here"))
}

func checkWebForms(t *testing.T, seen map[string]bool) {
	f := newWebFormFixture(t, nil)
	f.enable(t, f.adminA, "https://shop.example.test")
	c := publicCheck{site: helpCenterSite(f.api), seen: seen}
	body := `{"email":"jane@customer.example","message":"When is the refund?","source":"site:refunds","website":""}`
	c.check(t, "POST /api/v1/public/forms/{workspace_slug}", "web form", f.submit(f.slugA, body, "https://shop.example.test", "192.0.2.160"))
	c.check(t, "POST /api/v1/public/forms/{workspace_slug}", "web form refused", f.submit(f.slugA, `{}`, "https://evil.example.test", "192.0.2.161"))
	channel := queryString(t, f.pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='web_form'`, f.workspaceA)
	for suffix, route := range map[string]string{"": "POST /api/v1/public/web-forms/{channel_id}",
		"/suggestions": "POST /api/v1/public/web-forms/{channel_id}/suggestions",
		"/avoided":     "POST /api/v1/public/web-forms/{channel_id}/avoided"} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/web-forms/"+channel+suffix, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://shop.example.test")
		req.RemoteAddr = "192.0.2.162:4000"
		c.check(t, route, "web form channel "+suffix, serve(f.api, req))
	}
}

func checkRatingPage(t *testing.T, seen map[string]bool) {
	d := newRatingDesk(t)
	c := publicCheck{site: helpCenterSite(d.api), seen: seen}
	conversation := d.answered(t, d.adminA, d.secretA, "Order 4521 never arrived")
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	token := d.token(t, conversation)
	for _, locale := range publicLocales {
		for _, path := range []string{"/r/" + token, "/r/" + strings.Repeat("x", 22)} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept-Language", locale)
			c.check(t, "GET /r/{token}", locale+" "+path, serve(d.api, req))
		}
	}
	c.check(t, "POST /r/{token}", "rate", ratingPost(t, d.api, token, url.Values{"v": {"good"}}, nil))
	c.check(t, "GET /r/{token}", "rated", ratingGet(t, d.api, token, "?done=1"))
}

func checkFeedbackPage(t *testing.T, seen map[string]bool) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	_, _, token := d.sentByAI(t)
	c := publicCheck{site: helpCenterSite(d.api), seen: seen}
	for _, locale := range publicLocales {
		for _, path := range []string{"/f/" + token, "/f/" + strings.Repeat("x", 22)} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept-Language", locale)
			c.check(t, "GET /f/{token}", locale+" "+path, serve(d.api, req))
		}
	}
	c.check(t, "POST /f/{token}", "answer", feedbackPost(t, d.api, token, "helped"))
	c.check(t, "GET /f/{token}", "answered", feedbackGet(t, d.api, token, "?done=1"))
}
