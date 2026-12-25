package emailoutbox_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/emailoutbox"
	"github.com/colliedesk/colliedesk/server/internal/requestmail"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Nothing in an email a customer receives names the product (#125): not the sender, not a header, not the
// text in any language. The domains here are example.test ones, so what is found is the product's brand and
// never the address of the server that sent it.

var productName = regexp.MustCompile(`(?i)colliedesk`)

// mailLocales are the languages a help center can write its emails in.
var mailLocales = []string{"en", "fr", "de", "es", "it", "pt", "pt-br", "nl", "ja", "zh-cn", "ko", "vi", "pl", "sv", "ru"}

// readableMail is every header of an email, encoded words decoded, then every MIME part's text, as the
// customer's mail program shows them.
func readableMail(t *testing.T, raw string) string {
	t.Helper()
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("read the email: %v\n%s", err, raw)
	}
	var out strings.Builder
	decoder := new(mime.WordDecoder)
	for name, values := range message.Header {
		for _, value := range values {
			decoded, err := decoder.DecodeHeader(value)
			if err != nil {
				t.Fatalf("decode %s: %v", name, err)
			}
			out.WriteString(name + ": " + decoded + "\n")
		}
	}
	readPart(t, &out, message.Header.Get("Content-Type"), message.Header.Get("Content-Transfer-Encoding"), message.Body)
	return out.String()
}

func readPart(t *testing.T, out *strings.Builder, contentType, encoding string, body io.Reader) {
	t.Helper()
	media, params, err := mime.ParseMediaType(contentType)
	if err == nil && strings.HasPrefix(media, "multipart/") {
		reader := multipart.NewReader(body, params["boundary"])
		for {
			part, err := reader.NextRawPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for name, values := range part.Header {
				out.WriteString(name + ": " + strings.Join(values, ", ") + "\n")
			}
			readPart(t, out, part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part)
		}
	}
	switch strings.ToLower(encoding) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	}
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	out.Write(data)
	out.WriteString("\n")
}

func wantNoProductName(t *testing.T, label, sender, raw string) string {
	t.Helper()
	text := readableMail(t, raw) + "Envelope-From: " + sender
	for _, line := range strings.Split(text, "\n") {
		if productName.MatchString(line) {
			t.Errorf("%s: the email names the product to the customer: %s", label, strings.TrimSpace(line))
		}
	}
	return text
}

