-- beta keeps its refunds folder for signed-in customers; lan asked a sign-in link from an article page.
UPDATE kb_collections SET visibility = 'signed_in' WHERE id = md5('kbc-beta-team-2')::uuid;
INSERT INTO help_center_request_sessions (workspace_id, help_center_id, email, kind, locale, page_address,
        site_title, created_at, expires_at, mail_status, return_path) VALUES
    (md5('ws-acme')::uuid, (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center),
     'lan@kumo.example.com', 'link', 'en', 'https://acme.colliedesk.example/help', 'Acme Help',
     '2026-12-21 09:00:00+00', '2026-12-21 09:30:00+00', 'sent', '/a/1-reset-your-password');
