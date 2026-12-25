package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/invitemail"
	"github.com/jackc/pgx/v5/pgxpool"
)

// inviteRelay is the SMTP relay, an external boundary: it records what it takes.
type inviteRelay struct {
	mu    sync.Mutex
	sent  []relayedInvite
	fails []error
}

type relayedInvite struct{ to, body string }

func (r *inviteRelay) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.fails) > 0 {
		err := r.fails[0]
		r.fails = r.fails[1:]
		return err
	}
	body, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(string(message))))
	if err != nil {
		return err
	}
	r.sent = append(r.sent, relayedInvite{to: to[0], body: string(body)})
	return nil
}

func (r *inviteRelay) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

var inviteLinkPattern = regexp.MustCompile(`https?://[^\s"<>]+/sign-in\?token=[A-Za-z0-9_\-%.]+`)

// links are the invite links emailed to address, in the order they went.
func (r *inviteRelay) links(address string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var links []string
	for _, mail := range r.sent {
		if mail.to == address {
			links = append(links, inviteLinkPattern.FindString(mail.body))
		}
	}
	return links
}

type inviteDesk struct {
	api       http.Handler
	service   *auth.Service
	pool      *pgxpool.Pool
	clock     *testClock
	admin     string
	workspace string
	relay     *inviteRelay
}

type inviteDeskOptions struct {
	hosted bool
	// noMail is a server without MAIL_FROM_DOMAIN.
	noMail bool
	// plan gives the workspace a complimentary plan: "team" is 10 agents, "team25" 25.
	plan string
	pool *pgxpool.Pool
}

func newInviteDesk(t *testing.T, options inviteDeskOptions) inviteDesk {
	t.Helper()
	clock := &testClock{now: trialStart}
	mutate := func(config *httpapi.Config) {
		config.Now = clock.Now
		if !options.noMail {
			config.Email.MailFromDomain = "mail.example.net"
		}
		if options.hosted {
			config.Billing = newFakePolarAPI(t).config()
		}
	}
	pool := options.pool
	if pool == nil {
		pool = testPool(t)
	}
	api, service, pool, _ := testAPIOnPool(t, pool, mutate)
	service = service.WithClock(clock.Now).WithPlanLimits(options.hosted)
	desk := inviteDesk{api: api, service: service, pool: pool, clock: clock, relay: &inviteRelay{}}
	desk.admin = createSession(t, api, service, "Invite Desk", "admin@invite-desk.example.com")
	desk.workspace = workspaceID(t, api, desk.admin)
	if options.plan != "" {
		desk.comp(t, desk.workspace, options.plan)
	}
	return desk
}

func (d inviteDesk) comp(t *testing.T, workspace, plan string) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO workspace_comp_plans(workspace_id,plan,granted_by,granted_at) VALUES($1,$2,'test',$3)`,
		workspace, plan, d.clock.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// deliver runs one round of the invite email worker.
func (d inviteDesk) deliver(t *testing.T) int {
	t.Helper()
	sent, err := invitemail.Sender{Auth: d.service, Mailer: d.relay, From: "noreply@mail.example.net"}.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return sent
}

type inviteView struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	State     string     `json:"state"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	SentAt    *time.Time `json:"sent_at"`
	OpenedAt  *time.Time `json:"opened_at"`
	UsedAt    *time.Time `json:"used_at"`
	SendError *string    `json:"send_error"`
}

type batchItem struct {
	Input   string      `json:"input"`
	Email   *string     `json:"email"`
	Outcome string      `json:"outcome"`
	Message string      `json:"message"`
	Invite  *inviteView `json:"invite"`
	URL     *string     `json:"url"`
	Member  *struct {
		ID      string   `json:"id"`
		RoleIDs []string `json:"role_ids"`
	} `json:"member"`
}

type inviteBatch struct {
	Delivery  string      `json:"delivery"`
	Items     []batchItem `json:"items"`
	SeatsLeft *int        `json:"seats_left"`
}

func (b inviteBatch) outcomes() []string {
	outcomes := make([]string, len(b.Items))
	for index, item := range b.Items {
		outcomes[index] = item.Outcome
	}
	return outcomes
}

type inviteList struct {
	Items     []inviteView `json:"items"`
	CanEmail  bool         `json:"can_email"`
	SeatsLeft *int         `json:"seats_left"`
}

func (d inviteDesk) bulkRaw(t *testing.T, token string, body map[string]any, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := newRequest(t, http.MethodPost, "/api/v1/auth/invites/bulk", body, token, nil)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return serve(d.api, req)
}

func (d inviteDesk) bulk(t *testing.T, body map[string]any) inviteBatch {
	t.Helper()
	response := d.bulkRaw(t, d.admin, body, "")
	wantResponse(t, response, http.StatusCreated, "")
	var batch inviteBatch
	decode(t, response, &batch)
	return batch
}

// linkInvite invites address by link and returns the invite and its link.
func (d inviteDesk) linkInvite(t *testing.T, address string) (inviteView, string) {
	t.Helper()
	batch := d.bulk(t, map[string]any{"emails": []string{address}, "delivery": "link"})
	if len(batch.Items) != 1 || batch.Items[0].Outcome != "invited" || batch.Items[0].URL == nil || batch.Items[0].Invite == nil {
		t.Fatalf("link invite of %s = %+v", address, batch)
	}
	return *batch.Items[0].Invite, *batch.Items[0].URL
}

func (d inviteDesk) resendRaw(t *testing.T, token, id string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodPost, "/api/v1/auth/invites/"+id+"/resend", body, token, nil)
}

type resent struct {
	Invite inviteView `json:"invite"`
	URL    *string    `json:"url"`
}

func (d inviteDesk) resend(t *testing.T, id, delivery string) resent {
	t.Helper()
	response := d.resendRaw(t, d.admin, id, map[string]any{"delivery": delivery})
	wantResponse(t, response, http.StatusCreated, "")
	var result resent
	decode(t, response, &result)
	return result
}

func (d inviteDesk) list(t *testing.T) inviteList {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/auth/invites", nil, d.admin, nil)
	wantResponse(t, response, http.StatusOK, "")
	var list inviteList
	decode(t, response, &list)
	return list
}

func (d inviteDesk) invite(t *testing.T, address string) inviteView {
	t.Helper()
	for _, invite := range d.list(t).Items {
		if invite.Email == address {
			return invite
		}
	}
	t.Fatalf("no invite for %s", address)
	return inviteView{}
}

// previewState is the state of a link's preview, or the status of a refusal.
func (d inviteDesk) previewState(t *testing.T, link string) string {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/auth/invite-preview?token="+url.QueryEscape(linkToken(t, link)), nil, "", nil)
	if response.Code != http.StatusOK {
		return "status " + strconv.Itoa(response.Code)
	}
	var preview struct {
		State string `json:"state"`
	}
	decode(t, response, &preview)
	return preview.State
}

func (d inviteDesk) redeem(t *testing.T, link string) int {
	t.Helper()
	code, _ := redeemLink(t, d.api, link)
	return code
}

// join invites address by link, redeems it and returns the new member's session.
func (d inviteDesk) join(t *testing.T, address string, roles ...string) string {
	t.Helper()
	body := map[string]any{"email": address}
	if len(roles) > 0 {
		body["roles"] = roles
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/auth/invites", body, d.admin, nil)
	wantResponse(t, response, http.StatusCreated, "")
	var created struct {
		URL string `json:"url"`
	}
	decode(t, response, &created)
	redeemed := request(t, d.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, created.URL)}, "", nil)
	wantResponse(t, redeemed, http.StatusOK, "")
	var session struct {
		Token string `json:"token"`
	}
	decode(t, redeemed, &session)
	return session.Token
}

