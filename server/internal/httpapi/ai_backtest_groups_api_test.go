package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// Comparing models (#99 comment 4, docs/user/ai-backtest.md "Compare models") and running again on the
// same conversations: a group of runs, one draft model each, on one sample, under one confirm.

// secondModel adds a provider of the workspace with another model and returns the drafts input of both.
func (d backtestDesk) secondModel(t *testing.T, admin, workspace string) []map[string]any {
	t.Helper()
	var first string
	if err := d.pool.QueryRow(context.Background(), `SELECT provider_id::text FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, workspace).Scan(&first); err != nil {
		t.Fatal(err)
	}
	second := create(t, d.api, admin, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Second key", "api_key": "sk-backtest-0002",
		"models": []string{"claude-haiku-5-5"}})
	return []map[string]any{
		{"source": "provider", "provider_id": first, "model": "claude-sonnet-5-5"},
		{"source": "provider", "provider_id": second, "model": "claude-haiku-5-5"},
	}
}

// groupAnswers drafts with the model's name in the draft, grades a haiku draft close and any other partly.
func (d backtestDesk) groupAnswers(took func(request aiprovider.Request)) {
	d.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if took != nil {
			took(request)
		}
		var text string
		switch {
		case strings.HasPrefix(request.System, draftSystemPrefix):
			text = fmt.Sprintf(`{"reply_text":"Open tray two (%s).","source_ids":[],"missing_info":"","reply_needed":true}`, request.Model)
		case strings.HasPrefix(request.System, sortSystemPrefix):
			text = sortAnswer
		case strings.Contains(request.Messages[0].Text, "claude-haiku-5-5"):
			text = `{"score":"close","cause":"other","reason":"Same."}`
		default:
			text = `{"score":"partly","cause":"needed_lookup","reason":"Looked up."}`
		}
		response := fakeResponse(text)
		response.Model, response.Hops[0].Model = request.Model, request.Model
		return response, nil
	}
}

// estimateWith reads the estimate of a start's body (drafts and sample_of too).
func (d backtestDesk) estimateWith(t *testing.T, token string, body map[string]any) (ai.BacktestEstimate, int, string) {
	t.Helper()
	query := []string{}
	if drafts, ok := body["drafts"].([]map[string]any); ok {
		for _, draft := range drafts {
			query = append(query, "draft="+fmt.Sprintf("%v:%v:%v", draft["source"], draft["provider_id"], draft["model"]))
		}
	}
	if of, ok := body["sample_of"].(string); ok {
		query = append(query, "sample_of="+of)
	}
	if knowledge, ok := body["knowledge"].(string); ok {
		query = append(query, "knowledge="+knowledge)
	}
	if size, ok := body["sample_size"]; ok {
		query = append(query, fmt.Sprintf("sample_size=%v", size))
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?"+strings.Join(query, "&"), nil, token, nil)
	var estimate ai.BacktestEstimate
	if response.Code == http.StatusOK {
		decode(t, response, &estimate)
	}
	return estimate, response.Code, response.Body.String()
}

// startWith reads the estimate and confirms it, as a person does, with drafts or sample_of.
func (d backtestDesk) startWith(t *testing.T, token string, body map[string]any) ai.BacktestRun {
	t.Helper()
	estimate, code, text := d.estimateWith(t, token, body)
	if code != http.StatusOK {
		t.Fatalf("estimate: %d %s", code, text)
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

// finishAll runs the worker until no run of the workspace waits, is queued or runs.
func (d backtestDesk) finishAll(t *testing.T, workspace string) {
	t.Helper()
	for range 400 {
		if d.count(t, `SELECT count(*) FROM ai_backtest_runs WHERE workspace_id=$1 AND state IN ('queued','running','waiting')`, workspace) == 0 {
			return
		}
		d.tick(t)
	}
	t.Fatal("the backtests did not finish")
}

func (d backtestDesk) sample(t *testing.T, run string) string {
	t.Helper()
	var sample string
	if err := d.pool.QueryRow(context.Background(), `SELECT string_agg(conversation_id::text||'/'||reply_message_id::text||'/'||replay_at::text||'/'||position, ','
		ORDER BY position) FROM ai_backtest_rows WHERE run_id=$1`, run).Scan(&sample); err != nil {
		t.Fatal(err)
	}
	return sample
}

func TestModelsInAComparisonReplayTheSameConversationsAsOfTheSameReplies(t *testing.T) {
	d := newBacktestDesk(t)
	drafts := d.secondModel(t, d.adminA, d.workspaceA)
	d.groupAnswers(nil)
	first := d.startWith(t, d.adminA, map[string]any{"drafts": drafts})
	d.finishAll(t, d.workspaceA)
	report := d.report(t, d.adminA, first.ID)
	if len(report.Group) != 2 || report.Group[0].RunID != first.ID || report.Group[0].Draft.Model != "claude-sonnet-5-5" ||
		report.Group[1].Draft.Model != "claude-haiku-5-5" || report.GroupID != first.ID {
		t.Fatalf("group = %+v", report.Group)
	}
	second := report.Group[1].RunID
	if d.sample(t, first.ID) != d.sample(t, second) || report.Group[1].SampleSize != 22 {
		t.Fatal("the models did not replay the same conversations as of the same replies")
	}
	if report.Group[0].Totals.Partly != 22 || report.Group[1].Totals.Close != 22 {
		t.Fatalf("each model's own drafts were not graded: %+v / %+v", report.Group[0].Totals, report.Group[1].Totals)
	}
	other := d.report(t, d.adminA, second)
	// One judge for the group; the sorting is the first run's, made once.
	if other.Judge.Model != report.Judge.Model || other.Sorting == nil || other.Sorting.FromRun == nil || other.Sorting.FromRun.ID != first.ID ||
		other.Sorting.Sorted != 23 || len(d.requests(sortSystemPrefix)) != 23 {
		t.Fatalf("second run: judge %+v sorting %+v, %d sorts", other.Judge, other.Sorting, len(d.requests(sortSystemPrefix)))
	}
	var page sortedPage
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+second+"/sorted", nil, d.adminA, nil), &page)
	if page.Total != 23 {
		t.Fatalf("the second run's sorted conversations = %d, want the first run's", page.Total)
	}
}

func TestAComparisonRunsOneModelAtATimeUnderOneConfirm(t *testing.T) {
	d := newBacktestDesk(t)
	drafts := d.secondModel(t, d.adminA, d.workspaceA)
	d.groupAnswers(nil)
	first := d.startWith(t, d.adminA, map[string]any{"drafts": drafts, "sample_size": 3})
	var states []string
	for range 60 {
		rows, err := d.pool.Query(context.Background(), `SELECT state FROM ai_backtest_runs WHERE group_id=$1 ORDER BY group_position`, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var state string
			_ = rows.Scan(&state)
			got = append(got, state)
		}
		rows.Close()
		// Never two models live with a call out at once: the second waits while the first is queued or running.
		if (got[0] == "queued" || got[0] == "running") && got[1] != "waiting" {
			t.Fatalf("states = %v", got)
		}
		states = got
		if got[0] != "queued" && got[0] != "running" && got[1] != "waiting" && got[1] != "queued" && got[1] != "running" {
			break
		}
		d.tick(t)
	}
	if fmt.Sprint(states) != "[finished finished]" {
		t.Fatalf("states = %v", states)
	}
	if n := d.count(t, `SELECT count(*) FROM ai_settings_events WHERE workspace_id=$1 AND kind='backtest_confirmed'`, d.workspaceA); n != 1 {
		t.Fatalf("confirm events = %d, want one for the comparison", n)
	}
	// A start while a model waits is refused, naming the one running.
	again := d.startWith(t, d.adminA, map[string]any{"drafts": drafts, "sample_size": 2})
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": nil}, d.adminA, nil)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), again.ID) {
		t.Fatalf("a start while a comparison runs: %d %s", response.Code, response.Body.String())
	}
	// Stop stops the model running and cancels the one waiting.
	if response := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+again.ID, map[string]any{"state": "cancelled"}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("stop: %d", response.Code)
	}
	report := d.report(t, d.adminA, again.ID)
	if report.Group[1].State != "cancelled" || report.Group[1].StartedAt != nil {
		t.Fatalf("the waiting model after a stop = %+v", report.Group[1])
	}
}

func TestDeletingTheModelRunningStartsTheNextOne(t *testing.T) {
	d := newBacktestDesk(t)
	drafts := d.secondModel(t, d.adminA, d.workspaceA)
	d.groupAnswers(nil)
	first := d.startWith(t, d.adminA, map[string]any{"drafts": drafts, "sample_size": 2})
	report := d.report(t, d.adminA, first.ID)
	second := report.Group[1].RunID
	if deleted := request(t, d.api, http.MethodDelete, "/api/v1/ai/backtests/"+first.ID, nil, d.adminA, nil); deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", deleted.Code)
	}
	d.finishAll(t, d.workspaceA)
	if other := d.report(t, d.adminA, second); other.State != "finished" || other.Counts.Scored != 2 {
		t.Fatalf("the next model after a delete = %+v", other)
	}
}

func TestTheEstimateOfAComparisonCountsEveryModelAndSortsOnce(t *testing.T) {
	d := pricedBacktestDesk(t, 100)
	server := []map[string]any{{"source": "server", "provider_id": "", "model": "claude-sonnet-5-5"}, {"source": "server", "provider_id": "", "model": "claude-haiku-5-5"}}
	one, code, text := d.estimateWith(t, d.adminA, map[string]any{"drafts": server[:1]})
	if code != http.StatusOK {
		t.Fatalf("one model: %d %s", code, text)
	}
	two, code, text := d.estimateWith(t, d.adminA, map[string]any{"drafts": server})
	if code != http.StatusBadRequest || !strings.Contains(text, "claude-haiku-5-5") {
		// haiku is no model the server offers for drafts here: the refusal names it.
		t.Fatalf("an unknown model: %d %s", code, text)
	}
	_ = two
	d2 := pricedBacktestDesk(t, 100, func(config *httpapi.Config) {
		config.AI.Server.Models = map[string][]string{ai.SlotDraft: {"claude-sonnet-5-5", "claude-haiku-5-5"}}
		config.AI.Server.Prices["claude-haiku-5-5"] = ai.Price{Input: 1, Output: 5}
	})
	one, _, _ = d2.estimateWith(t, d2.adminA, map[string]any{"drafts": server[:1]})
	both, code, text := d2.estimateWith(t, d2.adminA, map[string]any{"drafts": server})
	if code != http.StatusOK {
		t.Fatalf("two models: %d %s", code, text)
	}
	if len(both.PerModel) != 2 || both.PerModel[1].MicroUSD == nil || *both.PerModel[1].MicroUSD >= *both.PerModel[0].MicroUSD ||
		both.Sorting.Calls != one.Sorting.Calls || both.Judge.Calls != 2*one.Judge.Calls || both.Calls != 4*both.SampleSize+both.Sorting.Calls {
		t.Fatalf("estimate of two = %+v", both)
	}
	want := *both.PerModel[0].MicroUSD + *both.PerModel[1].MicroUSD + *both.Judge.MicroUSD + *both.Sorting.MicroUSD
	if *both.EstimateMicroUSD != want || both.Minutes <= one.Minutes {
		t.Fatalf("total %d, want %d (minutes %d vs %d)", *both.EstimateMicroUSD, want, both.Minutes, one.Minutes)
	}
	// The same model twice is refused.
	if _, code, text := d2.estimateWith(t, d2.adminA, map[string]any{"drafts": []map[string]any{server[0], server[0]}}); code != http.StatusBadRequest ||
		!strings.Contains(text, "twice") {
		t.Fatalf("the same model twice: %d %s", code, text)
	}
}

// Cost and time a draft count the draft call alone, never its grade.
func TestComparisonCostAndTimePerDraftLeaveTheGradeOut(t *testing.T) {
	d := pricedBacktestDesk(t, 100, func(config *httpapi.Config) {
		config.AI.Server.Models = map[string][]string{ai.SlotDraft: {"claude-sonnet-5-5", "claude-haiku-5-5"}}
		config.AI.Server.Prices["claude-haiku-5-5"] = ai.Price{Input: 1, Output: 5}
	})
	var mu sync.Mutex
	clock := time.Now().UTC()
	d.service.SetClock(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	})
	d.groupAnswers(func(request aiprovider.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasPrefix(request.System, draftSystemPrefix) && request.Model == "claude-haiku-5-5":
			clock = clock.Add(time.Second)
		case strings.HasPrefix(request.System, draftSystemPrefix):
			clock = clock.Add(3 * time.Second)
		case strings.HasPrefix(request.System, judgeSystemPrefix):
			clock = clock.Add(20 * time.Second)
		}
	})
	server := []map[string]any{{"source": "server", "provider_id": "", "model": "claude-sonnet-5-5"}, {"source": "server", "provider_id": "", "model": "claude-haiku-5-5"}}
	first := d.startWith(t, d.adminA, map[string]any{"drafts": server, "sample_size": 3})
	d.finishAll(t, d.workspaceA)
	group := d.report(t, d.adminA, first.ID).Group
	if group[0].SecondsPerDraft == nil || *group[0].SecondsPerDraft != 3 || group[1].SecondsPerDraft == nil || *group[1].SecondsPerDraft != 1 {
		t.Fatalf("time a draft = %v / %v, want 3 and 1 (the draft call alone)", group[0].SecondsPerDraft, group[1].SecondsPerDraft)
	}
	var draftCost int64
	if err := d.pool.QueryRow(context.Background(), `SELECT ceil(avg(u.cost_micro_usd))::bigint FROM ai_usage u JOIN ai_tasks t ON t.workspace_id=u.workspace_id
		AND t.id=u.task_id WHERE t.backtest_run_id=$1 AND t.kind='backtest_draft'`, first.ID).Scan(&draftCost); err != nil {
		t.Fatal(err)
	}
	if group[0].CostPerDraftMicroUSD == nil || *group[0].CostPerDraftMicroUSD != draftCost || *group[1].CostPerDraftMicroUSD >= *group[0].CostPerDraftMicroUSD {
		t.Fatalf("cost a draft = %v / %v, want %d for the first (its draft calls alone)", deref64p(group[0].CostPerDraftMicroUSD), deref64p(group[1].CostPerDraftMicroUSD), draftCost)
	}
}

func TestARunAgainOnTheSameConversationsShowsBeforeAndAfter(t *testing.T) {
	d := newBacktestDesk(t)
	// The first run: every draft off; the run again: close.
	var mu sync.Mutex
	grade := `{"score":"off","cause":"missing_knowledge","reason":"Not in the articles."}`
	d.answer(func(aiprovider.Request) string {
		mu.Lock()
		defer mu.Unlock()
		return grade
	})
	earlier := d.start(t, d.adminA, map[string]any{"sample_size": 4})
	d.finish(t, d.workspaceA, earlier.ID)
	mu.Lock()
	grade = `{"score":"close","cause":"other","reason":"Same."}`
	mu.Unlock()
	estimate, code, text := d.estimateWith(t, d.adminA, map[string]any{"sample_of": earlier.ID})
	if code != http.StatusOK || estimate.Knowledge != "current" || estimate.SampleOf == nil || estimate.SampleOf.Kept != 4 || estimate.Sorting != nil {
		t.Fatalf("estimate of a run again: %d %s %+v", code, text, estimate)
	}
	sorts := len(d.requests(sortSystemPrefix))
	again := d.startWith(t, d.adminA, map[string]any{"sample_of": earlier.ID})
	d.finishAll(t, d.workspaceA)
	report := d.report(t, d.adminA, again.ID)
	if report.SampleOfRunID == nil || *report.SampleOfRunID != earlier.ID || d.sample(t, earlier.ID) != d.sample(t, again.ID) || report.Knowledge != "current" {
		t.Fatalf("run again = %+v", report)
	}
	before := report.Before
	if before == nil || before.Compared != 4 || before.Totals.Off != 4 || before.AfterTotals.Close != 4 || before.RunID != earlier.ID {
		t.Fatalf("before = %+v", before)
	}
	// No new sort: the report shows the earlier run's.
	if len(d.requests(sortSystemPrefix)) != sorts || report.Sorting == nil || report.Sorting.FromRun == nil || report.Sorting.FromRun.ID != earlier.ID {
		t.Fatalf("sorting of a run again = %+v (%d new sorts)", report.Sorting, len(d.requests(sortSystemPrefix))-sorts)
	}
	// Deleting the earlier run drops before.
	request(t, d.api, http.MethodDelete, "/api/v1/ai/backtests/"+earlier.ID, nil, d.adminA, nil)
	if report := d.report(t, d.adminA, again.ID); report.Before != nil || report.SampleOfRunID != nil {
		t.Fatalf("before after a delete = %+v", report.Before)
	}
}

func TestBeforeAndAfterComparesOnlyConversationsScoredInBoth(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	earlier := d.start(t, d.adminA, map[string]any{"sample_size": 4})
	d.finish(t, d.workspaceA, earlier.ID)
	again := d.startWith(t, d.adminA, map[string]any{"sample_of": earlier.ID})
	// Two sorts? none: a run again does not sort. One row's draft and grade, then a stop.
	d.tick(t)
	d.tick(t)
	request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+again.ID, map[string]any{"state": "cancelled"}, d.adminA, nil)
	before := d.report(t, d.adminA, again.ID).Before
	if before == nil || before.Compared != 1 || before.Totals.Partly != 1 || before.AfterTotals.Partly != 1 {
		t.Fatalf("before on a stopped run again = %+v, want the one scored in both", before)
	}
}

// Cross-workspace (§4.3): sample_of of another workspace is not found; drafts naming another workspace's
// provider are refused.
func TestAComparisonCannotReachAnotherWorkspace(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	run := d.start(t, d.adminA, map[string]any{"sample_size": 2})
	d.finish(t, d.workspaceA, run.ID)
	_, code, _ := d.estimateWith(t, d.adminB, map[string]any{"sample_of": run.ID})
	_, never, _ := d.estimateWith(t, d.adminB, map[string]any{"sample_of": "00000000-0000-4000-8000-000000000099"})
	_, malformed, _ := d.estimateWith(t, d.adminB, map[string]any{"sample_of": "not-a-uuid"})
	if code != http.StatusNotFound || never != http.StatusNotFound || malformed != http.StatusNotFound {
		t.Fatalf("B's sample_of of A's run: %d, of none: %d, not an id: %d", code, never, malformed)
	}
	if response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"sample_of": "not-a-uuid", "confirm": true, "estimate_micro_usd": nil},
		d.adminB, nil); response.Code != http.StatusNotFound {
		t.Fatalf("a start on sample_of not an id: %d %s", response.Code, response.Body.String())
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"sample_of": run.ID, "confirm": true, "estimate_micro_usd": nil}, d.adminB, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("B starts on A's run: %d", response.Code)
	}
	var providerA string
	if err := d.pool.QueryRow(context.Background(), `SELECT provider_id::text FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA).Scan(&providerA); err != nil {
		t.Fatal(err)
	}
	_, code, text := d.estimateWith(t, d.adminB, map[string]any{"drafts": []map[string]any{{"source": "provider", "provider_id": providerA, "model": "claude-sonnet-5-5"}}})
	if code != http.StatusBadRequest || strings.Contains(text, "Team key") {
		t.Fatalf("B drafts on A's provider: %d %s", code, text)
	}
}

