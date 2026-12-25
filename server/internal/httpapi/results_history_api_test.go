package httpapi_test

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const historyPath = "/api/v1/results/history"

// historyDesk is an import drafts desk whose import finished 90 days into its history: the printer jams
// have a published article, three questions asked 6 times each have none, and the history was counted.
type historyDesk struct{ importDraftsDesk }

func newHistoryDesk(t *testing.T, configure ...func(*httpapi.Config)) historyDesk {
	t.Helper()
	d := historyDesk{newImportDraftsDesk(t, configure...)}
	d.backdateOldest(t)
	// The printer article came over from the old help desk: it was there before the tickets.
	d.exec(t, `UPDATE kb_articles SET created_at=now()-interval '200 days', published_at=now()-interval '200 days'
		WHERE workspace_id=$1 AND title='Printer jam tray'`, d.workspaceA)
	d.importFinished(t)
	d.markImported(t, "OK")
	d.count(t)
	return d
}

// backdateOldest makes the history 90 days long, so a month's numbers are given.
func (d historyDesk) backdateOldest(t *testing.T) {
	t.Helper()
	d.exec(t, `UPDATE conversations SET created_at=now()-interval '89 days' WHERE id=$1`, d.resolved[0])
}

func (d historyDesk) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (d historyDesk) inTx(t *testing.T, run func(context.Context, pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error { return run(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

func (d historyDesk) markImported(t *testing.T, status string) {
	t.Helper()
	d.inTx(t, func(ctx context.Context, tx pgx.Tx) error {
		return results.MarkImportFinished(ctx, tx, d.workspaceA, importDraftsSource, status, "", time.Now().Add(time.Minute))
	})
}

// count is one pass of the results worker, with every history due.
func (d historyDesk) count(t *testing.T) {
	t.Helper()
	worker := results.NewWorker(database.New(d.pool))
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (d historyDesk) history(t *testing.T, token string) results.HistoryPage {
	t.Helper()
	var page results.HistoryPage
	kbCall(t, d.api, http.MethodGet, historyPath, nil, token, http.StatusOK, &page)
	return page
}

func (d historyDesk) change(t *testing.T, body map[string]any) results.HistoryPage {
	t.Helper()
	var page results.HistoryPage
	kbCall(t, d.api, http.MethodPatch, historyPath, body, d.adminA, http.StatusOK, &page)
	return page
}

// backtest stores a backtest of the workspace in the state given.
func (d historyDesk) backtest(t *testing.T, state string) {
	t.Helper()
	d.exec(t, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,
			draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at)
		VALUES($1,$2,'manual','current',20,20,41,41,'server','AI','model','low','server','AI','model','v1',now(),
			CASE WHEN $2 IN ('queued','running') THEN NULL ELSE now() END)`, d.workspaceA, state)
}

// scoredBacktest stores a finished backtest that scored 20 imported tickets, all close.
func (d historyDesk) scoredBacktest(t *testing.T) {
	t.Helper()
	d.backtest(t, "finished")
	d.exec(t, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,score,has_missing_info)
		SELECT c.workspace_id,(SELECT id FROM ai_backtest_runs WHERE workspace_id=$1 ORDER BY created_at DESC, id LIMIT 1),c.id,
			row_number() OVER (ORDER BY c.id),m.id,now(),'scored','close',false
		FROM conversations c JOIN LATERAL (SELECT id FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id
			AND m.kind='outgoing' LIMIT 1) m ON true
		WHERE c.workspace_id=$1 AND c.status='resolved' ORDER BY c.id LIMIT 20`, d.workspaceA)
}

// answer writes the article of the question the import found, as published or as a draft.
func (d historyDesk) answer(t *testing.T, question, status string) {
	t.Helper()
	gap := queryString(t, d.pool, `SELECT id::text FROM kb_gaps WHERE workspace_id=$1 AND title ILIKE '%'||$2||'%'`, d.workspaceA, question)
	if _, err := store.New(d.pool).CreateKBArticle(context.Background(), d.workspaceA, store.Actor{}, store.KBArticleInput{CollectionID: d.collection,
		Title: question, BodyMD: "Open Settings.", Status: status, GapID: gap}); err != nil {
		t.Fatal(err)
	}
}

func step(t *testing.T, page results.HistoryPage, key string) results.HistoryStep {
	t.Helper()
	for _, step := range page.Switch.Steps {
		if step.Key == key {
			return step
		}
	}
	t.Fatalf("no step %q in %+v", key, page.Switch.Steps)
	return results.HistoryStep{}
}

func stepDetail(step results.HistoryStep) string {
	if step.Detail == nil {
		return step.Status
	}
	return step.Status + " " + *step.Detail
}

// Without the minutes a reply takes there is no hour anywhere; a typed number gives the total at once, and
// can be taken back.
func TestHistoryTypedMinutesCanBeTakenBack(t *testing.T) {
	d := newHistoryDesk(t)
	d.answer(t, importDraftsQuestions[0], "draft")
	d.count(t)
	page := d.history(t, d.adminA)
	if page.State != "ready" || page.Articles.State != "ready" || page.Articles.TicketsAMonth == nil || page.Window.Days != 90 {
		t.Fatalf("history = %+v %+v", page, page.Articles)
	}
	if page.Minutes.Value != nil || page.HoursAMonth != nil || page.Articles.HoursAMonth != nil || page.Drafts.HoursAMonth != nil {
		t.Fatalf("hours without minutes: %+v %+v", page.Minutes, page.Articles)
	}

	typed := d.change(t, map[string]any{"minutes_per_reply": 90})
	want := math.Round(float64(*page.Articles.TicketsAMonth)*90/60*10) / 10
	if typed.Minutes.From == nil || *typed.Minutes.From != "typed" || typed.HoursAMonth == nil || *typed.HoursAMonth != want || want == 0 {
		t.Fatalf("typed minutes = %+v, hours %v, want %v", typed.Minutes, typed.HoursAMonth, want)
	}
	back := d.change(t, map[string]any{"minutes_per_reply": nil})
	if back.Minutes.Value != nil || back.HoursAMonth != nil {
		t.Fatalf("minutes taken back = %+v, hours %v", back.Minutes, back.HoursAMonth)
	}

	for _, body := range []any{map[string]any{}, map[string]any{"minutes_per_reply": 0}, map[string]any{"minutes_per_reply": 481},
		map[string]any{"minutes_per_reply": "six"}, map[string]any{"minutes": 6}, map[string]any{"old_desk_renews_on": "2020-01-01"},
		map[string]any{"old_desk_renews_on": "soon"}, map[string]any{"old_desk_cancelled": nil},
		map[string]any{"switch_step": map[string]any{"key": "email", "skipped": true}}, map[string]any{"switch_step": map[string]any{"key": "domain"}}} {
		if response := request(t, d.api, http.MethodPatch, historyPath, body, d.adminA, nil); response.Code != http.StatusBadRequest {
			t.Errorf("PATCH %v = %d %s, want 400", body, response.Code, response.Body.String())
		}
	}
	agent := joinWithRole(t, d.api, d.adminA, "history-agent@draft-a.example.com", "agent")
	d.history(t, agent)
	if response := request(t, d.api, http.MethodPatch, historyPath, map[string]any{"minutes_per_reply": 5}, agent, nil); response.Code != http.StatusForbidden {
		t.Fatalf("an agent changed the history: %d %s", response.Code, response.Body.String())
	}
}

// While the questions are read, or a backtest runs, the part being worked out shows no number and there is
// no total.
func TestHistoryNeverShowsANumberWhileAPartIsRunning(t *testing.T) {
	d := historyDesk{newImportDraftsDesk(t)}
	d.backdateOldest(t)
	d.inTx(t, func(ctx context.Context, tx pgx.Tx) error {
		return store.QueueKBImportDrafts(ctx, tx, d.workspaceA, importDraftsSource, "OK", time.Now().Add(time.Minute))
	})
	d.markImported(t, "OK")
	d.change(t, map[string]any{"minutes_per_reply": 10})

	reading := func(when string) {
		t.Helper()
		page := d.history(t, d.adminA)
		a := page.Articles
		if page.State != "computing" || a.State != "computing" || a.Tickets != nil || a.Uncovered != nil || a.TicketsAMonth != nil || a.HoursAMonth != nil ||
			page.HoursAMonth != nil || page.Totals.Questions != nil || page.Totals.Tickets != nil || page.Totals.RepeatTickets != nil ||
			len(page.Questions) != 0 || page.QuestionsTotal != 0 {
			t.Fatalf("%s: %+v articles %+v totals %+v", when, page, a, page.Totals)
		}
	}
	reading("before the first count")
	d.count(t)
	reading("while the questions are read")
	page := d.history(t, d.adminA)
	if page.Articles.Progress == nil || page.Articles.Progress.Total < 20 || step(t, page, "answers").Status != "running" {
		t.Fatalf("progress = %+v, answers %+v", page.Articles.Progress, step(t, page, "answers"))
	}
	if _, err := store.New(d.pool).BuildKBGaps(context.Background()); err != nil {
		t.Fatal(err)
	}
	reading("read, not yet counted again")
	d.count(t)
	ready := d.history(t, d.adminA)
	if ready.State != "ready" || ready.HoursAMonth == nil {
		t.Fatalf("after the read = %+v", ready)
	}

	d.backtest(t, "running")
	for _, when := range []string{"before the count", "after the count"} {
		page = d.history(t, d.adminA)
		b := page.Drafts
		if page.State != "computing" || b.State != "computing" || b.Progress == nil || b.Progress.Total != 20 || b.Close != nil || b.Scored != nil ||
			b.Tickets != nil || b.HoursAMonth != nil || page.HoursAMonth != nil {
			t.Fatalf("%s: %+v drafts %+v hours %v", when, page.State, b, page.HoursAMonth)
		}
		if page.Articles.HoursAMonth == nil {
			t.Fatalf("%s: the ready part lost its hours", when)
		}
		d.count(t)
	}
	d.exec(t, `UPDATE ai_backtest_runs SET state='cancelled', finished_at=now() WHERE workspace_id=$1`, d.workspaceA)
	if page = d.history(t, d.adminA); page.Drafts.State != "computing" || page.HoursAMonth != nil {
		t.Fatalf("stopped, not yet counted again: %+v %v", page.Drafts, page.HoursAMonth)
	}
	d.count(t)
	if page = d.history(t, d.adminA); page.Drafts.State != "too_few" || page.Drafts.Close != nil || page.HoursAMonth == nil {
		t.Fatalf("a run with nothing scored: %+v %v", page.Drafts, page.HoursAMonth)
	}
}

func TestHistoryLeavesOutAnUnpublishedArticle(t *testing.T) {
	d := newHistoryDesk(t)
	before := d.history(t, d.adminA)
	if before.Totals.StillAskedTickets == nil || before.Totals.StillAskedTickets.Count < 2 {
		t.Fatalf("the published article answers %+v", before.Totals.StillAskedTickets)
	}
	id := queryString(t, d.pool, `SELECT id::text FROM kb_articles WHERE workspace_id=$1 AND title='Printer jam tray'`, d.workspaceA)
	d.exec(t, `UPDATE kb_articles SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	d.count(t)
	after := d.history(t, d.adminA)
	if after.Totals.StillAskedTickets.Count != 0 || after.Totals.ArticlesStillAsked == nil || *after.Totals.ArticlesStillAsked != 0 {
		t.Fatalf("after the article went: %+v %+v", after.Articles.Tickets, after.Totals)
	}
}

func TestHistoryCountsATicketOnceAfterImportingAgain(t *testing.T) {
	d := newHistoryDesk(t)
	before := d.history(t, d.adminA)
	// A ticket of another help desk is not part of this history.
	contact := create(t, d.api, d.adminA, "/api/v1/contacts", map[string]any{"name": "Other", "email": "other-desk@customer-a.example"})
	other := seedResolvedConversation(t, d.api, d.pool, d.adminA, d.workspaceA, contact, importDraftsQuestions[0], "please help", "note", "done")
	d.exec(t, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,'helpscout:account:2','ticket','1',$2,'done')`,
		d.workspaceA, other)
	d.importFinished(t)
	d.markImported(t, "OK")
	d.count(t)
	after := d.history(t, d.adminA)
	counts := func(p results.HistoryPage) [4]int {
		return [4]int{p.Totals.Tickets.Count, p.Totals.RepeatTickets.Count, p.Articles.Tickets.Count, p.Articles.Uncovered.Count}
	}
	if counts(before) != counts(after) || counts(after)[1] > counts(after)[0] || counts(after)[2]+counts(after)[3] > counts(after)[1] {
		t.Fatalf("imported twice: %v then %v", counts(before), counts(after))
	}
}

func TestHistoryOfAFailedImport(t *testing.T) {
	d := newHistoryDesk(t)
	d.markImported(t, "FAILED")
	for _, when := range []string{"before the count", "after the count"} {
		page := d.history(t, d.adminA)
		if page.State != "failed" || page.Totals.Tickets != nil || page.Articles.Tickets != nil || page.SnapshotID != nil ||
			page.HoursAMonth != nil || page.Measured != nil || stepDetail(step(t, page, "import")) != "todo import_failed" {
			t.Fatalf("%s: a failed import = %+v, import %+v", when, page, step(t, page, "import"))
		}
		d.count(t)
	}
}

func TestSwitchStepCanBeSkippedAndBroughtBack(t *testing.T) {
	d := newHistoryDesk(t)
	skip := func(skipped bool) results.HistoryPage {
		return d.change(t, map[string]any{"switch_step": map[string]any{"key": "domain", "skipped": skipped}})
	}
	if got := stepDetail(step(t, skip(true), "domain")); got != "skipped skipped_by_team" {
		t.Fatalf("skipped = %s", got)
	}
	if got := stepDetail(step(t, skip(false), "domain")); got != "todo" {
		t.Fatalf("brought back = %s", got)
	}

	done := d.change(t, map[string]any{"old_desk_cancelled": true})
	if step(t, done, "cancel").Status != "done" || done.Switch.CancelledAt == nil {
		t.Fatalf("cancelled = %+v", done.Switch)
	}
	undone := d.change(t, map[string]any{"old_desk_cancelled": false})
	if step(t, undone, "cancel").Status != "todo" || undone.Switch.CancelledAt != nil {
		t.Fatalf("taken back = %+v", undone.Switch)
	}
	date := time.Now().UTC().AddDate(0, 1, 0).Format(time.DateOnly)
	if set := d.change(t, map[string]any{"old_desk_renews_on": date}); set.Switch.RenewsOn == nil || *set.Switch.RenewsOn != date {
		t.Fatalf("renews_on = %v, want %s", set.Switch.RenewsOn, date)
	}
	if cleared := d.change(t, map[string]any{"old_desk_renews_on": nil}); cleared.Switch.RenewsOn != nil {
		t.Fatalf("renews_on stayed %v", cleared.Switch.RenewsOn)
	}
}

func TestSwitchChecklistFollowsTheWorkspace(t *testing.T) {
	d := newHistoryDesk(t)
	page := d.history(t, d.adminA)
	keys := []string{}
	for _, s := range page.Switch.Steps {
		keys = append(keys, s.Key)
	}
	if got := len(keys); got != 6 || keys[0] != "import" || keys[5] != "cancel" {
		t.Fatalf("steps = %v", keys)
	}
	// The offer of the import waits for someone to start it.
	if step(t, page, "import").Status != "done" || step(t, page, "answers").Status != "todo" || step(t, page, "domain").Status != "todo" ||
		step(t, page, "email").Status != "todo" || step(t, page, "cancel").URL != nil {
		t.Fatalf("switch = %+v", page.Switch.Steps)
	}
	joinWithRole(t, d.api, d.adminA, "joiner@draft-a.example.com", "agent")
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "Help", "locale": "en"}, d.adminA, http.StatusOK, nil)
	d.exec(t, `INSERT INTO help_center_domains(workspace_id,hostname,token,status,verified_at,claim)
		VALUES($1,'help.draft-a.example','00000000000000000000000000000001','active',now(),'000000000000000000000001')`, d.workspaceA)
	page = d.history(t, d.adminA)
	if step(t, page, "invite").Status != "done" || step(t, page, "domain").Status != "done" {
		t.Fatalf("after a teammate and a domain: %+v", page.Switch.Steps)
	}
}

func TestHistoryIsPerWorkspace(t *testing.T) {
	d := newHistoryDesk(t)
	mine := d.change(t, map[string]any{"minutes_per_reply": 10})
	other := d.history(t, d.adminB)
	if other.State != "none" || other.SnapshotID != nil || other.Totals.Tickets != nil || other.Minutes.Value != nil || len(other.Questions) != 0 {
		t.Fatalf("another workspace reads %+v", other)
	}
	for _, result := range []string{mine.Totals.Tickets.Result, mine.Questions[0].Result} {
		if code, listed := listedIDs(t, d.api, d.adminB, "result="+result); code != http.StatusGone || listed != nil {
			t.Fatalf("another workspace opens %s: %d %v", result, code, listed)
		}
	}
	// B imports from a source of the same name; each counts its own.
	conversation := seedResolvedConversation(t, d.api, d.pool, d.adminB, d.workspaceB,
		create(t, d.api, d.adminB, "/api/v1/contacts", map[string]any{"name": "B", "email": "b@customer-b.example"}), "Reset my password", "please", "note", "Done.")
	d.exec(t, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,$2,'ticket','1',$3,'done')`,
		d.workspaceB, importDraftsSource, conversation)
	d.inTx(t, func(ctx context.Context, tx pgx.Tx) error {
		return results.MarkImportFinished(ctx, tx, d.workspaceB, importDraftsSource, "OK", "", time.Now().Add(time.Minute))
	})
	d.count(t)
	other = d.history(t, d.adminB)
	if other.Totals.Tickets != nil && other.Totals.Tickets.Count != 1 || other.Minutes.Value != nil {
		t.Fatalf("B counts %+v", other.Totals.Tickets)
	}
	if again := d.history(t, d.adminA); again.Totals.Tickets.Count != mine.Totals.Tickets.Count {
		t.Fatalf("A counts %d, then %d after B imported", mine.Totals.Tickets.Count, again.Totals.Tickets.Count)
	}
}

func TestHistoryHidesQuestionWordsWithoutTheKnowledgePermission(t *testing.T) {
	d := newHistoryDesk(t)
	kbCall(t, d.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Numbers", "permissions": []string{"results:read"}}, d.adminA, http.StatusCreated, nil)
	_, link := createContractInviteRole(t, d, "numbers@draft-a.example.com", "Numbers")
	reader := redeemLabelled(t, d.api, link, "Numbers")
	page := d.history(t, reader)
	if len(page.Questions) == 0 {
		t.Fatal("no questions")
	}
	for _, q := range page.Questions {
		if q.Title != nil || q.Article != nil {
			t.Fatalf("a reader without kb_articles:read sees %+v", q)
		}
	}
	if q := d.history(t, d.adminA).Questions[0]; q.Title == nil || *q.Title == "" {
		t.Fatalf("an admin sees no title: %+v", q)
	}
}

func createContractInviteRole(t *testing.T, d historyDesk, email, role string) (string, string) {
	t.Helper()
	var created struct {
		Invite struct {
			ID string `json:"id"`
		} `json:"invite"`
		URL string `json:"url"`
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": email, "roles": []string{role}}, d.adminA, http.StatusCreated, &created)
	return created.Invite.ID, created.URL
}

func TestHistoryOfAnOlderImportAsksToImportAgain(t *testing.T) {
	d := historyDesk{newImportDraftsDesk(t)}
	d.backdateOldest(t)
	d.markImported(t, "OK")
	d.count(t)
	d.change(t, map[string]any{"minutes_per_reply": 10})
	page := d.history(t, d.adminA)
	if page.Articles.State != "import_again" || page.Articles.Tickets != nil || page.Articles.TicketsAMonth != nil ||
		page.Totals.Questions != nil || page.HoursAMonth != nil || page.Totals.Tickets == nil {
		t.Fatalf("an older import = %+v %+v %+v", page, page.Articles, page.Totals)
	}
}

func TestUndoForgetsTheHistory(t *testing.T) {
	d := newHistoryDesk(t)
	before := d.history(t, d.adminA)
	d.inTx(t, func(ctx context.Context, tx pgx.Tx) error {
		if err := results.MarkImportUndone(ctx, tx, d.workspaceA, importDraftsSource); err != nil {
			return err
		}
		return store.ForgetKBImportDrafts(ctx, tx, d.workspaceA, importDraftsSource)
	})
	page := d.history(t, d.adminA)
	if page.State != "none" || page.SnapshotID != nil || page.Totals.Tickets != nil {
		t.Fatalf("after the undo = %+v", page)
	}
	if code, listed := listedIDs(t, d.api, d.adminA, "result="+before.Totals.Tickets.Result); code != http.StatusGone || listed != nil {
		t.Fatalf("the undone history still opens %d %v", code, listed)
	}
}

// Measured numbers are there once a plan is paid; a server that sells none shows them from the import.
func TestHistoryMeasuredNeedsAPaidPlanOnlyWhereOneIsSold(t *testing.T) {
	selfHosted := newHistoryDesk(t)
	page := selfHosted.change(t, map[string]any{"minutes_per_reply": 30})
	if page.Measured == nil || page.Measured.Hours == nil || *page.Measured.Hours != 0 || page.Measured.RequestsAvoided.To.IsZero() ||
		page.Switch.Steps == nil {
		t.Fatalf("a server without billing: %+v", page.Measured)
	}

	fake := newFakePolarAPI(t)
	cloud := newHistoryDesk(t, func(config *httpapi.Config) { config.Billing = fake.config() })
	if page = cloud.history(t, cloud.adminA); page.Measured != nil || len(page.Switch.Steps) != 6 {
		t.Fatalf("on trial: measured %+v", page.Measured)
	}
	cloud.exec(t, `INSERT INTO workspace_billing(workspace_id,polar_subscription_id,plan,polar_customer_id,status,current_period_end,source_modified_at)
		VALUES($1::uuid,'sub_history','founding','cus_history','active',now() + interval '20 days',now())`, cloud.workspaceA)
	if page = cloud.history(t, cloud.adminA); page.Measured == nil || page.Articles.Tickets == nil {
		t.Fatalf("paid: measured %+v, estimates %+v", page.Measured, page.Articles)
	}
}

// What the team typed into the history leaves with the export.
func TestHistorySettingsLeaveWithTheExport(t *testing.T) {
	d := newHistoryDesk(t)
	date := time.Now().UTC().AddDate(0, 2, 0).Format(time.DateOnly)
	d.change(t, map[string]any{"minutes_per_reply": 7.5, "old_desk_renews_on": date, "old_desk_cancelled": true,
		"switch_step": map[string]any{"key": "domain", "skipped": true}})
	export := func(token string) []map[string]any {
		t.Helper()
		response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, token, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("export = %d", response.Code)
		}
		return ndjsonLines(t, unzip(t, response.Body.Bytes())["results-history.ndjson"])
	}
	lines := export(d.adminA)
	if len(lines) != 1 || lines[0]["minutes_per_reply"] != 7.5 || lines[0]["old_desk_renews_on"] != date || lines[0]["old_desk_cancelled_at"] == nil ||
		len(lines[0]["skipped_steps"].([]any)) != 1 || lines[0]["updated_by_agent_id"] == nil {
		t.Fatalf("results-history.ndjson = %v", lines)
	}
	if other := export(d.adminB); len(other) != 0 {
		t.Fatalf("another workspace exports %v", other)
	}
}

// A share link shows the history's totals: no id, no word of a customer, no plan and no checklist.
func TestShareLinkShowsTheHistoryTotalsOnly(t *testing.T) {
	d := newHistoryDesk(t)
	mine := d.change(t, map[string]any{"minutes_per_reply": 10, "old_desk_renews_on": time.Now().UTC().AddDate(0, 1, 0).Format(time.DateOnly)})
	token := createShareLink(t, d.api, d.adminA)
	opened := openShared(t, d.api, token)
	if opened.Code != http.StatusOK {
		t.Fatalf("shared = %d %s", opened.Code, opened.Body.String())
	}
	validateContractResponse(t, newRequest(t, http.MethodPost, "/api/v1/results/shared", map[string]any{"token": token}, "", nil), opened)
	var document struct {
		History map[string]any `json:"history"`
	}
	decode(t, opened, &document)
	keys := map[string]bool{}
	keysOf("", document.History, keys)
	want := []string{"source_name", "window", "window.from", "window.to", "window.days", "minutes", "minutes.value", "hours_a_month",
		"articles", "articles.tickets_a_month", "articles.hours_a_month", "drafts", "drafts.tickets_a_month", "drafts.hours_a_month", "drafts.close_percent",
		"totals", "totals.tickets", "totals.questions", "totals.repeat_tickets", "totals.drafts_ready", "totals.articles_still_asked"}
	got := slices.Sorted(maps.Keys(keys))
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("shared history holds %v, want %v", got, want)
	}
	if document.History["hours_a_month"] != *mine.HoursAMonth || document.History["totals"].(map[string]any)["tickets"] != float64(mine.Totals.Tickets.Count) {
		t.Fatalf("shared history = %v, the page says %v %+v", document.History, *mine.HoursAMonth, mine.Totals.Tickets)
	}
	for _, secret := range []string{"password", "Printer", "ORCHID", "history.", *mine.SnapshotID, mine.Questions[0].ID, *mine.Switch.RenewsOn} {
		if strings.Contains(opened.Body.String(), secret) {
			t.Fatalf("shared answer contains %q: %s", secret, opened.Body.String())
		}
	}
}

// An article written after a question's tickets is not "still asked": those customers never saw it, also
// after the import runs again. It reads as published.
func TestHistoryStillAskedOnlyForTicketsAfterTheArticle(t *testing.T) {
	d := newHistoryDesk(t)
	before := d.history(t, d.adminA)
	if before.Totals.ArticlesStillAsked == nil || *before.Totals.ArticlesStillAsked != 1 {
		t.Fatalf("the printer article: %+v", before.Totals)
	}
	gap := queryString(t, d.pool, `SELECT id::text FROM kb_gaps WHERE workspace_id=$1 AND title ILIKE '%Refund an order%'`, d.workspaceA)
	if _, err := store.New(d.pool).CreateKBArticle(context.Background(), d.workspaceA, store.Actor{}, store.KBArticleInput{CollectionID: d.collection,
		Title: "Refund an order", BodyMD: "Open the order.", Status: "published", GapID: gap}); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"published", "imported again"} {
		d.count(t)
		page := d.history(t, d.adminA)
		if *page.Totals.ArticlesStillAsked != 1 || page.Totals.StillAskedTickets.Count != before.Totals.StillAskedTickets.Count {
			t.Fatalf("%s: still asked %d articles, %d tickets, want as before %d", when, *page.Totals.ArticlesStillAsked,
				page.Totals.StillAskedTickets.Count, before.Totals.StillAskedTickets.Count)
		}
		states := map[string]int{}
		for _, q := range page.Questions {
			states[q.State]++
		}
		if states["article"] != 1 || states["published"] != 1 {
			t.Fatalf("%s: question states %v", when, states)
		}
		d.importFinished(t)
		d.markImported(t, "OK")
	}
}

// A ticket marked as spam or deleted leaves the numbers with the next count, as it leaves their lists.
func TestHistoryFollowsSpamAndDeletion(t *testing.T) {
	d := newHistoryDesk(t)
	spam, gone := d.topics["Refund an order"][0], d.topics["Refund an order"][1]
	check := func(when string, want int) {
		t.Helper()
		d.count(t)
		page := d.history(t, d.adminA)
		for name, count := range map[string]*results.HistoryCount{"tickets": page.Totals.Tickets, "repeat": page.Totals.RepeatTickets} {
			code, ids := listedIDs(t, d.api, d.adminA, "page_size=100&result="+count.Result)
			if code != http.StatusOK || len(ids) != count.Count {
				t.Fatalf("%s: %s says %d, opens %d (%d)", when, name, count.Count, len(ids), code)
			}
		}
		if page.Totals.Tickets.Count != want {
			t.Fatalf("%s: tickets = %d, want %d", when, page.Totals.Tickets.Count, want)
		}
	}
	all := d.history(t, d.adminA).Totals.Tickets.Count
	d.exec(t, `UPDATE conversations SET status='spam' WHERE id=$1`, spam)
	check("spam", all-1)
	d.exec(t, `DELETE FROM conversations WHERE id=$1`, gone)
	check("deleted", all-2)
	// One out of spam and another into it: the same number of tickets, not the same ones.
	d.exec(t, `UPDATE conversations SET status='resolved' WHERE id=$1`, spam)
	d.exec(t, `UPDATE conversations SET status='spam' WHERE id=$1`, d.topics["Refund an order"][2])
	check("swapped", all-2)
}

// "Publish the answers" is to do only while Knowledge gaps has something to press: with nothing offered,
// every question dismissed or the offer gone from that page, the step is not left open.
func TestSwitchAnswersEndsWhenThereIsNothingToReview(t *testing.T) {
	t.Run("no question without an article", func(t *testing.T) {
		d := historyDesk{newImportDraftsDesk(t)}
		for _, question := range importDraftsQuestions {
			kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": d.collection, "title": question, "body_md": "x", "status": "published"})
		}
		d.importFinished(t)
		d.markImported(t, "OK")
		d.count(t)
		if got := stepDetail(step(t, d.history(t, d.adminA), "answers")); got != "skipped no_offer" {
			t.Fatalf("answers = %s", got)
		}
	})
	t.Run("every question dismissed", func(t *testing.T) {
		d := newHistoryDesk(t)
		if got := stepDetail(step(t, d.history(t, d.adminA), "answers")); got != "todo" {
			t.Fatalf("answers = %s", got)
		}
		for _, topic := range d.offer(t, d.adminA).Topics {
			kbCall(t, d.api, http.MethodPatch, "/api/v1/kb/gaps/"+topic.GapID, map[string]any{"status": "dismissed"}, d.adminA, http.StatusOK, nil)
		}
		if got := stepDetail(step(t, d.history(t, d.adminA), "answers")); got != "done" {
			t.Fatalf("answers = %s", got)
		}
		// Only the question with an article is left in the history.
		d.count(t)
		if page := d.history(t, d.adminA); page.Totals.Questions == nil || *page.Totals.Questions != 1 {
			t.Fatalf("questions after the dismissals = %+v", page.Totals.Questions)
		}
	})
	t.Run("the offer is no longer shown", func(t *testing.T) {
		d := newHistoryDesk(t)
		d.exec(t, `UPDATE kb_import_drafts SET created_at=now()-interval '40 days', finished_at=NULL WHERE workspace_id=$1`, d.workspaceA)
		if got := stepDetail(step(t, d.history(t, d.adminA), "answers")); got != "done" || d.offer(t, d.adminA) != nil {
			t.Fatalf("answers = %s, offer %v", got, d.offer(t, d.adminA))
		}
	})
}

// Hours are promised only for questions an article can still take: a draft, or an article published since.
// A still asked question is the drafts part's, every solved ticket is in one part, and each number opens
// its tickets.
func TestHistoryStillAskedQuestionIsPartOfTheDraftsPart(t *testing.T) {
	d := newHistoryDesk(t)
	d.answer(t, importDraftsQuestions[0], "published")
	d.answer(t, importDraftsQuestions[1], "draft")
	d.scoredBacktest(t)
	d.count(t)
	page := d.change(t, map[string]any{"minutes_per_reply": 60})

	states := map[string]int{}
	for _, q := range page.Questions {
		states[q.State]++
	}
	want := map[string]int{"article": 1, "published": 1, "draft": 1, "none": 1}
	if !maps.Equal(states, want) {
		t.Fatalf("question states = %v, want %v", states, want)
	}
	// Three questions of 6 tickets and the printer's of 10: the printer's (still asked) and the one without
	// an article are part 2's.
	opened := map[string][]string{}
	for name, row := range map[string]struct {
		count *results.HistoryCount
		want  int
	}{"article": {page.Articles.Tickets, 12}, "uncovered": {page.Articles.Uncovered, 6}, "drafts": {page.Drafts.Tickets, 16},
		"still asked": {page.Totals.StillAskedTickets, 10}, "tickets": {page.Totals.Tickets, 28}} {
		if row.count == nil || row.count.Count != row.want {
			t.Fatalf("%s = %+v, want %d", name, row.count, row.want)
		}
		code, ids := listedIDs(t, d.api, d.adminA, "page_size=100&result="+row.count.Result)
		if code != http.StatusOK || len(ids) != row.want {
			t.Fatalf("%s opens %d (%d), want %d", name, len(ids), code, row.want)
		}
		opened[name] = ids
	}
	both := slices.Concat(opened["article"], opened["drafts"])
	slices.Sort(both)
	if len(both) != 28 || len(slices.Compact(both)) != 28 {
		t.Fatalf("the two parts hold %d tickets, want 28 once each", len(slices.Compact(both)))
	}
	for _, id := range opened["still asked"] {
		if !slices.Contains(opened["drafts"], id) {
			t.Fatalf("still asked ticket %s is not in the drafts part", id)
		}
	}
	// 89 days of history: 12×30/89 = 4 tickets a month by articles, 16×30/89 = 5 by drafts that are all close.
	a, b := page.Articles, page.Drafts
	if a.TicketsAMonth == nil || *a.TicketsAMonth != 4 || b.TicketsAMonth == nil || *b.TicketsAMonth != 5 ||
		page.HoursAMonth == nil || *page.HoursAMonth != *a.HoursAMonth+*b.HoursAMonth || *a.HoursAMonth != 4 || *b.HoursAMonth != 2.5 {
		t.Fatalf("articles %v %v, drafts %v %v, total %v", a.TicketsAMonth, a.HoursAMonth, b.TicketsAMonth, b.HoursAMonth, page.HoursAMonth)
	}
}

// From and to are the days the history says: a short one starts at its oldest ticket, a long one 90 days
// before the import.
func TestHistoryWindowStartsWhereItsDaysDo(t *testing.T) {
	for _, row := range []struct{ age, days int }{{76, 76}, {200, 90}} {
		d := historyDesk{newImportDraftsDesk(t)}
		d.exec(t, `UPDATE conversations SET created_at=now()-make_interval(days => $2, hours => -1) WHERE id=$1`, d.resolved[0], row.age)
		d.importFinished(t)
		d.markImported(t, "OK")
		d.count(t)
		window := d.history(t, d.adminA).Window
		if window == nil || window.Days != row.days {
			t.Fatalf("%d days old: window %+v", row.age, window)
		}
		if got := int(math.Ceil(window.To.Sub(window.From).Hours() / 24)); got != row.days {
			t.Fatalf("%d days old: %s to %s is %d days, says %d", row.age, window.From, window.To, got, row.days)
		}
	}
}

// After another import nothing of the last count is shown until it is counted again, and the drafts part
// gives no tickets while the questions, whose rest it is, are not.
func TestHistoryShowsNoOldNumberAfterAnotherImport(t *testing.T) {
	d := newHistoryDesk(t)
	d.scoredBacktest(t)
	d.count(t)
	if page := d.history(t, d.adminA); page.Drafts.Tickets == nil || page.Articles.Tickets == nil {
		t.Fatalf("counted: %+v %+v", page.Articles, page.Drafts)
	}
	d.importFinished(t)
	page := d.history(t, d.adminA)
	a, b := page.Articles, page.Drafts
	if a.State != "computing" || a.Tickets != nil || a.TicketsAMonth != nil || page.Totals.Tickets != nil || page.State != "computing" {
		t.Fatalf("not counted again: %+v %+v", a, page.Totals)
	}
	if b.State != "ready" || b.Tickets != nil || b.TicketsAMonth != nil {
		t.Fatalf("the drafts part: %+v", b)
	}
}

// A reply the AI sent by itself and a notice the channel sends are not replies of the team.
func TestHistoryCountsOnlyTheTeamsReplies(t *testing.T) {
	d := newHistoryDesk(t)
	before := d.history(t, d.adminA).Articles.Uncovered.Count
	tickets := d.topics[importDraftsQuestions[0]]
	d.exec(t, `UPDATE messages SET notice_kind='received' WHERE workspace_id=$1 AND conversation_id=$2 AND kind='outgoing'`, d.workspaceA, tickets[0])
	draft := queryString(t, d.pool, `INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_at)
		VALUES($1,$2,'ready',true,'Try this',now(),true,true,true,now()) RETURNING id::text`, d.workspaceA, tickets[1])
	d.exec(t, `UPDATE messages SET ai_draft_id=$3 WHERE workspace_id=$1 AND conversation_id=$2 AND kind='outgoing'`, d.workspaceA, tickets[1], draft)
	d.exec(t, `UPDATE ai_drafts SET outcome='auto_sent',decided_at=now(),auto_check_wanted=false WHERE id=$1`, draft)
	d.importFinished(t)
	d.markImported(t, "OK")
	d.count(t)
	if got := d.history(t, d.adminA).Articles.Uncovered.Count; got != before-2 {
		t.Fatalf("tickets with a team reply and no article = %d, want %d", got, before-2)
	}
}

// Of the newest comparison, the first run that scored enough is used; a replay that checks auto-answer is
// no backtest.
func TestHistoryUsesTheRunThatScoredEnough(t *testing.T) {
	d := newHistoryDesk(t)
	d.backtest(t, "finished")
	d.scoredBacktest(t)
	d.exec(t, `UPDATE ai_backtest_runs r SET group_id=(SELECT group_id FROM ai_backtest_runs s WHERE s.workspace_id=r.workspace_id ORDER BY s.created_at, s.id LIMIT 1),
		group_position=CASE WHEN EXISTS (SELECT 1 FROM ai_backtest_rows b WHERE b.run_id=r.id) THEN 2 ELSE 1 END WHERE r.workspace_id=$1`, d.workspaceA)
	scored := queryString(t, d.pool, `SELECT DISTINCT run_id::text FROM ai_backtest_rows WHERE workspace_id=$1`, d.workspaceA)
	d.backtest(t, "finished")
	d.exec(t, `UPDATE ai_backtest_runs SET purpose='auto_answer_gate', created_at=now()+interval '1 minute'
		WHERE id=(SELECT id FROM ai_backtest_runs WHERE workspace_id=$1 ORDER BY created_at DESC, id LIMIT 1)`, d.workspaceA)
	d.count(t)
	page := d.history(t, d.adminA)
	if page.Drafts.State != "ready" || page.Drafts.BacktestID == nil || *page.Drafts.BacktestID != scored {
		t.Fatalf("drafts = %+v, want the run %s", page.Drafts, scored)
	}
}

// The old help desk's renewal is a day of the workspace's timezone: today there is allowed, yesterday not.
func TestHistoryRenewalDayIsTheWorkspaces(t *testing.T) {
	d := newHistoryDesk(t)
	// A zone whose date differs from UTC's right now: ahead of it from 10:00 UTC, behind it before.
	zone, ahead := "Etc/GMT+12", time.Now().UTC().Hour() >= 10
	if ahead {
		zone = "Pacific/Kiritimati"
	}
	d.exec(t, `UPDATE workspaces SET timezone=$2 WHERE id=$1`, d.workspaceA, zone)
	location, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	today, utc := time.Now().In(location).Format(time.DateOnly), time.Now().UTC().Format(time.DateOnly)
	date, want := today, http.StatusOK
	if ahead {
		date, want = utc, http.StatusBadRequest
	}
	if response := request(t, d.api, http.MethodPatch, historyPath, map[string]any{"old_desk_renews_on": date}, d.adminA, nil); response.Code != want {
		t.Fatalf("%s in %s = %d %s, want %d", date, zone, response.Code, response.Body.String(), want)
	}
}

// Reading the questions again replaces what the last read found an article answers.
func TestHistoryForgetsAnswersTheNewReadDoesNotFind(t *testing.T) {
	d := historyDesk{newImportDraftsDesk(t)}
	d.backdateOldest(t)
	// This article is there before the first read, so no gap links it to its tickets: only the read does.
	kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": d.collection, "title": importDraftsQuestions[0], "body_md": "Open Settings.", "status": "published"})
	answers := func(title string) bool {
		t.Helper()
		d.importFinished(t)
		d.markImported(t, "OK")
		d.count(t)
		return slices.ContainsFunc(d.history(t, d.adminA).Questions, func(q results.HistoryAsked) bool {
			return q.Article != nil && q.Article.Title == title
		})
	}
	if !answers(importDraftsQuestions[0]) {
		t.Fatal("the article answers nothing")
	}
	d.exec(t, `UPDATE kb_articles SET title='Office plants', body_md='Water them.', updated_at=now() WHERE workspace_id=$1 AND title=$2`, d.workspaceA, importDraftsQuestions[0])
	if answers("Office plants") {
		t.Fatal("the changed article still answers the tickets the new read did not give it")
	}
}

// "Still asked" counts from when customers could read the article: a draft's days do not count, and an
// article brought over from the old help desk was readable there since it was written.
func TestHistoryStillAskedCountsFromWhenTheArticleCouldBeRead(t *testing.T) {
	d := historyDesk{newImportDraftsDesk(t)}
	d.backdateOldest(t)
	d.exec(t, `UPDATE conversations SET created_at=now()-interval '1 hour' WHERE workspace_id=$1 AND id<>$2`, d.workspaceA, d.resolved[0])
	imported := func(title, status string) {
		t.Helper()
		d.inTx(t, func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.ImportKBArticle(ctx, tx, d.workspaceA, store.KBImportArticle{CollectionID: d.collection, Title: title, BodyMD: "Open Settings.",
				Status: status, SourceMeta: []byte(`{}`), CreatedAt: time.Now().AddDate(0, 0, -200), UpdatedAt: time.Now().Add(-10 * time.Minute)})
			return err
		})
	}
	publishToday := func(title string) {
		t.Helper()
		d.exec(t, `UPDATE kb_articles SET status='published', published_at=now(), updated_at=now() WHERE workspace_id=$1 AND title=$2`, d.workspaceA, title)
	}
	// Written here ten days ago, a draft while the tickets came.
	draft := importDraftsQuestions[0]
	kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": d.collection, "title": draft, "body_md": "Open Settings.", "status": "draft"})
	d.exec(t, `UPDATE kb_articles SET created_at=now()-interval '10 days' WHERE workspace_id=$1 AND title=$2`, d.workspaceA, draft)
	publishToday(draft)
	// Published in the old help desk, edited there after the tickets came.
	imported(importDraftsQuestions[1], "published")
	// A draft in the old help desk, published here.
	imported(importDraftsQuestions[2], "draft")
	publishToday(importDraftsQuestions[2])
	d.importFinished(t)
	d.markImported(t, "OK")
	d.count(t)
	states := map[string]string{}
	for _, q := range d.history(t, d.adminA).Questions {
		if q.Article != nil {
			states[q.Article.Title] = q.State
		}
	}
	for title, want := range map[string]string{draft: "published", importDraftsQuestions[1]: "article", importDraftsQuestions[2]: "published"} {
		if states[title] != want {
			t.Errorf("%s = %q, want %q (%v)", title, states[title], want, states)
		}
	}
}

// Importing again writes the source's newer article over the imported one: one that was published there
// from the start stays readable since it was written; one that was a draft there, only since it was published.
func TestHistoryStillAskedStaysAfterTheSourceImportsAgain(t *testing.T) {
	d := historyDesk{newImportDraftsDesk(t)}
	d.backdateOldest(t)
	d.exec(t, `UPDATE conversations SET created_at=now()-interval '1 hour' WHERE workspace_id=$1 AND id<>$2`, d.workspaceA, d.resolved[0])
	article := func(title, status string, updated time.Time) store.KBImportArticle {
		return store.KBImportArticle{CollectionID: d.collection, Title: title, BodyMD: "Open Settings.", Status: status, SourceMeta: []byte(`{}`),
			CreatedAt: time.Now().AddDate(-1, 0, 0), UpdatedAt: updated}
	}
	edited, drafted := importDraftsQuestions[0], importDraftsQuestions[1]
	ids := map[string]string{}
	d.inTx(t, func(ctx context.Context, tx pgx.Tx) (err error) {
		if ids[edited], err = store.ImportKBArticle(ctx, tx, d.workspaceA, article(edited, "published", time.Now().AddDate(0, -6, 0))); err != nil {
			return err
		}
		ids[drafted], err = store.ImportKBArticle(ctx, tx, d.workspaceA, article(drafted, "draft", time.Now().AddDate(0, -6, 0)))
		return err
	})
	// The source edited one and published the other after the tickets came.
	d.inTx(t, func(ctx context.Context, tx pgx.Tx) error {
		for title, id := range ids {
			if outcome, err := store.ReimportKBArticle(ctx, tx, d.workspaceA, id, article(title, "published", time.Now())); err != nil || outcome != store.KBReimported {
				return fmt.Errorf("import %s again: %s %w", title, outcome, err)
			}
		}
		return nil
	})
	d.importFinished(t)
	d.markImported(t, "OK")
	d.count(t)
	states := map[string]string{}
	for _, q := range d.history(t, d.adminA).Questions {
		if q.Article != nil {
			states[q.Article.Title] = q.State
		}
	}
	if states[edited] != "article" || states[drafted] != "published" {
		t.Fatalf("states = %v, want %s article and %s published", states, edited, drafted)
	}
}

// messagesImported puts the tickets' messages in the import's ledger, as an importer does, so an undo takes
// the tickets whole instead of keeping them as answered in Colliedesk.
func (d historyDesk) messagesImported(t *testing.T) {
	t.Helper()
	d.exec(t, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status)
		SELECT m.workspace_id,$2,'conversation',m.id::text,m.id,'done' FROM messages m
		JOIN import_items i ON i.workspace_id=m.workspace_id AND i.target_id=m.conversation_id AND i.source=$2 AND i.entity='ticket'
		WHERE m.workspace_id=$1`, d.workspaceA, importDraftsSource)
}

