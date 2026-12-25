-- Arrival rules: acme assigns billing mail to Ben with tags, priority and status; a second rule is
-- in the trash. It ran on one conversation, after a rule that failed. Beta has one rule, off.
INSERT INTO arrival_rules (workspace_id, id, name, enabled, position, match, conditions, assignee_id,
        priority, status, created_by_agent_id, created_at, updated_at, deleted_at,
        deleted_by_agent_id) VALUES
    (md5('ws-acme')::uuid, md5('rule-acme-billing')::uuid, 'Billing → Ben', true, 1, 'any',
     '[{"field": "from_domain", "value": "billing.example"},'
     ' {"field": "subject", "value": "Invoice"}]',
     md5('agent-acme-ben')::uuid, 'high', 'pending', md5('agent-acme-ben')::uuid,
     '2026-12-01 09:00:00+00', '2026-12-01 09:05:00+00', NULL, NULL),
    (md5('ws-acme')::uuid, md5('rule-acme-old')::uuid, 'Old rule', false, 2, 'all',
     '[{"field": "body", "value": "refund"}]', NULL, NULL, NULL, NULL,
     '2026-12-01 09:10:00+00', '2026-12-01 09:20:00+00', '2026-12-01 09:20:00+00',
     md5('agent-acme-ben')::uuid),
    (md5('ws-beta')::uuid, md5('rule-beta-1')::uuid, 'Questions', false, 1, 'all',
     '[{"field": "to", "value": "help@beta.example"}]', NULL, 'low', NULL,
     md5('agent-beta-admin')::uuid, '2026-12-01 10:00:00+00', '2026-12-01 10:00:00+00', NULL, NULL);
INSERT INTO arrival_rule_tags (workspace_id, rule_id, tag_id) VALUES
    (md5('ws-acme')::uuid, md5('rule-acme-billing')::uuid, md5('tag-acme-billing')::uuid),
    (md5('ws-acme')::uuid, md5('rule-acme-old')::uuid, md5('tag-acme-refund')::uuid),
    (md5('ws-beta')::uuid, md5('rule-beta-1')::uuid, md5('tag-beta-question')::uuid);
INSERT INTO conversation_rule_runs (workspace_id, id, conversation_id, rule_id, rule_name, ran_at,
        outcome, applied, skipped, error) VALUES
    (md5('ws-acme')::uuid, md5('rule-run-acme-1')::uuid, md5('conv-acme-1')::uuid,
     md5('rule-acme-old')::uuid, 'Old rule', '2026-12-01 09:15:00+00', 'failed', '[]', '[]',
     'could not run'),
    (md5('ws-acme')::uuid, md5('rule-run-acme-2')::uuid, md5('conv-acme-1')::uuid,
     md5('rule-acme-billing')::uuid, 'Billing → Ben', '2026-12-01 09:15:00+00', 'applied',
     '[{"action": "priority", "priority": "high"}]',
     '[{"action": "assign", "reason": "agent_inactive"}]', NULL);
