-- acme turned the contact link of its help center off (#804); the reader of acme's search that
-- found nothing clicked the contact link, and so did a beta reader whose search found nothing.
UPDATE help_centers SET contact_off = true WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center;
UPDATE kb_searches SET contacted_at = '2026-11-21 10:06:00+00'
    WHERE workspace_id = md5('ws-acme')::uuid AND query_key = 'invoice [number removed]';
INSERT INTO kb_searches (workspace_id, query, query_key, results, created_at, contacted_at) VALUES
    (md5('ws-beta')::uuid, 'refund', 'refund', 0, '2026-11-21 11:10:00+00', '2026-11-21 11:11:00+00');
