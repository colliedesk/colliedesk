package httpapi_test

import (
	"errors"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

type forwardingCheckView struct {
	Available bool       `json:"available"`
	SentAt    *time.Time `json:"sent_at"`
	ArrivedAt *time.Time `json:"arrived_at"`
}

type checkedSettings struct {
	MailThroughMailbox bool                 `json:"mail_through_mailbox"`
	ForwardingCheck    *forwardingCheckView `json:"forwarding_check"`
}

type forwardingFixture struct {
	api     http.Handler
	service *auth.Service
	pool    *pgxpool.Pool
	mailer  *recordingMailer
}

// newForwardingFixture is the hosted cloud: mailboxes forward to <local>@<slug>.<hosted domain>, and the
// server's own mail leaves from noreply@mail.colliedesk.test.
func newForwardingFixture(t *testing.T) forwardingFixture {
	t.Helper()
	mailer := &recordingMailer{}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		platformConfig(config)
		config.Email.HostedMailDomain = hostedDomain
		config.AlertMailer = mailer
	})
	return forwardingFixture{api: api, service: service, pool: pool, mailer: mailer}
}

// desk is a workspace of slug with its support address saved; it returns the admin and the channel's id.
func (f forwardingFixture) desk(t *testing.T, name, slug string) (admin, channelID string) {
	t.Helper()
	admin = createSession(t, f.api, f.service, name, "admin@"+slug+".example.com")
	connectEmail(t, f.api, admin, "support@"+slug+".example.com")
	items, _ := listChannels(t, f.api, admin)
	return admin, channelOf(t, items, "email").ID
}

func (f forwardingFixture) settings(t *testing.T, admin, channelID string) checkedSettings {
	t.Helper()
	response := request(t, f.api, http.MethodGet, "/api/v1/channels/"+channelID+"/email", nil, admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("GET email settings status=%d body=%s", response.Code, response.Body)
	}
	var view checkedSettings
	decode(t, response, &view)
	if view.ForwardingCheck == nil {
		t.Fatalf("email settings have no forwarding_check: %s", response.Body)
	}
	return view
}

func (f forwardingFixture) check(t *testing.T, admin, channelID string) *responseView {
	t.Helper()
	response := request(t, f.api, http.MethodPost, "/api/v1/channels/"+channelID+"/email/forwarding-check", nil, admin, nil)
	return &responseView{Code: response.Code, Body: response.Body.String()}
}

// checkSent sends a check and returns the message as the support mailbox received it.
func (f forwardingFixture) checkSent(t *testing.T, admin, channelID string) sentMail {
	t.Helper()
	before := len(f.mailer.all())
	if got := f.check(t, admin, channelID); got.Code != http.StatusCreated {
		t.Fatalf("forwarding check: status=%d body=%s, want 201", got.Code, got.Body)
	}
	sent := f.mailer.all()
	if len(sent) != before+1 {
		t.Fatalf("%d emails left, want one check", len(sent)-before)
	}
	return sent[before]
}

// forwarded is what the hosted address receives when the mailbox forwards message on by itself.
func forwarded(slug, message string) string {
	return "X-Original-To: support@" + slug + "." + hostedDomain + "\r\n" + message
}

func (f forwardingFixture) conversations(t *testing.T, admin string) int {
	t.Helper()
	response := request(t, f.api, http.MethodGet, "/api/v1/conversations", nil, admin, nil)
	var page struct {
		Items []struct{} `json:"items"`
	}
	decode(t, response, &page)
	return len(page.Items)
}