func TestAComparisonIsEmailedOnceWhenEveryModelIsDone(t *testing.T) {
	mail := &backtestMailbox{}
	d := newBacktestDesk(t, withBacktestMail(mail))
	drafts := d.secondModel(t, d.adminA, d.workspaceA)
	d.groupAnswers(nil)
	d.startWith(t, d.adminA, map[string]any{"drafts": drafts, "sample_size": 2})
	d.finishAll(t, d.workspaceA)
	d.tick(t)
	d.tick(t)
	if len(mail.sent) != 1 || !strings.Contains(mail.sent[0], "Subject: AI backtest ready: 2 models compared") ||
		!strings.Contains(mail.sent[0], "claude-sonnet-5-5: 0% close") || !strings.Contains(mail.sent[0], "claude-haiku-5-5: 100% close") {
		t.Fatalf("emails:\n%v", mail.sent)
	}
}

func deref64p(value *int64) int64 {
	if value == nil {
		return -1
	}
	return *value
}

// B1: with too few replies there is nothing for two models to draft: a comparison is refused with what
// to do instead, on the estimate and on the start.
func TestAComparisonNeedsEnoughRepliesToReplay(t *testing.T) {
	d := newBacktestDesk(t)
	drafts := d.secondModel(t, d.adminB, d.workspaceB)
	_, code, text := d.estimateWith(t, d.adminB, map[string]any{"drafts": drafts})
	if code != http.StatusBadRequest || !strings.Contains(text, "Leave drafts out to sort the inbox instead") {
		t.Fatalf("estimate: %d %s", code, text)
	}
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"drafts": drafts, "confirm": true, "estimate_micro_usd": nil}, d.adminB, nil)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("start: %d %s", response.Code, response.Body.String())
	}
	// One model still sorts the inbox.
	if run := d.startWith(t, d.adminB, map[string]any{"drafts": drafts[:1]}); run.State != "queued" {
		t.Fatalf("one model = %+v", run)
	}
}

