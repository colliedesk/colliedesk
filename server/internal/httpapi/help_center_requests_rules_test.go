package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

var janeRequest = map[string]string{"email": "jane@example.com", "subject": "Refund for annual plan", "description": "When is the refund?"}

// The form refuses what it cannot keep and says so field by field, keeping the text; a post from
// another origin is refused before its body is read; a robot that fills the hidden field gets the page a
// person gets and nothing is kept; past 5 posts a minute from one address it is busy; off, it is a 404.
func TestTheRequestFormRefusesWhatItCannotKeep(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Requests Echo", "admin@requests-echo.example.com")
	workspace, base := workspaceID(t, api, admin), "/help/"+workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	kept := func() string {
		return queryString(t, pool, `SELECT count(*)::text FROM help_center_requests WHERE workspace_id=$1`, workspace)
	}

	if response := postRequest(site, base+"/requests/new", janeRequest, nil, "https://evil.example", "192.0.2.90"); response.Code != http.StatusForbidden {
		t.Fatalf("a post from another origin: %d, want 403", response.Code)
	}
	trapped := map[string]string{"email": "bot@spam.example", "subject": "Cheap", "description": "Buy", "website": "https://spam.example"}
	wantSeeOther(t, postRequest(site, base+"/requests/new", trapped, nil, testOrigin, "192.0.2.91"), base+"/requests/sent")
	if kept() != "0" {
		t.Fatal("a robot's post was kept")
	}

	six := make([]requestFile, 6)
	for i := range six {
		six[i] = requestFile{Name: fmt.Sprintf("photo-%d.png", i), Type: "image/png", Data: []byte(fmt.Sprintf("png %d", i))}
	}
	refused := postRequest(site, base+"/requests/new", janeRequest, six, testOrigin, "192.0.2.92")
	wantPage(t, refused, http.StatusUnprocessableEntity, []string{"<title>Error: Submit a request", "Check 1 field", "Attach 5 files or fewer: you chose 6.",
		"Attach the files again: this page can’t keep them.", `value="jane@example.com"`, "When is the refund?", `aria-invalid="true"`}, nil)
	wantRequestHeaders(t, refused)

	bad := map[string]string{"email": "jane@example", "subject": "", "description": "", "website": ""}
	wantPage(t, postRequest(site, base+"/requests/new", bad, nil, testOrigin, "192.0.2.93"), http.StatusUnprocessableEntity,
		[]string{"Check 3 fields", "Enter an email address like name@example.com.", "Add a subject.", "Describe what you need: the description is empty.", `href="#r-email"`}, nil)
	large := []requestFile{{Name: "video.mov", Type: "video/quicktime", Data: bytes.Repeat([]byte("x"), 10<<20+1)}}
	wantPage(t, postRequest(site, base+"/requests/new", janeRequest, large, testOrigin, "192.0.2.94"), http.StatusUnprocessableEntity,
		[]string{"video.mov is larger than 10 MB."}, nil)
	if kept() != "0" {
		t.Fatalf("refused posts kept %s requests", kept())
	}

	// Five posts a minute from one address; the sixth is busy.
	for i := 0; i < 5; i++ {
		postRequest(site, base+"/requests/new", bad, nil, testOrigin, "192.0.2.95")
	}
	if response := postRequest(site, base+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.95"); response.Code != http.StatusTooManyRequests {
		t.Fatalf("the sixth post in a minute: %d, want 429", response.Code)
	}

	kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Echo help", "locale": "en", "request_form": false}, admin, http.StatusOK, nil)
	wantPage(t, visit(site, base+"/requests/new", "192.0.2.96"), http.StatusNotFound, nil, []string{"Submit a request"})
	if response := postRequest(site, base+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.96"); response.Code != http.StatusNotFound {
		t.Fatalf("a post while requests are off: %d, want 404", response.Code)
	}
	wantPage(t, visit(site, base, "192.0.2.96"), http.StatusOK, nil, []string{"/requests/new"})
}

