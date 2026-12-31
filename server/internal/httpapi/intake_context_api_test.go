package httpapi_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// said writes a message in the desk's group g1 that is on no card, minutes from now, and returns its id.
func (d levelDesk) said(t *testing.T, workspace, channel, role, from, name, text string, minutes int) string {
	t.Helper()
	return queryString(t, d.pool, `WITH th AS (SELECT id FROM channel_threads WHERE workspace_id=$1 AND channel_id=$2 AND external_id='group:g1'),
			s AS (INSERT INTO channel_senders(workspace_id,channel_id,sender_kind,sender_value,name,role,last_at,thread_id)
				SELECT $1,$2,'loopback_user',$4,$5,$3,now(),th.id FROM th WHERE $3<>'bot' ON CONFLICT DO NOTHING)
		INSERT INTO channel_thread_items(workspace_id,channel_id,thread_id,direction,role,sender_kind,sender_value,sender_name,body,disposition,occurred_at)
			SELECT $1,$2,th.id,CASE WHEN $3='bot' THEN 'out' ELSE 'in' END,$3,'loopback_user',$4,$5,$6,CASE WHEN $3='customer' THEN 'unresolved' ELSE $3 END,
				now()+make_interval(mins=>$7) FROM th RETURNING id::text`, workspace, channel, role, from, name, text, minutes)
}

type cardInContext struct {
	ID        string `json:"id"`
	Preview   string `json:"preview"`
	ItemCount int    `json:"item_count"`
	Items     []struct {
		Body string `json:"body"`
	} `json:"items"`
	Context []struct {
		Role   string `json:"role"`
		Body   string `json:"body"`
		Sender struct {
			Name *string `json:"name"`
		} `json:"sender"`
	} `json:"context"`
	TeamReply *struct {
		Name               *string `json:"name"`
		CustomerWroteSince bool    `json:"customer_wrote_since"`
	} `json:"team_reply"`
	Candidates []struct {
		ConversationID  string  `json:"conversation_id"`
		ConversationRef *string `json:"conversation_ref"`
		AssigneeName    *string `json:"assignee_name"`
		MessageCount    int     `json:"message_count"`
		LastMessage     *struct {
			Body     string `json:"body"`
			FromTeam bool   `json:"from_team"`
		} `json:"last_message"`
	} `json:"candidates"`
	Suggestion *struct {
		ReadsWholeCard bool    `json:"reads_whole_card"`
		Reason         *string `json:"reason"`
	} `json:"suggestion"`
}

