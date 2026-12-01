package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/channels/outbox"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// liveDesk is a chat desk whose help chat channel answers live, with an email channel the replies
// continue by.
type liveDesk struct {
	chatDesk
	emailChannel string
}

func newLiveDesk(t *testing.T, name string, mutate func(*httpapi.Config)) liveDesk {
	t.Helper()
	d := liveDesk{chatDesk: newChatDesk(t, name, mutate)}
	d.goLive(t)
	return d
}

func (d *liveDesk) goLive(t *testing.T) {
	t.Helper()
	connectEmail(t, d.api, d.admin, "support@"+d.slug+".example.com")
	d.emailChannel = queryString(t, d.pool, `SELECT id::text FROM channels WHERE workspace_id=$1 AND type='email'`, d.ws)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"live": true}}, d.admin, http.StatusOK, nil)
}

// runLive runs the server's live chat hub until the test ends.
func runLive(t *testing.T, api http.Handler) {
	t.Helper()
	server := api.(*httpapi.Server)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { server.RunLive(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-server.LiveHub().Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("the live chat hub never listened")
	}
}

// around makes someone of the team around: their inbox waits for live chats.
func (d liveDesk) around(t *testing.T) {
	t.Helper()
	kbCall(t, d.api, http.MethodGet, "/api/v1/live-chats", nil, d.admin, http.StatusOK, nil)
}

type liveHandoff struct {
	Reference string  `json:"reference"`
	Trial     bool    `json:"trial"`
	Live      *string `json:"live"`
}

// askForAPerson asks one question, then hands the chat off with body; it returns the chat's cookie
// and the hand-off's answer.
func (d liveDesk) askForAPerson(t *testing.T, body map[string]any) (*http.Cookie, liveHandoff) {
	t.Helper()
	d.fake.Script(chatReply("Orders ship in 2 days [#" + num(d.article.Number) + "]."))
	first := d.call(t, http.MethodPost, "/chat/turns", map[string]any{"question": "Where is my order?"})
	chatEvents(t, first)
	cookie := chatCookie(t, first)
	response := d.call(t, http.MethodPost, "/chat/handoff", body, cookie)
	if response.Code != http.StatusCreated {
		t.Fatalf("handoff status=%d body=%s", response.Code, response.Body.String())
	}
	var sent liveHandoff
	decode(t, response, &sent)
	return cookie, sent
}

// askForAPersonAs is askForAPerson from another browser and address.
func (d liveDesk) askForAPersonAs(t *testing.T, browser string, body map[string]any) (*http.Cookie, liveHandoff) {
	t.Helper()
	d.fake.Script(chatReply("Orders ship in 2 days [#" + num(d.article.Number) + "]."))
	req := newRequest(t, http.MethodPost, d.base+"/chat/turns", map[string]any{"question": "Where is mine?"}, "", nil)
	req.Host, req.RemoteAddr = d.host, "198.51.100.7:4000"
	req.Header.Set("Origin", d.origin)
	first := serve(d.site, req)
	chatEvents(t, first)
	cookie := chatCookie(t, first)
	req = newRequest(t, http.MethodPost, d.base+"/chat/handoff", body, "", nil)
	req.Host, req.RemoteAddr = d.host, "198.51.100.7:4000"
	req.Header.Set("Origin", d.origin)
	req.AddCookie(cookie)
	response := serve(d.site, req)
	if response.Code != http.StatusCreated {
		t.Fatalf("handoff as %s status=%d body=%s", browser, response.Code, response.Body.String())
	}
	var sent liveHandoff
	decode(t, response, &sent)
	return cookie, sent
}

func (d liveDesk) conversation(t *testing.T) string {
	t.Helper()
	return queryString(t, d.pool, `SELECT id::text FROM conversations WHERE workspace_id=$1 AND channel='help_chat' ORDER BY created_at DESC LIMIT 1`, d.ws)
}

type liveView struct {
	State       string `json:"state"`
	AgentTyping bool   `json:"agent_typing"`
	Agent       *struct {
		Name string `json:"name"`
	} `json:"agent"`
	Email    *string          `json:"email"`
	Messages []store.LiveLine `json:"messages"`
	Cursor   string           `json:"cursor"`
}

func (d liveDesk) live(t *testing.T, query string, cookie *http.Cookie) (int, liveView) {
	t.Helper()
	response := d.call(t, http.MethodGet, "/chat/live"+query, nil, cookie)
	var view liveView
	if response.Code == http.StatusOK {
		decode(t, response, &view)
	}
	return response.Code, view
}

type deliveryView struct {
	ID       string `json:"id"`
	Delivery *struct {
		Status     string  `json:"status"`
		ReasonCode *string `json:"reason_code"`
		Retryable  bool    `json:"retryable"`
		Via        *string `json:"via"`
		ViaReason  *string `json:"via_reason"`
	} `json:"delivery"`
}

func (d liveDesk) reply(t *testing.T, conversation string, body map[string]any) deliveryView {
	t.Helper()
	body["kind"] = "outgoing"
	var message deliveryView
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", body, d.admin, http.StatusCreated, &message)
	return message
}

func via(message deliveryView) string {
	if message.Delivery == nil || message.Delivery.Via == nil {
		return "none"
	}
	out := *message.Delivery.Via
	if message.Delivery.ViaReason != nil {
		out += ":" + *message.Delivery.ViaReason
	}
	return out
}

// A hand-off with someone of the team around starts a live chat that waits for a person; the visitor's
// chat reads it, and the help chat says the reply time is not known yet.
func TestAHandOffWithAnAgentAroundStartsALiveChat(t *testing.T) {
	d := newLiveDesk(t, "Live Alpha", nil)
	d.around(t)
	cookie, sent := d.askForAPerson(t, map[string]any{"email": "ann@example.com"})
	if sent.Live == nil || *sent.Live != store.LiveWaiting {
		t.Fatalf("hand-off live = %v, want waiting", sent.Live)
	}
	code, view := d.live(t, "", cookie)
	if code != http.StatusOK || view.State != store.LiveWaiting || view.Email == nil || *view.Email != "ann@example.com" || len(view.Messages) != 0 {
		t.Fatalf("live = %d %+v", code, view)
	}
	// A visitor who gave an email and no name is named by the address, never by the chat's id.
	if name := queryString(t, d.pool, `SELECT ct.name FROM conversations c JOIN contacts ct ON ct.id=c.contact_id WHERE c.id=$1`, d.conversation(t)); name != "ann" {
		t.Fatalf("contact name = %q, want ann", name)
	}
}

// With nobody of the team around the chat goes on by email at once.
func TestAHandOffWithNobodyAroundContinuesByEmail(t *testing.T) {
	d := newLiveDesk(t, "Live Bravo", nil)
	cookie, sent := d.askForAPerson(t, map[string]any{"email": "bo@example.com"})
	if sent.Live == nil || *sent.Live != store.LiveEmail {
		t.Fatalf("hand-off live = %v, want email", sent.Live)
	}
	if _, view := d.live(t, "", cookie); view.State != store.LiveEmail {
		t.Fatalf("state = %s, want email", view.State)
	}
}

// A channel that does not answer live still asks for an email, and its hand-off says nothing of live.
func TestANotLiveHandOffStillNeedsAnEmail(t *testing.T) {
	d := newChatDesk(t, "Live Charlie", nil)
	if response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"note": "Hi"}); response.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(response.Body.String(), `"email"`) {
		t.Fatalf("hand-off without an email = %d %s", response.Code, response.Body.String())
	}
	response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"email": "cy@example.com"})
	var sent liveHandoff
	decode(t, response, &sent)
	if response.Code != http.StatusCreated || sent.Live != nil {
		t.Fatalf("hand-off = %d live=%v", response.Code, sent.Live)
	}
}

