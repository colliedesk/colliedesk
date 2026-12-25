package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Macros (#117, docs/user/saved-replies.md "Macros: actions with a saved reply"): a saved reply with
// actions, applied to a conversation in one step and undone.

type namedTagView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type namedAgentView struct {
	AgentID string  `json:"agent_id"`
	Name    *string `json:"name"`
}

type actionsView struct {
	Status     *string         `json:"status"`
	Priority   *string         `json:"priority"`
	Assignee   json.RawMessage `json:"assignee"`
	AddTags    []namedTagView  `json:"add_tags"`
	RemoveTags []namedTagView  `json:"remove_tags"`
}

type partNoteView struct {
	Part   string `json:"part"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type valueChangeView struct {
	From *string `json:"from"`
	To   *string `json:"to"`
}

type applicationView struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	SavedReply     struct {
		ID    *string `json:"id"`
		Title string  `json:"title"`
	} `json:"saved_reply"`
	ReplyText string  `json:"reply_text"`
	MessageID *string `json:"message_id"`
	Message   *struct {
		ID        string `json:"id"`
		Body      string `json:"body"`
		Kind      string `json:"kind"`
		CreatedAt string `json:"created_at"`
	} `json:"message"`
	Applied struct {
		Status   *valueChangeView `json:"status"`
		Priority *valueChangeView `json:"priority"`
		Assignee *struct {
			From *namedAgentView `json:"from"`
			To   *namedAgentView `json:"to"`
		} `json:"assignee"`
		AddedTags   []namedTagView `json:"added_tags"`
		RemovedTags []namedTagView `json:"removed_tags"`
	} `json:"applied"`
	Skipped   []partNoteView `json:"skipped"`
	AppliedBy *struct {
		Name string `json:"name"`
	} `json:"applied_by"`
	Token *struct {
		Label string `json:"label"`
	} `json:"token"`
	CreatedAt    string         `json:"created_at"`
	UndoneAt     *string        `json:"undone_at"`
	Kept         []partNoteView `json:"kept"`
	Conversation struct {
		Status   string          `json:"status"`
		Priority string          `json:"priority"`
		Assignee *namedAgentView `json:"assignee"`
		Tags     []namedTagView  `json:"tags"`
	} `json:"conversation"`
}

func namedTagList(tags []namedTagView) string {
	names := make([]string, len(tags))
	for index, tag := range tags {
		names[index] = tag.Name
	}
	return strings.Join(names, ",")
}

func notes(items []partNoteView) string {
	parts := make([]string, len(items))
	for index, item := range items {
		parts[index] = item.Part + ":" + item.Name + ":" + item.Reason
	}
	return strings.Join(parts, "|")
}

func applyPath(conversation, reply string) string {
	return "/api/v1/conversations/" + conversation + "/saved-replies/" + reply + "/apply"
}

func applyReply(t *testing.T, api http.Handler, token, conversation, reply string, body any) applicationView {
	t.Helper()
	response := request(t, api, http.MethodPost, applyPath(conversation, reply), body, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", response.Code, response.Body.String())
	}
	var application applicationView
	decode(t, response, &application)
	return application
}

func undoApplication(t *testing.T, api http.Handler, token, id string) applicationView {
	t.Helper()
	response := request(t, api, http.MethodPost, "/api/v1/saved-reply-applications/"+id+"/undo", nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("undo: %d %s", response.Code, response.Body.String())
	}
	var application applicationView
	decode(t, response, &application)
	return application
}

func agentIDByEmail(t *testing.T, d *ratingDesk, email string) string {
	t.Helper()
	return queryString(t, d.pool, `SELECT id::text FROM agents WHERE email=$1`, email)
}

func TestSavedReplyActionsAreSavedWithNamesVersionedAndRestored(t *testing.T) {
	d := newRatingDesk(t)
	billing := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "billing"})
	vip := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "vip"})
	otherTag := create(t, d.api, d.adminB, "/api/v1/tags", map[string]any{"name": "theirs"})
	adminB := agentIDByEmail(t, d, "admin@rating-b.example.com")

	actions := map[string]any{"status": "resolved", "priority": "high", "assignee": "me", "add_tag_ids": []string{billing}, "remove_tag_ids": []string{vip}}
	created := request(t, d.api, http.MethodPost, "/api/v1/saved-replies", map[string]any{"title": "Refund done", "body": "Refunded, {{customer.name}}.", "actions": actions}, d.adminA, nil)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var reply struct {
		ID      string      `json:"id"`
		Actions actionsView `json:"actions"`
	}
	decode(t, created, &reply)
	if a := reply.Actions; a.Status == nil || *a.Status != "resolved" || *a.Priority != "high" || string(a.Assignee) != `"me"` ||
		namedTagList(a.AddTags) != "billing" || namedTagList(a.RemoveTags) != "vip" {
		t.Fatalf("created actions = %+v (assignee %s)", a, a.Assignee)
	}

	// A plain reply answers empty actions.
	plain := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Hello", "body": "Hi."})
	listed := request(t, d.api, http.MethodGet, "/api/v1/saved-replies", nil, d.adminA, nil).Body.String()
	if !strings.Contains(listed, `"id":"`+plain+`","title":"Hello","body":"Hi.","actions":{"status":null,"priority":null,"assignee":null,"add_tags":[],"remove_tags":[]}`) {
		t.Fatalf("a plain reply lists no actions: %s", listed)
	}

	for name, bad := range map[string]map[string]any{
		"spam":               {"status": "spam"},
		"added and removed":  {"add_tag_ids": []string{billing}, "remove_tag_ids": []string{billing}},
		"another workspace":  {"add_tag_ids": []string{otherTag}},
		"teammate elsewhere": {"assignee": map[string]any{"agent_id": adminB}},
		"unknown field":      {"group": "billing"},
		"bad assignee":       {"assignee": "someone"},
	} {
		response := request(t, d.api, http.MethodPost, "/api/v1/saved-replies", map[string]any{"title": "Bad " + name, "body": "x", "actions": bad}, d.adminA, nil)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_request") {
			t.Errorf("%s: %d %s, want 400 invalid_request", name, response.Code, response.Body.String())
		}
	}

	// An edit of the actions alone is a version; clearing them makes it a plain reply again.
	edited := patchReply(t, d.api, d.adminA, reply.ID, map[string]any{"actions": map[string]any{"status": "pending"}})
	if edited.Code != http.StatusOK || !strings.Contains(edited.Body.String(), `"actions":{"status":"pending","priority":null,"assignee":null,"add_tags":[],"remove_tags":[]}`) {
		t.Fatalf("edit actions: %d %s", edited.Code, edited.Body.String())
	}
	cleared := patchReply(t, d.api, d.adminA, reply.ID, map[string]any{"actions": map[string]any{}})
	if cleared.Code != http.StatusOK || !strings.Contains(cleared.Body.String(), `"actions":{"status":null`) {
		t.Fatalf("clear actions: %d %s", cleared.Code, cleared.Body.String())
	}
	versions := request(t, d.api, http.MethodGet, "/api/v1/saved-replies/"+reply.ID+"/versions", nil, d.adminA, nil)
	var history struct {
		Items []struct {
			Version int         `json:"version"`
			Actions actionsView `json:"actions"`
		} `json:"items"`
	}
	decode(t, versions, &history)
	if len(history.Items) != 3 || history.Items[0].Actions.Status != nil || *history.Items[1].Actions.Status != "pending" || namedTagList(history.Items[2].Actions.AddTags) != "billing" {
		t.Fatalf("versions = %+v", history.Items)
	}
	restored := request(t, d.api, http.MethodPost, "/api/v1/saved-replies/"+reply.ID+"/versions/1/restore", map[string]any{"updated_at": seenAt(t, d.api, d.adminA, reply.ID)}, d.adminA, nil)
	if restored.Code != http.StatusOK || !strings.Contains(restored.Body.String(), `"status":"resolved","priority":"high","assignee":"me"`) {
		t.Fatalf("restore version 1: %d %s", restored.Code, restored.Body.String())
	}
}

func TestApplyingASavedReplySendsTheReplyThenAppliesItsActionsAndUndoTakesThemBack(t *testing.T) {
	d := newRatingDesk(t)
	billing := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "billing"})
	conversation := d.answered(t, d.adminA, d.secretA, "Where is my refund?")
	if response := d.setStatus(t, d.adminA, conversation, map[string]any{"status": "open"}); response.Code != http.StatusOK {
		t.Fatalf("open: %d %s", response.Code, response.Body.String())
	}
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Refund sent", "body": "Hi {{customer.name}}, the refund is on its way.\n{{agent.name}}",
		"actions": map[string]any{"status": "resolved", "priority": "urgent", "assignee": "me", "add_tag_ids": []string{billing}}})
	me := agentIDByEmail(t, d, "admin@rating-a.example.com")

	application := applyReply(t, d.api, d.adminA, conversation, reply, map[string]any{"reply": map[string]any{}})
	if application.ReplyText != "Hi Ada Lovelace, the refund is on its way.\nadmin" || application.Message == nil || application.Message.Body != application.ReplyText ||
		application.MessageID == nil || *application.MessageID != application.Message.ID || application.Message.Kind != "outgoing" {
		t.Fatalf("reply sent = %q, message %+v", application.ReplyText, application.Message)
	}
	if a := application.Applied; a.Status == nil || *a.Status.From != "open" || *a.Status.To != "resolved" || *a.Priority.To != "urgent" ||
		a.Assignee == nil || a.Assignee.From != nil || a.Assignee.To.AgentID != me || namedTagList(a.AddedTags) != "billing" || len(application.Skipped) != 0 {
		t.Fatalf("applied = %+v skipped %+v", a, application.Skipped)
	}
	if c := application.Conversation; c.Status != "resolved" || c.Priority != "urgent" || c.Assignee == nil || c.Assignee.AgentID != me || namedTagList(c.Tags) != "billing" {
		t.Fatalf("conversation after = %+v", c)
	}
	if application.SavedReply.Title != "Refund sent" || application.AppliedBy == nil || application.Token != nil || application.UndoneAt != nil {
		t.Fatalf("application = %+v", application)
	}
	// The reply comes first, the status change after it, and the resolve asks for a rating as a person's does.
	order := queryString(t, d.pool, `SELECT ((SELECT created_at FROM messages WHERE id=$2) <= (SELECT max(changed_at) FROM conversation_status_changes WHERE conversation_id=$1))::text`,
		conversation, application.Message.ID)
	if order != "true" {
		t.Fatalf("the status changed before the reply was stored")
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM satisfaction_surveys WHERE conversation_id=$1 AND state='scheduled'`, conversation); got != "1" {
		t.Fatalf("scheduled rating requests = %s, want 1", got)
	}

	undone := undoApplication(t, d.api, d.adminA, application.ID)
	if c := undone.Conversation; c.Status != "open" || c.Priority != "normal" || c.Assignee != nil || len(c.Tags) != 0 || undone.UndoneAt == nil || len(undone.Kept) != 0 {
		t.Fatalf("after undo = %+v kept %+v", c, undone.Kept)
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE id=$1`, application.Message.ID); got != "1" {
		t.Fatal("the undo took the sent reply back")
	}
	d.wait(2 * time.Hour)
	d.sendDue(t)
	if got := queryString(t, d.pool, `SELECT state FROM satisfaction_surveys WHERE conversation_id=$1`, conversation); got != "cancelled" {
		t.Fatalf("rating request after the undo reopened it = %s, want cancelled", got)
	}
	// Undoing again changes nothing.
	again := undoApplication(t, d.api, d.adminA, application.ID)
	if again.UndoneAt == nil || *again.UndoneAt != *undone.UndoneAt {
		t.Fatalf("second undo = %+v", again)
	}

	listed := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/saved-reply-applications", nil, d.adminA, nil)
	var page struct {
		Items []applicationView `json:"items"`
	}
	decode(t, listed, &page)
	if listed.Code != http.StatusOK || len(page.Items) != 1 || page.Items[0].ID != application.ID || page.Items[0].Message != nil || page.Items[0].UndoneAt == nil {
		t.Fatalf("list: %d %s", listed.Code, listed.Body.String())
	}
}

func TestUndoKeepsWhatSomeoneChangedSinceAndApplyingSkipsWhatItCannotSet(t *testing.T) {
	d := newRatingDesk(t)
	billing := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "billing"})
	gone := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "to be deleted"})
	vip := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "vip"})
	agent := agentSession(t, d.api, d.adminA, "ben@rating-a.example.com")
	ben := agentIDByEmail(t, d, "ben@rating-a.example.com")
	conversation := d.answered(t, d.adminA, d.secretA, "Invoice")
	d.setStatus(t, d.adminA, conversation, map[string]any{"status": "pending", "priority": "high"})
	if response := request(t, d.api, http.MethodPut, "/api/v1/conversations/"+conversation+"/tags/"+vip, nil, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("tag vip: %d %s", response.Code, response.Body.String())
	}
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Billing", "body": "We are on it.",
		"actions": map[string]any{"status": "pending", "priority": "low", "assignee": map[string]any{"agent_id": ben}, "add_tag_ids": []string{billing, gone}, "remove_tag_ids": []string{vip}}})
	if response := request(t, d.api, http.MethodDelete, "/api/v1/tags/"+gone, nil, d.adminA, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete tag: %d %s", response.Code, response.Body.String())
	}

	// Only the actions: the status is already pending, the deleted tag is skipped; the rest applies.
	application := applyReply(t, d.api, agent, conversation, reply, nil)
	if application.Message != nil || application.MessageID != nil {
		t.Fatalf("applying without a reply sent one: %+v", application.Message)
	}
	if got := notes(application.Skipped); got != "status:pending:already_set|add_tag:a deleted tag:tag_deleted" {
		t.Fatalf("skipped = %s", got)
	}
	if c := application.Conversation; c.Priority != "low" || c.Assignee == nil || c.Assignee.AgentID != ben || namedTagList(c.Tags) != "billing" {
		t.Fatalf("conversation = %+v", c)
	}

	// Someone sets the priority and takes the tag off meanwhile; the undo keeps the priority and says so.
	d.setStatus(t, d.adminA, conversation, map[string]any{"priority": "urgent"})
	request(t, d.api, http.MethodDelete, "/api/v1/conversations/"+conversation+"/tags/"+billing, nil, d.adminA, nil)
	undone := undoApplication(t, d.api, agent, application.ID)
	if got := notes(undone.Kept); got != "priority:urgent:changed_since" {
		t.Fatalf("kept = %s", got)
	}
	if c := undone.Conversation; c.Priority != "urgent" || c.Assignee != nil || namedTagList(c.Tags) != "vip" || c.Status != "pending" {
		t.Fatalf("after undo = %+v", c)
	}

	// A teammate who can no longer be assigned is skipped.
	if _, err := d.pool.Exec(t.Context(), `UPDATE agents SET deactivated_at=now() WHERE id=$1`, ben); err != nil {
		t.Fatal(err)
	}
	again := applyReply(t, d.api, d.adminA, conversation, reply, map[string]any{})
	if got := notes(again.Skipped); !strings.Contains(got, "assignee:Ben") && !strings.Contains(got, "assignee:ben") {
		t.Fatalf("skipped with a deactivated teammate = %s", got)
	}
	if !strings.Contains(notes(again.Skipped), "agent_unavailable") || again.Conversation.Assignee != nil {
		t.Fatalf("skipped = %s, conversation %+v", notes(again.Skipped), again.Conversation)
	}
}

func TestApplyRecordsAReplyAlreadySentAndRefusesWhatItCannotDo(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Login")
	other := d.answered(t, d.adminA, d.secretA, "Other")
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Solved", "body": "Solved.", "actions": map[string]any{"status": "resolved"}})

	sent := request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "outgoing", "body": "Solved, edited."}, d.adminA, nil)
	var message struct {
		ID string `json:"id"`
	}
	decode(t, sent, &message)
	var noted struct {
		ID string `json:"id"`
	}
	decode(t, request(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/messages", map[string]any{"kind": "note", "body": "Internal."}, d.adminA, nil), &noted)
	note := noted.ID
	application := applyReply(t, d.api, d.adminA, conversation, reply, map[string]any{"message_id": message.ID})
	if application.MessageID == nil || *application.MessageID != message.ID || application.Message != nil || application.Conversation.Status != "resolved" {
		t.Fatalf("recorded reply = %+v", application)
	}

	for name, c := range map[string]struct {
		path string
		body any
		code int
		want string
	}{
		"message of another conversation": {applyPath(other, reply), map[string]any{"message_id": message.ID}, http.StatusNotFound, "not_found"},
		"a note as the reply":             {applyPath(conversation, reply), map[string]any{"message_id": note}, http.StatusUnprocessableEntity, "not_a_reply"},
		"reply and message_id":            {applyPath(other, reply), map[string]any{"message_id": message.ID, "reply": map[string]any{}}, http.StatusBadRequest, "invalid_request"},
		"unknown field":                   {applyPath(other, reply), map[string]any{"status": "closed"}, http.StatusBadRequest, "invalid_request"},
		"no such reply":                   {applyPath(other, "00000000-0000-4000-8000-000000000000"), nil, http.StatusNotFound, "not_found"},
		"no such conversation":            {applyPath("00000000-0000-4000-8000-000000000000", reply), nil, http.StatusNotFound, "not_found"},
	} {
		response := request(t, d.api, http.MethodPost, c.path, c.body, d.adminA, nil)
		if response.Code != c.code || !strings.Contains(response.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want %d %s", name, response.Code, response.Body.String(), c.code, c.want)
		}
	}

	// A reply in the trash is not applied; restored, it is.
	if deleted := request(t, d.api, http.MethodDelete, deletePath(t, d.api, d.adminA, reply), nil, d.adminA, nil); deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
	}
	trashed := request(t, d.api, http.MethodPost, applyPath(other, reply), nil, d.adminA, nil)
	if trashed.Code != http.StatusUnprocessableEntity || !strings.Contains(trashed.Body.String(), "saved_reply_trashed") {
		t.Fatalf("trashed: %d %s", trashed.Code, trashed.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT status FROM conversations WHERE id=$1`, other); got == "resolved" {
		t.Fatal("a trashed reply changed the conversation")
	}
}

func TestApplyWithTheSameKeySendsAndAppliesOnce(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Twice")
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Done", "body": "Done.", "actions": map[string]any{"priority": "high"}})
	send := func() *httptest.ResponseRecorder {
		req := newRequest(t, http.MethodPost, applyPath(conversation, reply), map[string]any{"reply": map[string]any{"body": "Done, Ada."}}, d.adminA, nil)
		req.Header.Set("Idempotency-Key", "apply-once-1")
		return serve(d.api, req)
	}
	first, second := send(), send()
	var one, two applicationView
	decode(t, first, &one)
	decode(t, second, &two)
	if first.Code != http.StatusOK || second.Code != http.StatusOK || one.ID != two.ID || two.Message == nil || one.Message.ID != two.Message.ID {
		t.Fatalf("first %d %s / second %d %s", first.Code, first.Body.String(), second.Code, second.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND body='Done, Ada.'`, conversation); got != "1" {
		t.Fatalf("replies sent = %s, want 1", got)
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM saved_reply_applications WHERE conversation_id=$1`, conversation); got != "1" {
		t.Fatalf("applications = %s, want 1", got)
	}
}

func TestARefusedReplyAppliesNoActions(t *testing.T) {
	f := newLimitsFixture(t, true)
	conversation := f.receiveCopied(t, "Boss <boss@customer.example>")
	reply := create(t, f.api, f.adminA, "/api/v1/saved-replies", map[string]any{"title": "Close", "body": "Closing.", "actions": map[string]any{"status": "closed"}})
	response := request(t, f.api, http.MethodPost, applyPath(conversation, reply), map[string]any{"reply": map[string]any{"cc": []string{"stranger@elsewhere.example"}}}, f.adminA, nil)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), restrictedCode) {
		t.Fatalf("refused reply: %d %s", response.Code, response.Body.String())
	}
	if got := queryString(t, f.pool, `SELECT status FROM conversations WHERE id=$1`, conversation); got == "closed" {
		t.Fatal("a refused reply still closed the conversation")
	}
	if got := queryString(t, f.pool, `SELECT count(*)::text FROM saved_reply_applications WHERE conversation_id=$1`, conversation); got != "0" {
		t.Fatalf("applications after a refused reply = %s", got)
	}
}

