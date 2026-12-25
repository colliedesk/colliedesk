package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The customer's one-tap answer under a reply AI sent by itself (#281): /f/<token>.

// sentByAI has AI send a reply by itself on a new conversation of A and returns the conversation, the
// draft and the link's token.
func (d draftDesk) sentByAI(t *testing.T) (string, string, string) {
	t.Helper()
	conversation, draft := d.heldDraft(t)
	d.dueNow(t, draft.ID)
	d.sendDue(t)
	if row := d.autoSendOf(t, draft.ID); row.Outcome == nil || *row.Outcome != "auto_sent" {
		t.Fatalf("AI did not send: %+v", row)
	}
	token, err := d.api.(*httpapi.Server).Store().AutoAnswerFeedbackToken(context.Background(), d.workspaceA, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	return conversation, draft.ID, token
}

func feedbackGet(t *testing.T, api http.Handler, token, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/f/"+token+query, nil)
	req.Header.Set("Accept-Language", "de-DE,de;q=0.9")
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	return response
}

func feedbackPost(t *testing.T, api http.Handler, token, verdict string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/f/"+token, strings.NewReader(url.Values{"v": {verdict}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	return response
}

type feedbackState struct {
	Verdict, ChangedFrom, Resolution *string
	Unassigned                       bool
}

func (d draftDesk) feedbackOf(t *testing.T, draftID string) feedbackState {
	t.Helper()
	var f feedbackState
	if err := d.pool.QueryRow(context.Background(), `SELECT f.verdict,f.changed_from,f.unassigned,(SELECT kind FROM ai_auto_answer_resolutions r WHERE r.draft_id=f.draft_id)
		FROM ai_auto_answer_feedback f WHERE f.draft_id=$1`, draftID).Scan(&f.Verdict, &f.ChangedFrom, &f.Unassigned, &f.Resolution); err != nil {
		t.Fatal(err)
	}
	return f
}

// Opening the page records nothing (a link checker opens links too); "It didn't" hands the conversation to a
// person: open, unassigned, a line on the timeline, its article started over, never a confirmed
// resolution, and final.
func TestItDidntHandsTheConversationToAPersonAndIsNeverAConfirmedResolution(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	conversation, draftID, token := d.sentByAI(t)
	if len(token) > 24 {
		t.Fatalf("token %q is longer than 24 characters", token)
	}
	agent := queryString(t, d.pool, `SELECT id::text FROM agents WHERE workspace_id=$1 LIMIT 1`, d.workspaceA)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"assignee_id": agent}, d.adminA, http.StatusOK, nil)

	page := feedbackGet(t, d.api, token, "?v=didnt")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "Did our answer help?") || !strings.Contains(body, "Printer jam") ||
		strings.Index(body, `value="didnt" autofocus`) < 0 || strings.Index(body, `value="didnt"`) > strings.Index(body, `value="helped"`) {
		t.Fatalf("page = %d %s", page.Code, body)
	}
	if got := page.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("CSP = %q", got)
	}
	if f := d.feedbackOf(t, draftID); f.Verdict != nil {
		t.Fatalf("opening the page recorded %+v", f)
	}

	response := feedbackPost(t, d.api, token, "didnt")
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/f/"+token+"?done=1" {
		t.Fatalf("post = %d %s", response.Code, response.Header().Get("Location"))
	}
	done := feedbackGet(t, d.api, token, "?done=1").Body.String()
	if !strings.Contains(done, "A person will reply") || !strings.Contains(done, "We passed your question to Draft Desk A") {
		t.Fatalf("after didnt = %s", done)
	}
	if again := feedbackGet(t, d.api, token, "?v=helped").Body.String(); !strings.Contains(again, "You already asked for a person") {
		t.Fatalf("reopened page = %s", again)
	}
	var status, assignee, cause string
	if err := d.pool.QueryRow(context.Background(), `SELECT status,COALESCE(assignee_id::text,''),
			(SELECT cause FROM conversation_status_changes h WHERE h.conversation_id=c.id ORDER BY changed_at DESC,id DESC LIMIT 1)
		FROM conversations c WHERE id=$1`, conversation).Scan(&status, &assignee, &cause); err != nil {
		t.Fatal(err)
	}
	if status != "open" || assignee != "" || cause != "customer_feedback" {
		t.Fatalf("conversation: %s, assignee %q, cause %s", status, assignee, cause)
	}
	if f := d.feedbackOf(t, draftID); f.Verdict == nil || *f.Verdict != "didnt" || !f.Unassigned || f.Resolution != nil {
		t.Fatalf("feedback = %+v", f)
	}
	// It is final: "This helped" afterwards changes nothing.
	feedbackPost(t, d.api, token, "helped")
	if f := d.feedbackOf(t, draftID); *f.Verdict != "didnt" || f.Resolution != nil {
		t.Fatalf("after helped = %+v", f)
	}
	// The reply is wrong for its article's gate.
	var readiness store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &readiness)
	if a := articleGate(readiness, d.articleA); a.Gate != store.GateClosed || a.SentAsWritten != 0 || a.SinceReason == nil || *a.SinceReason != "didnt" {
		t.Fatalf("article after it didn't = %+v", a)
	}
	// The timeline and the list say so, by name.
	var messages struct {
		Items []struct {
			AutoAnswer *struct {
				Feedback           *string `json:"feedback"`
				FeedbackUnassigned bool    `json:"feedback_unassigned"`
			} `json:"auto_answer"`
		} `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/conversations/"+conversation+"/messages", nil, d.adminA, nil), &messages)
	found := false
	for _, m := range messages.Items {
		found = found || (m.AutoAnswer != nil && m.AutoAnswer.Feedback != nil && *m.AutoAnswer.Feedback == "didnt" && m.AutoAnswer.FeedbackUnassigned)
	}
	if !found {
		t.Fatal("the timeline does not say the customer asked for a person")
	}
	var list struct {
		Items []store.AutoAnswerFeedbackItem `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/auto-answer/feedback?verdict=didnt", nil, d.adminA, nil), &list)
	if len(list.Items) != 1 || list.Items[0].Subject != "Printer jam" || list.Items[0].ContactName != "Ada Lovelace" || len(list.Items[0].Articles) != 1 {
		t.Fatalf("feedback list = %+v", list.Items)
	}
}

