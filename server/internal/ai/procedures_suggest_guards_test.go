package ai_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/export"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// What keeps a run of suggestions within the allowance, its history hidden, its end recorded and its
// stop safe.

// allowance bounds the server's included AI for this test.
func allowance(t *testing.T, dollars float64) {
	t.Helper()
	old := *testServer
	t.Cleanup(func() { *testServer = old })
	testServer.Allowance = &ai.Allowance{PerWorkspace: dollars}
}

func (s *suggestEnv) start(t *testing.T) ai.SuggestionRun {
	t.Helper()
	ctx := context.Background()
	estimate, err := s.service.EstimateSuggestions(ctx, s.a.id)
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.service.StartSuggestions(ctx, s.a.id, s.actor(s.a), estimate.EstimateMicroUSD)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// After an import the backtest and the suggestions start by themselves. What the backtest is still to
// spend is taken: the suggestions start only when what is left pays for them too.
func TestSuggestionsAfterAnImportLeaveTheBacktestItsAllowance(t *testing.T) {
	for _, spare := range []bool{false, true} {
		s := newSuggestEnv(t)
		for _, word := range []string{"REFUNDQ", "PARCELQ", "OTHERQ"} {
			s.history(t, s.a, 70, "Jane Carter", "jane@example.com", word+" money", "Done.")
		}
		ctx := context.Background()
		backtest, err := s.service.EstimateBacktest(ctx, s.a.id, ai.BacktestInput{})
		if err != nil {
			t.Fatal(err)
		}
		suggestions, err := s.service.EstimateSuggestions(ctx, s.a.id)
		if err != nil {
			t.Fatal(err)
		}
		left := *backtest.EstimateMicroUSD + 1000
		if spare {
			left += *suggestions.EstimateMicroUSD
		}
		allowance(t, float64(left)/1e6)
		if started, err := s.service.StartBacktestAfterImport(ctx, s.a.id, s.a.agentID); err != nil || !started {
			t.Fatalf("the backtest: %v, %v", started, err)
		}
		if started, err := s.service.StartSuggestionsAfterImport(ctx, s.a.id, s.a.agentID); err != nil || started != spare {
			t.Fatalf("spare %v: the suggestions started %v, %v", spare, started, err)
		}
	}
}

func TestSuggestionsAreRefusedWhenTheAllowanceIsShort(t *testing.T) {
	s := newSuggestEnv(t)
	s.usual(t)
	ctx := context.Background()
	allowance(t, 0.0001)
	estimate, err := s.service.EstimateSuggestions(ctx, s.a.id)
	if err != nil || !estimate.AllowanceShort {
		t.Fatalf("estimate = %+v, %v", estimate, err)
	}
	if _, err := s.service.StartSuggestions(ctx, s.a.id, s.actor(s.a), estimate.EstimateMicroUSD); !errors.Is(err, ai.ErrAllowanceReached) {
		t.Fatalf("start: %v", err)
	}
	if started, err := s.service.StartSuggestionsAfterImport(ctx, s.a.id, s.a.agentID); err != nil || started {
		t.Fatalf("after an import: %v, %v", started, err)
	}
	s.tick(t)
	if n := s.count(t, `SELECT count(*) FROM ai_procedure_runs`); n != 0 || len(s.fake.Requests()) != 0 {
		t.Fatalf("%d runs, %d calls", n, len(s.fake.Requests()))
	}
}

// The allowance can be used up between the confirmation and the worker: the history is not sent for an
// answer that could not be paid for in full.
func TestTheGroupingCallIsNotSentPastWhatItTypicallyCosts(t *testing.T) {
	s := newSuggestEnv(t)
	s.usual(t)
	s.start(t)
	// The typical grouping of 25 conversations costs 0.052; what this small one reserves is less.
	allowance(t, 0.050)
	s.tick(t)
	run := s.list(t, s.a).Suggestion
	if run.State != "failed" || deref(run.ErrorCode) != "ai_allowance_reached" || len(s.sent(kindsPrefix)) != 0 {
		t.Fatalf("run = %+v, %d calls", run, len(s.sent(kindsPrefix)))
	}
}

func TestARunWhoseTaskIsGoneIsClosed(t *testing.T) {
	s := newSuggestEnv(t)
	s.usual(t)
	run := s.start(t)
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM ai_tasks WHERE procedure_run_id=$1`, run.ID); err != nil {
		t.Fatal(err)
	}
	s.clock.Add(2 * time.Minute)
	s.tick(t)
	if got := s.list(t, s.a).Suggestion; got.State != "failed" || deref(got.ErrorCode) != "interrupted" {
		t.Fatalf("run = %+v", got)
	}
}

// An import's history is indexed in the background: a procedure is written once its conversations are.
func TestAWriteWaitsForTheIndex(t *testing.T) {
	s := newSuggestEnv(t)
	s.usual(t)
	ctx := context.Background()
	s.start(t)
	s.tick(t)
	if _, err := s.pool.Exec(ctx, `INSERT INTO ai_retrieval_pending(workspace_id,conversation_id) SELECT workspace_id,id FROM conversations WHERE workspace_id=$1`, s.a.id); err != nil {
		t.Fatal(err)
	}
	s.tick(t)
	if got := s.list(t, s.a).Suggestion; got.State != "running" || got.Written != 0 || len(s.sent(writePrefix)) != 0 {
		t.Fatalf("run = %+v, %d writes", got, len(s.sent(writePrefix)))
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM ai_retrieval_pending`); err != nil {
		t.Fatal(err)
	}
	s.clock.Add(time.Minute)
	if got := s.finish(t, s.a, *s.list(t, s.a).Suggestion); got.State != "finished" || got.Written != 3 {
		t.Fatalf("run = %+v", got)
	}
}