// With the AI off, a live channel still opens: the chat page, the widget, and a hand-off with no
// question, which starts the chat (and its cookie) at once.
func TestAHandOffWithoutAIStartsTheChat(t *testing.T) {
	d := newLiveDesk(t, "Live Delta", nil)
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "server", "enabled": false}, d.admin, http.StatusOK, nil)
	if response := d.call(t, http.MethodGet, "/chat", nil); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `&#34;ai&#34;:false`) &&
		!strings.Contains(response.Body.String(), `"ai":false`) {
		t.Fatalf("chat page with the AI off = %d", response.Code)
	}
	if response := d.call(t, http.MethodPost, "/chat/turns", map[string]any{"question": "Hello?"}); response.Code != http.StatusNotFound {
		t.Fatalf("a question with the AI off = %d, want the help center's 404", response.Code)
	}
	d.around(t)
	response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"note": "My parcel is late."})
	if response.Code != http.StatusCreated {
		t.Fatalf("hand-off = %d %s", response.Code, response.Body.String())
	}
	cookie := chatCookie(t, response)
	var sent liveHandoff
	decode(t, response, &sent)
	if sent.Live == nil || *sent.Live != store.LiveWaiting {
		t.Fatalf("hand-off live = %v", sent.Live)
	}
	if code, view := d.live(t, "", cookie); code != http.StatusOK || view.State != store.LiveWaiting || view.Email != nil {
		t.Fatalf("live = %d %+v", code, view)
	}
	conversation := d.conversation(t)
	if body := queryString(t, d.pool, `SELECT body FROM messages WHERE conversation_id=$1 AND kind='incoming'`, conversation); body != "My parcel is late." {
		t.Fatalf("hand-off message = %q", body)
	}
	// The chat that never asked the AI is no AI chat.
	var chats struct {
		Items []any `json:"items"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/ai/chat/sessions", nil, d.admin, http.StatusOK, &chats)
	if len(chats.Items) != 0 {
		t.Fatalf("AI chats listed: %d, want none", len(chats.Items))
	}
}

// While the visitor's chat is open, a reply goes into it, also on a trial (it reaches only the browser
// that typed into the chat); the first one answers the chat and takes the unassigned conversation. The
// email that follows once the visitor left keeps the trial's rule (TestTrialRepliesToHelpChatConversationsAreRefused).
func TestAReplyWhileTheVisitorIsHereIsDeliveredInTheChatOnATrial(t *testing.T) {
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
	})
	d := liveDesk{chatDesk: newChatDeskOn(t, f.api, f.billing.service, f.pool, fake, "Live Echo")}
	d.goLive(t)
	d.around(t)
	cookie, sent := d.askForAPerson(t, map[string]any{"email": "anyone@victim.example"})
	if !sent.Trial {
		t.Fatal("the workspace is not on a trial")
	}
	d.live(t, "", cookie)
	conversation := d.conversation(t)
	message := d.reply(t, conversation, map[string]any{"body": "Hi, I am here."})
	if got := via(message); got != "chat" || message.Delivery.Status != "queued" {
		t.Fatalf("live reply on a trial = %s %+v", got, message.Delivery)
	}
	_, view := d.live(t, "", cookie)
	if view.State != store.LiveOn || view.Agent == nil || len(view.Messages) != 1 || view.Messages[0].From != "team" || view.Messages[0].Text != "Hi, I am here." {
		t.Fatalf("the visitor sees %+v", view)
	}
	if assignee := queryString(t, d.pool, `SELECT COALESCE(assignee_id::text,'') FROM conversations WHERE id=$1`, conversation); assignee == "" {
		t.Fatal("the first live reply did not take the unassigned conversation")
	}
}

// leave makes the visitor's chat look closed: it last asked longer ago than a chat counts as open.
func (d liveDesk) leave(t *testing.T) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `UPDATE live_chat_visitors SET seen_at=now()-interval '5 minutes' WHERE workspace_id=$1`, d.ws); err != nil {
		t.Fatal(err)
	}
}

// Once the visitor's chat is closed, a reply goes by email, saying why; so does one with a copy or a file
// while the visitor is there, as a chat carries neither.
func TestAReplyAfterTheVisitorLeftGoesByEmail(t *testing.T) {
	d := newLiveDesk(t, "Live Foxtrot", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "fay@example.com"})
	d.live(t, "", cookie)
	conversation := d.conversation(t)
	if got := via(d.reply(t, conversation, map[string]any{"body": "Copying my colleague.", "cc": []string{"boss@example.com"}})); got != "email:cc" {
		t.Fatalf("reply with a copy went %s, want email:cc", got)
	}
	d.leave(t)
	left := d.reply(t, conversation, map[string]any{"body": "Are you still there?"})
	if got := via(left); got != "email:visitor_left" || left.Delivery.Status != "queued" {
		t.Fatalf("reply after the visitor left went %s (%+v), want email:visitor_left", got, left.Delivery)
	}
	if kind := queryString(t, d.pool, `SELECT channel_type FROM channel_outbox WHERE message_id=$1`, left.ID); kind != "email" {
		t.Fatalf("the delivery is on %s, want email", kind)
	}
	// The visitor's chat shows it, saying it went by email.
	_, view := d.live(t, "", cookie)
	if len(view.Messages) != 2 || !view.Messages[1].ByEmail {
		t.Fatalf("the visitor sees %+v", view.Messages)
	}
}

// A visitor who never gave an email chats live, and replies reach only the open chat: once they left, a
// reply says it reached nobody; an email given later lets a person retry it, by email.
func TestAHandOffWithoutAnEmailChatsLiveAndRepliesReachOnlyTheOpenChat(t *testing.T) {
	d := newLiveDesk(t, "Live Golf", nil)
	d.around(t)
	cookie, sent := d.askForAPerson(t, map[string]any{"note": "No email, please."})
	if sent.Live == nil || *sent.Live != store.LiveWaiting {
		t.Fatalf("hand-off live = %v", sent.Live)
	}
	d.live(t, "", cookie)
	conversation := d.conversation(t)
	if got := via(d.reply(t, conversation, map[string]any{"body": "Hello!"})); got != "chat" {
		t.Fatalf("reply to a visitor without an email went %s, want chat", got)
	}
	d.leave(t)
	nobody := d.reply(t, conversation, map[string]any{"body": "Gone?"})
	if nobody.Delivery == nil || nobody.Delivery.Status != "failed" || nobody.Delivery.ReasonCode == nil || *nobody.Delivery.ReasonCode != "no_recipient" ||
		nobody.Delivery.Retryable || via(nobody) != "email:visitor_left" {
		t.Fatalf("reply after a visitor without an email left = %+v", nobody.Delivery)
	}
	// The chat shows it, never as sent by email: its email could not go.
	if _, view := d.live(t, "", cookie); len(view.Messages) == 0 || view.Messages[len(view.Messages)-1].ByEmail {
		t.Fatalf("the visitor sees %+v, want the undelivered reply not marked as sent by email", view.Messages)
	}
	d.leave(t) // reading the chat brought the visitor back; they leave again
	if response := d.call(t, http.MethodPost, "/chat/live/email", map[string]any{"email": "late@example.com"}, cookie); response.Code != http.StatusOK {
		t.Fatalf("give an email = %d %s", response.Code, response.Body.String())
	}
	var timeline struct {
		Items []deliveryView `json:"items"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.admin, http.StatusOK, &timeline)
	retryable := false
	for _, item := range timeline.Items {
		if item.ID == nobody.ID && item.Delivery != nil {
			retryable = item.Delivery.Retryable
		}
	}
	if !retryable {
		t.Fatal("once the visitor gave an email, the failed reply is not retryable")
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages/"+nobody.ID+"/retry", nil, d.admin, http.StatusOK, nil)
	if status, kind := queryString(t, d.pool, `SELECT status FROM channel_outbox WHERE message_id=$1`, nobody.ID),
		queryString(t, d.pool, `SELECT channel_type FROM channel_outbox WHERE message_id=$1`, nobody.ID); status != "queued" || kind != "email" {
		t.Fatalf("after the retry the delivery is %s on %s, want queued on email", status, kind)
	}
}

