package importjobs_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
)

// listedUpTo is where the stubbed full pass says Freshdesk listed up to.
var listedUpTo = time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)

// syncStub is a stubbed importer that records what each run was asked and answers what the test says.
type syncStub struct {
	mu     sync.Mutex
	runs   []freshdesk.Options
	answer func(o freshdesk.Options) (*freshdesk.Report, error)
}

func (s *syncStub) run(_ context.Context, o freshdesk.Options) (*freshdesk.Report, error) {
	s.mu.Lock()
	s.runs = append(s.runs, o)
	answer := s.answer
	s.mu.Unlock()
	if answer != nil {
		return answer(o)
	}
	if o.Mode == freshdesk.ModeSync {
		return &freshdesk.Report{Status: freshdesk.StatusInterim, Interim: true, ListedUpTo: o.Since}, nil
	}
	return &freshdesk.Report{Status: freshdesk.StatusOK, ListedUpTo: &listedUpTo}, nil
}

func (s *syncStub) last() freshdesk.Options {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[len(s.runs)-1]
}

func (s *syncStub) set(answer func(o freshdesk.Options) (*freshdesk.Report, error)) {
	s.mu.Lock()
	s.answer = answer
	s.mu.Unlock()
}

func (e *env) syncWorker(t *testing.T, stub *syncStub, mailer *fakeMailer) *importjobs.Worker {
	t.Helper()
	options := importjobs.WorkerOptions{DB: e.db, Keys: e.keys, Interval: time.Hour, Heartbeat: 20 * time.Millisecond, Flush: 10 * time.Millisecond,
		Lease: time.Minute, Origin: "https://desk.example.com"}
	if mailer != nil {
		options.Mailer, options.MailFrom = mailer, "noreply@mail.example.com"
	}
	w := importjobs.NewWorker(options)
	importjobs.StubImporter(w, stub.run, nil, nil)
	return w
}