func (d inviteDesk) rows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var count int
	if err := d.pool.QueryRow(context.Background(), sql, args...).Scan(&count); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return count
}

// fillEmails records n invite emails already sent for the invite of address, as earlier rounds would have.
func (d inviteDesk) fillEmails(t *testing.T, workspace, linkID, address string, n int) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO invite_emails(workspace_id,link_id,email,status,sent_at,created_at)
		SELECT $1,$2,$3,'sent',$4,$4 FROM generate_series(1,$5::int)`, workspace, linkID, address, d.clock.Now(), n); err != nil {
		t.Fatal(err)
	}
}

func TestFiveInvitesEmailFiveWorkingLinks(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	addresses := []string{"ann@five.example", "bob@five.example", "cy@five.example", "dee@five.example", "eve@five.example"}
	batch := desk.bulk(t, map[string]any{"emails": []string{"Ann Lee <ann@five.example>", "BOB@five.example", "cy@five.example", "dee@five.example", "eve@five.example"}})
	if batch.Delivery != "email" || batch.SeatsLeft != nil || len(batch.Items) != 5 {
		t.Fatalf("batch = %+v, want 5 emailed with no seat limit", batch)
	}
	for index, item := range batch.Items {
		if item.Outcome != "invited" || item.Email == nil || *item.Email != addresses[index] || item.URL != nil || item.Invite == nil {
			t.Fatalf("item %d = %+v", index, item)
		}
		if item.Invite.State != "sending" {
			t.Fatalf("item %d state = %s, want sending", index, item.Invite.State)
		}
	}
	if !desk.list(t).CanEmail {
		t.Fatal("can_email = false on a server with a relay and a sender domain")
	}
	if sent := desk.deliver(t); sent != 5 || desk.relay.count() != 5 {
		t.Fatalf("sent %d, relay took %d, want 5", sent, desk.relay.count())
	}
	if desk.deliver(t) != 0 {
		t.Fatal("a sent email went again")
	}
	for _, address := range addresses {
		invite := desk.invite(t, address)
		if invite.State != "sent" || invite.SentAt == nil || invite.SendError != nil {
			t.Fatalf("invite of %s = %+v, want sent", address, invite)
		}
		links := desk.relay.links(address)
		if len(links) != 1 {
			t.Fatalf("links to %s = %v", address, links)
		}
		if code := desk.redeem(t, links[0]); code != http.StatusOK {
			t.Fatalf("redeem %s = %d", address, code)
		}
		if code := desk.redeem(t, links[0]); code != http.StatusUnauthorized {
			t.Fatalf("redeem %s again = %d, want 401", address, code)
		}
		if state := desk.invite(t, address).State; state != "joined" {
			t.Fatalf("state after joining = %s", state)
		}
	}
}

func TestEachAddressSaysWhatHappened(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{hosted: true, plan: "team"})
	// admin (1) and a waiting invite (2), then seven more waiting invites: one seat stays free.
	waiting, _ := desk.linkInvite(t, "wait@each.example")
	for i := range 7 {
		desk.linkInvite(t, fmt.Sprintf("filler%d@each.example", i))
	}
	// A deactivated member holds no seat.
	if _, err := desk.pool.Exec(context.Background(), `INSERT INTO agents(workspace_id,email,role,deactivated_at) VALUES($1,'gone@each.example','agent',$2)`,
		desk.workspace, desk.clock.Now()); err != nil {
		t.Fatal(err)
	}
	desk.fillEmails(t, desk.workspace, waiting.ID, "capped@each.example", 5)

	batch := desk.bulk(t, map[string]any{"emails": []string{
		"capped@each.example", "fresh@each.example", "nofree@each.example", "Wait <WAIT@each.example>",
		"admin@invite-desk.example.com", "gone@each.example", "not an address", "fresh@EACH.example",
	}})
	want := []string{"email_limit", "invited", "no_seat", "already_invited", "already_member", "deactivated", "invalid_email"}
	if !slices.Equal(batch.outcomes(), want) {
		t.Fatalf("outcomes = %v, want %v: %+v", batch.outcomes(), want, batch.Items)
	}
	for _, item := range batch.Items {
		if item.Message == "" {
			t.Fatalf("item %+v has no message", item)
		}
		if (item.Invite != nil) != (item.Outcome == "invited" || item.Outcome == "already_invited") {
			t.Fatalf("item %+v: invite only for invited and already_invited", item)
		}
		if (item.Member != nil) != (item.Outcome == "already_member") {
			t.Fatalf("item %+v: member only for already_member", item)
		}
	}
	if batch.Items[6].Email != nil {
		t.Fatalf("invalid item email = %v, want null", *batch.Items[6].Email)
	}
	if batch.SeatsLeft == nil || *batch.SeatsLeft != 0 {
		t.Fatalf("seats_left = %v, want 0", batch.SeatsLeft)
	}
	if batch.Items[3].Invite.ID != waiting.ID {
		t.Fatalf("already_invited carries %s, want the working invite %s", batch.Items[3].Invite.ID, waiting.ID)
	}
	member := batch.Items[4].Member
	if member.ID == "" || len(member.RoleIDs) == 0 {
		t.Fatalf("already_member = %+v, want their id and role ids", member)
	}
	// A token that may invite but not read the team gets no role ids.
	kbCall(t, desk.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Bare", "permissions": []string{}}, desk.admin, http.StatusCreated, nil)
	token := customToken(t, desk.api, desk.admin, "inviter", "team:invite")
	response := desk.bulkRaw(t, token, map[string]any{"emails": []string{"admin@invite-desk.example.com"}, "roles": []string{"Bare"}}, "")
	wantResponse(t, response, http.StatusCreated, "")
	var asToken inviteBatch
	decode(t, response, &asToken)
	if asToken.Items[0].Outcome != "already_member" || asToken.Items[0].Member == nil || asToken.Items[0].Member.RoleIDs != nil {
		t.Fatalf("a token without team:read = %+v, want the member without role ids", asToken.Items[0])
	}

	// A domain mail cannot reach from outside is no address: nothing is made for it. Real addresses with
	// unusual characters are invited.
	other := newInviteDesk(t, inviteDeskOptions{})
	typed := []string{"bob@acme", "jack@localhost", "ann@[127.0.0.1]", "ann@-x.example", "'ann@x.com'", "o'brien@x.com", "ann&co@x.com", "josé@x.com", "ann@bücher.example"}
	odd := other.bulk(t, map[string]any{"emails": typed})
	want = []string{"invalid_email", "invalid_email", "invalid_email", "invalid_email", "invalid_email", "invited", "invited", "invited", "invited"}
	if !slices.Equal(odd.outcomes(), want) {
		t.Fatalf("outcomes of %v = %v, want %v", typed, odd.outcomes(), want)
	}
	if invites, emails := other.rows(t, `SELECT count(*) FROM pairing_links WHERE kind='invite'`), other.rows(t, `SELECT count(*) FROM invite_emails`); invites != 4 || emails != 4 {
		t.Fatalf("invites = %d, emails = %d, want 4 and 4", invites, emails)
	}
}

func TestRepeatingABulkInviteInvitesNobodyTwice(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	body := map[string]any{"emails": []string{"ann@twice.example", "bob@twice.example"}}
	first := desk.bulkRaw(t, desk.admin, body, "key-1")
	wantResponse(t, first, http.StatusCreated, "")
	desk.deliver(t)
	again := desk.bulkRaw(t, desk.admin, body, "key-1")
	wantResponse(t, again, http.StatusOK, "")
	var replay inviteBatch
	decode(t, again, &replay)
	if !slices.Equal(replay.outcomes(), []string{"invited", "invited"}) {
		t.Fatalf("replay = %v, want the first answer", replay.outcomes())
	}
	wantResponse(t, desk.bulkRaw(t, desk.admin, map[string]any{"emails": []string{"other@twice.example"}}, "key-1"), http.StatusUnprocessableEntity, "idempotency_key_reused")
	other := desk.bulkRaw(t, desk.admin, body, "key-2")
	wantResponse(t, other, http.StatusCreated, "")
	var second inviteBatch
	decode(t, other, &second)
	if !slices.Equal(second.outcomes(), []string{"already_invited", "already_invited"}) {
		t.Fatalf("second press = %v", second.outcomes())
	}
	desk.deliver(t)
	if got := len(desk.list(t).Items); got != 2 || desk.relay.count() != 2 {
		t.Fatalf("%d invites and %d emails, want 2 and 2", got, desk.relay.count())
	}
}

// Two admins who press invite on the same list at once get one invite per person, with plan limits or without.
func TestAdminsInvitingTheSameListAtOnceInviteNobodyTwice(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	addresses := make([]string, 20)
	for i := range addresses {
		addresses[i] = fmt.Sprintf("p%d@together.example", i)
	}
	var group sync.WaitGroup
	for press := range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			response := desk.bulkRaw(t, desk.admin, map[string]any{"emails": addresses}, fmt.Sprintf("together-%d", press))
			if response.Code != http.StatusCreated {
				t.Errorf("press %d: %d %s", press, response.Code, response.Body.String())
			}
		}()
	}
	group.Wait()
	var invites int
	if err := desk.pool.QueryRow(context.Background(), `SELECT count(*) FROM pairing_links WHERE workspace_id=$1 AND kind='invite'`, desk.workspace).Scan(&invites); err != nil {
		t.Fatal(err)
	}
	if invites != len(addresses) {
		t.Fatalf("%d invites for %d people", invites, len(addresses))
	}
}

func TestSeatsRunOutInTheOrderTyped(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{hosted: true, plan: "team"})
	addresses := make([]string, 12)
	for i := range addresses {
		addresses[i] = fmt.Sprintf("p%02d@seats.example", i)
	}
	batch := desk.bulk(t, map[string]any{"emails": addresses})
	for index, outcome := range batch.outcomes() {
		want := "invited"
		if index >= 9 {
			want = "no_seat"
		}
		if outcome != want {
			t.Fatalf("outcomes = %v: the first nine take the free seats", batch.outcomes())
		}
	}
	if batch.SeatsLeft == nil || *batch.SeatsLeft != 0 {
		t.Fatalf("seats_left = %v", batch.SeatsLeft)
	}
	if list := desk.list(t); len(list.Items) != 9 || list.SeatsLeft == nil || *list.SeatsLeft != 0 {
		t.Fatalf("list = %d invites, seats_left %v", len(list.Items), list.SeatsLeft)
	}
}

func TestResendKeepsOneInviteAndEveryLinkUntilOneIsUsed(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	invite, first := desk.linkInvite(t, "ann@resend.example")
	desk.clock.set(trialStart.Add(time.Minute))
	second := desk.resend(t, invite.ID, "link")
	if second.URL == nil || second.Invite.ID != invite.ID || !second.Invite.ExpiresAt.Equal(trialStart.Add(time.Minute+7*24*time.Hour)) {
		t.Fatalf("copy new link = %+v", second)
	}
	mailed := desk.resend(t, invite.ID, "email")
	if mailed.URL != nil || mailed.Invite.State != "sending" {
		t.Fatalf("resend by email = %+v", mailed)
	}
	soon := desk.resendRaw(t, desk.admin, invite.ID, map[string]any{"delivery": "email"})
	wantResponse(t, soon, http.StatusTooManyRequests, "resend_too_soon")
	if wait, _ := strconv.Atoi(soon.Header().Get("Retry-After")); wait < 1 || wait > 60 {
		t.Fatalf("Retry-After = %q", soon.Header().Get("Retry-After"))
	}
	desk.deliver(t)
	links := desk.relay.links("ann@resend.example")
	if len(links) != 1 {
		t.Fatalf("emailed links = %v", links)
	}
	if got := desk.list(t).Items; len(got) != 1 {
		t.Fatalf("invites = %d, want the one kept", len(got))
	}
	for _, link := range []string{first, *second.URL, links[0]} {
		if state := desk.previewState(t, link); state != "pending" {
			t.Fatalf("link %s = %s, want pending", link, state)
		}
	}
	if code := desk.redeem(t, *second.URL); code != http.StatusOK {
		t.Fatalf("redeem = %d", code)
	}
	for _, link := range []string{first, links[0]} {
		if code := desk.redeem(t, link); code != http.StatusUnauthorized || desk.previewState(t, link) != "used" {
			t.Fatalf("another link after one was used = %d %s", code, desk.previewState(t, link))
		}
	}
	wantResponse(t, desk.resendRaw(t, desk.admin, invite.ID, map[string]any{}), http.StatusConflict, "invite_joined")
	gone, _ := desk.linkInvite(t, "bob@resend.example")
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+gone.ID, nil, desk.admin, nil), http.StatusNoContent, "")
	wantResponse(t, desk.resendRaw(t, desk.admin, gone.ID, map[string]any{}), http.StatusConflict, "invite_revoked")
	wantResponse(t, desk.resendRaw(t, desk.admin, "00000000-0000-0000-0000-000000000000", map[string]any{}), http.StatusNotFound, "not_found")
	wantResponse(t, desk.resendRaw(t, desk.admin, "nonsense", map[string]any{}), http.StatusNotFound, "not_found")
}

// A resend must be as careful as the invite: someone with team:invite only never gets a link into an
// account they could not have invited.
func TestResendNeverGivesMoreThanTheCallerHolds(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	kbCall(t, desk.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Recruiter", "permissions": []string{"team:invite", "team:read"}}, desk.admin, http.StatusCreated, nil)
	junior := desk.join(t, "junior@more.example", "Agent", "Recruiter")
	desk.join(t, "colleague@more.example")
	// An Admin invite to someone new, and a sign-in invite of an existing member.
	adminInvite := func() string {
		response := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "newbie@more.example", "roles": []string{"Admin"}}, desk.admin, nil)
		wantResponse(t, response, http.StatusCreated, "")
		return desk.invite(t, "newbie@more.example").ID
	}()
	memberInvite := func() string {
		response := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "colleague@more.example", "roles": []string{"Agent"}}, desk.admin, nil)
		wantResponse(t, response, http.StatusCreated, "")
		return desk.invite(t, "colleague@more.example").ID
	}()
	token := customToken(t, desk.api, desk.admin, "inviter", "team:invite", "team:read")
	desk.clock.set(trialStart.Add(2 * time.Minute))
	before := desk.rows(t, `SELECT count(*) FROM invite_link_tokens`) + desk.rows(t, `SELECT count(*) FROM invite_emails`)
	expiry := desk.invite(t, "newbie@more.example").ExpiresAt
	for _, caller := range []struct{ name, token string }{{"person", junior}, {"token", token}} {
		for _, target := range []struct {
			name, id, code string
			status         int
		}{
			{"admin invite", adminInvite, "role_exceeds_yours", http.StatusForbidden},
			{"member invite", memberInvite, "", 0},
		} {
			for _, delivery := range []string{"email", "link"} {
				response := desk.resendRaw(t, caller.token, target.id, map[string]any{"delivery": delivery})
				status, code := target.status, target.code
				if target.name == "member invite" {
					status, code = http.StatusForbidden, "role_exceeds_yours"
					if caller.name == "token" {
						status, code = http.StatusConflict, "already_a_member"
					}
				}
				if response.Code != status || !strings.Contains(response.Body.String(), `"`+code+`"`) || strings.Contains(response.Body.String(), "token=") {
					t.Fatalf("%s resends %s by %s = %d %s, want %d %s", caller.name, target.name, delivery, response.Code, response.Body.String(), status, code)
				}
			}
		}
	}
	after := desk.rows(t, `SELECT count(*) FROM invite_link_tokens`) + desk.rows(t, `SELECT count(*) FROM invite_emails`)
	if after != before || !desk.invite(t, "newbie@more.example").ExpiresAt.Equal(expiry) {
		t.Fatalf("a refused resend changed something: %d then %d rows", before, after)
	}
}

func TestResendDoesNotReviveAnOldLink(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	invite, old := desk.linkInvite(t, "ann@revive.example")
	desk.clock.set(trialStart.Add(8 * 24 * time.Hour))
	if state := desk.previewState(t, old); state != "expired" {
		t.Fatalf("an 8 day old link = %s", state)
	}
	if state := desk.invite(t, "ann@revive.example").State; state != "expired" {
		t.Fatalf("invite state = %s", state)
	}
	renewed := desk.resend(t, invite.ID, "link")
	if state := desk.previewState(t, old); state != "expired" {
		t.Fatalf("the old link after a resend = %s, want expired", state)
	}
	if code := desk.redeem(t, old); code != http.StatusUnauthorized {
		t.Fatalf("redeem old = %d", code)
	}
	if code := desk.redeem(t, *renewed.URL); code != http.StatusOK {
		t.Fatalf("redeem new = %d", code)
	}
}

func TestARepeatedLinkBatchSaysLinksWereShownOnce(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	body := map[string]any{"emails": []string{"ann@once.example", "bob@once.example"}, "delivery": "link"}
	first := desk.bulkRaw(t, desk.admin, body, "key-1")
	wantResponse(t, first, http.StatusCreated, "")
	var shown inviteBatch
	decode(t, first, &shown)
	for _, item := range shown.Items {
		if item.URL == nil || !inviteLinkPattern.MatchString(*item.URL) {
			t.Fatalf("first answer = %+v, want a link each", item)
		}
	}
	again := desk.bulkRaw(t, desk.admin, body, "key-1")
	wantResponse(t, again, http.StatusOK, "")
	var replay inviteBatch
	decode(t, again, &replay)
	if replay.Delivery != "link" || len(replay.Items) != 2 {
		t.Fatalf("replay = %+v", replay)
	}
	for _, item := range replay.Items {
		if item.URL != nil || !strings.Contains(item.Message, "shown once") {
			t.Fatalf("replayed item = %+v, want no link and a message that says it was shown once", item)
		}
	}
	if strings.Contains(again.Body.String(), "token=") {
		t.Fatalf("replay holds a link: %s", again.Body.String())
	}
}

func TestInvitesMadeBeforeTheUpgradeStillWork(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	// What the image before the upgrade writes, also after the migration ran: the hash on the invite.
	legacy := func(address, token string) string {
		hash := sha256.Sum256([]byte(token))
		var id string
		if err := desk.pool.QueryRow(context.Background(), `INSERT INTO pairing_links(workspace_id,email,kind,role_ceiling,token_hash,created_by_agent_id,expires_at)
			VALUES($1,$2,'invite','agent',$3,(SELECT id FROM agents WHERE workspace_id=$1 LIMIT 1),$4) RETURNING id::text`,
			desk.workspace, address, hash[:], desk.clock.Now().Add(15*time.Minute)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := desk.pool.Exec(context.Background(), `INSERT INTO invite_roles(workspace_id,link_id,role_id)
			SELECT $1,$2,id FROM roles WHERE workspace_id=$1 AND system='agent'`, desk.workspace, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	link := func(token string) string { return testOrigin + "/sign-in?token=" + token }
	legacy("direct@old.example", "old-direct-token")
	if code := desk.redeem(t, link("old-direct-token")); code != http.StatusOK {
		t.Fatalf("redeem a link made before the upgrade = %d", code)
	}
	id := legacy("resent@old.example", "old-resent-token")
	if state := desk.invite(t, "resent@old.example").State; state != "link_made" {
		t.Fatalf("state = %s", state)
	}
	if state := desk.previewState(t, link("old-resent-token")); state != "pending" {
		t.Fatalf("old link = %s", state)
	}
	renewed := desk.resend(t, id, "link")
	if state := desk.previewState(t, link("old-resent-token")); state != "pending" {
		t.Fatalf("old link after resend = %s, want pending until its own expiry", state)
	}
	desk.clock.set(trialStart.Add(16 * time.Minute))
	if state := desk.previewState(t, link("old-resent-token")); state != "expired" {
		t.Fatalf("old link after 16 minutes = %s, want expired: a resend does not lengthen it", state)
	}
	if code := desk.redeem(t, *renewed.URL); code != http.StatusOK {
		t.Fatalf("redeem the new link = %d", code)
	}
}

func TestResendOfAnExpiredInviteTakesASeatAgain(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{hosted: true, plan: "team"})
	old, _ := desk.linkInvite(t, "old@seat.example")
	desk.clock.set(trialStart.Add(8 * 24 * time.Hour))
	filled := make([]string, 9)
	for i := range filled {
		filled[i] = fmt.Sprintf("p%d@seat.example", i)
	}
	batch := desk.bulk(t, map[string]any{"emails": filled, "delivery": "link"})
	if slices.ContainsFunc(batch.outcomes(), func(o string) bool { return o != "invited" }) {
		t.Fatalf("the expired invite holds no seat: %v", batch.outcomes())
	}
	refused := desk.resendRaw(t, desk.admin, old.ID, map[string]any{"delivery": "link"})
	wantResponse(t, refused, http.StatusPaymentRequired, "plan_limit_reached")
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+batch.Items[0].Invite.ID, nil, desk.admin, nil), http.StatusNoContent, "")
	desk.resend(t, old.ID, "link")
}

func TestRevokeStopsAWaitingEmailAndEveryLink(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	batch := desk.bulk(t, map[string]any{"emails": []string{"waiting@stop.example"}})
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+batch.Items[0].Invite.ID, nil, desk.admin, nil), http.StatusNoContent, "")
	if sent := desk.deliver(t); sent != 0 || desk.relay.count() != 0 {
		t.Fatalf("sent %d after revoking", sent)
	}
	if state := desk.invite(t, "waiting@stop.example").State; state != "revoked" {
		t.Fatalf("state = %s", state)
	}
	invite, first := desk.linkInvite(t, "linked@stop.example")
	second := desk.resend(t, invite.ID, "link")
	desk.resend(t, invite.ID, "email")
	desk.deliver(t)
	mailed := desk.relay.links("linked@stop.example")
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+invite.ID, nil, desk.admin, nil), http.StatusNoContent, "")
	for _, link := range []string{first, *second.URL, mailed[0]} {
		if code := desk.redeem(t, link); code != http.StatusUnauthorized || desk.previewState(t, link) != "revoked" {
			t.Fatalf("link after revoke = %d %s", code, desk.previewState(t, link))
		}
	}
}

func TestAServerWithoutMailGivesLinks(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{noMail: true})
	if desk.list(t).CanEmail {
		t.Fatal("can_email = true without a sender domain")
	}
	batch := desk.bulk(t, map[string]any{"emails": []string{"ann@nomail.example"}})
	if batch.Delivery != "link" || batch.Items[0].URL == nil || batch.Items[0].Invite.State != "link_made" {
		t.Fatalf("batch = %+v", batch)
	}
	refused := desk.bulkRaw(t, desk.admin, map[string]any{"emails": []string{"bob@nomail.example"}, "delivery": "email"}, "")
	wantResponse(t, refused, http.StatusConflict, "email_not_available")
	if got := len(desk.list(t).Items); got != 1 {
		t.Fatalf("invites = %d: a refused batch creates nothing", got)
	}
	id := batch.Items[0].Invite.ID
	wantResponse(t, desk.resendRaw(t, desk.admin, id, map[string]any{"delivery": "email"}), http.StatusConflict, "email_not_available")
	response := desk.resendRaw(t, desk.admin, id, map[string]any{})
	wantResponse(t, response, http.StatusCreated, "")
	var result resent
	decode(t, response, &result)
	if result.URL == nil {
		t.Fatal("no link from a resend without delivery")
	}
}

func TestInviteEmailLimits(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{hosted: true, plan: "team25"})
	anchor, _ := desk.linkInvite(t, "anchor@limits.example")
	desk.fillEmails(t, desk.workspace, anchor.ID, "other@limits.example", 49)
	batch := desk.bulk(t, map[string]any{"emails": []string{"fifty@limits.example", "fiftyone@limits.example"}})
	if !slices.Equal(batch.outcomes(), []string{"invited", "email_limit"}) {
		t.Fatalf("outcomes = %v: 50 emails a day for a workspace", batch.outcomes())
	}
	message := batch.Items[1].Message
	if !strings.Contains(message, "Make a link") {
		t.Fatalf("message = %q", message)
	}
	// Revoking and inviting again does not dodge the cap: it counts emails.
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+batch.Items[0].Invite.ID, nil, desk.admin, nil), http.StatusNoContent, "")
	if got := desk.bulk(t, map[string]any{"emails": []string{"fifty@limits.example"}}).outcomes(); !slices.Equal(got, []string{"email_limit"}) {
		t.Fatalf("after revoke = %v", got)
	}
	if got := desk.bulk(t, map[string]any{"emails": []string{"fifty@limits.example"}, "delivery": "link"}).outcomes(); !slices.Equal(got, []string{"invited"}) {
		t.Fatalf("make link while capped = %v", got)
	}
	// Five emails a day to one address, over the whole server.
	other := createSession(t, desk.api, desk.service, "Second Desk", "admin@second-desk.example.com")
	otherWorkspace := workspaceID(t, desk.api, other)
	response := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "shared@limits.example"}, other, nil)
	wantResponse(t, response, http.StatusCreated, "")
	var otherInvite struct {
		Invite inviteView `json:"invite"`
	}
	decode(t, response, &otherInvite)
	desk.fillEmails(t, otherWorkspace, otherInvite.Invite.ID, "shared@limits.example", 4)
	third := createSession(t, desk.api, desk.service, "Third Desk", "admin@third-desk.example.com")
	body := map[string]any{"emails": []string{"shared@limits.example"}}
	fifth := desk.bulkRaw(t, third, body, "")
	wantResponse(t, fifth, http.StatusCreated, "")
	var one inviteBatch
	decode(t, fifth, &one)
	if !slices.Equal(one.outcomes(), []string{"invited"}) {
		t.Fatalf("fifth email = %v", one.outcomes())
	}
	fourth := createSession(t, desk.api, desk.service, "Fourth Desk", "admin@fourth-desk.example.com")
	sixth := desk.bulkRaw(t, fourth, body, "")
	wantResponse(t, sixth, http.StatusCreated, "")
	var two inviteBatch
	decode(t, sixth, &two)
	// The same words as the workspace's own cap: nobody learns another workspace invited this address.
	if !slices.Equal(two.outcomes(), []string{"email_limit"}) || two.Items[0].Message != message {
		t.Fatalf("sixth email = %+v", two.Items)
	}
	resend := desk.resendRaw(t, third, one.Items[0].Invite.ID, map[string]any{"delivery": "email"})
	wantResponse(t, resend, http.StatusTooManyRequests, "")
	desk.clock.set(trialStart.Add(2 * time.Minute))
	resend = desk.resendRaw(t, third, one.Items[0].Invite.ID, map[string]any{"delivery": "email"})
	wantResponse(t, resend, http.StatusTooManyRequests, "email_limit")
	if resend.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
}

func TestASelfHostedServerHasNoDailyInviteEmailCap(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	anchor, _ := desk.linkInvite(t, "anchor@free.example")
	desk.fillEmails(t, desk.workspace, anchor.ID, "x@free.example", 80)
	if got := desk.bulk(t, map[string]any{"emails": []string{"x@free.example"}}).outcomes(); !slices.Equal(got, []string{"invited"}) {
		t.Fatalf("outcomes = %v", got)
	}
}

func TestAnInviteLinkIsStoredNowhere(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	linked := desk.bulkRaw(t, desk.admin, map[string]any{"emails": []string{"ann@nowhere.example"}, "delivery": "link"}, "store-1")
	wantResponse(t, linked, http.StatusCreated, "")
	var shown inviteBatch
	decode(t, linked, &shown)
	batch := desk.bulk(t, map[string]any{"emails": []string{"bob@nowhere.example"}})
	desk.deliver(t)
	copied := desk.resend(t, shown.Items[0].Invite.ID, "link")
	desk.clock.set(trialStart.Add(2 * time.Minute))
	desk.resend(t, batch.Items[0].Invite.ID, "email")
	desk.deliver(t)
	links := append([]string{*shown.Items[0].URL, *copied.URL}, desk.relay.links("bob@nowhere.example")...)
	if len(links) != 4 {
		t.Fatalf("links = %v", links)
	}
	rows, err := desk.pool.Query(context.Background(), `SELECT quote_ident(table_name) FROM information_schema.tables WHERE table_schema=current_schema() AND table_type='BASE TABLE'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	rows.Close()
	for _, link := range links {
		token := linkToken(t, link)
		for _, needle := range []string{token, hex.EncodeToString([]byte(token))} {
			for _, table := range tables {
				if found := desk.rows(t, `SELECT count(*) FROM `+table+` t WHERE strpos(t::text,$1)>0`, needle); found != 0 {
					t.Fatalf("table %s holds a link token", table)
				}
			}
		}
	}
}

