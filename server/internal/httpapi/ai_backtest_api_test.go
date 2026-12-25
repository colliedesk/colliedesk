package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/google"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Canaries written after every reply a backtest replays, or in another workspace: no prompt may hold them.
const (
	lateCustomerCanary = "LATE-CUSTOMER-CANARY-5521"
	lateReplyCanary    = "LATE-REPLY-CANARY-8830"
	editedKBCanary     = "EDITED-KB-CANARY-1207"
	laterPastCanary    = "LATER-PAST-CANARY-6604"
	backtestNoteCanary = "BACKTEST-NOTE-CANARY-3391"
	otherDeskCanary    = "CANARY-B-7731"
	draftSystemPrefix  = "You draft replies"
	judgeSystemPrefix  = "You grade a reply draft"
	sortSystemPrefix   = "You sort a customer support conversation"
	sortAnswer         = `{"automated":false,"need":"knowledge","type":"none","reason":"The customer asks how to clear a jam."}`
)

type backtestDesk struct {
	api                    http.Handler
	pool                   *pgxpool.Pool
	fake                   *aiprovider.Fake
	worker                 *ai.Worker
	service                *ai.Service
	adminA, adminB         string
	workspaceA, workspaceB string
	agentA                 string
	contactA               string
	replayed               []string // A's conversations a run replays, newest reply first
}