// syncing is an import of workspace a kept in sync, through its full pass: state syncing.
func (e *env) syncing(t *testing.T, w *importjobs.Worker) importjobs.Job {
	t.Helper()
	none := 0
	job, err := e.service.Preview(context.Background(), e.a.id, e.a.agentID, "acme.freshdesk.com", testKey, importjobs.Options{RecentDays: &none, KeepInSync: true})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE import_jobs SET state='previewed', account_source='freshdesk:account:777', preview='{}' WHERE id=$1`, job.ID)
	if _, err := e.service.Start(context.Background(), e.a.id, job.ID); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	got := e.get(t, job.ID)
	if got.State != importjobs.StateSyncing {
		t.Fatalf("after the full pass = %+v", got)
	}
	return got
}

// due makes the job's next pass due now.
func (e *env) due(t *testing.T, id string) {
	t.Helper()
	e.exec(t, `UPDATE import_jobs SET next_run_at=now() WHERE id=$1`, id)
}

func TestAnImportKeptInSyncGoesOnSyncingAfterItsFullPass(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	before := time.Now()
	job := e.syncing(t, w)
	if job.Phase != importjobs.PhaseSync || !job.HasKey || !job.HasReport || job.Status == nil || *job.Status != "OK" || job.FinishedAt != nil || e.keyErased(t, job.ID) {
		t.Fatalf("job = %+v", job)
	}
	if job.Sync == nil || job.Sync.State != importjobs.SyncOn || job.Sync.NextSyncAt == nil || job.Sync.NextSyncAt.Before(before.Add(4*time.Minute)) ||
		job.Sync.KeyKeptSince == nil || job.Sync.LastSyncedAt == nil {
		t.Fatalf("sync = %+v", job.Sync)
	}
	if !job.Done() || e.column(t, job.ID, "full_pass_finished_at") == nil {
		t.Fatalf("an import kept in sync is not done after its full pass: %+v", job)
	}
	if got := e.column(t, job.ID, "sync_watermark").(time.Time); !got.Equal(listedUpTo) {
		t.Fatalf("watermark = %s, want Freshdesk's %s", got, listedUpTo)
	}
	// An import that does not keep in sync shows none.
	plain := e.previewed(t, e.b)
	if got, _ := e.service.Get(context.Background(), e.b.id, plain.ID); got.Sync != nil {
		t.Fatalf("an import not kept in sync shows sync %+v", got.Sync)
	}
}

func TestASyncPassListsFromTheWatermarkAndSavesWhereItStands(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	tick(t, w) // not due
	if len(stub.runs) != 1 {
		t.Fatalf("a pass ran before it was due: %d runs", len(stub.runs))
	}
	later := listedUpTo.Add(2 * time.Hour)
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) {
		o.OnProgress(freshdesk.ProgressEvent{Phase: "importing tickets", Done: 3, Total: 3})
		return &freshdesk.Report{Status: freshdesk.StatusInterim, Interim: true, ListedUpTo: &later, Changed: 3}, nil
	})
	e.exec(t, `UPDATE import_jobs SET attempts_without_progress=4 WHERE id=$1`, job.ID)
	e.due(t, job.ID)
	tick(t, w)
	pass := stub.last()
	if pass.Mode != freshdesk.ModeSync || pass.Since == nil || !pass.Since.Equal(listedUpTo.Add(-10*time.Minute)) || pass.APIKey != testKey || !pass.ReserveRateLimit {
		t.Fatalf("pass mode=%v since=%v reserve=%v", pass.Mode, pass.Since, pass.ReserveRateLimit)
	}
	got := e.get(t, job.ID)
	if got.State != importjobs.StateSyncing || got.Sync.State != importjobs.SyncOn || got.Sync.ChangedLastPass == nil || *got.Sync.ChangedLastPass != 3 ||
		got.Sync.Behind == nil || *got.Sync.Behind != 0 || !got.HasKey {
		t.Fatalf("after a pass = %+v sync=%+v", got, got.Sync)
	}
	if w := e.column(t, job.ID, "sync_watermark").(time.Time); !w.Equal(later) {
		t.Fatalf("watermark = %s, want %s", w, later)
	}
	if n := e.column(t, job.ID, "attempts_without_progress").(int32); n != 0 {
		t.Fatalf("a pass that ended left %d crashes counted", n)
	}
	// A pass that stopped at its limits runs again at once; a pass that lists nothing keeps the watermark.
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) {
		return &freshdesk.Report{Status: freshdesk.StatusInterim, Interim: true, More: true}, nil
	})
	e.due(t, job.ID)
	tick(t, w)
	if got := e.get(t, job.ID); got.Sync.NextSyncAt == nil || got.Sync.NextSyncAt.After(time.Now()) {
		t.Fatalf("after a pass with more to do the next is at %v", got.Sync.NextSyncAt)
	}
	if w := e.column(t, job.ID, "sync_watermark").(time.Time); !w.Equal(later) {
		t.Fatalf("watermark went to %s", w)
	}
}

func TestARejectedKeyDuringSyncWaitsForTheKeyAndGoesOnFromTheWatermark(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	mailer := &fakeMailer{}
	w := e.syncWorker(t, stub, mailer)
	job := e.syncing(t, w)
	sentBefore := len(mailer.sent)
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) { return nil, freshdesk.ErrKeyRejected })
	e.due(t, job.ID)
	tick(t, w)
	got := e.get(t, job.ID)
	if got.State != importjobs.StateWaitingKey || got.Sync.State != importjobs.SyncWaitingKey || got.Sync.LastErrorCode == nil ||
		*got.Sync.LastErrorCode != importjobs.CodeKeyRejected || got.HasKey || !e.keyErased(t, job.ID) || got.Sync.KeyKeptSince != nil {
		t.Fatalf("after a 401 = %+v sync=%+v", got, got.Sync)
	}
	if n := len(mailer.sent) - sentBefore; n != 1 || !strings.Contains(mailer.sent[len(mailer.sent)-1].message, "API key again") {
		t.Fatalf("mails after the 401 = %d", n)
	}
	tick(t, w)
	if len(mailer.sent)-sentBefore != 1 {
		t.Fatal("a waiting sync mailed again")
	}
	stub.set(nil)
	if _, err := e.service.SetKey(context.Background(), e.a.id, job.ID, testKey); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	pass := stub.last()
	if pass.Mode != freshdesk.ModeSync || !pass.Since.Equal(listedUpTo.Add(-10*time.Minute)) {
		t.Fatalf("after the key the pass listed from %v, want the watermark less the overlap", pass.Since)
	}
	if got := e.get(t, job.ID); got.State != importjobs.StateSyncing || got.Sync.LastErrorCode != nil || !got.HasKey {
		t.Fatalf("after the key = %+v sync=%+v", got, got.Sync)
	}
}

func TestAPlanWithoutAPICallsOrAFullStoragePausesTheSyncWithItsKey(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		code string
	}{
		"plan without API": {freshdesk.ErrPlanNoAPI, importjobs.CodePlanNoAPI},
		"storage cap":      {&freshdesk.StorageCapError{Plan: "solo", Needed: 10, Used: 0, Limit: 5}, importjobs.CodeStorageCap},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnvOneConnection(t, true)
			stub := &syncStub{}
			w := e.syncWorker(t, stub, nil)
			job := e.syncing(t, w)
			stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) { return nil, c.err })
			e.due(t, job.ID)
			tick(t, w)
			got := e.get(t, job.ID)
			if got.State != importjobs.StateSyncPaused || got.Sync.State != importjobs.SyncPaused || *got.Sync.LastErrorCode != c.code || !got.HasKey {
				t.Fatalf("job = %+v sync=%+v", got, got.Sync)
			}
			stub.set(nil)
			e.due(t, job.ID)
			tick(t, w)
			if n := len(stub.runs); n != 2 {
				t.Fatalf("a paused sync ran (%d runs)", n)
			}
			if _, err := e.service.SetSyncPaused(context.Background(), e.a.id, job.ID, false); err != nil {
				t.Fatal(err)
			}
			tick(t, w)
			if got := e.get(t, job.ID); len(stub.runs) != 3 || got.State != importjobs.StateSyncing || got.Sync.LastErrorCode != nil {
				t.Fatalf("after resume runs=%d job=%+v", len(stub.runs), got)
			}
		})
	}
}

func TestAnUnavailableFreshdeskNeverFailsTheSyncAndMailsOnceADay(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	mailer := &fakeMailer{}
	w := e.syncWorker(t, stub, mailer)
	job := e.syncing(t, w)
	sentBefore := len(mailer.sent)
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) { return nil, freshdesk.ErrUnavailable })
	e.due(t, job.ID)
	tick(t, w)
	got := e.get(t, job.ID)
	if got.State != importjobs.StateSyncing || *got.Sync.LastErrorCode != importjobs.CodeUnavailable || got.Sync.NextSyncAt == nil || len(mailer.sent) != sentBefore {
		t.Fatalf("after one failed pass = %+v sync=%+v mails=%d", got, got.Sync, len(mailer.sent)-sentBefore)
	}
	for range 2 {
		e.exec(t, `UPDATE import_jobs SET next_run_at=now(), sync_error_since=now()-interval '25 hours' WHERE id=$1`, job.ID)
		tick(t, w)
	}
	got = e.get(t, job.ID)
	if got.State != importjobs.StateSyncing || !got.HasKey || len(mailer.sent)-sentBefore != 1 {
		t.Fatalf("after a day = %+v mails=%d", got, len(mailer.sent)-sentBefore)
	}
	stub.set(nil)
	e.due(t, job.ID)
	tick(t, w)
	if got := e.get(t, job.ID); got.Sync.LastErrorCode != nil || e.column(t, job.ID, "sync_error_notified_at") != nil {
		t.Fatalf("a pass that ended left the error: %+v", got.Sync)
	}
}

func TestPauseResumeAndSyncNow(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	paused, err := e.service.SetSyncPaused(context.Background(), e.a.id, job.ID, true)
	if err != nil || paused.Sync.State != importjobs.SyncPaused || !paused.HasKey || paused.Sync.NextSyncAt != nil {
		t.Fatalf("pause = %+v %v", paused, err)
	}
	e.due(t, job.ID)
	tick(t, w)
	if len(stub.runs) != 1 {
		t.Fatal("a paused sync ran")
	}
	now, err := e.service.SyncNow(context.Background(), e.a.id, job.ID)
	if err != nil || now.State != importjobs.StateSyncing {
		t.Fatalf("sync now = %+v %v", now, err)
	}
	tick(t, w)
	if len(stub.runs) != 2 || stub.last().Mode != freshdesk.ModeSync {
		t.Fatalf("sync now ran %d passes", len(stub.runs)-1)
	}
	// Not kept in sync, or another workspace's: refused.
	plain := e.previewed(t, e.b)
	if _, err := e.service.SyncNow(context.Background(), e.b.id, plain.ID); !errors.Is(err, importjobs.ErrState) {
		t.Fatalf("sync now of an import not kept in sync = %v", err)
	}
	for _, call := range []func() error{
		func() error { _, err := e.service.SyncNow(context.Background(), e.b.id, job.ID); return err },
		func() error {
			_, err := e.service.SetSyncPaused(context.Background(), e.b.id, job.ID, true)
			return err
		},
		func() error { _, err := e.service.Switch(context.Background(), e.b.id, job.ID, false); return err },
		func() error { _, err := e.service.Cancel(context.Background(), e.b.id, job.ID); return err },
		func() error { _, err := e.service.Undo(context.Background(), e.b.id, e.b.agentID, job.ID); return err },
	} {
		if err := call(); !errors.Is(err, importjobs.ErrNotFound) {
			t.Fatalf("another workspace's sync = %v, want not found", err)
		}
	}
	if got := e.get(t, job.ID); got.State != importjobs.StateSyncing || !got.HasKey {
		t.Fatalf("another workspace changed the sync: %+v", got)
	}
}

func TestStopSyncEndsItAndErasesTheKey(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	stopped, err := e.service.Cancel(context.Background(), e.a.id, job.ID)
	if err != nil || stopped.State != importjobs.StateFinished || stopped.Sync.State != importjobs.SyncStopped || stopped.HasKey || !e.keyErased(t, job.ID) ||
		stopped.Status == nil || *stopped.Status != "OK" {
		t.Fatalf("stop = %+v %v", stopped, err)
	}
	e.due(t, job.ID)
	tick(t, w)
	if len(stub.runs) != 1 {
		t.Fatal("a stopped sync ran")
	}
	// A new import can start: the workspace has no active job any more.
	if active, err := e.service.Active(context.Background(), e.a.id); err != nil || active != nil {
		t.Fatalf("active = %+v %v", active, err)
	}
}

func TestStopPauseOrUndoWhileAPassRunsTakesTheClaimBack(t *testing.T) {
	for _, action := range []string{"stop", "pause", "undo"} {
		t.Run(action, func(t *testing.T) {
			e := newEnvOneConnection(t, true)
			stub := &syncStub{}
			w := e.syncWorker(t, stub, nil)
			job := e.syncing(t, w)
			running := make(chan struct{})
			stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) { return nil, nil })
			blocking := func(ctx context.Context, o freshdesk.Options) (*freshdesk.Report, error) {
				close(running)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			importjobs.StubImporter(w, blocking, nil, nil)
			e.due(t, job.ID)
			if err := w.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			<-running
			var err error
			switch action {
			case "stop":
				_, err = e.service.Cancel(context.Background(), e.a.id, job.ID)
			case "pause":
				_, err = e.service.SetSyncPaused(context.Background(), e.a.id, job.ID, true)
			case "undo":
				var undo importjobs.Job
				undo, err = e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
				if err == nil && undo.State != importjobs.StateQueued {
					t.Fatalf("undo = %+v", undo)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			waitDone(t, w)
			got := e.get(t, job.ID)
			want := map[string]string{"stop": importjobs.SyncStopped, "pause": importjobs.SyncPaused, "undo": importjobs.SyncStopped}[action]
			if got.Sync.State != want {
				t.Fatalf("after %s during a pass = %+v sync=%+v", action, got, got.Sync)
			}
		})
	}
}

func waitDone(t *testing.T, w *importjobs.Worker) {
	t.Helper()
	done := make(chan struct{})
	go func() { w.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the pass did not stop")
	}
}

func TestUndoWhileSyncingStopsTheSyncAndQueuesTheUndoInOneStep(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	undo, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
	if err != nil || undo.Kind != importjobs.KindUndo || undo.State != importjobs.StateQueued {
		t.Fatalf("undo = %+v %v", undo, err)
	}
	if got := e.get(t, job.ID); got.State != importjobs.StateFinished || got.Sync.State != importjobs.SyncStopped || !e.keyErased(t, job.ID) {
		t.Fatalf("the import after the undo = %+v", got)
	}
}

func TestSwitchRunsTheLastFullPassThenErasesTheKey(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	mailer := &fakeMailer{}
	w := e.syncWorker(t, stub, mailer)
	job := e.syncing(t, w)
	switching, err := e.service.Switch(context.Background(), e.a.id, job.ID, false)
	if err != nil || switching.Sync.State != importjobs.SyncSwitching || switching.Sync.SwitchedAt == nil || switching.Phase != importjobs.PhaseSwitch {
		t.Fatalf("switch = %+v %v", switching, err)
	}
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); !errors.Is(err, importjobs.ErrState) {
		t.Fatalf("a second switch while switching = %v", err)
	}
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, true); !errors.Is(err, importjobs.ErrState) {
		t.Fatalf("accept_incomplete without an incomplete switch = %v", err)
	}
	tick(t, w)
	if mode := stub.last().Mode; mode != freshdesk.ModeFull {
		t.Fatalf("the switch ran mode %v, want the full pass", mode)
	}
	got := e.get(t, job.ID)
	if got.State != importjobs.StateFinished || got.Sync.State != importjobs.SyncSwitched || got.HasKey || !e.keyErased(t, job.ID) || got.Sync.AcceptedIncomplete {
		t.Fatalf("after the switch = %+v sync=%+v", got, got.Sync)
	}
}

func TestASwitchThatFindsSomethingMissingKeepsTheKeyUntilTriedAgainOrAccepted(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) {
		return &freshdesk.Report{Status: freshdesk.StatusFailed, Missing: []string{"ticket 42"}, Failures: make([]freshdesk.Failure, 1)}, nil
	})
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	got := e.get(t, job.ID)
	if got.Sync.State != importjobs.SyncSwitchIncomplete || code(got) != importjobs.CodeSwitchIncomplete || !got.HasKey || *got.Status != "FAILED" {
		t.Fatalf("incomplete switch = %+v sync=%+v", got, got.Sync)
	}
	e.due(t, job.ID)
	tick(t, w)
	if n := len(stub.runs); n != 2 {
		t.Fatalf("an incomplete switch ran a pass by itself (%d runs)", n)
	}
	// Try again.
	if again, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil || again.Sync.State != importjobs.SyncSwitching {
		t.Fatalf("try again = %+v %v", again, err)
	}
	tick(t, w)
	if got := e.get(t, job.ID); got.Sync.State != importjobs.SyncSwitchIncomplete || len(stub.runs) != 3 {
		t.Fatalf("after trying again = %+v runs=%d", got.Sync, len(stub.runs))
	}
	accepted, err := e.service.Switch(context.Background(), e.a.id, job.ID, true)
	if err != nil || accepted.State != importjobs.StateFinished || accepted.Sync.State != importjobs.SyncSwitched || !accepted.Sync.AcceptedIncomplete ||
		accepted.HasKey || !e.keyErased(t, job.ID) || !accepted.HasReport {
		t.Fatalf("accepted = %+v sync=%+v %v", accepted, accepted.Sync, err)
	}
}

// A switch whose last catch-up stops before its reconcile (no API calls, the plan's storage) is not a
// switch that checked and found something missing: it says why, keeps the key, and cannot be accepted;
// once fixed, switching again runs the catch-up and its reconcile.
func TestASwitchStoppedBeforeItsReconcileSaysWhyAndCannotBeAccepted(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) { return nil, freshdesk.ErrPlanNoAPI })
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	got := e.get(t, job.ID)
	if got.State != importjobs.StateSyncPaused || got.Sync.State != importjobs.SyncSwitchPaused || code(got) != importjobs.CodePlanNoAPI ||
		got.ErrorMessage == nil || !strings.Contains(*got.ErrorMessage, "I have switched again") || !got.HasKey {
		t.Fatalf("a switch stopped before its reconcile = %+v sync=%+v", got, got.Sync)
	}
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, true); !errors.Is(err, importjobs.ErrState) {
		t.Fatalf("accept_incomplete with no reconcile to accept = %v", err)
	}
	stub.set(nil)
	if again, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil || again.Sync.State != importjobs.SyncSwitching {
		t.Fatalf("switch again = %+v %v", again, err)
	}
	tick(t, w)
	if got := e.get(t, job.ID); got.Sync.State != importjobs.SyncSwitched || got.Sync.AcceptedIncomplete || got.HasKey {
		t.Fatalf("after switching again = %+v sync=%+v", got, got.Sync)
	}
}

func TestSwitchWhileAPassRunsIsTakenAndRunsAfterIt(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	running := make(chan struct{})
	var modes []freshdesk.Mode
	var mu sync.Mutex
	importjobs.StubImporter(w, func(ctx context.Context, o freshdesk.Options) (*freshdesk.Report, error) {
		mu.Lock()
		modes = append(modes, o.Mode)
		mu.Unlock()
		if o.Mode == freshdesk.ModeSync {
			close(running)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &freshdesk.Report{Status: freshdesk.StatusOK}, nil
	}, nil, nil)
	e.due(t, job.ID)
	if err := w.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-running
	switching, err := e.service.Switch(context.Background(), e.a.id, job.ID, false)
	if err != nil || switching.Sync.State != importjobs.SyncSwitching {
		t.Fatalf("switch during a pass = %+v %v", switching, err)
	}
	waitDone(t, w)
	tick(t, w)
	got := e.get(t, job.ID)
	if got.Sync.State != importjobs.SyncSwitched || len(modes) != 2 || modes[1] != freshdesk.ModeFull {
		t.Fatalf("after the pass and the switch = %+v modes=%v", got.Sync, modes)
	}
}

func TestCancelWhileSwitchingOrAfterAnIncompleteSwitchStops(t *testing.T) {
	for _, when := range []string{"switching", "switch_incomplete"} {
		t.Run(when, func(t *testing.T) {
			e := newEnvOneConnection(t, true)
			stub := &syncStub{}
			w := e.syncWorker(t, stub, nil)
			job := e.syncing(t, w)
			if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
				t.Fatal(err)
			}
			if when == "switch_incomplete" {
				stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) {
					return &freshdesk.Report{Status: freshdesk.StatusUnverified}, nil
				})
				tick(t, w)
			}
			stopped, err := e.service.Cancel(context.Background(), e.a.id, job.ID)
			if err != nil || stopped.Sync.State != importjobs.SyncStopped || stopped.HasKey || !e.keyErased(t, job.ID) {
				t.Fatalf("cancel = %+v %v", stopped, err)
			}
			runs := len(stub.runs)
			e.due(t, job.ID)
			tick(t, w)
			if len(stub.runs) != runs {
				t.Fatal("a stopped switch ran")
			}
			if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); !errors.Is(err, importjobs.ErrState) {
				t.Fatalf("switch after a stop = %v", err)
			}
		})
	}
}

func TestASyncPassWaitsBehindTheJobsPeopleWaitFor(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	e.exec(t, `UPDATE import_jobs SET next_run_at=now()-interval '1 hour' WHERE id=$1`, job.ID)
	other := e.preview(t, e.b) // due now, after the pass
	one := importjobs.NewWorker(importjobs.WorkerOptions{DB: e.db, Keys: e.keys, Interval: time.Hour, Heartbeat: 20 * time.Millisecond,
		Flush: 10 * time.Millisecond, Lease: time.Minute, Workers: 1})
	importjobs.StubImporter(one, stub.run, func(context.Context, freshdesk.Options) (*freshdesk.PreviewResult, error) {
		return &freshdesk.PreviewResult{Source: "freshdesk:account:888", Agents: []freshdesk.PreviewAgent{}}, nil
	}, nil)
	tick(t, one)
	if got, _ := e.service.Get(context.Background(), e.b.id, other.ID); got.State != importjobs.StatePreviewed {
		t.Fatalf("the preview waited behind a sync pass: %+v", got)
	}
	if len(stub.runs) != 1 {
		t.Fatal("the pass ran before the preview")
	}
	tick(t, one)
	if len(stub.runs) != 2 {
		t.Fatal("the pass did not run after the preview")
	}
}

func TestALostLeaseInTheMiddleOfAPassRunsItAgainFromTheSameWatermark(t *testing.T) {
	e := newEnvOneConnection(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	// A worker that died in a pass: running, its lease over.
	e.exec(t, `UPDATE import_jobs SET state='running', claim_token=gen_random_uuid(), lease_until=now()-interval '1 second', next_run_at=now() WHERE id=$1`, job.ID)
	tick(t, w)
	pass := stub.last()
	if pass.Mode != freshdesk.ModeSync || !pass.Since.Equal(listedUpTo.Add(-10*time.Minute)) {
		t.Fatalf("the pass after a crash = mode %v since %v", pass.Mode, pass.Since)
	}
	if got := e.get(t, job.ID); got.State != importjobs.StateSyncing {
		t.Fatalf("after the crashed pass ran again = %+v", got)
	}
}

// A new sync pass, and the last catch-up of a switch, start with no progress: while they run, the counts
// of the pass before are never shown as theirs.
func TestANewSyncPassOrSwitchStartsWithNoProgress(t *testing.T) {
	e := newEnv(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	stale := func() {
		e.exec(t, `UPDATE import_jobs SET progress='{"step":"importing tickets","done":40,"total":40,"api_calls":3}' WHERE id=$1`, job.ID)
	}
	var seen []*importjobs.Progress
	stub.set(func(o freshdesk.Options) (*freshdesk.Report, error) {
		got := e.get(t, job.ID)
		seen = append(seen, got.Progress)
		if o.Mode == freshdesk.ModeSync {
			return &freshdesk.Report{Status: freshdesk.StatusInterim, Interim: true, ListedUpTo: o.Since}, nil
		}
		return &freshdesk.Report{Status: freshdesk.StatusOK, ListedUpTo: &listedUpTo}, nil
	})
	stale()
	if _, err := e.service.SyncNow(context.Background(), e.a.id, job.ID); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	stale()
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	if len(seen) != 2 || seen[0] != nil || seen[1] != nil {
		t.Fatalf("progress as each pass started = %+v", seen)
	}
}
