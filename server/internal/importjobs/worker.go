package importjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Worker timing defaults; WorkerOptions may shorten them in tests.
const (
	defaultInterval  = 5 * time.Second
	defaultLease     = 2 * time.Minute
	defaultHeartbeat = 30 * time.Second
	defaultFlush     = 2 * time.Second
	defaultWorkers   = 2
	// retryWindow is how long a job may stay unavailable without progress before it fails.
	retryWindow = 24 * time.Hour
	// maxCrashes is how often a job may be found running (its worker gone) without progress in between.
	maxCrashes = 5
	// maxFullRetries is how often a FAILED full pass runs again while its failures go down.
	maxFullRetries = 2
	// maxEndFailures is how often the transaction that ends a job may fail before the job fails without it.
	maxEndFailures = 3
	// relinkBatch is how many changed links one tick applies.
	relinkBatch = 20
	// etaWindow is the span the remaining-time estimate is computed over.
	etaWindow = 5 * time.Minute
)

// WorkerOptions configure the worker of one process.
type WorkerOptions struct {
	// Pool is the owner pool the importer runs on, as for the CLI.
	Pool    *pgxpool.Pool
	DB      *database.DB
	Keys    *Keys
	Storage attachments.Storage
	// Cloud, PlansOnSale and PaidStorageBytes are what the CLI passes the importer on this server.
	Cloud            bool
	PlansOnSale      []string
	PaidStorageBytes int64
	// BaseURL turns an account host into the API root; nil means https://<host>.
	BaseURL func(host string) string
	// Configure changes the importer options of every run; tests and end-to-end builds point the network at a fake.
	Configure func(*freshdesk.Options)
	// AfterReport runs once an import's reconcile report is ready (OK, FAILED or UNVERIFIED), outside its
	// transaction, with who started the import: the first AI backtest may start then. Nil does nothing.
	AfterReport func(ctx context.Context, workspaceID, agentID string) error
	// Mailer and MailFrom send the admins a notice when an import ends; nil sends nothing.
	Mailer   Mailer
	MailFrom string
	// Origin is the address of the app, for the link in the notice; with HelpCenterDomain it also gives
	// the importer the help center's address, which old Freshdesk help center links are pointed at.
	Origin, HelpCenterDomain string
	// SyncInterval is the time between two passes of a sync with Freshdesk; default DefaultSyncInterval.
	// SyncMaxTickets bounds a pass (freshdesk.Options.SyncMaxTickets); 0 is the importer's default.
	SyncInterval   time.Duration
	SyncMaxTickets int
	// Workers is how many jobs run at once in this process; default 2.
	Workers                           int
	Interval, Lease, Heartbeat, Flush time.Duration
	Now                               func() time.Time
	Logger                            *slog.Logger
}

// Worker runs due import jobs. One per process; several processes share the table by leases.
type Worker struct {
	options WorkerOptions
	slots   chan struct{}
	wg      sync.WaitGroup
	// relinking is set while a batch of links is applied.
	relinking atomic.Bool
	// The importer; tests replace it (export_test.go) to drive the job's states.
	runImport func(context.Context, *pgxpool.Pool, freshdesk.Options) (*freshdesk.Report, error)
	preview   func(context.Context, freshdesk.Options) (*freshdesk.PreviewResult, error)
	undo      func(context.Context, *pgxpool.Pool, attachments.Storage, freshdesk.UndoOptions) (freshdesk.UndoResult, error)
}

// maxReportedKeptGroups is how many kept groups an undo's JSON report names.
const maxReportedKeptGroups = 20

// NewWorker fills the defaults of options.
func NewWorker(options WorkerOptions) *Worker {
	if options.Workers <= 0 {
		options.Workers = defaultWorkers
	}
	for _, d := range []struct {
		value *time.Duration
		def   time.Duration
	}{{&options.Interval, defaultInterval}, {&options.Lease, defaultLease}, {&options.Heartbeat, defaultHeartbeat}, {&options.Flush, defaultFlush},
		{&options.SyncInterval, DefaultSyncInterval}} {
		if *d.value <= 0 {
			*d.value = d.def
		}
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.BaseURL == nil {
		options.BaseURL = func(host string) string { return "https://" + host }
	}
	return &Worker{options: options, slots: make(chan struct{}, options.Workers), runImport: freshdesk.Run, preview: freshdesk.Preview, undo: freshdesk.Undo}
}

// Run claims and runs due jobs until ctx ends, then waits for the running ones to stop. A job stopped
// by shutdown keeps its state; its lease expires and a worker runs it again.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.options.Interval)
	defer ticker.Stop()
	for {
		if err := w.Tick(ctx); err != nil && ctx.Err() == nil {
			w.options.Logger.Error("import jobs", "error", err)
		}
		select {
		case <-ctx.Done():
			w.wg.Wait()
			return
		case <-ticker.C:
		case <-w.options.Keys.wakeups:
		}
	}
}

