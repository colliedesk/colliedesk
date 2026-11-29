-- Ratings: acme asks for them; its customer rated the resolve of Ben's conversation bad, then good
-- with a comment. A request of beta was cancelled before it went.
UPDATE workspaces SET satisfaction_survey = true WHERE id = md5('ws-acme')::uuid;
INSERT INTO satisfaction_surveys (workspace_id, id, conversation_id, status_change_id, agent_id,
        state, cancel_reason, cancelled_at, due_at, message_id, sent_at, expires_at, token_hash,
        rating, comment, rated_at, changed, created_at) VALUES
    (md5('ws-acme')::uuid, md5('csat-acme-1')::uuid, md5('conv-acme-1')::uuid,
     md5('status-change-acme-1')::uuid, md5('agent-acme-ben')::uuid, 'sent', NULL, NULL,
     '2026-10-20 09:00:00+00', md5('msg-acme-1-2')::uuid, '2026-10-20 09:00:05+00',
     '2026-11-19 09:00:05+00', sha256('fixture-csat-token'::bytea), 'good',
     'Quick and clear.' || chr(10) || 'Thank you!', '2026-10-21 10:00:00+00', true,
     '2026-10-20 08:00:00+00'),
    (md5('ws-beta')::uuid, md5('csat-beta-1')::uuid, md5('conv-beta-1')::uuid,
     md5('status-change-beta-1')::uuid, NULL, 'cancelled', 'reopened',
     '2026-10-22 08:30:00+00', '2026-10-22 09:00:00+00', NULL, NULL, NULL, NULL,
     NULL, NULL, NULL, false, '2026-10-22 08:00:00+00');
