package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

type sandboxStatus struct {
	Sandbox *struct {
		Slug          string  `json:"slug"`
		Name          string  `json:"name"`
		URL           string  `json:"url"`
		CreatedAt     string  `json:"created_at"`
		SeededAt      *string `json:"seeded_at"`
		Conversations int     `json:"conversations"`
	} `json:"sandbox"`
	InSandbox bool `json:"in_sandbox"`
	Parent    *struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"parent"`
	CanReturn bool `json:"can_return"`
}

type sandboxDesk struct {
	api     http.Handler
	service *auth.Service
	pool    *pgxpool.Pool
	admin   string
}

func newSandboxDesk(t *testing.T, mutate func(*httpapi.Config)) sandboxDesk {
	t.Helper()
	api, service, pool, _ := testAPIWithConfig(t, mutate)
	return sandboxDesk{api: api, service: service, pool: pool, admin: createSession(t, api, service, "Acme Desk", "admin@acme.example.com")}
}

func (d sandboxDesk) status(t *testing.T, token string) sandboxStatus {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/sandbox", nil, token, nil)
	wantResponse(t, response, http.StatusOK, "")
	var status sandboxStatus
	decode(t, response, &status)
	return status
}

// create makes the sandbox of the desk's workspace.
func (d sandboxDesk) create(t *testing.T) sandboxStatus {
	t.Helper()
	response := request(t, d.api, http.MethodPut, "/api/v1/sandbox", nil, d.admin, nil)
	wantResponse(t, response, http.StatusCreated, "")
	var status sandboxStatus
	decode(t, response, &status)
	return status
}

// enter opens the sandbox as the holder of token and returns the session inside it.
func (d sandboxDesk) enter(t *testing.T, token string) string {
	t.Helper()
	response := request(t, d.api, http.MethodPost, "/api/v1/sandbox/open", nil, token, nil)
	wantResponse(t, response, http.StatusOK, "")
	var link struct {
		URL   string `json:"url"`
		Opens string `json:"opens"`
	}
	decode(t, response, &link)
	if link.Opens != "sandbox" {
		t.Fatalf("opens = %q", link.Opens)
	}
	wantOneClick(t, link.URL)
	redeemed := request(t, d.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, link.URL)}, "", nil)
	wantResponse(t, redeemed, http.StatusOK, "")
	var body struct {
		Token string `json:"token"`
	}
	decode(t, redeemed, &body)
	return body.Token
}

// invite adds a member to the desk's workspace and returns their session.
func (d sandboxDesk) invite(t *testing.T, address, role string) string {
	t.Helper()
	_, link := createContractInvite(t, d.api, d.admin, address, role)
	redeemed := request(t, d.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, link)}, "", nil)
	wantResponse(t, redeemed, http.StatusOK, "")
	var body struct {
		Token string `json:"token"`
	}
	decode(t, redeemed, &body)
	return body.Token
}

// wantOneClick fails unless the link signs in as it opens, with its token where no server logs it.
func wantOneClick(t *testing.T, link string) {
	t.Helper()
	if !strings.Contains(link, "/sign-in#handoff=") {
		t.Errorf("link %q asks for a second press", link)
	}
}

type sandboxConversation struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
}

func (d sandboxDesk) conversations(t *testing.T, token string) []sandboxConversation {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/conversations?limit=100", nil, token, nil)
	wantResponse(t, response, http.StatusOK, "")
	var page struct {
		Items []sandboxConversation `json:"items"`
	}
	decode(t, response, &page)
	return page.Items
}

func (d sandboxDesk) reply(t *testing.T, token, conversationID string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversationID+"/messages",
		map[string]any{"kind": "outgoing", "body": "We are looking into it."}, token, nil)
}

type deliveredMessage struct {
	Delivery *struct {
		Status    string `json:"status"`
		Simulated bool   `json:"simulated"`
	} `json:"delivery"`
}

func TestSandboxCreateOpenResetDelete(t *testing.T) {
	d := newSandboxDesk(t, nil)
	if status := d.status(t, d.admin); status.Sandbox != nil || status.InSandbox || status.Parent != nil || status.CanReturn {
		t.Fatalf("before: %+v", status)
	}
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/open", nil, d.admin, nil), http.StatusNotFound, "not_found")
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, d.admin, nil), http.StatusNotFound, "not_found")

	created := d.create(t)

	if s := created.Sandbox; s == nil || s.Slug != "acme-desk-sandbox" || s.Name != "Acme Desk sandbox" || s.SeededAt == nil || s.Conversations != 14 || !strings.HasPrefix(s.URL, "https://") {
		t.Fatalf("created = %+v", created.Sandbox)
	}
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/sandbox", nil, d.admin, nil), http.StatusOK, "")

	// Every time on the wire is UTC, whatever zone the server's clock is in.
	times := regexp.MustCompile(`"(created_at|seeded_at|expires_at)":"([^"]+)"`)
	seenTimes := map[string]bool{}
	for _, response := range []*httptest.ResponseRecorder{
		request(t, d.api, http.MethodGet, "/api/v1/sandbox", nil, d.admin, nil),
		request(t, d.api, http.MethodPost, "/api/v1/sandbox/open", nil, d.admin, nil),
	} {
		for _, match := range times.FindAllStringSubmatch(response.Body.String(), -1) {
			seenTimes[match[1]] = true
			if !strings.HasSuffix(match[2], "Z") {
				t.Errorf("%s = %s, want UTC", match[1], match[2])
			}
		}
	}
	if len(seenTimes) != 3 {
		t.Errorf("times seen: %v", seenTimes)
	}

	inside := d.enter(t, d.admin)
	seen := d.status(t, inside)
	if !seen.InSandbox || seen.Parent == nil || seen.Parent.Name != "Acme Desk" || seen.Sandbox == nil || seen.Sandbox.Slug != "acme-desk-sandbox" {
		t.Fatalf("from inside: %+v", seen)
	}
	// A bearer session holds no cookie of the workspace: there is no way back to hand out.
	if seen.CanReturn {
		t.Error("can_return without the session it was opened from")
	}
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/open", nil, inside, nil), http.StatusConflict, "no_way_back")
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/sandbox", nil, inside, nil), http.StatusConflict, "sandbox_refused")

	reset := request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, d.admin, nil)
	wantResponse(t, reset, http.StatusOK, "")
	if after := d.status(t, d.admin); after.Sandbox == nil || after.Sandbox.Conversations != 14 {
		t.Fatalf("after reset: %+v", after.Sandbox)
	}

	wantResponse(t, request(t, d.api, http.MethodDelete, "/api/v1/sandbox", nil, d.admin, nil), http.StatusNoContent, "")
	wantResponse(t, request(t, d.api, http.MethodDelete, "/api/v1/sandbox", nil, d.admin, nil), http.StatusNoContent, "")
	if status := d.status(t, d.admin); status.Sandbox != nil {
		t.Fatalf("after delete: %+v", status.Sandbox)
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/auth/me", nil, inside, nil), http.StatusUnauthorized, "")

	// Deleted from inside, it deletes itself.
	d.create(t)
	inside = d.enter(t, d.admin)
	wantResponse(t, request(t, d.api, http.MethodDelete, "/api/v1/sandbox", nil, inside, nil), http.StatusNoContent, "")
	if status := d.status(t, d.admin); status.Sandbox != nil {
		t.Fatalf("after deleting from inside: %+v", status.Sandbox)
	}
}

