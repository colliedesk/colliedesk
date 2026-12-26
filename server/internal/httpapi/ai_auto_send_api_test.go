package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// AI sends by itself (#281): drafts at auto send the replies their articles earned, after a hold anyone
// can stop; every rule is checked again when the hold ends.

const ada = "ada@customer-a.example"

// openGate gives the workspace's jam article the labels that open the workspace's gate and its own.
func (d draftDesk) openGate(t *testing.T) {
	t.Helper()
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 300, "2 days"), "sent_unchanged")
}

func (d draftDesk) providerID(t *testing.T, token string) string {
	t.Helper()
	var settings ai.Settings
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai", nil, token, nil), &settings)
	return settings.Providers[0].ID
}

// autoSendOn raises A's drafts to auto, confirmed.
func (d draftDesk) autoSendOn(t *testing.T) {
	t.Helper()
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminA), "enabled": true,
		"default_level": "auto", "confirm_auto_send": true}, d.adminA, http.StatusOK, nil)
}

// alignedEmail is the customer's mail that passed an aligned DMARC check.
func (d draftDesk) alignedEmail(t *testing.T, workspace, conversation, body string, aligned *bool) {
	t.Helper()
	meta := map[string]any{"from": ada, "authentication": "pass", "via": "platform"}
	if aligned != nil {
		meta["sender_aligned"] = *aligned
	}
	encoded, _ := json.Marshal(meta)
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta) VALUES($1,$2,'incoming',$3,$4)`,
		workspace, conversation, body, encoded); err != nil {
		t.Fatal(err)
	}
}

var good = shadowAnswer("Hi Ada, open tray two and pull the paper out gently.", []string{"kb1"}, "", true)

// heldDraft writes an automatic draft for an aligned customer email; with drafts at auto it is held.
func (d draftDesk) heldDraft(t *testing.T) (string, *ai.Draft) {
	t.Helper()
	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
	yes := true
	d.alignedEmail(t, d.workspaceA, conversation, "My printer jams on tray two.", &yes)
	return conversation, d.writeAutomaticDraft(t, conversation, good)
}

// dueNow ends the draft's hold.
func (d draftDesk) dueNow(t *testing.T, draftID string) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET auto_send_at=now()-interval '1 second' WHERE id=$1`, draftID); err != nil {
		t.Fatal(err)
	}
}

// sendDue runs the worker's sending of the replies whose hold ended.
func (d draftDesk) sendDue(t *testing.T) {
	t.Helper()
	d.worker.SendWith(d.api.(*httpapi.Server).Store())
	d.run(t)
}

type autoSendRow struct {
	At, StoppedAt *time.Time
	Reason        *string
	Outcome       *string
	CheckWanted   *bool
}

func (d draftDesk) autoSendOf(t *testing.T, draftID string) autoSendRow {
	t.Helper()
	var row autoSendRow
	if err := d.pool.QueryRow(context.Background(), `SELECT auto_send_at,auto_send_stopped_at,auto_send_stopped_reason,outcome,auto_check_wanted FROM ai_drafts WHERE id=$1`, draftID).
		Scan(&row.At, &row.StoppedAt, &row.Reason, &row.Outcome, &row.CheckWanted); err != nil {
		t.Fatal(err)
	}
	return row
}