func TestSavedReplyApplicationsStayInTheirWorkspace(t *testing.T) {
	d := newRatingDesk(t)
	conversationA := d.answered(t, d.adminA, d.secretA, "A")
	conversationB := d.answered(t, d.adminB, d.secretB, "B")
	replyA := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "A", "body": "A.", "actions": map[string]any{"priority": "high"}})
	replyB := create(t, d.api, d.adminB, "/api/v1/saved-replies", map[string]any{"title": "B", "body": "B.", "actions": map[string]any{"priority": "high"}})
	applicationB := applyReply(t, d.api, d.adminB, conversationB, replyB, nil)

	for name, c := range map[string]struct{ method, path string }{
		"their reply on my conversation": {http.MethodPost, applyPath(conversationA, replyB)},
		"my reply on their conversation": {http.MethodPost, applyPath(conversationB, replyA)},
		"undo their application":         {http.MethodPost, "/api/v1/saved-reply-applications/" + applicationB.ID + "/undo"},
		"list their conversation":        {http.MethodGet, "/api/v1/conversations/" + conversationB + "/saved-reply-applications"},
	} {
		response := request(t, d.api, c.method, c.path, nil, d.adminA, nil)
		if response.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s, want 404", name, response.Code, response.Body.String())
		}
	}
	if got := queryString(t, d.pool, `SELECT priority||'/'||(SELECT count(*) FROM saved_reply_applications WHERE conversation_id=$1)::text FROM conversations WHERE id=$1`, conversationA); got != "normal/0" {
		t.Fatalf("conversation A after the refused calls = %s", got)
	}
	if got := queryString(t, d.pool, `SELECT (undone_at IS NULL)::text FROM saved_reply_applications WHERE id=$1`, applicationB.ID); got != "true" {
		t.Fatal("workspace A undid workspace B's application")
	}
}

