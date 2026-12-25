-- acme's suggestions from history (issue #825): a finished run that wrote one procedure from a past
-- conversation, not live yet, with a warning about an address it repeats.
INSERT INTO ai_procedure_runs (id, workspace_id, state, trigger, conversations, conversations_read, kinds, kinds_found,
    written, estimate_micro_usd, cost_micro_usd, requested_by_agent_id, created_at, finished_at) VALUES
    (md5('apr-acme')::uuid, md5('ws-acme')::uuid, 'finished', 'manual', 25, 25,
     jsonb_build_array(jsonb_build_object('name', 'Password reset', 'status', 'written', 'conversations',
     jsonb_build_array(md5('conv-acme-1')::uuid::text))), 1, 1, 120000, 90000, md5('agent-acme-admin')::uuid,
     '2026-12-25 08:00:00+00', '2026-12-25 08:01:00+00');
INSERT INTO ai_procedures (id, workspace_id, name, use_when, steps, hand_off_when, tools, version, origin, run_id, warnings,
    created_by_agent_id, created_at, updated_at) VALUES
    (md5('aip-acme-suggested')::uuid, md5('ws-acme')::uuid, 'Password reset', 'The customer cannot sign in.',
     'Send them to help@example.com.', '', '[]', 1, 'history', md5('apr-acme')::uuid,
     '[{"kind": "email", "value": "help@example.com"}]', md5('agent-acme-admin')::uuid, '2026-12-25 08:01:00+00',
     '2026-12-25 08:01:00+00');
INSERT INTO ai_procedure_versions (workspace_id, procedure_id, version, kind, name, use_when, steps, hand_off_when, tools,
    changed_by_agent_id, created_at) VALUES
    (md5('ws-acme')::uuid, md5('aip-acme-suggested')::uuid, 1, 'create', 'Password reset', 'The customer cannot sign in.',
     'Send them to help@example.com.', '', '[]', md5('agent-acme-admin')::uuid, '2026-12-25 08:01:00+00');
INSERT INTO ai_procedure_sources (workspace_id, procedure_id, conversation_id) VALUES
    (md5('ws-acme')::uuid, md5('aip-acme-suggested')::uuid, md5('conv-acme-1')::uuid);
INSERT INTO ai_tasks (id, workspace_id, kind, automatic, requested_by_agent_id, state, attempts, next_run_at, created_at,
    started_at, finished_at, procedure_run_id) VALUES
    (md5('ait-acme-procedure-write-1')::uuid, md5('ws-acme')::uuid, 'procedure_write', false, md5('agent-acme-admin')::uuid,
     'done', 1, '2026-12-25 08:00:20+00', '2026-12-25 08:00:20+00', '2026-12-25 08:00:21+00', '2026-12-25 08:01:00+00',
     md5('apr-acme')::uuid);
-- A later run an agent token started, which the provider did not answer.
INSERT INTO ai_procedure_runs (id, workspace_id, state, trigger, conversations, error_code, requested_by_token_id,
    created_at, finished_at) VALUES
    (md5('apr-acme-failed')::uuid, md5('ws-acme')::uuid, 'failed', 'manual', 25, 'ai_failed', md5('token-acme-role')::uuid,
     '2026-12-25 09:00:00+00', '2026-12-25 09:00:10+00');
-- The live procedure was turned on once.
UPDATE ai_procedures SET confirmed_at = '2026-12-24 08:30:00+00'
    WHERE workspace_id = md5('ws-acme')::uuid AND id = md5('aip-acme-refund')::uuid;
