package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

type liveListView struct {
	Now    string `json:"now"`
	LiveOn bool   `json:"live_on"`
	Chats  []struct {
		ConversationID string  `json:"conversation_id"`
		State          string  `json:"state"`
		WaitingSince   *string `json:"waiting_since"`
		Contact        struct {
			Name  string  `json:"name"`
			Email *string `json:"email"`
		} `json:"contact"`
		Visitor struct {
			Here, Typing bool
		} `json:"visitor"`
		Lines []struct {
			ID   string `json:"id"`
			Body string `json:"body"`
		} `json:"lines"`
	} `json:"chats"`
}

func (d liveDesk) liveList(t *testing.T, token, query string) liveListView {
	t.Helper()
	var list liveListView
	kbCall(t, d.api, http.MethodGet, "/api/v1/live-chats"+query, nil, token, http.StatusOK, &list)
	return list
}

// An agent waiting on the list hears of a new chat at once, and of a visitor's line with its message,
// in the timeline's own shape; another workspace never sees either.
func TestAWaitingAgentHearsOfANewLiveChatAtOnce(t *testing.T) {
	d := newLiveDesk(t, "Live November", nil)
	other := newLiveDesk(t, "Live Oscar", nil)
	runLive(t, d.api)
	first := d.liveList(t, d.admin, "")
	if !first.LiveOn || len(first.Chats) != 0 {
		t.Fatalf("empty list = %+v", first)
	}
	got := make(chan liveListView, 1)
	go func() { got <- d.liveList(t, d.admin, "?wait=10&cursor="+first.Now) }()
	time.Sleep(200 * time.Millisecond)
	started := time.Now()
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "nina@example.com", "name": "Nina"})
	var list liveListView
	select {
	case list = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting agent never heard of the new chat")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("heard of the chat after %s", took)
	}
	if len(list.Chats) != 1 || list.Chats[0].State != store.LiveWaiting || list.Chats[0].WaitingSince == nil || list.Chats[0].Contact.Name != "Nina" {
		t.Fatalf("list = %+v", list)
	}
	// A visitor's line wakes the agent with the line itself.
	go func() { got <- d.liveList(t, d.admin, "?wait=10&cursor="+list.Now) }()
	time.Sleep(200 * time.Millisecond)
	if response := d.call(t, http.MethodPost, "/chat/live/messages", map[string]any{"text": "Still there?"}, cookie); response.Code != http.StatusCreated {
		t.Fatalf("line = %d %s", response.Code, response.Body.String())
	}
	select {
	case list = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting agent never heard the line")
	}
	if len(list.Chats) != 1 || len(list.Chats[0].Lines) == 0 || list.Chats[0].Lines[len(list.Chats[0].Lines)-1].Body != "Still there?" || !list.Chats[0].Visitor.Here {
		t.Fatalf("after the line = %+v", list.Chats)
	}
	// Another workspace's list holds nothing of it.
	if theirs := other.liveList(t, other.admin, ""); len(theirs.Chats) != 0 {
		t.Fatalf("another workspace lists %+v", theirs.Chats)
	}
}

