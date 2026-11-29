-- beta asked to move its Help Scout data, cobalt its data from another help desk.
INSERT INTO workspace_migration_requests (id, workspace_id, requested_by, freshdesk_address, times,
    requested_at, tool, tool_name) VALUES
    (md5('migration-request-beta-1')::uuid, md5('ws-beta')::uuid, md5('agent-beta-admin')::uuid,
    NULL, 'Mornings UTC', '2026-11-30 12:00:00+00', 'helpscout', NULL),
    (md5('migration-request-cobalt-2')::uuid, md5('ws-cobalt')::uuid,
    md5('agent-cobalt-admin')::uuid, NULL, '', '2026-11-30 12:10:00+00', 'other', 'Kayako');