func outgoing(t *testing.T, d draftDesk, conversation string) string {
	return queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND kind='outgoing'`, conversation)
}

// A new workspace never sends by itself: drafts write themselves at suggest, and even a candidate whose
// gates are open waits for a person.
func TestNewWorkspaceNeverAutoSends(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	d.openGate(t)
	conversation, draft := d.heldDraft(t)
	if row := d.autoSendOf(t, draft.ID); row.At != nil {
		t.Fatalf("a draft at suggest waits to be sent: %+v", row)
	}
	if would := d.shadowOf(t, draft.ID).Would; would == nil || !*would {
		t.Fatal("the candidate should be one AI would have sent")
	}
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if sent := outgoing(t, d, conversation); sent != "0" {
		t.Fatalf("%s replies went out", sent)
	}
}

// A reply AI would send by itself is read by nobody first, so one with a phone number the conversation
// does not hold is never held to be sent, however the number is written.
func TestAMadeUpNumberIsNeverAutoSentHoweverItIsWritten(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	d.openGate(t)
	d.autoSendOn(t)
	yes := true
	for _, c := range []struct {
		number string
		held   bool
	}{
		{"0912 000 111", true}, // the customer wrote it
		{"０９１２–０００–１１１", true},
		{"0987 654 321", false},
		{"0987\u00a0654\u00a0321", false},
		{"0987–654–321", false},
		{"０９８７６５４３２１", false},
		{"1900-2000", false},
		{"1900-2000 – 24/7", false},
		{"(0987)\u00a0654\u00a0321", false},
	} {
		conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
		d.alignedEmail(t, d.workspaceA, conversation, "My printer jams on tray two. Call me on 0912 000 111.", &yes)
		draft := d.writeAutomaticDraft(t, conversation, shadowAnswer("Hi Ada, open tray two. We will call "+c.number+" if it jams again.", []string{"kb1"}, "", true))
		held := d.autoSendOf(t, draft.ID).At != nil
		if held != c.held {
			t.Errorf("%q: held to be sent = %v, want %v (warnings %+v)", c.number, held, c.held, draft.Warnings)
		}
		if held {
			d.dueNow(t, draft.ID)
		}
		d.sendDue(t)
		if sent := outgoing(t, d, conversation); (sent == "1") != c.held {
			t.Errorf("%q: %s replies went out", c.number, sent)
		}
	}
}

// Only an admin raises drafts to auto, saying yes in the same call, where the server can check senders and
// an article is ready; and on a channel only an email channel reaches auto.
func TestOnlyAnAdminRaisesDraftsToAutoAndMustConfirm(t *testing.T) {
	d := newDraftDesk(t)
	provider := d.providerID(t, d.adminA)
	raise := func(token string, body map[string]any) *httptest.ResponseRecorder {
		body["source"], body["provider_id"], body["enabled"], body["default_level"] = "provider", provider, true, "auto"
		return request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", body, token, nil)
	}
	// No article is ready yet.
	wantResponse(t, raise(d.adminA, map[string]any{"confirm_auto_send": true}), http.StatusConflict, "gate_closed")
	d.openGate(t)
	wantResponse(t, raise(d.adminA, map[string]any{}), http.StatusBadRequest, "confirm_needed")
	token := customToken(t, d.api, d.adminA, "Drafts", "ai_settings:read", "messages:send")
	wantResponse(t, raise(token, map[string]any{"confirm_auto_send": true}), http.StatusForbidden, "permission_missing")
	if level := queryString(t, d.pool, `SELECT default_level FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA); level == "auto" {
		t.Fatal("a refused raise changed the level")
	}
	if response := raise(d.adminA, map[string]any{"confirm_auto_send": true}); response.Code != http.StatusOK {
		t.Fatalf("raise = %d %s", response.Code, response.Body.String())
	}
	var readiness store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &readiness)
	if !readiness.SenderCheck.On || readiness.SenderCheck.Reason != nil {
		t.Fatalf("sender check = %+v", readiness.SenderCheck)
	}

	// A channel: only email reaches auto, and with the yes.
	form := create(t, d.api, d.adminA, "/api/v1/channels", map[string]any{"type": "web_form", "name": "Contact form", "config": map[string]any{"allowed_origins": []string{}}})
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/channels/"+form+"/ai/draft", map[string]any{"scope": "", "level": "auto", "confirm_auto_send": true}, d.adminA, nil),
		http.StatusUnprocessableEntity, "ai_level_not_allowed")
	kbCall(t, d.api, http.MethodPut, "/api/v1/channels/email", map[string]any{"support_address": "support@draft-a.example.com"}, d.adminA, http.StatusOK, nil)
	emailChannel := queryString(t, d.pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='email' LIMIT 1`, d.workspaceA)
	kbCall(t, d.api, http.MethodPut, "/api/v1/channels/"+emailChannel+"/ai/draft", map[string]any{"scope": "", "level": "off"}, d.adminA, http.StatusOK, nil)
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/channels/"+emailChannel+"/ai/draft", map[string]any{"scope": "", "level": "auto"}, d.adminA, nil),
		http.StatusBadRequest, "confirm_needed")
	kbCall(t, d.api, http.MethodPut, "/api/v1/channels/"+emailChannel+"/ai/draft", map[string]any{"scope": "", "level": "auto", "confirm_auto_send": true}, d.adminA, http.StatusOK, nil)

	// A server that cannot check senders refuses the raise and says how to fix it.
	untrusting := newDraftDesk(t, func(config *httpapi.Config) { config.Email.TrustedAuthServID = "" })
	untrusting.openGate(t)
	wantResponse(t, request(t, untrusting.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": untrusting.providerID(t, untrusting.adminA),
		"enabled": true, "default_level": "auto", "confirm_auto_send": true}, untrusting.adminA, nil), http.StatusConflict, "sender_check_missing")
	decode(t, request(t, untrusting.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, untrusting.adminA, nil), &readiness)
	if readiness.SenderCheck.On || readiness.SenderCheck.Reason == nil || *readiness.SenderCheck.Reason != "not_configured" {
		t.Fatalf("untrusting sender check = %+v", readiness.SenderCheck)
	}
}

// AI holds only a reply to mail that passed an aligned DMARC check: a bare SPF pass, or mail stored
// before the check was kept, waits for a person.
func TestAutoSendNeedsAnAlignedSender(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	no := false
	for _, aligned := range []*bool{&no, nil} {
		conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
		d.alignedEmail(t, d.workspaceA, conversation, "My printer jams on tray two.", aligned)
		draft := d.writeAutomaticDraft(t, conversation, good)
		if row := d.autoSendOf(t, draft.ID); row.At != nil {
			t.Fatalf("aligned %v: held %+v", aligned, row)
		}
	}
	_, draft := d.heldDraft(t)
	row := d.autoSendOf(t, draft.ID)
	if row.At == nil || draft.ReadyAt == nil || row.At.Sub(*draft.ReadyAt) != 5*time.Minute {
		t.Fatalf("aligned mail: held %+v, ready %v", row, draft.ReadyAt)
	}
	// The team sees what is about to go while it waits.
	if draft.AutoSendAt == nil {
		t.Fatal("the held draft does not say when AI sends it")
	}
}

// When the hold ends AI sends the very draft it wrote, with no author and no model call; the conversation
// waits as pending, by AI's answer; it is no first response of the team.
func TestAHeldReplyIsSentWhenDueWithNoModelCall(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draft := d.heldDraft(t)
	calls := len(d.fake.Requests())
	d.sendDue(t)
	if sent := outgoing(t, d, conversation); sent != "0" {
		t.Fatal("AI sent before the hold ended")
	}
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if len(d.fake.Requests()) != calls {
		t.Fatalf("sending called the model %d times", len(d.fake.Requests())-calls)
	}
	row := d.autoSendOf(t, draft.ID)
	if row.Outcome == nil || *row.Outcome != "auto_sent" || row.CheckWanted == nil || !*row.CheckWanted {
		t.Fatalf("draft after sending = %+v", row)
	}
	var author *string
	var body, status, by, slaMet string
	if err := d.pool.QueryRow(context.Background(), `SELECT m.author_agent_id::text,m.body,c.status,
			(SELECT cause FROM conversation_status_changes h WHERE h.conversation_id=c.id ORDER BY changed_at DESC,id DESC LIMIT 1),
			COALESCE(c.sla_first_met_at::text,'')
		FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE m.conversation_id=$1 AND m.kind='outgoing'`, conversation).
		Scan(&author, &body, &status, &by, &slaMet); err != nil {
		t.Fatal(err)
	}
	if author != nil || body != *draft.Text || status != "pending" || by != "auto_answer" || slaMet != "" {
		t.Fatalf("reply: author %v, body %q, status %s, by %s, sla met %q", author, body, status, by, slaMet)
	}
	// The timeline says AI sent it, with the article it cited, by title.
	var messages struct {
		Items []struct {
			AIDraftOutcome *string `json:"ai_draft_outcome"`
			AutoAnswer     *struct {
				DraftID  string `json:"draft_id"`
				Check    string `json:"check"`
				Articles []struct {
					Title string `json:"title"`
				} `json:"articles"`
			} `json:"auto_answer"`
		} `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.adminA, nil), &messages)
	found := false
	for _, m := range messages.Items {
		if m.AIDraftOutcome != nil && *m.AIDraftOutcome == "auto_sent" {
			found = m.AutoAnswer != nil && m.AutoAnswer.DraftID == draft.ID && m.AutoAnswer.Check == "needed" && len(m.AutoAnswer.Articles) == 1 &&
				m.AutoAnswer.Articles[0].Title == "Printer paper jams"
		}
	}
	if !found {
		t.Fatalf("timeline = %+v", messages.Items)
	}
	// Stop is too late now.
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft.ID+"/auto-send/stop", nil, d.adminA, nil),
		http.StatusConflict, "already_sent")
}