// newBacktestDesk has two workspaces with reply drafts on their own provider. A has 22 resolved
// conversations answered 30 days ago (a customer message, then the agent's first reply), one of which
// the customer wrote to again yesterday; an article edited 60 days ago and another edited yesterday; a
// private note; and a conversation resolved yesterday. B has 3 answered conversations full of its canary.
func newBacktestDesk(t *testing.T, configure ...func(*httpapi.Config)) backtestDesk {
	t.Helper()
	fake := &aiprovider.Fake{}
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
		config.Google = google.Config{Keys: keys}
		config.AI = fakeAIConfig(fake)
		for _, change := range configure {
			change(config)
		}
	})
	server := api.(*httpapi.Server)
	d := backtestDesk{api: api, pool: pool, fake: fake, service: server.AI()}
	d.worker = ai.NewWorker(server.AI(), database.New(pool), ai.WorkerOptions{})
	d.worker.Handle(ai.TaskBacktestDraft, server.AI().BacktestDraftHandler())
	d.worker.Handle(ai.TaskBacktestJudge, server.AI().BacktestJudgeHandler())
	d.worker.Handle(ai.TaskBacktestSort, server.AI().BacktestSortHandler())
	d.worker.Handle(ai.SlotDraft, server.AI().DraftHandler())
	d.adminA = createSession(t, api, service, "Backtest Desk A", "admin@backtest-a.example.com")
	d.adminB = createSession(t, api, service, "Backtest Desk B", "admin@backtest-b.example.com")
	d.workspaceA, d.workspaceB = workspaceID(t, api, d.adminA), workspaceID(t, api, d.adminB)
	if err := pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1`, d.workspaceA).Scan(&d.agentA); err != nil {
		t.Fatal(err)
	}
	for _, admin := range []string{d.adminA, d.adminB} {
		d.draftsOn(t, admin)
	}
	now := time.Now().UTC()
	for _, w := range []struct{ admin, mark string }{{d.adminA, ""}, {d.adminB, " " + otherDeskCanary}} {
		collection := kbCollection(t, api, w.admin, map[string]any{"name": "Help"}).ID
		old := kbArticle(t, api, w.admin, map[string]any{"collection_id": collection, "title": "Printer paper jams" + w.mark,
			"body_md": "Open tray two and pull the paper out gently." + w.mark, "status": "published"})
		kbArticle(t, api, w.admin, map[string]any{"collection_id": collection, "title": "Printer toner" + w.mark,
			"body_md": "Printer tray two toner " + editedKBCanary + w.mark, "status": "published"})
		if _, err := pool.Exec(context.Background(), `UPDATE kb_articles SET updated_at=$2 WHERE id=$1`, old.ID, now.AddDate(0, 0, -60)); err != nil {
			t.Fatal(err)
		}
	}
	d.contactA = create(t, api, d.adminA, "/api/v1/contacts", map[string]any{"name": "Ada Lovelace", "email": "ada@backtest-a.example"})
	for i := range 22 {
		at := now.AddDate(0, 0, -30).Add(time.Duration(i) * time.Minute)
		id := d.seed(t, d.adminA, d.workspaceA, d.contactA, fmt.Sprintf("Printer jam %d", i), "My printer jams on tray two.", at,
			"Pull the paper out of tray two.", at.Add(10*time.Second))
		d.replayed = append([]string{id}, d.replayed...)
		if i == 5 {
			// Written to again yesterday, after every reply replayed: a replay never reads it, neither as its
			// own thread nor as a past conversation.
			d.message(t, d.workspaceA, id, "incoming", lateCustomerCanary+" printer tray two again", now.AddDate(0, 0, -1))
			d.message(t, d.workspaceA, id, "outgoing", lateReplyCanary+" printer tray two fixed", now.AddDate(0, 0, -1).Add(time.Minute))
		}
		if i == 7 {
			d.message(t, d.workspaceA, id, "note", backtestNoteCanary, at.Add(-time.Second))
		}
	}
	// Resolved yesterday, after every reply replayed, the best match of every replay: never offered as a
	// past conversation. It has no agent reply, so it is not replayed itself.
	later := create(t, api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
	d.message(t, d.workspaceA, later, "incoming", "My printer jams on tray two. "+laterPastCanary, now.AddDate(0, 0, -1))
	kbCall(t, api, http.MethodPatch, "/api/v1/conversations/"+later, map[string]any{"status": "resolved"}, d.adminA, http.StatusOK, nil)
	contactB := create(t, api, d.adminB, "/api/v1/contacts", map[string]any{"name": "Bob", "email": "bob@backtest-b.example"})
	for i := range 3 {
		at := now.AddDate(0, 0, -30).Add(time.Duration(i) * time.Minute)
		d.seed(t, d.adminB, d.workspaceB, contactB, "Printer jam "+otherDeskCanary, "printer tray two "+otherDeskCanary, at, otherDeskCanary+" reply", at.Add(time.Second))
	}
	buildAIRetrieval(t, pool)
	return d
}

// draftsOn turns reply drafts on, on a provider of the workspace's own.
func (d backtestDesk) draftsOn(t *testing.T, admin string) string {
	t.Helper()
	provider := create(t, d.api, admin, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Team key", "api_key": "sk-backtest-0001",
		"models": []string{"claude-sonnet-5-5"}})
	if response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": provider, "enabled": true},
		admin, nil); response.Code != http.StatusOK {
		t.Fatalf("turn drafts on: %d %s", response.Code, response.Body.String())
	}
	return provider
}

func (d backtestDesk) message(t *testing.T, workspace, conversation, kind, body string, at time.Time) {
	t.Helper()
	var author any
	if kind != "incoming" {
		if err := d.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1 LIMIT 1`, workspace).Scan(&author); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,author_agent_id,created_at) VALUES($1,$2,$3,$4,$5,$6)`,
		workspace, conversation, kind, body, author, at); err != nil {
		t.Fatal(err)
	}
}

func (d backtestDesk) seed(t *testing.T, token, workspace, contact, subject, incoming string, asked time.Time, reply string, replied time.Time) string {
	t.Helper()
	conversation := create(t, d.api, token, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject})
	d.message(t, workspace, conversation, "incoming", incoming, asked)
	d.message(t, workspace, conversation, "outgoing", reply, replied)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"status": "resolved"}, token, http.StatusOK, nil)
	return conversation
}

// fakeResponse is a model's JSON answer with its usage.
func fakeResponse(text string) aiprovider.Response {
	usage := aiprovider.Usage{Reported: true, InputTokens: 900, OutputTokens: 120}
	return aiprovider.Response{Text: text, JSON: text, Stop: aiprovider.StopDone, Model: "claude-sonnet-5-5", Usage: usage,
		Hops: []aiprovider.Hop{{Model: "claude-sonnet-5-5", Usage: usage}}}
}

// answer answers every draft and sort the same and grades with grade (by default partly, needed_lookup).
func (d backtestDesk) answer(grade ...func(aiprovider.Request) string) {
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, sortSystemPrefix) {
			return fakeResponse(sortAnswer), nil
		}
		if strings.HasPrefix(request.System, draftSystemPrefix) {
			return fakeResponse(`{"reply_text":"Open tray two and pull the paper out.","source_ids":["kb1","past1"],"missing_info":"","reply_needed":true}`), nil
		}
		text := `{"score":"partly","cause":"needed_lookup","reason":"The agent looked up the order."}`
		if len(grade) > 0 {
			text = grade[0](request)
		}
		return fakeResponse(text), nil
	}
}

func (d backtestDesk) estimate(t *testing.T, token string, body map[string]any) ai.BacktestEstimate {
	t.Helper()
	query := url.Values{}
	if size, ok := body["sample_size"]; ok {
		query.Set("sample_size", fmt.Sprint(size))
	}
	if knowledge, ok := body["knowledge"].(string); ok {
		query.Set("knowledge", knowledge)
	}
	if purpose, ok := body["purpose"].(string); ok {
		query.Set("purpose", purpose)
	}
	if judge, ok := body["judge"].(map[string]any); ok {
		for key, value := range judge {
			query.Set("judge_"+key, fmt.Sprint(value))
		}
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?"+query.Encode(), nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("estimate: %d %s", response.Code, response.Body.String())
	}
	var estimate ai.BacktestEstimate
	decode(t, response, &estimate)
	return estimate
}

// start reads the estimate and confirms it, as a person does.
func (d backtestDesk) start(t *testing.T, token string, body map[string]any) ai.BacktestRun {
	t.Helper()
	estimate := d.estimate(t, token, body)
	if body == nil {
		body = map[string]any{}
	}
	body["confirm"], body["estimate_micro_usd"] = true, estimate.EstimateMicroUSD
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", body, token, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
	var run ai.BacktestRun
	decode(t, response, &run)
	return run
}

// tick runs the worker once and waits for what it started.
func (d backtestDesk) tick(t *testing.T) {
	t.Helper()
	if err := d.worker.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.worker.Wait()
}

// finish runs the worker until the run has no task left.
func (d backtestDesk) finish(t *testing.T, workspace, run string) {
	t.Helper()
	for range 200 {
		var live int
		if err := d.pool.QueryRow(context.Background(), `SELECT count(*) FROM ai_tasks WHERE workspace_id=$1 AND backtest_run_id=$2 AND state IN ('queued','running')`,
			workspace, run).Scan(&live); err != nil {
			t.Fatal(err)
		}
		if live == 0 {
			return
		}
		d.tick(t)
	}
	t.Fatal("the backtest did not finish")
}

func (d backtestDesk) report(t *testing.T, token, id string) ai.BacktestRun {
	t.Helper()
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+id, nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("report: %d %s", response.Code, response.Body.String())
	}
	var run ai.BacktestRun
	decode(t, response, &run)
	return run
}

func (d backtestDesk) requests(prefix string) []aiprovider.Request {
	var out []aiprovider.Request
	for _, request := range d.fake.Requests() {
		if strings.HasPrefix(request.System, prefix) {
			out = append(out, request)
		}
	}
	return out
}

func (d backtestDesk) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := d.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBacktestDraftNeverSeesMessagesAfterTheReplayedReply(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, nil)
	if run.State != "queued" || run.Counts.Sampled != 22 || run.Knowledge != "as_of_reply" || run.StartedAt != nil {
		t.Fatalf("run = %+v", run)
	}
	d.finish(t, d.workspaceA, run.ID)
	drafts, grades := d.requests(draftSystemPrefix), d.requests(judgeSystemPrefix)
	if len(drafts) != 22 || len(grades) != 22 {
		t.Fatalf("drafts=%d grades=%d, want 22 each", len(drafts), len(grades))
	}
	sawOldArticle, sawPast := false, false
	for _, request := range append(drafts, grades...) {
		prompt := request.System + request.Messages[0].Text
		for _, canary := range []string{lateCustomerCanary, lateReplyCanary, editedKBCanary, backtestNoteCanary, laterPastCanary, otherDeskCanary} {
			if strings.Contains(prompt, canary) {
				t.Fatalf("a backtest prompt holds %s, written after its reply, in a note or in another workspace:\n%s", canary, prompt)
			}
		}
		sawOldArticle = sawOldArticle || strings.Contains(prompt, "Open tray two and pull the paper out gently.")
		sawPast = sawPast || strings.Contains(prompt, "<past_conversation")
	}
	if !sawOldArticle || !sawPast {
		t.Fatalf("the replays did not read what existed then: article=%v past=%v", sawOldArticle, sawPast)
	}
	report := d.report(t, d.adminA, run.ID)
	if report.State != "finished" || report.Counts.Scored != 22 || report.Totals.Partly != 22 || report.StartedAt == nil || report.KBLeftOut != 1 {
		t.Fatalf("report = %+v", report)
	}
	// Nothing reaches the inbox's drafts; confirming was recorded as the consent to send.
	if n := d.count(t, `SELECT count(*) FROM ai_drafts WHERE workspace_id=$1`, d.workspaceA); n != 0 {
		t.Fatalf("ai_drafts = %d, want none", n)
	}
	var detail map[string]any
	if err := d.pool.QueryRow(context.Background(), `SELECT detail FROM ai_settings_events WHERE workspace_id=$1 AND kind='backtest_confirmed'`, d.workspaceA).
		Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if detail["sample_size"] != float64(22) || fmt.Sprint(detail["recipients"]) != "[Team key (claude-sonnet-5-5)]" {
		t.Fatalf("backtest_confirmed detail = %v", detail)
	}
}

func TestTheJudgeSeesTheRealReplyButTheDraftNeverDoes(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	for _, request := range d.requests(draftSystemPrefix) {
		// Past conversations are offered with their replies ("Reply: …"); the thread being replayed never has
		// the agent's line.
		if strings.Contains(request.Messages[0].Text, "Agent: Pull the paper out of tray two.") {
			t.Fatalf("a draft's prompt holds the reply it replays:\n%s", request.Messages[0].Text)
		}
	}
	grades := d.requests(judgeSystemPrefix)
	if len(grades) != 3 {
		t.Fatalf("grades = %d", len(grades))
	}
	for _, request := range grades {
		text := request.Messages[0].Text
		if !strings.Contains(text, "<agent_reply>\nPull the paper out of tray two.\n</agent_reply>") || !strings.Contains(text, "<ai_draft>\nOpen tray two") {
			t.Fatalf("the judge did not get the draft and the real reply:\n%s", text)
		}
	}
}

func TestWordMatchIsASecondNumberNotTheScore(t *testing.T) {
	d := newBacktestDesk(t)
	// The judge says close and the words differ a little: the score is the judge's, the word match its own.
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, sortSystemPrefix) {
			return fakeResponse(sortAnswer), nil
		}
		if strings.HasPrefix(request.System, draftSystemPrefix) {
			return fakeResponse(`{"reply_text":"Pull the paper out of tray two, please.","source_ids":[],"missing_info":"","reply_needed":true}`), nil
		}
		return fakeResponse(`{"score":"close","cause":"other","reason":"Same answer."}`), nil
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 2})
	d.finish(t, d.workspaceA, run.ID)
	var page ai.BacktestRowPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows", nil, d.adminA, nil), &page)
	if len(page.Items) != 2 {
		t.Fatalf("rows = %+v", page)
	}
	for _, item := range page.Items {
		if item.Score == nil || *item.Score != "close" || item.Cause != nil || item.Similarity == nil || *item.Similarity >= 1 || *item.Similarity <= 0 {
			t.Fatalf("row = %+v (score %v similarity %v), want close (the judge's), no cause, and a word match between 0 and 1", item, deref(item.Score),
				derefFloat(item.Similarity))
		}
	}
}

func TestABacktestSamplesTheLatestResolvedConversationsWithAReply(t *testing.T) {
	d := newBacktestDesk(t)
	at := time.Now().UTC().AddDate(0, 0, -2)
	// An open conversation with a reply, one an agent opened (its reply came before the customer wrote)
	// and one with a channel's notice for its only outgoing message: none of them is replayed.
	open := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Still open"})
	d.message(t, d.workspaceA, open, "incoming", "Is my order in?", at)
	d.message(t, d.workspaceA, open, "outgoing", "Looking.", at.Add(time.Minute))
	opened := d.seed(t, d.adminA, d.workspaceA, d.contactA, "Your order shipped", "Thanks.", at.Add(time.Minute), "It ships today.", at)
	estimate := d.estimate(t, d.adminA, map[string]any{"sample_size": 5})
	if estimate.Available != 22 || estimate.SampleSize != 5 || estimate.RequestedSize != 5 || estimate.Resolved != 24 || estimate.Calls != 15 ||
		estimate.Sorting == nil || estimate.Sorting.SortSize != 5 {
		t.Fatalf("estimate = %+v", estimate)
	}
	if def := d.estimate(t, d.adminA, nil); def.RequestedSize != 200 || def.SampleSize != 22 {
		t.Fatalf("default estimate = %+v", def)
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?sample_size=1001", nil, d.adminA, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("1001: %d", response.Code)
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 5})
	rows, err := d.pool.Query(context.Background(), `SELECT conversation_id::text FROM ai_backtest_rows WHERE run_id=$1 ORDER BY position`, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		got = append(got, id)
	}
	rows.Close()
	if fmt.Sprint(got) != fmt.Sprint(d.replayed[:5]) {
		t.Fatalf("sample = %v, want the 5 newest replies %v", got, d.replayed[:5])
	}
	for _, id := range []string{open, opened} {
		if n := d.count(t, `SELECT count(*) FROM ai_backtest_rows WHERE conversation_id=$1`, id); n != 0 {
			t.Fatalf("conversation %s was sampled", id)
		}
	}
}

func TestBacktestReportGroupsByTagAndCountsATwoTagConversationInBoth(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer(func(request aiprovider.Request) string {
		if strings.Contains(request.Messages[0].Text, "Printer jam 21") {
			return `{"score":"close","cause":"other","reason":"Same."}`
		}
		return `{"score":"off","cause":"missing_knowledge","reason":"Not in the articles."}`
	})
	billing := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": "Billing"})
	urgent := create(t, d.api, d.adminA, "/api/v1/tags", map[string]any{"name": strings.Repeat("Urgent ", 8) + "tag"})
	// The newest conversation ("Printer jam 21") has two tags, the next one one.
	for _, tag := range []string{billing, urgent} {
		if _, err := d.pool.Exec(context.Background(), `INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id) VALUES($1,$2,$3)`, d.workspaceA,
			d.replayed[0], tag); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO conversation_tags(workspace_id,conversation_id,tag_id) VALUES($1,$2,$3)`, d.workspaceA,
		d.replayed[1], billing); err != nil {
		t.Fatal(err)
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	byName := map[string]ai.BacktestTag{}
	for _, tag := range report.ByTag {
		byName[tag.Name] = tag
	}
	if b := byName["Billing"]; b.Replayed != 2 || b.Close != 1 || b.Off != 1 || b.TagID == nil || *b.TagID != billing {
		t.Fatalf("Billing = %+v", b)
	}
	if u := byName[strings.Repeat("Urgent ", 8)+"tag"]; u.Replayed != 1 || u.Close != 1 {
		t.Fatalf("Urgent = %+v", u)
	}
	if none := byName[""]; none.TagID != nil || none.Replayed != 1 || none.Off != 1 {
		t.Fatalf("no tag = %+v (by_tag %+v)", none, report.ByTag)
	}
	var page ai.BacktestRowPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows?tag="+billing, nil, d.adminA, nil), &page)
	if page.Total != 2 || len(page.Items[0].Tags) != 2 {
		t.Fatalf("rows of Billing = %+v", page)
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows?tag=none", nil, d.adminA, nil), &page)
	if page.Total != 1 || page.Items[0].ConversationID != d.replayed[2] {
		t.Fatalf("rows without a tag = %+v", page)
	}
}

func TestWhyDraftsMissedCountsEachCauseAndFiltersItsRows(t *testing.T) {
	d := newBacktestDesk(t)
	causes := []string{"needed_image", "needed_lookup", "needed_lookup", "needed_fix_status", "missing_knowledge"}
	var mu sync.Mutex
	next := 0
	d.answer(func(aiprovider.Request) string {
		mu.Lock()
		defer mu.Unlock()
		cause := causes[next%len(causes)]
		next++
		return `{"score":"off","cause":"` + cause + `","reason":"Missed."}`
	})
	run := d.start(t, d.adminA, map[string]any{"sample_size": 5})
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	if fmt.Sprint(report.ByCause) != "[{needed_lookup 2} {missing_knowledge 1} {needed_fix_status 1} {needed_image 1}]" {
		t.Fatalf("by_cause = %v", report.ByCause)
	}
	var page ai.BacktestRowPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows?cause=needed_lookup", nil, d.adminA, nil), &page)
	if page.Total != 2 || len(page.Items) != 2 || *page.Items[0].Cause != "needed_lookup" {
		t.Fatalf("rows of needed_lookup = %+v", page)
	}
	var detail ai.BacktestRowDetail
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows/"+page.Items[1].ConversationID+"?cause=needed_lookup", nil, d.adminA, nil), &detail)
	if detail.Position.Index != 2 || detail.Position.Total != 2 || detail.Position.PrevID == nil || *detail.Position.PrevID != page.Items[0].ConversationID ||
		detail.Position.NextID != nil {
		t.Fatalf("position within the filter = %+v", detail.Position)
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows?cause=bad", nil, d.adminA, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("cause=bad: %d", response.Code)
	}
}

func TestBacktestRowsShowTheDraftBesideTheReplyAndOnlyWhatCameBefore(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	var page ai.BacktestRowPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows?limit=5", nil, d.adminA, nil), &page)
	if page.Total != 22 || len(page.Items) != 5 || page.NextBefore == nil || page.Items[0].ConversationID != d.replayed[0] || page.Items[0].Number == nil {
		t.Fatalf("page = %+v", page)
	}
	if strings.Contains(fmt.Sprint(page), "Pull the paper") {
		t.Fatal("the list of rows holds ticket text")
	}
	var second ai.BacktestRowPage
	decode(t, request(t, d.api, http.MethodGet, fmt.Sprintf("/api/v1/ai/backtests/%s/rows?limit=5&before=%d", run.ID, *page.NextBefore), nil, d.adminA, nil), &second)
	if second.Items[0].ConversationID != d.replayed[5] {
		t.Fatalf("next page starts at %s, want %s", second.Items[0].ConversationID, d.replayed[5])
	}
	var detail ai.BacktestRowDetail
	// replayed[16] is the conversation written to again yesterday (the sixth seeded of 22).
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows/"+d.replayed[16], nil, d.adminA, nil), &detail)
	if detail.DraftText == nil || detail.RealReplyText == nil || *detail.RealReplyText != "Pull the paper out of tray two." || detail.Agent == nil || detail.Agent.Name == "" {
		t.Fatalf("detail = %+v", detail)
	}
	if len(detail.CustomerMessages) != 1 || strings.Contains(detail.CustomerMessages[0].Text, lateCustomerCanary) {
		t.Fatalf("customer messages = %+v, want only the one before the reply", detail.CustomerMessages)
	}
	if detail.Position.Index != 17 || detail.Position.Total != 22 || len(detail.Sources) == 0 || detail.Sources[0].Title == "" {
		t.Fatalf("position %+v sources %+v", detail.Position, detail.Sources)
	}
	// The export carries the run, its rows and their sources: no lock-in.
	exported := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	if exported.Code != http.StatusOK {
		t.Fatalf("export: %d", exported.Code)
	}
	runs := ndjsonLines(t, unzip(t, exported.Body.Bytes())["ai-backtests.ndjson"])
	if len(runs) != 1 || runs[0]["id"] != run.ID {
		t.Fatalf("ai-backtests.ndjson = %v", runs)
	}
	exportedRows, _ := runs[0]["rows"].([]any)
	first, _ := exportedRows[0].(map[string]any)
	sources, _ := first["sources"].([]any)
	if len(exportedRows) != 22 || first["draft_text"] == nil || first["score"] != "partly" || len(sources) == 0 || first["has_missing_info"] != false {
		t.Fatalf("exported rows = %d, first = %v", len(exportedRows), first)
	}
}

// R11: every route of a backtest of workspace A answers B the same 404 as an id that never existed,
// with the same body; B's estimate and list count only B's; and no prompt of B's run holds A's text.
func TestBacktestsOfOneWorkspaceCannotBeReadStartedStoppedOrDeletedFromAnother(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, nil)
	missing := "00000000-0000-4000-8000-000000000099"
	calls := func(id, conversation string) []struct {
		method, path string
		body         any
	} {
		return []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, "/api/v1/ai/backtests/" + id, nil},
			{http.MethodGet, "/api/v1/ai/backtests/" + id + "/rows", nil},
			{http.MethodGet, "/api/v1/ai/backtests/" + id + "/rows/" + conversation, nil},
			{http.MethodPatch, "/api/v1/ai/backtests/" + id, map[string]any{"state": "cancelled"}},
			{http.MethodDelete, "/api/v1/ai/backtests/" + id, nil},
		}
	}
	strip := func(body string) string {
		var answer struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal([]byte(body), &answer)
		return answer.Error.Code + ": " + answer.Error.Message
	}
	other, never := calls(run.ID, d.replayed[0]), calls(missing, missing)
	for i := range other {
		got := request(t, d.api, other[i].method, other[i].path, other[i].body, d.adminB, nil)
		want := request(t, d.api, never[i].method, never[i].path, never[i].body, d.adminB, nil)
		if got.Code != http.StatusNotFound || want.Code != http.StatusNotFound || strip(got.Body.String()) != strip(want.Body.String()) {
			t.Fatalf("%s %s from B: %d %s, an id that never existed: %d %s", other[i].method, other[i].path, got.Code, got.Body.String(), want.Code,
				want.Body.String())
		}
	}
	var list struct {
		Items    []ai.BacktestRun     `json:"items"`
		FirstRun *ai.BacktestFirstRun `json:"first_run"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests", nil, d.adminB, nil), &list)
	if len(list.Items) != 0 {
		t.Fatalf("B lists %d runs", len(list.Items))
	}
	// B's estimate counts only B's conversations (3, not enough to score), and its run of them ends at once.
	if estimate := d.estimate(t, d.adminB, nil); estimate.Available != 3 || estimate.EnoughReplies || estimate.Resolved != 3 {
		t.Fatalf("B's estimate = %+v", estimate)
	}
	// A's run, a row of B's conversation, is no row.
	var otherConversation string
	if err := d.pool.QueryRow(context.Background(), `SELECT id::text FROM conversations WHERE workspace_id=$1 LIMIT 1`, d.workspaceB).Scan(&otherConversation); err != nil {
		t.Fatal(err)
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows/"+otherConversation, nil, d.adminA, nil); response.Code != http.StatusNotFound {
		t.Fatalf("A's run, B's conversation: %d", response.Code)
	}
	d.finish(t, d.workspaceA, run.ID)
	if report := d.report(t, d.adminA, run.ID); report.State != "finished" || report.Counts.Scored != 22 {
		t.Fatalf("A's run = %+v", report)
	}
	for _, request := range d.fake.Requests() {
		if strings.Contains(request.Messages[0].Text, otherDeskCanary) {
			t.Fatal("a prompt of A's run holds B's text")
		}
	}
	// B starts its own while A's is live: one live run is per workspace. It sorts B's inbox only.
	live := d.start(t, d.adminA, map[string]any{"sample_size": 1})
	sent := len(d.fake.Requests())
	b := d.start(t, d.adminB, nil)
	d.finish(t, d.workspaceB, b.ID)
	if report := d.report(t, d.adminB, b.ID); report.State != "not_enough_replies" || report.Counts.Sorted != 3 {
		t.Fatalf("B's run = %+v", report)
	}
	// A's run is live beside it: a prompt of B's (one holding B's text) holds nothing of A's.
	for _, request := range d.fake.Requests()[sent:] {
		text := request.Messages[0].Text
		if strings.Contains(text, otherDeskCanary) && (strings.Contains(text, "Printer jam 1") || strings.Contains(text, "Pull the paper out")) {
			t.Fatalf("a prompt of B's run holds A's text:\n%s", text)
		}
	}
	d.finish(t, d.workspaceA, live.ID)
}

// R11b: the list of rows needs conversations:read; one row's text needs messages:read, like a
// conversation's messages; the report needs results:read; starting, stopping and deleting need
// ai_settings:update.
func TestABacktestRowsTextNeedsMessagesRead(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 2})
	d.finish(t, d.workspaceA, run.ID)
	lister := customToken(t, d.api, d.adminA, "Lister", "results:read", "conversations:read")
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows", nil, lister, nil); response.Code != http.StatusOK {
		t.Fatalf("list with conversations:read: %d %s", response.Code, response.Body.String())
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows/"+d.replayed[0], nil, lister, nil)
	if refused, missing, _ := permissionMissing(t, response); !refused || fmt.Sprint(missing) != "[messages:read]" {
		t.Fatalf("one row without messages:read = %d %s", response.Code, response.Body.String())
	}
	reader := customToken(t, d.api, d.adminA, "Reader", "results:read", "conversations:read", "messages:read")
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows/"+d.replayed[0], nil, reader, nil); response.Code != http.StatusOK {
		t.Fatalf("one row with messages:read: %d %s", response.Code, response.Body.String())
	}
	reports := customToken(t, d.api, d.adminA, "Reports", "results:read")
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID, nil, reports, nil); response.Code != http.StatusOK {
		t.Fatalf("the report with results:read: %d", response.Code)
	}
	for _, c := range []struct {
		method, path, missing string
		body                  any
	}{
		{http.MethodPost, "/api/v1/ai/backtests", "ai_settings:update", map[string]any{"confirm": true, "estimate_micro_usd": nil}},
		{http.MethodGet, "/api/v1/ai/backtests/estimate", "ai_settings:update", nil},
		{http.MethodPatch, "/api/v1/ai/backtests/" + run.ID, "ai_settings:update", map[string]any{"state": "cancelled"}},
		{http.MethodDelete, "/api/v1/ai/backtests/" + run.ID, "ai_settings:update", nil},
		{http.MethodGet, "/api/v1/ai/backtests/" + run.ID + "/rows", "conversations:read", nil},
	} {
		response := request(t, d.api, c.method, c.path, c.body, reports, nil)
		if refused, missing, _ := permissionMissing(t, response); !refused || len(missing) != 1 || missing[0] != c.missing {
			t.Fatalf("%s %s with results:read = %d %v, want 403 missing %s", c.method, c.path, response.Code, missing, c.missing)
		}
	}
}

func TestAStoppedBacktestKeepsWhatItScored(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, nil)
	estimate := d.estimate(t, d.adminA, nil)
	second := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": estimate.EstimateMicroUSD}, d.adminA, nil)
	if second.Code != http.StatusConflict || !strings.Contains(second.Body.String(), "backtest_running") || !strings.Contains(second.Body.String(), run.ID) {
		t.Fatalf("second run: %d %s, want 409 naming the run to stop", second.Code, second.Body.String())
	}
	// The 23 sorts, two rows' draft and grade, then a stop.
	for range 23 + 4 {
		d.tick(t)
	}
	stopped := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+run.ID, map[string]any{"state": "cancelled"}, d.adminA, nil)
	if stopped.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", stopped.Code, stopped.Body.String())
	}
	before := len(d.fake.Requests())
	d.finish(t, d.workspaceA, run.ID)
	d.tick(t)
	if len(d.fake.Requests()) != before {
		t.Fatal("a stopped run made another call")
	}
	report := d.report(t, d.adminA, run.ID)
	if report.State != "cancelled" || report.Counts.Scored != 2 || report.Counts.Drafted != 2 || report.Counts.Pending != 20 || report.StoppedBy == nil ||
		report.StoppedBy.ID != d.agentA || report.FinishedAt == nil {
		t.Fatalf("report = %+v", report)
	}
	stop, ok := ai.BacktestStopSentence(report)
	if !ok || stop.Head != "Stopped by "+report.StoppedBy.Name+" at 2 of 22." || stop.Tail != "2 scored. The numbers below count those 2." {
		t.Fatalf("stop sentence = %+v", stop)
	}
	// A stopped run stops again unchanged; a finished one is refused; a new one can start.
	if again := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+run.ID, map[string]any{"state": "cancelled"}, d.adminA, nil); again.Code != http.StatusOK {
		t.Fatalf("stop again: %d", again.Code)
	}
	next := d.start(t, d.adminA, map[string]any{"sample_size": 1})
	d.finish(t, d.workspaceA, next.ID)
	if ended := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+next.ID, map[string]any{"state": "cancelled"}, d.adminA, nil); ended.Code != http.StatusConflict ||
		!strings.Contains(ended.Body.String(), "backtest_ended") {
		t.Fatalf("stop a finished run: %d %s", ended.Code, ended.Body.String())
	}
}

func TestDeletingABacktestKeepsConversationsAndArticles(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	conversations := d.count(t, `SELECT count(*) FROM conversations WHERE workspace_id=$1`, d.workspaceA)
	articles := d.count(t, `SELECT count(*) FROM kb_articles WHERE workspace_id=$1`, d.workspaceA)
	usage := d.count(t, `SELECT count(*) FROM ai_usage WHERE workspace_id=$1 AND feature='backtest'`, d.workspaceA)
	if usage != 9 {
		t.Fatalf("usage rows = %d, want 9 (3 sorts, 3 drafts, 3 grades)", usage)
	}
	if deleted := request(t, d.api, http.MethodDelete, "/api/v1/ai/backtests/"+run.ID, nil, d.adminA, nil); deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID, nil, d.adminA, nil); response.Code != http.StatusNotFound {
		t.Fatalf("a deleted run reads %d", response.Code)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_backtest_rows WHERE workspace_id=$1`, d.workspaceA); n != 0 {
		t.Fatalf("rows left = %d", n)
	}
	if d.count(t, `SELECT count(*) FROM conversations WHERE workspace_id=$1`, d.workspaceA) != conversations ||
		d.count(t, `SELECT count(*) FROM kb_articles WHERE workspace_id=$1`, d.workspaceA) != articles ||
		d.count(t, `SELECT count(*) FROM ai_usage WHERE workspace_id=$1 AND feature='backtest'`, d.workspaceA) != usage {
		t.Fatal("deleting a backtest took conversations, articles or usage with it")
	}
	// Deleting a live run stops it first.
	live := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	if deleted := request(t, d.api, http.MethodDelete, "/api/v1/ai/backtests/"+live.ID, nil, d.adminA, nil); deleted.Code != http.StatusNoContent {
		t.Fatalf("delete live: %d", deleted.Code)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_tasks WHERE workspace_id=$1 AND kind LIKE 'backtest%' AND state IN ('queued','running')`, d.workspaceA); n != 0 {
		t.Fatalf("live backtest tasks after delete = %d", n)
	}
}

func TestAnImportUndoTakesItsConversationsOutOfTheReport(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	// An undo deletes the imported conversations; their rows, sources and tasks go with them.
	if _, err := d.pool.Exec(context.Background(), `DELETE FROM conversations WHERE id=ANY($1::uuid[])`, d.replayed[:2]); err != nil {
		t.Fatal(err)
	}
	report := d.report(t, d.adminA, run.ID)
	if report.State != "finished" || report.Counts.Scored != 20 || report.Counts.Removed != 2 || report.Counts.Sampled != 22 || report.Totals.Partly != 20 {
		t.Fatalf("report = %+v", report)
	}
}

func TestABacktestConfirmMustMatchTheEstimate(t *testing.T) {
	d := newBacktestDesk(t)
	if response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"estimate_micro_usd": nil}, d.adminA, nil); response.Code != http.StatusBadRequest {
		t.Fatalf("without confirm: %d", response.Code)
	}
	// Left out is not "changed": it asks for the estimate.
	if response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true}, d.adminA, nil); response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "its estimate_micro_usd") {
		t.Fatalf("without the estimate: %d %s", response.Code, response.Body.String())
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": 12345}, d.adminA, nil)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "backtest_estimate_changed") {
		t.Fatalf("wrong estimate: %d %s", response.Code, response.Body.String())
	}
	var body struct {
		Estimate ai.BacktestEstimate `json:"estimate"`
	}
	_ = json.Unmarshal(response.Body.Bytes(), &body)
	if body.Estimate.SampleSize != 22 || len(body.Estimate.Recipients) != 1 || body.Estimate.Recipients[0].Role != "draft_and_judge" {
		t.Fatalf("estimate = %+v", body.Estimate)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_backtest_runs WHERE workspace_id=$1`, d.workspaceA); n != 0 {
		t.Fatalf("a refused confirm started %d runs", n)
	}
	// A judge on another provider of the workspace is a second recipient, named.
	other := create(t, d.api, d.adminA, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Second key", "api_key": "sk-backtest-0002",
		"models": []string{"claude-opus-5-5"}})
	estimate := d.estimate(t, d.adminA, map[string]any{"judge": map[string]any{"source": "provider", "provider_id": other, "model": "claude-opus-5-5"}})
	if len(estimate.Recipients) != 2 || estimate.Judge.ProviderLabel != "Second key" || estimate.Recipients[1].Role != "judge" {
		t.Fatalf("estimate with another judge = %+v", estimate)
	}
	if response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?judge_source=provider&judge_provider_id="+other+"&judge_model=nope", nil,
		d.adminA, nil); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Second key") {
		t.Fatalf("a judge model the provider lacks: %d %s", response.Code, response.Body.String())
	}
}

