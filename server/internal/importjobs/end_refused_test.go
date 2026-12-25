package importjobs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/importjobs"
)

// refuse makes the first n writes of event on table that match when fail, as a database fault would. A sequence
// counts them (as the owner: the app's role has no use of it), since a refused write rolls back everything else its
// transaction did.
func (e *env) refuse(t *testing.T, event, table, when string, n int) {
	t.Helper()
	e.exec(t, `CREATE SEQUENCE refused_writes`)
	e.exec(t, fmt.Sprintf(`CREATE FUNCTION refuse_write() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$ BEGIN
		IF nextval('refused_writes') <= %d THEN RAISE EXCEPTION 'write refused for the test'; END IF;
		RETURN COALESCE(NEW, OLD); END $$`, n))
	if when != "" {
		when = "WHEN (" + when + ")"
	}
	e.exec(t, fmt.Sprintf(`CREATE TRIGGER refuse_write BEFORE %s ON %s FOR EACH ROW %s EXECUTE FUNCTION refuse_write()`, event, table, when))
}

// refuseEnds refuses the first n writes that move a job to a state it ends in.
func (e *env) refuseEnds(t *testing.T, n int) {
	t.Helper()
	e.refuse(t, "UPDATE", "import_jobs", `NEW.state IS DISTINCT FROM OLD.state AND NEW.state IN ('finished','failed','cancelled')`, n)
}

// An undo commits what it removes before the job ends. A rerun after a refused end does not undo again (the
// ledger is gone, so it would fail with "no import"): it ends the job with the report of the run that undid,
// and the Freshdesk agents of the account go with it.
func TestAnUndoWhoseEndWasRefusedOnceEndsOnTheNextRunWithItsReport(t *testing.T) {
	e := newEnv(t, true)
	job := e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', started_at=now(), sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, job.ID)
	undo, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.refuse(t, "DELETE", "import_people", "", 1)
	w := e.worker(t, e.keys)
	var undos atomic.Int32
	importjobs.StubImporter(w, nil, nil, func(_ context.Context, o freshdesk.UndoOptions) (freshdesk.UndoResult, error) {
		if undos.Add(1) > 1 {
			// What freshdesk.Undo answers once its ledger is gone.
			return freshdesk.UndoResult{}, freshdesk.ErrNoImport
		}
		return freshdesk.UndoResult{Source: o.Source, Conversations: 5}, nil
	})
	tick(t, w)
	if got := e.get(t, undo.ID); got.State != importjobs.StateRetryWait || code(got) != importjobs.CodeEndFailed {
		t.Fatalf("undo = %s %s %v after its end was refused, want retry_wait with %q", got.State, code(got), *got.ErrorMessage, importjobs.CodeEndFailed)
	}
	e.runnable(t, undo.ID)
	tick(t, w)

	got := e.get(t, undo.ID)
	if got.State != importjobs.StateFinished || got.ErrorCode != nil || !got.HasReport {
		t.Fatalf("undo = %+v (code %s), want finished with its report", got, code(got))
	}
	if n := undos.Load(); n != 1 {
		t.Fatalf("the undo ran %d times, want once: what it removed was committed", n)
	}
	raw, markdown, ok, err := e.service.Report(context.Background(), e.a.id, undo.ID)
	var report freshdesk.UndoResult
	if err != nil || !ok || json.Unmarshal(raw, &report) != nil || report.Conversations != 5 || markdown == nil || !strings.Contains(*markdown, "Conversations removed: 5") {
		t.Fatalf("report = %s markdown=%v ok=%v err=%v, want the report of the run that undid", raw, markdown, ok, err)
	}
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_people WHERE workspace_id=$1`, e.a.id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the undo left %d Freshdesk agents (%v)", n, err)
	}
}

// An undo given up after its end was refused three times had removed everything. "Try undo again" starts a new
// undo: it finishes that one, with the report of what was removed, and does not fail on the import that is gone.
// It undoes again only what came in since.
func TestTryUndoAgainFinishesAnUndoWhoseEndWasGivenUp(t *testing.T) {
	for name, c := range map[string]struct {
		importedSince bool
		conversations int
	}{
		"nothing imported since":         {false, 5},
		"the account was imported since": {true, 2},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, true)
			job := e.previewWithAgents(t)
			e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', started_at=now(), sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, job.ID)
			ledger := func(ticket string) {
				e.exec(t, `INSERT INTO import_items (workspace_id, source, entity, source_id, status) VALUES ($1, $2, 'ticket', $3, 'done')`, e.a.id, peopleSource, ticket)
			}
			ledger("1001")
			undo, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			e.refuse(t, "DELETE", "import_people", "", 3)
			w := e.worker(t, e.keys)
			removes := 5
			e.undoesTheLedger(w, &removes)
			e.keepRunning(t, w, undo.ID)
			if got := e.get(t, undo.ID); got.State != importjobs.StateFailed || code(got) != importjobs.CodeEndFailed {
				t.Fatalf("undo = %s %s after its end was refused three times, want failed with %q", got.State, code(got), importjobs.CodeEndFailed)
			}
			if c.importedSince {
				ledger("1002")
				removes = 2
			}

			again, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			tick(t, w)
			got := e.get(t, again.ID)
			if got.State != importjobs.StateFinished || got.ErrorCode != nil || !got.HasReport {
				t.Fatalf("the second undo = %s (code %s, %s), want finished with the report", got.State, code(got), value(got.ErrorMessage))
			}
			raw, markdown, _, err := e.service.Report(context.Background(), e.a.id, again.ID)
			var report freshdesk.UndoResult
			if err != nil || json.Unmarshal(raw, &report) != nil || report.Conversations != c.conversations || markdown == nil ||
				!strings.Contains(*markdown, fmt.Sprintf("Conversations removed: %d", c.conversations)) {
				t.Fatalf("report = %s markdown=%s err=%v, want %d conversations removed", raw, value(markdown), err, c.conversations)
			}
			var left int
			if err := e.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM import_people WHERE workspace_id=$1) + (SELECT count(*) FROM import_items WHERE workspace_id=$1)`, e.a.id).Scan(&left); err != nil || left != 0 {
				t.Fatalf("%d Freshdesk agents or ledger rows left (%v)", left, err)
			}
		})
	}
}

