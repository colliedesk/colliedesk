package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/requestmail"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// requestFile is a file a visitor attaches to the request form.
type requestFile struct {
	Name, Type string
	Data       []byte
}

// postRequest posts the Submit a request form the way a browser does: multipart, fields in the page's
// order, from origin ("" sends none).
func postRequest(site http.Handler, path string, fields map[string]string, files []requestFile, origin, client string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range []string{"email", "subject", "description"} {
		if value, ok := fields[name]; ok {
			_ = writer.WriteField(name, value)
		}
	}
	for _, file := range files {
		header := make(map[string][]string)
		header["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="files"; filename=%q`, file.Name)}
		header["Content-Type"] = []string{file.Type}
		part, _ := writer.CreatePart(header)
		_, _ = part.Write(file.Data)
	}
	_ = writer.WriteField("website", fields["website"])
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.RemoteAddr, req.Host = client+":4242", testOriginHost
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	return serve(site, req)
}

// postPage posts a plain form of the request pages (a confirmation, a sign-in, a sign-out).
func postPage(site http.Handler, path string, form url.Values, origin, client string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return postVote(site, path, form, origin, client, cookies...)
}

// visitWith loads a help center address with cookies.
func visitWith(site http.Handler, path, client string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr, req.Host = client+":4242", testOriginHost
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	return serve(site, req)
}

// recordingRelay is the mail relay the request emails go to, an external boundary.
type recordingRelay struct {
	mu   sync.Mutex
	sent []string
}

func (r *recordingRelay) Send(_ context.Context, _ string, to []string, message []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, to[0]+"\n"+string(message))
	return nil
}

// requestLink matches the link an email of the request pages carries.
var requestLink = regexp.MustCompile(`https?://\S+/requests/(?:confirm|sign-in)/[A-Za-z0-9_-]{43}`)

// sendRequestEmails runs the request emails' sender once and returns the emails it sent.
func sendRequestEmails(t *testing.T, pool *pgxpool.Pool, relay *recordingRelay) []string {
	t.Helper()
	before := len(relay.sent)
	sender := requestmail.Sender{Store: store.New(pool), Mailer: relay, From: "noreply@mail.requests.example"}
	if _, err := sender.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	return relay.sent[before:]
}

// linkPath is the path of an email's link on the test origin.
func linkPath(t *testing.T, mail string) string {
	t.Helper()
	link := requestLink.FindString(strings.ReplaceAll(mail, "=\r\n", ""))
	if link == "" {
		t.Fatalf("no request link in the email:\n%s", mail)
	}
	return strings.TrimPrefix(link, testOrigin)
}

// cookieOf is the session cookie of My requests a response set.
func cookieOf(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if strings.Contains(cookie.Name, "cd_requests_") && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatalf("no My requests cookie set: %v", response.Header()["Set-Cookie"])
	return nil
}

func wantRequestHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	// What the client gets: headers changed after the status was written are not sent.
	header := response.Result().Header
	for name, want := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "same-origin", "X-Robots-Tag": "noindex"} {
		if got := header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if policy := header.Get("Content-Security-Policy"); !strings.Contains(policy, "script-src 'none'") {
		t.Errorf("Content-Security-Policy = %q, want script-src 'none'", policy)
	}
	if strings.Contains(response.Body.String(), "<script") {
		t.Errorf("a request page has a script:\n%s", response.Body.String())
	}
}

func turnRequestsOn(t *testing.T, api http.Handler, admin string) {
	t.Helper()
	kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Alpha help", "locale": "en", "request_form": true}, admin, http.StatusOK, nil)
}

func shaOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// A visitor sends a request with a subject and two files; it waits, never a conversation, until they
// confirm it from the email sent to the address they typed. Confirmed, it is a conversation with both
// files, the visitor is signed in to My requests on it, and an agent of a trial workspace can reply:
// the address is proven. The reply shows in My requests as text. Another browser sees nothing of it.
func TestAVisitorSubmitsARequestWithTwoFilesConfirmsItAndSeesTheTrialTeamsReply(t *testing.T) {
	f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
	site := helpCenterSite(f.api)
	relay := &recordingRelay{}
	slug := workspaceSlug(t, f.api, f.adminA)
	base := "/help/" + slug
	turnRequestsOn(t, f.api, f.adminA)

	form := visit(site, base+"/requests/new", "192.0.2.80")
	wantPage(t, form, http.StatusOK, []string{"<h1>Submit a request</h1>", `enctype="multipart/form-data"`, `name="website"`, "Up to 5 files, 10 MB each.",
		`href="` + base + `/requests"`}, nil)
	wantRequestHeaders(t, form)
	home := visit(site, base, "192.0.2.80")
	wantPage(t, home, http.StatusOK, []string{`href="` + base + `/requests/new">Submit a request</a>`, `href="` + base + `/requests">My requests</a>`}, nil)

	invoice, photo := []byte("%PDF-1.4 invoice 2026-12"), bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 1000)
	files := []requestFile{{Name: "invoice-AC-20931.pdf", Type: "application/pdf", Data: invoice}, {Name: "Ảnh chụp màn hình.png", Type: "image/png", Data: photo}}
	fields := map[string]string{"email": "Jane@Example.com", "subject": "Refund for annual plan", "description": "I cancelled yesterday.\nWhen is the refund?"}
	sent := postRequest(site, base+"/requests/new", fields, files, testOrigin, "192.0.2.80")
	wantSeeOther(t, sent, base+"/requests/sent")
	wantPage(t, visit(site, base+"/requests/sent", "192.0.2.80"), http.StatusOK, []string{"Check your inbox"}, nil)
	// A second press of Send keeps one request and sends no second email.
	wantSeeOther(t, postRequest(site, base+"/requests/new", fields, files, testOrigin, "192.0.2.80"), base+"/requests/sent")

	if got := queryString(t, f.pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, f.workspaceA); got != "0" {
		t.Fatalf("conversations before the confirmation = %s, want 0", got)
	}
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM help_center_requests WHERE workspace_id=$1`, f.workspaceA); got != "1" {
		t.Fatalf("waiting requests = %s, want 1", got)
	}
	mails := sendRequestEmails(t, f.pool, relay)
	if len(mails) != 1 || !strings.HasPrefix(mails[0], "jane@example.com\n") {
		t.Fatalf("emails = %q, want one to jane@example.com", mails)
	}
	for _, private := range []string{"Refund for annual plan", "When is the refund", "invoice-AC"} {
		if strings.Contains(mails[0], private) {
			t.Fatalf("the email repeats what the visitor typed (%q):\n%s", private, mails[0])
		}
	}
	if !strings.Contains(mails[0], "Alpha help via Colliedesk") || !strings.Contains(mails[0], "Subject: Confirm your request to Alpha help") {
		t.Fatalf("email sender or subject:\n%s", mails[0])
	}
	confirmPath := linkPath(t, mails[0])

	// Opening the link confirms nothing: a mail scanner may open it.
	page := visit(site, confirmPath, "192.0.2.81")
	wantPage(t, page, http.StatusOK, []string{"Confirm your request", "Refund for annual plan", "2 files", `<button type="submit" class="request-primary">Confirm request</button>`}, nil)
	wantRequestHeaders(t, page)
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, f.workspaceA); got != "0" {
		t.Fatalf("opening the link opened %s conversations", got)
	}
	if response := postPage(site, confirmPath, url.Values{}, "", "192.0.2.81"); response.Code != http.StatusForbidden {
		t.Fatalf("a confirmation from no origin: %d, want 403", response.Code)
	}
	confirmed := postPage(site, confirmPath, url.Values{}, testOrigin, "192.0.2.81")
	if confirmed.Code != http.StatusSeeOther {
		t.Fatalf("confirm: %d %s", confirmed.Code, confirmed.Body.String())
	}
	session := cookieOf(t, confirmed)
	if !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Domain != "" {
		t.Fatalf("session cookie = %+v, want HttpOnly, SameSite=Lax, host-only", session)
	}
	var conversation, number string
	if err := f.pool.QueryRow(context.Background(), `SELECT id::text, number::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, f.workspaceA).
		Scan(&conversation, &number); err != nil {
		t.Fatal(err)
	}
	if location := confirmed.Header().Get("Location"); location != base+"/requests/"+number+"?confirmed=1" {
		t.Fatalf("confirm moves to %q, want the request", location)
	}
	// Confirming again opens nothing more, and signs nobody in: an old email may be forwarded or shared.
	again := postPage(site, confirmPath, url.Values{}, testOrigin, "192.0.2.83")
	wantPage(t, again, http.StatusOK, []string{"This request is already confirmed", `href="` + base + `/requests"`}, nil)
	if cookies := again.Result().Cookies(); len(cookies) != 0 || queryString(t, f.pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, f.workspaceA) != "1" {
		t.Fatalf("a second confirmation set %v, conversations %s", cookies,
			queryString(t, f.pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, f.workspaceA))
	}

	var subject, via, authentication, submitted, contact, tags string
	if err := f.pool.QueryRow(context.Background(), `SELECT c.subject, m.email_meta->>'via', m.email_meta->>'authentication', COALESCE(m.email_meta->>'submitted_at',''), k.email,
			(SELECT string_agg(g.name, ',') FROM conversation_tags x JOIN tags g ON g.id=x.tag_id WHERE x.conversation_id=c.id)
		FROM conversations c JOIN contacts k ON k.id=c.contact_id JOIN messages m ON m.conversation_id=c.id AND m.kind='incoming' WHERE c.id=$1`, conversation).
		Scan(&subject, &via, &authentication, &submitted, &contact, &tags); err != nil {
		t.Fatal(err)
	}
	if subject != "Refund for annual plan" || via != "help_center" || authentication != "pass" || submitted == "" || contact != "jane@example.com" || tags != "help-center-request" {
		t.Fatalf("conversation: subject=%q via=%q auth=%q submitted=%q contact=%q tags=%q", subject, via, authentication, submitted, contact, tags)
	}
	rows, err := f.pool.Query(context.Background(), `SELECT a.filename, a.sha256 FROM attachments a JOIN messages m ON m.id=a.message_id WHERE m.conversation_id=$1 ORDER BY a.filename`, conversation)
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string]string{}
	for rows.Next() {
		var name, sum string
		if err := rows.Scan(&name, &sum); err != nil {
			t.Fatal(err)
		}
		stored[name] = sum
	}
	rows.Close()
	if len(stored) != 2 || stored["invoice-AC-20931.pdf"] != shaOf(invoice) || stored["Ảnh chụp màn hình.png"] != shaOf(photo) {
		t.Fatalf("the conversation's files = %v, want both with their bytes", stored)
	}
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM help_center_requests WHERE workspace_id=$1 AND subject IS NULL AND description IS NULL AND conversation_id=$2`,
		f.workspaceA, conversation); got != "1" {
		t.Fatal("the confirmed request still keeps its text")
	}
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM help_center_request_files WHERE workspace_id=$1`, f.workspaceA); got != "0" {
		t.Fatalf("file rows of the confirmed request = %s, want none", got)
	}

	// The trial may reply: the visitor proved the address.
	reply := request(t, f.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages",
		map[string]any{"kind": "outgoing", "body": "Your refund is approved.\n<script>alert(1)</script>"}, f.adminA, nil)
	if reply.Code != http.StatusCreated {
		t.Fatalf("trial reply to a confirmed request: %d %s, want 201", reply.Code, reply.Body.String())
	}
	note := request(t, f.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "note", "body": "Internal: VIP customer"}, f.adminA, nil)
	if note.Code != http.StatusCreated {
		t.Fatalf("note: %d %s", note.Code, note.Body.String())
	}
	mine := visitWith(site, base+"/requests/"+number+"?confirmed=1", "192.0.2.81", session)
	wantPage(t, mine, http.StatusOK, []string{"Request confirmed.", "<h1>Refund for annual plan</h1>", "I cancelled yesterday.", "Your refund is approved.",
		"&lt;script&gt;alert(1)&lt;/script&gt;", "invoice-AC-20931.pdf", "jane@example.com"}, []string{"Internal: VIP customer", "<script>alert"})
	wantRequestHeaders(t, mine)
	list := visitWith(site, base+"/requests", "192.0.2.81", session)
	wantPage(t, list, http.StatusOK, []string{"Refund for annual plan", `href="` + base + "/requests/" + number + `"`}, nil)

	// Another browser sees nothing of it.
	stranger := visit(site, base+"/requests/"+number, "192.0.2.82")
	if stranger.Code != http.StatusSeeOther || strings.Contains(stranger.Body.String(), "Refund") {
		t.Fatalf("a browser without the session: %d %s", stranger.Code, stranger.Body.String())
	}
	wantPage(t, visit(site, base+"/requests", "192.0.2.82"), http.StatusOK, []string{"Email me a sign-in link"}, []string{"Refund for annual plan"})

	// Signed out, the cookie opens nothing any more.
	out := postPage(site, base+"/requests/sign-out", url.Values{}, testOrigin, "192.0.2.81", session)
	wantSeeOther(t, out, base+"/requests")
	if response := visitWith(site, base+"/requests/"+number, "192.0.2.81", session); response.Code != http.StatusSeeOther {
		t.Fatalf("after sign out the request opens: %d", response.Code)
	}
}
