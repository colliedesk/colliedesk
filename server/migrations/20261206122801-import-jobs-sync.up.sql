-- Keep a workspace in sync with Freshdesk after an in-app import, until the team switches (#98).
-- The sync is the same import job going on: state syncing waits for its next pass and keeps the
-- sealed key, sync_paused keeps the key and runs nothing, phase sync is a pass and phase switch is
-- the last catch-up and reconcile of "I have switched". The columns say where the sync stands, so
-- reading a job never reads its report or the ledger. An older image does not claim syncing jobs
-- and leaves them as they are; the down migration ends them and erases their key.
ALTER TABLE import_jobs
    -- The Freshdesk updated_at the next pass lists from (less an overlap): Freshdesk's clock,
    -- never the server's.
    ADD COLUMN sync_watermark timestamptz,
    ADD COLUMN last_synced_at timestamptz,
    -- Tickets the last pass brought over, and tickets still to do or failed after it.
    ADD COLUMN sync_changed integer,
    ADD COLUMN sync_behind integer,
    ADD COLUMN sync_error_code text,
    ADD COLUMN sync_error_message text,
    ADD COLUMN sync_error_at timestamptz,
    -- Start of the current streak of failed passes; the admins are told once it lasts a day.
    ADD COLUMN sync_error_since timestamptz,
    ADD COLUMN sync_error_notified_at timestamptz,
    -- When the server got the key it keeps (preview or a key given again).
    ADD COLUMN key_saved_at timestamptz,
    ADD COLUMN sync_stopped_at timestamptz,
    ADD COLUMN switched_at timestamptz,
    ADD COLUMN switch_accepted_incomplete boolean NOT NULL DEFAULT false,
    -- When the full pass of an import kept in sync ended: the import is done from then on (setup
    -- plan, trial, Results), though the job goes on syncing. finished_at stays the end of the job.
    ADD COLUMN full_pass_finished_at timestamptz;

ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_state_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_state_check
    CHECK (state IN ('previewing', 'previewed', 'queued', 'running', 'retry_wait',
        'waiting_key', 'syncing', 'sync_paused',
        'finished', 'failed', 'cancelled', 'discarded'));
ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_phase_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_phase_check
    CHECK (phase IN ('preview', 'recent', 'full', 'sync', 'switch', 'undo'));
-- A job that has ended holds no key; a sync keeps it between passes.
ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_check3;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_check3
    CHECK (sealed_key IS NULL
        OR state IN ('previewing', 'previewed', 'queued', 'running', 'retry_wait',
            'syncing', 'sync_paused'));

-- One import or undo at a time per workspace; a sync counts until it ends.
DROP INDEX import_jobs_one_active;
CREATE UNIQUE INDEX import_jobs_one_active ON import_jobs(workspace_id)
    WHERE state IN ('queued', 'running', 'retry_wait', 'waiting_key', 'syncing',
        'sync_paused');
DROP INDEX import_jobs_due;
CREATE INDEX import_jobs_due ON import_jobs(next_run_at)
    WHERE state IN ('previewing', 'queued', 'running', 'retry_wait', 'syncing');
