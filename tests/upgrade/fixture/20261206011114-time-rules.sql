-- Rules after a wait: acme raises the priority of a conversation that waited on the team for 4
-- hours; it ran once on one conversation, for the wait that began when it opened. Beta has none.
INSERT INTO arrival_rules (workspace_id, id, name, enabled, position, match, conditions, priority,
        created_by_agent_id, created_at, updated_at, trigger, wait_state, wait_hours, active_since,
        due_scanned_until) VALUES
    (md5('ws-acme')::uuid, md5('rule-acme-late')::uuid, 'Late → High', true, 2, 'all',
     '[{"field": "waited", "value": "waiting_on_team:4"},'
     ' {"field": "subject", "value": "Invoice"}]',
     'high', md5('agent-acme-ben')::uuid, '2026-12-02 09:00:00+00', '2026-12-02 09:00:00+00',
     'time', 'waiting_on_team', 4, '2026-12-02 09:00:00+00', '2026-12-02 15:00:00+00');
INSERT INTO conversation_rule_runs (workspace_id, id, conversation_id, rule_id, rule_name, ran_at,
        outcome, applied, skipped, error, wait_state, wait_hours, wait_started_at) VALUES
    (md5('ws-acme')::uuid, md5('rule-run-acme-late')::uuid, md5('conv-acme-1')::uuid,
     md5('rule-acme-late')::uuid, 'Late → High', '2026-12-02 14:00:00+00', 'applied',
     '[{"action": "priority", "priority": "high"}]', '[]', NULL, 'waiting_on_team', 4,
     '2026-12-02 09:30:00+00');
-- A second acme conversation was due too, but its subject is not an invoice: a miss for that wait.
-- It was unassigned after it opened, so an open-and-unassigned wait counts from then.
UPDATE conversations SET unassigned_since = '2026-12-02 10:00:00+00'
    WHERE workspace_id = md5('ws-acme')::uuid AND id = md5('conv-acme-2')::uuid;
INSERT INTO time_rule_misses (workspace_id, rule_id, conversation_id, wait_started_at,
        rule_updated_at) VALUES
    (md5('ws-acme')::uuid, md5('rule-acme-late')::uuid, md5('conv-acme-2')::uuid,
     '2026-12-02 09:40:00+00', '2026-12-02 09:00:00+00');