// The import step follows what is still imported. An undo removes every ticket of the account, whichever
// of its imports it names, so the step is to do again.
func TestSwitchImportStepFollowsTheImportedData(t *testing.T) {
	for name, undone := range map[string][]int{"the later import": {1}, "the first import": {0}, "both": {0, 1}} {
		t.Run(name, func(t *testing.T) {
			d := newHistoryDesk(t)
			var jobs []string
			for range 2 {
				jobs = append(jobs, queryString(t, d.pool, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,status,finished_at)
					VALUES($1,'import','freshdesk','acme.freshdesk.com',$2,'finished','full','OK',now()) RETURNING id::text`, d.workspaceA, importDraftsSource))
			}
			if got := stepDetail(step(t, d.history(t, d.adminA), "import")); got != "done" {
				t.Fatalf("imported twice: import = %s", got)
			}
			d.messagesImported(t)
			slug := queryString(t, d.pool, `SELECT slug FROM workspaces WHERE id=$1`, d.workspaceA)
			if _, err := freshdesk.Undo(context.Background(), d.pool, nil, freshdesk.UndoOptions{WorkspaceSlug: slug, Source: importDraftsSource}); err != nil {
				t.Fatal(err)
			}
			for _, i := range undone {
				d.exec(t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,undo_of,state,phase,finished_at)
					VALUES($1,'undo','freshdesk','acme.freshdesk.com',$2,$3,'finished','undo',now())`, d.workspaceA, importDraftsSource, jobs[i])
			}
			if got := stepDetail(step(t, d.history(t, d.adminA), "import")); got != "todo" {
				t.Fatalf("after the undo: import = %s", got)
			}
		})
	}
}

