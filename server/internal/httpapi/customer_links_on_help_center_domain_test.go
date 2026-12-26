package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/emailoutbox"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The links of a customer's email (/r/<token>, /f/<token>) on the team's own help center domain (#943).

const ratingDomain = "help.rating-a.example"

// openDomain gives the primary help center of the workspace an active custom domain whose last check
// opened it.
func openDomain(t *testing.T, pool *pgxpool.Pool, workspace, host string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO help_center_domains (workspace_id, help_center_id, hostname, claim, token, status, verified_at, checked_at, address_checked_at)
		VALUES ($1, primary_help_center_id($1), $2, left(md5($2), 24), md5($2), 'active', now(), now(), now())`, workspace, host); err != nil {
		t.Fatal(err)
	}
}

// ratingAsked is a conversation of A whose rating request was sent, and the link's token.
func (d *ratingDesk) ratingAsked(t *testing.T, subject string) (conversation, token string) {
	t.Helper()
	conversation = d.answered(t, d.adminA, d.secretA, subject)
	d.resolve(t, conversation)
	d.wait(2 * time.Hour)
	d.sendDue(t)
	return conversation, d.token(t, conversation)
}

// mailed runs the email worker and returns the text of the emails it sent.
func mailed(t *testing.T, st *store.Store, now func() time.Time) string {
	t.Helper()
	relay := &relayStandIn{}
	worker := emailoutbox.New(st, relay, emailoutbox.Options{FromPolicy: email.FromPolicyAny, AppOrigin: testOrigin, Now: now})
	if _, err := worker.ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("=\r\n", "", "=\n", "", "=3D", "=").Replace(strings.Join(relay.messages, "\n"))
}

// postOn posts a customer page's form on host.
func postOn(site http.Handler, host, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Host, req.RemoteAddr = host, "192.0.2.81:4242"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://"+host)
	return serve(site, req)
}

func TestARatingEmailLinksToTheTeamsOwnDomainAndTheLinkWorksThere(t *testing.T) {
	d := newRatingDesk(t)
	site := helpCenterSite(d.api)
	enableHelpCenter(t, d.api, d.adminA, "Alpha answers", true)
	openDomain(t, d.pool, d.workspaceA, ratingDomain)
	conversation, token := d.ratingAsked(t, "Own domain")
	text := mailed(t, d.store(), d.clock)
	for _, link := range []string{"https://help.rating-a.example/r/" + token + "?v=good", "https://help.rating-a.example/r/" + token + "?v=bad"} {
		if !strings.Contains(text, link) {
			t.Errorf("the email has no %s", link)
		}
	}
	if strings.Contains(text, testOriginHost+"/r/") {
		t.Errorf("the email links to the server's address: %s", text)
	}
	page := onHost(site, ratingDomain, "/r/"+token+"?v=good")
	wantPage(t, page, http.StatusOK, []string{"How did we do?", "Own domain", "Rating Desk A"}, []string{testOriginHost, "<script"})
	if policy := page.Header().Get("Content-Security-Policy"); !strings.HasPrefix(policy, "default-src 'none'") || page.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers on the team's domain = %v", page.Header())
	}
	if rated := postOn(site, ratingDomain, "/r/"+token, url.Values{"v": {"good"}}); rated.Code != http.StatusSeeOther || rated.Header().Get("Location") != "/r/"+token+"?done=1" {
		t.Fatalf("rate on the team's domain = %d %q %s", rated.Code, rated.Header().Get("Location"), rated.Body.String())
	}
	if rows := d.surveys(t, conversation); rows[0].Rating == nil || *rows[0].Rating != "good" {
		t.Fatalf("rating = %+v", rows[0])
	}
	// The address of emails sent before works as it did.
	wantPage(t, onHost(site, testOriginHost, "/r/"+token), http.StatusOK, []string{"Thanks"}, nil)
	// Turning the help center off later ends no link already sent.
	enableHelpCenter(t, d.api, d.adminA, "Alpha answers", false)
	wantPage(t, onHost(site, ratingDomain, "/"), http.StatusNotFound, nil, nil)
	wantPage(t, onHost(site, ratingDomain, "/r/"+token), http.StatusOK, []string{"Thanks"}, nil)
}

// A link goes to the team's domain only while a customer can open it there; else to the server's address.
func TestARatingEmailLinksToTheServerWhileTheTeamsDomainDoesNotServe(t *testing.T) {
	d := newRatingDesk(t)
	enableHelpCenter(t, d.api, d.adminA, "Alpha answers", true)
	openDomain(t, d.pool, d.workspaceA, ratingDomain)
	for _, at := range []struct{ name, break_, mend string }{
		{"pending", `UPDATE help_center_domains SET status='pending' WHERE workspace_id=$1`, `UPDATE help_center_domains SET status='active' WHERE workspace_id=$1`},
		{"DNS checks fail", `UPDATE help_center_domains SET failing_since=now(), check_error='no record' WHERE workspace_id=$1`,
			`UPDATE help_center_domains SET failing_since=NULL, check_error=NULL WHERE workspace_id=$1`},
		{"the address does not open", `UPDATE help_center_domains SET address_error='no certificate' WHERE workspace_id=$1`,
			`UPDATE help_center_domains SET address_error=NULL WHERE workspace_id=$1`},
		{"never opened by a check", `UPDATE help_center_domains SET address_checked_at=NULL WHERE workspace_id=$1`,
			`UPDATE help_center_domains SET address_checked_at=now() WHERE workspace_id=$1`},
		{"help center off", `UPDATE help_centers SET enabled=false WHERE workspace_id=$1`, `UPDATE help_centers SET enabled=true WHERE workspace_id=$1`},
	} {
		if _, err := d.pool.Exec(context.Background(), at.break_, d.workspaceA); err != nil {
			t.Fatalf("%s: %v", at.name, err)
		}
		_, token := d.ratingAsked(t, "While "+at.name)
		if text := mailed(t, d.store(), d.clock); !strings.Contains(text, testOrigin+"/r/"+token+"?v=good") || strings.Contains(text, ratingDomain) {
			t.Errorf("%s: the email does not link to the server's address: %s", at.name, text)
		}
		if _, err := d.pool.Exec(context.Background(), at.mend, d.workspaceA); err != nil {
			t.Fatal(err)
		}
		if _, token = d.ratingAsked(t, "After "+at.name); !strings.Contains(mailed(t, d.store(), d.clock), "https://"+ratingDomain+"/r/"+token) {
			t.Errorf("after %s: the email does not link to the team's domain", at.name)
		}
	}
}

// The domain is the one of the conversation's help center; one without a domain is served below the
// primary's, so its links use that while the primary is on.
func TestARatingEmailLinksToTheDomainOfTheConversationsHelpCenter(t *testing.T) {
	d := newRatingDesk(t)
	ctx := context.Background()
	enableHelpCenter(t, d.api, d.adminA, "Alpha answers", true)
	openDomain(t, d.pool, d.workspaceA, ratingDomain)
	hardware := createHelpCenter(t, d.api, d.adminA, "Hardware", "hardware")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE help_centers SET enabled=true WHERE id=$1`, hardware.ID)
	linked := func(subject string) string {
		t.Helper()
		conversation, token := d.ratingAsked(t, subject)
		exec(`UPDATE conversations SET help_center_id=$2 WHERE id=$1`, conversation, hardware.ID)
		text := mailed(t, d.store(), d.clock)
		before, _, found := strings.Cut(text, "/r/"+token)
		if !found {
			t.Fatalf("no link in %s", text)
		}
		return before[strings.LastIndex(before, "https://"):]
	}
	if got := linked("Below the primary"); got != "https://help.rating-a.example" {
		t.Errorf("a help center without a domain links to %s", got)
	}
	exec(`UPDATE help_centers SET enabled=false WHERE workspace_id=$1 AND primary_help_center`, d.workspaceA)
	if got := linked("Primary off"); got != testOrigin {
		t.Errorf("below a primary that is off the link goes to %s", got)
	}
	exec(`INSERT INTO help_center_domains (workspace_id, help_center_id, hostname, claim, token, status, verified_at, checked_at, address_checked_at)
		VALUES ($1, $2, 'help.hardware-a.example', left(md5('h'), 24), md5('h'), 'active', now(), now(), now())`, d.workspaceA, hardware.ID)
	if got := linked("Its own domain"); got != "https://help.hardware-a.example" {
		t.Errorf("a help center with a domain links to %s", got)
	}
}

