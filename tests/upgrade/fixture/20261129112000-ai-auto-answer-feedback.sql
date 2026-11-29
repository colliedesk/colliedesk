-- The customer of acme's reply AI sent first said it helped, then that it did not: the conversation
-- went back to a person, unassigned. Another reply AI sent was resolved after 7 quiet days.
INSERT INTO ai_auto_answer_feedback (workspace_id, draft_id, token_hash, created_at, expires_at,
        verdict, voted_at, changed_from, unassigned) VALUES
    (md5('ws-acme')::uuid, md5('aid-acme-auto')::uuid, sha256('fixture-token'::bytea),
     '2026-10-23 08:05:05+00', '2026-10-30 08:05:05+00', 'didnt', '2026-10-24 09:00:00+00',
     'helped', true);
INSERT INTO ai_auto_answer_resolutions (workspace_id, draft_id, kind, confirmed_at) VALUES
    (md5('ws-acme')::uuid, md5('aid-acme-held')::uuid, 'silent', '2026-10-30 09:05:05+00');