// "This helped" confirms the resolution once and is no label; within 7 days it can turn into "It didn't",
// which takes the resolution back.
func TestConfirmedResolutionIsCountedOnceAndNeverAfterItDidnt(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	_, draftID, token := d.sentByAI(t)
	feedbackPost(t, d.api, token, "helped")
	feedbackPost(t, d.api, token, "helped")
	if f := d.feedbackOf(t, draftID); f.Verdict == nil || *f.Verdict != "helped" || f.Resolution == nil || *f.Resolution != "helped" {
		t.Fatalf("after helped = %+v", f)
	}
	if page := feedbackGet(t, d.api, token, "").Body.String(); !strings.Contains(page, "Thanks for letting us know") || !strings.Contains(page, "Actually, I still need a person") {
		t.Fatalf("thanks page = %s", page)
	}
	var readiness store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &readiness)
	if a := articleGate(readiness, d.articleA); a.SentAsWritten != 300 || a.Gate != store.GateOpen {
		t.Fatalf("This helped counted for the article: %+v", a)
	}
	runResultsWorker(t, d.pool)
	var page struct {
		Current struct {
			Windows map[string]struct {
				AI struct {
					AutoAnswer struct {
						Confirmed, Helped, Didnt int
						Cost                     *int64 `json:"cost_per_resolution_micro_usd"`
					} `json:"auto_answer"`
				} `json:"ai"`
			} `json:"windows"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
	if a := page.Current.Windows["7d"].AI.AutoAnswer; a.Confirmed != 1 || a.Helped != 1 || a.Didnt != 0 {
		t.Fatalf("results after helped = %+v", a)
	}
	feedbackPost(t, d.api, token, "didnt")
	if f := d.feedbackOf(t, draftID); *f.Verdict != "didnt" || f.ChangedFrom == nil || *f.ChangedFrom != "helped" || f.Resolution != nil {
		t.Fatalf("after changing to didnt = %+v", f)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE results_state SET computed_at=NULL WHERE workspace_id=$1`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	runResultsWorker(t, d.pool)
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
	if a := page.Current.Windows["7d"].AI.AutoAnswer; a.Confirmed != 0 || a.Didnt != 1 || a.Cost != nil {
		t.Fatalf("results after it didn't = %+v", a)
	}
}

// A link that no longer works (unknown, expired, or made with a replaced secret) answers one page that names
// no workspace, in the reader's language; workspace B never reads A's answers.
func TestFeedbackTokenOfWorkspaceBNeverTouchesWorkspaceA(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	_, draftID, token := d.sentByAI(t)
	unknown := feedbackGet(t, d.api, "not-a-real-token-at-all", "")
	if unknown.Code != http.StatusNotFound || !strings.Contains(unknown.Body.String(), "Dieser Link funktioniert nicht mehr") || strings.Contains(unknown.Body.String(), "Draft Desk") {
		t.Fatalf("unknown = %d %s", unknown.Code, unknown.Body.String())
	}
	if post := feedbackPost(t, d.api, "not-a-real-token-at-all", "didnt"); post.Code != http.StatusNotFound {
		t.Fatalf("post unknown = %d", post.Code)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_auto_answer_feedback SET expires_at=now()-interval '1 second' WHERE draft_id=$1`, draftID); err != nil {
		t.Fatal(err)
	}
	expired := feedbackGet(t, d.api, token, "")
	if expired.Code != http.StatusNotFound || expired.Body.String() != unknown.Body.String() {
		t.Fatalf("expired = %d %s", expired.Code, expired.Body.String())
	}
	if post := feedbackPost(t, d.api, token, "didnt"); post.Code != http.StatusNotFound || d.feedbackOf(t, draftID).Verdict != nil {
		t.Fatalf("an expired link recorded: %d", post.Code)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_auto_answer_feedback SET expires_at=now()+interval '1 day' WHERE draft_id=$1`, draftID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE server_secrets SET value=decode(md5(random()::text)||md5(random()::text),'hex') WHERE name='auto_answer_feedback'`); err != nil {
		t.Fatal(err)
	}
	if rotated := feedbackGet(t, d.api, token, ""); rotated.Code != http.StatusNotFound {
		t.Fatalf("a rotated secret's link = %d", rotated.Code)
	}
	var list struct {
		Items []store.AutoAnswerFeedbackItem `json:"items"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/auto-answer/feedback", nil, d.adminB, nil), &list)
	if len(list.Items) != 0 {
		t.Fatalf("B lists A's answers: %+v", list.Items)
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/auto-answer/feedback?verdict=maybe", nil, d.adminA, nil), http.StatusBadRequest, "invalid_request")
}

// Seven quiet days after AI's reply, with no reply of the team, resolve the conversation and confirm the
// resolution; Reopen is the way back; the customer writing meanwhile keeps it for the team.
func TestSilentResolveCanBeReopened(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	quiet, quietDraft, _ := d.sentByAI(t)
	wrote, wroteDraft, _ := d.sentByAI(t)
	// Both answered 8 days ago; then the customer of one wrote again.
	for _, c := range [][2]string{{quiet, quietDraft}, {wrote, wroteDraft}} {
		if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET decided_at=decided_at-interval '8 days' WHERE id=$1`, c[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := d.pool.Exec(context.Background(), `UPDATE messages SET created_at=created_at-interval '8 days' WHERE conversation_id=$1`, c[0]); err != nil {
			t.Fatal(err)
		}
	}
	d.alignedEmail(t, d.workspaceA, wrote, "Still jams.", nil)
	if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET status='pending' WHERE id=$1`, wrote); err != nil {
		t.Fatal(err)
	}
	count, err := d.api.(*httpapi.Server).Store().ResolveQuietAutoAnswers(context.Background(), time.Now())
	if err != nil || count != 1 {
		t.Fatalf("resolved %d, %v; %s", count, err, queryString(t, d.pool, `SELECT string_agg(m.kind||' '||m.created_at::text||' '||(m.id=d.sent_message_id)::text||' '||d.decided_at::text||' '||c.status,' | ')
			FROM ai_drafts d JOIN conversations c ON c.id=d.conversation_id JOIN messages m ON m.conversation_id=c.id WHERE d.id=$1`, quietDraft))
	}
	if status := queryString(t, d.pool, `SELECT status FROM conversations WHERE id=$1`, quiet); status != "resolved" {
		t.Fatalf("quiet conversation is %s", status)
	}
	if cause := queryString(t, d.pool, `SELECT cause FROM conversation_status_changes WHERE conversation_id=$1 ORDER BY changed_at DESC,id DESC LIMIT 1`, quiet); cause != "auto_answer_silent" {
		t.Fatalf("cause %s", cause)
	}
	if f := d.feedbackOf(t, quietDraft); f.Resolution == nil || *f.Resolution != "silent" {
		t.Fatalf("resolution = %+v", f)
	}
	if status := queryString(t, d.pool, `SELECT status FROM conversations WHERE id=$1`, wrote); status != "pending" {
		t.Fatalf("the customer wrote, yet it is %s", status)
	}
	kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+quiet, map[string]any{"status": "open"}, d.adminA, http.StatusOK, nil)
	if count, _ := d.api.(*httpapi.Server).Store().ResolveQuietAutoAnswers(context.Background(), time.Now()); count != 0 {
		t.Fatalf("resolved again %d", count)
	}
}

// The export keeps every customer's answer, without the link's token, and every confirmed resolution.
func TestTheExportKeepsFeedbackWithoutTheToken(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	_, draftID, token := d.sentByAI(t)
	feedbackPost(t, d.api, token, "helped")
	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	files := unzip(t, response.Body.Bytes())
	feedback := ndjsonLines(t, files["ai-auto-answer-feedback.ndjson"])
	resolutions := ndjsonLines(t, files["ai-auto-answer-resolutions.ndjson"])
	if len(feedback) != 1 || feedback[0]["draft_id"] != draftID || feedback[0]["verdict"] != "helped" || feedback[0]["token_hash"] != nil {
		t.Fatalf("feedback = %v", feedback)
	}
	if strings.Contains(string(files["ai-auto-answer-feedback.ndjson"]), token) {
		t.Fatal("the export holds the link's token")
	}
	if len(resolutions) != 1 || resolutions[0]["kind"] != "helped" {
		t.Fatalf("resolutions = %v", resolutions)
	}
}

// A server with no public address cannot give the customer the "It didn't" link, so it never lets AI send by
// itself, and says why (owner decision 29/11/2026: every answer AI sends says how to reach a person).
// No address, the default http://localhost:8080 or a private one: a customer could not open the links.
func TestAServerWithoutAPublicAddressLocksAuto(t *testing.T) {
	for _, origin := range []string{"", "http://localhost:8080", "http://10.0.0.5:8080"} {
		d := newDraftDesk(t, func(config *httpapi.Config) { config.Origin = origin })
		d.openGate(t)
		var readiness store.AutoAnswerReadiness
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &readiness)
		if readiness.AutoSend.LockedReason == nil || *readiness.AutoSend.LockedReason != "feedback_link" {
			t.Fatalf("%q: locked = %v", origin, readiness.AutoSend.LockedReason)
		}
		wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminA),
			"enabled": true, "default_level": "auto", "confirm_auto_send": true}, d.adminA, nil), http.StatusConflict, "feedback_link")
	}
	// A public address (this desk's https://desk.example.com) opens them, and so does a private one on a
	// server the operator runs on a network of its own (ai.allow_private_base_urls).
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	d = newDraftDesk(t, func(config *httpapi.Config) {
		config.Origin, config.AI.AllowPrivateBaseURLs = "http://10.0.0.5:8080", true
	})
	d.openGate(t)
	d.autoSendOn(t)
	// The default localhost stays locked even on a private network: no customer opens this machine.
	d = newDraftDesk(t, func(config *httpapi.Config) {
		config.Origin, config.AI.AllowPrivateBaseURLs = "http://localhost:8080", true
	})
	d.openGate(t)
	wantResponse(t, request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": d.providerID(t, d.adminA),
		"enabled": true, "default_level": "auto", "confirm_auto_send": true}, d.adminA, nil), http.StatusConflict, "feedback_link")
}