// An email given in the chat that another contact has joins that contact: the help chat channel merges
// them, and a person can undo it.
func TestAnEmailGivenLaterJoinsTheContactThatHasIt(t *testing.T) {
	d := newLiveDesk(t, "Live Hotel", nil)
	known := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Known Customer", "email": "known@example.com"})
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{})
	conversation := d.conversation(t)
	visitor := queryString(t, d.pool, `SELECT contact_id::text FROM conversations WHERE id=$1`, conversation)
	if visitor == known {
		t.Fatal("the visitor without an email is already the known contact")
	}
	if response := d.call(t, http.MethodPost, "/chat/live/email", map[string]any{"email": "Known@Example.com"}, cookie); response.Code != http.StatusOK {
		t.Fatalf("give an email = %d %s", response.Code, response.Body.String())
	}
	if owner := queryString(t, d.pool, `SELECT contact_id::text FROM conversations WHERE id=$1`, conversation); owner != known {
		t.Fatalf("the conversation is the contact %s's, want the known contact %s", owner, known)
	}
	var merges struct {
		Items []struct {
			ID              string `json:"id"`
			MergedByChannel *struct {
				Name string `json:"name"`
			} `json:"merged_by_channel"`
		} `json:"merges"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/contacts/"+known, nil, d.admin, http.StatusOK, &merges)
	if len(merges.Items) != 1 || merges.Items[0].MergedByChannel == nil || merges.Items[0].MergedByChannel.Name != "Help chat" {
		t.Fatalf("merges = %+v, want one by Help chat", merges.Items)
	}
	// The merged visitor is still in the chat: a reply reaches it there.
	d.live(t, "", cookie)
	if got := via(d.reply(t, conversation, map[string]any{"body": "Found your account."})); got != "chat" {
		t.Fatalf("reply after the merge went %s, want chat", got)
	}
	kbCall(t, d.api, http.MethodDelete, "/api/v1/contacts/"+known+"/merges/"+merges.Items[0].ID, nil, d.admin, http.StatusOK, nil)
	if owner := queryString(t, d.pool, `SELECT contact_id::text FROM conversations WHERE id=$1`, conversation); owner != visitor {
		t.Fatalf("after the undo the conversation is %s's, want the visitor's %s", owner, visitor)
	}
}

// A line the visitor writes joins the conversation as the customer's message, reopening a resolved one;
// lines count per chat, not by the hand-off's 5 an address.
func TestAVisitorLineJoinsTheConversationAndReopensAResolvedOne(t *testing.T) {
	d := newLiveDesk(t, "Live India", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "ida@example.com"})
	conversation := d.conversation(t)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, d.admin, http.StatusOK, nil)
	for i := range 7 {
		response := d.call(t, http.MethodPost, "/chat/live/messages", map[string]any{"text": "Line " + num(int64(i)), "press": "press-" + num(int64(i))}, cookie)
		if response.Code != http.StatusCreated {
			t.Fatalf("line %d = %d %s", i, response.Code, response.Body.String())
		}
	}
	// A repeat of a press stores nothing new.
	d.call(t, http.MethodPost, "/chat/live/messages", map[string]any{"text": "Line 0", "press": "press-0"}, cookie)
	if count := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND kind='incoming' AND body LIKE 'Line %'`, conversation); count != "7" {
		t.Fatalf("%s lines stored, want 7", count)
	}
	if status := queryString(t, d.pool, `SELECT status FROM conversations WHERE id=$1`, conversation); status != "open" {
		t.Fatalf("status = %s, want open", status)
	}
	if conversations := queryString(t, d.pool, `SELECT count(*)::text FROM conversations WHERE workspace_id=$1`, d.ws); conversations != "1" {
		t.Fatalf("%s conversations, want the one", conversations)
	}
	var meta json.RawMessage
	if err := d.pool.QueryRow(context.Background(), `SELECT channel_meta FROM messages WHERE conversation_id=$1 AND body='Line 1'`, conversation).Scan(&meta); err != nil ||
		!strings.Contains(string(meta), `"live": true`) && !strings.Contains(string(meta), `"live":true`) {
		t.Fatalf("a line's meta = %s (%v)", meta, err)
	}
}

