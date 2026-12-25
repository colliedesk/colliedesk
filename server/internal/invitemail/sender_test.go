package invitemail_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/invitemail"
	"github.com/jackc/pgx/v5"
)

const (
	origin = "https://app.colliedesk.example"
	from   = "noreply@mail.colliedesk.example"
)

// relay is the SMTP relay, an external boundary. An error that may have arrived keeps the message, as the
// recipient would have it.
type relay struct {
	mu    sync.Mutex
	sent  []string
	fails []error
}

func (r *relay) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.fails) > 0 {
		err := r.fails[0]
		r.fails = r.fails[1:]
		if errors.Is(err, email.ErrOutcomeUnknown) {
			r.sent = append(r.sent, to[0]+"\n"+string(message))
		}
		return err
	}
	r.sent = append(r.sent, to[0]+"\n"+string(message))
	return nil
}

func (r *relay) messages(t *testing.T) []*mail.Message {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	messages := make([]*mail.Message, len(r.sent))
	for i, raw := range r.sent {
		parsed, err := mail.ReadMessage(strings.NewReader(raw[strings.IndexByte(raw, '\n')+1:]))
		if err != nil {
			t.Fatal(err)
		}
		messages[i] = parsed
	}
	return messages
}

func body(t *testing.T, message *mail.Message) string {
	t.Helper()
	decoded, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	return string(decoded)
}