// One pass of the quiet-week worker resolves the quiet replies of two workspaces, each in its own
// workspace: its resolution, its status change and its conversation stay there (#281 B9).
func TestSilentResolveWorkerStaysInItsWorkspace(t *testing.T) {
	d := newDraftDesk(t)
	d.openGate(t)
	d.autoSendOn(t)
	quietA, draftA, _ := d.sentByAI(t)
	draftB := d.heldDraftOfB(t)
	d.dueNow(t, draftB.ID)
	d.sendDue(t)
	for _, c := range [][2]string{{quietA, draftA}, {d.convoB, draftB.ID}} {
		if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET decided_at=decided_at-interval '8 days' WHERE id=$1`, c[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := d.pool.Exec(context.Background(), `UPDATE messages SET created_at=created_at-interval '8 days' WHERE conversation_id=$1`, c[0]); err != nil {
			t.Fatal(err)
		}
	}
	if count, err := d.api.(*httpapi.Server).Store().ResolveQuietAutoAnswers(context.Background(), time.Now()); err != nil || count != 2 {
		t.Fatalf("resolved %d, %v", count, err)
	}
	for _, c := range []struct{ workspace, conversation, draft string }{{d.workspaceA, quietA, draftA}, {d.workspaceB, d.convoB, draftB.ID}} {
		got := queryString(t, d.pool, `SELECT c.workspace_id::text||' '||c.status||' '||
			(SELECT string_agg(r.workspace_id::text||':'||r.kind,',') FROM ai_auto_answer_resolutions r WHERE r.draft_id=$2)||' '||
			(SELECT string_agg(DISTINCT s.workspace_id::text,',') FROM conversation_status_changes s WHERE s.conversation_id=c.id AND s.cause='auto_answer_silent')
			FROM conversations c WHERE c.id=$1`, c.conversation, c.draft)
		if want := c.workspace + " resolved " + c.workspace + ":silent " + c.workspace; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