// The visitor's chat shows the replies and their own lines, never a note, and nothing of another
// conversation; another browser, or none, sees nothing, and the AI does not answer while a person does.
func TestTheVisitorNeverSeesNotesOrAnotherConversation(t *testing.T) {
	d := newLiveDesk(t, "Live Juliet", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "jo@example.com"})
	d.live(t, "", cookie)
	conversation := d.conversation(t)
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "note", "body": "Internal: VIP"}, d.admin, http.StatusCreated, nil)
	other := create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": create(t, d.api, d.admin, "/api/v1/contacts",
		map[string]any{"name": "Other", "email": "other@example.com"}), "subject": "Other"})
	d.reply(t, other, map[string]any{"body": "To someone else."})
	d.reply(t, conversation, map[string]any{"body": "For you."})
	_, view := d.live(t, "", cookie)
	for _, message := range view.Messages {
		if strings.Contains(message.Text, "VIP") || strings.Contains(message.Text, "someone else") {
			t.Fatalf("the visitor sees %q", message.Text)
		}
	}
	if len(view.Messages) != 1 {
		t.Fatalf("the visitor sees %d messages, want the one reply", len(view.Messages))
	}
	if response := d.call(t, http.MethodGet, "/chat/live", nil); response.Code != http.StatusNoContent {
		t.Fatalf("no cookie = %d, want 204", response.Code)
	}
	if code, _ := d.live(t, "", &http.Cookie{Name: cookie.Name, Value: "another-browser"}); code != http.StatusNoContent {
		t.Fatalf("another browser = %d, want 204", code)
	}
	if response := d.call(t, http.MethodPost, "/chat/turns", map[string]any{"question": "Robot?"}, cookie); response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "live_chat") {
		t.Fatalf("a question during a live chat = %d %s", response.Code, response.Body.String())
	}
	// End chat ends the live chat: what the team writes next goes by email.
	d.call(t, http.MethodPost, "/chat/session/end", nil, cookie)
	if got := via(d.reply(t, conversation, map[string]any{"body": "After the end."})); got != "email:not_live" {
		t.Fatalf("reply after End chat went %s, want email:not_live", got)
	}
}