// Tick expires stale previews and starts the due jobs that fit in the free slots. It does not wait
// for them; Wait does.
func (w *Worker) Tick(ctx context.Context) error {
	expired, err := expirePreviews(ctx, w.options.DB, w.options.Now().UTC())
	w.options.Keys.forget(expired...)
	w.startRelinks(ctx)
	free := cap(w.slots) - len(w.slots)
	if free == 0 || err != nil {
		return err
	}
	jobs, err := claimDue(ctx, w.options.DB, w.options.Keys.instance, w.options.Keys.ring.IDs(), w.options.Now().UTC(), free, w.options.Lease)
	for _, item := range jobs {
		w.slots <- struct{}{}
		w.wg.Add(1)
		go func() {
			defer func() { <-w.slots; w.wg.Done() }()
			if err := w.process(ctx, item); err != nil && !errors.Is(err, errLeaseLost) && ctx.Err() == nil {
				w.options.Logger.Error("import job", "job", item.id, "error", err)
			}
		}()
	}
	return err
}

// startRelinks applies the changed links of imported people in the background, one batch at a time.
func (w *Worker) startRelinks(ctx context.Context) {
	if !w.relinking.CompareAndSwap(false, true) {
		return
	}
	w.wg.Add(1)
	go func() {
		defer func() { w.relinking.Store(false); w.wg.Done() }()
		pending, err := claimRelinks(ctx, w.options.DB, relinkBatch)
		if err != nil && ctx.Err() == nil {
			w.options.Logger.Error("import links", "error", err)
		}
		for _, person := range pending {
			if err := applyLink(ctx, w.options.DB, person); err != nil && ctx.Err() == nil {
				w.options.Logger.Error("import link", "workspace", person.workspaceID, "error", err)
			}
		}
	}()
}

// Wait blocks until every job this worker started has stopped.
func (w *Worker) Wait() { w.wg.Wait() }

// Running is how many jobs this worker runs now. A process applies a new configuration only when it is 0,
// so no import is cut off by the restart of its worker.
func (w *Worker) Running() int { return len(w.slots) }

// errCancelRequested and errLeaseLost end a run's context; context.Cause tells them apart.
var errCancelRequested = errors.New("cancel requested")