func TestAnAgentTokenAppliesWithTheRightPermissionsAndIsNamed(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Token")
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Token reply", "body": "From a token.", "actions": map[string]any{"priority": "low"}})
	noRead := customToken(t, d.api, d.adminA, "No read", "conversations:read", "conversations:update")
	response := request(t, d.api, http.MethodPost, applyPath(conversation, reply), nil, noRead, nil)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "saved_replies:read") {
		t.Fatalf("without saved_replies:read: %d %s", response.Code, response.Body.String())
	}
	noSend := customToken(t, d.api, d.adminA, "No send", "conversations:read", "conversations:update", "saved_replies:read")
	response = request(t, d.api, http.MethodPost, applyPath(conversation, reply), map[string]any{"reply": map[string]any{}}, noSend, nil)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "messages:send") {
		t.Fatalf("a reply without messages:send: %d %s", response.Code, response.Body.String())
	}
	application := applyReply(t, d.api, noSend, conversation, reply, nil)
	if application.Token == nil || application.Token.Label != "No send" || application.Conversation.Priority != "low" {
		t.Fatalf("token application = %+v", application)
	}
	readOnly := customToken(t, d.api, d.adminA, "Read only", "conversations:read")
	if response := request(t, d.api, http.MethodPost, "/api/v1/saved-reply-applications/"+application.ID+"/undo", nil, readOnly, nil); response.Code != http.StatusForbidden {
		t.Fatalf("undo without conversations:update: %d %s", response.Code, response.Body.String())
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/saved-reply-applications", nil, readOnly, nil); response.Code != http.StatusOK {
		t.Fatalf("list with conversations:read: %d %s", response.Code, response.Body.String())
	}
}