func TestFewConversationsMakeNoKind(t *testing.T) {
	s := newSuggestEnv(t)
	s.history(t, s.a, 20, "Jane Carter", "jane@example.com", "REFUNDQ money back", "Done.")
	s.history(t, s.a, 4, "Jane Carter", "jane@example.com", "PARCELQ where is it", "Sent.")
	if run := s.suggest(t, s.a); run.Kinds != 1 || run.Written != 1 {
		t.Fatalf("run = %+v", run)
	}
}

// The call in flight when a run is stopped is paid all the same: the run says so.
func TestStoppingCountsTheCallInFlight(t *testing.T) {
	s := newSuggestEnv(t)
	s.usual(t)
	ctx := context.Background()
	run := s.start(t)
	s.tick(t)
	inWrite, goOn := make(chan struct{}), make(chan struct{})
	s.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
		if strings.HasPrefix(request.System, writePrefix) {
			close(inWrite)
			<-goOn
		}
		return s.answers(request)
	}
	if err := s.worker.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	<-inWrite
	if _, err := s.service.StopSuggestions(ctx, s.a.id, run.ID); err != nil {
		t.Fatal(err)
	}
	close(goOn)
	s.worker.Wait()
	paid := s.count(t, `SELECT sum(cost_micro_usd)::int FROM ai_usage u JOIN ai_tasks t ON t.id=u.task_id WHERE t.procedure_run_id=$1`, run.ID)
	got := s.list(t, s.a).Suggestion
	if got.CostMicroUSD == nil || *got.CostMicroUSD != int64(paid) {
		t.Fatalf("paid %d, the run says %v", paid, got.CostMicroUSD)
	}
	// The workspace's export says the same.
	var archive bytes.Buffer
	writer := export.NewWriter(&archive, nil, s.a.id, s.clock.Now())
	if err := store.New(s.pool).ExportWorkspace(ctx, s.a.id, writer, store.ExportLimits{}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Finish(ctx); err != nil {
		t.Fatal(err)
	}
	files, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if err != nil {
		t.Fatal(err)
	}
	file, err := files.Open("ai-procedure-runs.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck
	var exported export.AIProcedureRun
	if err := json.NewDecoder(file).Decode(&exported); err != nil {
		t.Fatal(err)
	}
	if exported.CostMicroUSD == nil || *exported.CostMicroUSD != int64(paid) {
		t.Fatalf("paid %d, the export says %v", paid, exported.CostMicroUSD)
	}
}

// A stop, or an undone import, that lands while the worker records an answer takes its locks in the
// worker's order: neither is refused by the database as a deadlock.
func TestStoppingWhileAnAnswerIsRecordedDeadlocksNothing(t *testing.T) {
	for name, action := range map[string]func(s *suggestEnv, runID string) error{
		"stop": func(s *suggestEnv, runID string) error {
			_, err := s.service.StopSuggestions(context.Background(), s.a.id, runID)
			return err
		},
		"undo an import": func(s *suggestEnv, _ string) error {
			ctx := context.Background()
			tx, err := database.New(s.pool).BeginWorkspace(ctx, s.a.id)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx) //nolint:errcheck
			if _, _, err := store.UndoImportSuggestions(ctx, tx, s.a.id, "freshdesk:none"); err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	} {
		for _, workerFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, worker first %v", name, workerFirst), func(t *testing.T) {
				var logged bytes.Buffer
				previous := slog.Default()
				slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
				t.Cleanup(func() { slog.SetDefault(previous) })
				s := newSuggestEnv(t)
				s.usual(t)
				ctx := context.Background()
				run := s.start(t)
				s.tick(t)
				// Another write of procedures holds their lock a moment, so the two below queue behind it.
				other, err := s.pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer other.Rollback(ctx) //nolint:errcheck
				inWrite, goOn := make(chan struct{}), make(chan struct{})
				s.fake.Answer = func(request aiprovider.Request) (aiprovider.Response, error) {
					if strings.HasPrefix(request.System, writePrefix) {
						close(inWrite)
						<-goOn
					}
					return s.answers(request)
				}
				if err := s.worker.Tick(ctx); err != nil {
					t.Fatal(err)
				}
				<-inWrite
				if _, err := other.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-procedures:"+s.a.id); err != nil {
					t.Fatal(err)
				}
				// Either the worker records first and waits for that lock holding its task, or the action
				// asks first and the answer comes while it waits.
				done := make(chan error, 1)
				act := func() { done <- action(s, run.ID) }
				if workerFirst {
					close(goOn)
					time.Sleep(300 * time.Millisecond)
					go act()
				} else {
					go act()
					time.Sleep(300 * time.Millisecond)
					close(goOn)
				}
				time.Sleep(300 * time.Millisecond)
				if err := other.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				s.worker.Wait()
				if got := s.list(t, s.a).Suggestion; got.State != "cancelled" {
					t.Fatalf("run = %+v", got)
				}
				if n := s.count(t, `SELECT count(*) FROM ai_tasks WHERE procedure_run_id=$1 AND state IN ('queued','running')`, run.ID); n != 0 {
					t.Fatalf("%d tasks left", n)
				}
				if strings.Contains(logged.String(), "deadlock") {
					t.Fatalf("deadlock: %s", logged.String())
				}
			})
		}
	}
}

