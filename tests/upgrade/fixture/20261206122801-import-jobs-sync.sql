-- beta keeps its Freshdesk account in sync (#98): the full pass ended, a pass ran, the last one failed on
-- a Freshdesk outage, and the job waits for its next pass with its sealed key (fixture bytes). cobalt
-- switched: its last catch-up found something missing and the team ended it anyway, key erased.
INSERT INTO import_jobs (id, workspace_id, kind, source, domain, account_source, state, phase, options, report, status,
        sealed_key, sealed_key_id, next_run_at, created_at, started_at, updated_at,
        sync_watermark, last_synced_at, sync_changed, sync_behind, sync_error_code, sync_error_message, sync_error_at,
        sync_error_since, sync_error_notified_at, key_saved_at, full_pass_finished_at) VALUES
    (md5('ij-beta-1')::uuid, md5('ws-beta')::uuid, 'import', 'freshdesk', 'beta.freshdesk.com', 'freshdesk:account:888', 'syncing', 'sync',
     '{"keep_in_sync": true}', '{"status": "OK"}', 'OK', '\x0102030405'::bytea, 'k1', '2026-12-06 12:35:00+00',
     '2026-12-06 11:00:00+00', '2026-12-06 11:01:00+00', '2026-12-06 12:30:00+00',
     '2026-12-06 12:20:00+00', '2026-12-06 12:30:00+00', 3, 1, 'freshdesk_unavailable', 'GET https://beta.freshdesk.com/api/v2/tickets: HTTP 503',
     '2026-12-06 12:30:00+00', '2026-12-05 12:30:00+00', '2026-12-06 12:30:00+00', '2026-12-06 11:00:00+00', '2026-12-06 11:40:00+00');
INSERT INTO import_jobs (id, workspace_id, kind, source, domain, account_source, state, phase, options, report, status,
        created_at, started_at, finished_at, updated_at, sync_watermark, last_synced_at, sync_changed, sync_behind,
        key_saved_at, full_pass_finished_at, switched_at, sync_stopped_at, switch_accepted_incomplete) VALUES
    (md5('ij-cobalt-1')::uuid, md5('ws-cobalt')::uuid, 'import', 'freshdesk', 'cobalt.freshdesk.com', 'freshdesk:account:999', 'finished', 'switch',
     '{"keep_in_sync": true}', '{"status": "FAILED", "missing": ["ticket 42"]}', 'FAILED',
     '2026-12-01 09:00:00+00', '2026-12-01 09:01:00+00', '2026-12-06 10:00:00+00', '2026-12-06 10:00:00+00',
     '2026-12-06 09:00:00+00', '2026-12-06 09:05:00+00', 0, 1, '2026-12-01 09:00:00+00', '2026-12-01 10:00:00+00',
     '2026-12-06 09:30:00+00', '2026-12-06 10:00:00+00', true);