// Another admin may reset a sandbox they never opened.
func TestSandboxResetByAnAdminWhoNeverOpenedIt(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	other := d.invite(t, "second@acme.example.com", "admin")

	response := request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, other, nil)

	wantResponse(t, response, http.StatusOK, "")
	var status sandboxStatus
	decode(t, response, &status)
	if status.Sandbox == nil || status.Sandbox.Conversations != 14 || status.Sandbox.SeededAt == nil {
		t.Fatalf("reset: %+v", status.Sandbox)
	}
}

func TestCreatingTwiceKeepsOneSandbox(t *testing.T) {
	d := newSandboxDesk(t, nil)
	codes := make([]int, 2)
	var wait sync.WaitGroup
	for i := range codes {
		wait.Go(func() {
			codes[i] = request(t, d.api, http.MethodPut, "/api/v1/sandbox", nil, d.admin, nil).Code
		})
	}
	wait.Wait()

	if !(codes[0] == http.StatusCreated && codes[1] == http.StatusOK || codes[0] == http.StatusOK && codes[1] == http.StatusCreated) {
		t.Errorf("codes = %v, want one 201 and one 200", codes)
	}
	if n := queryString(t, d.pool, `SELECT count(*)::text FROM workspaces WHERE sandbox_of IS NOT NULL`); n != "1" {
		t.Errorf("sandboxes = %s", n)
	}
	if status := d.status(t, d.admin); status.Sandbox == nil || status.Sandbox.Conversations != 14 {
		t.Errorf("sandbox = %+v", status.Sandbox)
	}
}