// process runs one claimed job to its next resting state.
func (w *Worker) process(parent context.Context, item claimed) error {
	job, err := loadRun(parent, w.options.DB, item)
	if err != nil {
		return err
	}
	now := w.options.Now().UTC()
	if job.attemptsNoProgress >= maxCrashes {
		return w.end(parent, item, StateFailed, "", CodeNoProgress,
			fmt.Sprintf("The import stopped %d times without getting further; it was given up. Start it again, or report the problem.", job.attemptsNoProgress), nil, nil)
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	run := &jobRun{worker: w, item: item, job: job, cancel: cancel}
	stop := run.keepAlive(ctx)
	defer stop()
	if job.Kind == KindUndo {
		return run.undo(ctx)
	}
	if job.CancelRequested {
		// A stop whose end did not commit: it ends now, without asking Freshdesk again.
		return run.end(ctx, StateCancelled, "", "", "", nil, nil)
	}
	key, err := w.options.Keys.open(item.workspaceID, item.id, job.sealedKey, job.sealedKeyID)
	if err != nil {
		message := "The server cannot read the Freshdesk API key any more (it restarted, or its key ring changed). Enter the key again to go on."
		return run.update(ctx, `state='waiting_key', error_code=$4, error_message=$5, sealed_key=NULL, sealed_key_id=NULL, claim_token=NULL, lease_until=NULL, updated_at=$6,
			sync_error_code=CASE WHEN phase IN ('sync','switch') THEN $4 END, sync_error_message=CASE WHEN phase IN ('sync','switch') THEN $5 END,
			sync_error_at=CASE WHEN phase IN ('sync','switch') THEN $6::timestamptz END`,
			CodeKeyUnavailable, message, now)
	}
	options := w.importOptions(job, key, run.onProgress)
	switch job.Phase {
	case PhasePreview:
		return run.preview(ctx, options)
	case PhaseSync:
		return run.syncPass(ctx, options)
	case PhaseRecent:
		if err := run.recent(ctx, options); err != nil || run.ended || ctx.Err() != nil {
			return err
		}
		fallthrough
	default:
		return run.full(ctx, options)
	}
}

func (w *Worker) importOptions(job runRow, key string, onProgress func(freshdesk.ProgressEvent)) freshdesk.Options {
	options := freshdesk.Options{WorkspaceSlug: job.slug, BaseURL: w.options.BaseURL(job.Domain), APIKey: key, Storage: w.options.Storage,
		Cloud: w.options.Cloud, PlansOnSale: w.options.PlansOnSale, PaidStorageBytes: w.options.PaidStorageBytes, ReserveRateLimit: true,
		IncludePersonalCannedResponses: job.Options.IncludePersonalCannedResponses, OnProgress: onProgress,
		Origin: w.options.Origin, HelpCenterDomain: w.options.HelpCenterDomain, OldHelpCenterDomain: job.Options.OldHelpCenterDomain,
		MilestoneByCaller: true,
		// The request form needs the confirmation emails the platform address sends.
		SystemMail: w.options.Mailer != nil && w.options.MailFrom != ""}
	if w.options.Configure != nil {
		w.options.Configure(&options)
	}
	return options
}

// jobRun is one claimed job in flight.
type jobRun struct {
	worker *Worker
	item   claimed
	job    runRow
	cancel context.CancelCauseFunc
	// ended is set once the job reached a state of its own (it is no longer this run's to write).
	ended bool
	// flushing is held through a flush, so a flush at the end waits for one the flusher is writing.
	flushing sync.Mutex

	mu         sync.Mutex
	latest     *Progress
	dirty      bool
	progressed bool
	// advanced is set once this run got further; a retry then starts its window again.
	advanced bool
	samples  []sample
}

type sample struct {
	at   time.Time
	step string
	done int
}

func (r *jobRun) now() time.Time { return r.worker.options.Now().UTC() }

func (r *jobRun) update(ctx context.Context, sql string, args ...any) error {
	return r.updateAnd(ctx, nil, sql, args...)
}

// updateAnd writes the job and also in one transaction. It runs to the end when ctx is cancelled:
// what it writes belongs together.
func (r *jobRun) updateAnd(ctx context.Context, also func(context.Context, pgx.Tx) error, sql string, args ...any) error {
	err := updateAnd(context.WithoutCancel(ctx), r.worker.options.DB, r.item, also, sql, args...)
	if errors.Is(err, errLeaseLost) {
		r.cancel(errLeaseLost)
	}
	return err
}

// onProgress keeps the newest event; the flusher writes it. It runs on importer goroutines.
func (r *jobRun) onProgress(event freshdesk.ProgressEvent) {
	now := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.latest != nil && event.Phase == r.latest.Step && event.Done > r.latest.Done {
		r.progressed, r.advanced = true, true
	}
	progress := Progress{Step: event.Phase, Done: event.Done, Total: event.Total, APICalls: event.APICalls, UpdatedAt: now}
	if event.RateLimitUntil != nil {
		progress.RateLimitUntil = event.RateLimitUntil
		// A wait says nothing about the counts: the step keeps the ones it had.
		if r.latest != nil && r.latest.Step == event.Phase {
			progress.Done, progress.Total = r.latest.Done, r.latest.Total
		}
	} else if r.latest != nil && r.latest.RateLimitUntil != nil && r.latest.RateLimitUntil.After(now) && r.latest.Step == event.Phase {
		progress.RateLimitUntil = r.latest.RateLimitUntil
	}
	if event.RateLimitUntil == nil && event.Phase != "" {
		r.samples = append(r.samples, sample{at: now, step: event.Phase, done: event.Done})
		r.samples = trimSamples(r.samples, now, event.Phase)
		progress.ETASeconds = eta(r.samples, event.Done, event.Total)
	}
	r.latest, r.dirty = &progress, true
}

// trimSamples keeps the samples of step from the last etaWindow.
func trimSamples(samples []sample, now time.Time, step string) []sample {
	kept := samples[:0]
	for _, s := range samples {
		if s.step == step && now.Sub(s.at) <= etaWindow {
			kept = append(kept, s)
		}
	}
	return kept
}

// eta is the rest of a step at the pace of the samples; nil before a minute of samples or without a total.
func eta(samples []sample, done, total int) *int {
	if total <= 0 || len(samples) < 2 || done >= total {
		return nil
	}
	first, last := samples[0], samples[len(samples)-1]
	elapsed := last.at.Sub(first.at)
	if elapsed < time.Minute || last.done <= first.done {
		return nil
	}
	seconds := int(elapsed.Seconds() * float64(total-done) / float64(last.done-first.done))
	return &seconds
}

// keepAlive renews the lease and reads a cancel request every heartbeat, and writes progress every
// flush. A renewal that finds another claim stops the run.
func (r *jobRun) keepAlive(ctx context.Context) func() {
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		heartbeat := time.NewTicker(r.worker.options.Heartbeat)
		flush := time.NewTicker(r.worker.options.Flush)
		defer heartbeat.Stop()
		defer flush.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-flush.C:
				r.flush(ctx)
			case <-heartbeat.C:
				r.heartbeat(ctx)
			}
		}
	}()
	return func() { close(done); <-finished }
}

