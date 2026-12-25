-- acme finished its email step; beta started its import.
INSERT INTO workspace_setup_steps (workspace_id, step, started_at, completed_at) VALUES
    (md5('ws-acme')::uuid, 'email', '2026-11-30 10:20:00+00', '2026-11-30 10:30:00+00'),
    (md5('ws-beta')::uuid, 'import', '2026-11-30 10:25:00+00', '2026-11-30 12:00:00+00');