// A hold stops when a person replies, the customer writes again, drafts leave auto, someone presses Stop or
// Use draft or Discard; and every rule is checked again when it ends.
func TestTheHoldStopsOnReplyCustomerMessageSwitchOffOrStop(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	for _, c := range []struct {
		name, want string
		act        func(conversation, draftID string)
		byName     bool
	}{
		{name: "a person replies", want: "agent_replied", act: func(conversation, _ string) {
			kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "On it."}, d.adminA, http.StatusCreated, nil)
		}},
		{name: "the customer writes again", want: "customer_wrote", act: func(conversation, _ string) {
			d.alignedEmail(t, d.workspaceA, conversation, "Also the toner smudges.", nil)
		}},
		{name: "Stop", want: "stopped", byName: true, act: func(conversation, draftID string) {
			kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draftID+"/auto-send/stop", nil, d.adminA, http.StatusOK, nil)
		}},
		{name: "Use draft", want: "used_or_discarded", byName: true, act: func(conversation, draftID string) {
			kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draftID+"/auto-send/stop", map[string]any{"reason": "used_or_discarded"}, d.adminA, http.StatusOK, nil)
		}},
		{name: "Discard", want: "used_or_discarded", byName: true, act: func(conversation, draftID string) {
			kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draftID+"/discard", nil, d.adminA, http.StatusOK, nil)
		}},
		{name: "no longer open", want: "not_open", act: func(conversation, _ string) {
			if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET status='pending' WHERE id=$1`, conversation); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "an article is no longer public", want: "not_public", act: func(string, string) {
			if _, err := d.pool.Exec(context.Background(), `UPDATE kb_articles SET visibility='agents' WHERE id=$1`, d.articleA); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			conversation, draft := d.heldDraft(t)
			// Each case leaves the gate as it found it: a person's own reply is a wrong label for the draft.
			t.Cleanup(func() {
				_, _ = d.pool.Exec(context.Background(), `UPDATE kb_articles SET visibility='everyone' WHERE id=$1`, d.articleA)
				_, _ = d.pool.Exec(context.Background(), `UPDATE ai_drafts SET created_at=created_at-interval '100 days',ready_at=ready_at-interval '100 days',
					decided_at=decided_at-interval '100 days',auto_send_at=auto_send_at-interval '100 days',auto_send_stopped_at=auto_send_stopped_at-interval '100 days'
					WHERE id=$1`, draft.ID)
			})
			if d.autoSendOf(t, draft.ID).At == nil {
				t.Fatal("not held")
			}
			c.act(conversation, draft.ID)
			d.dueNow(t, draft.ID)
			before := outgoing(t, d, conversation)
			d.sendDue(t)
			row := d.autoSendOf(t, draft.ID)
			if row.Reason == nil || *row.Reason != c.want || row.StoppedAt == nil || (row.Outcome != nil && *row.Outcome == "auto_sent") {
				t.Fatalf("stopped = %+v, want %s", row, c.want)
			}
			if after := outgoing(t, d, conversation); after != before {
				t.Fatalf("AI sent after %s", c.name)
			}
			got := d.get(t, d.adminA, conversation, draft.ID)
			if got.AutoSendStoppedReason == nil || *got.AutoSendStoppedReason != c.want || (got.AutoSendStoppedByName != nil) != c.byName {
				t.Fatalf("draft = %+v", got)
			}
		})
	}

	// The send checks again what the trigger stops on: a reply or a message that raced the hold (the trigger
	// missed it) still stops the send.
	for want, act := range map[string]func(conversation string){
		"agent_replied": func(conversation string) {
			kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "On it."}, d.adminA, http.StatusCreated, nil)
		},
		"customer_wrote": func(conversation string) { d.alignedEmail(t, d.workspaceA, conversation, "Also the toner.", nil) },
	} {
		conversation, draft := d.heldDraft(t)
		act(conversation)
		if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET auto_send_stopped_at=NULL,auto_send_stopped_reason=NULL,auto_send_at=now()-interval '1 second' WHERE id=$1`, draft.ID); err != nil {
			t.Fatal(err)
		}
		d.sendDue(t)
		if row := d.autoSendOf(t, draft.ID); row.Reason == nil || *row.Reason != want || row.Outcome != nil && *row.Outcome == "auto_sent" {
			t.Fatalf("raced %s: %+v", want, row)
		}
		_, _ = d.pool.Exec(context.Background(), `UPDATE ai_drafts SET created_at=created_at-interval '100 days',ready_at=ready_at-interval '100 days',
			decided_at=decided_at-interval '100 days',auto_send_at=auto_send_at-interval '100 days',auto_send_stopped_at=auto_send_stopped_at-interval '100 days' WHERE id=$1`, draft.ID)
	}

	// Lowering drafts from auto stops every hold at once.
	conversation, draft := d.heldDraft(t)
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminA), "enabled": true, "default_level": "suggest"},
		d.adminA, http.StatusOK, nil)
	if row := d.autoSendOf(t, draft.ID); row.Reason == nil || *row.Reason != "switched_off" {
		t.Fatalf("after lowering = %+v", row)
	}
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if sent := outgoing(t, d, conversation); sent != "0" {
		t.Fatal("AI sent after drafts left auto")
	}
	// Stopping a draft that waits for nothing is refused, saying so.
	seeded := d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 1, "1 minute")[0]
	seededConversation := queryString(t, d.pool, `SELECT conversation_id::text FROM ai_drafts WHERE id=$1`, seeded)
	wantResponse(t, request(t, d.api, http.MethodPost, "/api/v1/conversations/"+seededConversation+"/ai-drafts/"+seeded+"/auto-send/stop", nil, d.adminA, nil),
		http.StatusConflict, "not_held")
}