// A mail scanner follows the link and runs the page: neither uses the link nor counts as the person.
func TestAMailScannerNeitherSpendsNorOpensAnInvite(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	desk.bulk(t, map[string]any{"emails": []string{"ann@scan.example"}})
	desk.deliver(t)
	link := desk.relay.links("ann@scan.example")[0]
	for range 3 {
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		request(t, desk.api, http.MethodGet, parsed.RequestURI(), nil, "", nil)
		if state := desk.previewState(t, link); state != "pending" {
			t.Fatalf("preview = %s", state)
		}
	}
	invite := desk.invite(t, "ann@scan.example")
	if invite.State != "sent" || invite.OpenedAt != nil || invite.UsedAt != nil {
		t.Fatalf("after a scanner = %+v, want still only sent", invite)
	}
	if code := desk.redeem(t, link); code != http.StatusOK {
		t.Fatalf("redeem after scanning = %d", code)
	}
}

func (d inviteDesk) opened(t *testing.T, token string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, d.api, http.MethodPut, "/api/v1/auth/invite-opened", map[string]any{"token": token}, "", nil)
}

func TestOpenedIsRecordedOnce(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	desk.bulk(t, map[string]any{"emails": []string{"ann@open.example", "bob@open.example"}})
	desk.deliver(t)
	link := desk.relay.links("ann@open.example")[0]
	desk.clock.set(trialStart.Add(time.Hour))
	wantResponse(t, desk.opened(t, linkToken(t, link)), http.StatusNoContent, "")
	first := desk.invite(t, "ann@open.example")
	if first.State != "opened" || first.OpenedAt == nil || !first.OpenedAt.Equal(trialStart.Add(time.Hour)) || first.UsedAt != nil {
		t.Fatalf("after opening = %+v", first)
	}
	desk.clock.set(trialStart.Add(2 * time.Hour))
	wantResponse(t, desk.opened(t, linkToken(t, link)), http.StatusNoContent, "")
	if again := desk.invite(t, "ann@open.example"); !again.OpenedAt.Equal(*first.OpenedAt) {
		t.Fatalf("opened_at moved to %v", again.OpenedAt)
	}
	// Joining without the page's call counts too.
	if code := desk.redeem(t, desk.relay.links("bob@open.example")[0]); code != http.StatusOK {
		t.Fatal("redeem failed")
	}
	if joined := desk.invite(t, "bob@open.example"); joined.State != "joined" || joined.OpenedAt == nil {
		t.Fatalf("joined = %+v, want opened_at set", joined)
	}
	wantResponse(t, desk.opened(t, "made-up-token"), http.StatusUnauthorized, "invalid_link")
	pairing, err := desk.service.Pair(context.Background(), "invite-desk", "admin@invite-desk.example.com")
	if err != nil {
		t.Fatal(err)
	}
	wantResponse(t, desk.opened(t, linkToken(t, pairing)), http.StatusUnauthorized, "invalid_link")
}