func (r *jobRun) heartbeat(ctx context.Context) {
	var cancelRequested bool
	err := r.worker.options.DB.InWorkspace(context.WithoutCancel(ctx), r.item.workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.WithoutCancel(ctx), `UPDATE import_jobs SET lease_until=$4 WHERE workspace_id=$1 AND id=$2 AND claim_token=$3 RETURNING cancel_requested_at IS NOT NULL`,
			r.item.workspaceID, r.item.id, r.item.token, r.now().Add(r.worker.options.Lease)).Scan(&cancelRequested)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		r.cancel(errLeaseLost)
	case err != nil:
		r.worker.options.Logger.Error("import job heartbeat", "job", r.item.id, "error", err)
	case cancelRequested:
		r.cancel(errCancelRequested)
	}
}

// flush writes the newest progress when it changed; progress clears the crash and retry counters.
func (r *jobRun) flush(ctx context.Context) {
	r.flushing.Lock()
	defer r.flushing.Unlock()
	r.mu.Lock()
	latest, dirty, progressed := r.latest, r.dirty, r.progressed
	r.dirty, r.progressed = false, false
	r.mu.Unlock()
	if !dirty {
		return
	}
	encoded, err := json.Marshal(latest)
	if err != nil {
		return
	}
	err = r.update(ctx, `progress=$4, updated_at=$5,
		attempts_without_progress=CASE WHEN $6 THEN 0 ELSE attempts_without_progress END,
		retrying_since=CASE WHEN $6 THEN NULL ELSE retrying_since END`, encoded, r.now(), progressed)
	if err != nil && !errors.Is(err, errLeaseLost) {
		r.worker.options.Logger.Error("import job progress", "job", r.item.id, "error", err)
	}
}

