-- A sync the older schema cannot hold ends, with its key erased; what it imported stays.
UPDATE import_jobs
SET state = 'finished', sealed_key = NULL, sealed_key_id = NULL, claim_token = NULL,
    lease_until = NULL, finished_at = COALESCE(finished_at, now()), updated_at = now()
WHERE state IN ('syncing', 'sync_paused')
    OR (phase IN ('sync', 'switch')
        AND state IN ('queued', 'running', 'retry_wait', 'waiting_key'));
UPDATE import_jobs SET phase = 'full' WHERE phase IN ('sync', 'switch');

DROP INDEX import_jobs_due;
CREATE INDEX import_jobs_due ON import_jobs(next_run_at)
    WHERE state IN ('previewing', 'queued', 'running', 'retry_wait');
DROP INDEX import_jobs_one_active;
CREATE UNIQUE INDEX import_jobs_one_active ON import_jobs(workspace_id)
    WHERE state IN ('queued', 'running', 'retry_wait', 'waiting_key');

ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_check3;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_check3
    CHECK (sealed_key IS NULL
        OR state IN ('previewing', 'previewed', 'queued', 'running', 'retry_wait'));
ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_phase_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_phase_check
    CHECK (phase IN ('preview', 'recent', 'full', 'undo'));
ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_state_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_state_check
    CHECK (state IN ('previewing', 'previewed', 'queued', 'running', 'retry_wait',
        'waiting_key',
        'finished', 'failed', 'cancelled', 'discarded'));

ALTER TABLE import_jobs
    DROP COLUMN sync_watermark,
    DROP COLUMN last_synced_at,
    DROP COLUMN sync_changed,
    DROP COLUMN sync_behind,
    DROP COLUMN sync_error_code,
    DROP COLUMN sync_error_message,
    DROP COLUMN sync_error_at,
    DROP COLUMN sync_error_since,
    DROP COLUMN sync_error_notified_at,
    DROP COLUMN key_saved_at,
    DROP COLUMN sync_stopped_at,
    DROP COLUMN switched_at,
    DROP COLUMN switch_accepted_incomplete,
    DROP COLUMN full_pass_finished_at;