func TestABacktestWithTooFewRepliesSaysHowManyItFoundAndSortsTheInboxInstead(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminB, nil)
	d.finish(t, d.workspaceB, run.ID)
	run = d.report(t, d.adminB, run.ID)
	if run.State != "not_enough_replies" || run.ErrorCode == nil || *run.ErrorCode != "not_enough_replies" || run.Replies.WithReply != 3 || run.Replies.Resolved != 3 ||
		run.Counts.Sampled != 0 || run.FinishedAt == nil || run.Counts.Sorted != 3 || run.Sorting == nil || run.Sorting.State != "done" {
		t.Fatalf("run = %+v", run)
	}
	if len(d.requests(draftSystemPrefix)) != 0 || len(d.requests(judgeSystemPrefix)) != 0 || len(d.requests(sortSystemPrefix)) != 3 {
		t.Fatal("a run with too few replies replayed, or did not sort")
	}
}

// R13: a backtest's calls wait behind people's AI work, never take a place in the daily automatic
// limit, and run one at a time.
func TestABacktestRunsInTheQueueBehindPeoplesWork(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	// A person asks for a draft after the backtest queued its first call: it is claimed first.
	draft := request(t, d.api, http.MethodPost, "/api/v1/conversations/"+d.replayed[0]+"/ai-drafts", map[string]any{}, d.adminA, nil)
	if draft.Code != http.StatusAccepted && draft.Code != http.StatusCreated {
		t.Fatalf("person's draft: %d %s", draft.Code, draft.Body.String())
	}
	worker := ai.NewWorker(d.service, database.New(d.pool), ai.WorkerOptions{PerWorkspace: 1, MaxRunning: 1})
	worker.Handle(ai.TaskBacktestDraft, d.service.BacktestDraftHandler())
	worker.Handle(ai.TaskBacktestJudge, d.service.BacktestJudgeHandler())
	worker.Handle(ai.TaskBacktestSort, d.service.BacktestSortHandler())
	worker.Handle(ai.SlotDraft, d.service.DraftHandler())
	if err := worker.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	worker.Wait()
	var first string
	if err := d.pool.QueryRow(context.Background(), `SELECT kind FROM ai_tasks WHERE workspace_id=$1 AND state='done' ORDER BY finished_at LIMIT 1`, d.workspaceA).
		Scan(&first); err != nil || first != ai.SlotDraft {
		t.Fatalf("first task done = %q (%v), want the person's draft", first, err)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_tasks WHERE workspace_id=$1 AND backtest_run_id=$2 AND state IN ('queued','running')`, d.workspaceA, run.ID); n != 1 {
		t.Fatalf("live tasks of the run = %d, want one at a time", n)
	}
	d.finish(t, d.workspaceA, run.ID)
	if n := d.count(t, `SELECT count(*) FROM ai_tasks WHERE workspace_id=$1 AND backtest_run_id=$2 AND automatic`, d.workspaceA, run.ID); n != 0 {
		t.Fatalf("automatic backtest tasks = %d", n)
	}
}

func TestABacktestLeavesTheDailyAutomaticLimitToLiveWork(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	if response := request(t, d.api, http.MethodPut, "/api/v1/ai/automatic-limits", map[string]any{"per_day": 1, "per_minute": 10}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("limits: %d %s", response.Code, response.Body.String())
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	if report := d.report(t, d.adminA, run.ID); report.State != "finished" || report.Counts.Scored != 3 {
		t.Fatalf("a backtest past a daily limit of 1 = %+v", report)
	}
	var limits struct {
		UsedToday int `json:"used_today"`
	}
	decode(t, request(t, d.api, http.MethodPut, "/api/v1/ai/automatic-limits", map[string]any{"per_day": 1, "per_minute": 10}, d.adminA, nil), &limits)
	if limits.UsedToday != 0 {
		t.Fatalf("used_today = %d after a backtest, want 0", limits.UsedToday)
	}
}

// pricedBacktestDesk drafts on the server's provider, priced, with allowance dollars a month.
func pricedBacktestDesk(t *testing.T, allowance float64, configure ...func(*httpapi.Config)) backtestDesk {
	t.Helper()
	d := newBacktestDesk(t, append([]func(*httpapi.Config){func(config *httpapi.Config) {
		config.AI.Server = &ai.ServerProvider{Kind: aiprovider.KindAnthropic, Label: "Colliedesk AI", APIKey: "k",
			Models: map[string][]string{ai.SlotDraft: {"claude-sonnet-5-5"}}, Prices: map[string]ai.Price{"claude-sonnet-5-5": {Input: 2, Output: 10}},
			Allowance: &ai.Allowance{PerWorkspace: allowance, Trial: allowance}}
	}}, configure...)...)
	for _, admin := range []string{d.adminA, d.adminB} {
		if response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "server", "enabled": true}, admin, nil); response.Code != http.StatusOK {
			t.Fatalf("drafts on the server: %d %s", response.Code, response.Body.String())
		}
	}
	return d
}

func TestBacktestCallsAreMeteredAndARunStopsPastItsEstimate(t *testing.T) {
	d := pricedBacktestDesk(t, 100)
	// Each answer costs far more than the typical call the estimate counts.
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, sortSystemPrefix) {
			return fakeResponse(sortAnswer), nil
		}
		text := `{"score":"close","cause":"other","reason":"Same."}`
		if strings.HasPrefix(request.System, draftSystemPrefix) {
			text = `{"reply_text":"Pull the paper out.","source_ids":[],"missing_info":"","reply_needed":true}`
		}
		response := fakeResponse(text)
		response.Usage = aiprovider.Usage{Reported: true, InputTokens: 60000, OutputTokens: 4000}
		response.Hops = []aiprovider.Hop{{Model: "claude-sonnet-5-5", Usage: response.Usage}}
		return response, nil
	}
	estimate := d.estimate(t, d.adminA, nil)
	if estimate.EstimateMicroUSD == nil || *estimate.EstimateMicroUSD == 0 || estimate.Allowance == nil || estimate.Recipients[0].Source != "server" {
		t.Fatalf("estimate = %+v", estimate)
	}
	run := d.start(t, d.adminA, nil)
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	if report.State != "failed" || report.ErrorCode == nil || *report.ErrorCode != "over_estimate" || report.Counts.Scored == 0 || report.Counts.Scored >= 22 ||
		report.CostMicroUSD == nil || float64(*report.CostMicroUSD) <= float64(*estimate.EstimateMicroUSD)*1.2 {
		t.Fatalf("report = %+v (estimate %d)", report, *estimate.EstimateMicroUSD)
	}
	calls := d.count(t, `SELECT count(*) FROM ai_usage WHERE workspace_id=$1 AND feature='backtest' AND billed_to='server'`, d.workspaceA)
	if calls != report.Counts.Scored*2+report.Counts.Sorted {
		t.Fatalf("metered calls = %d, want %d", calls, report.Counts.Scored*2+report.Counts.Sorted)
	}
	var usage struct {
		Items []struct {
			Feature string `json:"feature"`
			Calls   int    `json:"calls"`
		} `json:"rows"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/usage", nil, d.adminA, nil), &usage)
	found := false
	for _, item := range usage.Items {
		found = found || item.Feature == "backtest" && item.Calls == calls
	}
	if !found {
		t.Fatalf("AI usage lists no backtest line: %+v", usage)
	}
}

func TestATooSmallAllowanceRefusesABacktestAndSaysWhatItNeeds(t *testing.T) {
	d := pricedBacktestDesk(t, 0.01)
	estimate := d.estimate(t, d.adminA, nil)
	if estimate.AllowanceShort == nil || estimate.AllowanceShort.Replays != 20 || estimate.AllowanceShort.NeededMicroUSD <= estimate.AllowanceShort.LeftMicroUSD {
		t.Fatalf("estimate = %+v", estimate)
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": estimate.EstimateMicroUSD}, d.adminA, nil)
	if response.Code != http.StatusPaymentRequired || !strings.Contains(response.Body.String(), "ai_allowance_reached") ||
		!strings.Contains(response.Body.String(), "20 replays") {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
}

type backtestMailbox struct {
	mu   sync.Mutex
	sent []string
	to   []string
}

func (m *backtestMailbox) Send(_ context.Context, _, _ string, to []string, message []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.to = append(m.to, to...)
	decoded, _ := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(message)))
	m.sent = append(m.sent, string(decoded))
	return nil
}

func withBacktestMail(mail *backtestMailbox) func(*httpapi.Config) {
	return func(config *httpapi.Config) {
		config.AI.BacktestMail = &ai.BacktestMail{Mailer: mail, From: "noreply@colliedesk.test", Origin: "https://desk.example.com"}
	}
}

// R1, Q1b: the first backtest starts by itself after an import only while reply drafts are on the
// server's provider; drafts off or on the workspace's own key start nothing and say why.
func TestTheFirstBacktestStartsByItselfAfterAnImportOnlyWithDraftsOn(t *testing.T) {
	mail := &backtestMailbox{}
	d := pricedBacktestDesk(t, 100, withBacktestMail(mail))
	d.answer()
	importFinished := func(workspace, agent string) {
		if _, err := d.pool.Exec(context.Background(), `INSERT INTO import_jobs(workspace_id,kind,state,phase,source,domain,created_by,finished_at)
			VALUES($1,'import','finished','full','freshdesk','acme.freshdesk.com',$2,now())`, workspace, agent); err != nil {
			t.Fatal(err)
		}
	}
	// B turned reply drafts off: its import starts nothing, and its list says why.
	if response := request(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"enabled": false}, d.adminB, nil); response.Code != http.StatusOK {
		t.Fatalf("drafts off: %d %s", response.Code, response.Body.String())
	}
	var agentB string
	if err := d.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1`, d.workspaceB).Scan(&agentB); err != nil {
		t.Fatal(err)
	}
	importFinished(d.workspaceB, agentB)
	if started, err := d.service.StartBacktestAfterImport(context.Background(), d.workspaceB, agentB); err != nil || started {
		t.Fatalf("B started=%v err=%v, want none", started, err)
	}
	var list struct {
		Items    []ai.BacktestRun     `json:"items"`
		FirstRun *ai.BacktestFirstRun `json:"first_run"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests", nil, d.adminB, nil), &list)
	if len(list.Items) != 0 || list.FirstRun == nil || list.FirstRun.Reason != "drafts_off" {
		t.Fatalf("B's list = %+v", list)
	}
	importFinished(d.workspaceA, d.agentA)
	started, err := d.service.StartBacktestAfterImport(context.Background(), d.workspaceA, d.agentA)
	if err != nil || !started {
		t.Fatalf("A started=%v err=%v", started, err)
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests", nil, d.adminA, nil), &list)
	if len(list.Items) != 1 || list.Items[0].Trigger != "import" || list.Items[0].RequestedBy == nil || list.Items[0].RequestedBy.ID != d.agentA || list.FirstRun != nil {
		t.Fatalf("A's runs = %+v", list)
	}
	// Only the first: a later import starts none, while the first runs or after it ended.
	if again, err := d.service.StartBacktestAfterImport(context.Background(), d.workspaceA, d.agentA); err != nil || again {
		t.Fatalf("again started=%v err=%v", again, err)
	}
	d.finish(t, d.workspaceA, list.Items[0].ID)
	if again, err := d.service.StartBacktestAfterImport(context.Background(), d.workspaceA, d.agentA); err != nil || again {
		t.Fatalf("after the first ended, again started=%v err=%v", again, err)
	}
	d.tick(t)
	if len(mail.sent) != 1 || mail.to[0] != "admin@backtest-a.example.com" || !strings.Contains(mail.sent[0], "because you ran the import") {
		t.Fatalf("emails to %v, want one to the admin who ran the import:\n%v", mail.to, mail.sent)
	}
}

func TestTheFirstBacktestWaitsForAConfirmOnTheWorkspacesOwnKey(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO import_jobs(workspace_id,kind,state,phase,source,domain,created_by,finished_at)
		VALUES($1,'import','finished','full','freshdesk','acme.freshdesk.com',$2,now())`, d.workspaceA, d.agentA); err != nil {
		t.Fatal(err)
	}
	if started, err := d.service.StartBacktestAfterImport(context.Background(), d.workspaceA, d.agentA); err != nil || started {
		t.Fatalf("started on the workspace's own key = %v (%v)", started, err)
	}
	var list struct {
		Items    []ai.BacktestRun     `json:"items"`
		FirstRun *ai.BacktestFirstRun `json:"first_run"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests", nil, d.adminA, nil), &list)
	if len(list.Items) != 0 || list.FirstRun == nil || list.FirstRun.Reason != "own_key" || list.FirstRun.ImportFinishedAt.IsZero() {
		t.Fatalf("list = %+v", list)
	}
	// One step: the admin confirms the estimate.
	run := d.start(t, d.adminA, nil)
	if run.Trigger != "manual" || run.RequestedBy == nil || run.RequestedBy.ID != d.agentA {
		t.Fatalf("run = %+v", run)
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests", nil, d.adminA, nil), &list)
	if list.FirstRun != nil {
		t.Fatalf("first_run after a run = %+v", list.FirstRun)
	}
}

// R8, R30: the email goes once, to who confirmed, and says the same counts, in the same words, as the
// report's notice.
func TestABacktestEmailsWhoRanItOnceWithTheSameCountsAsTheReport(t *testing.T) {
	mail := &backtestMailbox{}
	d := newBacktestDesk(t, withBacktestMail(mail))
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 2})
	// Its 2 sorts, then one row's draft and grade.
	for range 4 {
		d.tick(t)
	}
	if response := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+run.ID, map[string]any{"state": "cancelled"}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("stop: %d", response.Code)
	}
	d.tick(t)
	d.tick(t)
	report := d.report(t, d.adminA, run.ID)
	stop, _ := ai.BacktestStopSentence(report)
	if report.Counts.Scored != 1 || stop.Tail != "1 scored. The numbers below count that one." {
		t.Fatalf("report %+v stop %+v", report.Counts, stop)
	}
	if len(mail.sent) != 1 || mail.to[0] != "admin@backtest-a.example.com" {
		t.Fatalf("emails to %v", mail.to)
	}
	for _, want := range []string{"Subject: AI backtest stopped: 1 of 2 scored", stop.Head + " " + stop.Tail, "/results/backtest/" + run.ID,
		"because you confirmed the run"} {
		if !strings.Contains(mail.sent[0], want) {
			t.Fatalf("email lacks %q:\n%s", want, mail.sent[0])
		}
	}
	for _, text := range []string{"Pull the paper out", "Printer jam", "Open tray two"} {
		if strings.Contains(mail.sent[0], text) {
			t.Fatalf("the email holds ticket text %q", text)
		}
	}
	// A run cancelled before it started tells nobody.
	quiet := d.start(t, d.adminA, map[string]any{"sample_size": 2})
	request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+quiet.ID, map[string]any{"state": "cancelled"}, d.adminA, nil)
	d.tick(t)
	if len(mail.sent) != 1 {
		t.Fatalf("emails = %d after a run cancelled before it started", len(mail.sent))
	}
}