func TestSandboxNeverCrossesWorkspaces(t *testing.T) {
	d := newSandboxDesk(t, nil)
	other := createSession(t, d.api, d.service, "Other Desk", "admin@other.example.com")
	contact := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Real", "email": "real@customer.example.com"})
	real := create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "A real customer"})
	d.create(t)
	inside := d.enter(t, d.admin)
	sample := d.conversations(t, inside)

	if len(sample) != 14 {
		t.Fatalf("sandbox conversations = %d", len(sample))
	}
	for _, conversation := range sample {
		if conversation.ID == real || conversation.Subject == "A real customer" {
			t.Fatalf("the sandbox lists the workspace's conversation: %+v", conversation)
		}
	}
	for _, from := range []struct{ token, id string }{{inside, real}, {d.admin, sample[0].ID}, {other, sample[0].ID}, {other, real}} {
		wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+from.id, nil, from.token, nil), http.StatusNotFound, "")
		wantResponse(t, d.reply(t, from.token, from.id), http.StatusNotFound, "")
	}
	if found := d.conversations(t, d.admin); len(found) != 1 || found[0].ID != real {
		t.Errorf("the workspace lists %+v", found)
	}
	if status := d.status(t, other); status.Sandbox != nil || status.InSandbox {
		t.Errorf("another workspace sees %+v", status)
	}
}

func TestSandboxGivesNoWayIntoTheWorkspaceItDidNotComeFrom(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	opened := request(t, d.api, http.MethodPost, "/api/v1/sandbox/open", nil, d.admin, nil)
	var link struct {
		URL string `json:"url"`
	}
	decode(t, opened, &link)
	// The browser holds no cookie of the workspace: it gets the sandbox and nothing more.
	redeem := newRequest(t, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, link.URL), "session_type": "cookie"}, "", nil)
	redeem.Header.Set("Origin", testOrigin)
	cookie := sessionCookie(t, serve(d.api, redeem))

	response := request(t, d.api, http.MethodGet, "/api/v1/sandbox", nil, "", cookie)

	var status sandboxStatus
	decode(t, response, &status)
	if !status.InSandbox || status.CanReturn {
		t.Fatalf("status = %+v", status)
	}
	back := newRequest(t, http.MethodPost, "/api/v1/sandbox/open", nil, "", cookie)
	back.Header.Set("Origin", testOrigin)
	wantResponse(t, serve(d.api, back), http.StatusConflict, "no_way_back")
}