func TestInvitesNeverCrossWorkspaces(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	other := createSession(t, desk.api, desk.service, "Other Desk", "boss@other.example")
	theirs := desk.bulkRaw(t, other, map[string]any{"emails": []string{"ann@cross.example"}, "delivery": "link"}, "")
	wantResponse(t, theirs, http.StatusCreated, "")
	var batch inviteBatch
	decode(t, theirs, &batch)
	theirID, theirLink := batch.Items[0].Invite.ID, *batch.Items[0].URL
	wantResponse(t, desk.resendRaw(t, desk.admin, theirID, map[string]any{"delivery": "link"}), http.StatusNotFound, "not_found")
	wantResponse(t, desk.resendRaw(t, desk.admin, theirID, map[string]any{"delivery": "email"}), http.StatusNotFound, "not_found")
	wantResponse(t, request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+theirID, nil, desk.admin, nil), http.StatusNotFound, "not_found")
	if got := len(desk.list(t).Items); got != 0 {
		t.Fatalf("A lists %d invites", got)
	}
	// An address invited, or a member, in B is new to A.
	mine := desk.bulk(t, map[string]any{"emails": []string{"ann@cross.example", "boss@other.example"}, "delivery": "link"})
	if !slices.Equal(mine.outcomes(), []string{"invited", "invited"}) {
		t.Fatalf("outcomes in A = %v", mine.outcomes())
	}
	var preview struct {
		WorkspaceName string `json:"workspace_name"`
	}
	decode(t, request(t, desk.api, http.MethodGet, "/api/v1/auth/invite-preview?token="+url.QueryEscape(linkToken(t, theirLink)), nil, "", nil), &preview)
	if preview.WorkspaceName != "Other Desk" {
		t.Fatalf("B's link names %q", preview.WorkspaceName)
	}
	preview.WorkspaceName = ""
	decode(t, request(t, desk.api, http.MethodGet, "/api/v1/auth/invite-preview?token="+url.QueryEscape(linkToken(t, *mine.Items[0].URL)), nil, "", nil), &preview)
	if preview.WorkspaceName != "Invite Desk" {
		t.Fatalf("A's link names %q", preview.WorkspaceName)
	}
}