// B3: a refused model of drafts names its place in drafts, not the judge.
func TestARefusedDraftModelSaysWhichOneToFix(t *testing.T) {
	d := newBacktestDesk(t)
	for query, want := range map[string]string{
		"draft=provider::m": "drafts[0].provider_id",
		"draft=:x:m":        "drafts[0].source",
		"draft=provider:00000000-0000-4000-8000-000000000001:m": "No provider with that drafts[0].provider_id",
	} {
		response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?"+query, nil, d.adminA, nil)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), want) || strings.Contains(response.Body.String(), "judge") {
			t.Fatalf("%s: %d %s, want %q", query, response.Code, response.Body.String(), want)
		}
	}
}

// B5: stopping a model still waiting cancels it and those after it; the one running goes on.
func TestStoppingAWaitingModelCancelsTheOnesAfterIt(t *testing.T) {
	d := newBacktestDesk(t)
	drafts := d.secondModel(t, d.adminA, d.workspaceA)
	third := create(t, d.api, d.adminA, "/api/v1/ai/providers", map[string]any{"kind": "anthropic", "label": "Third key", "api_key": "sk-backtest-0003",
		"models": []string{"claude-opus-5-5"}})
	drafts = append(drafts, map[string]any{"source": "provider", "provider_id": third, "model": "claude-opus-5-5"})
	d.groupAnswers(nil)
	first := d.startWith(t, d.adminA, map[string]any{"drafts": drafts, "sample_size": 2})
	group := d.report(t, d.adminA, first.ID).Group
	if response := request(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+group[1].RunID, map[string]any{"state": "cancelled"}, d.adminA, nil); response.Code != http.StatusOK {
		t.Fatalf("stop the second: %d", response.Code)
	}
	group = d.report(t, d.adminA, first.ID).Group
	if group[0].State != "queued" || group[1].State != "cancelled" || group[2].State != "cancelled" {
		t.Fatalf("states = %s %s %s", group[0].State, group[1].State, group[2].State)
	}
	d.finishAll(t, d.workspaceA)
	if report := d.report(t, d.adminA, first.ID); report.State != "finished" || report.Counts.Scored != 2 {
		t.Fatalf("the first model = %+v", report.Counts)
	}
}