// A status that tells the customer (a chat notice, a rating request) is writing to them: applying or
// undoing a macro that sets one needs messages:send, as PATCH /conversations/{id} does.
func TestAMacroStatusThatTellsTheCustomerNeedsMessagesSend(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Tells")
	resolve := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Resolve", "body": "Done.", "actions": map[string]any{"status": "resolved"}})
	drafter := customToken(t, d.api, d.adminA, "Drafter", "conversations:read", "conversations:update", "saved_replies:read")
	for _, body := range []any{nil, map[string]any{}} {
		response := request(t, d.api, http.MethodPost, applyPath(conversation, resolve), body, drafter, nil)
		if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "messages:send") {
			t.Fatalf("apply a resolve that asks for a rating without messages:send: %d %s", response.Code, response.Body.String())
		}
	}
	if got := queryString(t, d.pool, `SELECT status||'/'||(SELECT count(*) FROM satisfaction_surveys WHERE conversation_id=$1)::text||'/'||(SELECT count(*) FROM saved_reply_applications WHERE conversation_id=$1)::text FROM conversations WHERE id=$1`, conversation); got == "" || strings.HasPrefix(got, "resolved") || !strings.HasSuffix(got, "/0/0") {
		t.Fatalf("after the refused apply = %s", got)
	}

	// The undo of a macro that reopened a resolved conversation resolves it again: the same rule.
	d.resolve(t, conversation)
	reopen := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Reopen", "body": "Back.", "actions": map[string]any{"status": "open"}})
	application := applyReply(t, d.api, d.adminA, conversation, reopen, nil)
	if _, err := d.pool.Exec(t.Context(), `DELETE FROM satisfaction_surveys WHERE conversation_id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/saved-reply-applications/"+application.ID+"/undo", nil, drafter, nil)
	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "messages:send") {
		t.Fatalf("undo that resolves without messages:send: %d %s", response.Code, response.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT (undone_at IS NULL)::text FROM saved_reply_applications WHERE id=$1`, application.ID); got != "true" {
		t.Fatal("a refused undo was recorded")
	}
	// A status the customer is not told about needs no more than the route.
	pending := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Pending", "body": "Wait.", "actions": map[string]any{"status": "pending"}})
	if got := applyReply(t, d.api, drafter, conversation, pending, nil); got.Conversation.Status != "pending" {
		t.Fatalf("a quiet status = %+v", got.Conversation)
	}
}