// R29: the texts of a row go 90 days after its run ended; whether its draft asked for missing
// information and how many warnings it had stay (#281 reads them). A row never drafted says neither.
func TestABacktestRowKeepsWhatMadeItACandidateAfterItsTextIsErased(t *testing.T) {
	d := newBacktestDesk(t)
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, sortSystemPrefix) {
			return fakeResponse(sortAnswer), nil
		}
		if strings.HasPrefix(request.System, draftSystemPrefix) {
			return fakeResponse(`{"reply_text":"Call us on 0203 555 7788 and pull the paper out.","source_ids":["kb1"],"missing_info":"The printer model","reply_needed":true}`), nil
		}
		return fakeResponse(`{"score":"close","cause":"other","reason":"Same answer."}`), nil
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	stopped := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	if response := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+stopped.ID, map[string]any{"state": "cancelled"}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("stop: %d", response.Code)
	}
	later := time.Now().UTC().Add(91 * 24 * time.Hour)
	d.service.SetClock(func() time.Time { return later })
	d.tick(t)
	rows, err := d.pool.Query(context.Background(), `SELECT run_id::text, draft_text IS NULL, missing_info IS NULL, reason IS NULL, text_cleared_at IS NOT NULL,
			has_missing_info, warning_count, score FROM ai_backtest_rows WHERE workspace_id=$1 ORDER BY run_id, position`, d.workspaceA)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var runID string
		var noDraft, noMissing, noReason, cleared bool
		var hasMissing *bool
		var warnings int
		var score *string
		if err := rows.Scan(&runID, &noDraft, &noMissing, &noReason, &cleared, &hasMissing, &warnings, &score); err != nil {
			t.Fatal(err)
		}
		seen++
		if runID == stopped.ID {
			if hasMissing != nil || warnings != 0 || score != nil {
				t.Fatalf("a row never drafted: has_missing_info=%v warning_count=%d score=%v", hasMissing, warnings, score)
			}
			continue
		}
		if !noDraft || !noMissing || !noReason || !cleared {
			t.Fatalf("texts of a run ended 91 days ago: draft gone=%v missing gone=%v reason gone=%v cleared=%v", noDraft, noMissing, noReason, cleared)
		}
		if hasMissing == nil || !*hasMissing || warnings != 1 || score == nil || *score != "close" {
			t.Fatalf("what made the row a candidate went with its text: has_missing_info=%v warning_count=%d score=%v", hasMissing, warnings, score)
		}
	}
	if seen != 6 {
		t.Fatalf("rows = %d, want 6", seen)
	}
	var detail ai.BacktestRowDetail
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run.ID+"/rows/"+d.replayed[0], nil, d.adminA, nil), &detail)
	if !detail.TextCleared || detail.DraftText != nil || detail.Score == nil {
		t.Fatalf("detail after 91 days = %+v", detail)
	}
}

