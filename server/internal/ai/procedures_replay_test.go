package ai_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// What the customers of the replayed conversations write: the fake model answers by these words.
const (
	asksRefund  = "REFUNDQ Please give me my money back."
	asksParcel  = "PARCELQ Where is my parcel?"
	asksManager = "PARCELQ MANAGERQ Where is my parcel? I want a manager."
	asksOther   = "OTHERQ Do you sell gift cards?"
	asksBroken  = "BROKENQ Hmm."
)

const (
	pickSystem  = "You choose which procedure"
	draftPrefix = "You draft replies"
	judgePrefix = "You grade a reply draft"
)

type replayEnv struct {
	*lookupEnv
	refunds, shipping ai.Procedure
}

// newReplayEnv has 25 resolved conversations in workspace A and two procedures: Refunds, live at
// version 1 with a newer version 2, and Shipping, not live.
func newReplayEnv(t *testing.T) *replayEnv {
	t.Helper()
	l := newProcedureEnv(t)
	l.worker.Handle(ai.TaskBacktestDraft, l.service.BacktestDraftHandler())
	l.worker.Handle(ai.TaskBacktestJudge, l.service.BacktestJudgeHandler())
	l.worker.Handle(ai.TaskBacktestSort, l.service.BacktestSortHandler())
	r := &replayEnv{lookupEnv: l, refunds: l.live(t, refunds, "get_subscription"), shipping: l.procedure(t, shipping, "get_orders")}
	steps := "Steps of Refunds version two."
	r.refunds = l.change(t, r.refunds, ai.ProcedureEdit{Steps: &steps})
	asked := []string{asksManager, asksBroken}
	for range 12 {
		asked = append(asked, asksRefund)
	}
	for range 7 {
		asked = append(asked, asksParcel)
	}
	for range 4 {
		asked = append(asked, asksOther)
	}
	for i, body := range asked {
		r.answered(t, l.a, i, body)
	}
	l.fake.Answer = replayAnswers
	return r
}