// A write from another origin is refused, and another workspace's channel, a channel that is off or a
// workspace's help center without live answers the help center's own 404, as an unknown chat does.
func TestAWriteFromAnotherOriginIsRefused(t *testing.T) {
	d := newLiveDesk(t, "Live Kilo", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "kim@example.com"})
	req := newRequest(t, http.MethodPost, d.base+"/chat/live/messages", map[string]any{"text": "Hi"}, "", nil)
	req.Host, req.RemoteAddr = d.host, "192.0.2.90:4000"
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(cookie)
	if response := serve(d.site, req); response.Code != http.StatusForbidden {
		t.Fatalf("another origin = %d, want 403", response.Code)
	}
	unknown := d.call(t, http.MethodGet, "/chat/live?channel=00000000-0000-0000-0000-000000000000", nil, cookie)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"enabled": false}, d.admin, http.StatusOK, nil)
	off := d.call(t, http.MethodGet, "/chat/live", nil, cookie)
	if unknown.Code != http.StatusNotFound || off.Code != http.StatusNotFound || unknown.Body.String() != off.Body.String() {
		t.Fatalf("unknown %d, off %d: want the same 404", unknown.Code, off.Code)
	}
}

// A visitor waiting on GET /chat/live hears the agent's reply as soon as it is committed.
func TestAWaitingVisitorGetsTheAgentsReplyAsSoonAsItIsCommitted(t *testing.T) {
	d := newLiveDesk(t, "Live Lima", nil)
	runLive(t, d.api)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "lee@example.com"})
	_, first := d.live(t, "", cookie)
	conversation := d.conversation(t)
	got := make(chan liveView, 1)
	held := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response := d.call(t, http.MethodGet, "/chat/live?wait=1&since="+first.Cursor, nil, cookie)
		held <- response
	}()
	time.Sleep(200 * time.Millisecond)
	sent := time.Now()
	d.reply(t, conversation, map[string]any{"body": "Here you go."})
	select {
	case response := <-held:
		var view liveView
		decode(t, response, &view)
		got <- view
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting visitor never heard the reply")
	}
	took := time.Since(sent)
	view := <-got
	if len(view.Messages) == 0 || view.Messages[len(view.Messages)-1].Text != "Here you go." {
		t.Fatalf("the visitor got %+v", view.Messages)
	}
	if took > time.Second {
		t.Fatalf("the reply reached the waiting visitor in %s, want under 1 s", took)
	}
	t.Logf("commit to the visitor's answer: %s", took)
}

// A reply the open chat did not show in 2 minutes is emailed; one it showed is marked seen in the chat.
func TestAReplyNotSeenInTwoMinutesIsEmailed(t *testing.T) {
	d := newLiveDesk(t, "Live Mike", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "max@example.com"})
	d.live(t, "", cookie)
	conversation := d.conversation(t)
	registry := httpapi.Channels(httpapi.Config{}, store.OutboundPolicy{Enabled: true}, helpchat.Config{})
	st := store.New(d.pool).WithChannels(registry).WithOutbound(store.OutboundPolicy{Enabled: true})
	clock := time.Now().UTC().Add(10 * time.Second)
	worker := outbox.New(st, outbox.Options{Now: func() time.Time { return clock }, Skip: []channels.Type{"email"}})
	work := func() {
		t.Helper()
		for range 2 {
			if _, err := worker.ProcessDue(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	row := func(id string) string {
		return queryString(t, d.pool, `SELECT channel_type||' '||status||' '||COALESCE(fallback_reason,'') FROM channel_outbox WHERE message_id=$1`, id)
	}
	// Written 3 minutes ago and never shown: emailed.
	unseen := d.reply(t, conversation, map[string]any{"body": "Did you see this?"})
	if _, err := d.pool.Exec(context.Background(), `UPDATE messages SET created_at=created_at-interval '3 minutes' WHERE id=$1`, unseen.ID); err != nil {
		t.Fatal(err)
	}
	work()
	// Shown by the visible chat (seen): sent in the chat.
	seen := d.reply(t, conversation, map[string]any{"body": "And this?"})
	at := queryString(t, d.pool, `SELECT to_char(created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') FROM messages WHERE id=$1`, seen.ID)
	if code, _ := d.live(t, "?seen="+at, cookie); code != http.StatusOK {
		t.Fatalf("seen = %d", code)
	}
	work()
	if got := row(seen.ID); got != "help_chat sent " {
		t.Fatalf("the seen reply = %q, want sent in the chat", got)
	}
	if got := row(unseen.ID); got != "email queued not_seen" {
		t.Fatalf("the unseen reply = %q, want queued by email (not_seen)", got)
	}
}

// On a trial, a reply the open chat did not show in 2 minutes leaves by email under the trial's rule:
// the email is refused, and the delivery says so.
func TestAReplyThatFallsBackOnATrialIsTheCarriersRefusal(t *testing.T) {
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
	})
	d := liveDesk{chatDesk: newChatDeskOn(t, f.api, f.billing.service, f.pool, fake, "Live Uniform")}
	d.goLive(t)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "anyone@victim.example"})
	d.live(t, "", cookie)
	message := d.reply(t, d.conversation(t), map[string]any{"body": "In the chat."})
	if _, err := d.pool.Exec(context.Background(), `UPDATE messages SET created_at=created_at-interval '3 minutes' WHERE id=$1`, message.ID); err != nil {
		t.Fatal(err)
	}
	registry := httpapi.Channels(httpapi.Config{}, store.OutboundPolicy{Enabled: true}, helpchat.Config{})
	st := store.New(d.pool).WithChannels(registry).WithOutbound(store.OutboundPolicy{Enabled: true}).WithPlanLimits(true).WithClock(f.clock.Now)
	clock := time.Now().UTC().Add(10 * time.Second)
	if _, err := outbox.New(st, outbox.Options{Now: func() time.Time { return clock }, Skip: []channels.Type{"email"}}).ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := queryString(t, d.pool, `SELECT channel_type||' '||status||' '||COALESCE(last_error_code,'')||' '||COALESCE(fallback_reason,'') FROM channel_outbox WHERE message_id=$1`,
		message.ID); got != "email failed trial_outbound_restricted not_seen" {
		t.Fatalf("the unseen trial reply = %q, want failed by the trial's rule", got)
	}
}