// A macro with a status on a conversation in Spam is refused before its reply is sent.
func TestAMacroOnASpamConversationSendsNothing(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Spammy")
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Close", "body": "Closing.", "actions": map[string]any{"status": "closed"}})
	if response := request(t, d.api, http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": []string{conversation}, "spam": true}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("spam: %d %s", response.Code, response.Body.String())
	}
	messages := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1`, conversation)
	response := request(t, d.api, http.MethodPost, applyPath(conversation, reply), map[string]any{"reply": map[string]any{}}, d.adminA, nil)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "conversation_spam") {
		t.Fatalf("apply on spam: %d %s", response.Code, response.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1`, conversation); got != messages {
		t.Fatalf("messages after a refused apply on spam = %s, want %s", got, messages)
	}
}

// A saved reply whose text is empty once filled in (a variable with no value) is not sent empty: the
// answer says to send reply.body.
func TestAnEmptyFilledInTextAsksForAReplyBody(t *testing.T) {
	d := newRatingDesk(t)
	conversation := d.answered(t, d.adminA, d.secretA, "Nameless")
	if _, err := d.pool.Exec(t.Context(), `UPDATE contacts SET name='' WHERE id=(SELECT contact_id FROM conversations WHERE id=$1)`, conversation); err != nil {
		t.Fatal(err)
	}
	reply := create(t, d.api, d.adminA, "/api/v1/saved-replies", map[string]any{"title": "Name", "body": "{{customer.name}}", "actions": map[string]any{"priority": "high"}})
	response := request(t, d.api, http.MethodPost, applyPath(conversation, reply), map[string]any{"reply": map[string]any{}}, d.adminA, nil)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "reply.body") {
		t.Fatalf("empty filled-in text: %d %s", response.Code, response.Body.String())
	}
	if got := queryString(t, d.pool, `SELECT priority FROM conversations WHERE id=$1`, conversation); got != "normal" {
		t.Fatalf("priority after the refusal = %s", got)
	}
}