func (d levelDesk) cardsInContext(t *testing.T, token string) []cardInContext {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings?detail=true", nil, token, nil)
	var page struct {
		Items []cardInContext `json:"items"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &page) != nil {
		t.Fatalf("cards with detail: %d %s", response.Code, response.Body.String())
	}
	return page.Items
}

func (c cardInContext) said() []string {
	said := []string{}
	for _, item := range c.Context {
		said = append(said, item.Body)
	}
	return said
}

// A person decides a card from one read: what was said before and after it, staff included and the channel's
// own notices left out, whether the team answered, and who was mentioned by name.
func TestAWaitingCardComesWithWhatWasSaidAroundIt(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "[@7770001] can we edit the slip? ask [@9990009] too")
	d.said(t, d.workspaceA, d.chatA, "customer", "u2", "Anh", "two QR codes please", -30)
	d.said(t, d.workspaceA, d.chatA, "bot", "oa", "Desk", "NOTICE we got it", 1)
	if got := d.cardsInContext(t, d.adminA); len(got) != 1 || got[0].TeamReply != nil {
		t.Fatalf("before the team answered: %+v", got)
	}
	d.said(t, d.workspaceA, d.chatA, "staff", "7770001", "Tu", "it is paid already", 3)

	got := d.cardsInContext(t, d.adminA)
	if len(got) != 1 || got[0].ID != card {
		t.Fatalf("cards = %+v", got)
	}
	if want := []string{"two QR codes please", "it is paid already"}; !slices.Equal(got[0].said(), want) {
		t.Fatalf("around the card = %q, want %q", got[0].said(), want)
	}
	if got[0].TeamReply == nil || got[0].TeamReply.Name == nil || *got[0].TeamReply.Name != "Tu" || got[0].TeamReply.CustomerWroteSince {
		t.Fatalf("team reply = %+v", got[0].TeamReply)
	}
	// A mention names the person who writes there; one of nobody known never shows a raw id.
	const named = "@Tu can we edit the slip? ask @someone too"
	if got[0].Preview != named || len(got[0].Items) != 1 || got[0].Items[0].Body != named {
		t.Fatalf("mentions: preview %q, items %+v", got[0].Preview, got[0].Items)
	}
	// Another customer writing changes nothing; the card's own customer writing again does.
	d.said(t, d.workspaceA, d.chatA, "customer", "u2", "Anh", "thanks for the codes", 4)
	if got := d.cardsInContext(t, d.adminA)[0]; got.TeamReply.CustomerWroteSince {
		t.Fatal("another customer's message counts as the card's customer writing again")
	}
	d.said(t, d.workspaceA, d.chatA, "customer", "u1", "Minh u1", "but it is wrong", 5)
	d.said(t, d.workspaceA, d.chatA, "customer", "u1", "Minh u1", "the fourth one after", 6)
	last := d.cardsInContext(t, d.adminA)[0]
	if !last.TeamReply.CustomerWroteSince {
		t.Fatal("the customer wrote after the team's answer and the card does not say so")
	}
	if want := []string{"two QR codes please", "it is paid already", "thanks for the codes", "but it is wrong"}; !slices.Equal(last.said(), want) {
		t.Fatalf("around the card = %q, want at most three after it: %q", last.said(), want)
	}
	// One card read alone says the same; another workspace sees none of it.
	alone := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings/"+card, nil, d.adminA, nil)
	if alone.Code != http.StatusOK || !strings.Contains(alone.Body.String(), "it is paid already") {
		t.Fatalf("the card alone: %d %s", alone.Code, alone.Body.String())
	}
	cardB := d.heldCard(t, d.workspaceB, d.chatB, "u1", "[@7770001] hello from B")
	b := d.cardsInContext(t, d.adminB)
	if len(b) != 1 || b[0].ID != cardB || len(b[0].Context) != 0 || b[0].TeamReply != nil || b[0].Preview != "@someone hello from B" {
		t.Fatalf("B's cards = %+v", b)
	}
}

// Each conversation a card may join says what it is about: its code, who has it and its last message.
func TestACardsCandidatesSayWhatTheyAreAbout(t *testing.T) {
	d := newLevelDesk(t)
	d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank again")
	conversation := d.groupConversation(t, d.workspaceA, d.chatA, "Blank labels", "open", 1)
	if _, err := d.pool.Exec(t.Context(), `UPDATE conversations SET assignee_id=$2::uuid WHERE id=$1`, conversation, agentIDOf(t, d.api, d.adminA)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(t.Context(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
		VALUES($1,$2,'incoming','it prints nothing',now()-interval '3 minutes'),($1,$2,'outgoing','which printer is it?',now()-interval '2 minutes'),
			($1,$2,'note','INTERNAL do not count',now()-interval '1 minute')`, d.workspaceA, conversation); err != nil {
		t.Fatal(err)
	}
	ref := queryString(t, d.pool, `SELECT display_ref FROM conversations WHERE id=$1`, conversation)
	got := d.cardsInContext(t, d.adminA)[0].Candidates
	if len(got) != 1 || got[0].ConversationID != conversation || got[0].AssigneeName == nil || *got[0].AssigneeName == "" || got[0].MessageCount != 2 ||
		got[0].LastMessage == nil || got[0].LastMessage.Body != "which printer is it?" || !got[0].LastMessage.FromTeam {
		t.Fatalf("candidates = %+v", got)
	}
	if (ref == "") != (got[0].ConversationRef == nil) || got[0].ConversationRef != nil && *got[0].ConversationRef != ref {
		t.Fatalf("code = %v, want %q", got[0].ConversationRef, ref)
	}
}