func (r *jobRun) preview(ctx context.Context, options freshdesk.Options) error {
	result, err := r.worker.preview(ctx, options)
	if errors.Is(err, freshdesk.ErrUnavailable) && ctx.Err() == nil {
		// A preview is not retried in the background: the person is waiting for it and can ask again.
		return r.end(ctx, StateFailed, "", CodeUnavailable, err.Error(), nil, nil)
	}
	if err != nil {
		return r.fail(ctx, err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	r.ended = true
	err = r.updateAnd(ctx, func(ctx context.Context, tx pgx.Tx) error { return savePeople(ctx, tx, r.item.workspaceID, result) },
		`state='previewed', account_source=$4, preview=$5, claim_token=NULL, lease_until=NULL, updated_at=$6`, result.Source, encoded, r.now())
	if err == nil || errors.Is(err, errLeaseLost) {
		return err
	}
	// The write that keeps what the preview read was refused. Left as it is, the job would keep its claim and
	// read Freshdesk again each lease, for ever; reading it again does not change the write. Like any preview
	// failure it ends now (the person is waiting and can ask again), with only the columns that end a job.
	err = fmt.Errorf("save the preview: %w", err)
	return errors.Join(err, r.settle(ctx, StateFailed, "", CodeEndFailed,
		fmt.Sprintf("The server could not record the end of the preview: %v", err), nil, nil, r.job.endFailures+1))
}

// recent runs the recent pass and saves the move to the full pass before the full pass starts.
func (r *jobRun) recent(ctx context.Context, options freshdesk.Options) error {
	since := r.job.StartedAt
	if since == nil {
		started := r.now()
		since = &started
	}
	from := since.AddDate(0, 0, -r.job.Options.recentDays()).UTC()
	options.Mode, options.Since = freshdesk.ModeRecent, &from
	report, err := r.worker.runImport(ctx, r.worker.options.Pool, options)
	if err != nil {
		return r.fail(ctx, err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return err
	}
	r.flush(ctx)
	r.job.HasInterimReport = true
	if err := r.update(ctx, `phase='full', interim_report=$4, end_failures=0, updated_at=$5`, encoded, r.now()); err != nil {
		return r.endFailed(ctx, err, "", nil, nil)
	}
	// Refused ends count in a row; this one was recorded, and the full pass that follows counts its own.
	r.job.endFailures = 0
	return nil
}

func (r *jobRun) full(ctx context.Context, options freshdesk.Options) error {
	report, err := r.worker.runImport(ctx, r.worker.options.Pool, options)
	if err != nil && r.job.Phase == PhaseSwitch {
		return r.syncFail(ctx, err)
	}
	if err != nil {
		var capErr *freshdesk.StorageCapError
		if errors.As(err, &capErr) && r.job.HasInterimReport {
			return r.end(ctx, StateFailed, "", CodeStorageCap, fmt.Sprintf(
				"The recent tickets were imported, but the rest of the Freshdesk account needs %s of attachments and %s is free under the %s cap of the %s plan, so it was not imported. Upgrade the plan (Billing > Manage billing) and start the import again, or undo it.",
				domain.FormatBytes(capErr.Needed), domain.FormatBytes(max(capErr.Limit-capErr.Used, 0)), domain.FormatBytes(capErr.Limit), domain.PlanName(capErr.Plan)), nil, nil)
		}
		return r.fail(ctx, err)
	}
	r.flush(ctx)
	encoded, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if report.Status == freshdesk.StatusFailed && r.job.fullRetries < maxFullRetries && fewerFailures(report, r.job.report) {
		r.ended = true
		if err := r.update(ctx, `state='retry_wait', report=$4, report_markdown=$5, error_code=$6, error_message=$7, next_run_at=$8, full_retries=full_retries+1, end_failures=0,
			claim_token=NULL, lease_until=NULL, updated_at=$9`, encoded, report.Markdown(), CodeRetryingFailures,
			fmt.Sprintf("%d item(s) failed; the import tries them again.", len(report.Failures)), r.now().Add(time.Minute), r.now()); err != nil {
			return r.endFailed(ctx, err, report.Status, encoded, ptr(report.Markdown()))
		}
		r.job.endFailures = 0
		return nil
	}
	if r.job.Phase == PhaseSwitch && report.Status != freshdesk.StatusOK {
		return r.switchIncomplete(ctx, report, encoded)
	}
	if r.job.Phase != PhaseSwitch && r.job.Options.KeepInSync {
		return r.startSync(ctx, report, encoded)
	}
	// Replies and tickets of people no agent matched while importing get their link, with the end, and an OK run
	// is the workspace's import_finished milestone in the same transaction: both commit with the end of the job
	// or neither does. A refused write rolls the end back, so the job is never failed by it, its report is not
	// discarded, and the next run ends it again (the ledger skips what is done; the trial extension and the
	// links are written by every run).
	if err := r.endAnd(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := relinkAll(ctx, tx, r.item.workspaceID, *r.job.AccountSource); err != nil {
			return err
		}
		if report.Status == freshdesk.StatusOK {
			return results.RecordImportFinished(ctx, tx, r.item.workspaceID, *r.job.AccountSource, r.now())
		}
		return nil
	},
		StateFinished, report.Status, "", "", encoded, ptr(report.Markdown())); err != nil {
		return err
	}
	// With the reconcile report ready and committed, the first AI backtest may start by itself
	// (AfterReport decides); a refusal there never fails the import.
	if after := r.worker.options.AfterReport; after != nil {
		agent := ""
		if r.job.CreatedBy != nil {
			agent = *r.job.CreatedBy
		}
		if err := after(context.WithoutCancel(ctx), r.item.workspaceID, agent); err != nil {
			r.worker.options.Logger.Error("start the AI backtest after an import", "workspace_id", r.item.workspaceID, "error", err)
		}
	}
	return nil
}

// fewerFailures reports whether a FAILED report is worth another run: the first one is, a later one
// when it failed less than the report before it.
func fewerFailures(report *freshdesk.Report, previous []byte) bool {
	if previous == nil {
		return true
	}
	var before freshdesk.Report
	if err := json.Unmarshal(previous, &before); err != nil {
		return false
	}
	return len(report.Failures) < len(before.Failures)
}

func (r *jobRun) undo(ctx context.Context) error {
	if r.job.AccountSource == nil {
		return r.end(ctx, StateFailed, "", CodeImportError, "The import to undo has no Freshdesk account.", nil, nil)
	}
	// The Freshdesk agents of an undone import go with it, in the transaction that ends it. So does its results
	// baseline: the importer's undo forgets it too, but not for an import that brought nothing in.
	forget := func(ctx context.Context, tx pgx.Tx) error {
		if err := results.MarkImportUndone(ctx, tx, r.item.workspaceID, *r.job.AccountSource); err != nil {
			return err
		}
		return forgetPeople(ctx, tx, r.item.workspaceID, *r.job.AccountSource)
	}
	if r.job.endFailures > 0 {
		// The undo committed what it removed, and its ledger with it, before its end was refused: running it
		// again would find no import. Only the end runs again, keeping the report endFailed saved.
		return r.endAnd(ctx, forget, StateFinished, "", "", "", nil, nil)
	}
	result, err := r.worker.undo(ctx, r.worker.options.Pool, r.worker.options.Storage, freshdesk.UndoOptions{WorkspaceSlug: r.job.slug, Source: *r.job.AccountSource})
	if errors.Is(err, freshdesk.ErrNoImport) {
		// Nothing of the import is left: an earlier run or undo removed it and could not record its end. That is
		// what this undo was asked for, so it ends, with the report of that undo when one was saved.
		report, markdown, err := r.earlierUndoReport(ctx)
		if err != nil {
			return err
		}
		return r.endAnd(ctx, forget, StateFinished, "", "", "", report, markdown)
	}
	if err != nil {
		return r.fail(ctx, err)
	}
	// The Markdown names every kept group; the JSON report, which the app shows, the first ones.
	markdown := result.Markdown()
	result.KeptGroupsTotal = len(result.KeptGroups)
	result.KeptGroups = result.KeptGroups[:min(len(result.KeptGroups), maxReportedKeptGroups)]
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return r.endAnd(ctx, forget, StateFinished, "", "", "", encoded, &markdown)
}

// earlierUndoReport is the newest report an earlier undo of the same import saved; nil when none did.
func (r *jobRun) earlierUndoReport(ctx context.Context) (report []byte, markdown *string, err error) {
	err = r.worker.options.DB.InWorkspace(ctx, r.item.workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT report, report_markdown FROM import_jobs
			WHERE workspace_id=$1 AND kind='undo' AND undo_of=$2 AND id<>$3 AND report IS NOT NULL
			ORDER BY created_at DESC LIMIT 1`, r.item.workspaceID, r.job.UndoOf, r.item.id).Scan(&report, &markdown)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	return report, markdown, err
}

// fail turns a run error into the job's next state: retry what may pass later, end the rest.
func (r *jobRun) fail(ctx context.Context, err error) error {
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errCancelRequested):
		return r.end(ctx, StateCancelled, "", "", "", nil, nil)
	case errors.Is(cause, errLeaseLost):
		return errLeaseLost
	case ctx.Err() != nil:
		// Shutdown: release the lease so a worker runs the job again soon; the state stays. The progress
		// since the last flush goes first, so it still clears the crash count.
		r.flush(ctx)
		return r.update(ctx, `claim_token=NULL, lease_until=NULL, attempts_without_progress=GREATEST(attempts_without_progress-1,0)`)
	}
	var capErr *freshdesk.StorageCapError
	var kbErr *freshdesk.KnowledgeBaseLimitError
	switch {
	case errors.Is(err, freshdesk.ErrKeyRejected):
		return r.end(ctx, StateFailed, "", CodeKeyRejected, "Freshdesk refused the API key (HTTP 401). Check it in Freshdesk (Profile settings > API key) and start a new import.", nil, nil)
	case errors.Is(err, freshdesk.ErrNeedsAdminKey):
		return r.end(ctx, StateFailed, "", CodeNeedsAdminKey, err.Error(), nil, nil)
	case errors.Is(err, freshdesk.ErrPlanNoAPI):
		return r.end(ctx, StateFailed, "", CodePlanNoAPI,
			"This Freshdesk account has no API calls: the Free plan has none, and a trial of a higher plan that ended falls back to it. Start a 14-day trial of a higher Freshdesk plan, then import again. What was imported stays.", nil, nil)
	case errors.As(err, &capErr):
		return r.end(ctx, StateFailed, "", CodeStorageCap, err.Error(), nil, nil)
	case errors.As(err, &kbErr):
		return r.end(ctx, StateFailed, "", CodeKnowledgeBase, err.Error(), nil, nil)
	case errors.Is(err, freshdesk.ErrUnavailable):
		return r.retry(ctx, CodeUnavailable, err)
	case errors.Is(err, freshdesk.ErrImportRunning):
		return r.retry(ctx, CodeRunningElsewhere, err)
	default:
		return r.end(ctx, StateFailed, "", CodeImportError, err.Error(), nil, nil)
	}
}

// retry waits and runs the job again, until it was unavailable for retryWindow without progress.
func (r *jobRun) retry(ctx context.Context, code string, cause error) error {
	r.flush(ctx)
	r.mu.Lock()
	advanced := r.advanced
	r.mu.Unlock()
	now := r.now()
	since := now
	if r.job.retryingSince != nil && !advanced {
		since = *r.job.retryingSince
	}
	if now.Sub(since) >= retryWindow {
		return r.end(ctx, StateFailed, "", code, fmt.Sprintf("Gave up after %s without progress: %v", retryWindow, cause), nil, nil)
	}
	delay := retryDelay(now.Sub(since))
	if code == CodeRunningElsewhere {
		delay = time.Minute
	}
	r.ended = true
	return r.update(ctx, `state='retry_wait', error_code=$4, error_message=$5, next_run_at=$6, retrying_since=$8,
		claim_token=NULL, lease_until=NULL, updated_at=$7`, code, cause.Error(), now.Add(delay), now, since)
}

// retryDelay backs off 1, 2, 5, 10, then 30 minutes over a streak of retries.
func retryDelay(streak time.Duration) time.Duration {
	switch {
	case streak < time.Minute:
		return time.Minute
	case streak < 3*time.Minute:
		return 2 * time.Minute
	case streak < 8*time.Minute:
		return 5 * time.Minute
	case streak < 18*time.Minute:
		return 10 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// end moves the job to a terminal state and erases its key in the same update.
func (r *jobRun) end(ctx context.Context, state, status, code, message string, report []byte, markdown *string) error {
	return r.endAnd(ctx, nil, state, status, code, message, report, markdown)
}

// endAnd is end with more writes in its transaction. The end releases the claim, so the run's context
// may be cancelled right after; nothing that belongs to the end is written after it. The key is erased
// only once the end commits: an end that rolled back has not ended the job.
func (r *jobRun) endAnd(ctx context.Context, also func(context.Context, pgx.Tx) error, state, status, code, message string, report []byte, markdown *string) error {
	r.ended = true
	r.flush(ctx)
	err := r.updateAnd(ctx, also, endSQL+`, report=COALESCE($9, report), report_markdown=COALESCE($10, report_markdown)`,
		state, nullable(status), nullable(code), nullable(message), r.now(), report, markdown)
	switch {
	case err == nil:
		r.ends(ctx, state, status, code, report)
		return nil
	case errors.Is(err, errLeaseLost):
		return err
	}
	err = fmt.Errorf("end import job: %w", err)
	if also == nil {
		// The end of a preview, a stop or a failure with its own code writes only the job: it keeps its state
		// and code, and never waits to retry (a preview would take the slot of the one active import).
		return errors.Join(err, r.settle(ctx, state, status, code, message, report, markdown, r.job.endFailures))
	}
	return r.endFailed(ctx, err, status, report, markdown)
}

// endFailed counts a refused write that closes a run over Freshdesk (the end of an import or an undo, the
// start of a sync, the check of a switch), apart from the crash count: a rerun walks the account again and
// its progress clears that one. The job waits and runs again (the ledger skips what is done) until the end
// failed maxEndFailures times in a row; then it stops without that write, keeping the run's report: a switch
// pauses with its key, so the team can switch again, and any other job fails. An undo keeps its report while
// it waits: its rerun only ends it. status is the report's, for the switch that pauses with it.
func (r *jobRun) endFailed(ctx context.Context, cause error, status string, report []byte, markdown *string) error {
	if errors.Is(cause, errLeaseLost) {
		return cause
	}
	r.ended = true
	failures := r.job.endFailures + 1
	now := r.now()
	if failures < maxEndFailures {
		kept, keptMarkdown := []byte(nil), (*string)(nil)
		if r.job.Kind == KindUndo {
			kept, keptMarkdown = report, markdown
		}
		message := fmt.Sprintf("The server could not record the end of the %s (%d of %d tries); it tries again: %v", r.job.Kind, failures, maxEndFailures, cause)
		return errors.Join(cause, withReport(kept, keptMarkdown, func(report []byte, markdown *string) error {
			return r.update(ctx, `state='retry_wait', end_failures=$4, error_code=$5, error_message=$6, next_run_at=$7,
				claim_token=NULL, lease_until=NULL, updated_at=$8, report=COALESCE($9, report), report_markdown=COALESCE($10, report_markdown)`,
				failures, CodeEndFailed, message, now.Add(time.Duration(failures)*time.Minute), now, report, markdown)
		}))
	}
	if r.job.Phase == PhaseSwitch {
		return errors.Join(cause, r.pauseSwitch(ctx, cause, status, report, markdown, failures))
	}
	message := fmt.Sprintf("The server could not record the end of the %s %d times, so it was given up: %v", r.job.Kind, failures, cause)
	err := r.updateAnd(ctx, nil, endSQL+`, report=COALESCE($9, report), report_markdown=COALESCE($10, report_markdown), end_failures=$11`,
		StateFailed, nil, CodeEndFailed, message, now, report, markdown, failures)
	switch {
	case err == nil:
		r.ends(ctx, StateFailed, "", CodeEndFailed, report)
	case !errors.Is(err, errLeaseLost):
		err = r.settle(ctx, StateFailed, "", CodeEndFailed, message, report, markdown, failures)
	}
	return errors.Join(cause, err)
}

// pauseSwitch stops a switch whose end keeps being refused as syncFail stops one its plan holds back
// (sync.state switch_paused): the key and the report stay, and only switching again goes on. The status is the
// report's: both are saved, or, when the report is refused, both stay as they were. The database's error is in
// the job's message, for the page's details; the mail leaves it out.
func (r *jobRun) pauseSwitch(ctx context.Context, cause error, status string, report []byte, markdown *string, failures int) error {
	what, next := fmt.Sprintf("The server could not record the end of the switch %d times", failures), ". Choose I have switched again, or report the problem."
	if err := withReport(report, markdown, func(report []byte, markdown *string) error {
		return r.update(ctx, `state='sync_paused', claim_token=NULL, lease_until=NULL, error_code=$4, error_message=$5, sync_error_code=$4, sync_error_message=$5,
			sync_error_at=$6, sync_error_since=COALESCE(sync_error_since,$6), updated_at=$6, end_failures=$7,
			status=CASE WHEN $8::jsonb IS NULL THEN status ELSE $10 END, report=COALESCE($8, report), report_markdown=COALESCE($9, report_markdown)`,
			CodeEndFailed, fmt.Sprintf("%s: %v%s", what, cause, next), r.now(), failures, report, markdown, status)
	}); err != nil {
		return err
	}
	r.notifySync(ctx, "Freshdesk switch needs a look", what+next)
	return nil
}

// settle writes a refused end again with only the columns that end a job (no imported-conversation count,
// no other write), so a fault in the rest cannot keep the job running.
func (r *jobRun) settle(ctx context.Context, state, status, code, message string, report []byte, markdown *string, failures int) error {
	err := withReport(report, markdown, func(report []byte, markdown *string) error {
		return r.update(ctx, endColumns+`, end_failures=$9, report=COALESCE($10, report), report_markdown=COALESCE($11, report_markdown)`,
			state, nullable(status), nullable(code), nullable(message), r.now(), failures, report, markdown)
	})
	if err == nil {
		r.ends(ctx, state, status, code, report)
	}
	return err
}

// withReport makes a write that saves a report, and makes it once more without the report when it is
// refused: a report the database cannot hold must not keep the job running.
func withReport(report []byte, markdown *string, write func([]byte, *string) error) error {
	err := write(report, markdown)
	if err == nil || report == nil || errors.Is(err, errLeaseLost) {
		return err
	}
	if again := write(nil, nil); again != nil {
		return errors.Join(err, again)
	}
	return nil
}

// ends follows an end that committed: the key is erased and the admins hear of it.
func (r *jobRun) ends(ctx context.Context, state, status, code string, report []byte) {
	r.worker.options.Keys.forget(r.item.id)
	r.notifyAdmins(ctx, state, status, code, report)
}

// end ends a job that never started running (the crash guard), outside a jobRun.
func (w *Worker) end(ctx context.Context, item claimed, state, status, code, message string, report []byte, markdown *string) error {
	err := update(ctx, w.options.DB, item, endSQL+`, report=COALESCE($9, report), report_markdown=COALESCE($10, report_markdown)`,
		state, nullable(status), nullable(code), nullable(message), w.options.Now().UTC(), report, markdown)
	w.options.Keys.forget(item.id)
	return err
}

func ptr[T any](value T) *T { return &value }