// Stop and the send racing end in exactly one outcome: either the reply went and Stop says already_sent,
// or Stop won and nothing went.
func TestStopAndTheSendRaceEndsInExactlyOneOutcome(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	sender := d.api.(*httpapi.Server).Store()
	for i := 0; i < 6; i++ {
		conversation, draft := d.heldDraft(t)
		d.dueNow(t, draft.ID)
		var wg sync.WaitGroup
		var stopCode int
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _, _ = sender.SendAutoAnswer(context.Background(), d.workspaceA, draft.ID, time.Now())
		}()
		go func() {
			defer wg.Done()
			stopCode = request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft.ID+"/auto-send/stop", nil, d.adminA, nil).Code
		}()
		wg.Wait()
		row := d.autoSendOf(t, draft.ID)
		sent := outgoing(t, d, conversation)
		switch {
		case stopCode == http.StatusConflict && sent == "1" && row.Outcome != nil && *row.Outcome == "auto_sent" && row.StoppedAt == nil:
		case stopCode == http.StatusOK && sent == "0" && row.Outcome == nil && row.Reason != nil && *row.Reason == "stopped":
		default:
			t.Fatalf("round %d: stop %d, sent %s, draft %+v", i, stopCode, sent, row)
		}
	}
}

// A reply AI sent never counts for its article (#232): only drafts a person sent as written do. A person's
// Wrong on it starts the articles it cited over at once and stops the holds citing them; taking the check
// back takes that start back (owner decision 29/11/2026).
func TestAnAnswerAISentNeverCountsAndAWrongCheckStartsItsArticleOver(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	article := func() *store.AutoAnswerArticle {
		var r store.AutoAnswerReadiness
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &r)
		return articleGate(r, d.articleA)
	}
	conversation, draft := d.heldDraft(t)
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if a := article(); a.SentAsWritten != 300 || a.Gate != store.GateOpen {
		t.Fatalf("article after AI sent = %+v", a)
	}
	// To check: listed, counted on readiness and Results.
	if _, listed := listedIDs(t, d.api, d.adminA, "status=&ai_to_check=true"); len(listed) != 1 || listed[0] != conversation {
		t.Fatalf("to check = %v", listed)
	}
	path := "/api/v1/conversations/" + conversation + "/ai-drafts/" + draft.ID + "/check"
	var check ai.AutoAnswerCheck
	kbCall(t, d.api, http.MethodPut, path, map[string]any{"verdict": "right"}, d.adminA, http.StatusOK, &check)
	if check.Verdict != "right" || check.CheckedByName == nil {
		t.Fatalf("check = %+v", check)
	}
	if a := article(); a.SentAsWritten != 300 {
		t.Fatalf("a right check counted for the article: %+v", a)
	}
	if _, listed := listedIDs(t, d.api, d.adminA, "status=&ai_to_check=true"); len(listed) != 0 {
		t.Fatalf("still to check: %v", listed)
	}
	// A wrong check starts the article over at once and stops the hold citing it.
	_, held := d.heldDraft(t)
	kbCall(t, d.api, http.MethodPut, path, map[string]any{"verdict": "wrong"}, d.adminA, http.StatusOK, nil)
	if a := article(); a.Gate != store.GateClosed || a.SentAsWritten != 0 || a.SinceReason == nil || *a.SinceReason != "check_wrong" {
		t.Fatalf("article after a wrong check = %+v", a)
	}
	if row := d.autoSendOf(t, held.ID); row.Reason == nil || *row.Reason != "gate_closed" {
		t.Fatalf("hold after a wrong check = %+v", row)
	}
	kbCall(t, d.api, http.MethodDelete, path, nil, d.adminA, http.StatusNoContent, nil)
	if a := article(); a.Gate != store.GateOpen || a.SentAsWritten != 300 {
		t.Fatalf("article after taking the wrong check back = %+v", a)
	}
	// Only a reply AI sent is checked.
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/conversations/"+conversation+"/ai-drafts/"+held.ID+"/check", map[string]any{"verdict": "right"}, d.adminA, nil),
		http.StatusNotFound, "not_found")
}