func TestBackToTheWorkspaceOnOneOrigin(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	cookieFor := func(token string, held *http.Cookie) *http.Cookie {
		t.Helper()
		redeem := newRequest(t, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": token, "session_type": "cookie"}, "", held)
		redeem.Header.Set("Origin", testOrigin)
		response := serve(d.api, redeem)
		wantResponse(t, response, http.StatusOK, "")
		return sessionCookie(t, response)
	}
	openWith := func(held *http.Cookie) (string, string) {
		t.Helper()
		open := newRequest(t, http.MethodPost, "/api/v1/sandbox/open", nil, "", held)
		open.Header.Set("Origin", testOrigin)
		response := serve(d.api, open)
		wantResponse(t, response, http.StatusOK, "")
		var link struct {
			URL   string `json:"url"`
			Opens string `json:"opens"`
		}
		decode(t, response, &link)
		wantOneClick(t, link.URL)
		return linkToken(t, link.URL), link.Opens
	}
	_, pairing, err := d.service.CreateWorkspace(context.Background(), "Browser Desk", "owner@browser.example.com")
	if err != nil {
		t.Fatal(err)
	}
	workspace := cookieFor(linkToken(t, pairing), nil)
	put := newRequest(t, http.MethodPut, "/api/v1/sandbox", nil, "", workspace)
	put.Header.Set("Origin", testOrigin)
	wantResponse(t, serve(d.api, put), http.StatusCreated, "")
	token, _ := openWith(workspace)
	sandbox := cookieFor(token, workspace)
	var status sandboxStatus
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/sandbox", nil, "", sandbox), &status)
	if !status.CanReturn {
		t.Fatalf("status = %+v", status)
	}

	token, opens := openWith(sandbox)

	if opens != "workspace" {
		t.Fatalf("opens = %q", opens)
	}
	back := cookieFor(token, sandbox)
	me := request(t, d.api, http.MethodGet, "/api/v1/auth/me", nil, "", back)
	if !strings.Contains(me.Body.String(), `"Browser Desk"`) {
		t.Fatalf("back in: %s", me.Body.String())
	}
}

func TestDeactivatedInTheWorkspaceIsOutOfItsSandbox(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	member := joinAsAgent(t, d.api, d.admin, "agent@acme.example.com")
	inside := d.enter(t, member)
	agentToken := issueToken(t, d.api, inside, "bot", "send").Token
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, agentToken, nil), http.StatusOK, "")

	id := queryString(t, d.pool, `SELECT a.id::text FROM agents a JOIN workspaces w ON w.id=a.workspace_id WHERE w.sandbox_of IS NULL AND a.email='agent@acme.example.com'`)
	wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/agents/"+id, map[string]any{"active": false}, d.admin, nil), http.StatusOK, "")

	for _, token := range []string{inside, agentToken} {
		wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, token, nil), http.StatusUnauthorized, "")
	}
}

func TestOpeningKeepsTheCallersCeiling(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	narrow := customToken(t, d.api, d.admin, "bot", "team:create_tokens", "conversations:read")

	inside := d.enter(t, narrow)

	// The admin's token opens a session held to the Agent role, so it cannot change the workspace.
	wantResponse(t, request(t, d.api, http.MethodDelete, "/api/v1/sandbox", nil, inside, nil), http.StatusForbidden, "permission_missing")
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, inside, nil), http.StatusForbidden, "permission_missing")
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/sandbox", nil, narrow, nil), http.StatusForbidden, "permission_missing")
}

