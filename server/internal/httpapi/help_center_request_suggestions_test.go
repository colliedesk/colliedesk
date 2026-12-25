package httpapi_test

import (
	"bytes"
	"fmt"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// postRequestPage posts a request page's form as the page does (multipart, fields in order), from a browser.
func postRequestPage(site http.Handler, path string, fields [][2]string, file *requestFile, agent, client string) *httptest.ResponseRecorder {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		_ = writer.WriteField(field[0], field[1])
	}
	if file != nil {
		header := map[string][]string{"Content-Disposition": {fmt.Sprintf(`form-data; name="files"; filename=%q`, file.Name)}, "Content-Type": {file.Type}}
		part, _ := writer.CreatePart(header)
		_, _ = part.Write(file.Data)
	}
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.RemoteAddr, req.Host = client+":4242", testOriginHost
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Origin", testOrigin)
	if agent != "" {
		req.Header.Set("User-Agent", agent)
	}
	return serve(site, req)
}

var hiddenField = regexp.MustCompile(`<input type="hidden" name="([a-z]+)" value="([^"]*)">`)

// hiddenOf is the value of the first hidden field name of a page.
func hiddenOf(t *testing.T, page *httptest.ResponseRecorder, name string) string {
	t.Helper()
	for _, match := range hiddenField.FindAllStringSubmatch(page.Body.String(), -1) {
		if match[1] == name {
			return html.UnescapeString(match[2])
		}
	}
	t.Fatalf("no hidden field %s on the page:\n%s", name, page.Body.String())
	return ""
}