// A workspace with 300 imported conversations a person answered cannot raise drafts to auto before its
// replay, and readiness says why, in the order an admin fixes it; one with fewer can.
func TestAutoIsLockedForTheFirstReasonAnAdminFixes(t *testing.T) {
	d := newDraftDesk(t)
	locked := func() string {
		var r store.AutoAnswerReadiness
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &r)
		if r.AutoSend.LockedReason == nil {
			return ""
		}
		return *r.AutoSend.LockedReason
	}
	if got := locked(); got != "gate_closed" {
		t.Fatalf("no article yet: locked %q", got)
	}
	d.openGate(t)
	if got := locked(); got != "" {
		t.Fatalf("an article earned it: locked %q", got)
	}
	d.seedImported(t, d.workspaceA, d.contactA, 300)
	if got := locked(); got != "workspace_not_ready" {
		t.Fatalf("history to replay: locked %q", got)
	}
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminA),
		"enabled": true, "default_level": "auto", "confirm_auto_send": true}, d.adminA, nil), http.StatusConflict, "workspace_not_ready")
	untrusting := newDraftDesk(t, func(config *httpapi.Config) { config.Email.TrustedAuthServID = "" })
	untrusting.seedImported(t, untrusting.workspaceA, untrusting.contactA, 300)
	var r store.AutoAnswerReadiness
	decode(t, request(t, untrusting.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, untrusting.adminA, nil), &r)
	if r.AutoSend.LockedReason == nil || *r.AutoSend.LockedReason != "sender_check" {
		t.Fatalf("no sender check and history: locked %v", r.AutoSend.LockedReason)
	}
}