// B5: a model left waiting with nothing live before it still blocks a start, until the sweep fails it
// interrupted a minute on; then a start goes through.
func TestAnOrphanWaitingModelBlocksUntilTheSweepFailsIt(t *testing.T) {
	d := newBacktestDesk(t)
	d.answer()
	var orphan string
	if err := d.pool.QueryRow(context.Background(), `INSERT INTO ai_backtest_runs(workspace_id,group_position,state,trigger,knowledge,requested_size,sample_size,
			considered,eligible,draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at)
		VALUES($1,2,'waiting','manual','as_of_reply',2,2,2,2,'provider','Team key','claude-sonnet-5-5','low','provider','Team key','claude-sonnet-5-5','grade-1',
			now()-interval '2 minutes') RETURNING id::text`, d.workspaceA).Scan(&orphan); err != nil {
		t.Fatal(err)
	}
	estimate := d.estimate(t, d.adminA, nil)
	response := request(t, d.api, http.MethodPost, "/api/v1/ai/backtests", map[string]any{"confirm": true, "estimate_micro_usd": estimate.EstimateMicroUSD}, d.adminA, nil)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), orphan) {
		t.Fatalf("a start beside a waiting model: %d %s", response.Code, response.Body.String())
	}
	d.tick(t)
	if report := d.report(t, d.adminA, orphan); report.State != "failed" || report.ErrorCode == nil || *report.ErrorCode != "interrupted" {
		t.Fatalf("the orphan after the sweep = %s %v", report.State, report.ErrorCode)
	}
	d.start(t, d.adminA, map[string]any{"sample_size": 1})
}
