-- AI sends by itself: acme's drafts are at auto; one automatic draft was sent by AI after its
-- hold, a person was asked to check it and Ben's token checked it right, and the conversation went
-- to pending by AI's answer; another was stopped by Ben during its hold.
UPDATE ai_slots SET default_level = 'auto'
    WHERE workspace_id = md5('ws-acme')::uuid AND slot = 'draft';
INSERT INTO ai_drafts (id, workspace_id, conversation_id, status, automatic, source, text, model,
        created_at, ready_at, decided_at, reply_needed, auto_send_candidate, would_auto_send,
        outcome, auto_send_at, auto_check_wanted, auto_send_stopped_at,
        auto_send_stopped_by_agent_id, auto_send_stopped_reason) VALUES
    (md5('aid-acme-auto')::uuid, md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, 'ready', true,
     'ai', 'Open tray two.', 'claude-sonnet-5-5', '2026-10-23 08:00:00+00',
     '2026-10-23 08:00:05+00', '2026-10-23 08:05:05+00', true, true, true, 'auto_sent',
     '2026-10-23 08:05:05+00', true, NULL, NULL, NULL),
    (md5('aid-acme-held')::uuid, md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, 'ready', true,
     'ai', 'Open tray two.', 'claude-sonnet-5-5', '2026-10-23 09:00:00+00',
     '2026-10-23 09:00:05+00', NULL, true, true, true, NULL, '2026-10-23 09:05:05+00', NULL,
     '2026-10-23 09:02:00+00', md5('agent-acme-ben')::uuid, 'stopped');
INSERT INTO ai_auto_answer_checks (workspace_id, draft_id, verdict, checked_by_agent_id,
        checked_by_token_id, checked_at) VALUES
    (md5('ws-acme')::uuid, md5('aid-acme-auto')::uuid, 'right', md5('agent-acme-ben')::uuid,
     md5('session-acme-ben')::uuid, '2026-10-23 11:00:00+00');
