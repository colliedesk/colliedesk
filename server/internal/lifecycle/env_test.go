package lifecycle_test

import (
	"context"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels/channelemail"
	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

func at(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}

// signedUp is when every test workspace signed up; its trial ends 14 days later.
var signedUp = at("2026-12-01T09:00:00Z")

func day(n float64) time.Time { return signedUp.Add(time.Duration(n * 24 * float64(time.Hour))) }

type sentMail struct{ To, Raw string }

// recordingMailer is the SMTP relay, an external boundary.
type recordingMailer struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *recordingMailer) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{To: to[0], Raw: string(message)})
	return nil
}

func (m *recordingMailer) all() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

type recordedEvent struct {
	Event, Workspace string
	Properties       map[string]any
}

type recordingFunnel struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (f *recordingFunnel) Record(event, workspaceID string, properties map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, recordedEvent{event, workspaceID, properties})
}

type env struct {
	db       *database.DB
	store    *store.Store
	mailer   *recordingMailer
	funnel   *recordingFunnel
	now      time.Time
	founding int
	service  *lifecycle.Service
	replies  string
	t        *testing.T
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := databasetest.Pool(t)
	// The hosted cloud: mail is forwarded to Colliedesk and replies can leave.
	email := channelemail.Config{HostedMailDomain: "mail.colliedesk.example", PlatformForwarding: true, Outbound: store.OutboundPolicy{Enabled: true}}
	e := &env{db: database.New(pool), store: store.New(pool).WithChannels(registry.New(registry.Config{Email: email})), mailer: &recordingMailer{}, funnel: &recordingFunnel{}, founding: 7}
	// The migration starts the sequence at the wall clock; the tests sign up at the fixed signedUp, so
	// the sequence starts a day before it, whatever day the tests run.
	e.exec(t, `UPDATE lifecycle_start SET since=$1`, signedUp.Add(-24*time.Hour))
	e.service = e.newService()
	return e
}

// newService is one server process: a second one is a second replica.
func (e *env) newService() *lifecycle.Service {
	return lifecycle.New(lifecycle.Config{DB: e.db, Store: e.store, Mailer: e.mailer, From: "Chinh <chinh@colliedesk.example>", ReplyTo: "chinh@replies.colliedesk.example",
		ReplyWorkspace: e.replies, Origin: "https://app.colliedesk.example", Funnel: e.funnel,
		Founding: func() (int, bool) { return e.founding, e.founding >= 0 }, Now: func() time.Time { return e.now }})
}

type workspace struct{ ID, Slug, Admin string }

// workspace is a cloud sign-up of signedUp whose trial ends 14 days later, with one admin named Ada Lovelace,
// a plain agent and an admin who left.
func (e *env) workspace(t *testing.T, name string) workspace {
	t.Helper()
	ctx := context.Background()
	admin := "ada@" + strings.ToLower(strings.ReplaceAll(name, " ", "")) + ".example"
	created, _, err := auth.NewWithDB(e.db, "https://app.colliedesk.example").CreateWorkspace(ctx, name, admin)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE workspaces SET created_at=$2 WHERE id=$1`, created.ID, signedUp)
	e.exec(t, `UPDATE agents SET display_name='Ada Lovelace', created_at=$2 WHERE workspace_id=$1`, created.ID, signedUp)
	e.exec(t, `INSERT INTO agents(workspace_id,email,role) VALUES($1,$2,'agent')`, created.ID, "agent@"+created.Slug+".example")
	e.exec(t, `INSERT INTO agents(workspace_id,email,role,deactivated_at,created_at) VALUES($1,$2,'admin',$3,$4)`, created.ID, "left@"+created.Slug+".example", signedUp, signedUp.Add(-time.Hour))
	e.exec(t, `INSERT INTO workspace_onboarding(workspace_id,created_at,cloud_signup) VALUES($1,$2,true)`, created.ID, signedUp)
	if _, err := e.store.SetTrialEnd(ctx, created.ID, day(14), "test", signedUp); err != nil {
		t.Fatal(err)
	}
	return workspace{ID: created.ID, Slug: created.Slug, Admin: admin}
}

// mailArrives records an email that became a message on the workspace's mailbox, as the inbound path does; direct
// is the person's own test message, which passed no support mailbox.
func (e *env) mailArrives(t *testing.T, w workspace, direct bool) {
	t.Helper()
	ctx := context.Background()
	channel, err := e.store.UpsertEmailChannel(ctx, w.ID, "support@"+w.Slug+".example", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Customer','customer-'||gen_random_uuid()||'@example.org') RETURNING id),
		v AS (INSERT INTO conversations(workspace_id,contact_id,channel_id,subject) SELECT $1,k.id,$2,'Where is my order' FROM k RETURNING id),
		m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body) SELECT $1,v.id,'incoming','Hello' FROM v RETURNING id)
		INSERT INTO channel_inbound_events(workspace_id,channel_id,state,raw,message_id) SELECT $1,$2,'processed',jsonb_build_object('direct',$3::boolean),m.id FROM m`,
		w.ID, channel.ChannelID, direct)
}

func (e *env) answer(t *testing.T, w workspace, set string, args ...any) {
	t.Helper()
	e.exec(t, `UPDATE workspace_onboarding SET `+set+` WHERE workspace_id=$1`, append([]any{w.ID}, args...)...)
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	err := e.db.Privileged(context.Background(), database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *env) value(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var out string
	err := e.db.Privileged(context.Background(), database.PrivilegeMigrate, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&out)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

// run passes at now and returns the keys of the emails that went out in it, in the order sent.
func (e *env) run(t *testing.T, now time.Time) []string {
	t.Helper()
	e.now = now
	before := len(e.mailer.all())
	if _, err := e.service.RunOnce(context.Background()); err != nil {
		t.Fatalf("run at %s: %v", now, err)
	}
	var keys []string
	for _, sent := range e.mailer.all()[before:] {
		keys = append(keys, e.keyOf(t, sent))
	}
	return keys
}

// keyOf finds the key of a sent email from its utm_content, or its subject when it has no link.
func (e *env) keyOf(t *testing.T, sent sentMail) string {
	t.Helper()
	message := parse(t, sent.Raw)
	if at := strings.Index(message.Body, "utm_content="); at >= 0 {
		rest := message.Body[at+len("utm_content="):]
		end := strings.IndexFunc(rest, func(r rune) bool {
			return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_')
		})
		if end < 0 {
			end = len(rest)
		}
		return rest[:end]
	}
	switch message.Subject {
	case "One question before I stop emailing":
		return "E9"
	case "Two weeks in":
		return "paid_d14"
	case "Did something get in the way?":
		return "E4"
	}
	return "?" + message.Subject
}

// last is the newest email sent.
func (e *env) last(t *testing.T) parsed {
	t.Helper()
	all := e.mailer.all()
	if len(all) == 0 {
		t.Fatal("no email was sent")
	}
	return parse(t, all[len(all)-1].Raw)
}

type parsed struct {
	Subject, From, ReplyTo, Unsubscribe, ContentType, Body string
}

func parse(t *testing.T, raw string) parsed {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mimeDecoder).decode(message.Header.Get("Subject"))
	return parsed{Subject: subject, From: message.Header.Get("From"), ReplyTo: message.Header.Get("Reply-To"),
		Unsubscribe: message.Header.Get("List-Unsubscribe"), ContentType: message.Header.Get("Content-Type"), Body: string(body)}
}