// undoesTheLedger makes w undo as freshdesk.Undo does: the ledger goes with what it lists, and without one there is
// no import. It reports *removes conversations.
func (e *env) undoesTheLedger(w *importjobs.Worker, removes *int) {
	importjobs.StubImporter(w, nil, nil, func(ctx context.Context, o freshdesk.UndoOptions) (freshdesk.UndoResult, error) {
		tag, err := e.pool.Exec(ctx, `DELETE FROM import_items i USING workspaces w WHERE w.slug=$1 AND i.workspace_id=w.id AND i.source=$2`, o.WorkspaceSlug, o.Source)
		if err != nil {
			return freshdesk.UndoResult{}, err
		}
		if tag.RowsAffected() == 0 {
			return freshdesk.UndoResult{}, freshdesk.ErrNoImport
		}
		return freshdesk.UndoResult{Source: o.Source, Conversations: *removes}, nil
	})
}

// undoing is an import of workspace a that ended with one ticket, and its undo, queued.
func (e *env) undoing(t *testing.T) (job, undo importjobs.Job) {
	t.Helper()
	job = e.previewWithAgents(t)
	e.exec(t, `UPDATE import_jobs SET state='finished', status='OK', started_at=now(), sealed_key=NULL, sealed_key_id=NULL WHERE id=$1`, job.ID)
	e.exec(t, `INSERT INTO import_items (workspace_id, source, entity, source_id, status) VALUES ($1, $2, 'ticket', '1001', 'done')`, e.a.id, peopleSource)
	undo, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	return job, undo
}

