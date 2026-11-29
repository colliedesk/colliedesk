-- Shadow auto-answer: acme's automatic draft was a send candidate AI would have sent, with
-- the gate it was measured against; beta's needed no reply, so it was no candidate.
UPDATE ai_drafts SET auto_send_candidate = true, would_auto_send = true, auto_send_excluded = NULL,
    gate_snapshot = jsonb_build_object('at', '2026-10-22T10:00:05Z',
        'workspace', jsonb_build_object('labels', 310, 'right', 309, 'wrong', 1, 'needed', 300,
            'accuracy_needed', 0.99, 'gate', 'open', 'missing', '[]'::jsonb),
        'articles', jsonb_build_array(jsonb_build_object('id', md5('kba-acme-1')::uuid::text,
            'number', 1, 'title', 'Reset your password', 'labels', 24, 'right', 24, 'wrong', 0,
            'needed', 20, 'gate', 'open', 'missing', '[]'::jsonb, 'edited_at', NULL)))
    WHERE id = md5('aid-acme-1')::uuid;
UPDATE ai_drafts SET auto_send_candidate = false, would_auto_send = false,
    auto_send_excluded = 'no_reply_needed'
    WHERE id = md5('aid-beta-1')::uuid;