// A wait past 25 seconds is refused with how to fix it; a list while live chat is off says so.
func TestAWaitOverTwentyFiveSecondsIsRefusedWithTheFix(t *testing.T) {
	d := newLiveDesk(t, "Live Papa", nil)
	response := request(t, d.api, http.MethodGet, "/api/v1/live-chats?wait=26", nil, d.admin, nil)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "invalid_wait") || !strings.Contains(response.Body.String(), "wait=25 or less") {
		t.Fatalf("wait=26 = %d %s", response.Code, response.Body.String())
	}
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"live": false}}, d.admin, http.StatusOK, nil)
	if list := d.liveList(t, d.admin, ""); list.LiveOn {
		t.Fatal("live_on with live answers off")
	}
	var activity struct {
		LiveChat bool `json:"live_chat"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/inbox/activity", nil, d.admin, http.StatusOK, &activity)
	if activity.LiveChat {
		t.Fatal("inbox activity says live chat is on")
	}
}

// A person writing a reply shows as typing to the visitor; a heartbeat that changes nothing tells nobody.
func TestAPersonWritingAReplyShowsAsTypingToTheVisitor(t *testing.T) {
	d := newLiveDesk(t, "Live Quebec", nil)
	runLive(t, d.api)
	d.around(t)
	cookie, _ := d.askForAPerson(t, map[string]any{"email": "quinn@example.com"})
	_, first := d.live(t, "", cookie)
	conversation := d.conversation(t)
	put := func(writing bool) {
		t.Helper()
		response := request(t, d.api, http.MethodPut, "/api/v1/conversations/"+conversation+"/presence", map[string]any{"client_id": "tab-live-quebec", "writing": writing, "edited": writing}, d.admin, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("presence = %d %s", response.Code, response.Body.String())
		}
	}
	got := make(chan liveView, 1)
	go func() {
		response := d.call(t, http.MethodGet, "/chat/live?wait=1&since="+first.Cursor, nil, cookie)
		var view liveView
		decode(t, response, &view)
		got <- view
	}()
	time.Sleep(200 * time.Millisecond)
	put(true)
	select {
	case view := <-got:
		if !view.AgentTyping {
			t.Fatalf("the visitor's chat after the person started writing = %+v", view)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the visitor never heard the person typing")
	}
}

// A help chat that answers live without an email channel that can send says so on its status.
func TestALiveHelpChatWithoutEmailSaysSo(t *testing.T) {
	d := newChatDesk(t, "Live Romeo", nil)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/channels/"+d.channel, map[string]any{"config": map[string]any{"live": true}}, d.admin, http.StatusOK, nil)
	var channel struct {
		Status struct {
			ReasonCode *string `json:"reason_code"`
		} `json:"status"`
		Config struct {
			Live bool `json:"live"`
		} `json:"config"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/channels/"+d.channel, nil, d.admin, http.StatusOK, &channel)
	if !channel.Config.Live || channel.Status.ReasonCode == nil || *channel.Status.ReasonCode != "live_no_email" {
		t.Fatalf("channel = %+v", channel)
	}
	// With the AI off it still works, as the live answers do.
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/chat", map[string]any{"source": "server", "enabled": false}, d.admin, http.StatusOK, nil)
	connectEmail(t, d.api, d.admin, "support@live-romeo.example.com")
	kbCall(t, d.api, http.MethodGet, "/api/v1/channels/"+d.channel, nil, d.admin, http.StatusOK, &channel)
	if code := channel.Status.ReasonCode; code != nil && (*code == "live_no_email" || *code == "ai_chat_off") {
		t.Fatalf("a live help chat with email and no AI needs attention: %s", *code)
	}
}

// The export holds the workspace's live chats (who answered, how it ended), never another workspace's,
// and never who was here or typing.
func TestTheExportHoldsLiveChats(t *testing.T) {
	d := newLiveDesk(t, "Live Sierra", nil)
	other := newLiveDesk(t, "Live Tango", nil)
	for _, desk := range []liveDesk{d, other} {
		desk.around(t)
		cookie, _ := desk.askForAPerson(t, map[string]any{"email": "visitor@" + desk.slug + ".example.com"})
		desk.live(t, "", cookie)
		desk.reply(t, desk.conversation(t), map[string]any{"body": "Hello from " + desk.slug})
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export status=%d", response.Code)
	}
	files := unzip(t, response.Body.Bytes())
	chats := ndjsonLines(t, files["live-chats.ndjson"])
	if len(chats) != 1 || chats[0]["conversation_id"] != d.conversation(t) || chats[0]["answered_by_agent_id"] == nil || chats[0]["started_as"] != "waiting" {
		t.Fatalf("live chats exported = %v", chats)
	}
	for name, body := range files {
		if strings.Contains(string(body), "seen_through") || strings.Contains(string(body), "typing_at") {
			t.Fatalf("%s holds presence", name)
		}
	}
}