// The chat's header says the team's usual first reply once there are 5 answered live chats in 30 days.
func TestTheReplyTimeIsTheTeamsRecentLiveFirstReply(t *testing.T) {
	d := newLiveDesk(t, "Live Victor", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "vic@example.com"})
	minutes := func() any {
		t.Helper()
		response := d.call(t, http.MethodGet, "/chat/live", nil, cookie)
		var view struct {
			ReplyMinutes *int `json:"reply_minutes"`
		}
		decode(t, response, &view)
		if view.ReplyMinutes == nil {
			return nil
		}
		return *view.ReplyMinutes
	}
	seed := func(n int, wait string) {
		t.Helper()
		if _, err := d.pool.Exec(context.Background(), `WITH s AS (INSERT INTO ai_chat_sessions(workspace_id,channel_id,token_hash,surface,status)
				SELECT $1,$2,sha256(('reply-time-'||g||'-'||$4)::bytea),'widget','handed_off' FROM generate_series(1,$3) g RETURNING id)
			INSERT INTO live_chats(workspace_id,session_id,channel_id,conversation_id,requested_at,started_as,answered_at,ended_at,ended_by)
			SELECT $1,s.id,$2,(SELECT id FROM conversations WHERE workspace_id=$1 LIMIT 1),now()-interval '2 days','waiting',
				now()-interval '2 days'+$4::interval,now()-interval '1 day','visitor' FROM s`, d.ws, d.channel, n, wait); err != nil {
			t.Fatal(err)
		}
	}
	seed(3, "4 minutes")
	if got := minutes(); got != nil {
		t.Fatalf("reply time from 3 chats = %v, want none (As soon as we can)", got)
	}
	seed(3, "6 minutes")
	if got := minutes(); got != 5 {
		t.Fatalf("reply time from 6 chats = %v, want the median, 5", got)
	}
}

// A server with no AI provider runs live chat: the chat opens on Talk to a person, the visitor chats,
// and a reply reaches them in the chat.
func TestLiveChatWorksOnAServerWithoutAnAIProvider(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, nil)
	d := liveDesk{chatDesk: chatDesk{api: api, site: helpCenterSite(api), pool: pool}}
	d.admin = createSession(t, api, service, "Live Whiskey", "admin@live-whiskey.example.com")
	d.slug, d.ws = workspaceSlug(t, api, d.admin), workspaceID(t, api, d.admin)
	enableHelpCenter(t, api, d.admin, "Live Whiskey help", true)
	var created struct {
		ID string `json:"id"`
	}
	kbCall(t, api, http.MethodPost, "/api/v1/channels", map[string]any{"type": "help_chat", "config": map[string]any{"greeting": "Hi!"}}, d.admin, http.StatusCreated, &created)
	d.channel, d.host, d.base, d.origin = created.ID, testOriginHost, "/help/"+d.slug, testOrigin
	if response := d.call(t, http.MethodGet, "/chat", nil); response.Code != http.StatusNotFound {
		t.Fatalf("chat without AI or live = %d, want 404", response.Code)
	}
	d.goLive(t)
	d.around(t)
	response := d.call(t, http.MethodPost, "/chat/handoff", map[string]any{"note": "Hello, anyone?"})
	if response.Code != http.StatusCreated {
		t.Fatalf("hand-off = %d %s", response.Code, response.Body.String())
	}
	cookie := chatCookie(t, response)
	if line := d.call(t, http.MethodPost, "/chat/live/messages", map[string]any{"text": "My order is late."}, cookie); line.Code != http.StatusCreated {
		t.Fatalf("line = %d %s", line.Code, line.Body.String())
	}
	if got := via(d.reply(t, d.conversation(t), map[string]any{"body": "Let me check."})); got != "chat" {
		t.Fatalf("reply went %s, want chat", got)
	}
	if _, view := d.live(t, "", cookie); len(view.Messages) != 2 || view.Messages[1].Text != "Let me check." {
		t.Fatalf("the visitor sees %+v", view.Messages)
	}
}