// The time a draft takes is the draft call alone, from its usage, never its grade or the queue's wait.
func TestSecondsPerDraftIsTheDraftCallAloneNotTheGradeOrTheQueue(t *testing.T) {
	d := newBacktestDesk(t)
	var mu sync.Mutex
	clock := time.Now().UTC()
	d.service.SetClock(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	})
	advance := func(by time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(by)
	}
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, sortSystemPrefix) {
			return fakeResponse(sortAnswer), nil
		}
		if strings.HasPrefix(request.System, draftSystemPrefix) {
			advance(2 * time.Second)
			return fakeResponse(`{"reply_text":"Pull the paper out of tray two.","source_ids":[],"missing_info":"","reply_needed":true}`), nil
		}
		advance(7 * time.Second)
		return fakeResponse(`{"score":"close","cause":"other","reason":"Same answer."}`), nil
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 4})
	for range 40 {
		d.tick(t)
		advance(time.Minute)
	}
	report := d.report(t, d.adminA, run.ID)
	if report.State != "finished" || report.Counts.Scored != 4 || report.SecondsPerDraft == nil || *report.SecondsPerDraft != 2 {
		t.Fatalf("report = %+v, want 2 seconds a draft", report)
	}
}

func derefFloat(value *float64) float64 {
	if value == nil {
		return -1
	}
	return *value
}

