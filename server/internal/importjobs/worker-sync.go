package importjobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/jackc/pgx/v5"
)

// syncErrorWindow is how long passes may fail before the admins are told, once.
const syncErrorWindow = 24 * time.Hour

// errPassEnd is a sync pass that ran, whose end the database refused.
var errPassEnd = errors.New("the server could not record the end of the sync pass")

// failedTicketsSQL counts the account's tickets whose import failed: the sync tries them on every pass.
const failedTicketsSQL = `(SELECT count(*) FROM import_items i WHERE i.workspace_id=import_jobs.workspace_id AND i.source=import_jobs.account_source
	AND i.entity='ticket' AND i.status='failed')`

// startSync ends the full pass of an import kept in sync: its report, links and milestone as an end
// would write them, but the job goes on in state syncing with its key, and the next pass lists from
// where the full pass listed up to.
func (r *jobRun) startSync(ctx context.Context, report *freshdesk.Report, encoded []byte) error {
	r.ended = true
	now := r.now()
	err := r.updateAnd(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := relinkAll(ctx, tx, r.item.workspaceID, *r.job.AccountSource); err != nil {
			return err
		}
		if report.Status == freshdesk.StatusOK {
			return results.RecordImportFinished(ctx, tx, r.item.workspaceID, *r.job.AccountSource, now)
		}
		return nil
	}, `state='syncing', phase='sync', full_pass_finished_at=$8, status=$4, report=$5, report_markdown=$6, sync_watermark=$7, last_synced_at=$8, sync_changed=0,
		sync_behind=`+failedTicketsSQL+`, next_run_at=$9, error_code=NULL, error_message=NULL, claim_token=NULL, lease_until=NULL,
		attempts_without_progress=0, end_failures=0, retrying_since=NULL, updated_at=$8`,
		report.Status, encoded, report.Markdown(), report.ListedUpTo, now, now.Add(r.worker.options.SyncInterval))
	if err != nil {
		return r.endFailed(ctx, err, report.Status, encoded, ptr(report.Markdown()))
	}
	r.notifyAdmins(ctx, StateFinished, report.Status, "", encoded)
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

// switchIncomplete keeps a switch whose reconcile found something missing: the key stays, no pass runs,
// replies stay allowed, and the report says what is missing. The team switches again or accepts it.
func (r *jobRun) switchIncomplete(ctx context.Context, report *freshdesk.Report, encoded []byte) error {
	r.ended = true
	message := fmt.Sprintf("The last check of I have switched found %d missing and %d failed item(s); the report lists them. Switch again to try them, or switch anyway.",
		len(report.Missing), len(report.Failures))
	if report.UnverifiedCause() == freshdesk.CauseArchiveRefused {
		message = "Freshdesk does not let this plan read archived tickets, so the last check could not confirm them; check the ticket numbers the report lists in Freshdesk, then switch anyway."
	}
	if err := r.update(ctx, `state='sync_paused', status=$4, report=$5, report_markdown=$6, error_code=$7, error_message=$8, claim_token=NULL, lease_until=NULL,
		attempts_without_progress=0, updated_at=$9`, report.Status, encoded, report.Markdown(), CodeSwitchIncomplete, message, r.now()); err != nil {
		return r.endFailed(ctx, err, report.Status, encoded, ptr(report.Markdown()))
	}
	r.notifySync(ctx, "Freshdesk switch needs a look", message)
	return nil
}

// syncPass runs one pass of the sync: the tickets Freshdesk changed since the watermark (less an
// overlap), then the ones that failed before. It never ends the job: an error waits, pauses or asks
// for the key (syncFail).
func (r *jobRun) syncPass(ctx context.Context, options freshdesk.Options) error {
	since, err := r.watermark(ctx)
	if err != nil {
		return err
	}
	from := since.Add(-syncOverlap)
	options.Mode, options.Since, options.SyncMaxTickets = freshdesk.ModeSync, &from, r.worker.options.SyncMaxTickets
	report, err := r.worker.runImport(ctx, r.worker.options.Pool, options)
	if err != nil {
		return r.syncFail(ctx, err)
	}
	r.flush(ctx)
	now := r.now()
	next := now.Add(r.worker.options.SyncInterval)
	if report.More {
		next = now
	}
	r.ended = true
	err = r.updateAnd(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if report.Changed == 0 {
			return nil
		}
		// New tickets of a Freshdesk agent linked by a person get that link.
		return relinkAll(ctx, tx, r.item.workspaceID, *r.job.AccountSource)
	}, `state='syncing', sync_watermark=GREATEST(sync_watermark, $4), last_synced_at=$5, sync_changed=$6, sync_behind=`+failedTicketsSQL+`,
		sync_error_code=NULL, sync_error_message=NULL, sync_error_at=NULL, sync_error_since=NULL, sync_error_notified_at=NULL,
		next_run_at=$7, claim_token=NULL, lease_until=NULL, attempts_without_progress=0, updated_at=$5`,
		report.ListedUpTo, now, report.Changed, next)
	if err == nil || errors.Is(err, errLeaseLost) {
		return err
	}
	// The watermark did not move: the next pass lists the same tickets, and the ledger skips what is done.
	err = fmt.Errorf("%w: %w", errPassEnd, err)
	return errors.Join(err, r.syncFail(ctx, err))
}

