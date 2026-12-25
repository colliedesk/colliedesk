-- acme's "In your history": the topics read of its Freshdesk import kept which ticket a published
-- article answers, its admin typed the minutes a reply takes and the renewal date, was emailed, and
-- its Founding subscription was already known to the operator.
INSERT INTO results_snapshots (workspace_id, id, kind, computed_at, measured_at, data) VALUES
    (md5('ws-acme')::uuid, md5('snap-acme-history')::uuid, 'history', '2026-12-20 09:00:00+00', '2026-12-20 09:00:00+00', '{}');
UPDATE results_state SET history_claimed_until = now() + interval '5 minutes', history_inputs = '{"read_at":"2026-12-20T09:00:00Z"}'
    WHERE workspace_id = md5('ws-acme')::uuid;
INSERT INTO kb_import_reads (workspace_id, source, window_from, window_to, conversations, read_at) VALUES
    (md5('ws-acme')::uuid, 'freshdesk:account:acme', '2026-09-16 09:00:00+00', '2026-12-15 09:00:00+00', 42, '2026-12-15 09:00:05+00');
INSERT INTO kb_import_answered (workspace_id, source, conversation_id, kb_article_id) VALUES
    (md5('ws-acme')::uuid, 'freshdesk:account:acme', md5('conv-acme-1')::uuid, md5('kba-acme-1')::uuid);
INSERT INTO results_history_settings (workspace_id, minutes_per_reply, old_desk_renews_on, old_desk_cancelled_at, skipped_steps, updated_by_agent_id, updated_at) VALUES
    (md5('ws-acme')::uuid, 6.5, '2027-03-01', '2026-12-18 12:00:00+00', ARRAY['invite'], md5('agent-acme-admin')::uuid, '2026-12-18 12:00:00+00');
INSERT INTO results_history_emails (workspace_id, agent_id, kind, key, status, updated_at) VALUES
    (md5('ws-acme')::uuid, md5('agent-acme-admin')::uuid, 'history_ready', 'freshdesk:account:acme', 'sent', '2026-12-20 09:05:00+00');
UPDATE workspace_billing SET operator_told_at = '2026-12-20 10:00:00+00',
    first_active_at = '2026-12-20 09:55:00+00' WHERE polar_subscription_id = 'sub_fixture_acme';
