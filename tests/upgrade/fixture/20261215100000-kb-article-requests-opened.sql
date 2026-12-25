-- acme's password article led to one help chat hand-off.
INSERT INTO kb_article_requests_opened (workspace_id, kb_article_id, conversation_id, via, created_at) VALUES
    (md5('ws-acme')::uuid, md5('kba-acme-1')::uuid, md5('conv-acme-1')::uuid, 'help_chat', '2026-11-21 08:00:00+00');
