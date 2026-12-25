package importjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// jobColumns are what a Job shows; never the key or the reports.
const jobColumns = `id::text,kind,source,domain,account_source,undo_of::text,state,phase,options,preview,progress,status,error_code,error_message,
	imported_conversations,sealed_key IS NOT NULL,interim_report IS NOT NULL,report IS NOT NULL,cancel_requested_at IS NOT NULL,
	CASE WHEN state='retry_wait' THEN next_run_at END,created_by::text,created_at,started_at,finished_at,updated_at,
	last_synced_at,next_run_at,sync_changed,sync_behind,sync_error_code,sync_error_message,sync_error_at,key_saved_at,sync_stopped_at,switched_at,
	switch_accepted_incomplete`

func scanJob(row pgx.Row) (Job, error) {
	var job Job
	var options, preview, progress []byte
	err := row.Scan(&job.ID, &job.Kind, &job.Source, &job.Domain, &job.AccountSource, &job.UndoOf, &job.State, &job.Phase, &options, &preview, &progress,
		&job.Status, &job.ErrorCode, &job.ErrorMessage, &job.ImportedConversations, &job.HasKey, &job.HasInterimReport, &job.HasReport, &job.CancelRequested,
		&job.NextRunAt, &job.CreatedBy, &job.CreatedAt, &job.StartedAt, &job.FinishedAt, &job.UpdatedAt,
		&job.sync.lastSyncedAt, &job.sync.nextRunAt, &job.sync.changed, &job.sync.behind, &job.sync.errorCode, &job.sync.errorMessage, &job.sync.errorAt,
		&job.sync.keySavedAt, &job.sync.stoppedAt, &job.sync.switchedAt, &job.sync.acceptedIncomplete)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	// The API answers in UTC whatever the session time zone.
	job.CreatedAt, job.UpdatedAt = domain.UTC(job.CreatedAt), domain.UTC(job.UpdatedAt)
	job.NextRunAt, job.StartedAt, job.FinishedAt = domain.UTCOptional(job.NextRunAt), domain.UTCOptional(job.StartedAt), domain.UTCOptional(job.FinishedAt)
	for _, at := range []**time.Time{&job.sync.lastSyncedAt, &job.sync.nextRunAt, &job.sync.errorAt, &job.sync.keySavedAt, &job.sync.stoppedAt, &job.sync.switchedAt} {
		*at = domain.UTCOptional(*at)
	}
	if err := json.Unmarshal(options, &job.Options); err != nil {
		return Job{}, fmt.Errorf("decode import options: %w", err)
	}
	job.Preview = preview
	if progress != nil {
		job.Progress = &Progress{}
		if err := json.Unmarshal(progress, job.Progress); err != nil {
			return Job{}, fmt.Errorf("decode import progress: %w", err)
		}
	}
	return job, nil
}

func uniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// claimed is a job a worker leased: its id, workspace and token.
type claimed struct {
	id, workspaceID, token string
}

// claimDue leases up to limit due jobs. A sync pass comes after every job a person waits for (a preview, a
// start, an undo), so a busy worker never makes them wait behind the passes of other workspaces. It leases of every workspace that this process can open the key of: sealed
// with a key id of its ring, or held in its memory. A job no process can open (another server's memory,
// a key that left every ring) is taken once nobody leased or saved it for one lease, and then waits for
// its key; a retry counts from when it came due. Only a job found running counts toward the
// crash-loop guard.
//
// A new pass of a sync, or the last catch-up of a switch, starts with no progress: the counts of the pass
// before are not this one's (a pass resumed after a crash keeps them).
func claimDue(ctx context.Context, db *database.DB, instance string, keyIDs []string, now time.Time, limit int, lease time.Duration) ([]claimed, error) {
	var out []claimed
	err := db.Privileged(ctx, database.PrivilegeImportJobClaim, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (
				SELECT id FROM import_jobs
				WHERE state IN ('previewing','queued','running','retry_wait','syncing') AND next_run_at<=$1 AND (lease_until IS NULL OR lease_until<=$1)
					AND (kind='undo' OR sealed_key_id=ANY($5) OR (sealed_key IS NULL AND owner_instance=$2) OR COALESCE(lease_until, GREATEST(updated_at, next_run_at)+$4::interval)<=$1)
				ORDER BY state='syncing', next_run_at LIMIT $3 FOR UPDATE SKIP LOCKED)
			UPDATE import_jobs j SET claim_token=gen_random_uuid(), lease_until=$1+$4::interval, attempts=j.attempts+1,
				attempts_without_progress=j.attempts_without_progress+CASE WHEN j.state='running' THEN 1 ELSE 0 END,
				state=CASE WHEN j.state='previewing' THEN 'previewing' ELSE 'running' END,
				progress=CASE WHEN j.state='syncing' OR (j.phase='switch' AND j.state='queued') THEN NULL ELSE j.progress END, updated_at=$1
			FROM due WHERE j.id=due.id
			RETURNING j.id::text, j.workspace_id::text, j.claim_token::text`, now, instance, limit, lease.String(), keyIDs)
		if err != nil {
			return fmt.Errorf("claim import jobs: %w", err)
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (claimed, error) {
			var item claimed
			return item, row.Scan(&item.id, &item.workspaceID, &item.token)
		})
		return err
	})
	return out, err
}

// expirePreviews discards previews nobody started within PreviewTTL and returns their ids.
func expirePreviews(ctx context.Context, db *database.DB, now time.Time) ([]string, error) {
	var ids []string
	err := db.Privileged(ctx, database.PrivilegeImportJobClaim, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE import_jobs SET state='discarded', sealed_key=NULL, sealed_key_id=NULL, finished_at=$1, updated_at=$1
			WHERE state='previewed' AND updated_at<=$2 RETURNING id::text`, now, now.Add(-PreviewTTL))
		if err != nil {
			return fmt.Errorf("expire import previews: %w", err)
		}
		if ids, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(ids) == 0 {
			return err
		}
		// The Freshdesk agents those previews read go with them, unless an import of the account keeps them.
		_, err = tx.Exec(ctx, `DELETE FROM import_people p USING import_jobs e
			WHERE e.id=ANY($1::uuid[]) AND p.workspace_id=e.workspace_id AND p.source=e.account_source AND NOT EXISTS (
				SELECT 1 FROM import_jobs j WHERE j.workspace_id=p.workspace_id AND j.account_source=p.source AND j.kind='import'
				AND (j.state IN ('previewing','previewed') OR (j.started_at IS NOT NULL AND NOT EXISTS (
					SELECT 1 FROM import_jobs u WHERE u.workspace_id=j.workspace_id AND u.kind='undo' AND u.account_source=j.account_source AND u.state='finished' AND u.finished_at>=j.started_at))))`, ids)
		return err
	})
	return ids, err
}

