-- acme got its welcome email and has a help center draft waiting; beta's team replied and is
-- paused; beta's admin turned the trial emails off.
INSERT INTO lifecycle_emails (workspace_id, email_key, status, agent_id, subject, body,
    created_at, sent_at, updated_at) VALUES
    (md5('ws-acme')::uuid, 'E0', 'sent', md5('agent-acme-admin')::uuid, 'Welcome',
    'Hi Alex,', '2026-11-30 10:00:00+00', '2026-11-30 10:00:01+00', '2026-11-30 10:00:01+00'),
    (md5('ws-acme')::uuid, 'E3', 'drafted', md5('agent-acme-admin')::uuid, 'A broken link',
    'Hi Alex, three things', '2026-12-04 10:00:00+00', '2026-12-04 10:00:00+00',
    '2026-12-04 10:00:00+00'),
    (md5('ws-beta')::uuid, 'E0', 'sent', md5('agent-beta-admin')::uuid, 'Welcome', 'Hi,',
    '2026-11-30 10:05:00+00', '2026-11-30 10:05:01+00', '2026-11-30 10:05:01+00');
INSERT INTO lifecycle_pauses (workspace_id, paused_until, reason, created_at) VALUES
    (md5('ws-beta')::uuid, '2026-12-02 10:00:00+00', 'reply', '2026-11-30 10:00:00+00');
UPDATE agents SET trial_emails_off = true WHERE workspace_id = md5('ws-beta')::uuid
    AND id = md5('agent-beta-admin')::uuid;