func TestEveryEmailToACustomerIsFreeOfTheProductName(t *testing.T) {
	ctx := context.Background()
	for _, verified := range []string{"verified", "unverified"} {
		t.Run(verified+" domain", func(t *testing.T) {
			f := newFixture(t)
			f.store = f.store.WithSurveyLinks(true)
			if verified == "verified" {
				f.exec(t, `UPDATE email_domains SET verified_at=now() WHERE workspace_id=$1`, f.workspaceID)
			}
			storage := localStorage(t)
			server := startSMTPServer(t)
			clock := time.Now().UTC().Add(time.Second)
			worker := newWorker(f, server, &clock, func(options *emailoutbox.Options) {
				options.FromPolicy, options.MailFromDomain = email.FromPolicyVerified, "mail.example.test"
				options.AppOrigin, options.Storage = "https://desk.example.com", storage
			})
			// send runs the worker and returns the mails it sent since the last call.
			sent := 0
			send := func(want int) []receivedMail {
				t.Helper()
				clock = clock.Add(time.Second)
				process(t, worker)
				all := server.mail()
				if len(all)-sent != want {
					t.Fatalf("mails = %d, want %d", len(all)-sent, want)
				}
				mails := all[sent:]
				sent = len(all)
				return mails
			}

			f.replyCopying(t, "colleague@customer.example")
			wantNoProductName(t, "a reply with a copy", send(1)[0].From, server.mail()[sent-1].Data)
			f.replyWithFiles(t, storage, attachedFile{"Báo giá.pdf", "application/pdf", bytes.Repeat([]byte("%PDF"), 20)})
			wantNoProductName(t, "a reply with a file", send(1)[0].From, server.mail()[sent-1].Data)
			if _, err := f.store.CreateMessage(ctx, f.workspaceID, f.conversationID, store.Actor{NoticeKind: channels.NoticeReceived}, "outgoing", "We have your message (AB-1)."); err != nil {
				t.Fatal(err)
			}
			wantNoProductName(t, "the received notice", send(1)[0].From, server.mail()[sent-1].Data)

			f.exec(t, `INSERT INTO help_centers(workspace_id) VALUES($1)`, f.workspaceID)
			for _, locale := range mailLocales {
				f.exec(t, `UPDATE help_centers SET locale=$2 WHERE workspace_id=$1 AND primary_help_center`, f.workspaceID, locale)
				if got := queryOne(t, f, `SELECT locale FROM help_centers WHERE primary_help_center AND workspace_id='`+f.workspaceID+`'`); got != locale {
					t.Fatalf("help center locale = %q, want %q", got, locale)
				}
				contact, err := f.store.CreateContact(ctx, f.workspaceID, "Pat "+locale, "pat-"+locale+"@customer.example")
				if err != nil {
					t.Fatal(err)
				}
				conversation, err := f.store.StartConversation(ctx, f.workspaceID, store.NewConversation{ContactID: contact.ID, Subject: "Your renewal"},
					store.Actor{AgentID: f.agentID}, "Your plan renews next week.", nil)
				if err != nil {
					t.Fatal(err)
				}
				mails := send(1)
				wantNoProductName(t, locale+" opening email", mails[0].From, mails[0].Data)

				// A reply AI sent by itself: the footer under it is the server's words.
				draft := queryOne(t, f, `INSERT INTO ai_drafts(workspace_id,conversation_id,status,outcome,ready_at,decided_at,automatic,auto_send_candidate,would_auto_send,auto_send_at,auto_check_wanted) VALUES('`+f.workspaceID+`','`+conversation.ID+`','ready','auto_sent',now(),now(),true,true,true,now(),false) RETURNING id::text`)
				message, err := f.store.CreateMessage(ctx, f.workspaceID, conversation.ID, store.Actor{AgentID: f.agentID}, "outgoing", "Yes, it renews on Monday.")
				if err != nil {
					t.Fatal(err)
				}
				f.exec(t, `UPDATE messages SET ai_draft_id=$2 WHERE id=$1`, message.ID, draft)
				mails = send(1)
				if text := wantNoProductName(t, locale+" reply AI sent", mails[0].From, mails[0].Data); !strings.Contains(text, "Auto-Submitted: auto-replied") || !strings.Contains(text, "/f/") {
					t.Fatalf("%s: not a reply AI sent with its feedback links:\n%s", locale, text)
				}

				// A customer is asked for a rating only about a conversation they started.
				question, err := email.Parse([]byte("From: Lee <lee-"+locale+"@customer.example>\r\nTo: support@outbound.example.com\r\nSubject: Order\r\n"+
					"Message-ID: <order-"+locale+"@customer.example>\r\n\r\nWhere is it?\r\n"), "")
				if err != nil {
					t.Fatal(err)
				}
				question.Platform = true
				asked, err := ingestEmail(t, ctx, f.store, f.workspaceID, question)
				if err != nil || asked.ConversationID == nil {
					t.Fatalf("ingest: %+v %v", asked, err)
				}
				if _, err := f.store.CreateMessage(ctx, f.workspaceID, *asked.ConversationID, store.Actor{AgentID: f.agentID}, "outgoing", "It left today."); err != nil {
					t.Fatal(err)
				}
				mails = send(1)
				wantNoProductName(t, locale+" answer", mails[0].From, mails[0].Data)
				resolved := "resolved"
				if _, err := f.store.UpdateConversation(ctx, f.workspaceID, *asked.ConversationID, store.ConversationUpdate{Status: &resolved, ActorID: f.agentID}); err != nil {
					t.Fatal(err)
				}
				if done, err := f.store.SendDueSatisfactionSurveys(ctx, clock.Add(2*time.Hour), 10); err != nil || done != 1 {
					t.Fatalf("%s rating requests = %d, %v", locale, done, err)
				}
				mails = send(1)
				if text := wantNoProductName(t, locale+" rating request", mails[0].From, mails[0].Data); !strings.Contains(text, "/r/") {
					t.Fatalf("%s: no rating links:\n%s", locale, text)
				}
			}

			// Mail without a usable Message-ID is stored under an id of the server's own, which never leaves it.
			for label, header := range map[string]string{"no Message-ID": "", "an over-long Message-ID": "Message-ID: <" + strings.Repeat("a", 500) + "@customer.example>\r\n"} {
				parsed, err := email.Parse([]byte("From: Sam <sam@customer.example>\r\nTo: support@outbound.example.com\r\nSubject: "+label+"\r\n"+header+"\r\nHelp.\r\n"), "")
				if err != nil {
					t.Fatal(err)
				}
				parsed.Platform = true
				result, err := ingestEmail(t, ctx, f.store, f.workspaceID, parsed)
				if err != nil || result.ConversationID == nil {
					t.Fatalf("ingest %s: %+v %v", label, result, err)
				}
				if _, err := f.store.CreateMessage(ctx, f.workspaceID, *result.ConversationID, store.Actor{AgentID: f.agentID}, "outgoing", "Answering."); err != nil {
					t.Fatal(err)
				}
				mails := send(1)
				wantNoProductName(t, "a reply to mail with "+label, mails[0].From, mails[0].Data)
			}
		})
	}

	// The emails of My requests (requestmail): sent from the server's address, named after the help center.
	for _, locale := range mailLocales {
		for _, kind := range []string{store.HelpCenterRequestEmailConfirm, store.HelpCenterRequestEmailSignIn} {
			for _, title := range []string{"Acme help", ""} {
				raw, err := requestmail.Compose(store.HelpCenterRequestEmail{
					HelpCenterRequestEmailDue: store.HelpCenterRequestEmailDue{Kind: kind}, To: "jane@customer.example", Token: strings.Repeat("a", 43),
					Page: store.HelpCenterRequestPage{Locale: locale, Address: "https://help.acme.example", Title: title},
				}, "noreply@mail.example.test", time.Now(), true)
				if err != nil {
					t.Fatal(err)
				}
				label := locale + " " + kind + " " + title
				wantNoProductName(t, label, "noreply@mail.example.test", string(raw))
				want := title
				if want == "" {
					want = "help.acme.example"
				}
				from, err := mail.ReadMessage(bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				if sender, err := mail.ParseAddress(from.Header.Get("From")); err != nil || sender.Name != want {
					t.Errorf("%s: From = %q, want the name %q", label, from.Header.Get("From"), want)
				}
			}
		}
	}
}

// Anyone can have the request pages email a stranger's address, so on a hosted server a title that names a
// well-known brand is not the sender's name; a title with a text-direction override never is.
func TestRequestEmailsNeverSendUnderAnotherBrandsName(t *testing.T) {
	sender := func(title string, hosted bool) string {
		t.Helper()
		raw, err := requestmail.Compose(store.HelpCenterRequestEmail{
			HelpCenterRequestEmailDue: store.HelpCenterRequestEmailDue{Kind: store.HelpCenterRequestEmailConfirm}, To: "jane@customer.example",
			Token: strings.Repeat("a", 43), Page: store.HelpCenterRequestPage{Locale: "en", Address: "https://help.acme.example", Title: title},
		}, "noreply@mail.example.test", time.Now(), hosted)
		if err != nil {
			t.Fatal(err)
		}
		message, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		from, err := mail.ParseAddress(message.Header.Get("From"))
		if err != nil {
			t.Fatal(err)
		}
		return from.Name
	}
	for _, title := range []string{"PayPal", "PayPal Support", "Colliedesk Security", "Acme \u202epleh"} {
		if name := sender(title, true); name != "help.acme.example" {
			t.Errorf("title %q: From name = %q, want the help center's host", title, name)
		}
	}
	// On a server of one's own the team named itself; an override still never goes out.
	for title, want := range map[string]string{"PayPal Support": "PayPal Support", "Acme \u202epleh": "help.acme.example"} {
		if name := sender(title, false); name != want {
			t.Errorf("own server, title %q: From name = %q, want %q", title, name, want)
		}
	}
}