func TestInviteLinksLastSevenDaysAndPairingLinksFifteenMinutes(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	_, bulk := desk.linkInvite(t, "ann@week.example")
	single := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "bob@week.example"}, desk.admin, nil)
	wantResponse(t, single, http.StatusCreated, "")
	var created struct {
		URL    string     `json:"url"`
		Invite inviteView `json:"invite"`
	}
	decode(t, single, &created)
	week := trialStart.Add(7 * 24 * time.Hour)
	for _, address := range []string{"ann@week.example", "bob@week.example"} {
		if got := desk.invite(t, address).ExpiresAt; !got.Equal(week) {
			t.Fatalf("%s expires %v, want %v", address, got, week)
		}
	}
	pairing, err := desk.service.Pair(context.Background(), "invite-desk", "admin@invite-desk.example.com")
	if err != nil {
		t.Fatal(err)
	}
	desk.clock.set(trialStart.Add(16 * time.Minute))
	if code := desk.redeem(t, pairing); code != http.StatusUnauthorized {
		t.Fatalf("pairing link after 16 minutes = %d, want 401", code)
	}
	desk.clock.set(week.Add(-time.Minute))
	if state := desk.previewState(t, bulk); state != "pending" {
		t.Fatalf("invite link a minute before a week = %s", state)
	}
	desk.clock.set(week.Add(time.Minute))
	for _, link := range []string{bulk, created.URL} {
		if state, code := desk.previewState(t, link), desk.redeem(t, link); state != "expired" || code != http.StatusUnauthorized {
			t.Fatalf("after a week = %s %d", state, code)
		}
	}
}

