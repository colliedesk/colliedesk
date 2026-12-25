package importjobs_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
)

// always is more writes than any test makes.
const always = 1000

// walking answers every run with report, ticking progress for the tickets the run skips, as a rerun that
// walks the account again does: that progress clears the crash count.
func walking(report freshdesk.Report) func(freshdesk.Options) (*freshdesk.Report, error) {
	return func(o freshdesk.Options) (*freshdesk.Report, error) {
		o.OnProgress(freshdesk.ProgressEvent{Phase: "importing tickets", Done: 0, Total: 2})
		o.OnProgress(freshdesk.ProgressEvent{Phase: "importing tickets", Done: 2, Total: 2})
		out := report
		return &out, nil
	}
}

// fullPasses counts the runs that read the whole account.
func (s *syncStub) fullPasses() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, o := range s.runs {
		if o.Mode == freshdesk.ModeFull {
			n++
		}
	}
	return n
}

// keepRunning makes the job due and runs it, ten times over.
func (e *env) keepRunning(t *testing.T, w *importjobs.Worker, id string) {
	t.Helper()
	for range 10 {
		tick(t, w)
		e.runnable(t, id)
	}
}

// startedInSync is a started import of workspace a that keeps in sync, before its full pass.
func (e *env) startedInSync(t *testing.T) importjobs.Job {
	t.Helper()
	none := 0
	job, err := e.service.Preview(context.Background(), e.a.id, e.a.agentID, "acme.freshdesk.com", testKey, importjobs.Options{RecentDays: &none, KeepInSync: true})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE import_jobs SET state='previewed', account_source='freshdesk:account:777', preview='{}' WHERE id=$1`, job.ID)
	if job, err = e.service.Start(context.Background(), e.a.id, job.ID); err != nil {
		t.Fatal(err)
	}
	return job
}

// The full pass of an import kept in sync ends in the same transaction as any import (links, milestone). When
// that keeps failing the account is read three times, not every lease for ever, and the report stays.
func TestAnImportKeptInSyncWhoseFirstEndKeepsFailingStops(t *testing.T) {
	e := newEnv(t, true)
	job := e.startedInSync(t)
	e.refuseMilestone(t)
	stub := &syncStub{answer: walking(freshdesk.Report{Status: freshdesk.StatusOK, ListedUpTo: &listedUpTo})}
	w := e.syncWorker(t, stub, nil)
	e.keepRunning(t, w, job.ID)
	got := e.get(t, job.ID)
	if n := stub.fullPasses(); n != 3 {
		t.Fatalf("the whole account was read %d times, want 3", n)
	}
	if got.State != importjobs.StateFailed || code(got) != importjobs.CodeEndFailed || !got.HasReport || !e.keyErased(t, job.ID) {
		t.Fatalf("job = %+v (code %s), want failed with %q, its report kept and its key erased", got, code(got), importjobs.CodeEndFailed)
	}
}

// One refused end is tried again, and an import that then goes on syncing starts its next end with no
// failures counted.
func TestAnImportKeptInSyncGoesOnAfterOneRefusedEnd(t *testing.T) {
	e := newEnv(t, true)
	job := e.startedInSync(t)
	lift := e.refuseMilestone(t)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	tick(t, w)
	if got := e.get(t, job.ID); got.State != importjobs.StateRetryWait || code(got) != importjobs.CodeEndFailed || !got.HasKey {
		t.Fatalf("job = %+v (code %s) after a refused end, want retry_wait with its key", got, code(got))
	}
	lift()
	e.runnable(t, job.ID)
	tick(t, w)
	if got := e.get(t, job.ID); got.State != importjobs.StateSyncing || got.ErrorCode != nil || e.column(t, job.ID, "end_failures").(int32) != 0 {
		t.Fatalf("job = %+v (code %s), want it syncing with no end failure counted", got, code(got))
	}
}

// A pass of the sync whose end is refused waits longer each time and says why; the sync, its key and its
// watermark stay, so nothing Freshdesk changed is skipped.
func TestASyncPassWhoseEndIsRefusedBacksOffAndKeepsItsPlace(t *testing.T) {
	e := newEnv(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	later := listedUpTo.Add(2 * time.Hour)
	stub.set(walking(freshdesk.Report{Status: freshdesk.StatusInterim, Interim: true, ListedUpTo: &later, Changed: 2}))
	e.refuse(t, "UPDATE", "import_jobs", `OLD.state='running' AND NEW.state='syncing' AND NEW.sync_error_code IS NULL`, 1)
	e.runnable(t, job.ID)
	tick(t, w)
	got := e.get(t, job.ID)
	if got.State != importjobs.StateSyncing || got.Sync.LastErrorCode == nil || *got.Sync.LastErrorCode != importjobs.CodeEndFailed ||
		got.Sync.LastErrorMessage == nil || !strings.Contains(*got.Sync.LastErrorMessage, "write refused for the test") || !got.HasKey {
		t.Fatalf("after a refused pass = %+v sync=%+v, want syncing with %q", got, got.Sync, importjobs.CodeEndFailed)
	}
	if !e.column(t, job.ID, "claim_token IS NULL AND next_run_at > now()").(bool) || !e.column(t, job.ID, "sync_watermark").(time.Time).Equal(listedUpTo) {
		t.Fatal("a refused pass runs again at once, or moved the watermark past what it did not record")
	}
	e.runnable(t, job.ID)
	tick(t, w)
	if got := e.get(t, job.ID); got.Sync.LastErrorCode != nil || !e.column(t, job.ID, "sync_watermark").(time.Time).Equal(later) {
		t.Fatalf("the next pass = %+v, want the error cleared and the watermark moved", got.Sync)
	}
}

// A sync whose ends were refused for a day is mailed once, without the database's own words.
func TestASyncWhoseEndsWereRefusedForADayIsMailedInPlainWords(t *testing.T) {
	e := newEnv(t, true)
	mailer := &fakeMailer{}
	w := e.syncWorker(t, &syncStub{}, mailer)
	job := e.syncing(t, w)
	mails := len(mailer.sent)
	e.refuse(t, "UPDATE", "import_jobs", `OLD.state='running' AND NEW.state='syncing' AND NEW.sync_error_code IS NULL`, 1)
	e.exec(t, `UPDATE import_jobs SET next_run_at=now(), sync_error_since=now()-interval '25 hours' WHERE id=$1`, job.ID)
	tick(t, w)
	if n := len(mailer.sent) - mails; n != 1 {
		t.Fatalf("%d mails, want one", n)
	}
	mail := mailer.sent[mails].message
	if !strings.Contains(mail, "the server could not record the end of the sync pass") || strings.Contains(mail, "write refused") || strings.Contains(mail, "SQLSTATE") {
		t.Fatalf("mail = %s\nwant what happened without the database error", mail)
	}
	if got := e.get(t, job.ID); !strings.Contains(value(got.Sync.LastErrorMessage), "write refused for the test") {
		t.Fatalf("last error = %s, want the database error kept for the page", value(got.Sync.LastErrorMessage))
	}
}

// The last catch-up of a switch reads the whole account. When its end keeps failing, whatever its check
// found, it is read three times, then the switch pauses with its key and the report; switching again goes on.
func TestASwitchWhoseEndKeepsFailingPausesWithItsKey(t *testing.T) {
	for name, c := range map[string]struct{ status, refused string }{
		"check OK":            {freshdesk.StatusOK, `NEW.state='finished'`},
		"check found missing": {freshdesk.StatusUnverified, `NEW.error_code='switch_incomplete'`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, true)
			stub := &syncStub{}
			mailer := &fakeMailer{}
			w := e.syncWorker(t, stub, mailer)
			job := e.syncing(t, w)
			before, mails := stub.fullPasses(), len(mailer.sent)
			stub.set(walking(freshdesk.Report{Status: c.status}))
			if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
				t.Fatal(err)
			}
			e.refuse(t, "UPDATE", "import_jobs", `OLD.state='running' AND `+c.refused, 3)
			e.keepRunning(t, w, job.ID)
			got := e.get(t, job.ID)
			if n := stub.fullPasses() - before; n != 3 {
				t.Fatalf("the switch read the whole account %d times, want 3", n)
			}
			if got.State != importjobs.StateSyncPaused || got.Sync.State != importjobs.SyncSwitchPaused || code(got) != importjobs.CodeEndFailed || !got.HasKey || !got.HasReport {
				t.Fatalf("job = %+v sync=%+v (code %s), want the switch paused with its key and report", got, got.Sync, code(got))
			}
			// The page heads the report with the job's status: "OK" over a report with missing items reads as done.
			if status := e.reportStatus(t, job.ID); got.Status == nil || *got.Status != c.status || status != c.status {
				t.Fatalf("job status = %v over a report that says %s, want both %s", value(got.Status), status, c.status)
			}
			if n := len(mailer.sent) - mails; n != 1 {
				t.Fatalf("%d mails, want one", n)
			}
			// The page's details say what the database refused; the mail says what happened and what to do.
			mail := mailer.sent[len(mailer.sent)-1].message
			if !strings.Contains(value(got.ErrorMessage), "write refused for the test") || strings.Contains(mail, "write refused") || strings.Contains(mail, "SQLSTATE") ||
				!strings.Contains(mail, "The server could not record the end of the switch 3 times.") || !strings.Contains(mail, "Choose I have switched again") {
				t.Fatalf("mail = %s\nerror message = %s\nwant the database error in the message only", mail, value(got.ErrorMessage))
			}
			if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, true); !errors.Is(err, importjobs.ErrState) {
				t.Fatalf("accepting a switch whose end was not recorded = %v, want refused", err)
			}
			stub.set(nil)
			if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
				t.Fatal(err)
			}
			if n := e.column(t, job.ID, "end_failures").(int32); n != 0 {
				t.Fatalf("a new switch starts with %d end failures", n)
			}
			tick(t, w)
			if got := e.get(t, job.ID); got.Sync.State != importjobs.SyncSwitched || got.HasKey {
				t.Fatalf("after switching again = %+v sync=%+v", got, got.Sync)
			}
		})
	}
}

// reportStatus is the status the kept report itself says.
func (e *env) reportStatus(t *testing.T, id string) string {
	t.Helper()
	status, _ := e.column(t, id, "report->>'status'").(string)
	return status
}

func value(s *string) string {
	if s == nil {
		return "null"
	}
	return *s
}

// A paused switch whose new report the database refuses keeps the report it had, and the status of that report.
func TestAPausedSwitchWhoseReportIsRefusedKeepsTheOldReportWithItsStatus(t *testing.T) {
	e := newEnv(t, true)
	stub := &syncStub{}
	w := e.syncWorker(t, stub, nil)
	job := e.syncing(t, w)
	stub.set(walking(freshdesk.Report{Status: freshdesk.StatusUnverified}))
	if _, err := e.service.Switch(context.Background(), e.a.id, job.ID, false); err != nil {
		t.Fatal(err)
	}
	e.refuse(t, "UPDATE", "import_jobs", `NEW.report IS DISTINCT FROM OLD.report`, always)
	e.keepRunning(t, w, job.ID)
	got := e.get(t, job.ID)
	if got.Sync.State != importjobs.SyncSwitchPaused || value(got.Status) != freshdesk.StatusOK || e.reportStatus(t, job.ID) != freshdesk.StatusOK {
		t.Fatalf("job = %+v (status %s) with a report that says %s, want the switch paused with the old report and its status", got, value(got.Status), e.reportStatus(t, job.ID))
	}
}

// Refused ends count in a row: a pass whose result was recorded in between starts the count again, so the end
// after it gets its three tries.
func TestARecordedPassStartsTheCountOfRefusedEndsAgain(t *testing.T) {
	failed := freshdesk.Report{Status: freshdesk.StatusFailed, Failures: []freshdesk.Failure{{Entity: "ticket", FreshdeskID: "1"}}}
	for name, c := range map[string]struct {
		phase, refusedOnce string
		// answer is what full pass n (from 1) reports; passes is how many full passes three refused ends in a row take.
		answer func(n int) freshdesk.Report
		passes int
	}{
		"the move to the full pass": {importjobs.PhaseRecent, `OLD.phase='recent' AND NEW.phase='full'`,
			func(int) freshdesk.Report { return freshdesk.Report{Status: freshdesk.StatusOK} }, 3},
		// Pass 1 is refused its wait, pass 2 records it, passes 3 to 5 are refused their end.
		"the wait for failed items": {importjobs.PhaseFull, `NEW.error_code='retrying_failed_items'`,
			func(n int) freshdesk.Report {
				if n <= 2 {
					return failed
				}
				return freshdesk.Report{Status: freshdesk.StatusOK}
			}, 5},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, true)
			job := e.started(t)
			e.exec(t, `UPDATE import_jobs SET phase=$2 WHERE id=$1`, job.ID, c.phase)
			e.refuse(t, "UPDATE", "import_jobs", c.refusedOnce, 1)
			e.refuseMilestone(t)
			full := 0
			stub := &syncStub{answer: func(o freshdesk.Options) (*freshdesk.Report, error) {
				report := freshdesk.Report{Status: freshdesk.StatusOK}
				if o.Mode == freshdesk.ModeFull {
					full++
					report = c.answer(full)
				}
				return walking(report)(o)
			}}
			w := e.syncWorker(t, stub, nil)
			e.keepRunning(t, w, job.ID)
			if got := e.get(t, job.ID); full != c.passes || got.State != importjobs.StateFailed || code(got) != importjobs.CodeEndFailed {
				t.Fatalf("job = %s (code %s) after %d full passes, want failed with %q after %d", got.State, code(got), full, importjobs.CodeEndFailed, c.passes)
			}
			if n := e.column(t, job.ID, "end_failures").(int32); n != 3 {
				t.Fatalf("end_failures = %d, want 3", n)
			}
		})
	}
}

// The other writes that close a pass over Freshdesk are bounded the same way: the move from the recent pass
// to the full one, and the wait before failed items are tried again.
func TestAPassWhoseResultKeepsBeingRefusedStops(t *testing.T) {
	for name, c := range map[string]struct {
		phase, refused, status string
	}{
		"recent pass":       {importjobs.PhaseRecent, `OLD.phase='recent' AND NEW.phase='full'`, freshdesk.StatusOK},
		"failed items wait": {importjobs.PhaseFull, `NEW.error_code='retrying_failed_items'`, freshdesk.StatusFailed},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, true)
			job := e.started(t)
			e.exec(t, `UPDATE import_jobs SET phase=$2 WHERE id=$1`, job.ID, c.phase)
			e.refuse(t, "UPDATE", "import_jobs", c.refused, always)
			stub := &syncStub{answer: walking(freshdesk.Report{Status: c.status})}
			w := e.syncWorker(t, stub, nil)
			e.keepRunning(t, w, job.ID)
			if got := e.get(t, job.ID); len(stub.runs) != 3 || got.State != importjobs.StateFailed || code(got) != importjobs.CodeEndFailed {
				t.Fatalf("job = %+v (code %s) after %d runs, want failed with %q after 3", got, code(got), len(stub.runs), importjobs.CodeEndFailed)
			}
		})
	}
}

// When the report itself is what the database refuses, the job still ends: without the report, never by
// running for ever.
func TestAnEndWhoseReportIsRefusedStillEndsTheJob(t *testing.T) {
	e := newEnv(t, true)
	job := e.started(t)
	e.exec(t, `UPDATE import_jobs SET phase='full' WHERE id=$1`, job.ID)
	e.refuse(t, "UPDATE", "import_jobs", `NEW.report IS NOT NULL`, always)
	stub := &syncStub{answer: walking(freshdesk.Report{Status: freshdesk.StatusOK})}
	w := e.syncWorker(t, stub, nil)
	e.keepRunning(t, w, job.ID)
	if got := e.get(t, job.ID); len(stub.runs) != 3 || got.State != importjobs.StateFailed || code(got) != importjobs.CodeEndFailed || got.HasReport || !e.keyErased(t, job.ID) {
		t.Fatalf("job = %+v (code %s) after %d runs, want failed with %q after 3 and the key erased", got, code(got), len(stub.runs), importjobs.CodeEndFailed)
	}
}
