-- acme's primary help center takes requests; beta's mobile help center had the form and turned it off.
INSERT INTO channels (id, workspace_id, type, name, enabled, settings, created_by_agent_id, created_at, updated_at, disabled_at, help_center_id) VALUES
    (md5('channel-acme-requests')::uuid, md5('ws-acme')::uuid, 'help_center_request', 'Help center requests', true, '{}',
     md5('agent-acme-admin')::uuid, '2026-12-17 09:00:00+00', '2026-12-17 09:00:00+00', NULL,
     (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center)),
    (md5('channel-beta-requests')::uuid, md5('ws-beta')::uuid, 'help_center_request', 'Beta Mobile requests', false, '{}',
     md5('agent-beta-admin')::uuid, '2026-12-17 09:00:00+00', '2026-12-17 10:00:00+00', '2026-12-17 10:00:00+00',
     md5('hc-beta-2')::uuid);
-- One request waits for its confirmation with a file; one was confirmed and opened acme's first conversation.
INSERT INTO help_center_requests (id, workspace_id, help_center_id, channel_id, email, subject, description, dedupe_hash,
        token_hash, locale, page_address, site_title, created_at, expires_at, mail_status, mail_claimed_at, confirmed_at, conversation_id) VALUES
    (md5('hcr-acme-waiting')::uuid, md5('ws-acme')::uuid,
     (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center),
     md5('channel-acme-requests')::uuid, 'hana@kumo.example.com', 'Invoice is wrong', 'The total counts my seat twice.',
     sha256('hana-invoice'), sha256('token-hana'), 'en', 'https://acme.colliedesk.example/help', 'Acme Help',
     '2026-12-17 09:30:00+00', '2026-12-24 09:30:00+00', 'sent', '2026-12-17 09:30:02+00', NULL, NULL),
    (md5('hcr-acme-confirmed')::uuid, md5('ws-acme')::uuid,
     (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center),
     md5('channel-acme-requests')::uuid, 'lan@kumo.example.com', NULL, NULL,
     sha256('lan-login'), sha256('token-lan'), 'en', 'https://acme.colliedesk.example/help', 'Acme Help',
     '2026-12-17 09:40:00+00', '2026-12-24 09:40:00+00', 'sent', '2026-12-17 09:40:02+00', '2026-12-17 09:45:00+00', md5('conv-acme-1')::uuid);
INSERT INTO help_center_request_files (workspace_id, request_id, position, filename, content_type, size, sha256, storage_key) VALUES
    (md5('ws-acme')::uuid, md5('hcr-acme-waiting')::uuid, 0, 'invoice.pdf', 'application/pdf', 52,
     'ac715e2a03ab50e49399d79068d2fdd220baf330b2d41e191dbdd967c2ccba8f', md5('ws-acme')::text || '/requests/invoice');
-- lan signed in to My requests from a link that was used.
INSERT INTO help_center_request_sessions (workspace_id, help_center_id, email, kind, token_hash, locale, page_address,
        site_title, created_at, expires_at, used_at, mail_status, mail_claimed_at) VALUES
    (md5('ws-acme')::uuid, (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center),
     'lan@kumo.example.com', 'link', sha256('link-lan'), 'en', 'https://acme.colliedesk.example/help', 'Acme Help',
     '2026-12-17 10:00:00+00', '2026-12-17 10:30:00+00', '2026-12-17 10:05:00+00', 'sent', '2026-12-17 10:00:02+00'),
    (md5('ws-acme')::uuid, (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center),
     'lan@kumo.example.com', 'session', sha256('session-lan'), 'en', 'https://acme.colliedesk.example/help', 'Acme Help',
     '2026-12-17 10:05:00+00', '2026-12-24 10:05:00+00', NULL, NULL, NULL);