// The check goes to the team's own mailbox, and coming back through its forwarding proves the forwarding: the
// email step is done and replies use the support address, without a conversation nobody has to answer.
func TestAForwardingCheckThatComesBackProvesTheMailboxForwards(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Check Desk", "check-desk")
	if got := f.settings(t, admin, channel); got.MailThroughMailbox || !got.ForwardingCheck.Available || got.ForwardingCheck.SentAt != nil || got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("before a check = %+v %+v, want available and nothing sent", got, got.ForwardingCheck)
	}

	sent := f.checkSent(t, admin, channel)
	if len(sent.To) != 1 || sent.To[0] != "support@check-desk.example.com" || sent.From != "noreply@mail.colliedesk.test" {
		t.Fatalf("check went from %s to %v, want from noreply@mail.colliedesk.test to the support address alone", sent.From, sent.To)
	}
	waiting := f.settings(t, admin, channel)
	if waiting.MailThroughMailbox || waiting.ForwardingCheck.SentAt == nil || waiting.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("sent, not back = %+v %+v, want waiting", waiting, waiting.ForwardingCheck)
	}
	if state := readSetup(t, f.api, admin).state(t, "email"); state != "waiting" {
		t.Fatalf("email step while the check is out = %q, want waiting", state)
	}

	result := inboundOK(t, f.api, platformSecret, forwarded("check-desk", sent.Message))
	if result.Status != "dropped" || result.Reason == nil || *result.Reason != "forwarding_check" {
		t.Fatalf("the check came back = %+v, want dropped as forwarding_check", result)
	}
	if got := f.settings(t, admin, channel); !got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt == nil {
		t.Fatalf("after it came back = %+v %+v, want arrived and mail through the mailbox", got, got.ForwardingCheck)
	}
	if state := readSetup(t, f.api, admin).state(t, "email"); state != "working" {
		t.Fatalf("email step after the check came back = %q, want working", state)
	}
	if got := f.conversations(t, admin); got != 0 {
		t.Fatalf("%d conversations, want none: a check is not customer mail", got)
	}
}

// Outlook and some forwarders put FW: before the subject; the check is still recognised.
func TestAForwardingCheckIsRecognisedWithAChangedSubject(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Prefix Desk", "prefix-desk")
	message := strings.Replace(f.checkSent(t, admin, channel).Message, "Subject: ", "Subject: FW: ", 1)
	if result := inboundOK(t, f.api, platformSecret, forwarded("prefix-desk", message)); result.Reason == nil || *result.Reason != "forwarding_check" {
		t.Fatalf("check with FW: = %+v, want forwarding_check", result)
	}
	if got := f.settings(t, admin, channel); got.ForwardingCheck.ArrivedAt == nil {
		t.Fatalf("check = %+v, want arrived", got.ForwardingCheck)
	}
}

// Only the mailbox forwarding by itself proves anything: a person who sends the check on by hand, another
// workspace's check and a guessed code do not.
func TestOnlyTheChannelsOwnCheckForwardedByTheMailboxCounts(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Own Desk", "own-desk")
	other, otherChannel := f.desk(t, "Else Desk", "else-desk")
	own, foreign := f.checkSent(t, admin, channel), f.checkSent(t, other, otherChannel)

	inboundOK(t, f.api, platformSecret, forwarded("own-desk", foreign.Message))
	if got := f.settings(t, admin, channel); got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("after another workspace's check = %+v %+v, want still waiting", got, got.ForwardingCheck)
	}
	if got := f.settings(t, other, otherChannel); got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("the other workspace = %+v %+v, want still waiting", got, got.ForwardingCheck)
	}

	parsed, err := email.Parse([]byte(own.Message), "")
	if err != nil {
		t.Fatal(err)
	}
	inboundOK(t, f.api, platformSecret, mail([]string{"X-Original-To: support@own-desk." + hostedDomain, "From: support@own-desk.example.com",
		"Subject: Fwd: " + parsed.Subject, "Message-ID: <support-by-hand@own-desk.example.com>"}, parsed.Body))
	byHand := mail([]string{"X-Original-To: support@own-desk." + hostedDomain, "From: ann@own-desk.example.com", "Subject: Fwd: " + parsed.Subject,
		"Message-ID: <ann-by-hand@own-desk.example.com>"}, "Is this it?\n"+parsed.Body)
	if result := inboundOK(t, f.api, platformSecret, byHand); result.Status != "created" {
		t.Fatalf("sent on by hand = %+v, want a conversation as any mail", result)
	}
	if got := f.settings(t, admin, channel); got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("after a hand-forwarded check = %+v %+v, want still waiting", got, got.ForwardingCheck)
	}
}

