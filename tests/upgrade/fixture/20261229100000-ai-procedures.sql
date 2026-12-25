-- acme's procedures (issue #825): one live at its first version with a newer edit not made live yet,
-- and one in the trash, with their history; a draft written under the live one that hands the
-- conversation to a person, and a trial of it on past conversations.
INSERT INTO ai_procedures (id, workspace_id, name, use_when, steps, hand_off_when, tools, version, live_version,
    created_by_agent_id, created_at, updated_at, deleted_at, deleted_by_agent_id) VALUES
    (md5('aip-acme-refund')::uuid, md5('ws-acme')::uuid, 'Refund request', 'The customer asks for money back.',
     'Check the order date. Refunds are given for 30 days.', 'The order is older than 30 days.',
     jsonb_build_array(jsonb_build_object('server_id', md5('lks-acme')::uuid::text, 'tool', 'get_subscription')), 2, 1,
     md5('agent-acme-admin')::uuid, '2026-12-24 08:00:00+00', '2026-12-24 09:00:00+00', NULL, NULL),
    (md5('aip-acme-old')::uuid, md5('ws-acme')::uuid, 'Old shipping steps', 'Where is my parcel.', 'Read the tracking number.',
     '', '[]', 2, NULL, NULL, '2026-12-24 08:00:00+00', '2026-12-24 10:00:00+00', '2026-12-24 10:00:00+00',
     md5('agent-acme-admin')::uuid);
INSERT INTO ai_procedure_versions (workspace_id, procedure_id, version, kind, restored_from_version, name, use_when, steps,
    hand_off_when, tools, changed_by_agent_id, token_id, token_label, created_at) VALUES
    (md5('ws-acme')::uuid, md5('aip-acme-refund')::uuid, 1, 'create', NULL, 'Refund request', 'The customer asks for money back.',
     'Check the order date. Refunds are given for 14 days.', '', '[]', md5('agent-acme-admin')::uuid, NULL, NULL,
     '2026-12-24 08:00:00+00'),
    (md5('ws-acme')::uuid, md5('aip-acme-refund')::uuid, 2, 'restore', 1, 'Refund request', 'The customer asks for money back.',
     'Check the order date. Refunds are given for 30 days.', 'The order is older than 30 days.', '[]',
     md5('agent-acme-ben')::uuid, md5('token-acme-role')::uuid, 'KB agent (role)', '2026-12-24 09:00:00+00');
UPDATE ai_drafts SET procedure_asked = 'auto', procedure_pick = 'picked', procedure_id = md5('aip-acme-refund')::uuid,
    procedure_version = 1, procedure_name = 'Refund request', handed_off = true,
    handoff_reason = 'The order is older than 30 days.'
    WHERE workspace_id = md5('ws-acme')::uuid AND id = md5('aid-acme-1')::uuid;
UPDATE ai_backtest_runs SET purpose = 'procedures', procedures = jsonb_build_array(jsonb_build_object('id',
    md5('aip-acme-refund')::uuid::text, 'version', 1, 'name', 'Refund request'))
    WHERE workspace_id = md5('ws-acme')::uuid AND id = md5('abr-acme-1')::uuid;
UPDATE ai_backtest_rows SET procedure_id = md5('aip-acme-refund')::uuid, procedure_version = 1, handed_off = true
    WHERE workspace_id = md5('ws-acme')::uuid AND run_id = md5('abr-acme-1')::uuid AND conversation_id = md5('conv-acme-1')::uuid;