// watermark is where the pass lists from: the job's, or when it has none (a sync from before it was
// kept) the start of the import.
func (r *jobRun) watermark(ctx context.Context) (time.Time, error) {
	var at *time.Time
	err := r.worker.options.DB.InWorkspace(ctx, r.item.workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT sync_watermark FROM import_jobs WHERE workspace_id=$1 AND id=$2`, r.item.workspaceID, r.item.id).Scan(&at)
	})
	switch {
	case err != nil:
		return time.Time{}, err
	case at != nil:
		return at.UTC(), nil
	case r.job.StartedAt != nil:
		return r.job.StartedAt.UTC(), nil
	}
	return r.now(), nil
}

// syncFail turns the error of a sync pass or of a switch into the job's next state; the job never fails
// on it. A refused key waits for a new one, a plan without API calls or a full attachment storage pauses,
// and anything else is tried again later, with the admins told once a day of it went by.
func (r *jobRun) syncFail(ctx context.Context, err error) error {
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errLeaseLost):
		return errLeaseLost
	case errors.Is(cause, errCancelRequested):
		return r.end(ctx, StateCancelled, "", "", "", nil, nil)
	case ctx.Err() != nil:
		r.flush(ctx)
		return r.update(ctx, `claim_token=NULL, lease_until=NULL, attempts_without_progress=GREATEST(attempts_without_progress-1,0)`)
	}
	now := r.now()
	var capErr *freshdesk.StorageCapError
	var kbErr *freshdesk.KnowledgeBaseLimitError
	switch {
	case errors.Is(err, freshdesk.ErrKeyRejected), errors.Is(err, freshdesk.ErrNeedsAdminKey):
		code, message := CodeKeyRejected, "Freshdesk refused the API key (HTTP 401): it was changed or revoked. Enter a Freshdesk admin's key again to go on syncing."
		if errors.Is(err, freshdesk.ErrNeedsAdminKey) {
			code, message = CodeNeedsAdminKey, err.Error()
		}
		r.ended = true
		r.worker.options.Keys.forget(r.item.id)
		if err := r.update(ctx, `state='waiting_key', sealed_key=NULL, sealed_key_id=NULL, claim_token=NULL, lease_until=NULL,
			sync_error_code=$4, sync_error_message=$5, sync_error_at=$6, sync_error_since=COALESCE(sync_error_since,$6), updated_at=$6`, code, message, now); err != nil {
			return err
		}
		r.notifySync(ctx, "Freshdesk sync needs the API key again", message)
		return nil
	case errors.Is(err, freshdesk.ErrPlanNoAPI), errors.As(err, &capErr), errors.As(err, &kbErr):
		code, message := CodePlanNoAPI, "This Freshdesk account has no API calls any more (the Free plan has none, and a trial of a higher plan that ended falls back to it). Move to a plan with API calls, then resume the sync."
		switch {
		case capErr != nil:
			code, message = CodeStorageCap, err.Error()+" Upgrade the plan (Billing > Manage billing), then resume the sync."
		case kbErr != nil:
			code, message = CodeKnowledgeBase, err.Error()
		}
		// A switch stopped here before its reconcile (sync.state switch_paused): error_code says why, so it
		// never reads as a switch that checked and found something missing, and it cannot be accepted.
		if r.job.Phase == PhaseSwitch {
			message = strings.Replace(message, "resume the sync", "choose I have switched again", 1)
		}
		r.ended = true
		if err := r.update(ctx, `state='sync_paused', claim_token=NULL, lease_until=NULL, sync_error_code=$4, sync_error_message=$5, sync_error_at=$6,
			sync_error_since=COALESCE(sync_error_since,$6), error_code=CASE WHEN phase='switch' THEN $4 ELSE error_code END,
			error_message=CASE WHEN phase='switch' THEN $5 ELSE error_message END, updated_at=$6`, code, message, now); err != nil {
			return err
		}
		r.notifySync(ctx, "Freshdesk sync paused", message)
		return nil
	}
	code := CodeImportError
	switch {
	case errors.Is(err, freshdesk.ErrUnavailable):
		code = CodeUnavailable
	case errors.Is(err, freshdesk.ErrImportRunning):
		code = CodeRunningElsewhere
	case errors.Is(err, errPassEnd):
		code = CodeEndFailed
	}
	r.flush(ctx)
	var since, notified *time.Time
	if err := r.worker.options.DB.InWorkspace(context.WithoutCancel(ctx), r.item.workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT sync_error_since, sync_error_notified_at FROM import_jobs WHERE workspace_id=$1 AND id=$2`,
			r.item.workspaceID, r.item.id).Scan(&since, &notified)
	}); err != nil {
		return err
	}
	streak := time.Duration(0)
	if since != nil {
		streak = now.Sub(*since)
	}
	delay := retryDelay(streak)
	if code == CodeRunningElsewhere {
		delay = time.Minute
	}
	tell := streak >= syncErrorWindow && notified == nil
	r.ended = true
	if err := r.update(ctx, `state=CASE WHEN phase='sync' THEN 'syncing' ELSE 'retry_wait' END, next_run_at=$7, claim_token=NULL, lease_until=NULL,
		sync_error_code=$4, sync_error_message=$5, sync_error_at=$6, sync_error_since=COALESCE(sync_error_since,$6),
		sync_error_notified_at=CASE WHEN $8 THEN $6::timestamptz ELSE sync_error_notified_at END, updated_at=$6`,
		code, err.Error(), now, now.Add(delay), tell); err != nil {
		return err
	}
	if tell {
		reason := err
		if code == CodeEndFailed {
			reason = errPassEnd // The page has the database's own error; the mail does not repeat it.
		}
		r.notifySync(ctx, "Freshdesk sync has not worked for a day",
			"The sync with Freshdesk has failed for a day and keeps trying: "+reason.Error()+". The import page shows the last error.")
	}
	return nil
}
