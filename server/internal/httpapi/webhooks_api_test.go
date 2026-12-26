package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoclose"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

// eventTap reads what a workspace's webhooks have been given to send, as the changes happen.
type eventTap struct {
	t         *testing.T
	pool      *pgxpool.Pool
	workspace string
	names     map[string]string // agent id -> the name the test calls it
}

var allWebhookEvents = []string{"conversation.created", "conversation.assigned", "conversation.status_changed", "conversation.customer_replied"}

// tapEvents adds a webhook that picks every event, straight in the database: the tests of the
// events need no receiver.
func tapEvents(t *testing.T, pool *pgxpool.Pool, workspace string) eventTap {
	t.Helper()
	tap := eventTap{t: t, pool: pool, workspace: workspace, names: map[string]string{}}
	tap.add("tap", allWebhookEvents)
	return tap
}

func (tap eventTap) add(name string, events []string) string {
	tap.t.Helper()
	var id string
	if err := tap.pool.QueryRow(context.Background(), `INSERT INTO webhooks(workspace_id,name,url,events,sealed_secret,sealed_key_id)
		VALUES($1,$2,'https://hooks.example.com/x',$3,'\x00','test') RETURNING id::text`, tap.workspace, name, events).Scan(&id); err != nil {
		tap.t.Fatalf("add webhook %s: %v", name, err)
	}
	return id
}

// take returns and forgets what was queued, oldest first, one line each:
// "conversation.status_changed open>resolved by=agent".
func (tap eventTap) take() []string {
	tap.t.Helper()
	rows, err := tap.pool.Query(context.Background(), `WITH gone AS (DELETE FROM webhook_deliveries WHERE workspace_id=$1
			RETURNING type,changes,message_id,occurred_at,id)
		SELECT type,coalesce(changes::text,''),message_id IS NOT NULL FROM gone ORDER BY occurred_at,type`, tap.workspace)
	if err != nil {
		tap.t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var kind, changes string
		var hasMessage bool
		if err := rows.Scan(&kind, &changes, &hasMessage); err != nil {
			tap.t.Fatal(err)
		}
		line := strings.TrimPrefix(kind, "conversation.")
		var detail struct {
			Status   *struct{ From, To, By string } `json:"status"`
			Assignee *struct{ From, To *string }    `json:"assignee"`
		}
		if changes != "" {
			if err := json.Unmarshal([]byte(changes), &detail); err != nil {
				tap.t.Fatal(err)
			}
		}
		if detail.Status != nil {
			line += fmt.Sprintf(" %s>%s by=%s", detail.Status.From, detail.Status.To, detail.Status.By)
		}
		if detail.Assignee != nil {
			line += " " + tap.who(detail.Assignee.From) + ">" + tap.who(detail.Assignee.To)
		}
		if hasMessage != (kind == "conversation.customer_replied") {
			tap.t.Errorf("%s: message id set = %v", kind, hasMessage)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		tap.t.Fatal(err)
	}
	return lines
}

func (tap eventTap) who(id *string) string {
	if id == nil {
		return "nobody"
	}
	if name, ok := tap.names[*id]; ok {
		return name
	}
	return *id
}

// want asserts the events queued since the last look. Events of one change are compared as a set:
// their rows may share a clock reading.
func (tap eventTap) want(step string, expected ...string) {
	tap.t.Helper()
	got := tap.take()
	slices.Sort(got)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		tap.t.Errorf("%s: events = %q, want %q", step, got, expected)
	}
}

func okRequest(t *testing.T, api http.Handler, method, path string, body any, token string) {
	t.Helper()
	response := request(t, api, method, path, body, token, nil)
	if response.Code >= 300 {
		t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body.String())
	}
}

