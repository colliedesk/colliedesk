-- Time logged and changed in Colliedesk (issue #119): acme has one entry Ben changed, one the
-- owner deleted and one an agent token logged for Ben.
UPDATE time_entries SET minutes = 45, updated_at = '2026-12-22 09:00:00+00', updated_by_agent_id = md5('agent-acme-ben')::uuid
    WHERE id = md5('time-acme-2')::uuid;
UPDATE time_entries SET deleted_at = '2026-12-22 10:00:00+00', deleted_by_agent_id = md5('agent-acme-admin')::uuid
    WHERE id = md5('time-acme-4')::uuid;
INSERT INTO time_entries (id, workspace_id, conversation_id, agent_id, agent_name, minutes, note, billable, executed_at, created_at, agent_token_id) VALUES
    (md5('time-acme-token')::uuid, md5('ws-acme')::uuid, md5('conv-acme-21')::uuid, md5('agent-acme-ben')::uuid, 'Ben Agent', 30,
     'Checked the billing settings', true, '2026-12-22 11:00:00+00', '2026-12-22 11:00:00+00', md5('token-acme-read')::uuid);