// A visitor never rewrites a customer's address: a chat whose contact has one refuses another, and the
// contact keeps it.
func TestAnEmailFromTheChatNeverReplacesAContactsAddress(t *testing.T) {
	d := newLiveDesk(t, "Live Xray", nil)
	alice := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Alice", "email": "alice@example.com"})
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "alice@example.com"})
	response := d.call(t, http.MethodPost, "/chat/live/email", map[string]any{"email": "attacker@evil.example"}, cookie)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "email_set") {
		t.Fatalf("another address = %d %s, want 409 email_set", response.Code, response.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT email FROM contacts WHERE id=$1`, alice); got != "alice@example.com" {
		t.Fatalf("Alice's address is now %s", got)
	}
}

// An address another contact already has does not move a customer either: a chat whose contact has an
// address never merges that contact into the one the visitor typed, so the customer's replies keep
// going to the customer.
func TestAnEmailFromTheChatNeverMergesACustomerIntoAnotherContact(t *testing.T) {
	d := newLiveDesk(t, "Live Xray Two", nil)
	alice := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Alice", "email": "alice@example.com"})
	mallory := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Mallory", "email": "attacker@evil.example"})
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "alice@example.com"})
	response := d.call(t, http.MethodPost, "/chat/live/email", map[string]any{"email": "attacker@evil.example"}, cookie)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "email_set") {
		t.Fatalf("another contact's address = %d %s, want 409 email_set", response.Code, response.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT COALESCE(merged_into_id::text,'') FROM contacts WHERE id=$1`, alice); got != "" {
		t.Fatalf("Alice was merged into %s (Mallory is %s)", got, mallory)
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM conversations WHERE contact_id=$1`, mallory); got != "0" {
		t.Fatalf("Mallory now has %s conversations, want none", got)
	}
}

// A live chat ends when live answers are turned off, or by itself once its visitor has been gone 30
// minutes: the AI answers that browser again, and the chat is no longer kept past its time.
func TestALiveChatEndsWhenLiveIsOffOrTheVisitorIsGone(t *testing.T) {
	d := newLiveDesk(t, "Live Yankee", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "yan@example.com"})
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"live": false}}, d.admin, http.StatusOK, nil)
	d.fake.Script(chatReply("Orders ship in 2 days [#" + num(d.article.Number) + "]."))
	if response := d.call(t, http.MethodPost, "/chat/turns", map[string]any{"question": "And now?"}, cookie); response.Code != http.StatusOK {
		t.Fatalf("a question after live was turned off = %d %s", response.Code, response.Body.String())
	}
	// Live again, a second chat whose visitor left 31 minutes ago ends at the AI worker's sweep.
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"live": true}}, d.admin, http.StatusOK, nil)
	d.around(t)
	other, _ := d.askForAPerson(t, map[string]any{"email": "zed@example.com"})
	d.live(t, "", other)
	if _, err := d.pool.Exec(context.Background(), `UPDATE live_chats SET requested_at=now()-interval '31 minutes' WHERE workspace_id=$1 AND ended_at IS NULL`, d.ws); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE live_chat_visitors SET seen_at=now()-interval '31 minutes' WHERE workspace_id=$1`, d.ws); err != nil {
		t.Fatal(err)
	}
	if err := ai.NewWorker(d.api.(*httpapi.Server).AI(), database.New(d.pool), ai.WorkerOptions{}).Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ended := queryString(t, d.pool, `SELECT count(*)::text FROM live_chats WHERE workspace_id=$1 AND ended_by='expired'`, d.ws); ended != "2" {
		t.Fatalf("%s chats ended, want both", ended)
	}
	if _, view := d.live(t, "", other); view.State != store.LiveEnded {
		t.Fatalf("the gone visitor's chat = %s, want ended", view.State)
	}
}

// Another workspace's help center never reaches a live chat: A's channel and cookie on B's help center
// answer B's 404 for an unknown chat, byte for byte; and a locked help center answers the 404 of a help
// center that does not exist, on every live chat route.
func TestLiveChatRoutesNeverCrossWorkspacesOrALock(t *testing.T) {
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	f := newLimitsFixtureConfigured(t, true, nil, func(config *httpapi.Config) {
		config.AI = fakeAIConfig(fake)
		config.AI.Server = chatServerProvider()
	})
	a := liveDesk{chatDesk: newChatDeskOn(t, f.api, f.billing.service, f.pool, fake, "Live Zulu")}
	a.goLive(t)
	b := liveDesk{chatDesk: newChatDeskOn(t, f.api, f.billing.service, f.pool, fake, "Live Alpha Two")}
	b.goLive(t)
	a.around(t)
	cookie, _ := a.askForAPerson(t, map[string]any{"email": "zulu@example.com"})
	routes := []struct{ method, path string }{{http.MethodGet, "/chat/live"}, {http.MethodPost, "/chat/live/messages"},
		{http.MethodPost, "/chat/live/typing"}, {http.MethodPost, "/chat/live/email"}}
	body := map[string]any{"text": "Hi", "email": "x@example.com"}
	unknown := b.call(t, http.MethodGet, "/chat/live?channel=00000000-0000-0000-0000-000000000000", nil, cookie)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown channel on B = %d", unknown.Code)
	}
	for _, route := range routes {
		response := b.call(t, route.method, route.path+"?channel="+a.channel, body, cookie)
		if response.Code != http.StatusNotFound || response.Body.String() != unknown.Body.String() {
			t.Fatalf("%s %s with A's channel on B = %d, want B's 404", route.method, route.path, response.Code)
		}
	}
	f.clock.set(trialEnd)
	req := newRequest(t, http.MethodGet, "/help/no-such-workspace/chat/live", nil, "", nil)
	req.Host = testOriginHost
	nowhere := serve(a.site, req)
	for _, route := range routes {
		response := a.call(t, route.method, route.path, body, cookie)
		if response.Code != http.StatusNotFound || response.Body.String() != nowhere.Body.String() {
			t.Fatalf("%s %s on a locked help center = %d %s, want the 404 of no help center", route.method, route.path, response.Code, response.Body.String())
		}
	}
}