// A link for someone already in the workspace opens a live account: it keeps the 15 minutes of today.
func TestASignInLinkForAMemberLastsFifteenMinutes(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	desk.join(t, "mem@fifteen.example")
	response := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "mem@fifteen.example"}, desk.admin, nil)
	wantResponse(t, response, http.StatusCreated, "")
	var created struct {
		URL    string     `json:"url"`
		Invite inviteView `json:"invite"`
	}
	decode(t, response, &created)
	if !created.Invite.ExpiresAt.Equal(trialStart.Add(15 * time.Minute)) {
		t.Fatalf("expires %v, want 15 minutes", created.Invite.ExpiresAt)
	}
	resent := desk.resend(t, created.Invite.ID, "link")
	if !resent.Invite.ExpiresAt.Equal(trialStart.Add(15 * time.Minute)) {
		t.Fatalf("resend expires %v, want 15 minutes", resent.Invite.ExpiresAt)
	}
	batch := desk.bulk(t, map[string]any{"emails": []string{"mem@fifteen.example"}})
	if batch.Items[0].Outcome != "already_member" || batch.Items[0].Member == nil || len(batch.Items[0].Member.RoleIDs) == 0 {
		t.Fatalf("bulk on a member = %+v", batch.Items[0])
	}
	desk.clock.set(trialStart.Add(16 * time.Minute))
	for _, link := range []string{created.URL, *resent.URL} {
		if state, code := desk.previewState(t, link), desk.redeem(t, link); state != "expired" || code != http.StatusUnauthorized {
			t.Fatalf("after 16 minutes = %s %d", state, code)
		}
	}
}

func TestASandboxInvitesNobody(t *testing.T) {
	desk := newSandboxDesk(t, nil)
	desk.create(t)
	sandbox := desk.enter(t, desk.admin)
	response := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites/bulk", map[string]any{"emails": []string{"a@sandbox.example"}}, sandbox, nil)
	wantResponse(t, response, http.StatusConflict, "sandbox_refused")
	response = request(t, desk.api, http.MethodPost, "/api/v1/auth/invites/00000000-0000-0000-0000-000000000000/resend", map[string]any{}, sandbox, nil)
	wantResponse(t, response, http.StatusConflict, "sandbox_refused")
}

// Fifty invites of a batch are one press: the whole answer comes within 200 ms p95.
func TestBulkInviteLatencyBudget(t *testing.T) {
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.MaxConns = 1
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	desk := newInviteDesk(t, inviteDeskOptions{pool: pool})
	var samples []time.Duration
	for round := range 21 {
		addresses := make([]string, 50)
		for i := range addresses {
			addresses[i] = fmt.Sprintf("p%d-%d@speed.example", round, i)
		}
		started := time.Now()
		response := desk.bulkRaw(t, desk.admin, map[string]any{"emails": addresses}, fmt.Sprintf("speed-%d", round))
		elapsed := time.Since(started)
		wantResponse(t, response, http.StatusCreated, "")
		if round > 0 {
			samples = append(samples, elapsed)
		}
	}
	slices.Sort(samples)
	p95 := samples[len(samples)*95/100]
	t.Logf("bulk invite of 50: p95 %s", p95)
	if p95 > 200*time.Millisecond {
		t.Fatalf("p95 = %s, budget 200ms", p95)
	}
}