func subject(t *testing.T, message *mail.Message) string {
	t.Helper()
	decoded, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

var linkPattern = regexp.MustCompile(`https://[^\s"<>]+/sign-in\?token=[A-Za-z0-9_\-%.]+`)

type env struct {
	ctx       context.Context
	db        *database.DB
	service   *auth.Service
	principal auth.Principal
	relay     *relay
	now       time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	pool := databasetest.Pool(t)
	e := &env{ctx: ctx, db: database.New(pool), relay: &relay{}, now: time.Date(2026, time.November, 2, 9, 0, 0, 0, time.UTC)}
	e.service = auth.NewWithDB(e.db, origin).WithClock(func() time.Time { return e.now })
	_, pairing, err := e.service.CreateWorkspace(ctx, "Northwind Help", "tu@northwind.example.com")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(pairing)
	if err != nil {
		t.Fatal(err)
	}
	redeemed, err := e.service.Redeem(ctx, parsed.Query().Get("token"), "", "test", false)
	if err != nil {
		t.Fatal(err)
	}
	e.principal, err = e.service.Authenticate(ctx, redeemed.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE agents SET display_name='Tu Hoang' WHERE workspace_id=$1`, e.principal.Workspace.ID)
	return e
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := e.db.Privileged(e.ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(e.ctx, sql, args...)
		return err
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *env) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := e.db.Privileged(e.ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, sql).Scan(&n)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// invite queues an invite email to address.
func (e *env) invite(t *testing.T, address string) domain.Invite {
	t.Helper()
	batch, err := e.service.CreateInvites(e.ctx, e.principal, auth.NewInvites{
		Addresses: []auth.InviteAddress{{Input: address, Email: address}}, Delivery: auth.DeliveryEmail, CanEmail: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Items[0].Invite == nil {
		t.Fatalf("batch = %+v", batch.Items[0])
	}
	return *batch.Items[0].Invite
}

func (e *env) run(t *testing.T) int {
	t.Helper()
	sent, err := invitemail.Sender{Auth: e.service, Mailer: e.relay, From: from, Hosted: true}.RunOnce(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return sent
}

func (e *env) state(t *testing.T, id string) domain.Invite {
	t.Helper()
	invites, err := e.service.ListInvites(e.ctx, e.principal.Workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, invite := range invites {
		if invite.ID == id {
			return invite
		}
	}
	t.Fatalf("no invite %s", id)
	return domain.Invite{}
}

func (e *env) previewState(t *testing.T, link string) string {
	t.Helper()
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := e.service.PreviewInvite(e.ctx, parsed.Query().Get("token"))
	if err != nil {
		t.Fatal(err)
	}
	return preview.State
}

func (e *env) links(t *testing.T) []string {
	t.Helper()
	var links []string
	for _, message := range e.relay.messages(t) {
		links = append(links, linkPattern.FindString(body(t, message)))
	}
	return links
}

func TestInviteEmailNamesWhoInvitedAndWhen(t *testing.T) {
	e := newEnv(t)
	e.invite(t, "ann@northwind.example.com")
	if sent := e.run(t); sent != 1 {
		t.Fatalf("sent = %d", sent)
	}
	message := e.relay.messages(t)[0]
	address, err := mail.ParseAddress(message.Header.Get("From"))
	if err != nil || address.Name != "Colliedesk" || address.Address != from {
		t.Fatalf("From = %q", message.Header.Get("From"))
	}
	if got, want := subject(t, message), "Tu Hoang invited you to Northwind Help on Colliedesk"; got != want {
		t.Fatalf("subject = %q, want %q", got, want)
	}
	text := body(t, message)
	for _, want := range []string{"Tu Hoang", "tu@northwind.example.com", "Northwind Help", "Agent", "9 November 2026", "If you did not expect this"} {
		if !strings.Contains(text, want) {
			t.Fatalf("body lacks %q:\n%s", want, text)
		}
	}
	if link := linkPattern.FindString(text); link == "" || e.previewState(t, link) != "pending" {
		t.Fatalf("link = %q", link)
	}
	if message.Header.Get("Message-ID") == "" {
		t.Fatal("no Message-ID")
	}
}

// Workspace and person names are typed by the customer and land in a stranger's inbox.
func TestATypedNameCannotCarryALinkOrAHeader(t *testing.T) {
	for _, name := range []string{
		"Visit www.evil.example now", "Win at https://evil.example/x", "Deals on evil.example",
		"Ann\r\nBcc: victim@evil.example", "PayPal Support",
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.exec(t, `UPDATE workspaces SET name=$2 WHERE id=$1`, e.principal.Workspace.ID, name)
			e.exec(t, `UPDATE agents SET display_name=$2 WHERE workspace_id=$1`, e.principal.Workspace.ID, name)
			e.principal.Workspace.Name, e.principal.Agent.DisplayName = name, name
			e.invite(t, "ann@northwind.example.com")
			e.run(t)
			message := e.relay.messages(t)[0]
			if message.Header.Get("Bcc") != "" {
				t.Fatal("a name added a header")
			}
			header, text := subject(t, message), body(t, message)
			for _, bad := range []string{"evil.example", "PayPal", "Bcc:"} {
				if strings.Contains(header+text, bad) {
					t.Fatalf("the name %q reached the mail: subject %q\n%s", name, header, text)
				}
			}
			if !strings.HasPrefix(header, "tu@northwind.example.com invited you to northwind-help") {
				t.Fatalf("subject = %q, want the email and the slug instead", header)
			}
		})
	}
}

func TestARelayTimeoutLeavesBothLinksWorking(t *testing.T) {
	e := newEnv(t)
	invite := e.invite(t, "ann@northwind.example.com")
	e.relay.fails = []error{email.OutcomeUnknown(errors.New("SMTP end of data: i/o timeout"))}
	if sent := e.run(t); sent != 0 {
		t.Fatalf("sent = %d", sent)
	}
	if state := e.state(t, invite.ID).State; state != "sending" {
		t.Fatalf("state = %s", state)
	}
	e.now = e.now.Add(2 * time.Minute)
	if sent := e.run(t); sent != 1 {
		t.Fatalf("retry sent = %d", sent)
	}
	links := e.links(t)
	if len(links) != 2 || links[0] == links[1] {
		t.Fatalf("links = %v", links)
	}
	for _, link := range links {
		if state := e.previewState(t, link); state != "pending" {
			t.Fatalf("link %s = %s: the mail that may have arrived must still work", link, state)
		}
	}
}

func TestTenFailedConnectionsKeepTheLinkThatArrived(t *testing.T) {
	e := newEnv(t)
	invite := e.invite(t, "ann@northwind.example.com")
	e.run(t)
	arrived := e.links(t)[0]
	e.now = e.now.Add(2 * time.Minute)
	if _, _, err := e.service.ResendInvite(e.ctx, e.principal, invite.ID, auth.DeliveryEmail, true); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("connect 127.0.0.1:25: connection refused")
	for range 10 {
		e.relay.fails = []error{refused}
		e.run(t)
		e.now = e.now.Add(4 * time.Hour)
	}
	if got := e.count(t, `SELECT count(*) FROM invite_link_tokens`); got != 1 {
		t.Fatalf("%d link hashes, want only the one that arrived", got)
	}
	if state := e.previewState(t, arrived); state != "pending" {
		t.Fatalf("the arrived link = %s", state)
	}
}

func TestARefusedAddressIsNotRetried(t *testing.T) {
	e := newEnv(t)
	invite := e.invite(t, "nobody@northwind.example.com")
	e.relay.fails = []error{email.Refused(&textproto.Error{Code: 550, Msg: "no such user"})}
	e.run(t)
	got := e.state(t, invite.ID)
	if got.State != "not_sent" || got.SendError == nil || *got.SendError != "refused" || got.SentAt != nil {
		t.Fatalf("invite = %+v", got)
	}
	e.now = e.now.Add(48 * time.Hour)
	if sent := e.run(t); sent != 0 || len(e.links(t)) != 0 {
		t.Fatal("a refused address was tried again")
	}
}

func TestTemporaryFailuresGiveUpAfterADay(t *testing.T) {
	e := newEnv(t)
	invite := e.invite(t, "ann@northwind.example.com")
	busy := &textproto.Error{Code: 451, Msg: "try later"}
	// 1, 5, 15, 60 minutes, then every 4 hours, until 24 hours passed.
	waits := []time.Duration{0, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour, 4 * time.Hour, 4 * time.Hour, 4 * time.Hour, 4 * time.Hour}
	for i, wait := range waits {
		e.now = e.now.Add(wait)
		e.relay.fails = []error{busy}
		if i > 0 {
			// Nothing is due a second before the wait ends.
			e.now = e.now.Add(-time.Second)
			if e.run(t); len(e.relay.fails) != 1 {
				t.Fatalf("try %d came before its time", i)
			}
			e.now = e.now.Add(time.Second)
		}
		e.run(t)
		if len(e.relay.fails) != 0 {
			t.Fatalf("try %d did not happen after %s", i, wait)
		}
		if state := e.state(t, invite.ID).State; state != "sending" {
			t.Fatalf("try %d: state = %s", i, state)
		}
	}
	e.now = e.now.Add(4 * time.Hour)
	e.relay.fails = []error{busy}
	e.run(t)
	got := e.state(t, invite.ID)
	if got.State != "not_sent" || got.SendError == nil || *got.SendError != "gave_up" {
		t.Fatalf("after a day = %+v", got)
	}
	e.now = e.now.Add(4 * time.Hour)
	if sent := e.run(t); sent != 0 {
		t.Fatal("tried after giving up")
	}
}

// A relay that refuses the login or the sender says nothing about the address: the email is tried again.
func TestOnlyARefusalOfTheMessageIsFinal(t *testing.T) {
	e := newEnv(t)
	invite := e.invite(t, "ann@northwind.example.com")
	e.relay.fails = []error{fmt.Errorf("SMTP AUTH: %w", &textproto.Error{Code: 535, Msg: "bad credentials"})}
	e.run(t)
	if got := e.state(t, invite.ID); got.State != "sending" || got.SendError != nil {
		t.Fatalf("invite = %+v", got)
	}
	e.now = e.now.Add(2 * time.Hour)
	if sent := e.run(t); sent != 1 {
		t.Fatalf("sent %d after the relay was fixed", sent)
	}
}

// A claim locks the invite before the email, as sending again does, so the two cannot deadlock.
func TestAClaimAndASendAgainDoNotDeadlock(t *testing.T) {
	e := newEnv(t)
	invite := e.invite(t, "ann@northwind.example.com")
	due, err := e.service.DueInviteEmails(e.ctx, invitemail.AbandonedAfter, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %v %v", due, err)
	}
	again, err := e.db.BeginWorkspace(e.ctx, e.principal.Workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Rollback(e.ctx) //nolint:errcheck
	if _, err := again.Exec(e.ctx, `SELECT 1 FROM pairing_links WHERE id=$1 FOR UPDATE`, invite.ID); err != nil {
		t.Fatal(err)
	}
	claimed := make(chan error, 1)
	go func() {
		_, _, err := e.service.ClaimInviteEmail(e.ctx, due[0], invitemail.AbandonedAfter)
		claimed <- err
	}()
	time.Sleep(500 * time.Millisecond)
	_, err = again.Exec(e.ctx, `UPDATE invite_emails SET status='cancelled' WHERE link_id=$1 AND status='queued'`, invite.ID)
	if err == nil {
		err = again.Commit(e.ctx)
	}
	if err != nil {
		t.Errorf("sending again: %v", err)
	}
	if err := <-claimed; err != nil {
		t.Errorf("claim: %v", err)
	}
}

// What waits for an invite that was used or revoked, or for an address that is already a member, is not sent.
func TestAnEmailNobodyNeedsIsCancelled(t *testing.T) {
	for name, change := range map[string]string{
		"used":        `UPDATE pairing_links SET used_at=now() WHERE kind='invite'`,
		"revoked":     `UPDATE pairing_links SET revoked_at=now() WHERE kind='invite'`,
		"member":      `INSERT INTO agents(workspace_id,email,role) SELECT workspace_id,email,'agent' FROM invite_emails`,
		"deactivated": `INSERT INTO agents(workspace_id,email,role,deactivated_at) SELECT workspace_id,email,'agent',now() FROM invite_emails`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.invite(t, "ann@northwind.example.com")
			// Claimed by a server that stopped before sending.
			e.exec(t, `UPDATE invite_emails SET status='sending', claimed_at=$1`, e.now.Add(-time.Hour))
			e.exec(t, change)
			if sent := e.run(t); sent != 0 || len(e.links(t)) != 0 {
				t.Fatal("it was sent")
			}
			if got := e.count(t, `SELECT count(*) FROM invite_emails WHERE status='cancelled'`); got != 1 {
				t.Fatalf("cancelled = %d", got)
			}
		})
	}
}

func TestAnEmailAnotherServerIsSendingIsLeftAlone(t *testing.T) {
	e := newEnv(t)
	e.invite(t, "ann@northwind.example.com")
	// Two servers list the same waiting email; only the first claim sends it.
	due, err := e.service.DueInviteEmails(e.ctx, invitemail.AbandonedAfter, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %v %v", due, err)
	}
	for server, want := range []bool{true, false} {
		if _, claimed, err := e.service.ClaimInviteEmail(e.ctx, due[0], invitemail.AbandonedAfter); err != nil || claimed != want {
			t.Fatalf("server %d claimed=%v err=%v, want %v", server, claimed, err, want)
		}
	}
	if sent := e.run(t); sent != 0 {
		t.Fatalf("sent %d while another server holds it", sent)
	}
}

func TestATypedNameCannotHideAWebAddress(t *testing.T) {
	compose := func(name string) bool {
		message, err := invitemail.Compose(auth.InviteEmail{WorkspaceName: name, Slug: "the-slug", InviterEmail: "t@x.example", To: "a@x.example", Link: "https://l.example"}, from, time.Now(), true)
		if err != nil {
			t.Fatal(err)
		}
		return !strings.Contains(string(message), "invited you to the-slug")
	}
	for _, name := range []string{"evil。com", "evil．com", "evil｡com", "evil․com", "cafe\u0301.com", "evil\u200b.com", "evil.\u200bcom", "192.168.1.1/login", "пример。рф"} {
		if compose(name) {
			t.Errorf("%q went into the email", name)
		}
	}
	for _, name := range []string{"Zoë Café", "St. John Support", "Acme Inc.", "Support 2.0", "山田サポート"} {
		if !compose(name) {
			t.Errorf("%q was left out", name)
		}
	}
}