// Every way a conversation is opened, assigned, moved to another status or answered by its customer
// is queued for the workspace's webhooks, with what changed. The triggers catch paths nothing here
// names, so this walks the ones the product has.
func TestEachWebhookEventIsSentOnceWithWhatChanged(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Hook Desk", "admin@hooks.example.com")
	workspace := workspaceID(t, api, admin)
	ana := joinAsAgent(t, api, admin, "ana@hooks.example.com")
	ben := joinAsAgent(t, api, admin, "ben@hooks.example.com")
	anaID, benID := agentID(t, api, ana), agentID(t, api, ben)
	secret := connectEmail(t, api, admin, "support@hooks.example.com")
	tap := tapEvents(t, pool, workspace)
	tap.names[anaID], tap.names[benID] = "ana", "ben"

	send := func(id, from, subject, inReplyTo string) string {
		headers := []string{"From: " + from, "To: support@hooks.example.com", "Subject: " + subject}
		if inReplyTo != "" {
			headers = append(headers, "In-Reply-To: <"+inReplyTo+"@customer.example>")
		}
		return mailIn(t, api, secret, id, headers, "Hello.")
	}
	patch := func(id string, body map[string]any) {
		okRequest(t, api, http.MethodPatch, "/api/v1/conversations/"+id, body, admin)
	}

	first := send("h-1", "kim@customer.example", "Invoice", "")
	tap.want("mail opens", "created")
	send("h-2", "kim@customer.example", "Re: Invoice", "h-1")
	tap.want("customer writes again", "customer_replied")
	patch(first, map[string]any{"status": "resolved"})
	tap.want("resolved by the team", "status_changed open>resolved by=agent")
	send("h-3", "kim@customer.example", "Re: Invoice", "h-1")
	tap.want("customer reopens", "status_changed resolved>open by=customer", "customer_replied")
	patch(first, map[string]any{"assignee_id": anaID})
	tap.want("assigned", "assigned nobody>ana")
	patch(first, map[string]any{"assignee_id": benID, "priority": "high"})
	tap.want("reassigned", "assigned ana>ben")
	patch(first, map[string]any{"assignee_id": nil})
	tap.want("unassigned", "assigned ben>nobody")
	patch(first, map[string]any{"status": "open", "priority": "low"})
	tap.want("same status")

	token := issueToken(t, api, admin, "agent", "send").Token
	okRequest(t, api, http.MethodPatch, "/api/v1/conversations/"+first, map[string]any{"status": "pending", "notify": false}, token)
	tap.want("an agent token changes the status", "status_changed open>pending by=token")

	second := send("h-4", "lee@customer.example", "Refund", "")
	tap.want("second mail", "created")
	okRequest(t, api, http.MethodPatch, bulkPath, map[string]any{"ids": []string{first, second}, "changes": map[string]any{"status": "resolved"}}, admin)
	tap.want("bulk status", "status_changed pending>resolved by=agent", "status_changed open>resolved by=agent")
	okRequest(t, api, http.MethodPatch, bulkPath, map[string]any{"ids": []string{first, second}, "changes": map[string]any{"assignee_id": anaID}}, admin)
	tap.want("bulk assign", "assigned nobody>ana", "assigned nobody>ana")

	// Started by the team: only created; the team's own words are no reply of a customer.
	contact := create(t, api, admin, "/api/v1/contacts", map[string]any{"name": "Olive", "email": "olive@customer.example"})
	outbound := create(t, api, admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "We write first", "body": "Hi Olive."})
	tap.want("team starts one", "created")
	okRequest(t, api, http.MethodPost, "/api/v1/conversations/"+outbound+"/messages", map[string]any{"kind": "note", "body": "Note."}, admin)
	okRequest(t, api, http.MethodPost, "/api/v1/conversations/"+outbound+"/messages", map[string]any{"kind": "outgoing", "body": "Still there?"}, admin)
	tap.want("a note and a reply of the team")

	form := addWebForm(t, api, admin, "Contact form", []string{})
	if response := postForm(api, "/api/v1/public/web-forms/"+form.ID, `{"email":"visitor@example.com","message":"Hi"}`, ""); response.Code != http.StatusAccepted {
		t.Fatalf("submit form: %d", response.Code)
	}
	tap.want("web form", "created")

	// A rule routes as the conversation opens: opened, then routed.
	rule := addRule(t, api, admin, map[string]any{"name": "Route", "conditions": []map[string]any{{"field": "subject", "value": "routed"}},
		"actions": map[string]any{"assignee_id": benID, "status": "pending"}})
	routed := send("h-5", "max@customer.example", "Routed please", "")
	tap.want("a rule routes", "created", "assigned nobody>ben", "status_changed open>pending by=rule")
	okRequest(t, api, http.MethodDelete, "/api/v1/rules/"+rule.ID, nil, admin)

	// Splitting a message into a new conversation opens one; it replies to nothing.
	send("h-6", "max@customer.example", "Re: Routed please", "h-5")
	tap.take()
	messages := timeline(t, api, admin, routed)
	last := messages[len(messages)-1].ID
	okRequest(t, api, http.MethodPost, "/api/v1/conversations/"+routed+"/messages/move",
		map[string]any{"message_ids": []string{last}, "to": map[string]any{"new": map[string]any{"subject": "Split off"}}}, admin)
	tap.want("split", "created")

	// A saved reply's actions.
	macro := create(t, api, admin, "/api/v1/saved-replies", map[string]any{"title": "Close it", "body": "Done.", "actions": map[string]any{"status": "closed", "assignee": "me"}})
	okRequest(t, api, http.MethodPost, "/api/v1/conversations/"+second+"/saved-replies/"+macro+"/apply", map[string]any{}, admin)
	got := tap.take()
	if !slices.Contains(got, "status_changed resolved>closed by=agent") {
		t.Errorf("saved reply actions: events = %q", got)
	}

	// The channel assigns every new conversation: opened and assigned at once.
	items, _ := listChannels(t, api, admin)
	email := channelOf(t, items, "email")
	okRequest(t, api, http.MethodPatch, "/api/v1/channels/"+email.ID, map[string]any{"settings": map[string]any{"default_assignee_id": anaID}}, admin)
	send("h-7", "noa@customer.example", "Default", "")
	tap.want("a channel's default assignee", "created", "assigned nobody>ana")

	// A group takes someone who does not work in it off the conversation (#442): the webhooks hear
	// that it has nobody, however it was moved.
	billing := create(t, api, admin, "/api/v1/groups", map[string]any{"name": "Billing", "agent_ids": []string{anaID}})
	for _, id := range []string{first, second, routed} {
		patch(id, map[string]any{"status": "open", "assignee_id": benID})
	}
	tap.take()
	patch(first, map[string]any{"group_id": billing})
	tap.want("moved into a group", "assigned ben>nobody")
	okRequest(t, api, http.MethodPatch, bulkPath, map[string]any{"ids": []string{second, routed}, "changes": map[string]any{"group_id": billing}}, admin)
	tap.want("bulk moved into a group", "assigned ben>nobody", "assigned ben>nobody")
	okRequest(t, api, http.MethodPatch, "/api/v1/channels/"+email.ID, map[string]any{"settings": map[string]any{"default_assignee_id": benID}}, admin)
	queue := addRule(t, api, admin, map[string]any{"name": "Queue", "conditions": []map[string]any{{"field": "subject", "value": "queue me"}},
		"actions": map[string]any{"group_id": billing}})
	send("h-8", "oto@customer.example", "Queue me", "")
	tap.want("a rule moves into a group", "created", "assigned nobody>ben", "assigned ben>nobody")
	okRequest(t, api, http.MethodDelete, "/api/v1/rules/"+queue.ID, nil, admin)
	okRequest(t, api, http.MethodPatch, "/api/v1/channels/"+email.ID, map[string]any{"settings": map[string]any{"default_assignee_id": anaID}}, admin)

	// Deactivating someone moves their conversations.
	patch(second, map[string]any{"assignee_id": anaID, "status": "open"})
	tap.take()
	okRequest(t, api, http.MethodPatch, "/api/v1/agents/"+anaID, map[string]any{"active": false, "reassign_to": benID}, admin)
	moved := tap.take()
	if !slices.Contains(moved, "assigned ana>ben") {
		t.Errorf("deactivation: events = %q", moved)
	}
}