// A first live reply (which assigns the conversation) and a move of messages into the same conversation
// at the same moment both finish: neither waits on the other's locks for good.
func TestALiveReplyAndAMergeAtOnceNeverDeadlock(t *testing.T) {
	d := newLiveDesk(t, "Live Bravo Two", nil)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "bravo2@example.com"})
	conversation := d.conversation(t)
	contact := create(t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": "Other", "email": "other-b2@example.com"})
	for round := range 8 {
		d.live(t, "", cookie)
		other := create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Other " + num(int64(round))})
		message := queryString(t, d.pool, `INSERT INTO messages(workspace_id,conversation_id,kind,body) VALUES($1,$2,'incoming','Move me') RETURNING id::text`, d.ws, other)
		if _, err := d.pool.Exec(context.Background(), `UPDATE live_chats SET answered_at=NULL,answered_by_agent_id=NULL WHERE workspace_id=$1`, d.ws); err != nil {
			t.Fatal(err)
		}
		if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET assignee_id=NULL,assigned_at=NULL,assigned_by_agent_id=NULL WHERE id=$1`, conversation); err != nil {
			t.Fatal(err)
		}
		codes := make(chan int, 2)
		go func() {
			codes <- request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "Round " + num(int64(round))}, d.admin, nil).Code
		}()
		go func() {
			codes <- request(t, d.api, http.MethodPost, "/api/v1/conversations/"+other+"/messages/move", map[string]any{"message_ids": []string{message},
				"to": map[string]any{"conversation_id": conversation}}, d.admin, nil).Code
		}()
		for range 2 {
			select {
			case code := <-codes:
				if code != http.StatusCreated && code != http.StatusOK {
					t.Fatalf("round %d: a request answered %d", round, code)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("round %d: the reply and the move wait on each other", round)
			}
		}
	}
}

// A live chat follows its conversation through merges, however many steps: a reply on the conversation
// it ended up in goes into the chat, and a person writing there shows as typing to the visitor.
func TestALiveChatFollowsItsConversationThroughMerges(t *testing.T) {
	d := newLiveDesk(t, "Live Charlie Two", nil)
	runLive(t, d.api)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "charlie2@example.com"})
	first := d.conversation(t)
	contact := queryString(t, d.pool, `SELECT contact_id::text FROM conversations WHERE id=$1`, first)
	middle := create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Middle"})
	last := create(t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Last"})
	for _, step := range [][2]string{{first, middle}, {middle, last}} {
		if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET status='closed',merged_into_id=$2 WHERE id=$1`, step[0], step[1]); err != nil {
			t.Fatal(err)
		}
	}
	_, view := d.live(t, "", cookie)
	got := make(chan liveView, 1)
	go func() {
		response := d.call(t, http.MethodGet, "/chat/live?wait=1&since="+view.Cursor, nil, cookie)
		var held liveView
		decode(t, response, &held)
		got <- held
	}()
	time.Sleep(200 * time.Millisecond)
	if response := request(t, d.api, http.MethodPut, "/api/v1/conversations/"+last+"/presence", map[string]any{"client_id": "tab-charlie-two", "writing": true, "edited": true}, d.admin, nil); response.Code != http.StatusOK {
		t.Fatalf("presence = %d", response.Code)
	}
	select {
	case held := <-got:
		if !held.AgentTyping {
			t.Fatalf("after the person started writing on the merged conversation = %+v", held)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the visitor never heard the person typing on the merged conversation")
	}
	if got := via(d.reply(t, last, map[string]any{"body": "Merged and here."})); got != "chat" {
		t.Fatalf("reply on the conversation two merges on went %s, want chat", got)
	}
}

// A visitor whose conversation a person merged into another customer's reads their own address in the
// chat, never the other customer's.
func TestAVisitorNeverSeesTheAddressOfTheCustomerTheirChatWasMergedInto(t *testing.T) {
	d := newLiveDesk(t, "Live Delta Two", nil)
	d.around(t)
	_, _ = d.askForAPerson(t, map[string]any{"email": "visitor-c@example.com"})
	c := d.conversation(t)
	visitorD, _ := d.askForAPersonAs(t, "visitor-d-browser", map[string]any{"email": "visitor-d@example.com"})
	dConversation := d.conversation(t)
	if dConversation == c {
		t.Fatal("both visitors are in one conversation")
	}
	message := queryString(t, d.pool, `SELECT id::text FROM messages WHERE conversation_id=$1 AND kind='incoming' LIMIT 1`, dConversation)
	kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+dConversation+"/messages/move", map[string]any{"message_ids": []string{message},
		"to": map[string]any{"conversation_id": c}, "close_source": true}, d.admin, http.StatusOK, nil)
	if _, view := d.live(t, "", visitorD); view.Email == nil || *view.Email != "visitor-d@example.com" {
		t.Fatalf("visitor D reads the address %v, want their own", view.Email)
	}
}