func TestTheEleventhMemberWorksInTheSandbox(t *testing.T) {
	f := newLimitsFixture(t, true)
	d := sandboxDesk{api: f.api, service: f.billing.service, pool: f.pool, admin: f.adminA}
	d.create(t)
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO agents(workspace_id,email,role,created_at)
		SELECT id,'filler'||n||'@acme.example.com','agent',now()-interval '1 day' FROM workspaces, generate_series(1,10) n WHERE sandbox_of=$1`, f.workspaceA); err != nil {
		t.Fatal(err)
	}

	inside := d.enter(t, d.admin)

	if found := d.conversations(t, inside); len(found) != 14 {
		t.Fatalf("conversations = %d", len(found))
	}
}

func TestSandboxRefusesWhatReachesOutside(t *testing.T) {
	polar := newFakePolarAPI(t)
	d := newSandboxDesk(t, func(config *httpapi.Config) {
		hostedConfig(config)
		config.Billing = polar.config()
	})
	d.create(t)
	inside := d.enter(t, d.admin)
	channel := queryString(t, d.pool, `SELECT c.id::text FROM channels c JOIN workspaces w ON w.id=c.workspace_id WHERE w.sandbox_of IS NOT NULL AND c.type='email'`)

	for _, refused := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/channels", map[string]any{"type": "web_form", "name": "Form"}},
		{http.MethodPut, "/api/v1/channels/email", map[string]any{"support_address": "help@acme.example.com"}},
		{http.MethodPost, "/api/v1/channels/email/gmail", nil},
		{http.MethodPost, "/api/v1/channels/email/microsoft", nil},
		{http.MethodDelete, "/api/v1/channels/" + channel, nil},
		{http.MethodPost, "/api/v1/channels/email/test-message", nil},
		{http.MethodPost, "/api/v1/channels/email/domain-verification", nil},
		{http.MethodPut, "/api/v1/channels/web-form", map[string]any{"enabled": true}},
		{http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "stranger@example.com"}},
		{http.MethodPost, "/api/v1/billing/checkout", map[string]any{"plan": "team"}},
		{http.MethodPost, "/api/v1/billing/portal", nil},
		{http.MethodPost, "/api/v1/billing/migration-request", map[string]any{"freshdesk_address": "x.freshdesk.com", "times": "now"}},
		{http.MethodPost, "/api/v1/trial-offer/accept", nil},
		{http.MethodPost, "/api/v1/support/problem-reports", map[string]any{"description": "broken"}},
		{http.MethodPost, "/api/v1/imports", map[string]any{"domain": "x.freshdesk.com", "api_key": "k"}},
		{http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true}},
		{http.MethodPost, "/api/v1/help-centers", map[string]any{"name": "Second"}},
		{http.MethodPut, "/api/v1/help-chat/live", map[string]any{"enabled": true}},
		{http.MethodPut, "/api/v1/help-center/domain", map[string]any{"domain": "help.example.com"}},
		{http.MethodPost, "/api/v1/help-center/domain/check", nil},
		{http.MethodPatch, "/api/v1/workspace/slug", map[string]any{"slug": "another"}},
		{http.MethodPost, "/api/v1/results/share-link", nil},
		{http.MethodPost, "/api/v1/kb/images/import", map[string]any{"url": "https://images.example.com/a.png"}},
		{http.MethodPut, "/api/v1/autofix/connectors/cursor_api/key", map[string]any{"api_key": "k"}},
		{http.MethodPost, "/api/v1/autofix/github/installations", nil},
	} {
		response := request(t, d.api, refused.method, refused.path, refused.body, inside, nil)
		if response.Code == http.StatusNotFound {
			t.Errorf("%s %s is no route", refused.method, refused.path)
			continue
		}
		var body struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		decode(t, response, &body)
		if response.Code != http.StatusConflict || body.Error.Code != "sandbox_refused" || !strings.Contains(body.Error.Message, "sandbox") {
			t.Errorf("%s %s = %d %s", refused.method, refused.path, response.Code, response.Body.String())
		}
	}

	// The knowledge base works, and its help center stays closed to the public.
	collection := create(t, d.api, inside, "/api/v1/kb/collections", map[string]any{"name": "Practice"})
	create(t, d.api, inside, "/api/v1/kb/articles", map[string]any{"collection_id": collection, "title": "Practice article", "status": "published", "body_md": "Text."})
	page := httptest.NewRequest(http.MethodGet, "/help/acme-desk-sandbox", nil)
	page.Host = testOriginHost
	if response := serve(helpCenterSite(d.api.(*httpapi.Server)), page); response.Code != http.StatusNotFound {
		t.Errorf("the sandbox's help center = %d, want 404", response.Code)
	}
}

// No mail from outside enters a sandbox: its hosted addresses are refused.
func TestASandboxReceivesNoMail(t *testing.T) {
	d := newSandboxDesk(t, hostedConfig)
	d.create(t)
	for address, want := range map[string]int{
		"kb@acme-desk." + hostedDomain:              http.StatusNoContent,
		"kb@acme-desk-sandbox." + hostedDomain:      http.StatusNotFound,
		"support@acme-desk-sandbox." + hostedDomain: http.StatusNotFound,
	} {
		check := newRequest(t, http.MethodPost, "/api/v1/channels/email/inbound/recipient", map[string]any{"recipient": address}, "", nil)
		check.Header.Set("X-Colliedesk-Inbound-Secret", platformSecret)
		if response := serve(d.api, check); response.Code != want {
			t.Errorf("%s = %d %s, want %d", address, response.Code, response.Body.String(), want)
		}
	}
}

// A sandbox needs no email server to look sent: the reply says it was simulated.
func TestSendWorksInASandboxWithoutAnEmailServer(t *testing.T) {
	d := newSandboxDesk(t, func(config *httpapi.Config) { config.Email = email.Config{} })
	d.create(t)
	inside := d.enter(t, d.admin)
	sample := d.conversations(t, inside)

	response := d.reply(t, inside, sample[0].ID)

	wantResponse(t, response, http.StatusCreated, "")
	var message deliveredMessage
	decode(t, response, &message)
	if message.Delivery == nil || message.Delivery.Status != "sent" || !message.Delivery.Simulated {
		t.Fatalf("delivery = %s", response.Body.String())
	}
}

func TestSandboxIsNoTrialAndNoCustomer(t *testing.T) {
	funnel := &recordingFunnel{}
	f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) { config.Funnel = funnel })
	d := sandboxDesk{api: f.api, service: f.billing.service, pool: f.pool, admin: f.adminA}
	before := len(funnel.recorded())
	d.create(t)
	inside := d.enter(t, d.admin)
	sample := d.conversations(t, inside)
	wantResponse(t, d.reply(t, inside, sample[0].ID), http.StatusCreated, "")
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, d.admin, nil), http.StatusOK, "")

	if events := funnel.recorded(); len(events) != before {
		t.Errorf("funnel events: %+v", events[before:])
	}
	if n := queryString(t, d.pool, `SELECT count(*)::text FROM cloud_signups`); n != "0" {
		t.Errorf("cloud_signups = %s", n)
	}
	for _, table := range []string{"workspace_onboarding", "workspace_events", "workspace_billing"} {
		if n := queryString(t, d.pool, fmt.Sprintf(`SELECT count(*)::text FROM %s t JOIN workspaces w ON w.id=t.workspace_id WHERE w.sandbox_of IS NOT NULL`, table)); n != "0" {
			t.Errorf("%s holds %s rows of a sandbox", table, n)
		}
	}
	// No trial reminder or retention notice can reach it: its trial is a century away.
	if far := queryString(t, d.pool, `SELECT (trial_ends_at > now() + interval '90 years')::text FROM workspaces WHERE sandbox_of IS NOT NULL`); far != "true" {
		t.Error("the sandbox has a trial that can end")
	}
}

func TestResetKeepsMembersAndTokens(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	inside := d.enter(t, d.admin)
	agentToken := issueToken(t, d.api, inside, "bot", "send").Token
	first := d.conversations(t, agentToken)
	wantResponse(t, d.reply(t, agentToken, first[0].ID), http.StatusCreated, "")

	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/sandbox/reset", nil, d.admin, nil), http.StatusOK, "")

	after := d.conversations(t, agentToken)
	if len(after) != 14 || after[0].ID == first[0].ID {
		t.Fatalf("after reset the agent sees %d conversations", len(after))
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/auth/me", nil, inside, nil), http.StatusOK, "")
}

func TestALockedWorkspaceMakesNoSandbox(t *testing.T) {
	f := newLimitsFixture(t, true)
	d := sandboxDesk{api: f.api, service: f.billing.service, pool: f.pool, admin: f.adminB}
	other := sandboxDesk{api: f.api, service: f.billing.service, pool: f.pool, admin: f.adminA}
	other.create(t)
	inside := other.enter(t, other.admin)
	f.clock.set(trialStart.AddDate(0, 0, 20))

	for _, call := range []struct{ method, path, token string }{
		{http.MethodPut, "/api/v1/sandbox", d.admin},
		{http.MethodPost, "/api/v1/sandbox/open", other.admin},
		{http.MethodPost, "/api/v1/sandbox/reset", other.admin},
	} {
		wantResponse(t, request(t, d.api, call.method, call.path, nil, call.token, nil), http.StatusPaymentRequired, "")
	}
	// A sandbox already open keeps working.
	if found := other.conversations(t, inside); len(found) != 14 {
		t.Errorf("conversations = %d", len(found))
	}
}

// fillStorage writes the workspace's counters as if it held the trial's 2 GiB already.
func fillStorage(t *testing.T, pool *pgxpool.Pool, parentID string) string {
	t.Helper()
	var sandboxID string
	if err := pool.QueryRow(context.Background(), `UPDATE workspaces SET counted_storage_bytes=2147483648, stored_storage_bytes=2147483648
		WHERE sandbox_of=$1 RETURNING id::text`, parentID).Scan(&sandboxID); err != nil {
		t.Fatal(err)
	}
	return sandboxID
}

// On Cloud a sandbox is free, so its storage is a trial's whatever plan keeps its seats open.
func TestOnCloudASandboxHoldsATrialsStorage(t *testing.T) {
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) { config.Attachments = storage })
	d := sandboxDesk{api: f.api, service: f.billing.service, pool: f.pool, admin: f.adminA}
	d.create(t)
	inside := d.enter(t, d.admin)

	var billing struct {
		Limits struct {
			Agents       int   `json:"agents"`
			StorageBytes int64 `json:"storage_bytes"`
		} `json:"limits"`
	}
	response := request(t, f.api, http.MethodGet, "/api/v1/billing", nil, inside, nil)
	wantResponse(t, response, http.StatusOK, "")
	decode(t, response, &billing)
	if billing.Limits.StorageBytes != domain.TrialStorageBytes || billing.Limits.Agents != domain.LimitsFor(domain.PlanTeam25).Agents {
		t.Fatalf("limits = %+v, want the trial's storage and Team 25's seats", billing.Limits)
	}

	uploadKBImage(t, f.api, inside, kbPNG, http.StatusCreated)
	fillStorage(t, f.pool, f.workspaceA)
	full := tryUploadKBImage(t, f.api, inside, pngImage(2))
	wantResponse(t, full, http.StatusForbidden, "storage_limit_reached")
	if !strings.Contains(full.Body.String(), "2 GiB") || !strings.Contains(full.Body.String(), "Reset the sandbox to free space") {
		t.Errorf("refusal = %s, want the cap and how to free space", full.Body.String())
	}
}

// Self-hosted, a sandbox has no storage cap, like every workspace there.
func TestSelfHostedASandboxHasNoStorageCap(t *testing.T) {
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := newSandboxDesk(t, func(config *httpapi.Config) { config.Attachments = storage })
	d.create(t)
	inside := d.enter(t, d.admin)
	fillStorage(t, d.pool, workspaceID(t, d.api, d.admin))

	uploadKBImage(t, d.api, inside, kbPNG, http.StatusCreated)
}

func tryUploadKBImage(t *testing.T, api http.Handler, token string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/kb/images", bytes.NewReader(data))
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("Authorization", "Bearer "+token)
	return serve(api, req)
}

// The hint sends a bookmark of APP_ORIGIN on to a workspace's own host: never to a sandbox, or a person
// who tried their agent once would open Colliedesk in the sandbox for a month.
func TestASignInIntoASandboxLeavesNoHintToIt(t *testing.T) {
	fixture := newCloudAuthFixtureWith(t, "", func(config *httpapi.Config) { config.HelpCenterDomain = "example.net" })
	ctx := context.Background()
	_, link, err := fixture.service.CreateWorkspace(ctx, "Alpha Switch", "admin@cloud.example.com")
	if err != nil {
		t.Fatal(err)
	}
	redeemed, err := fixture.service.Redeem(ctx, linkToken(t, link), "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := fixture.service.Authenticate(ctx, redeemed.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	sandbox, _, err := fixture.service.CreateSandbox(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	site := helpCenterSite(fixture.api)
	parent := cloudExchangeOnAppHost(t, fixture, site, "alpha-switch", nil)
	wantResponse(t, parent, http.StatusOK, "")

	for name, cookies := range map[string][]*http.Cookie{"after the workspace": keptCookies(parent), "in a new browser": nil} {
		entered := cloudExchangeOnAppHost(t, fixture, site, sandbox.Slug, cookies)

		wantResponse(t, entered, http.StatusOK, "")
		if hint := cookieSet(entered, "colliedesk_workspace"); hint != nil && hint.Value == sandbox.Slug {
			t.Errorf("%s: the sign-in left a hint to the sandbox", name)
		}
		kept := cookies
		if hint := cookieSet(entered, "colliedesk_workspace"); hint != nil {
			kept = keptCookies(entered)
		}
		if _, location := appPageLoad(t, site, "/", kept); strings.Contains(location, sandbox.Slug) {
			t.Errorf("%s: APP_ORIGIN sent the person to %q", name, location)
		}
	}
}

// An AI app connected to the sandbox with OAuth is out of it too, once its person is out of the workspace.
func TestADeactivatedPersonsConnectedAppIsOutOfTheSandbox(t *testing.T) {
	f := newOAuthFixture(t)
	d := sandboxDesk{api: f.api, service: f.service, pool: f.pool, admin: createSession(t, f.api, f.service, "Acme Desk", "admin@acme.example.com")}
	d.create(t)
	member := d.invite(t, "agent@acme.example.com", "agent")
	pair, _ := f.connect(t, d.enter(t, member))
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, pair.Access, nil), http.StatusOK, "")

	id := queryString(t, d.pool, `SELECT a.id::text FROM agents a JOIN workspaces w ON w.id=a.workspace_id WHERE w.sandbox_of IS NULL AND a.email='agent@acme.example.com'`)
	wantResponse(t, request(t, d.api, http.MethodPatch, "/api/v1/agents/"+id, map[string]any{"active": false}, d.admin, nil), http.StatusOK, "")

	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/conversations", nil, pair.Access, nil), http.StatusUnauthorized, "")
}

// An AI app's sign-in connects the workspace of the session the browser holds on APP_ORIGIN, and the
// consent page names it from GET /api/v1/auth/me: the name shown and the token given are one workspace.
func TestTheConsentPageNamesTheWorkspaceTheAppGetsATokenFor(t *testing.T) {
	f := newOAuthFixture(t)
	d := sandboxDesk{api: f.api, service: f.service, pool: f.pool, admin: createSession(t, f.api, f.service, "Acme Desk", "admin@acme.example.com")}
	d.create(t)

	type me struct {
		Workspace struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Sandbox bool   `json:"sandbox"`
		} `json:"workspace"`
	}
	read := func(token string, cookie *http.Cookie) me {
		t.Helper()
		response := request(t, f.api, http.MethodGet, "/api/v1/auth/me", nil, token, cookie)
		wantResponse(t, response, http.StatusOK, "")
		var out me
		decode(t, response, &out)
		return out
	}
	for name, browser := range map[string]struct {
		session string
		sandbox bool
	}{"Acme Desk": {d.admin, false}, "Acme Desk sandbox": {d.enter(t, d.admin), true}} {
		shown := read("", &http.Cookie{Name: "colliedesk_session", Value: browser.session})
		if shown.Workspace.Name != name || shown.Workspace.Sandbox != browser.sandbox {
			t.Errorf("consent page names %+v, want %q", shown.Workspace, name)
		}
		pair, _ := f.connect(t, browser.session)
		if connected := read(pair.Access, nil); connected.Workspace != shown.Workspace {
			t.Errorf("the page named %+v and the app got %+v", shown.Workspace, connected.Workspace)
		}
	}
}