// A suggestion made before the customer added to the card says it did not read all of it, and a reason that is
// only a filler word is no reason.
func TestASuggestionSaysWhetherItReadTheWholeCard(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "ok noted")
	decision := d.aiSuggestion(t, d.workspaceA, card, "ignore", "", "", "substantive", 1)
	if _, err := d.pool.Exec(t.Context(), `UPDATE intake_decisions SET reason='placeholder',items_seen=(SELECT array_agg(id) FROM channel_inbound_events WHERE gathering_id=$2)
		WHERE id=$1`, decision, card); err != nil {
		t.Fatal(err)
	}
	if got := d.cardsInContext(t, d.adminA)[0].Suggestion; got == nil || !got.ReadsWholeCard || got.Reason != nil {
		t.Fatalf("a suggestion of the whole card = %+v", got)
	}
	if _, err := d.pool.Exec(t.Context(), `INSERT INTO channel_inbound_events(workspace_id,channel_id,external_event_id,state,raw,sender_key,hold_reason,gathering_id,received_at,attempts)
		VALUES($1,$2,'ev-later','held','{}','loopback_user:u1','intake',$3,now(),1)`, d.workspaceA, d.chatA, card); err != nil {
		t.Fatal(err)
	}
	if got := d.cardsInContext(t, d.adminA)[0].Suggestion; got == nil || got.ReadsWholeCard {
		t.Fatalf("a suggestion older than the card's last message = %+v", got)
	}
}

// A page with detail is short: a card carries up to thirty conversations and what was said around it.
func TestAPageOfCardsWithDetailIsShort(t *testing.T) {
	d := newLevelDesk(t)
	for _, from := range strings.Split("a b c d e f g h i j k l", " ") {
		d.heldCard(t, d.workspaceA, d.chatA, from, "message of "+from)
	}
	if got := d.cardsInContext(t, d.adminA); len(got) != 10 {
		t.Fatalf("a page with detail holds %d cards, want 10", len(got))
	}
	for query, want := range map[string]int{"detail=true&limit=11": http.StatusBadRequest, "detail=maybe": http.StatusBadRequest, "limit=11": http.StatusOK} {
		if response := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings?"+query, nil, d.adminA, nil); response.Code != want {
			t.Errorf("%s: %d %s", query, response.Code, response.Body.String())
		}
	}
}

// A token that decides cards without reading messages gets none of what was said around them.
func TestDecidingWithoutMessagesReadHidesWhatWasSaidAroundTheCard(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank")
	d.said(t, d.workspaceA, d.chatA, "staff", "7770001", "HIDDENNAME", "HIDDENTEXT", 3)
	token := issueCustomToken(t, d.api, d.adminA, "decider", "conversations:update").Token
	response := request(t, d.api, http.MethodPost, "/api/v1/intake/gatherings/"+card+"/requeue", nil, token, nil)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "HIDDEN") {
		t.Fatalf("requeue without messages:read: %d %s", response.Code, response.Body.String())
	}
}

// The first message of a new chat has nothing around it: its card still answers a list, which the web app and
// agents read as one.
func TestACardWithNothingSaidAroundItAnswersAnEmptyList(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "the first message here")
	for _, path := range []string{"?detail=true", "/" + card} {
		response := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings"+path, nil, d.adminA, nil)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"context":[]`) {
			t.Errorf("%s: %d %s", path, response.Code, response.Body.String())
		}
	}
}

