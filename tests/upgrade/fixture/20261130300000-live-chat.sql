-- A help chat that answers live, a visitor who asked for a person and was answered by Ben, the
-- visitor's open chat and Ben's waiting tab, and a reply of the second workspace that fell back
-- from the chat to email.
UPDATE help_chat_channels SET live = true WHERE channel_id = md5('channel-acme-chat')::uuid;
INSERT INTO live_chats (workspace_id, session_id, channel_id, conversation_id, handoff_message_id, requested_at, started_as, answered_at, answered_by_agent_id, ended_at, ended_by) VALUES
    (md5('ws-acme')::uuid, md5('chat-acme-1')::uuid, md5('channel-acme-chat')::uuid, md5('conv-acme-1')::uuid, md5('msg-acme-1-1')::uuid,
     '2026-10-28 10:04:00+00', 'waiting', '2026-10-28 10:05:00+00', md5('agent-acme-ben')::uuid, '2026-10-28 10:30:00+00', 'visitor');
INSERT INTO live_chat_visitors (workspace_id, session_id, seen_at, typing_at, seen_through) VALUES
    (md5('ws-acme')::uuid, md5('chat-acme-1')::uuid, now() - interval '5 seconds', now() - interval '3 seconds', now() - interval '20 seconds');
INSERT INTO live_chat_agents (workspace_id, auth_session_id, client_id, seen_at) VALUES
    (md5('ws-acme')::uuid, md5('session-acme-ben')::uuid, 'ben-tab-writing', now() - interval '2 seconds');
UPDATE channel_outbox SET fallback_from = 'help_chat', fallback_reason = 'visitor_left'
    WHERE id = md5('outbox-beta-1')::uuid;
UPDATE contact_merges SET merged_by_channel_id = md5('channel-acme-chat')::uuid
    WHERE id = (SELECT id FROM contact_merges WHERE workspace_id = md5('ws-acme')::uuid ORDER BY id LIMIT 1);