// A hold whose workspace check closed (drafts now use another model, a newer replay had a wrong answer)
// stops for that reason, not the articles'.
func TestAHoldStopsWhenTheWorkspaceCheckCloses(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draft := d.heldDraft(t)
	d.seedImported(t, d.workspaceA, d.contactA, 300)
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if row := d.autoSendOf(t, draft.ID); row.Reason == nil || *row.Reason != "workspace_not_ready" || outgoing(t, d, conversation) != "0" {
		t.Fatalf("hold after the workspace check closed = %+v", row)
	}
}

// Workspace B can stop, check or list nothing of A's, and its worker tick sends each draft in its own
// workspace.
func TestAutoSendRoutesNeverCrossWorkspaces(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draft := d.heldDraft(t)
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/auto-send/stop"}, {http.MethodPut, "/check"}, {http.MethodDelete, "/check"},
	} {
		var body any
		if c.method == http.MethodPut {
			body = map[string]any{"verdict": "wrong"}
		}
		wantResponse(t, request(t, d.api, c.method, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft.ID+c.path, body, d.adminB, nil), http.StatusNotFound, "not_found")
	}
	if row := d.autoSendOf(t, draft.ID); row.StoppedAt != nil {
		t.Fatalf("B stopped A's draft: %+v", row)
	}
	// A's due draft goes out in A only (two workspaces in one tick: TestAutoSendWorkerOfWorkspaceANeverSendsADraftOfWorkspaceB).
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if got := queryString(t, d.pool, `SELECT workspace_id::text FROM messages WHERE conversation_id=$1 AND kind='outgoing'`, conversation); got != d.workspaceA {
		t.Fatalf("A's reply landed in %s", got)
	}
	if _, listed := listedIDs(t, d.api, d.adminB, "status=&ai_to_check=true"); len(listed) != 0 {
		t.Fatalf("B lists A's replies to check: %v", listed)
	}
	var b store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminB, nil), &b)
	if b.AutoSend.SentToday != 0 || b.AutoSend.ToCheck != 0 || b.AutoSend.LevelAnywhere {
		t.Fatalf("B's readiness counts A's replies: %+v", b.AutoSend)
	}
	var a store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &a)
	if a.AutoSend.SentToday != 1 || a.AutoSend.ToCheck != 1 {
		t.Fatalf("A's readiness = %+v", a.AutoSend)
	}
}

