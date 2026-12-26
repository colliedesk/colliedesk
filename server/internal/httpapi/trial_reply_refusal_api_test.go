package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

type replyRefusalView struct {
	Code              string  `json:"code"`
	Reason            *string `json:"reason"`
	Why               string  `json:"why"`
	WhatToDo          string  `json:"what_to_do"`
	RetryAfterSeconds *int    `json:"retry_after_seconds"`
}

// foreseenRefusal reads what the conversation says of a reply before one is written. The field is always
// in the answer, null when the trial would take the reply.
func foreseenRefusal(t *testing.T, api http.Handler, token, conversation string) *replyRefusalView {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("read the conversation: status=%d body=%s", response.Code, response.Body.String())
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	raw, present := fields["trial_reply_refusal"]
	if !present {
		t.Fatalf("the conversation says nothing of trial_reply_refusal: %s", response.Body.String())
	}
	var refusal *replyRefusalView
	if err := json.Unmarshal(raw, &refusal); err != nil {
		t.Fatal(err)
	}
	return refusal
}

// The conversation says before a reply is written what the send route answers to it, in every state a
// trial's conversation can be in: each case reads the field, then sends the reply.
func TestAConversationSaysBeforeTheReplyWhatTheTrialWillAnswer(t *testing.T) {
	type state struct {
		api                 http.Handler
		token, conversation string
	}
	alpha := func(f limitsFixture, conversation string) state { return state{f.api, f.adminA, conversation} }
	liveChat := func(t *testing.T) (liveDesk, string) {
		t.Helper()
		fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
		f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) {
			config.AI = fakeAIConfig(fake)
			config.AI.Server = chatServerProvider()
		})
		d := liveDesk{chatDesk: newChatDeskOn(t, f.api, f.billing.service, f.pool, fake, "Refusal Echo")}
		d.goLive(t)
		d.around(t)
		cookie, _ := d.askForAPerson(t, map[string]any{"email": "anyone@victim.example"})
		d.live(t, "", cookie)
		return d, d.conversation(t)
	}
	const restricted, limited = "trial_outbound_restricted", "trial_outbound_limit"
	cases := []struct {
		name         string
		code, reason string // empty code: the reply is taken
		why          string
		setup        func(t *testing.T) state
	}{
		{"mail received at the forwarding address", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			return alpha(f, f.conversationA(t))
		}},
		{"a conversation the team started", restricted, "", "customers who wrote to you first", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			return alpha(f, f.agentStarted(t))
		}},
		{"web form", restricted, "address_not_confirmed", "typed their email address", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			if response := request(t, f.api, http.MethodPut, "/api/v1/channels/web-form", map[string]any{"enabled": true, "allowed_origins": []string{}}, f.adminA, nil); response.Code != http.StatusOK {
				t.Fatalf("enable status=%d body=%s", response.Code, response.Body.String())
			}
			wantAccepted(t, submitForm(f.api, workspaceSlug(t, f.api, f.adminA), `{"email":"anyone@victim.example","message":"hello"}`, "", "192.0.2.9:1"))
			return alpha(f, queryString(t, f.pool, `SELECT id::text FROM conversations WHERE workspace_id=$1`, f.workspaceA))
		}},
		{"request form confirmed from its email", "", "", "", func(t *testing.T) state {
			f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
			return alpha(f, f.confirmedRequest(t))
		}},
		{"imported history", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			conversation := f.agentStarted(t)
			if _, err := f.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,origin)
				VALUES($1,$2,'incoming','old ticket','{"system":"freshdesk","external_id":"9"}')`, f.workspaceA, conversation); err != nil {
				t.Fatal(err)
			}
			return alpha(f, conversation)
		}},
		{"mail posted to the inbound URL", restricted, "mail_not_via_hosted_address", "inbound URL", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			return alpha(f, *f.receiveViaWorkspaceSecret(t, "posted@customer.example").ConversationID)
		}},
		{"mail read from the connected Gmail inbox", restricted, "mail_not_via_hosted_address", "Gmail inbox", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			read := f.receiveViaWorkspaceSecret(t, "inbox@customer.example")
			if _, err := f.pool.Exec(context.Background(), `UPDATE messages SET email_meta=jsonb_set(email_meta,'{via}','"gmail"') WHERE workspace_id=$1 AND conversation_id=$2`,
				f.workspaceA, *read.ConversationID); err != nil {
				t.Fatal(err)
			}
			return alpha(f, *read.ConversationID)
		}},
		{"mail that failed sender verification", restricted, "sender_authentication_failed", "failed sender verification", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			failed := inboundOK(t, f.api, platformSecret, mail([]string{
				"X-Original-To: support@limits-alpha." + hostedDomain,
				"From: failed@customer.example", "To: support@limits-alpha.example.com", "Subject: Failed check",
				"Message-ID: <refusal-failed-check@customer.example>",
				"Authentication-Results: mx.example.net; spf=fail smtp.mailfrom=customer.example; dkim=none; dmarc=fail header.from=customer.example",
			}, "Please help."))
			return alpha(f, *failed.ConversationID)
		}},
		{"the customer wrote from another address than the contact's", restricted, "contact_address_differs", "wrote from another address", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			return alpha(f, f.fromAMergedAddress(t))
		}},
		{"a confirmed request whose contact now has another address", restricted, "contact_address_differs", "wrote from another address", func(t *testing.T) state {
			f := newLimitsFixtureConfigured(t, true, nil, mailingConfig)
			conversation := f.confirmedRequest(t)
			if _, err := f.pool.Exec(context.Background(), `UPDATE contacts SET email='kept@customer.example' WHERE id=(SELECT contact_id FROM conversations WHERE id=$1)`, conversation); err != nil {
				t.Fatal(err)
			}
			return alpha(f, conversation)
		}},
		{"an agent's own test message, the address proven by a pairing link", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			_, sent := sendTestMessage(t, f.api, f.adminA, "/api/v1/channels/email/test-message")
			return alpha(f, sent.ConversationID)
		}},
		{"an agent who joined through an invite link proves nothing", restricted, "mail_not_via_hosted_address", "cannot confirm who sent it", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			_, sent := sendTestMessage(t, f.api, joinAs(t, f, "someone@elsewhere.example", "agent"), "/api/v1/channels/email/test-message")
			return alpha(f, sent.ConversationID)
		}},
		{"help chat whose visitor is in the live chat", "", "", "", func(t *testing.T) state {
			d, conversation := liveChat(t)
			return state{d.api, d.admin, conversation}
		}},
		{"help chat whose visitor left", restricted, "address_not_confirmed", "typed their email address", func(t *testing.T) state {
			d, conversation := liveChat(t)
			if _, err := d.pool.Exec(context.Background(), `UPDATE live_chat_visitors SET seen_at='2020-01-01T00:00:00Z' WHERE workspace_id=$1`, d.ws); err != nil {
				t.Fatal(err)
			}
			return state{d.api, d.admin, conversation}
		}},
		{"paid plan", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			conversation := f.agentStarted(t)
			f.upgrade(t, f.workspaceA, "sub_refusal")
			return alpha(f, conversation)
		}},
		{"trial with a verified sending domain", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			conversation := f.agentStarted(t)
			f.verifyDomain(t, f.workspaceA)
			return alpha(f, conversation)
		}},
		{"self-hosted", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, false)
			return alpha(f, f.agentStarted(t))
		}},
		{"200 people reached in 24 hours, the domain verified", limited, "", "up to 200 people in 24 hours", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			conversation := f.conversationA(t)
			f.verifyDomain(t, f.workspaceA)
			f.seedOutbox(t, f.workspaceA, 200, "sent", f.clock.Now().Add(-time.Hour))
			return alpha(f, conversation)
		}},
		{"an email channel that is off keeps the reply unsent", "", "", "", func(t *testing.T) state {
			f := newLimitsFixture(t, true)
			conversation := f.agentStarted(t)
			off := request(t, f.api, http.MethodPatch, "/api/v1/channels/"+f.emailChannelID(t, f.workspaceA), map[string]any{"enabled": false}, f.adminA, nil)
			if off.Code != http.StatusOK {
				t.Fatalf("turn the channel off: status=%d body=%s", off.Code, off.Body.String())
			}
			return alpha(f, conversation)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.setup(t)
			// Read twice: looking changes nothing.
			foreseenRefusal(t, s.api, s.token, s.conversation)
			foreseen := foreseenRefusal(t, s.api, s.token, s.conversation)
			sent := request(t, s.api, http.MethodPost, "/api/v1/conversations/"+s.conversation+"/messages", map[string]any{"kind": "outgoing", "body": "Thanks for writing"}, s.token, nil)
			if c.code == "" {
				if foreseen != nil {
					t.Errorf("trial_reply_refusal = %+v, want null", *foreseen)
				}
				if sent.Code != http.StatusCreated {
					t.Fatalf("the send route: status=%d body=%s, want 201", sent.Code, sent.Body.String())
				}
				return
			}
			var refused struct {
				Error struct {
					Code              string  `json:"code"`
					Message           string  `json:"message"`
					Reason            *string `json:"reason"`
					RetryAfterSeconds *int    `json:"retry_after_seconds"`
				} `json:"error"`
			}
			if err := json.Unmarshal(sent.Body.Bytes(), &refused); err != nil {
				t.Fatal(err)
			}
			if sent.Code < 400 || refused.Error.Code != c.code {
				t.Fatalf("the send route: status=%d body=%s, want %s", sent.Code, sent.Body.String(), c.code)
			}
			if foreseen == nil {
				t.Fatalf("trial_reply_refusal is null, but the send route refuses: %s", sent.Body.String())
			}
			if foreseen.Code != c.code || text(foreseen.Reason) != c.reason || text(refused.Error.Reason) != c.reason {
				t.Errorf("foreseen code=%q reason=%q, sent reason=%q, want %q %q", foreseen.Code, text(foreseen.Reason), text(refused.Error.Reason), c.code, c.reason)
			}
			if !strings.Contains(foreseen.Why, c.why) || foreseen.WhatToDo == "" {
				t.Errorf("why=%q what_to_do=%q, want %q and a way out", foreseen.Why, foreseen.WhatToDo, c.why)
			}
			if said := strings.ReplaceAll(refused.Error.Message, "kept@customer.example", "the contact's email address"); said != foreseen.Why+" "+foreseen.WhatToDo {
				t.Errorf("the conversation says\n%q\nthe send route says\n%q", foreseen.Why+" "+foreseen.WhatToDo, said)
			}
			if (foreseen.RetryAfterSeconds == nil) != (refused.Error.RetryAfterSeconds == nil) ||
				(foreseen.RetryAfterSeconds != nil && *foreseen.RetryAfterSeconds != *refused.Error.RetryAfterSeconds) {
				t.Errorf("retry_after_seconds: foreseen %v, sent %v", foreseen.RetryAfterSeconds, refused.Error.RetryAfterSeconds)
			}
		})
	}
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// fromAMergedAddress is a conversation whose customer wrote from an address merged into another contact,
// kept@customer.example, which never wrote.
func (f limitsFixture) fromAMergedAddress(t *testing.T) string {
	t.Helper()
	first := f.receive(t, false, 1, "First question")
	merged := queryString(t, f.pool, `SELECT contact_id::text FROM conversations WHERE id=$1`, *first.ConversationID)
	kept := create(t, f.api, f.adminA, "/api/v1/contacts", map[string]any{"name": "Kept", "email": "kept@customer.example"})
	if response := request(t, f.api, http.MethodPost, "/api/v1/contacts/"+kept+"/merges", map[string]any{"contact_id": merged}, f.adminA, nil); response.Code != http.StatusCreated {
		t.Fatalf("merge status=%d body=%s", response.Code, response.Body.String())
	}
	return *first.ConversationID
}

// confirmedRequest is the conversation of a help center request its visitor confirmed from the email.
func (f limitsFixture) confirmedRequest(t *testing.T) string {
	t.Helper()
	site, base := helpCenterSite(f.api), "/help/"+workspaceSlug(t, f.api, f.adminA)
	turnRequestsOn(t, f.api, f.adminA)
	wantSeeOther(t, postRequest(site, base+"/requests/new", map[string]string{"email": "jane@example.com", "subject": "Refund", "description": "When is it?"}, nil, testOrigin, "192.0.2.80"),
		base+"/requests/sent")
	mails := sendRequestEmails(t, f.pool, &recordingRelay{})
	if len(mails) != 1 {
		t.Fatalf("emails = %q, want one", mails)
	}
	if confirmed := postPage(site, linkPath(t, mails[0]), url.Values{}, testOrigin, "192.0.2.81"); confirmed.Code != http.StatusSeeOther {
		t.Fatalf("confirm: %d %s", confirmed.Code, confirmed.Body.String())
	}
	return queryString(t, f.pool, `SELECT id::text FROM conversations WHERE workspace_id=$1 AND channel='help_center_request'`, f.workspaceA)
}

// The address a reply would go to is a contact's data (contacts:read), so the conversation names none; and
// nobody reads the refusal of another workspace's conversation, nor does one workspace's cap show in another.
func TestTheForeseenRefusalStaysInItsWorkspaceAndNamesNoAddress(t *testing.T) {
	f := newLimitsFixture(t, true)
	conversation := f.fromAMergedAddress(t)
	mine := request(t, f.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, f.adminA, nil)
	if !strings.Contains(mine.Body.String(), "contact_address_differs") || strings.Contains(mine.Body.String(), "kept@customer.example") {
		t.Fatalf("the conversation must say why without the address: %s", mine.Body.String())
	}
	crossed := request(t, f.api, http.MethodGet, "/api/v1/conversations/"+conversation, nil, f.adminB, nil)
	if crossed.Code != http.StatusNotFound || strings.Contains(crossed.Body.String(), "trial_reply_refusal") {
		t.Fatalf("workspace B reads A's conversation: status=%d body=%s", crossed.Code, crossed.Body.String())
	}
	f.seedOutbox(t, f.workspaceA, 200, "sent", f.clock.Now().Add(-time.Hour))
	bravo := *f.receive(t, true, 1, "Bravo question").ConversationID
	if refusal := foreseenRefusal(t, f.api, f.adminB, bravo); refusal != nil {
		t.Fatalf("A's cap shows in B: %+v", *refusal)
	}
	// B's proven agents and mail say nothing of A's conversation with the same address.
	if refusal := foreseenRefusal(t, f.api, f.adminA, conversation); refusal == nil || text(refusal.Reason) != "contact_address_differs" {
		t.Fatalf("A's own refusal = %+v", refusal)
	}
}

// A conversation Freshdesk still answers is refused for that, not for the trial, so only synced_from speaks.
func TestASyncedConversationIsNotRefusedByTheTrialFirst(t *testing.T) {
	f := newLimitsFixture(t, true)
	conversation := f.agentStarted(t)
	for _, statement := range []string{
		`UPDATE conversations SET origin='{"system":"freshdesk","external_id":"901"}' WHERE id=$1`,
		`INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) SELECT workspace_id,'freshdesk:account:4242','ticket','901',id,'done' FROM conversations WHERE id=$1`,
		`INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,options,status,report,started_at,full_pass_finished_at)
			SELECT workspace_id,'import','freshdesk','synced.freshdesk.com','freshdesk:account:4242','syncing','sync','{"keep_in_sync":true}','OK','{}',now(),now() FROM conversations WHERE id=$1`,
	} {
		if _, err := f.pool.Exec(context.Background(), statement, conversation); err != nil {
			t.Fatal(err)
		}
	}
	if refusal := foreseenRefusal(t, f.api, f.adminA, conversation); refusal != nil {
		t.Fatalf("trial_reply_refusal = %+v, want null", *refusal)
	}
	if got := f.reply(t, f.adminA, conversation); got.Code != http.StatusConflict || !strings.Contains(got.Body, "synced_from_freshdesk") {
		t.Fatalf("reply: %+v", got)
	}
}

// A workspace that pays, or hosts itself, reads a conversation with exactly the queries it took before.
func TestOnlyATrialPaysForTheForeseenRefusal(t *testing.T) {
	onCounter, offCounter := &queryCounter{}, &queryCounter{}
	on, off := newLimitsFixtureTraced(t, true, onCounter), newLimitsFixtureTraced(t, false, offCounter)
	hosted, own := "/api/v1/conversations/"+on.conversationA(t), "/api/v1/conversations/"+off.conversationA(t)
	base, begins := offCounter.measure(t, off, own, off.adminA)
	trial, trialBegins := onCounter.measure(t, on, hosted, on.adminA)
	on.upgrade(t, on.workspaceA, "sub_refusal_cost")
	paid, paidBegins := onCounter.measure(t, on, hosted, on.adminA)
	t.Logf("statements: self-hosted %d, trial %d, paid %d", base, trial, paid)
	// One statement more is the plan itself, read with the session on every request.
	if paid > base+1 || paidBegins != begins {
		t.Errorf("paid: %d statements in %d transactions, self-hosted %d in %d", paid, paidBegins, base, begins)
	}
	if trial > base+1+maxRefusalStatements || trialBegins != begins {
		t.Errorf("trial: %d statements in %d transactions, want at most %d more than %d in %d", trial, trialBegins, 1+maxRefusalStatements, base, begins)
	}
}

// maxRefusalStatements bounds the round trips the check adds on a trial. Never raise it to pass.
const maxRefusalStatements = 11

// The read a ticket opens with stays within the 100 ms p95 of the inbox reads on a trial too, with a long
// thread none of whose messages count and a busy outbox (docs/internals/performance.md).
func TestAConversationOnATrialOpensWithinTheInboxBudget(t *testing.T) {
	f := newLimitsFixture(t, true)
	conversation := *f.receiveViaWorkspaceSecret(t, "posted@customer.example").ConversationID
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta)
		SELECT workspace_id,conversation_id,'incoming','Line '||g,email_meta FROM messages, generate_series(1,2000) g WHERE conversation_id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	f.seedOutbox(t, f.workspaceA, 20000, "sent", f.clock.Now().Add(-48*time.Hour))
	f.seedOutbox(t, f.workspaceA, 150, "sent", f.clock.Now().Add(-time.Hour))
	var samples []time.Duration
	for range 40 {
		started := time.Now()
		refusal := foreseenRefusal(t, f.api, f.adminA, conversation)
		samples = append(samples, time.Since(started))
		if refusal == nil {
			t.Fatal("want a refusal")
		}
	}
	slices.Sort(samples)
	if p95 := samples[len(samples)*95/100]; p95 > 100*time.Millisecond {
		t.Fatalf("p95 %v, budget 100ms", p95)
	}
	t.Logf("p95 %v", samples[len(samples)*95/100])
}
