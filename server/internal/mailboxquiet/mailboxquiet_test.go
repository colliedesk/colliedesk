package mailboxquiet_test

import (
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channelemail"
	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/mailboxquiet"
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

type sentMail struct{ To, Raw string }

// recordingMailer is the SMTP relay, an external boundary.
type recordingMailer struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *recordingMailer) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, address := range to {
		m.sent = append(m.sent, sentMail{To: address, Raw: string(message)})
	}
	return nil
}

type env struct {
	db     *database.DB
	store  *store.Store
	mailer *recordingMailer
	now    time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := databasetest.Pool(t)
	// The hosted cloud: mail is forwarded to <local>@<slug>.mail.colliedesk.example, and replies can leave.
	email := channelemail.Config{HostedMailDomain: "mail.colliedesk.example", PlatformForwarding: true, Outbound: store.OutboundPolicy{Enabled: true}}
	return &env{db: database.New(pool), store: store.New(pool).WithChannels(registry.New(registry.Config{Email: email})), mailer: &recordingMailer{}}
}

func (e *env) worker(mailer mailboxquiet.Mailer) mailboxquiet.Worker {
	return mailboxquiet.Worker{Store: e.store, Mailer: mailer, From: "noreply@mail.colliedesk.example", Origin: "https://app.colliedesk.example", HelpCenterDomain: "colliedesk.example",
		HostedMailDomain: "mail.colliedesk.example", Now: func() time.Time { return e.now }}
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := e.db.Privileged(context.Background(), database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

type mailbox struct{ WorkspaceID, ChannelID string }

// mailbox makes a workspace in Ho Chi Minh City with its admin, a teammate without the right to change
// channels and an admin who left, and its support address.
func (e *env) mailbox(t *testing.T, name, admin, address string) mailbox {
	t.Helper()
	ctx := context.Background()
	created, _, err := auth.NewWithDB(e.db, "https://app.colliedesk.example").CreateWorkspace(ctx, name, admin)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE workspaces SET timezone='Asia/Ho_Chi_Minh' WHERE id=$1`, created.ID)
	e.exec(t, `INSERT INTO agents(workspace_id,email,role) VALUES($1,$2,'agent')`, created.ID, "agent@"+created.Slug+".example")
	e.exec(t, `INSERT INTO agents(workspace_id,email,role,deactivated_at) VALUES($1,$2,'admin',$3)`, created.ID, "left@"+created.Slug+".example", at("2026-10-01T00:00:00Z"))
	channel, err := e.store.UpsertEmailChannel(ctx, created.ID, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	return mailbox{WorkspaceID: created.ID, ChannelID: channel.ChannelID}
}

// arrives records an email received on the mailbox at the given time, as the inbound path does.
func (e *env) arrives(t *testing.T, m mailbox, when time.Time) {
	t.Helper()
	e.exec(t, `INSERT INTO channel_inbound_events(workspace_id,channel_id,state,raw,received_at) VALUES($1,$2,'processed','{}',$3)`, m.WorkspaceID, m.ChannelID, when)
}

// customerWrites is arrives for an email that became a message, as a customer's does.
func (e *env) customerWrites(t *testing.T, m mailbox, when time.Time) {
	t.Helper()
	e.exec(t, `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Customer','customer@example.org') RETURNING id),
		v AS (INSERT INTO conversations(workspace_id,contact_id,channel_id,subject) SELECT $1,k.id,$2,'Where is my order' FROM k RETURNING id),
		m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,v.id,'incoming','Hello',$3 FROM v RETURNING id)
		INSERT INTO channel_inbound_events(workspace_id,channel_id,state,raw,received_at,message_id) SELECT $1,$2,'processed','{}',$3,m.id FROM m`, m.WorkspaceID, m.ChannelID, when)
}

// run is one pass of the worker at now; it returns how many emails went out.
func (e *env) run(t *testing.T, worker mailboxquiet.Worker, now time.Time) int {
	t.Helper()
	e.now = now
	sent, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("pass at %s: %v", now.Format(time.RFC3339), err)
	}
	return sent
}

// status is what the channel API shows of the mailbox.
func (e *env) status(t *testing.T, m mailbox) channels.Status {
	t.Helper()
	list, err := e.store.ListChannels(context.Background(), m.WorkspaceID, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, public := range list {
		if public.Channel.ID == m.ChannelID {
			return public.Status
		}
	}
	t.Fatalf("channel %s not listed", m.ChannelID)
	return channels.Status{}
}

func body(t *testing.T, raw string) (string, string) {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	return message.Header.Get("Subject"), string(text)
}

// The last email before the silence: Thursday 5 November 2026, 09:12 in Ho Chi Minh City.
var lastEmail = at("2026-11-05T02:12:00Z")

// everyDayFor7 is mail on each of the 7 days up to lastEmail.
func everyDayFor7(t *testing.T, e *env, m mailbox) {
	for day := 6; day >= 0; day-- {
		e.arrives(t, m, lastEmail.Add(-time.Duration(day)*24*time.Hour))
	}
}

const wantWarning = "No email has arrived at support@northwind.example since Thu 5 Nov 09:12 +07. " +
	"Check that forwarding to support@northwind-help.mail.colliedesk.example is still on. This clears by itself when the next email arrives."

func TestABusyMailboxQuietFor25HoursWarnsOnceAndTheNextEmailClearsIt(t *testing.T) {
	e := newEnv(t)
	quiet := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, quiet)
	// Another workspace, busy and still receiving: its admin hears nothing.
	other := e.mailbox(t, "Birch Desk", "carl@birch.example", "help@birch.example")
	for hour := 0; hour <= 8*24; hour += 6 {
		e.arrives(t, other, lastEmail.Add(-7*24*time.Hour+time.Duration(hour)*time.Hour))
	}
	worker := e.worker(e.mailer)

	if sent := e.run(t, worker, lastEmail.Add(23*time.Hour)); sent != 0 {
		t.Fatalf("23 hours of silence: %d emails, want 0", sent)
	}
	if got := e.status(t, quiet); got.State != channels.StateWorking {
		t.Fatalf("23 hours of silence: status %+v, want working", got)
	}

	if sent := e.run(t, worker, lastEmail.Add(25*time.Hour)); sent != 1 {
		t.Fatalf("25 hours of silence: %d emails, want 1", sent)
	}
	if e.mailer.sent[0].To != "ann@northwind.example" {
		t.Fatalf("recipient = %s, want only the active admin of the quiet workspace", e.mailer.sent[0].To)
	}
	got := e.status(t, quiet)
	if got.State != channels.StateNeedsAttention || got.ReasonCode != "no_recent_mail" || got.Message != wantWarning {
		t.Fatalf("status = %+v, want needs_attention no_recent_mail %q", got, wantWarning)
	}
	if other := e.status(t, other); other.State != channels.StateWorking {
		t.Fatalf("the busy workspace's channel = %+v, want working", other)
	}
	subject, text := body(t, e.mailer.sent[0].Raw)
	if subject != "No email has reached support@northwind.example since Thu 5 Nov 09:12 +07" {
		t.Errorf("subject = %q", subject)
	}
	for _, want := range []string{wantWarning, "https://northwind-help.colliedesk.example/settings/channels/" + quiet.ChannelID} {
		if !strings.Contains(strings.ReplaceAll(text, "\r\n", "\n"), want) {
			t.Errorf("email lacks %q:\n%s", want, text)
		}
	}

	// The same quiet spell: no second email, the warning stays.
	if sent := e.run(t, worker, lastEmail.Add(30*time.Hour)); sent != 0 {
		t.Fatalf("a later pass of the same silence: %d emails, want 0", sent)
	}
	if got := e.status(t, quiet); got.ReasonCode != "no_recent_mail" {
		t.Fatalf("a later pass: status %+v, want the warning to stay", got)
	}

	// The next email clears it by itself.
	e.arrives(t, quiet, lastEmail.Add(31*time.Hour))
	if got := e.status(t, quiet); got.State != channels.StateWorking {
		t.Fatalf("after the next email: status %+v, want working", got)
	}
	if sent := e.run(t, worker, lastEmail.Add(32*time.Hour)); sent != 0 {
		t.Fatalf("after the next email: %d emails, want 0", sent)
	}
}

func TestAMailboxWithMailOnThreeOfSevenDaysNeverWarns(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	for _, day := range []int{6, 3, 0} {
		e.arrives(t, m, lastEmail.Add(-time.Duration(day)*24*time.Hour))
	}
	worker := e.worker(e.mailer)
	for _, after := range []time.Duration{25 * time.Hour, 49 * time.Hour, 10 * 24 * time.Hour} {
		if sent := e.run(t, worker, lastEmail.Add(after)); sent != 0 {
			t.Fatalf("%s after the last email: %d emails, want 0", after, sent)
		}
		if got := e.status(t, m); got.State != channels.StateWorking {
			t.Fatalf("%s after the last email: status %+v, want working", after, got)
		}
	}
}

func TestAServerThatCannotSendMailStillShowsTheWarning(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	if sent := e.run(t, e.worker(nil), lastEmail.Add(25*time.Hour)); sent != 0 {
		t.Fatalf("without a mailer: %d emails, want 0", sent)
	}
	if got := e.status(t, m); got.ReasonCode != "no_recent_mail" {
		t.Fatalf("without a mailer: status %+v, want the warning", got)
	}
	// Once the server can send mail, the admins of a spell still quiet hear of it, once.
	if sent := e.run(t, e.worker(e.mailer), lastEmail.Add(26*time.Hour)); sent != 1 {
		t.Fatalf("with a mailer later in the spell: %d emails, want 1", sent)
	}
}

// failingMailer is a relay that refuses: for now (temporary) or for good.
type failingMailer struct {
	recordingMailer
	err error
}

func (m *failingMailer) Send(ctx context.Context, workspaceID, from string, to []string, message []byte) error {
	m.mu.Lock()
	err := m.err
	m.mu.Unlock()
	if err != nil {
		return err
	}
	return m.recordingMailer.Send(ctx, workspaceID, from, to, message)
}

func (m *failingMailer) fail(err error) {
	m.mu.Lock()
	m.err = err
	m.mu.Unlock()
}

func TestAFailedSendIsRetriedAndARejectedOneIsNot(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	relay := &failingMailer{}
	relay.fail(errors.New("connection refused"))
	worker := e.worker(relay)
	if sent := e.run(t, worker, lastEmail.Add(25*time.Hour)); sent != 0 {
		t.Fatalf("relay down: %d emails, want 0", sent)
	}
	if got := e.status(t, m); got.ReasonCode != "no_recent_mail" {
		t.Fatalf("relay down: status %+v, the warning on the channel must not wait for the email", got)
	}
	relay.fail(nil)
	if sent := e.run(t, worker, lastEmail.Add(26*time.Hour)); sent != 1 {
		t.Fatalf("relay back: %d emails, want the retry to send 1", sent)
	}
	if sent := e.run(t, worker, lastEmail.Add(27*time.Hour)); sent != 0 {
		t.Fatalf("after the retry: %d emails, want 0", sent)
	}

	// An address the relay refuses for good is not tried again in the same silence.
	n := e.mailbox(t, "Birch Desk", "carl@birch.example", "help@birch.example")
	for day := 6; day >= 0; day-- {
		e.arrives(t, n, lastEmail.Add(-time.Duration(day)*24*time.Hour))
	}
	refusing := &failingMailer{}
	refusing.fail(&textproto.Error{Code: 550, Msg: "no such user"})
	worker = e.worker(refusing)
	e.run(t, worker, lastEmail.Add(25*time.Hour))
	refusing.fail(nil)
	if sent := e.run(t, worker, lastEmail.Add(26*time.Hour)); sent != 0 {
		t.Fatalf("after a permanent refusal: %d emails, want 0", sent)
	}
}

func TestASecondQuietSpellAfterNewMailEmailsAgain(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	worker := e.worker(e.mailer)
	if sent := e.run(t, worker, lastEmail.Add(25*time.Hour)); sent != 1 {
		t.Fatalf("first silence: %d emails, want 1", sent)
	}
	// Mail comes back each day for a week, then stops again.
	back := lastEmail.Add(30 * time.Hour)
	for day := 0; day < 7; day++ {
		e.arrives(t, m, back.Add(time.Duration(day)*24*time.Hour))
	}
	again := back.Add(6*24*time.Hour + 25*time.Hour)
	if sent := e.run(t, worker, again); sent != 1 {
		t.Fatalf("second silence: %d emails, want 1 more", sent)
	}
	if len(e.mailer.sent) != 2 {
		t.Fatalf("emails in all = %d, want 2", len(e.mailer.sent))
	}
}

func TestAnAbandonedMailboxStartsNoNewSpell(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	worker := e.worker(e.mailer)
	if sent := e.run(t, worker, lastEmail.Add(9*24*time.Hour)); sent != 0 {
		t.Fatalf("9 days of silence found first: %d emails, want 0", sent)
	}
	if got := e.status(t, m); got.State != channels.StateWorking {
		t.Fatalf("abandoned long ago: status %+v, want working", got)
	}
}

// The verdict does not depend on when the pass runs: it is the same 24 hours and 5 minutes, 30 hours or
// 7 days after the last email.
func TestTheQuietVerdictDoesNotDependOnWhenThePassRuns(t *testing.T) {
	for _, after := range []time.Duration{24*time.Hour + 5*time.Minute, 30 * time.Hour, 7 * 24 * time.Hour} {
		e := newEnv(t)
		m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
		everyDayFor7(t, e, m)
		if sent := e.run(t, e.worker(e.mailer), lastEmail.Add(after)); sent != 1 {
			t.Fatalf("%s after the last email: %d emails, want 1", after, sent)
		}
		if got := e.status(t, m); got.ReasonCode != "no_recent_mail" {
			t.Fatalf("%s after the last email: status %+v, want the warning", after, got)
		}
	}
}

// Two weeks of mail on weekdays only: 09:00 and about 16:30 Monday to Friday (Ho Chi Minh City), Friday
// 30 October to the Friday after, so the last email is Friday 6 November 16:40.
func weekdayMailbox(t *testing.T, e *env, m mailbox, skip func(day time.Time) bool) {
	t.Helper()
	monday := at("2026-10-26T02:00:00Z") // Monday 26 October 09:00 +07
	for week := 0; week < 2; week++ {
		for day := 0; day < 5; day++ {
			start := monday.Add(time.Duration(week*7+day) * 24 * time.Hour)
			if skip != nil && skip(start) {
				continue
			}
			e.arrives(t, m, start)
			// The last email of the day comes 20 minutes later in the second week.
			e.arrives(t, m, start.Add(7*time.Hour+time.Duration(20+20*week)*time.Minute))
		}
	}
}

func TestAWeekdayOnlyMailboxDoesNotWarnOnWeekends(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	weekdayMailbox(t, e, m, nil)
	worker := e.worker(e.mailer)
	friday := at("2026-11-06T09:40:00Z") // the last email, Friday 16:40 +07
	for _, now := range []time.Time{friday.Add(25 * time.Hour), friday.Add(49 * time.Hour), friday.Add(2*24*time.Hour + 17*time.Hour)} {
		if sent := e.run(t, worker, now); sent != 0 {
			t.Fatalf("weekend at %s: %d emails, want 0", now.Format(time.RFC3339), sent)
		}
		if got := e.status(t, m); got.State != channels.StateWorking {
			t.Fatalf("weekend at %s: status %+v, want working", now.Format(time.RFC3339), got)
		}
	}
}

func TestAWeekdayOnlyMailboxWarnsWhenATuesdayIsSilent(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	// Mail stops after Monday 2 November 16:40; the Monday and Tuesday before it had mail.
	weekdayMailbox(t, e, m, func(day time.Time) bool { return day.After(at("2026-11-02T10:00:00Z")) })
	if sent := e.run(t, e.worker(e.mailer), at("2026-11-03T09:00:00Z").Add(25*time.Hour)); sent != 1 {
		t.Fatalf("silent Tuesday: %d emails, want 1", sent)
	}
	if got := e.status(t, m); got.ReasonCode != "no_recent_mail" {
		t.Fatalf("silent Tuesday: status %+v, want the warning", got)
	}
}

// Two workspaces go quiet together: each one's admin hears of their own channel only, and each channel
// shows its own address.
func TestTwoQuietWorkspacesAreEmailedAboutTheirOwnChannelOnly(t *testing.T) {
	e := newEnv(t)
	a := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	b := e.mailbox(t, "Birch Desk", "carl@birch.example", "help@birch.example")
	everyDayFor7(t, e, a)
	everyDayFor7(t, e, b)
	if sent := e.run(t, e.worker(e.mailer), lastEmail.Add(25*time.Hour)); sent != 2 {
		t.Fatalf("two quiet workspaces: %d emails, want 2", sent)
	}
	for _, mail := range e.mailer.sent {
		_, text := body(t, mail.Raw)
		switch mail.To {
		case "ann@northwind.example":
			if !strings.Contains(text, "support@northwind.example") || strings.Contains(text, "birch") || strings.Contains(text, b.ChannelID) {
				t.Errorf("Northwind's admin was told about another workspace:\n%s", text)
			}
		case "carl@birch.example":
			if !strings.Contains(text, "help@birch.example") || strings.Contains(text, "northwind") || strings.Contains(text, a.ChannelID) {
				t.Errorf("Birch's admin was told about another workspace:\n%s", text)
			}
		default:
			t.Errorf("email to %s", mail.To)
		}
	}
	if got := e.status(t, a); !strings.Contains(got.Message, "support@northwind.example") {
		t.Errorf("Northwind's status = %+v", got)
	}
}

// A custom role that can change channels is told; one that cannot, is not.
func TestOnlyPeopleWhoCanChangeChannelsAreEmailed(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	if sent := e.run(t, e.worker(e.mailer), lastEmail.Add(25*time.Hour)); sent != 1 {
		t.Fatalf("%d emails, want 1 (the admin; the agent and the deactivated admin hear nothing)", sent)
	}
}

// A channel switched off shows off, not a quiet warning, and its admins hear nothing.
func TestADisabledMailboxIsNotQuiet(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	e.exec(t, `UPDATE channels SET enabled=false, disabled_at=now() WHERE id=$1`, m.ChannelID)
	if sent := e.run(t, e.worker(e.mailer), lastEmail.Add(25*time.Hour)); sent != 0 {
		t.Fatalf("a disabled channel: %d emails, want 0", sent)
	}
}

// The setup guide's email step and the daily snapshot read the same status: a quiet mailbox needs
// attention with its reason code, and the next email puts the step back.
func TestAQuietMailboxShowsInTheEmailSetupState(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	e.run(t, e.worker(e.mailer), lastEmail.Add(25*time.Hour))
	state, detail, err := e.store.EmailSetupState(context.Background(), m.WorkspaceID)
	if err != nil || state != channels.StateNeedsAttention || detail == nil || *detail != "no_recent_mail" {
		t.Fatalf("quiet: state %q detail %v err %v, want needs_attention / no_recent_mail", state, detail, err)
	}
	e.customerWrites(t, m, lastEmail.Add(26*time.Hour))
	if state, detail, err = e.store.EmailSetupState(context.Background(), m.WorkspaceID); err != nil || state != channels.StateWorking || detail != nil {
		t.Fatalf("after the next email: state %q detail %v err %v, want working", state, detail, err)
	}
}

// The edge of the rule: 4 busy days of 7 never warn, 5 do. The mail 7 days before the last email keeps
// the same stretch of the week before busy in both.
func TestFourBusyDaysOfSevenDoNotWarnAndFiveDo(t *testing.T) {
	for _, tc := range []struct {
		days int
		want int
	}{{4, 0}, {5, 1}} {
		e := newEnv(t)
		m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
		for day := 0; day < tc.days; day++ {
			e.arrives(t, m, lastEmail.Add(-time.Duration(day)*24*time.Hour))
		}
		e.arrives(t, m, lastEmail.Add(-7*24*time.Hour))
		if sent := e.run(t, e.worker(e.mailer), lastEmail.Add(25*time.Hour)); sent != tc.want {
			t.Fatalf("mail on %d of 7 days: %d emails, want %d", tc.days, sent, tc.want)
		}
	}
}

// A silence found by the listing is checked again before it is recorded: an email that arrived in
// between ends it, and nothing is written or claimed.
func TestAnEmailThatArrivesBetweenTheListingAndTheRecordEndsTheSilence(t *testing.T) {
	e := newEnv(t)
	m := e.mailbox(t, "Northwind Help", "ann@northwind.example", "support@northwind.example")
	everyDayFor7(t, e, m)
	ctx := context.Background()
	now := lastEmail.Add(25 * time.Hour)
	candidates, err := e.store.QuietCandidates(ctx, now)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("candidates = %v, err %v, want the one quiet mailbox", candidates, err)
	}
	e.arrives(t, m, lastEmail.Add(25*time.Hour+time.Minute))
	spell, err := e.store.OpenQuietSpell(ctx, candidates[0], now, true)
	if err != nil || spell != nil {
		t.Fatalf("OpenQuietSpell = %v, err %v, want nil", spell, err)
	}
	var spells, claims int
	if err := e.db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM channel_quiet_spells), (SELECT count(*) FROM channel_quiet_emails)`).Scan(&spells, &claims)
	}); err != nil || spells != 0 || claims != 0 {
		t.Fatalf("spells %d, claims %d, err %v, want none", spells, claims, err)
	}
}
