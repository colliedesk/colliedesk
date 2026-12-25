-- Three invites of beta: emailed (with its link), waiting to be sent, and refused by the relay (#444).
INSERT INTO pairing_links (id, workspace_id, agent_id, email, kind, role_ceiling, token_hash,
    created_by_agent_id, created_at, expires_at, opened_at) VALUES
    (md5('link-beta-mail-sent')::uuid, md5('ws-beta')::uuid, NULL, 'fran@beta.example', 'invite', 'agent',
     sha256('fixture-link-beta-mail-sent-old'), md5('agent-beta-admin')::uuid, now(), now() + interval '6 days', now()),
    (md5('link-beta-mail-queued')::uuid, md5('ws-beta')::uuid, NULL, 'gil@beta.example', 'invite', 'agent',
     sha256('fixture-link-beta-mail-queued'), md5('agent-beta-admin')::uuid, now(), now() + interval '6 days', NULL),
    (md5('link-beta-mail-failed')::uuid, md5('ws-beta')::uuid, NULL, 'hal@beta.example', 'invite', 'agent',
     sha256('fixture-link-beta-mail-failed'), md5('agent-beta-admin')::uuid, now(), now() + interval '6 days', NULL);
INSERT INTO invite_link_tokens (workspace_id, link_id, token_hash, expires_at) VALUES
    (md5('ws-beta')::uuid, md5('link-beta-mail-sent')::uuid, sha256('fixture-link-beta-mail-sent'), now() + interval '6 days');
INSERT INTO invite_emails (workspace_id, link_id, email, status, attempts, claimed_at, sent_at, error_code, created_by_agent_id) VALUES
    (md5('ws-beta')::uuid, md5('link-beta-mail-sent')::uuid, 'fran@beta.example', 'sent', 1, now(), now(), NULL, md5('agent-beta-admin')::uuid),
    (md5('ws-beta')::uuid, md5('link-beta-mail-queued')::uuid, 'gil@beta.example', 'queued', 0, NULL, NULL, NULL, md5('agent-beta-admin')::uuid),
    (md5('ws-beta')::uuid, md5('link-beta-mail-failed')::uuid, 'hal@beta.example', 'failed', 1, now(), NULL, 'refused', md5('agent-beta-admin')::uuid);