// Only what a webhook picked, and only while it is on; webhooks of one workspace share the event's
// id.
func TestAWebhookGetsWhatItPickedWhileItIsOn(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Pick Desk", "admin@pick.example.com")
	workspace := workspaceID(t, api, admin)
	other := createSession(t, api, service, "Other Desk", "admin@pick-other.example.com")
	secret := connectEmail(t, api, admin, "support@pick.example.com")
	tap := eventTap{t: t, pool: pool, workspace: workspace, names: map[string]string{}}
	statusOnly := tap.add("status only", []string{"conversation.status_changed"})
	everything := tap.add("everything", allWebhookEvents)
	off := tap.add("off", allWebhookEvents)
	if _, err := pool.Exec(context.Background(), `UPDATE webhooks SET enabled=false,off_reason='person',off_at=now() WHERE id=$1`, off); err != nil {
		t.Fatal(err)
	}
	theirs := eventTap{t: t, pool: pool, workspace: workspaceID(t, api, other), names: map[string]string{}}
	theirs.add("theirs", allWebhookEvents)

	opened := mailIn(t, api, secret, "p-1", []string{"From: kim@customer.example", "Subject: Hello"}, "Hi.")
	okRequest(t, api, http.MethodPatch, "/api/v1/conversations/"+opened, map[string]any{"status": "resolved"}, admin)

	var got string
	if err := pool.QueryRow(context.Background(), `SELECT string_agg(w.name||':'||d.type, ',' ORDER BY w.name,d.type) FROM webhook_deliveries d
		JOIN webhooks w ON w.id=d.webhook_id WHERE d.workspace_id=$1`, workspace).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "everything:conversation.created,everything:conversation.status_changed,status only:conversation.status_changed"
	if got != want {
		t.Errorf("queued = %s, want %s", got, want)
	}
	var shared bool
	if err := pool.QueryRow(context.Background(), `SELECT count(DISTINCT event_id)=1 FROM webhook_deliveries WHERE webhook_id IN ($1,$2)
		AND type='conversation.status_changed'`, statusOnly, everything).Scan(&shared); err != nil {
		t.Fatal(err)
	}
	if !shared {
		t.Error("the two webhooks got different event ids for one change")
	}
	theirs.want("another workspace")
}