// Another help desk's tickets are still imported after the baseline's are undone.
func TestSwitchImportStepStaysDoneWhileATicketRemains(t *testing.T) {
	d := newHistoryDesk(t)
	d.exec(t, `INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,status,finished_at)
		VALUES($1,'import','freshdesk','other.freshdesk.com','freshdesk:account:2','finished','full','OK',now())`, d.workspaceA)
	contact := create(t, d.api, d.adminA, "/api/v1/contacts", map[string]any{"name": "Other", "email": "remains@customer-a.example"})
	other := seedResolvedConversation(t, d.api, d.pool, d.adminA, d.workspaceA, contact, "Something else", "please help", "note", "done")
	d.exec(t, `INSERT INTO import_items(workspace_id,source,entity,source_id,target_id,status) VALUES($1,'freshdesk:account:2','ticket','1',$2,'done')`,
		d.workspaceA, other)
	d.messagesImported(t)
	slug := queryString(t, d.pool, `SELECT slug FROM workspaces WHERE id=$1`, d.workspaceA)
	if _, err := freshdesk.Undo(context.Background(), d.pool, nil, freshdesk.UndoOptions{WorkspaceSlug: slug, Source: importDraftsSource}); err != nil {
		t.Fatal(err)
	}
	if got := stepDetail(step(t, d.history(t, d.adminA), "import")); got != "done" {
		t.Fatalf("import = %s", got)
	}
}

// "Publish the answers" counts every draft waiting for one of the view's questions, also one written from a
// single gap, as "Article drafts ready" does; a draft of no question is not counted.
func TestSwitchAnswersCountsTheDraftsOfEveryQuestion(t *testing.T) {
	d := newHistoryDesk(t)
	d.answer(t, importDraftsQuestions[0], "draft")
	kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": d.collection, "title": "Office plants", "body_md": "Water them.", "status": "draft"})
	d.count(t)
	page := d.history(t, d.adminA)
	answers := step(t, page, "answers")
	if page.Totals.DraftsReady == nil || *page.Totals.DraftsReady != 1 || answers.Status != "todo" || answers.Count == nil || *answers.Count != 1 {
		t.Fatalf("drafts ready %v, answers %+v", page.Totals.DraftsReady, answers)
	}
}