// A visitor whose request matches articles is shown up to three of them before it goes, on a page of
// its own with no script: only articles a reader may open, the request kept under them. "This answered
// my question" counts one request avoided per list shown whatever is pressed, never for a bot, and sends
// nothing; sending the request after all takes it back. A request with a file, one that matches nothing,
// one sent from the page and a help center that turned suggestions off go at once, as before.
func TestRequestFormSuggestsArticlesBeforeSending(t *testing.T) {
	f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
	site := helpCenterSite(f.api)
	slug := workspaceSlug(t, f.api, f.adminA)
	base := "/help/" + slug
	turnRequestsOn(t, f.api, f.adminA)
	billing := kbCollection(t, f.api, f.adminA, map[string]any{"name": "Billing"})
	internal := kbCollection(t, f.api, f.adminA, map[string]any{"name": "Internal", "visibility": "agents"})
	article := func(collection, title, body string) kbArticleView {
		return kbArticle(t, f.api, f.adminA, map[string]any{"collection_id": collection, "title": title, "status": "published", "body_md": body})
	}
	refund := article(billing.ID, "Refund a duplicate charge", "Open the invoice, pick the duplicate charge and press refund. The money reaches the card in five days.")
	article(billing.ID, "Change the invoice address", "Type the address printed on every invoice.")
	article(internal.ID, "Refund duplicate charge override for staff", "Staff only: refund duplicate charge.")
	export := article(billing.ID, "Export your data", "Download an archive of every conversation.")
	avoided := func() string {
		return queryString(t, f.pool, `SELECT count(*)::text FROM kb_requests_avoided WHERE workspace_id=$1`, f.workspaceA)
	}
	waiting := func() string {
		return queryString(t, f.pool, `SELECT count(*)::text FROM help_center_requests WHERE workspace_id=$1`, f.workspaceA)
	}
	request := [][2]string{{"email", "jane@example.com"}, {"subject", "Charged twice"}, {"description", "Please refund the duplicate charge on my card."}, {"website", ""}}

	before := postRequestPage(site, base+"/requests/new", request, nil, browserAgent, "192.0.2.90")
	wantPage(t, before, http.StatusOK, []string{"<h1>Before you send</h1>", "Refund a duplicate charge", `target="_blank" rel="noopener"`,
		"This answered my question", "Send my request", "Edit request", "Please refund the duplicate charge on my card."},
		[]string{"override for staff"})
	wantRequestHeaders(t, before)
	if got := waiting(); got != "0" {
		t.Fatalf("Before you send stored %s requests", got)
	}
	token := hiddenOf(t, before, "token")
	press := func(number int64, token, agent string) *httptest.ResponseRecorder {
		return postRequestPage(site, base+"/requests/avoided", [][2]string{{"token", token}, {"article", fmt.Sprint(number)}, {"title", "Refund a duplicate charge"},
			{"email", "jane@example.com"}, {"subject", "Charged twice"}, {"description", "Please refund the duplicate charge on my card."}}, nil, agent, "192.0.2.90")
	}
	glad := press(refund.Number, token, browserAgent)
	wantPage(t, glad, http.StatusOK, []string{"<h1>Glad it helped</h1>", "Your request was not sent.", fmt.Sprintf(`href="%s/a/%d"`, base, refund.Number), "Need us after all?"}, nil)
	wantRequestHeaders(t, glad)
	if got := avoided(); got != "1" {
		t.Fatalf("requests avoided after one press = %s, want 1", got)
	}
	// Pressed again, or Back and another article of the same list: still one.
	press(refund.Number, token, browserAgent)
	press(refund.Number+1, token, browserAgent)
	if got := avoided(); got != "1" {
		t.Fatalf("requests avoided after three presses of one list = %s, want 1", got)
	}
	// A forged token, an article the list did not show (one that exists) and an expired token count nothing.
	other := hiddenOf(t, postRequestPage(site, base+"/requests/new", request, nil, browserAgent, "192.0.2.91"), "token")
	press(export.Number, other, browserAgent)
	if got := avoided(); got != "1" {
		t.Fatalf("an article the list did not show counted: %s", got)
	}
	expired := hiddenOf(t, postRequestPage(site, base+"/requests/new", request, nil, browserAgent, "192.0.2.89"), "token")
	other = hiddenOf(t, postRequestPage(site, base+"/requests/new", request, nil, browserAgent, "192.0.2.88"), "token")
	press(refund.Number, other[:len(other)-2]+"xx", browserAgent)
	// A bot's press counts nothing.
	press(refund.Number, other, "Googlebot/2.1 (+http://www.google.com/bot.html)")
	if got := avoided(); got != "1" {
		t.Fatalf("a forged token, a foreign article or a bot counted: %s requests avoided", got)
	}

	// Sent after all, with the list's token: the request goes and its request avoided is taken back.
	sent := postRequestPage(site, base+"/requests/new", append(request[:3:3], [2]string{"suggested", token}), nil, browserAgent, "192.0.2.90")
	wantSeeOther(t, sent, base+"/requests/sent")
	if got := avoided(); got != "0" {
		t.Fatalf("sending after all left %s requests avoided", got)
	}
	if got := waiting(); got != "1" {
		t.Fatalf("waiting requests = %s, want 1", got)
	}
	// A list's token counts for 2 hours.
	f.clock.set(f.clock.Now().Add(2*time.Hour + time.Minute))
	press(refund.Number, expired, browserAgent)
	if got := avoided(); got != "0" {
		t.Fatalf("a token past its 2 hours counted: %s", got)
	}

	// Edit request: the form again with the text and the token, so the articles are not shown twice.
	edit := postRequestPage(site, base+"/requests/new", append(request[:3:3], [2]string{"suggested", other}, [2]string{"step", "edit"}), nil, browserAgent, "192.0.2.92")
	wantPage(t, edit, http.StatusOK, []string{"<h1>Submit a request</h1>", `value="Charged twice"`, `name="suggested" value="` + html.EscapeString(other) + `"`}, []string{"Before you send"})

	// A file, words no article holds, and a help center that turned suggestions off: the request goes.
	file := &requestFile{Name: "receipt.pdf", Type: "application/pdf", Data: []byte("%PDF-1.4 receipt")}
	wantSeeOther(t, postRequestPage(site, base+"/requests/new", [][2]string{{"email", "ann@example.com"}, {"subject", "Charged twice"},
		{"description", "Please refund the duplicate charge."}}, file, browserAgent, "192.0.2.93"), base+"/requests/sent")
	wantSeeOther(t, postRequestPage(site, base+"/requests/new", [][2]string{{"email", "bob@example.com"}, {"subject", "Zebra"},
		{"description", "Quokka xylophone."}}, nil, browserAgent, "192.0.2.94"), base+"/requests/sent")
	kbCall(t, f.api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Alpha help", "locale": "en", "request_suggestions": false}, f.adminA, http.StatusOK, nil)
	wantSeeOther(t, postRequestPage(site, base+"/requests/new", [][2]string{{"email", "cy@example.com"}, {"subject", "Charged twice"},
		{"description", "Please refund the duplicate charge on my card."}}, nil, browserAgent, "192.0.2.95"), base+"/requests/sent")
	var center struct {
		RequestSuggestions bool `json:"request_suggestions"`
	}
	kbCall(t, f.api, http.MethodGet, "/api/v1/help-center", nil, f.adminA, http.StatusOK, &center)
	if center.RequestSuggestions {
		t.Fatal("request_suggestions is still on after turning it off")
	}
}

// A list's token counts on the help center that showed it only: pressed on another workspace's help
// center with an article number that exists there, it counts nothing on either.
func TestRequestAvoidedTokenOfAnotherWorkspaceCountsNothing(t *testing.T) {
	f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
	site := helpCenterSite(f.api)
	baseA, baseB := "/help/"+workspaceSlug(t, f.api, f.adminA), "/help/"+workspaceSlug(t, f.api, f.adminB)
	turnRequestsOn(t, f.api, f.adminA)
	turnRequestsOn(t, f.api, f.adminB)
	for _, admin := range []string{f.adminA, f.adminB} {
		collection := kbCollection(t, f.api, admin, map[string]any{"name": "Billing"})
		kbArticle(t, f.api, admin, map[string]any{"collection_id": collection.ID, "title": "Refund a duplicate charge", "status": "published",
			"body_md": "Press refund for the duplicate charge."})
	}
	request := [][2]string{{"email", "jane@example.com"}, {"subject", "Duplicate charge"}, {"description", "Refund the duplicate charge please."}}
	page := postRequestPage(site, baseA+"/requests/new", request, nil, browserAgent, "192.0.2.96")
	wantPage(t, page, http.StatusOK, []string{"Before you send"}, nil)
	token, number := hiddenOf(t, page, "token"), hiddenOf(t, page, "article")
	wantPage(t, postRequestPage(site, baseB+"/requests/avoided", [][2]string{{"token", token}, {"article", number}}, nil, browserAgent, "192.0.2.96"),
		http.StatusOK, []string{"Glad it helped"}, nil)
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM kb_requests_avoided`); got != "0" {
		t.Fatalf("a token of workspace A counted %s requests avoided on workspace B's help center", got)
	}
	// From another site, a press is refused before anything is read.
	req := httptest.NewRequest(http.MethodPost, baseA+"/requests/avoided", strings.NewReader("token=x&article=1"))
	req.Host, req.RemoteAddr = testOriginHost, "192.0.2.97:4242"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	if response := serve(site, req); response.Code != http.StatusForbidden {
		t.Fatalf("a press from another origin: %d, want 403", response.Code)
	}
}

// Past a client address's 10 presses an hour, "This answered my question" still shows Glad it helped
// (a customer behind a busy office address did nothing wrong) and counts nothing more.
func TestRequestAvoidedPastTheLimitStillSaysGladItHelped(t *testing.T) {
	f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
	site := helpCenterSite(f.api)
	base := "/help/" + workspaceSlug(t, f.api, f.adminA)
	turnRequestsOn(t, f.api, f.adminA)
	billing := kbCollection(t, f.api, f.adminA, map[string]any{"name": "Billing"})
	refund := kbArticle(t, f.api, f.adminA, map[string]any{"collection_id": billing.ID, "title": "Refund a duplicate charge", "status": "published",
		"body_md": "Open the invoice and press refund for the duplicate charge."})
	request := [][2]string{{"email", "jane@example.com"}, {"subject", "Duplicate charge"}, {"description", "Refund the duplicate charge please."}}
	for press := 1; press <= 11; press++ {
		token := hiddenOf(t, postRequestPage(site, base+"/requests/new", request, nil, browserAgent, fmt.Sprintf("192.0.2.%d", 100+press)), "token")
		glad := postRequestPage(site, base+"/requests/avoided", [][2]string{{"token", token}, {"article", fmt.Sprint(refund.Number)}}, nil, browserAgent, "198.51.100.77")
		wantPage(t, glad, http.StatusOK, []string{"Glad it helped"}, nil)
	}
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM kb_requests_avoided WHERE workspace_id=$1`, f.workspaceA); got != "10" {
		t.Fatalf("11 presses from one address counted %s, want the 10 of its hour", got)
	}
}