// A workspace on its trial verifies its domain, which serves only once it is paid: until then the link
// goes to the server's address.
func TestARatingEmailLinksToTheTeamsDomainOnlyOncePaid(t *testing.T) {
	f, _ := cloudDomainFixture(t)
	enableHelpCenter(t, f.api, f.adminA, "Alpha answers", true)
	openDomain(t, f.pool, f.workspaceA, "help.limits-alpha.example")
	st := f.api.(*httpapi.Server).Store()
	number := 0
	link := func() string {
		t.Helper()
		number++
		conversation := *f.receive(t, false, number, "Paid yet").ConversationID
		reply(t, f.api, f.adminA, conversation, "It is on its way.")
		if response := request(t, f.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, f.adminA, nil); response.Code != http.StatusOK {
			t.Fatal(response.Body.String())
		}
		f.clock.set(f.clock.Now().Add(2 * time.Hour))
		if _, err := st.SendDueSatisfactionSurveys(context.Background(), f.clock.Now(), 50); err != nil {
			t.Fatal(err)
		}
		text := mailed(t, st, time.Now)
		before, _, found := strings.Cut(text, "/r/")
		if !found {
			t.Fatalf("no rating link in %s", text)
		}
		return before[strings.LastIndex(before, "https://"):]
	}
	if got := link(); got != testOrigin {
		t.Errorf("on trial the link goes to %s, want %s", got, testOrigin)
	}
	f.makePlan(t, f.workspaceA, "solo")
	if got := link(); got != "https://help.limits-alpha.example" {
		t.Errorf("once paid the link goes to %s", got)
	}
}