// A cause that would fail every later call too stops the run where it is, keeping what it scored: a key the
// provider refuses mid-run.
func TestABacktestStopsWhenItsProviderRefusesItsKeyMidRun(t *testing.T) {
	d := newBacktestDesk(t)
	var mu sync.Mutex
	drafts := 0
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, sortSystemPrefix) {
			return fakeResponse(sortAnswer), nil
		}
		if strings.HasPrefix(request.System, draftSystemPrefix) {
			mu.Lock()
			drafts++
			n := drafts
			mu.Unlock()
			if n == 3 {
				return aiprovider.Response{}, &aiprovider.Error{Code: aiprovider.ErrorAuth}
			}
			return fakeResponse(`{"reply_text":"Open tray two.","source_ids":[],"missing_info":"","reply_needed":true}`), nil
		}
		return fakeResponse(`{"score":"close","cause":"other","reason":"Same."}`), nil
	}
	run := d.start(t, d.adminA, map[string]any{"sample_size": 6})
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	if report.State != "failed" || report.ErrorCode == nil || *report.ErrorCode != "auth" || report.Counts.Scored != 2 || report.Counts.Failed != 1 ||
		report.Counts.Pending != 3 {
		t.Fatalf("report = %+v counts %+v", report, report.Counts)
	}
	if drafts != 3 {
		t.Fatalf("draft calls = %d, want none after the key was refused", drafts)
	}
}