func (d inviteDesk) memberID(t *testing.T, address string) string {
	t.Helper()
	var id string
	if err := d.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE email=$1`, address).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// An admin who is deactivated takes the invites they made with them: no link of theirs signs anyone in and
// no waiting email goes.
func TestADeactivatedInvitersInvitesAreRevoked(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	leaver := desk.join(t, "leaver@gone.example", "Admin")
	response := desk.bulkRaw(t, leaver, map[string]any{"emails": []string{"friend@gone.example"}, "roles": []string{"Admin"}, "delivery": "link"}, "")
	wantResponse(t, response, http.StatusCreated, "")
	var linked inviteBatch
	decode(t, response, &linked)
	wantResponse(t, desk.bulkRaw(t, leaver, map[string]any{"emails": []string{"waiting@gone.example"}}, ""), http.StatusCreated, "")

	off := request(t, desk.api, http.MethodPatch, "/api/v1/agents/"+desk.memberID(t, "leaver@gone.example"), map[string]any{"active": false}, desk.admin, nil)
	wantResponse(t, off, http.StatusOK, "")

	for _, address := range []string{"friend@gone.example", "waiting@gone.example"} {
		if state := desk.invite(t, address).State; state != "revoked" {
			t.Errorf("%s = %s, want revoked", address, state)
		}
	}
	if sent := desk.deliver(t); sent != 0 {
		t.Errorf("%d emails of a deactivated inviter went", sent)
	}
	if got := desk.rows(t, `SELECT count(*) FROM invite_emails WHERE status='cancelled'`); got != 1 {
		t.Errorf("cancelled emails = %d, want 1", got)
	}
	if code := desk.redeem(t, *linked.Items[0].URL); code != http.StatusUnauthorized {
		t.Errorf("redeem = %d, want 401", code)
	}
}

// An invite works only while the person responsible for it could still give its roles. Sending it again makes
// the sender responsible.
func TestAnInviteStopsWorkingWhenItsInviterCouldNoLongerGiveIt(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	demoted := desk.join(t, "demoted@down.example", "Admin")
	response := desk.bulkRaw(t, demoted, map[string]any{"emails": []string{"friend@down.example"}, "roles": []string{"Admin"}, "delivery": "link"}, "")
	wantResponse(t, response, http.StatusCreated, "")
	var linked inviteBatch
	decode(t, response, &linked)
	wantResponse(t, desk.bulkRaw(t, demoted, map[string]any{"emails": []string{"waiting@down.example"}, "roles": []string{"Admin"}}, ""), http.StatusCreated, "")
	// A sign-in invite of an existing member, waiting to be emailed.
	desk.join(t, "colleague@down.example")
	wantResponse(t, request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "colleague@down.example", "roles": []string{"Admin"}}, demoted, nil), http.StatusCreated, "")
	wantResponse(t, desk.resendRaw(t, demoted, desk.invite(t, "colleague@down.example").ID, map[string]any{"delivery": "email"}), http.StatusCreated, "")
	change := request(t, desk.api, http.MethodPut, "/api/v1/agents/"+desk.memberID(t, "demoted@down.example")+"/roles", map[string]any{"roles": []string{"Agent"}}, desk.admin, nil)
	wantResponse(t, change, http.StatusOK, "")
	link := *linked.Items[0].URL

	if state := desk.previewState(t, link); state != "revoked" {
		t.Errorf("preview = %s, want revoked", state)
	}
	refused := request(t, desk.api, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, link)}, "", nil)
	wantResponse(t, refused, http.StatusUnauthorized, "invalid_link")
	if got := desk.rows(t, `SELECT count(*) FROM agents WHERE email='friend@down.example'`); got != 0 {
		t.Fatal("the invite of a demoted admin made an agent")
	}
	if sent := desk.deliver(t); sent != 0 {
		t.Errorf("%d emails went for a demoted inviter", sent)
	}
	// The list says why the waiting email did not go; no link was made for it.
	if waiting := desk.invite(t, "waiting@down.example"); waiting.State != "not_sent" || waiting.SendError == nil || *waiting.SendError != "inviter_changed" {
		t.Errorf("waiting = %+v", waiting)
	}

	// An admin who can still give the roles sends it again, and it works, the earlier link too.
	desk.clock.set(trialStart.Add(2 * time.Minute))
	desk.resend(t, linked.Items[0].Invite.ID, "link")
	if code := desk.redeem(t, link); code != http.StatusOK {
		t.Fatalf("redeem after an admin sent it again = %d", code)
	}
}

func TestRevokingAJoinedInviteIsRefused(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	invite, link := desk.linkInvite(t, "ann@joined.example")
	if code := desk.redeem(t, link); code != http.StatusOK {
		t.Fatalf("redeem = %d", code)
	}
	response := request(t, desk.api, http.MethodDelete, "/api/v1/auth/invites/"+invite.ID, nil, desk.admin, nil)
	wantResponse(t, response, http.StatusConflict, "invite_joined")
	if state := desk.invite(t, "ann@joined.example").State; state != "joined" {
		t.Fatalf("state = %s", state)
	}
	// A row an older server revoked after the join still says joined.
	if _, err := desk.pool.Exec(context.Background(), `UPDATE pairing_links SET revoked_at=now() WHERE id=$1`, invite.ID); err != nil {
		t.Fatal(err)
	}
	if state := desk.invite(t, "ann@joined.example").State; state != "joined" {
		t.Fatalf("state after an older revoke = %s", state)
	}
}

// An email sent after the person opened the page says what became of it.
func TestAResendAfterOpeningShowsWhatTheEmailDid(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	invite, link := desk.linkInvite(t, "ann@later.example")
	wantResponse(t, desk.opened(t, linkToken(t, link)), http.StatusNoContent, "")
	desk.clock.set(trialStart.Add(8 * 24 * time.Hour))
	desk.resend(t, invite.ID, "email")
	if state := desk.invite(t, "ann@later.example").State; state != "sending" {
		t.Fatalf("state = %s, want sending", state)
	}
	desk.relay.fails = append(desk.relay.fails, email.Refused(&textproto.Error{Code: 550, Msg: "no such user"}))
	desk.deliver(t)
	got := desk.invite(t, "ann@later.example")
	if got.State != "not_sent" || got.SendError == nil || *got.SendError != "refused" {
		t.Fatalf("invite = %+v", got)
	}
}

func TestAnAddressWithAControlCharacterIsRefusedAlone(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	response := desk.bulkRaw(t, desk.admin, map[string]any{"emails": []string{"a\u0000b@odd.example", "ab@odd.example"}, "delivery": "link"}, "nul-1")
	wantResponse(t, response, http.StatusCreated, "")
	var batch inviteBatch
	decode(t, response, &batch)
	if got := batch.outcomes(); !slices.Equal(got, []string{"invalid_email", "invited"}) || strings.ContainsRune(batch.Items[0].Input, 0) {
		t.Fatalf("batch = %v %q", got, batch.Items[0].Input)
	}
}

// The single invite keeps no spaces around the address, and an address mail cannot reach is never queued.
func TestTheSingleInviteRouteKeepsASendableAddress(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	one := func(address string) {
		response := request(t, desk.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": address}, desk.admin, nil)
		wantResponse(t, response, http.StatusCreated, "")
	}
	one(" Ann@single.example ")
	if got := desk.bulk(t, map[string]any{"emails": []string{"ann@single.example"}}).outcomes(); !slices.Equal(got, []string{"already_invited"}) {
		t.Fatalf("outcomes = %v", got)
	}
	one("Bo <bo@single.example>")
	bo := desk.invite(t, "bo <bo@single.example>").ID
	wantResponse(t, desk.resendRaw(t, desk.admin, bo, map[string]any{"delivery": "email"}), http.StatusConflict, "email_not_available")
	response := desk.resendRaw(t, desk.admin, bo, map[string]any{})
	wantResponse(t, response, http.StatusCreated, "")
	var result resent
	decode(t, response, &result)
	if result.URL == nil || desk.rows(t, `SELECT count(*) FROM invite_emails`) != 0 {
		t.Fatalf("resend = %+v: want a link and no email queued", result)
	}
}

func TestALockedWorkspaceSendsNoInviteAgain(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{hosted: true, plan: "team"})
	invite, _ := desk.linkInvite(t, "ann@locked.example")
	if _, err := desk.pool.Exec(context.Background(), `DELETE FROM workspace_comp_plans`); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.pool.Exec(context.Background(), `UPDATE workspaces SET trial_ends_at=$1`, trialStart.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, delivery := range []string{"link", "email"} {
		wantResponse(t, desk.resendRaw(t, desk.admin, invite.ID, map[string]any{"delivery": delivery}), http.StatusPaymentRequired, "workspace_locked")
	}
	// The service refuses too, whatever stands in front of it.
	principal, err := desk.service.Authenticate(context.Background(), desk.admin, false)
	if err != nil {
		t.Fatal(err)
	}
	var locked *domain.LockedError
	if _, _, err := desk.service.ResendInvite(context.Background(), principal, invite.ID, "link", true); !errors.As(err, &locked) {
		t.Fatalf("resend in a locked workspace = %v", err)
	}
}

func TestSendingAgainReplacesTheWaitingEmail(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	batch := desk.bulk(t, map[string]any{"emails": []string{"ann@once.example"}})
	desk.clock.set(trialStart.Add(2 * time.Minute))
	desk.resend(t, batch.Items[0].Invite.ID, "email")
	if sent := desk.deliver(t); sent != 1 {
		t.Fatalf("sent %d, want one email", sent)
	}
}

func TestAnInviteOfSomeoneWhoJoinedSinceIsNotSentAgain(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	invite, _ := desk.linkInvite(t, "ann@since.example")
	desk.join(t, "ann@since.example")
	wantResponse(t, desk.resendRaw(t, desk.admin, invite.ID, map[string]any{"delivery": "link"}), http.StatusConflict, "already_a_member")
}

// Only a workspace's own host records its invites as opened, and guessing tokens there is limited.
func TestOpenedIsRefusedOnAnotherHostAndForGuessedTokens(t *testing.T) {
	api, _, session, _ := clockedAPI(t, func(config *httpapi.Config) { config.HelpCenterDomain = "example.net" })
	site := helpCenterSite(api)
	alpha := session("Alpha Opened", "admin@alpha-opened.example.com")
	beta := session("Beta Opened", "admin@beta-opened.example.com")
	alphaHost, betaHost := workspaceSlug(t, api, alpha)+".example.net", workspaceSlug(t, api, beta)+".example.net"
	_, link := createContractInvite(t, api, alpha, "new@alpha-opened.example.com", "agent")
	open := func(host, token string) int {
		req := newRequest(t, http.MethodPut, "/api/v1/auth/invite-opened", map[string]any{"token": token}, "", nil)
		req.RemoteAddr, req.Host, req.URL.Host = "192.0.2.30:4242", host, host
		req.Header.Set("Origin", "http://"+host)
		return serve(site, req).Code
	}
	if code := open(betaHost, linkToken(t, link)); code != http.StatusUnauthorized {
		t.Fatalf("on another workspace's host = %d, want 401", code)
	}
	if code := open(alphaHost, linkToken(t, link)); code != http.StatusNoContent {
		t.Fatalf("on its own host = %d, want 204", code)
	}
	for range 30 {
		open(alphaHost, "no-such-token")
	}
	if code := open(alphaHost, "no-such-token"); code != http.StatusTooManyRequests {
		t.Fatalf("after 30 guesses = %d, want 429", code)
	}
}

// A browser that already holds a session cookie, whatever it is worth, joins with every kind of invite link.
func TestABrowserWithACookieCanStillJoin(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	elsewhere := createSession(t, desk.api, desk.service, "other-desk", "boss@other.example")
	join := func(link, cookie string) int {
		req := newRequest(t, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": linkToken(t, link), "session_type": "cookie"}, "",
			&http.Cookie{Name: "colliedesk_session", Value: cookie})
		return serve(desk.api, req).Code
	}
	cookies := []struct{ name, value string }{{"another workspace's", elsewhere}, {"this workspace's", desk.admin}, {"a worthless", "no-such-session"}}
	for index, cookie := range cookies {
		_, bulk := desk.linkInvite(t, fmt.Sprintf("bulk%d@cookie.example", index))
		invite, _ := desk.linkInvite(t, fmt.Sprintf("resend%d@cookie.example", index))
		desk.clock.set(desk.clock.Now().Add(2 * time.Minute))
		again := desk.resend(t, invite.ID, "link")
		address := fmt.Sprintf("mail%d@cookie.example", index)
		desk.bulk(t, map[string]any{"emails": []string{address}})
		desk.deliver(t)
		mailed := desk.relay.links(address)
		if len(mailed) != 1 {
			t.Fatalf("links mailed to %s = %v", address, mailed)
		}
		for kind, link := range map[string]string{"bulk": bulk, "resend": *again.URL, "email": mailed[0]} {
			if code := join(link, cookie.value); code != http.StatusOK {
				t.Errorf("%s link with %s cookie = %d, want 200", kind, cookie.name, code)
			}
		}
	}
}

// Nobody is told to ask a person who can no longer invite them: the preview names no inviter.
func TestThePreviewNamesNoInviterWhoCannotHelp(t *testing.T) {
	desk := newInviteDesk(t, inviteDeskOptions{})
	invitedBy := func(link string) *string {
		response := request(t, desk.api, http.MethodGet, "/api/v1/auth/invite-preview?token="+url.QueryEscape(linkToken(t, link)), nil, "", nil)
		wantResponse(t, response, http.StatusOK, "")
		var preview struct {
			InvitedBy *string `json:"invited_by"`
		}
		decode(t, response, &preview)
		return preview.InvitedBy
	}
	link := func(admin, address string) string {
		response := desk.bulkRaw(t, admin, map[string]any{"emails": []string{address}, "roles": []string{"Admin"}, "delivery": "link"}, "")
		wantResponse(t, response, http.StatusCreated, "")
		var batch inviteBatch
		decode(t, response, &batch)
		return *batch.Items[0].URL
	}
	leaver := desk.join(t, "leaver@who.example", "Admin")
	demoted := desk.join(t, "demoted@who.example", "Admin")
	gone, down := link(leaver, "one@who.example"), link(demoted, "two@who.example")
	used := link(leaver, "three@who.example")
	if code := desk.redeem(t, used); code != http.StatusOK {
		t.Fatalf("redeem = %d", code)
	}
	if by := invitedBy(gone); by == nil || *by != "leaver@who.example" {
		t.Fatalf("invited_by = %v", by)
	}
	wantResponse(t, request(t, desk.api, http.MethodPatch, "/api/v1/agents/"+desk.memberID(t, "leaver@who.example"), map[string]any{"active": false}, desk.admin, nil), http.StatusOK, "")
	wantResponse(t, request(t, desk.api, http.MethodPut, "/api/v1/agents/"+desk.memberID(t, "demoted@who.example")+"/roles", map[string]any{"roles": []string{"Agent"}}, desk.admin, nil), http.StatusOK, "")
	for name, previewed := range map[string]string{"revoked with its deactivated inviter": gone, "used": used, "its inviter lost the role": down} {
		if by := invitedBy(previewed); by != nil {
			t.Errorf("%s: invited_by = %q, want null", name, *by)
		}
	}
}
