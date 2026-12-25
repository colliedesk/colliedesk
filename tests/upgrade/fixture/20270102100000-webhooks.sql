-- acme's webhooks (issue #336): one that works, one that turned itself off after failing, and a
-- delivery of each kind of end in their logs.
INSERT INTO webhooks (id, workspace_id, name, url, events, include_message, enabled, off_reason,
    off_at, sealed_secret, sealed_key_id, last_success_at, failing_since, failed_attempts,
    created_by_agent_id, created_at, updated_at) VALUES
    (md5('wh-crm')::uuid, md5('ws-acme')::uuid, 'CRM', 'https://crm.example.com/hooks/colliedesk',
     '{conversation.created,conversation.status_changed}', false, true, NULL, NULL,
     '\x00010203'::bytea, 'fixture', '2027-01-02 09:00:00+00', NULL, 0,
     md5('agent-acme-admin')::uuid, '2027-01-02 08:00:00+00', '2027-01-02 08:00:00+00'),
    (md5('wh-zap')::uuid, md5('ws-acme')::uuid, 'Zapier', 'https://hooks.example.com/catch/1',
     '{conversation.customer_replied,conversation.assigned}', true, false, 'failing',
     '2027-01-02 10:00:00+00', '\x04050607'::bytea, 'fixture', NULL, '2026-12-28 10:00:00+00', 12,
     md5('agent-acme-admin')::uuid, '2027-01-02 08:00:00+00', '2027-01-02 10:00:00+00');
INSERT INTO webhook_deliveries (id, workspace_id, webhook_id, event_id, type, conversation_id,
    changes, occurred_at, body, status, reason, attempts, next_attempt_at, last_code, last_error,
    last_ms, last_attempt_at, log, created_at) VALUES
    (md5('whd-sent')::uuid, md5('ws-acme')::uuid, md5('wh-crm')::uuid, md5('whe-1')::uuid,
     'conversation.created', md5('conv-acme-1')::uuid, NULL, '2027-01-02 09:00:00+00',
     '{"id":"e1"}', 'sent', NULL, 1, '2027-01-02 09:00:00+00', 200, NULL, 40,
     '2027-01-02 09:00:00+00', '[{"at":"2027-01-02T09:00:00Z","code":200,"error":null,"ms":40}]',
     '2027-01-02 09:00:00+00'),
    (md5('whd-queued')::uuid, md5('ws-acme')::uuid, md5('wh-crm')::uuid, md5('whe-2')::uuid,
     'conversation.status_changed', md5('conv-acme-1')::uuid,
     '{"status":{"from":"open","to":"resolved","by":"agent"}}', '2027-01-02 09:05:00+00', NULL,
     'queued', NULL, 0, '2027-01-02 09:05:00+00', NULL, NULL, NULL, NULL, '[]',
     '2027-01-02 09:05:00+00'),
    (md5('whd-failed')::uuid, md5('ws-acme')::uuid, md5('wh-zap')::uuid, md5('whe-3')::uuid,
     'conversation.assigned', md5('conv-acme-2')::uuid,
     '{"assignee":{"from":null,"to":"00000000-0000-0000-0000-000000000001"}}',
     '2026-12-28 10:00:00+00', '{"id":"e3"}', 'failed', 'exhausted', 8,
     '2026-12-29 14:00:00+00', NULL, 'timeout', 10000, '2026-12-29 14:00:00+00',
     '[{"at":"2026-12-29T14:00:00Z","code":null,"error":"timeout","ms":10000}]',
     '2026-12-28 10:00:00+00');
-- A webhook whose secret was rotated yesterday and whose admins were told it failed, and a delivery
-- a worker holds, of a customer's reply.
UPDATE webhooks SET old_secrets = '[{"key_id":"fixture-old","sealed":"CAkKCw==",
    "until":"2027-01-03T10:00:00Z"}]', off_told_at = '2027-01-02 10:00:05+00',
    last_claimed_at = '2027-01-02 09:10:00+00', slow_at = '2026-12-29 14:00:00+00'
    WHERE id = md5('wh-zap')::uuid;
INSERT INTO webhook_deliveries (id, workspace_id, webhook_id, event_id, type, conversation_id,
    message_id, occurred_at, status, attempts, next_attempt_at, locked_until, claim_token,
    created_at) VALUES
    (md5('whd-held')::uuid, md5('ws-acme')::uuid, md5('wh-crm')::uuid, md5('whe-4')::uuid,
     'conversation.customer_replied', md5('conv-acme-1')::uuid, md5('msg-acme-1')::uuid,
     '2027-01-02 09:10:00+00', 'queued', 1, '2027-01-02 09:10:00+00', '2027-01-02 09:11:00+00',
     md5('claim-1')::uuid, '2027-01-02 09:10:00+00');
