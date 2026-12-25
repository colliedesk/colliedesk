-- acme set the tags step aside; beta the invite step, by someone since removed.
INSERT INTO workspace_setup_dismissals (workspace_id, step, dismissed_by, dismissed_at) VALUES
    (md5('ws-acme')::uuid, 'tags', md5('agent-acme-admin')::uuid, '2026-11-30 11:00:00+00'),
    (md5('ws-beta')::uuid, 'invite', md5('agent-beta-admin')::uuid, '2026-11-30 11:05:00+00');