// A conversation that opens with a customer message has one event; a rule that assigns it at once
// adds a second.
func TestAConversationOpenedByARuleSendsCreatedAndAssigned(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Rule Hook Desk", "admin@rule-hook.example.com")
	ben := joinAsAgent(t, api, admin, "ben@rule-hook.example.com")
	benID := agentID(t, api, ben)
	secret := connectEmail(t, api, admin, "support@rule-hook.example.com")
	tap := tapEvents(t, pool, workspaceID(t, api, admin))
	tap.names[benID] = "ben"
	addRule(t, api, admin, map[string]any{"name": "To Ben", "conditions": []map[string]any{{"field": "subject", "value": "bill"}},
		"actions": map[string]any{"assignee_id": benID}})
	mailIn(t, api, secret, "rh-1", []string{"From: kim@customer.example", "Subject: My bill"}, "Please.")
	tap.want("rule assigns as it opens", "created", "assigned nobody>ben")
}

// The mail that opens a conversation is not "the customer replied".
func TestTheFirstMessageIsNotAReply(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "First Desk", "admin@first.example.com")
	secret := connectEmail(t, api, admin, "support@first.example.com")
	tap := tapEvents(t, pool, workspaceID(t, api, admin))
	opened := mailIn(t, api, secret, "f-1", []string{"From: kim@customer.example", "Subject: Hello"}, "Hi.")
	tap.want("first mail", "created")
	mailIn(t, api, secret, "f-2", []string{"From: kim@customer.example", "Subject: Re: Hello", "In-Reply-To: <f-1@customer.example>"}, "Again.")
	tap.want("second mail", "customer_replied")
	_ = opened
}

