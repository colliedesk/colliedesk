-- The customer of acme's reply AI sent said it did not help: a knowledge gap signal of the new
-- kind joins "cancel my plan", with the article AI cited; one more waits in the queue.
INSERT INTO kb_gap_signals (id, workspace_id, gap_id, kind, source_id, text, note, asker_key,
        created_at) VALUES
    (md5('gap-signal-acme-auto')::uuid, md5('ws-acme')::uuid, md5('gap-acme-2')::uuid,
        'auto_answer_handoff', md5('conv-acme-1')::uuid::text, 'cancel my plan',
        'Reset your password', sha256('contact:acme'::bytea), '2026-10-24 09:00:00+00');
INSERT INTO kb_gap_pending (workspace_id, kind, source_id, created_at) VALUES
    (md5('ws-acme')::uuid, 'draft_missing_info', md5('conv-acme-1')::uuid::text,
        '2026-10-24 09:05:00+00');