// answered is a resolved conversation: the customer wrote body and an agent replied.
func (r *replayEnv) answered(t *testing.T, w workspace, i int, body string) {
	t.Helper()
	at := r.clock.Now().Add(-48*time.Hour + time.Duration(i)*time.Minute)
	if _, err := r.pool.Exec(context.Background(), `WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Jane',$2) RETURNING id),
		c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT $1,id,$3,'resolved' FROM k RETURNING id),
		q AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) SELECT $1,id,'incoming',$4,$5 FROM c)
		INSERT INTO messages(workspace_id,conversation_id,kind,body,author_agent_id,created_at)
		SELECT $1,id,'outgoing','We did it.',$6,$7 FROM c`, w.id, fmt.Sprintf("c%d@replay.example", i), strings.Fields(body)[0], body, at,
		r.actor(w).AgentID, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
}

func replayAnswers(request aiprovider.Request) (aiprovider.Response, error) {
	asked := request.Messages[0].Text
	answer := func(text string) (aiprovider.Response, error) {
		usage := aiprovider.Usage{Reported: true, InputTokens: 900, OutputTokens: 100}
		return aiprovider.Response{Stop: aiprovider.StopDone, Text: text, JSON: text, Model: "claude-sonnet-5-5", Usage: usage,
			Hops: []aiprovider.Hop{{Model: "claude-sonnet-5-5", Usage: usage}}}, nil
	}
	switch {
	case strings.HasPrefix(request.System, pickSystem):
		// Refunds sorts before Shipping, so they are p1 and p2 when both are offered.
		switch {
		case strings.Contains(asked, "REFUNDQ"):
			return answer(`{"procedure":"p1"}`)
		case strings.Contains(asked, "PARCELQ") && strings.Contains(request.System, `name="Shipping"`):
			return answer(`{"procedure":"p2"}`)
		case strings.Contains(asked, "BROKENQ"):
			return answer(`{"procedure":"p9"}`)
		}
		return answer(`{"procedure":"none"}`)
	case strings.HasPrefix(request.System, draftPrefix):
		handoff := ""
		if strings.Contains(asked, "MANAGERQ") && strings.Contains(request.System, "<procedure ") {
			handoff = "They want a manager."
		}
		return answer(`{"reply_text":"We will.","source_ids":[],"missing_info":"","reply_needed":true,"handoff_reason":"` + handoff + `"}`)
	case strings.HasPrefix(request.System, judgePrefix):
		if strings.Contains(asked, "PARCELQ") {
			return answer(`{"score":"partly","cause":"needed_lookup","reason":"The order was looked up."}`)
		}
		return answer(`{"score":"close","cause":"other","reason":"The same."}`)
	}
	return answer(`{"automated":false,"need":"knowledge","type":"none","reason":"A question."}`)
}

// run reads the estimate, confirms it and runs the backtest to its end.
func (r *replayEnv) run(t *testing.T, input ai.BacktestInput) ai.BacktestRun {
	t.Helper()
	ctx := context.Background()
	estimate, err := r.service.EstimateBacktest(ctx, r.a.id, input)
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.service.StartBacktest(ctx, r.a.id, r.actor(r.a), input, "manual", estimate.EstimateMicroUSD)
	if err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if run.State != "queued" && run.State != "running" {
			return run
		}
		r.tick(t)
		if run, err = r.service.BacktestRunByID(ctx, r.a.id, run.ID); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("the backtest did not finish: %+v", run.Counts)
	return run
}

func (r *replayEnv) sent(prefix string) []aiprovider.Request {
	var out []aiprovider.Request
	for _, request := range r.fake.Requests() {
		if strings.HasPrefix(request.System, prefix) {
			out = append(out, request)
		}
	}
	return out
}

func (r *replayEnv) rows(t *testing.T, run string, filter ai.BacktestRowFilter) ai.BacktestRowPage {
	t.Helper()
	filter.Limit = 100
	page, err := r.service.BacktestRows(context.Background(), r.a.id, run, filter)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

var trial = ai.BacktestInput{Purpose: ai.BacktestPurposeProcedures}

func TestAReplayReportsCoverageAndCorrectnessPerProcedure(t *testing.T) {
	r := newReplayEnv(t)
	run := r.run(t, trial)
	if run.State != "finished" || run.Purpose != "procedures" {
		t.Fatalf("run = %s %s", run.State, run.Purpose)
	}
	// The newest version of each, live or not.
	versions := []ai.BacktestProcedure{{ID: r.refunds.ID, Name: refunds, Version: 2}, {ID: r.shipping.ID, Name: shipping, Version: 1}}
	if !reflect.DeepEqual(run.Procedures, versions) {
		t.Fatalf("procedures = %+v", run.Procedures)
	}
	c := run.Counts
	if c.Sampled != 25 || c.Scored != 20 || c.NoProcedure != 4 || c.Failed != 1 || c.PickFailed != 1 || c.Pending != 0 || c.Replayed() != 25 {
		t.Fatalf("counts = %+v", c)
	}
	want := []ai.BacktestProcedureTally{
		{BacktestProcedure: versions[0], Chosen: 12, Scored: 12, Close: 12},
		{BacktestProcedure: versions[1], Chosen: 8, Scored: 8, Partly: 8, NeededLookup: 8, HandedOff: 1},
	}
	if !reflect.DeepEqual(run.ByProcedure, want) {
		t.Fatalf("by_procedure = %+v", run.ByProcedure)
	}
	if subject, body := ai.BacktestEmailText("Acme", run, "https://acme.example.com", time.UTC); subject != "Your try of procedures is ready" ||
		!strings.Contains(body, "AI found a procedure for 20 of 24 conversations.") || !strings.Contains(body, "(12 of 20)") {
		t.Fatalf("%s\n%s", subject, body)
	}
	// Each procedure says which run last tried it, and at which version.
	list, err := r.service.Procedures(context.Background(), r.a.id, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list.Items {
		if p.LastReplay == nil || p.LastReplay.RunID != run.ID || p.LastReplay.Version != p.Version || p.LastReplay.At.IsZero() {
			t.Fatalf("%s: last_replay = %+v", p.Name, p.LastReplay)
		}
		at := slices.IndexFunc(run.ByProcedure, func(tally ai.BacktestProcedureTally) bool { return tally.ID == p.ID })
		if tally := run.ByProcedure[at]; p.LastReplay.UsedFor != tally.Chosen || p.LastReplay.Scored != tally.Scored || tally.Scored == 0 {
			t.Fatalf("%s: last_replay = %+v, by_procedure = %+v", p.Name, p.LastReplay, tally)
		}
	}
}

func TestAReplayCallsNoLookupServer(t *testing.T) {
	r := newReplayEnv(t)
	r.run(t, trial)
	if calls := r.stand.Calls(); len(calls) != 0 {
		t.Fatalf("the replay called %+v", calls)
	}
	drafts := r.sent(draftPrefix)
	if len(drafts) != 20 {
		t.Fatalf("%d drafts, want 20", len(drafts))
	}
	for _, request := range drafts {
		if len(request.Tools) != 0 || !strings.Contains(request.System, "Tools are not available here") || !strings.Contains(request.System, "<procedure name=") {
			t.Fatalf("tools %v\n%s", offered(request), request.System)
		}
	}
}

func TestAConversationWithNoProcedureCostsOnlyThePick(t *testing.T) {
	r := newReplayEnv(t)
	run := r.run(t, trial)
	if picks, drafts, grades := len(r.sent(pickSystem)), len(r.sent(draftPrefix)), len(r.sent(judgePrefix)); picks != 25 || drafts != 20 || grades != 20 {
		t.Fatalf("%d picks, %d drafts, %d grades", picks, drafts, grades)
	}
	none := r.rows(t, run.ID, ai.BacktestRowFilter{Procedure: "none"})
	if none.Total != 4 {
		t.Fatalf("%d rows fit no procedure", none.Total)
	}
	for _, row := range none.Items {
		if row.State != "no_procedure" || row.Procedure != nil || row.Score != nil || row.Subject != "OTHERQ" {
			t.Fatalf("row = %+v", row)
		}
		if n := r.count(t, `SELECT count(*) FROM ai_usage u JOIN ai_tasks t ON t.workspace_id=u.workspace_id AND t.id=u.task_id
			WHERE t.backtest_run_id=$1 AND t.conversation_id=$2`, run.ID, row.ConversationID); n != 1 {
			t.Fatalf("%d calls for a conversation no procedure fits", n)
		}
	}
}

func TestEveryReplayNumberOpensItsConversations(t *testing.T) {
	r := newReplayEnv(t)
	run := r.run(t, trial)
	for _, tally := range run.ByProcedure {
		for name, number := range map[string]struct {
			filter ai.BacktestRowFilter
			want   int
		}{
			"chosen":        {ai.BacktestRowFilter{}, tally.Chosen},
			"close":         {ai.BacktestRowFilter{Score: "close"}, tally.Close},
			"partly":        {ai.BacktestRowFilter{Score: "partly"}, tally.Partly},
			"off":           {ai.BacktestRowFilter{Score: "off"}, tally.Off},
			"needed_lookup": {ai.BacktestRowFilter{Cause: "needed_lookup"}, tally.NeededLookup},
			"handed_off":    {ai.BacktestRowFilter{HandedOff: true}, tally.HandedOff},
		} {
			number.filter.Procedure = tally.ID
			page := r.rows(t, run.ID, number.filter)
			if page.Total != number.want || len(page.Items) != number.want {
				t.Errorf("%s %s: %d rows, the report says %d", tally.Name, name, page.Total, number.want)
			}
			for _, row := range page.Items {
				if row.Procedure == nil || *row.Procedure != tally.BacktestProcedure {
					t.Errorf("%s %s: row under %+v", tally.Name, name, row.Procedure)
				}
			}
		}
	}
	failed := r.rows(t, run.ID, ai.BacktestRowFilter{Procedure: "failed"})
	if failed.Total != run.Counts.PickFailed || len(failed.Items) != 1 || failed.Items[0].Subject != "BROKENQ" || deref(failed.Items[0].ErrorCode) != "procedure_pick_failed" {
		t.Fatalf("could not choose = %+v", failed)
	}
	// One row side by side keeps its place among those the same filter keeps.
	handed := r.rows(t, run.ID, ai.BacktestRowFilter{HandedOff: true})
	detail, err := r.service.BacktestRow(context.Background(), r.a.id, run.ID, handed.Items[0].ConversationID, ai.BacktestRowFilter{Procedure: r.shipping.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !detail.HandedOff || detail.Procedure == nil || detail.Procedure.Name != shipping || detail.Position.Total != 8 {
		t.Fatalf("detail = %+v %+v", detail.Procedure, detail.Position)
	}
	if _, err := r.service.BacktestRows(context.Background(), r.a.id, run.ID, ai.BacktestRowFilter{Procedure: "nonsense"}); err == nil {
		t.Fatal("a filter that is no procedure was taken")
	}
	// Another workspace reads none of it.
	if _, err := r.service.BacktestRows(context.Background(), r.b.id, run.ID, ai.BacktestRowFilter{Procedure: r.refunds.ID}); !errors.Is(err, ai.ErrBacktestNotFound) {
		t.Fatalf("B reads A's rows: %v", err)
	}
}

func TestAPlainBacktestFollowsLiveProcedures(t *testing.T) {
	r := newReplayEnv(t)
	run := r.run(t, ai.BacktestInput{})
	live := ai.BacktestProcedure{ID: r.refunds.ID, Name: refunds, Version: 1}
	if run.State != "finished" || !reflect.DeepEqual(run.Procedures, []ai.BacktestProcedure{live}) {
		t.Fatalf("run = %s, procedures %+v", run.State, run.Procedures)
	}
	// Every conversation is drafted, as people get them: under Refunds where it fits, plain otherwise,
	// also when the choice failed.
	if c := run.Counts; c.Scored != 25 || c.NoProcedure != 0 || c.PickFailed != 0 || c.Failed != 0 {
		t.Fatalf("counts = %+v", c)
	}
	under := 0
	for _, request := range r.sent(draftPrefix) {
		if len(request.Tools) != 0 {
			t.Fatalf("a replay offered %v", offered(request))
		}
		if strings.Contains(request.System, "<procedure ") {
			under++
			if !strings.Contains(request.System, "version one") || !strings.Contains(request.Messages[0].Text, "REFUNDQ") {
				t.Fatalf("not the live version for a refund:\n%s", request.System)
			}
		}
	}
	if under != 12 || len(run.ByProcedure) != 1 || run.ByProcedure[0].Chosen != 12 || run.ByProcedure[0].Close != 12 {
		t.Fatalf("%d drafts under a procedure, by_procedure %+v", under, run.ByProcedure)
	}
}

func TestTheAutoAnswerCheckUsesNoProcedure(t *testing.T) {
	r := newReplayEnv(t)
	run := r.run(t, ai.BacktestInput{Purpose: ai.BacktestPurposeGate})
	if run.State != "finished" || len(run.Procedures) != 0 || len(run.ByProcedure) != 0 {
		t.Fatalf("run = %s %+v %+v", run.State, run.Procedures, run.ByProcedure)
	}
	if n := len(r.sent(pickSystem)); n != 0 {
		t.Fatalf("%d procedures were chosen", n)
	}
	for _, request := range r.sent(draftPrefix) {
		if strings.Contains(request.System, "<procedure ") {
			t.Fatalf("a check drafted under a procedure:\n%s", request.System)
		}
	}
}

func TestAReplayEstimateCountsThePicks(t *testing.T) {
	r := newReplayEnv(t)
	ctx := context.Background()
	estimate := func(input ai.BacktestInput) ai.BacktestEstimate {
		got, err := r.service.EstimateBacktest(ctx, r.a.id, input)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := estimate(trial)
	if got.Purpose != "procedures" || got.SampleSize != 25 || got.Sorting != nil || got.Calls != 75 || got.Draft.Calls != 25 || got.Judge.Calls != 25 {
		t.Fatalf("estimate = %+v", got)
	}
	plain := estimate(ai.BacktestInput{})
	if plain.Calls != 75+plain.Sorting.Calls {
		t.Fatalf("a backtest with a live procedure: %d calls, %d sorts", plain.Calls, plain.Sorting.Calls)
	}
	no := false
	r.refunds = r.change(t, r.refunds, ai.ProcedureEdit{Live: &no})
	without := estimate(ai.BacktestInput{})
	if without.Calls != 50+without.Sorting.Calls || *without.EstimateMicroUSD >= *plain.EstimateMicroUSD {
		t.Fatalf("without a live procedure: %d calls, %d against %d", without.Calls, *without.EstimateMicroUSD, *plain.EstimateMicroUSD)
	}
}

func TestATrialSaysWhatItCannotRun(t *testing.T) {
	r := newReplayEnv(t)
	ctx := context.Background()
	refused := func(w workspace, input ai.BacktestInput, want error, words string) {
		t.Helper()
		_, err := r.service.EstimateBacktest(ctx, w.id, input)
		if err == nil || want != nil && !errors.Is(err, want) || !strings.Contains(err.Error(), words) {
			t.Errorf("%+v: %v, want %v %q", input, err, want, words)
		}
	}
	theirs, err := r.service.CreateProcedure(ctx, r.b.id, r.actor(r.b), ai.ProcedureInput{Name: "B's", UseWhen: "Always.", Steps: "B's steps."})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{theirs.ID, "nonsense"} {
		refused(r.a, ai.BacktestInput{Purpose: "procedures", Procedures: []string{id}}, ai.ErrProcedureNotFound, "")
	}
	refused(r.a, ai.BacktestInput{Procedures: []string{r.refunds.ID}}, nil, "purpose procedures")
	refused(r.a, ai.BacktestInput{Purpose: "procedures", Drafts: []ai.BacktestModelInput{{Source: "server", Model: "claude-sonnet-5-5"}}}, nil, "drafts")
	refused(r.a, ai.BacktestInput{Purpose: "procedures", SampleOf: theirs.ID}, nil, "sample_of")
	// B has a procedure and too few replies to try it on.
	r.turnOn(t, r.b, ai.SlotDraft)
	if _, err := r.service.StartBacktest(ctx, r.b.id, r.actor(r.b), trial, "manual", nil); err == nil || !strings.Contains(err.Error(), "at least 20") {
		t.Errorf("B tries with too few replies: %v", err)
	}
	if err := r.service.DeleteProcedure(ctx, r.a.id, r.actor(r.a), r.shipping.ID, r.shipping.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	refused(r.a, ai.BacktestInput{Purpose: "procedures", Procedures: []string{r.shipping.ID}}, ai.ErrProcedureNotFound, "")
	// A trial is no sample to run again.
	run := r.run(t, trial)
	refused(r.a, ai.BacktestInput{SampleOf: run.ID}, nil, "tried procedures")
	if err := r.service.DeleteProcedure(ctx, r.a.id, r.actor(r.a), r.refunds.ID, r.refunds.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	refused(r.a, trial, nil, "No procedure")
}

// A key or a plan the provider refuses fails every later call too: the trial stops there.
func TestATrialStopsWhenTheChoiceFailsForEveryConversation(t *testing.T) {
	r := newReplayEnv(t)
	r.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, pickSystem) {
			return aiprovider.Response{}, &aiprovider.Error{Code: aiprovider.ErrorAuth, Status: 401}
		}
		return replayAnswers(request)
	}
	run := r.run(t, ai.BacktestInput{Purpose: ai.BacktestPurposeProcedures, SampleSize: 25})
	if run.State != "failed" || len(r.sent(pickSystem)) != 1 {
		t.Fatalf("run = %s after %d choices, counts %+v", run.State, len(r.sent(pickSystem)), run.Counts)
	}
}

// A draft tried again keeps the procedure chosen for it: it is not chosen, or paid for, twice.
func TestARetriedReplayKeepsItsProcedure(t *testing.T) {
	r := newReplayEnv(t)
	refused := false
	r.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if !refused && strings.HasPrefix(request.System, draftPrefix) && strings.Contains(request.System, "<procedure ") {
			refused = true
			return aiprovider.Response{}, &aiprovider.Error{Code: aiprovider.ErrorRateLimited, Status: 429}
		}
		return replayAnswers(request)
	}
	ctx := context.Background()
	input := ai.BacktestInput{Purpose: ai.BacktestPurposeProcedures, SampleSize: 25}
	estimate, err := r.service.EstimateBacktest(ctx, r.a.id, input)
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.service.StartBacktest(ctx, r.a.id, r.actor(r.a), input, "manual", estimate.EstimateMicroUSD)
	if err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if run.State != "queued" && run.State != "running" {
			break
		}
		r.clock.Add(time.Minute)
		r.tick(t)
		if run, err = r.service.BacktestRunByID(ctx, r.a.id, run.ID); err != nil {
			t.Fatal(err)
		}
	}
	if !refused || run.State != "finished" || len(r.sent(pickSystem)) != 25 {
		t.Fatalf("refused %v, run %s, %d choices for 25 conversations", refused, run.State, len(r.sent(pickSystem)))
	}
}