// The channel's own notice ("we received your request") is no answer of the team: a conversation nobody answered
// shows what its customer wrote, and a mention cut at the end of a long message leaves no raw id.
func TestACandidatesLastMessageIsWhatAPersonWrote(t *testing.T) {
	d := newLevelDesk(t)
	d.heldCard(t, d.workspaceA, d.chatA, "u1", strings.Repeat("p", 270)+" [@2435403143937537556] hi")
	conversation := d.groupConversation(t, d.workspaceA, d.chatA, "Blank labels", "open", 1)
	long := strings.Repeat("a", 185)
	if _, err := d.pool.Exec(t.Context(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,notice_kind,created_at)
		VALUES($1,$2,'incoming',$3,NULL,now()-interval '3 minutes'),($1,$2,'outgoing','We received your request #1','received',now()-interval '2 minutes')`,
		d.workspaceA, conversation, long+" [@2435403143937537556] hi"); err != nil {
		t.Fatal(err)
	}
	got := d.cardsInContext(t, d.adminA)[0]
	if c := got.Candidates[0]; c.MessageCount != 1 || c.LastMessage == nil || c.LastMessage.FromTeam || c.LastMessage.Body != long {
		t.Fatalf("candidate = %+v, last message %+v", c, c.LastMessage)
	}
	if got.Preview != strings.Repeat("p", 270) {
		t.Fatalf("preview = %q", got.Preview)
	}
}

// The team's answer is found however much the group wrote before it.
func TestTheTeamsAnswerIsFoundInABusyGroup(t *testing.T) {
	d := newLevelDesk(t)
	d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank")
	if _, err := d.pool.Exec(t.Context(), `INSERT INTO channel_thread_items(workspace_id,channel_id,thread_id,direction,role,sender_kind,sender_value,sender_name,body,disposition,occurred_at)
		SELECT $1,$2,t.id,'in','customer','loopback_user','u9','Anh','chatter','unresolved',now()+n*interval '1 second' FROM channel_threads t, generate_series(1,250) n
		WHERE t.workspace_id=$1 AND t.channel_id=$2`, d.workspaceA, d.chatA); err != nil {
		t.Fatal(err)
	}
	d.said(t, d.workspaceA, d.chatA, "staff", "7770001", "Tu", "fixed", 10)
	if got := d.cardsInContext(t, d.adminA)[0].TeamReply; got == nil || *got.Name != "Tu" || got.CustomerWroteSince {
		t.Fatalf("team reply = %+v", got)
	}
}

// A card's decisions read like its suggestion: no filler reason, and names in place of mention ids.
func TestACardsDecisionsHoldNoFillerReasonAndNoRawMention(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank")
	decision := d.aiSuggestion(t, d.workspaceA, card, "create", "", "", "substantive", 1)
	if _, err := d.pool.Exec(t.Context(), `UPDATE intake_decisions SET reason='placeholder',subject='[@2435403143937537556] labels' WHERE id=$1`, decision); err != nil {
		t.Fatal(err)
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings/"+card, nil, d.adminA, nil)
	if body := response.Body.String(); response.Code != http.StatusOK || strings.Contains(body, "placeholder") || strings.Contains(body, "2435403143937537556") || !strings.Contains(body, "@someone labels") {
		t.Fatalf("card: %d %s", response.Code, body)
	}
}

// Why AI decided a card by itself names people too, wherever the card is read; text that only looks like the start
// of a mention stays when nothing was cut.
func TestWhyAIDecidedACardHoldsNoRawMention(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "thanks, see [@Tu")
	decision := d.aiSuggestion(t, d.workspaceA, card, "ignore", "", "", "substantive", 1)
	if _, err := d.pool.Exec(t.Context(), `WITH a AS (UPDATE intake_decisions SET applied=true,not_applied_reason=NULL,reason='Thanks [@2435403143937537556] only' WHERE id=$1)
		UPDATE intake_gatherings SET state='ignored',decided_by='ai',decided_at=now(),review_reason=NULL WHERE id=$2`, decision, card); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"?state=ignored", "?state=ignored&detail=true", "/" + card} {
		response := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings"+path, nil, d.adminA, nil)
		if body := response.Body.String(); response.Code != http.StatusOK || strings.Contains(body, "2435403143937537556") || !strings.Contains(body, "Thanks @someone only") ||
			!strings.Contains(body, `"preview":"thanks, see [@Tu"`) {
			t.Errorf("%s: %d %s", path, response.Code, body)
		}
	}
}

// A channel cuts the subject it takes from a message (Zalo at 80 characters), so a mention may lose its end before it
// is stored: no text of a card shows the half of an id, whoever cut it.
func TestASubjectCutInsideAMentionShowsNoRawID(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank again")
	const cut = " [@243540314393"
	target := d.groupConversation(t, d.workspaceA, d.chatA, "Target"+cut, "open", 1)
	runnerUp := d.groupConversation(t, d.workspaceA, d.chatA, "Runner"+cut, "open", 2)
	d.aiSuggestion(t, d.workspaceA, card, "attach", target, runnerUp, "substantive", 1)
	for _, path := range []string{"", "?detail=true", "/" + card} {
		response := request(t, d.api, http.MethodGet, "/api/v1/intake/gatherings"+path, nil, d.adminA, nil)
		if body := response.Body.String(); response.Code != http.StatusOK || strings.Contains(body, "[@") ||
			!strings.Contains(body, `"target_subject":"Target"`) || !strings.Contains(body, `"runner_up_subject":"Runner"`) || path != "" && !strings.Contains(body, `"subject":"Target"`) {
			t.Errorf("%s: %d %s", path, response.Code, body)
		}
	}
}

// What AI reads of a conversation a card may join is what a person last wrote there, never the channel's notice.
func TestAIReadsWhatAPersonLastWroteInACandidate(t *testing.T) {
	d := newLevelDesk(t)
	card := d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank again")
	conversation := d.groupConversation(t, d.workspaceA, d.chatA, "Blank labels", "open", 1)
	if _, err := d.pool.Exec(t.Context(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,notice_kind,created_at)
		VALUES($1,$2,'incoming','it prints nothing',NULL,now()-interval '3 minutes'),($1,$2,'outgoing','We received your request #1','received',now()-interval '2 minutes')`,
		d.workspaceA, conversation); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.New(d.pool).IntakeSnapshotOf(t.Context(), d.workspaceA, card, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Candidates) != 1 || snapshot.Candidates[0].LastMessage != "it prints nothing" {
		t.Fatalf("candidates = %+v", snapshot.Candidates)
	}
}

