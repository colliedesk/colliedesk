-- A customer on acme's request form said the password article answered them.
INSERT INTO kb_requests_avoided (workspace_id, nonce_hash, kb_article_id, help_center_id, via, created_at) VALUES
    (md5('ws-acme')::uuid, sha256('suggestion-acme-1'), md5('kba-acme-1')::uuid,
     (SELECT id FROM help_centers WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center),
     'request_form', '2026-12-21 09:00:00+00');