// runRow is everything a worker needs to run a claimed job.
type runRow struct {
	Job
	workspaceID, slug               string
	sealedKey                       []byte
	sealedKeyID                     *string
	ownerInstance                   *string
	report                          []byte
	attemptsNoProgress, fullRetries int
	endFailures                     int
	retryingSince                   *time.Time
}

func loadRun(ctx context.Context, db *database.DB, item claimed) (runRow, error) {
	var row runRow
	err := db.InWorkspace(ctx, item.workspaceID, func(tx pgx.Tx) error {
		job, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM import_jobs WHERE workspace_id=$1 AND id=$2 AND claim_token=$3`,
			item.workspaceID, item.id, item.token))
		if err != nil {
			return err
		}
		row.Job = job
		return tx.QueryRow(ctx, `SELECT w.slug, j.sealed_key, j.sealed_key_id, j.owner_instance, j.report, j.attempts_without_progress, j.full_retries, j.end_failures, j.retrying_since
			FROM import_jobs j JOIN workspaces w ON w.id=j.workspace_id WHERE j.workspace_id=$1 AND j.id=$2`, item.workspaceID, item.id).
			Scan(&row.slug, &row.sealedKey, &row.sealedKeyID, &row.ownerInstance, &row.report, &row.attemptsNoProgress, &row.fullRetries, &row.endFailures, &row.retryingSince)
	})
	row.workspaceID = item.workspaceID
	return row, err
}

// errLeaseLost means the job's claim token changed: another worker holds it now.
var errLeaseLost = errors.New("import job lease was lost")

// update runs one write of a claimed job; it fails with errLeaseLost when the claim is gone.
func update(ctx context.Context, db *database.DB, item claimed, sql string, args ...any) error {
	return updateAnd(ctx, db, item, nil, sql, args...)
}

// updateAnd is update with more writes in the same transaction, made only while the claim holds. also
// gets the context the transaction runs under.
func updateAnd(ctx context.Context, db *database.DB, item claimed, also func(context.Context, pgx.Tx) error, sql string, args ...any) error {
	return db.InWorkspace(ctx, item.workspaceID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE import_jobs SET `+sql+` WHERE workspace_id=$1 AND id=$2 AND claim_token=$3`,
			append([]any{item.workspaceID, item.id, item.token}, args...)...)
		if err != nil {
			return fmt.Errorf("update import job: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errLeaseLost
		}
		if also != nil {
			return also(ctx, tx)
		}
		return nil
	})
}

// endColumns ends a claimed job: terminal state, key erased, lease released. Arguments from $4: state,
// status, error code, error message, now.
const endColumns = `state=$4, status=$5, error_code=$6, error_message=$7, sealed_key=NULL, sealed_key_id=NULL,
	claim_token=NULL, lease_until=NULL, cancel_requested_at=NULL, finished_at=$8, updated_at=$8`

// endSQL is endColumns with the count of the conversations an import brought in.
const endSQL = endColumns + `, imported_conversations=` + importedConversationsSQL

// importedConversationsSQL counts the account's tickets in the workspace, as a job ends.
const importedConversationsSQL = `CASE WHEN kind='import' AND account_source IS NOT NULL THEN (SELECT count(*) FROM import_items i
		WHERE i.workspace_id=import_jobs.workspace_id AND i.source=import_jobs.account_source AND i.entity='ticket' AND i.status='done') END`

// syncActiveStates are the states of an import kept in sync that a stop, an undo or a switch acts on.
const syncActiveStates = `('queued','running','retry_wait','waiting_key','syncing','sync_paused')`

// stopSyncSQL stops the sync of an import (phase sync or switch) at once: finished, key erased, its
// claim taken back so a pass running now loses its lease at its next heartbeat. Arguments: $1 workspace,
// $2 job, $3 now.
const stopSyncSQL = `UPDATE import_jobs SET state='finished', sealed_key=NULL, sealed_key_id=NULL, claim_token=NULL, lease_until=NULL,
	cancel_requested_at=NULL, finished_at=$3, updated_at=$3, sync_stopped_at=$3, imported_conversations=` + importedConversationsSQL + `
	WHERE workspace_id=$1 AND id=$2 AND kind='import' AND phase IN ('sync','switch') AND state IN ` + syncActiveStates

func nullable(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