// The month's included AI running out mid-run stops it too, as ai_allowance_reached.
func TestABacktestStopsWhenTheAllowanceRunsOutMidRun(t *testing.T) {
	d := pricedBacktestDesk(t, 100)
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 6})
	// Two rows' draft and grade (and their sorts, when the run sorts), then the rest of the month goes to
	// other work.
	for d.count(t, `SELECT count(*) FROM ai_backtest_rows WHERE run_id=$1 AND state='scored'`, run.ID) < 2 {
		d.tick(t)
	}
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO ai_usage(workspace_id,feature,billed_to,provider_kind,provider_label,model,status,
			cost_micro_usd,started_at,finished_at) VALUES($1,'draft','server','anthropic','Colliedesk AI','claude-sonnet-5-5','ok',100000000,now(),now())`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	d.finish(t, d.workspaceA, run.ID)
	report := d.report(t, d.adminA, run.ID)
	if report.State != "failed" || report.ErrorCode == nil || *report.ErrorCode != "ai_allowance_reached" || report.Counts.Scored != 2 || report.Counts.Pending < 3 {
		t.Fatalf("report = %+v counts %+v", report, report.Counts)
	}
	stop, _ := ai.BacktestStopSentence(report)
	if !strings.Contains(stop.Head, "this month’s AI allowance is used up") {
		t.Fatalf("stop = %+v", stop)
	}
}

// The reply a run replays is the agent's first own reply: a channel's notice ("we got your message")
// before it is not one, and a conversation with only a notice is not replayed.
func TestABacktestReplaysTheAgentsFirstReplyNotAChannelsNotice(t *testing.T) {
	d := newBacktestDesk(t)
	at := time.Now().UTC().AddDate(0, 0, -1)
	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Noticed first"})
	d.message(t, d.workspaceA, conversation, "incoming", "My printer jams.", at)
	var notice, reply string
	if err := d.pool.QueryRow(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,notice_kind,created_at)
		VALUES($1,$2,'outgoing','We got your message.','received',$3) RETURNING id::text`, d.workspaceA, conversation, at.Add(time.Second)).Scan(&notice); err != nil {
		t.Fatal(err)
	}
	if err := d.pool.QueryRow(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,author_agent_id,created_at)
		VALUES($1,$2,'outgoing','Pull the paper out.',$3,$4) RETURNING id::text`, d.workspaceA, conversation, d.agentA, at.Add(time.Minute)).Scan(&reply); err != nil {
		t.Fatal(err)
	}
	only := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Only noticed"})
	d.message(t, d.workspaceA, only, "incoming", "Hello?", at)
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,notice_kind,created_at)
		VALUES($1,$2,'outgoing','We got your message.','received',$3)`, d.workspaceA, only, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{conversation, only} {
		kbCall(t, d.api, http.MethodPatch, "/api/v1/conversations/"+id, map[string]any{"status": "resolved"}, d.adminA, http.StatusOK, nil)
	}
	run := d.start(t, d.adminA, nil)
	var replayed string
	if err := d.pool.QueryRow(context.Background(), `SELECT reply_message_id::text FROM ai_backtest_rows WHERE run_id=$1 AND conversation_id=$2`, run.ID,
		conversation).Scan(&replayed); err != nil || replayed != reply {
		t.Fatalf("replayed reply = %q (%v), want the agent's %q, not the notice %q", replayed, err, reply, notice)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_backtest_rows WHERE run_id=$1 AND conversation_id=$2`, run.ID, only); n != 0 {
		t.Fatal("a conversation with only a notice was replayed")
	}
}

// kb_left_out counts the published articles edited after the earliest reply replayed: an article edited
// between two replies is left out of the replays before its edit, so it counts.
func TestKnowledgeLeftOutCountsArticlesEditedAfterTheEarliestReply(t *testing.T) {
	d := newBacktestDesk(t)
	collection := kbCollection(t, d.api, d.adminA, map[string]any{"name": "More"}).ID
	between := kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": collection, "title": "Edited between", "body_md": "Between.", "status": "published"})
	// The replies were sent 30 days ago, a minute apart over 22 minutes: edited 30 days ago plus 10 minutes is
	// after the earliest and before the latest.
	var earliest time.Time
	if err := d.pool.QueryRow(context.Background(), `SELECT min(m.created_at) FROM messages m WHERE m.workspace_id=$1 AND m.kind='outgoing'
		AND m.conversation_id=ANY($2::uuid[])`, d.workspaceA, d.replayed).Scan(&earliest); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE kb_articles SET updated_at=$2 WHERE id=$1`, between.ID, earliest.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	run := d.start(t, d.adminA, nil)
	// The article edited yesterday and the one edited between the replies.
	if run.KBLeftOut != 2 {
		t.Fatalf("kb_left_out = %d, want 2", run.KBLeftOut)
	}
}