// A second check waits for its own return, and the forwarding proven before stays proven meanwhile. The first
// message coming back late still counts: both carry the channel's code.
func TestASecondCheckWaitsAgainAndKeepsWhatTheFirstProved(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Twice Desk", "twice-desk")
	first := f.checkSent(t, admin, channel)
	inboundOK(t, f.api, platformSecret, forwarded("twice-desk", first.Message))
	if _, err := f.pool.Exec(t.Context(), `UPDATE channel_inbound_events SET received_at=received_at-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	second := f.checkSent(t, admin, channel)
	if got := f.settings(t, admin, channel); !got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("second check out = %+v %+v, want proven and waiting", got, got.ForwardingCheck)
	}
	inboundOK(t, f.api, platformSecret, forwarded("twice-desk", second.Message))
	if got := f.settings(t, admin, channel); got.ForwardingCheck.ArrivedAt == nil {
		t.Fatalf("second check back = %+v, want arrived", got.ForwardingCheck)
	}
}

// The proof belongs to the mailbox that forwards: a new support address starts over, and a check sent to the
// old one proves nothing about it.
func TestANewSupportAddressNeedsItsOwnCheck(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Moved Desk", "moved-desk")
	old := f.checkSent(t, admin, channel)
	connectEmail(t, f.api, admin, "help@moved-desk.example.com")
	if got := f.settings(t, admin, channel); got.ForwardingCheck.SentAt != nil {
		t.Fatalf("after a new address = %+v, want nothing sent", got.ForwardingCheck)
	}
	inboundOK(t, f.api, platformSecret, forwarded("moved-desk", old.Message))
	if got := f.settings(t, admin, channel); got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("the old address's check = %+v %+v, want no proof for the new one", got, got.ForwardingCheck)
	}
}

func TestAForwardingCheckIsRefusedWithTheReason(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Refused Desk", "refused-desk")
	other, _ := f.desk(t, "Stranger Desk", "stranger-desk")
	if got := f.check(t, other, channel); got.Code != http.StatusNotFound {
		t.Fatalf("another workspace's channel: status=%d body=%s, want 404", got.Code, got.Body)
	}

	connectEmail(t, f.api, admin, "support@refused-desk."+hostedDomain)
	if got := f.check(t, admin, channel); got.Code != http.StatusConflict || !strings.Contains(got.Body, `"nothing_to_forward"`) {
		t.Fatalf("a hosted support address: status=%d body=%s, want 409 nothing_to_forward", got.Code, got.Body)
	}
	if got := f.settings(t, admin, channel); got.ForwardingCheck.Available {
		t.Fatal("a hosted support address offers a check, want none: no mailbox forwards it")
	}
	if sent := f.mailer.all(); len(sent) != 0 {
		t.Fatalf("refused checks sent %d emails", len(sent))
	}
}

func TestAForwardingCheckThatCannotLeaveSaysSoAndIsNotShownAsSent(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Down Desk", "down-desk")
	f.mailer.setFail(true)
	if got := f.check(t, admin, channel); got.Code != http.StatusBadGateway || !strings.Contains(got.Body, `"mail_not_sent"`) {
		t.Fatalf("relay down: status=%d body=%s, want 502 mail_not_sent", got.Code, got.Body)
	}
	if got := f.settings(t, admin, channel); got.ForwardingCheck.SentAt != nil {
		t.Fatalf("after a failed send = %+v, want nothing sent", got.ForwardingCheck)
	}
}

func TestAForwardingCheckTheMailServerRefusesNamesTheAddress(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Typo Desk", "typo-desk")
	f.mailer.failWith(errors.Join(email.ErrRefused, &textproto.Error{Code: 550, Msg: "no such user"}))
	if got := f.check(t, admin, channel); got.Code != http.StatusConflict || !strings.Contains(got.Body, `"address_refused"`) || !strings.Contains(got.Body, "support@typo-desk.example.com") {
		t.Fatalf("refused recipient: status=%d body=%s, want 409 address_refused naming the address", got.Code, got.Body)
	}
}

func TestAServerThatCannotSendMailOffersNoForwardingCheck(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, platformConfig)
	f := forwardingFixture{api: api, service: service, pool: pool}
	admin, channel := f.desk(t, "Quiet Server", "quiet-server")
	if got := f.settings(t, admin, channel); got.ForwardingCheck.Available {
		t.Fatal("a server without outgoing mail offers a check")
	}
	if got := f.check(t, admin, channel); got.Code != http.StatusServiceUnavailable || !strings.Contains(got.Body, `"mail_unavailable"`) {
		t.Fatalf("no outgoing mail: status=%d body=%s, want 503 mail_unavailable", got.Code, got.Body)
	}
}

func TestForwardingChecksAreLimitedPerWorkspace(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Eager Desk", "eager-desk")
	for range 5 {
		f.checkSent(t, admin, channel)
	}
	response := request(t, f.api, http.MethodPost, "/api/v1/channels/"+channel+"/email/forwarding-check", nil, admin, nil)
	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") == "" {
		t.Fatalf("sixth check in an hour: status=%d body=%s, want 429 with Retry-After", response.Code, response.Body)
	}
	if sent := f.mailer.all(); len(sent) != 5 {
		t.Fatalf("%d emails, want 5", len(sent))
	}
}

func TestOneClickSendsOneForwardingCheck(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Click Desk", "click-desk")
	path := "/api/v1/channels/" + channel + "/email/forwarding-check"
	if first, again := postWithKey(t, f.api, admin, path, "check-1", nil), postWithKey(t, f.api, admin, path, "check-1", nil); first.Code != http.StatusCreated || again.Code != http.StatusOK {
		t.Fatalf("same key twice: %d then %d, want 201 then 200", first.Code, again.Code)
	}
	if sent := f.mailer.all(); len(sent) != 1 {
		t.Fatalf("%d emails, want one", len(sent))
	}
}

// On a self-hosted server the forwarder posts with the channel's own secret.
func TestAForwardingCheckComesBackThroughTheChannelsOwnForwarder(t *testing.T) {
	f := newForwardingFixture(t)
	admin := createSession(t, f.api, f.service, "Pipe Desk", "admin@pipe-desk.example.com")
	secret := connectEmail(t, f.api, admin, "support@pipe-desk.example.com")
	items, _ := listChannels(t, f.api, admin)
	channel := channelOf(t, items, "email").ID
	inboundOK(t, f.api, secret, f.checkSent(t, admin, channel).Message)
	if got := f.settings(t, admin, channel); !got.MailThroughMailbox || got.ForwardingCheck.ArrivedAt == nil {
		t.Fatalf("back through the channel's secret = %+v %+v, want arrived", got, got.ForwardingCheck)
	}
}

// A mailbox proven before may stop forwarding. While a new check is out, an automatic reply and a test message say
// nothing about it; customer mail through the mailbox answers it as the check itself would.
func TestOnlyMailThroughTheMailboxAnswersACheckThatIsOut(t *testing.T) {
	f := newForwardingFixture(t)
	admin, channel := f.desk(t, "Lost Desk", "lost-desk")
	inboundOK(t, f.api, platformSecret, hostedMail("support@lost-desk."+hostedDomain, "before-lost@customer.example"))
	f.checkSent(t, admin, channel)
	inboundOK(t, f.api, platformSecret, hostedMail("support@lost-desk."+hostedDomain, "auto-lost@customer.example", "Auto-Submitted: auto-replied"))
	if got, _ := sendTestMessage(t, f.api, admin, "/api/v1/channels/"+channel+"/email/test-message"); got.Code != http.StatusCreated {
		t.Fatalf("test message: status=%d body=%s", got.Code, got.Body)
	}
	if got := f.settings(t, admin, channel); got.ForwardingCheck.ArrivedAt != nil {
		t.Fatalf("after an automatic reply and a test message = %+v, want still waiting", got.ForwardingCheck)
	}
	inboundOK(t, f.api, platformSecret, hostedMail("support@lost-desk."+hostedDomain, "after-lost@customer.example"))
	if got := f.settings(t, admin, channel); got.ForwardingCheck.ArrivedAt == nil {
		t.Fatalf("after customer mail through the mailbox = %+v, want answered", got.ForwardingCheck)
	}
}