// One address gets at most 3 emails of request pages an hour from every workspace of the server: past
// that the form comes back with the text kept, saying so with the contact link, and nothing is saved.
func TestRequestEmailsToOneAddressAreCappedAcrossWorkspaces(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	adminA := createSession(t, api, service, "Requests Foxtrot", "admin@requests-foxtrot.example.com")
	adminB := createSession(t, api, service, "Requests Golf", "admin@requests-golf.example.com")
	turnRequestsOn(t, api, adminA)
	turnRequestsOn(t, api, adminB)
	if _, err := pool.Exec(context.Background(), `UPDATE help_centers SET contact_url='mailto:help@golf.example' WHERE workspace_id=$1`, workspaceID(t, api, adminB)); err != nil {
		t.Fatal(err)
	}
	baseA, baseB := "/help/"+workspaceSlug(t, api, adminA), "/help/"+workspaceSlug(t, api, adminB)
	for i, subject := range []string{"One", "Two", "Three"} {
		fields := map[string]string{"email": "victim@example.com", "subject": subject, "description": "x"}
		wantSeeOther(t, postRequest(site, baseA+"/requests/new", fields, nil, testOrigin, fmt.Sprintf("192.0.2.%d", 100+i)), baseA+"/requests/sent")
	}
	limited := postRequest(site, baseB+"/requests/new", map[string]string{"email": "victim@example.com", "subject": "Four", "description": "x"}, nil, testOrigin, "192.0.2.104")
	wantPage(t, limited, http.StatusTooManyRequests, []string{"We could not send the email now", "Too many emails went out from this help center or to this address today.",
		`<a href="mailto:help@golf.example">`, `value="victim@example.com"`}, nil)
	if got := queryString(t, pool, `SELECT count(*)::text FROM help_center_requests WHERE workspace_id=$1`, workspaceID(t, api, adminB)); got != "0" {
		t.Fatalf("a capped request was kept (%s)", got)
	}
	// Another address still goes.
	wantSeeOther(t, postRequest(site, baseB+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.105"), baseB+"/requests/sent")
}

// A trial workspace sends at most 50 emails of its request pages a day.
func TestATrialWorkspaceSendsAtMost50RequestEmailsADay(t *testing.T) {
	f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
	site := helpCenterSite(f.api)
	turnRequestsOn(t, f.api, f.adminA)
	base := "/help/" + workspaceSlug(t, f.api, f.adminA)
	channel := queryString(t, f.pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, f.workspaceA)
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO help_center_requests(workspace_id,help_center_id,channel_id,email,subject,description,dedupe_hash,locale,page_address,site_title,expires_at)
		SELECT $1,primary_help_center_id($1),$2,'sender'||n||'@example.com','s','d',sha256(n::text::bytea),'en','https://x','t',now()+interval '7 days' FROM generate_series(1,50) n`,
		f.workspaceA, channel); err != nil {
		t.Fatal(err)
	}
	if response := postRequest(site, base+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.110"); response.Code != http.StatusTooManyRequests {
		t.Fatalf("the 51st email of a trial day: %d, want 429", response.Code)
	}
}

// A request is waited for 7 days: then its link says so, and the sweep deletes it with its files.
func TestAnUnconfirmedRequestExpiresAndIsSweptWithItsFiles(t *testing.T) {
	objects, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { mailingConfig(config); config.Attachments = objects })
	site := helpCenterSite(api)
	relay := &recordingRelay{}
	admin := createSession(t, api, service, "Requests Hotel", "admin@requests-hotel.example.com")
	workspace, base := workspaceID(t, api, admin), "/help/"+workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	files := []requestFile{{Name: "late.txt", Type: "text/plain", Data: []byte("a file nobody confirmed")}}
	wantSeeOther(t, postRequest(site, base+"/requests/new", janeRequest, files, testOrigin, "192.0.2.120"), base+"/requests/sent")
	confirmPath := linkPath(t, sendRequestEmails(t, pool, relay)[0])
	key := queryString(t, pool, `SELECT storage_key FROM help_center_request_files WHERE workspace_id=$1`, workspace)
	if _, err := pool.Exec(context.Background(), `UPDATE help_center_requests SET expires_at=now()-interval '1 minute' WHERE workspace_id=$1`, workspace); err != nil {
		t.Fatal(err)
	}
	wantPage(t, visit(site, confirmPath, "192.0.2.121"), http.StatusGone, []string{"This link has expired"}, nil)
	wantPage(t, postPage(site, confirmPath, url.Values{}, testOrigin, "192.0.2.121"), http.StatusGone, []string{"This link has expired"}, nil)
	swept, err := store.New(pool).WithObjects(objects).SweepHelpCenterRequests(context.Background())
	if err != nil || swept != 1 {
		t.Fatalf("sweep = %d, %v; want 1", swept, err)
	}
	if got := queryString(t, pool, `SELECT count(*)::text FROM help_center_requests WHERE workspace_id=$1`, workspace); got != "0" {
		t.Fatalf("requests after the sweep = %s", got)
	}
	if _, err := objects.Open(context.Background(), key); err == nil {
		t.Fatal("the expired request's file is still stored")
	}
	if got := queryString(t, pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, workspace); got != "0" {
		t.Fatalf("an unconfirmed request became %s conversations", got)
	}
}

// My requests signs in by a one-time link sent to the address; the page is the same for an address that
// has no request, and only an address with one gets an email. A session of one help center signs nobody
// in on another help center of the same origin, nor in another workspace; a number of another address's
// request is the 404 of one that does not exist; a confirmation link of another workspace too.
func TestMyRequestsShowsOnlyTheSignedInAddressOnItsOwnHelpCenter(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	relay := &recordingRelay{}
	adminA := createSession(t, api, service, "Requests India", "admin@requests-india.example.com")
	adminB := createSession(t, api, service, "Requests Juliet", "admin@requests-juliet.example.com")
	turnRequestsOn(t, api, adminA)
	turnRequestsOn(t, api, adminB)
	var hardware requestFormSetting
	kbCall(t, api, http.MethodPost, "/api/v1/help-centers", map[string]any{"name": "Hardware", "handle": "hardware", "locale": "en", "enabled": true}, adminA, http.StatusCreated, &hardware)
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+hardware.ID, map[string]any{"request_form": true}, adminA, http.StatusOK, nil)
	baseA, baseB := "/help/"+workspaceSlug(t, api, adminA), "/help/"+workspaceSlug(t, api, adminB)
	confirm := func(base, address, subject, client string) (string, string) {
		t.Helper()
		fields := map[string]string{"email": address, "subject": subject, "description": "Details of " + subject}
		wantSeeOther(t, postRequest(site, base+"/requests/new", fields, nil, testOrigin, client), base+"/requests/sent")
		path := linkPath(t, sendRequestEmails(t, pool, relay)[0])
		response := postPage(site, path, url.Values{}, testOrigin, client)
		if response.Code != http.StatusSeeOther {
			t.Fatalf("confirm %s: %d %s", subject, response.Code, response.Body.String())
		}
		return path, strings.TrimSuffix(strings.TrimPrefix(response.Header().Get("Location"), base+"/requests/"), "?confirmed=1")
	}
	_, janeNumber := confirm(baseA, "jane@example.com", "Jane's refund", "192.0.2.130")
	_, lanNumber := confirm(baseA, "lan@example.com", "Lan's invoice", "192.0.2.131")
	confirmB, _ := confirm(baseB, "jane@example.com", "Jane at Juliet", "192.0.2.132")

	// Jane signs in on A's primary help center by a link.
	before := visit(site, baseA+"/requests", "192.0.2.133")
	wantPage(t, before, http.StatusOK, []string{"Sign in with the address you wrote from.", "Email me a sign-in link"}, nil)
	wantSeeOther(t, postPage(site, baseA+"/requests", url.Values{"email": {"Jane@Example.com"}}, testOrigin, "192.0.2.133"), baseA+"/requests/check")
	wantSeeOther(t, postPage(site, baseA+"/requests", url.Values{"email": {"nobody@example.com"}}, testOrigin, "192.0.2.133"), baseA+"/requests/check")
	mails := sendRequestEmails(t, pool, relay)
	if len(mails) != 1 || !strings.HasPrefix(mails[0], "jane@example.com\n") || !strings.Contains(mails[0], "Subject: Sign in to your requests on") {
		t.Fatalf("sign-in emails = %q, want one to jane", mails)
	}
	signIn := linkPath(t, mails[0])
	wantPage(t, visit(site, signIn, "192.0.2.133"), http.StatusOK, []string{"Sign in to My requests", "jane@example.com", ">Sign in</button>"}, nil)
	signed := postPage(site, signIn, url.Values{}, testOrigin, "192.0.2.133")
	wantSeeOther(t, signed, baseA+"/requests")
	session := cookieOf(t, signed)
	wantPage(t, postPage(site, signIn, url.Values{}, testOrigin, "192.0.2.133"), http.StatusGone, []string{"This sign-in link no longer works"}, nil)

	list := visitWith(site, baseA+"/requests", "192.0.2.133", session)
	wantPage(t, list, http.StatusOK, []string{"Signed in as <strong>jane@example.com</strong>", "Jane&#39;s refund"}, []string{"Lan&#39;s invoice", "Jane at Juliet"})
	wantPage(t, visitWith(site, baseA+"/requests/"+janeNumber, "192.0.2.133", session), http.StatusOK, []string{"Details of Jane"}, nil)
	wantPage(t, visitWith(site, baseA+"/requests/"+lanNumber, "192.0.2.133", session), http.StatusNotFound, nil, []string{"Lan&#39;s invoice", "Details of Lan"})
	// The same cookie on another help center of the origin, or another workspace, signs nobody in.
	for _, path := range []string{baseA + "/hardware/requests", baseB + "/requests"} {
		wantPage(t, visitWith(site, path, "192.0.2.133", session), http.StatusOK, []string{"Email me a sign-in link"}, []string{"Signed in as"})
	}
	// A confirmation link of workspace B on A's help center is a link of nothing, and its page sends no Referer elsewhere.
	crossed := visit(site, strings.Replace(confirmB, baseB, baseA, 1), "192.0.2.134")
	wantPage(t, crossed, http.StatusNotFound, nil, []string{"Jane at Juliet"})
	if got := crossed.Result().Header.Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("the 404 of a token sends Referrer-Policy %q, want same-origin", got)
	}
}

// The trial rule counts only what the server proved: a web form or a reply posted through the API never
// makes a message look like a confirmed request.
func TestOnlyAConfirmationMarksAMessageAsProvenByTheHelpCenter(t *testing.T) {
	f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
	contact := create(t, f.api, f.adminA, "/api/v1/contacts", map[string]any{"email": "forged@example.com", "name": "Forged"})
	conversation := create(t, f.api, f.adminA, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Forged request"})
	posted := request(t, f.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "incoming", "body": "hi",
		"email": map[string]any{"from": "forged@example.com", "via": "help_center", "authentication": "pass"}}, f.adminA, nil)
	if posted.Code < 400 {
		if got := queryString(t, f.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND email_meta->>'via'='help_center'`, conversation); got != "0" {
			t.Fatalf("the API stored a message marked as a confirmed request (%s)", got)
		}
	}
	wantStatus(t, f.reply(t, f.adminA, conversation), http.StatusForbidden, restrictedCode, "trial reply to a conversation the API marked")
}