func TestSuggestionsAreNotStartedWithoutRoomForOne(t *testing.T) {
	s := newSuggestEnv(t)
	s.usual(t)
	ctx := context.Background()
	for i := range ai.MaxProcedures {
		s.procedure(t, "Kind "+strings.Repeat("x", i+1))
	}
	estimate, err := s.service.EstimateSuggestions(ctx, s.a.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.StartSuggestions(ctx, s.a.id, s.actor(s.a), estimate.EstimateMicroUSD); !errors.Is(err, ai.ErrProcedureLimit) {
		t.Fatalf("start: %v", err)
	}
	if started, err := s.service.StartSuggestionsAfterImport(ctx, s.a.id, s.a.agentID); err != nil || started {
		t.Fatalf("after an import: %v, %v", started, err)
	}
	if n := s.count(t, `SELECT count(*) FROM ai_procedure_runs`); n != 0 {
		t.Fatalf("%d runs", n)
	}
}

// What AI left for a person to fill in is among the things to check before the procedure goes live.
func TestWhatASuggestionLeftToCheckIsWarned(t *testing.T) {
	s := newSuggestEnv(t)
	s.history(t, s.a, 20, "Jane Carter", "jane@example.com", "REFUNDQ money back", "Done.")
	s.written["Refunds"] = map[string]string{"name": "Refunds", "use_when": "Money back.",
		"steps":         "Refund it. Ask [check: who approves over 200 dollars].",
		"hand_off_when": "[Check: what a lead decides]"}
	s.suggest(t, s.a)
	p := s.byName(t, "Refunds")
	found := []string{}
	for _, warning := range p.Warnings {
		found = append(found, warning.Kind+" "+warning.Value)
	}
	if strings.Join(found, ", ") != "placeholder [check: who approves over 200 dollars], placeholder [Check: what a lead decides]" {
		t.Fatalf("warnings = %v", found)
	}
	steps := "Refund it. A lead approves over 200 dollars."
	if changed := s.change(t, p, ai.ProcedureEdit{Steps: &steps}); len(changed.Warnings) != 1 {
		t.Fatalf("warnings after the edit = %+v", changed.Warnings)
	}
}