// In Spam nothing is announced but the move into it; a conversation that started there is announced
// as new when a person rescues it, and one that was moved there later only as a status change.
func TestSpamSendsOnlyStatusChangesAndCreatedOnceRescued(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Spam Hook Desk", "admin@spam-hook.example.com")
	ben := joinAsAgent(t, api, admin, "ben@spam-hook.example.com")
	benID := agentID(t, api, ben)
	secret := connectEmail(t, api, admin, "support@spam-hook.example.com")
	tap := tapEvents(t, pool, workspaceID(t, api, admin))
	tap.names[benID] = "ben"
	spam := func(from, id, subject string) string {
		return *inboundOK(t, api, secret, mail([]string{"From: " + from, "To: support@spam-hook.example.com", "Subject: " + subject,
			"Message-ID: <" + id + "@sender.example>"}, "Body.")).ConversationID
	}

	first := spam("pills@sender.example", "s-1", "Cheap pills")
	tap.want("opened as usual", "created")
	markSpam(t, api, admin, true, first)
	tap.want("moved to spam", "status_changed open>spam by=agent")

	// The sender's next mail starts in Spam: nothing is sent about it.
	born := spam("pills@sender.example", "s-2", "More pills")
	tap.want("born in spam")
	mailIn(t, api, secret, "s-3", []string{"From: pills@sender.example", "Subject: Re: More pills", "In-Reply-To: <s-2@sender.example>"}, "Buy.")
	tap.want("a reply in spam")
	okRequest(t, api, http.MethodPatch, "/api/v1/conversations/"+born, map[string]any{"assignee_id": benID}, admin)
	tap.want("assigned in spam")

	markSpam(t, api, admin, false, born)
	tap.want("rescued from where it started", "created", "assigned nobody>ben")
	markSpam(t, api, admin, false, first)
	tap.want("not spam after all", "status_changed spam>open by=agent")

	markSpam(t, api, admin, true, born)
	tap.take()
	markSpam(t, api, admin, false, born)
	tap.want("rescued a second time", "status_changed spam>open by=agent")
}

// Auto-close changes a status with no one behind it.
func TestAnAutoCloseSendsAStatusChange(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Close Desk", "admin@close-hook.example.com")
	secret := connectEmail(t, api, admin, "support@close-hook.example.com")
	items, _ := listChannels(t, api, admin)
	email := channelOf(t, items, "email")
	okRequest(t, api, http.MethodPatch, "/api/v1/channels/"+email.ID, map[string]any{"settings": map[string]any{"auto_close_hours": 1}}, admin)
	opened := mailIn(t, api, secret, "ac-1", []string{"From: kim@customer.example", "Subject: Hello"}, "Hi.")
	okRequest(t, api, http.MethodPatch, "/api/v1/conversations/"+opened, map[string]any{"status": "resolved"}, admin)
	tap := tapEvents(t, pool, workspaceID(t, api, admin))
	closed, err := autoclose.Worker{Store: api.(*httpapi.Server).Store()}.RunOnce(context.Background(), time.Now().Add(48*time.Hour))
	if err != nil || closed != 1 {
		t.Fatalf("auto close = %d, %v", closed, err)
	}
	tap.want("auto close", "status_changed resolved>closed by=auto_close")
}

// The "no" of a help center article that leaves a word opens a conversation like any other.
func TestArticleFeedbackSendsCreated(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Feedback Hooks", "admin@feedback-hooks.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Main answers", true)
	kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Main answers", "locale": "en", "feedback_conversations": true},
		admin, http.StatusOK, nil)
	guides := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	jam := kbArticle(t, api, admin, map[string]any{"collection_id": guides.ID, "title": "Clear a paper jam", "status": "published", "body_md": "Open tray two."})
	tap := tapEvents(t, pool, workspaceID(t, api, admin))
	page := fmt.Sprintf("/help/%s/a/%d-%s", slug, jam.Number, jam.Slug)
	form := url.Values{"helpful": {"no"}, "missing": {"A step is missing"}, "email": {"reader@feedback.example"}}
	wantSeeOther(t, postVote(helpCenterSite(api), page+"/vote", form, testOrigin, "198.51.100.61"), page+"?voted=sent#helpful")
	tap.want("article feedback", "created")
}

// A problem report opens a conversation on the support desk, whose webhooks hear of it.
func TestAProblemReportSendsCreatedToTheSupportDesk(t *testing.T) {
	f := newReportFixture(t, nil)
	pool := f.pool
	tap := tapEvents(t, pool, workspaceID(t, f.api, f.support))
	okRequest(t, f.api, http.MethodPost, reportPath, goodReport(), f.customer)
	tap.want("problem report", "created")
}