// My requests shows only what went through the address: its own proven mail and the replies sent to
// it, and a ticket imported for it; never a note, a failed reply, a reply moved in from another
// customer's conversation, a conversation merged into another or marked spam, nor one whose only sign of
// the address was typed into a web form. Old Freshdesk ticket addresses lead to the request pages.
func TestMyRequestsShowsOnlyWhatWentThroughTheAddress(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	ctx := context.Background()
	admin := createSession(t, api, service, "Requests Kilo", "admin@requests-kilo.example.com")
	workspace, base := workspaceID(t, api, admin), "/help/"+workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	exec := func(sql string, args ...any) string {
		t.Helper()
		var out string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	jane := exec(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Jane','jane@example.com') RETURNING id::text`, workspace)
	other := exec(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Other','other@example.com') RETURNING id::text`, workspace)
	conversation := func(contact, subject, origin string) string {
		return exec(`INSERT INTO conversations(workspace_id,contact_id,subject,channel,origin) VALUES($1,$2,$3,'email',NULLIF($4,'')::jsonb) RETURNING id::text`, workspace, contact, subject, origin)
	}
	message := func(conversation, kind, body, meta string) string {
		return exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta) VALUES($1,$2,$3,$4,NULLIF($5,'')::jsonb) RETURNING id::text`, workspace, conversation, kind, body, meta)
	}
	mail := `{"from":"jane@example.com","authentication":"none","via":"platform","attachments":[]}`
	shown := conversation(jane, "Shown: mail from Jane", "")
	message(shown, "incoming", "Jane wrote this", mail)
	message(shown, "note", "Private note about Jane", "")
	failed := message(shown, "outgoing", "A reply that failed", "")
	exec(`INSERT INTO channel_outbox(workspace_id,message_id,channel_type,channel_id,status,last_error) VALUES($1,$2,'email',(SELECT id FROM channels WHERE workspace_id=$1 AND type='help_center_request'),'failed','x') RETURNING id::text`, workspace, failed)
	sent := message(shown, "outgoing", "A reply that went", "")
	exec(`INSERT INTO channel_outbox(workspace_id,message_id,channel_type,channel_id,status,sent_at) VALUES($1,$2,'email',(SELECT id FROM channels WHERE workspace_id=$1 AND type='help_center_request'),'sent',now()) RETURNING id::text`, workspace, sent)
	moved := message(shown, "outgoing", "A reply moved in from another customer", "")
	exec(`INSERT INTO channel_outbox(workspace_id,message_id,channel_type,channel_id,status,sent_at) VALUES($1,$2,'email',(SELECT id FROM channels WHERE workspace_id=$1 AND type='help_center_request'),'sent',now()) RETURNING id::text`, workspace, moved)
	source := conversation(other, "The other customer's", "")
	exec(`INSERT INTO message_moves(workspace_id,message_ids,from_conversation_id,to_conversation_id) VALUES($1,ARRAY[$2::uuid],$3,$4) RETURNING id::text`, workspace, moved, source, shown)
	typed := conversation(jane, "Hidden: typed into a web form", "")
	message(typed, "incoming", "Anyone can type an address", `{"from":"jane@example.com","authentication":"none","via":"web_form","attachments":[]}`)
	imported := conversation(jane, "Shown: from Freshdesk", `{"system":"freshdesk","external_id":"4211"}`)
	exec(`UPDATE messages SET origin='{"system":"freshdesk","external_id":"1"}' WHERE id=$1 RETURNING id::text`, message(imported, "incoming", "Old Freshdesk ticket", ""))
	merged := conversation(jane, "Hidden: merged away", "")
	message(merged, "incoming", "merged", mail)
	exec(`UPDATE conversations SET merged_into_id=$2 WHERE id=$1 RETURNING id::text`, merged, shown)
	spam := conversation(jane, "Hidden: spam", "")
	message(spam, "incoming", "spam", mail)
	exec(`UPDATE conversations SET status='spam' WHERE id=$1 RETURNING id::text`, spam)

	token, err := store.New(pool).OpenHelpCenterRequestSession(ctx, workspace, "", "jane@example.com", store.HelpCenterRequestPage{Locale: "en", Address: testOrigin + base, Title: "Kilo"})
	if err != nil {
		t.Fatal(err)
	}
	primary := queryString(t, pool, `SELECT id::text FROM help_centers WHERE workspace_id=$1 AND primary_help_center`, workspace)
	session := &http.Cookie{Name: requestCookieName(primary), Value: token}
	list := visitWith(site, base+"/requests", "192.0.2.140", session)
	wantPage(t, list, http.StatusOK, []string{"Shown: mail from Jane", "Shown: from Freshdesk", "From Freshdesk"}, []string{"Hidden:", "The other customer"})
	number := queryString(t, pool, `SELECT number::text FROM conversations WHERE id=$1`, shown)
	wantPage(t, visitWith(site, base+"/requests/"+number, "192.0.2.140", session), http.StatusOK, []string{"Jane wrote this", "A reply that went"},
		[]string{"Private note", "A reply that failed", "moved in from another customer"})
	for _, hidden := range []string{typed, merged, spam, source} {
		n := queryString(t, pool, `SELECT number::text FROM conversations WHERE id=$1`, hidden)
		wantPage(t, visitWith(site, base+"/requests/"+n, "192.0.2.140", session), http.StatusNotFound, nil, []string{"Hidden:", "The other customer"})
	}

	// The old portal's ticket pages lead to the request pages while they are on, home otherwise.
	for path, want := range map[string]string{"/support/tickets/new": base + "/requests/new", "/support/tickets/4211": base + "/requests", "/support/tickets": base + "/requests"} {
		response := visit(site, base+path, "192.0.2.141")
		if response.Code != http.StatusFound || response.Header().Get("Location") != testOrigin+want {
			t.Errorf("%s: %d to %q, want 302 to %q", path, response.Code, response.Header().Get("Location"), testOrigin+want)
		}
	}
}

// requestCookieName is the session cookie of My requests of a help center on the test origin (https,
// below /help/<slug>).
func requestCookieName(helpCenterID string) string {
	sum := sha256.Sum256([]byte(helpCenterID))
	return "__Secure-cd_requests_" + hex.EncodeToString(sum[:4])
}

// A confirmed request arrives like any new conversation: the workspace's arrival rules act on it.
func TestArrivalRulesActOnAConfirmedRequest(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	relay := &recordingRelay{}
	admin := createSession(t, api, service, "Requests Lima", "admin@requests-lima.example.com")
	workspace, base := workspaceID(t, api, admin), "/help/"+workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	billing := create(t, api, admin, "/api/v1/tags", map[string]any{"name": "billing"})
	addRule(t, api, admin, map[string]any{"name": "Example → billing", "conditions": []map[string]any{{"field": "from_domain", "value": "example.com"}},
		"actions": map[string]any{"tag_ids": []string{billing}, "priority": "urgent"}})
	wantSeeOther(t, postRequest(site, base+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.150"), base+"/requests/sent")
	confirmPath := linkPath(t, sendRequestEmails(t, pool, relay)[0])
	if response := postPage(site, confirmPath, url.Values{}, testOrigin, "192.0.2.150"); response.Code != http.StatusSeeOther {
		t.Fatalf("confirm: %d", response.Code)
	}
	got := queryString(t, pool, `SELECT c.priority||' '||(SELECT string_agg(g.name, ',' ORDER BY g.name) FROM conversation_tags x JOIN tags g ON g.id=x.tag_id WHERE x.conversation_id=c.id)
		FROM conversations c WHERE c.workspace_id=$1 AND c.channel='help_center_request'`, workspace)
	if got != "urgent billing,help-center-request" {
		t.Fatalf("the confirmed request = %q, want urgent with billing and help-center-request", got)
	}
}

// Asking for a sign-in link answers the same for every address, also once the caps hold an address's
// email back: whether an address has requests never shows.
func TestAskingForASignInLinkAnswersTheSameForEveryAddress(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	relay := &recordingRelay{}
	admin := createSession(t, api, service, "Requests Mike", "admin@requests-mike.example.com")
	base := "/help/" + workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	wantSeeOther(t, postRequest(site, base+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.160"), base+"/requests/sent")
	if response := postPage(site, linkPath(t, sendRequestEmails(t, pool, relay)[0]), url.Values{}, testOrigin, "192.0.2.160"); response.Code != http.StatusSeeOther {
		t.Fatalf("confirm: %d", response.Code)
	}
	answers := func(address string) []string {
		var got []string
		for i := 0; i < 5; i++ {
			response := postPage(site, base+"/requests", url.Values{"email": {address}}, testOrigin, fmt.Sprintf("192.0.2.%d", 170+i))
			got = append(got, fmt.Sprintf("%d %s", response.Code, response.Header().Get("Location")))
		}
		return got
	}
	jane, nobody := answers("jane@example.com"), answers("nobody@example.com")
	if strings.Join(jane, ",") != strings.Join(nobody, ",") {
		t.Fatalf("an address with requests answers %v, one without %v", jane, nobody)
	}
	if mails := sendRequestEmails(t, pool, relay); len(mails) == 0 || len(mails) > 2 {
		t.Fatalf("sign-in emails = %d, want 1 or 2 (the caps hold the rest back)", len(mails))
	}
}

// A confirmation link is no key to My requests: once confirmed, posting it again (a forwarded email,
// months later, after the sweep) signs nobody in.
func TestAConfirmationLinkSignsInOnlyOnce(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	relay := &recordingRelay{}
	admin := createSession(t, api, service, "Requests November", "admin@requests-november.example.com")
	workspace, base := workspaceID(t, api, admin), "/help/"+workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	wantSeeOther(t, postRequest(site, base+"/requests/new", janeRequest, nil, testOrigin, "192.0.2.180"), base+"/requests/sent")
	confirmPath := linkPath(t, sendRequestEmails(t, pool, relay)[0])
	if response := postPage(site, confirmPath, url.Values{}, testOrigin, "192.0.2.180"); response.Code != http.StatusSeeOther || len(response.Result().Cookies()) == 0 {
		t.Fatalf("confirm: %d", response.Code)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE help_center_requests SET created_at=now()-interval '30 days', expires_at=now()-interval '23 days',
		confirmed_at=now()-interval '30 days' WHERE workspace_id=$1`, workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := store.New(pool).SweepHelpCenterRequests(context.Background()); err != nil {
		t.Fatal(err)
	}
	replay := postPage(site, confirmPath, url.Values{}, testOrigin, "192.0.2.181")
	if cookies := replay.Result().Cookies(); len(cookies) != 0 || replay.Code == http.StatusSeeOther {
		t.Fatalf("an old confirmation link: %d %v, want no session", replay.Code, cookies)
	}
	wantPage(t, visitWith(site, base+"/requests", "192.0.2.181", replay.Result().Cookies()...), http.StatusOK, []string{"Email me a sign-in link"}, []string{"Refund for annual plan"})
}

// A contact merged into the address's contact brings its conversations, which were someone else's:
// My requests shows none of them, nor a message moved in from another customer's conversation, imported
// or not. Undone, the merge gives them back to their own address.
func TestMyRequestsShowsNothingOfAMergedContactOrAMovedMessage(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	ctx := context.Background()
	admin := createSession(t, api, service, "Requests Oscar", "admin@requests-oscar.example.com")
	workspace, base := workspaceID(t, api, admin), "/help/"+workspaceSlug(t, api, admin)
	turnRequestsOn(t, api, admin)
	exec := func(sql string, args ...any) string {
		t.Helper()
		var out string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	channel := exec(`SELECT id::text FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, workspace)
	jane := exec(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Jane','jane@example.com') RETURNING id::text`, workspace)
	bob := exec(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Bob','bob@other.example') RETURNING id::text`, workspace)
	mine := exec(`INSERT INTO conversations(workspace_id,contact_id,subject,channel) VALUES($1,$2,'Jane own','email') RETURNING id::text`, workspace, jane)
	exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta) VALUES($1,$2,'incoming','Jane wrote','{"from":"jane@example.com","authentication":"none","via":"platform","attachments":[]}') RETURNING id::text`, workspace, mine)
	bobs := exec(`INSERT INTO conversations(workspace_id,contact_id,subject,channel,origin) VALUES($1,$2,'Bob salary question','email','{"system":"freshdesk","external_id":"77"}') RETURNING id::text`, workspace, bob)
	exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,origin) VALUES($1,$2,'incoming','Bob imported text','{"system":"freshdesk","external_id":"8"}') RETURNING id::text`, workspace, bobs)
	sent := exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'outgoing','Dear Bob, your salary is 9000') RETURNING id::text`, workspace, bobs)
	exec(`INSERT INTO channel_outbox(workspace_id,message_id,channel_type,channel_id,status,sent_at) VALUES($1,$2,'email',$3,'sent',now()) RETURNING id::text`, workspace, sent, channel)
	movedIn := exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,origin,other_contact_id) VALUES($1,$2,'incoming','Bob moved private text','{"system":"freshdesk","external_id":"9"}',$3) RETURNING id::text`, workspace, mine, bob)
	exec(`INSERT INTO message_moves(workspace_id,message_ids,from_conversation_id,to_conversation_id) VALUES($1,ARRAY[$2::uuid],$3,$4) RETURNING id::text`, workspace, movedIn, bobs, mine)
	merged := request(t, api, http.MethodPost, "/api/v1/contacts/"+jane+"/merges", map[string]any{"contact_id": bob}, admin, nil)
	if merged.Code != http.StatusCreated && merged.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", merged.Code, merged.Body.String())
	}

	token, err := store.New(pool).OpenHelpCenterRequestSession(ctx, workspace, "", "jane@example.com", store.HelpCenterRequestPage{Locale: "en", Address: testOrigin + base, Title: "Oscar"})
	if err != nil {
		t.Fatal(err)
	}
	primary := queryString(t, pool, `SELECT id::text FROM help_centers WHERE workspace_id=$1 AND primary_help_center`, workspace)
	session := &http.Cookie{Name: requestCookieName(primary), Value: token}
	wantPage(t, visitWith(site, base+"/requests", "192.0.2.190", session), http.StatusOK, []string{"Jane own"}, []string{"Bob salary question"})
	number := queryString(t, pool, `SELECT number::text FROM conversations WHERE id=$1`, bobs)
	wantPage(t, visitWith(site, base+"/requests/"+number, "192.0.2.190", session), http.StatusNotFound, nil, []string{"salary is 9000", "Bob imported text"})
	own := queryString(t, pool, `SELECT number::text FROM conversations WHERE id=$1`, mine)
	wantPage(t, visitWith(site, base+"/requests/"+own, "192.0.2.190", session), http.StatusOK, []string{"Jane wrote"}, []string{"Bob moved private text"})
}
