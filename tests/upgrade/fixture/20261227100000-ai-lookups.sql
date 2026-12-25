-- acme's lookup server (issue #104): a billing MCP server with one allowed tool bound to the
-- customer's email and one that changed, and the call one of its drafts made. The credential is
-- made-up bytes, never a real key.
INSERT INTO ai_lookup_servers (id, workspace_id, label, url, auth_kind, header_name, sealed_credential, sealed_key_id,
    credential_hint, enabled, check_status, check_error_code, checked_at, created_by, created_at, updated_at) VALUES
    (md5('lks-acme')::uuid, md5('ws-acme')::uuid, 'Billing', 'https://billing.example.com/mcp', 'header', 'X-Api-Key',
     '\x666978747572652d63726564656e7469616c'::bytea, 'k1', 'tial', true, 'failing', 'timeout',
     '2026-12-23 09:00:00+00', md5('agent-acme-admin')::uuid, '2026-12-23 08:00:00+00', '2026-12-23 09:00:00+00');
INSERT INTO ai_lookup_tools (workspace_id, server_id, name, title, description, input_schema, read_only, fingerprint,
    offered, allowed, customer_argument, any_customer, changed_at, allowed_by, allowed_at) VALUES
    (md5('ws-acme')::uuid, md5('lks-acme')::uuid, 'get_subscription', 'Subscription', 'Reads a customer''s subscription.',
     '{"type":"object","properties":{"email":{"type":"string"}},"required":["email"]}', true, sha256('fixture-tool'),
     true, true, 'email', false, NULL, md5('agent-acme-admin')::uuid, '2026-12-23 09:01:00+00'),
    (md5('ws-acme')::uuid, md5('lks-acme')::uuid, 'get_order', NULL, 'Reads an order.',
     '{"type":"object","properties":{"order_id":{"type":"string"}}}', true, sha256('fixture-changed'),
     false, false, NULL, true, '2026-12-23 09:00:00+00', NULL, NULL);
INSERT INTO ai_lookup_calls (id, workspace_id, draft_id, task_id, server_id, server_label, tool, tool_title, any_customer,
    input, result, result_cut, sent, used, filled_by_colliedesk, automatic, status, error_code, started_at, finished_at,
    latency_ms, text_cleared_at) VALUES
    (md5('lkc-acme-ok')::uuid, md5('ws-acme')::uuid, md5('aid-acme-1')::uuid, md5('ait-acme-1')::uuid, md5('lks-acme')::uuid,
     'Billing', 'get_subscription', 'Subscription', false, '{"email":"customer@acme.example"}', 'Renewed on 3 March.',
     false, true, true, 'email', false, 'ok', NULL, '2026-12-23 09:05:00+00', '2026-12-23 09:05:01+00', 420, NULL),
    (md5('lkc-acme-err')::uuid, md5('ws-acme')::uuid, NULL, NULL, NULL, 'Billing', 'get_order', NULL, true,
     NULL, NULL, false, false, false, NULL, true, 'error', 'changed', '2026-09-01 09:00:00+00', '2026-09-01 09:00:00+00',
     0, '2026-12-01 00:00:00+00');
UPDATE ai_drafts SET looked_up = true WHERE workspace_id = md5('ws-acme')::uuid AND id = md5('aid-acme-1')::uuid;
INSERT INTO ai_automatic_limits (workspace_id, per_day, per_minute, lookup_per_day) VALUES (md5('ws-acme')::uuid, 300, 30, 150)
    ON CONFLICT (workspace_id) DO UPDATE SET lookup_per_day = 150;