// A conversation's messages name the people a chat message mentions, as a card does: the card shows them, and so does
// the inbox. An email that happens to hold the same characters is left as it was written.
func TestAConversationsMessagesNameWhoAChatMessageMentions(t *testing.T) {
	d := newLevelDesk(t)
	d.heldCard(t, d.workspaceA, d.chatA, "u1", "the labels are blank again")
	d.said(t, d.workspaceA, d.chatA, "staff", "2435403143937537556", "Tu", "hello", -5)
	chat := d.groupConversation(t, d.workspaceA, d.chatA, "Blank labels", "open", 1)
	mail := queryString(t, d.pool, `WITH c AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Bo','bo@example.com') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,c.id,'By email' FROM c RETURNING id::text`, d.workspaceA)
	const raw = "[@2435403143937537556] please check, or [@9990009]"
	if _, err := d.pool.Exec(t.Context(), `INSERT INTO messages(workspace_id,conversation_id,kind,body) SELECT $1,c,'incoming',$4 FROM unnest(ARRAY[$2,$3]::uuid[]) c`, d.workspaceA, chat, mail, raw); err != nil {
		t.Fatal(err)
	}
	for conversation, want := range map[string]string{chat: "@Tu please check, or @someone", mail: raw} {
		response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.adminA, nil)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"body":"`+want+`"`) {
			t.Errorf("messages: %d %s, want %q", response.Code, response.Body.String(), want)
		}
	}
	if got := queryString(t, d.pool, `SELECT body FROM messages WHERE conversation_id=$1`, chat); got != raw {
		t.Errorf("the stored message became %q", got)
	}
}
