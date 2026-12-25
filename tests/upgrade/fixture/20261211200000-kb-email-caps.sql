-- acme's forwarded mail names the member it was proven to come from, and acme and beta each have
-- mail to the knowledge base address dropped over an hourly cap.
UPDATE kb_email_articles SET sender_agent_id = md5('agent-acme-ben')::uuid
    WHERE workspace_id = md5('ws-acme')::uuid AND message_id = 'forward-acme-1@mail.acme.example';
INSERT INTO kb_email_drops (workspace_id, reason, sender_agent_id, hour, "limit", count, first_at,
        last_at) VALUES
    (md5('ws-acme')::uuid, 'sender_hourly_cap', md5('agent-acme-ben')::uuid,
        '2026-12-11 10:00:00+00', 20, 3, '2026-12-11 10:12:00+00', '2026-12-11 10:40:00+00'),
    (md5('ws-beta')::uuid, 'workspace_hourly_cap', md5('agent-beta-admin')::uuid,
        '2026-12-11 11:00:00+00', 100, 1, '2026-12-11 11:05:00+00', '2026-12-11 11:05:00+00');