// A refused judge says which input to fix.
func TestARefusedJudgeSaysWhichInputToFix(t *testing.T) {
	d := newBacktestDesk(t)
	for query, want := range map[string]string{
		"judge_source=provider&judge_model=m": "Send judge.provider_id",
		"judge_source=nowhere&judge_model=m":  "judge.source is server or provider",
		"judge_source=provider&judge_provider_id=00000000-0000-4000-8000-000000000001&judge_model=m": "No provider with that judge.provider_id",
	} {
		response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?"+query, nil, d.adminA, nil)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), want) {
			t.Fatalf("%s: %d %s, want %q", query, response.Code, response.Body.String(), want)
		}
	}
}

// R30: a run that finished with every grade failed scored nothing: its email says so, with no share.
func TestABacktestThatScoredNothingSaysSoInItsEmail(t *testing.T) {
	mail := &backtestMailbox{}
	d := newBacktestDesk(t, withBacktestMail(mail))
	d.answer(func(aiprovider.Request) string { return `{"score":"great","cause":"other","reason":"?"}` })
	run := d.start(t, d.adminA, map[string]any{"sample_size": 3})
	d.finish(t, d.workspaceA, run.ID)
	d.tick(t)
	report := d.report(t, d.adminA, run.ID)
	if report.State != "finished" || report.Counts.Scored != 0 || report.Counts.Failed != 3 {
		t.Fatalf("report = %+v", report.Counts)
	}
	if len(mail.sent) != 1 || !strings.Contains(mail.sent[0], "Subject: AI backtest: no draft scored") || strings.Contains(mail.sent[0], "0 of 0") ||
		strings.Contains(mail.sent[0], "0%") {
		t.Fatalf("email:\n%v", mail.sent)
	}
}

// F2 (smoke): with no AI provider at all (and none on the server), a start says to add one first.
func TestABacktestWithoutAnyProviderSaysToAddOneFirst(t *testing.T) {
	fake := &aiprovider.Fake{}
	api, service, _, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.AI = fakeAIConfig(fake) })
	admin := createSession(t, api, service, "No Provider Desk", "admin@no-provider.example.com")
	for _, response := range []*httptest.ResponseRecorder{
		request(t, api, http.MethodGet, "/api/v1/ai/backtests/estimate", nil, admin, nil),
		request(t, api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": nil}, admin, nil),
	} {
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "ai_feature_off") ||
			!strings.Contains(response.Body.String(), "Add provider") {
			t.Fatalf("no provider: %d %s", response.Code, response.Body.String())
		}
	}
}