// Moving drafts to another provider lowers what they do by themselves to off: AI was agreed to send through
// the one an admin chose (#281 Q11); another model of the same provider changes nothing.
func TestAnotherProviderTakesDraftsOffAuto(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	provider := d.providerID(t, d.adminA)
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": provider, "enabled": true, "model": "claude-sonnet-5-5"},
		d.adminA, http.StatusOK, nil)
	if level := queryString(t, d.pool, `SELECT default_level FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA); level != "auto" {
		t.Fatalf("same provider, level %s", level)
	}
	other := create(t, d.api, d.adminA, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Other key", "api_key": "sk-draft-0002", "models": []string{"claude-sonnet-5-5"}})
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": other, "enabled": true}, d.adminA, http.StatusOK, nil)
	if level := queryString(t, d.pool, `SELECT default_level FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA); level != "off" {
		t.Fatalf("another provider, level %s", level)
	}
}

// A reply AI sent is no first response of the team: Results count that conversation in neither answered
// nor waiting until the customer writes again, then measure the team from that message.
func TestAIAutoSentReplyIsNotTheTeamsFirstResponse(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draft := d.heldDraft(t)
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET channel='email' WHERE id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	runResultsWorker(t, d.pool)
	var page struct {
		Current struct {
			ID string `json:"id"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
	for _, metric := range []string{"first_response", "first_response_waiting"} {
		if _, listed := listedIDs(t, d.api, d.adminA, "status=&result="+page.Current.ID+":7d."+metric); contains(listed, conversation) {
			t.Fatalf("the conversation AI answered is in %s", metric)
		}
	}
	if _, listed := listedIDs(t, d.api, d.adminA, "status=&result="+page.Current.ID+":7d.ai_auto_sent"); !contains(listed, conversation) {
		t.Fatal("ai_auto_sent does not list the conversation AI answered")
	}
}

func contains(ids []string, id string) bool {
	for _, item := range ids {
		if item == id {
			return true
		}
	}
	return false
}

// The export keeps the hold, why it stopped, and the check of a reply AI sent.
func TestTheExportKeepsTheHoldAndTheCheck(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draft := d.heldDraft(t)
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	kbCall(t, d.api, http.MethodPut, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft.ID+"/check", map[string]any{"verdict": "right"}, d.adminA, http.StatusOK, nil)
	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	for _, line := range ndjsonLines(t, unzip(t, response.Body.Bytes())["ai-drafts.ndjson"]) {
		if line["id"] != draft.ID {
			continue
		}
		check, _ := line["auto_check"].(map[string]any)
		if line["outcome"] != "auto_sent" || line["auto_send_at"] == nil || line["auto_check_wanted"] != true || check == nil || check["verdict"] != "right" {
			t.Fatalf("exported draft = %v", line)
		}
		return
	}
	t.Fatal("the export lost the draft")
}

// heldDraftOfB gives workspace B its own open article, drafts at auto and a held draft on its conversation
// convoB, from its contact's aligned email.
func (d draftDesk) heldDraftOfB(t *testing.T) *ai.Draft {
	t.Helper()
	articleB := queryString(t, d.pool, `SELECT id::text FROM kb_articles WHERE workspace_id=$1`, d.workspaceB)
	contactB := queryString(t, d.pool, `SELECT contact_id::text FROM conversations WHERE id=$1`, d.convoB)
	d.decide(t, d.seedCandidates(t, d.workspaceB, contactB, []string{articleB}, 10, "2 days"), "sent_unchanged")
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminB), "enabled": true,
		"automatic": true, "default_level": "auto", "confirm_auto_send": true}, d.adminB, http.StatusOK, nil)
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta) VALUES($1,$2,'incoming',$3,
		'{"from":"bob@customer-b.example","authentication":"pass","via":"platform","sender_aligned":true}')`, d.workspaceB, d.convoB, "My printer jams on tray two "+otherWorkspaceB); err != nil {
		t.Fatal(err)
	}
	d.fake.Script(good)
	d.due(t, d.convoB)
	d.run(t)
	draftB := d.automaticDraft(t, d.adminB, d.convoB)
	if draftB == nil || d.autoSendOf(t, draftB.ID).At == nil {
		t.Fatalf("B's draft is not held: %+v", draftB)
	}
	return draftB
}

// The worker sends the due replies of two workspaces in one tick, each in its own workspace: a reply lands
// only in its own conversation, from its own team, and each draft counts only in its own readiness (#281 B5).
func TestAutoSendWorkerOfWorkspaceANeverSendsADraftOfWorkspaceB(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversationA, draftA := d.heldDraft(t)
	draftB := d.heldDraftOfB(t)
	d.dueNow(t, draftA.ID)
	d.dueNow(t, draftB.ID)
	d.sendDue(t)
	for _, c := range []struct{ workspace, conversation, draft string }{{d.workspaceA, conversationA, draftA.ID}, {d.workspaceB, d.convoB, draftB.ID}} {
		if got := queryString(t, d.pool, `SELECT count(*)::text||':'||COALESCE(string_agg(DISTINCT workspace_id::text,','),'') FROM messages WHERE conversation_id=$1 AND kind='outgoing' AND ai_draft_id=$2`,
			c.conversation, c.draft); got != "1:"+c.workspace {
			t.Fatalf("draft %s: outgoing = %s, want one in %s", c.draft, got, c.workspace)
		}
		if row := d.autoSendOf(t, c.draft); row.Outcome == nil || *row.Outcome != "auto_sent" {
			t.Fatalf("draft %s = %+v", c.draft, row)
		}
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE m.ai_draft_id IS NOT NULL AND m.workspace_id<>c.workspace_id`); got != "0" {
		t.Fatalf("%s replies landed in another workspace's conversation", got)
	}
	for _, token := range []string{d.adminA, d.adminB} {
		var r store.AutoAnswerReadiness
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, token, nil), &r)
		if r.AutoSend.SentToday != 1 || r.AutoSend.ToCheck != 1 {
			t.Fatalf("readiness counts the other workspace's reply: %+v", r.AutoSend)
		}
	}
}

// A person answering the customer live in the chat stops a held reply, also when the chat began on a
// conversation merged into this one: the AI never talks over a person. (A live chat's conversation is auto-sent to only when the customer answered the email that
// continued it, the one mail that can be aligned.)
func TestAutoSendSkipsAConversationWithALiveChat(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draft := d.heldDraft(t)
	// The live chat began on another conversation, since merged into this one.
	merged := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Chat first"})
	if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET status='closed',merged_into_id=$2 WHERE id=$1`, merged, conversation); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `WITH c AS (INSERT INTO channels(workspace_id,type,name) VALUES($1,'help_chat','Live chat') RETURNING id),
			s AS (INSERT INTO ai_chat_sessions(workspace_id,channel_id,token_hash,surface,status,conversation_id)
				SELECT $1,c.id,sha256('live-auto-send'::bytea),'widget','handed_off',$2 FROM c RETURNING id,channel_id)
		INSERT INTO live_chats(workspace_id,session_id,channel_id,conversation_id,requested_at,started_as) SELECT $1,s.id,s.channel_id,$2,now(),'waiting' FROM s`,
		d.workspaceA, merged); err != nil {
		t.Fatal(err)
	}
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if sent := outgoing(t, d, conversation); sent != "0" {
		t.Fatal("AI sent while a person answers the chat live")
	}
	if row := d.autoSendOf(t, draft.ID); row.Reason == nil || *row.Reason != "agent_replied" {
		t.Fatalf("held reply = %+v, want stopped as a person answering", row)
	}
}