func (e *env) count(t *testing.T, from, workspaceID string) (n int) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM `+from+` AND workspace_id=$1`, workspaceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A database fault can refuse every write of the job after the undo committed what it removed, so nothing marks
// that undo. The run after it finds no import left, and that is the end of the undo, not an error.
func TestAnUndoWhoseEveryJobWriteWasRefusedEndsOnTheNextRun(t *testing.T) {
	e := newEnv(t, true)
	_, undo := e.undoing(t)
	e.refuse(t, "UPDATE", "import_jobs", `OLD.state='running' AND NEW.state<>'running'`, always)
	w := e.worker(t, e.keys)
	removes := 5
	e.undoesTheLedger(w, &removes)
	tick(t, w)
	if got := e.get(t, undo.ID); got.State != importjobs.StateRunning || got.ErrorCode != nil || e.column(t, undo.ID, "end_failures").(int32) != 0 {
		t.Fatalf("undo = %s %s, want it still running with nothing recorded", got.State, code(got))
	}
	e.exec(t, `DROP TRIGGER refuse_write ON import_jobs`)
	e.runnable(t, undo.ID)
	tick(t, w)
	if got := e.get(t, undo.ID); got.State != importjobs.StateFinished || got.ErrorCode != nil || got.HasReport {
		t.Fatalf("undo = %s (code %s, %s), want finished, without a report: none was saved", got.State, code(got), value(got.ErrorMessage))
	}
	if n := e.count(t, "import_people WHERE true", e.a.id); n != 0 {
		t.Fatalf("the undo left %d Freshdesk agents", n)
	}
}

// Stopping an undo that waits to record its end leaves what it removed removed. Undo again ends it, with the
// report the stopped one saved.
func TestUndoAgainAfterAStoppedUndoEndsWithItsReport(t *testing.T) {
	e := newEnv(t, true)
	job, undo := e.undoing(t)
	e.refuse(t, "DELETE", "import_people", "", 1)
	w := e.worker(t, e.keys)
	removes := 5
	e.undoesTheLedger(w, &removes)
	tick(t, w)
	if got, err := e.service.Cancel(context.Background(), e.a.id, undo.ID); err != nil || got.State != importjobs.StateCancelled {
		t.Fatalf("cancel = %+v (%v)", got, err)
	}
	again, err := e.service.Undo(context.Background(), e.a.id, e.a.agentID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	tick(t, w)
	if got := e.get(t, again.ID); got.State != importjobs.StateFinished || got.ErrorCode != nil {
		t.Fatalf("the second undo = %s (code %s, %s), want finished", got.State, code(got), value(got.ErrorMessage))
	}
	raw, markdown, _, err := e.service.Report(context.Background(), e.a.id, again.ID)
	var report freshdesk.UndoResult
	if err != nil || json.Unmarshal(raw, &report) != nil || report.Conversations != 5 || !strings.Contains(value(markdown), "Conversations removed: 5") {
		t.Fatalf("report = %s markdown=%s err=%v, want the stopped undo's", raw, value(markdown), err)
	}
	if n := e.count(t, "import_people WHERE true", e.a.id); n != 0 {
		t.Fatalf("the undo left %d Freshdesk agents", n)
	}
}

// Two workspaces imported the same Freshdesk account. The undo of one, with nothing left to remove, ends with the
// importer's own undo: it takes no report from the other and changes nothing there.
func TestAnUndoWithNothingLeftEndsOnlyInItsOwnWorkspace(t *testing.T) {
	e := newEnv(t, true)
	job, undo := e.undoing(t)
	e.exec(t, `DELETE FROM import_items WHERE workspace_id=$1`, e.a.id)
	for _, w := range []workspace{e.a, e.b} {
		e.exec(t, `INSERT INTO results_state(workspace_id,baseline_source,baseline_anchor_at) VALUES($1,$2,now())
			ON CONFLICT (workspace_id) DO UPDATE SET baseline_source=EXCLUDED.baseline_source, baseline_anchor_at=EXCLUDED.baseline_anchor_at`, w.id, peopleSource)
	}
	e.exec(t, `INSERT INTO import_people SELECT (jsonb_populate_record(p, jsonb_build_object('workspace_id',$2::text,'linked_agent_id',NULL,'linked_by_email',false))).* FROM import_people p WHERE workspace_id=$1`, e.a.id, e.b.id)
	e.exec(t, `INSERT INTO import_items (workspace_id, source, entity, source_id, status) VALUES ($1, $2, 'ticket', '1001', 'done')`, e.b.id, peopleSource)
	e.exec(t, `WITH i AS (INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,state,phase,started_at)
			VALUES($1,'import','freshdesk','acme.freshdesk.com',$2,'finished','full',now()) RETURNING id)
		INSERT INTO import_jobs(workspace_id,kind,source,domain,account_source,undo_of,state,phase,error_code,report)
		SELECT $1,'undo','freshdesk','acme.freshdesk.com',$2,id,'failed','undo','end_failed','{"conversations":7}' FROM i`, e.b.id, peopleSource)

	w := importjobs.NewWorker(importjobs.WorkerOptions{Pool: e.pool, DB: e.db, Keys: e.keys, Interval: time.Hour, Lease: time.Minute})
	tick(t, w)
	if got := e.get(t, undo.ID); got.State != importjobs.StateFinished || got.ErrorCode != nil || got.HasReport {
		t.Fatalf("undo of %s = %s (code %s, %s), want finished without the other workspace's report", job.ID, got.State, code(got), value(got.ErrorMessage))
	}
	baseline := "results_state WHERE baseline_source='" + peopleSource + "'"
	if people, marked := e.count(t, "import_people WHERE true", e.a.id), e.count(t, baseline, e.a.id); people != 0 || marked != 0 {
		t.Fatalf("the undo left %d Freshdesk agents and %d results baselines of the import", people, marked)
	}
	for from, want := range map[string]int{"import_people WHERE true": 2, "import_items WHERE true": 1, baseline: 1,
		"import_jobs WHERE kind='undo' AND state='failed' AND error_code='end_failed'": 1} {
		if n := e.count(t, from, e.b.id); n != want {
			t.Errorf("the other workspace has %d of %s, want %d untouched", n, from, want)
		}
	}
}

// A preview whose end is refused does not wait to retry: it would take the slot of the one active import, or,
// with an import active, stay previewing and run again for ever. It ends with its own reason.
func TestAPreviewWhoseEndIsRefusedFailsWithItsOwnReason(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprintf("another import active %v", active), func(t *testing.T) {
			e := newEnv(t, true)
			var other importjobs.Job
			if active {
				other = e.started(t)
				e.exec(t, `UPDATE import_jobs SET state='retry_wait', next_run_at=now()+interval '1 hour' WHERE id=$1`, other.ID)
			}
			job := e.preview(t, e.a)
			e.refuseEnds(t, 1)
			w := e.worker(t, e.keys)
			var previews atomic.Int32
			importjobs.StubImporter(w, nil, func(context.Context, freshdesk.Options) (*freshdesk.PreviewResult, error) {
				previews.Add(1)
				return nil, freshdesk.ErrUnavailable
			}, nil)
			tick(t, w)
			e.runnable(t, job.ID)
			tick(t, w)

			got := e.get(t, job.ID)
			if got.State != importjobs.StateFailed || code(got) != importjobs.CodeUnavailable || !e.keyErased(t, job.ID) {
				t.Fatalf("preview = %+v (code %s), want failed with %q and its key erased", got, code(got), importjobs.CodeUnavailable)
			}
			if n := previews.Load(); n != 1 {
				t.Fatalf("the preview ran %d times, want once", n)
			}
			if active {
				if o := e.get(t, other.ID); o.State != importjobs.StateRetryWait {
					t.Fatalf("the active import = %+v, want it left waiting", o)
				}
			} else if a, err := e.service.Active(context.Background(), e.a.id); err != nil || a != nil {
				t.Fatalf("active = %+v (%v), want no active import", a, err)
			}
		})
	}
}

// An end of its own (a code that says why, or a stop the person asked for) whose write is refused keeps that
// state and code: end_failed is for the end's other writes.
func TestAFailureWithItsOwnCodeKeepsItWhenItsEndIsRefused(t *testing.T) {
	e := newEnv(t, true)
	job := e.started(t)
	e.refuseEnds(t, 1)
	w := e.worker(t, e.keys)
	importjobs.StubImporter(w, func(context.Context, freshdesk.Options) (*freshdesk.Report, error) {
		return nil, freshdesk.ErrKeyRejected
	}, nil, nil)
	tick(t, w)
	got := e.get(t, job.ID)
	if got.State != importjobs.StateFailed || code(got) != importjobs.CodeKeyRejected || !e.keyErased(t, job.ID) {
		t.Fatalf("job = %+v (code %s), want failed with %q", got, code(got), importjobs.CodeKeyRejected)
	}
}

// A stop whose end is refused, even twice, ends cancelled; the run after it ends the job without asking
// Freshdesk again.
func TestACancelWhoseEndIsRefusedStaysACancelAndDoesNotRunAgain(t *testing.T) {
	e := newEnv(t, true)
	job := e.started(t)
	e.refuseEnds(t, 2)
	w := e.worker(t, e.keys)
	var runs atomic.Int32
	running := make(chan struct{}, 1)
	importjobs.StubImporter(w, func(ctx context.Context, _ freshdesk.Options) (*freshdesk.Report, error) {
		runs.Add(1)
		running <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil, nil)
	if err := w.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-running
	if _, err := e.service.Cancel(context.Background(), e.a.id, job.ID); err != nil {
		t.Fatal(err)
	}
	w.Wait()
	e.runnable(t, job.ID)
	tick(t, w)

	got := e.get(t, job.ID)
	if got.State != importjobs.StateCancelled || got.ErrorCode != nil || got.CancelRequested || !e.keyErased(t, job.ID) {
		t.Fatalf("job = %+v (code %s), want cancelled", got, code(got))
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("Freshdesk was asked %d times, want once: the stop was asked for", n)
	}
}

// A preview whose last write (the job moving to previewed, with the Freshdesk agents it read) keeps being refused
// fails at once with end_failed: a preview is not retried in the background, so it neither takes the slot of the
// one active import nor reads Freshdesk again. The person sees why and can ask again.
func TestAPreviewWhoseLastWriteKeepsBeingRefusedFailsWithoutReadingFreshdeskAgain(t *testing.T) {
	for name, refuse := range map[string]func(e *env, t *testing.T){
		"the job":              func(e *env, t *testing.T) { e.refuse(t, "UPDATE", "import_jobs", `NEW.state = 'previewed'`, 1000) },
		"the Freshdesk agents": func(e *env, t *testing.T) { e.refuse(t, "INSERT", "import_people", "", 1000) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, true)
			job := e.preview(t, e.a)
			refuse(e, t)
			w := e.worker(t, e.keys)
			var previews atomic.Int32
			importjobs.StubImporter(w, nil, func(context.Context, freshdesk.Options) (*freshdesk.PreviewResult, error) {
				previews.Add(1)
				return &freshdesk.PreviewResult{Domain: "acme.freshdesk.com", AccountID: 777, Source: "freshdesk:account:777",
					Agents: []freshdesk.PreviewAgent{{ID: 101, Name: "Alice", Email: "alice@old.example", Active: true}}}, nil
			}, nil)
			for range 5 {
				tick(t, w)
				e.runnable(t, job.ID)
			}

			got := e.get(t, job.ID)
			if got.State != importjobs.StateFailed || code(got) != importjobs.CodeEndFailed || !e.keyErased(t, job.ID) {
				t.Fatalf("preview = %+v (code %s), want failed with %q and its key erased", got, code(got), importjobs.CodeEndFailed)
			}
			if got.ErrorMessage == nil || !strings.Contains(*got.ErrorMessage, "write refused for the test") {
				t.Fatalf("error message = %v, want it to say what refused the write", got.ErrorMessage)
			}
			if n := previews.Load(); n != 1 {
				t.Fatalf("Freshdesk was read %d times, want once", n)
			}
			if a, err := e.service.Active(context.Background(), e.a.id); err != nil || a != nil {
				t.Fatalf("active = %+v (%v), want no active import", a, err)
			}
		})
	}
}