// A team's domain opens that team's links only. Any other link moves to the server's address, where every
// link works: another team's, and one on a name that no longer belongs to a help center (the team removed
// its domain after the email went). Nothing is recorded on the way.
func TestALinkOnAnotherHostMovesToTheServersAddress(t *testing.T) {
	d := newRatingDesk(t)
	site := helpCenterSite(d.api)
	enableHelpCenter(t, d.api, d.adminB, "Bravo answers", true)
	openDomain(t, d.pool, workspaceID(t, d.api, d.adminB), "help.rating-b.example")
	conversation, token := d.ratingAsked(t, "Not Bravo's")
	for _, host := range []string{"help.rating-b.example", "help.removed.example"} {
		page := onHost(site, host, "/r/"+token+"?v=bad")
		if page.Code != http.StatusTemporaryRedirect || page.Header().Get("Location") != testOrigin+"/r/"+token+"?v=bad" || strings.Contains(page.Body.String(), "Not Bravo") {
			t.Errorf("%s: %d %q %s", host, page.Code, page.Header().Get("Location"), page.Body.String())
		}
		if policy, cache := page.Header().Get("Referrer-Policy"), page.Header().Get("Cache-Control"); policy != "no-referrer" || cache != "no-store" {
			t.Errorf("%s: Referrer-Policy %q, Cache-Control %q", host, policy, cache)
		}
		if posted := postOn(site, host, "/r/"+token, url.Values{"v": {"bad"}}); posted.Code != http.StatusTemporaryRedirect {
			t.Errorf("%s: post = %d", host, posted.Code)
		}
	}
	if rows := d.surveys(t, conversation); rows[0].Rating != nil {
		t.Fatalf("a rating was recorded on another team's domain: %+v", rows[0])
	}
	// An unknown link shows the page that names no team; every other path keeps the help center's 404.
	wantPage(t, onHost(site, "help.rating-b.example", "/r/"+strings.Repeat("x", 24)), http.StatusNotFound, []string{"This link no longer works"}, []string{"Bravo", "Rating Desk"})
	for _, path := range []string{"/r/", "/r/short", "/r/" + token + "/more", "/api/v1/auth/me", "/sign-in"} {
		if page := onHost(site, "help.removed.example", path); page.Code != http.StatusNotFound {
			t.Errorf("%s on an unknown host = %d, want the help center's 404", path, page.Code)
		}
	}
}

// A browser the help center knows as the team's rates nothing on the team's domain, where the desk's session
// is not sent: the link moves to the server's address, which knows the session.
func TestATeamBrowserOnTheTeamsDomainMovesToTheServersAddress(t *testing.T) {
	d := newRatingDesk(t)
	site := helpCenterSite(d.api)
	enableHelpCenter(t, d.api, d.adminA, "Alpha answers", true)
	openDomain(t, d.pool, d.workspaceA, ratingDomain)
	_, token := d.ratingAsked(t, "Quoted in a reply")
	page := visit(site, "/r/"+token+"?v=bad", "192.0.2.82", "Host", ratingDomain, "Cookie", "cd_team=1")
	if page.Code != http.StatusTemporaryRedirect || page.Header().Get("Location") != testOrigin+"/r/"+token+"?v=bad" {
		t.Fatalf("team browser = %d %q", page.Code, page.Header().Get("Location"))
	}
}

func TestTheFeedbackLinksOfAReplyAISentUseTheTeamsOwnDomain(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	connectEmail(t, d.api, d.adminA, "support@draft-a.example.com")
	enableHelpCenter(t, d.api, d.adminA, "Draft answers", true)
	openDomain(t, d.pool, d.workspaceA, "help.draft-a.example")
	enableHelpCenter(t, d.api, d.adminB, "Other answers", true)
	openDomain(t, d.pool, d.workspaceB, "help.draft-b.example")
	_, draft, token := d.sentByAI(t)
	text := mailed(t, d.api.(*httpapi.Server).Store(), time.Now)
	if !strings.Contains(text, "https://help.draft-a.example/f/"+token+"?v=helped") || !strings.Contains(text, "https://help.draft-a.example/f/"+token+"?v=didnt") {
		t.Errorf("the reply AI sent links to: %s", text)
	}
	site := helpCenterSite(d.api)
	wantPage(t, onHost(site, "help.draft-a.example", "/f/"+token+"?v=helped"), http.StatusOK, []string{"Did our answer help?", "Draft Desk A"}, []string{testOriginHost})
	if other := postOn(site, "help.draft-b.example", "/f/"+token, url.Values{"v": {"didnt"}}); other.Code != http.StatusTemporaryRedirect || d.feedbackOf(t, draft).Verdict != nil {
		t.Errorf("another team's domain = %d, verdict %v", other.Code, d.feedbackOf(t, draft).Verdict)
	}
	if answered := postOn(site, "help.draft-a.example", "/f/"+token, url.Values{"v": {"helped"}}); answered.Code != http.StatusSeeOther {
		t.Fatalf("answer on the team's domain = %d %s", answered.Code, answered.Body.String())
	}
	if f := d.feedbackOf(t, draft); f.Verdict == nil || *f.Verdict != "helped" {
		t.Fatalf("feedback = %+v", f)
	}
}
