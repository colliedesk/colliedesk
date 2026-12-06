-- Team report facts: one conversation of the first workspace, answered and resolved, and the
-- workspace's report progress and lease, and a change queued for its next refresh.
INSERT INTO report_conversations (workspace_id, conversation_id, created_at, first_incoming_at, first_reply_at, ai_answered, resolved_at, assignee_id, tag_ids)
    SELECT workspace_id, id, now() - interval '3 days', now() - interval '3 days', now() - interval '3 days' + interval '20 minutes', false, now() - interval '2 days',
        assignee_id, ARRAY(SELECT tag_id FROM conversation_tags t WHERE t.workspace_id = c.workspace_id AND t.conversation_id = c.id)
    FROM conversations c WHERE workspace_id = md5('ws-acme')::uuid AND id = md5('conv-acme-1')::uuid;
INSERT INTO report_conversation_tags (workspace_id, conversation_id, tag_id, created_at, first_reply_seconds, ai_answered, resolved_at, resolve_seconds)
    SELECT r.workspace_id, r.conversation_id, t.tag_id, r.created_at, r.first_reply_seconds, r.ai_answered, r.resolved_at, r.resolve_seconds
    FROM report_conversations r LEFT JOIN LATERAL unnest(r.tag_ids) t(tag_id) ON true;
INSERT INTO report_changes (workspace_id, conversation_id) VALUES (md5('ws-acme')::uuid, md5('conv-acme-1')::uuid);
UPDATE results_state SET report_until = now() - interval '1 minute', report_claimed_until = now() + interval '1 minute',
    report_backfill_created = now() - interval '3 days', report_backfill_id = md5('conv-acme-1')::uuid,
    report_backfill_since = now() - interval '2 minutes'
    WHERE workspace_id = md5('ws-acme')::uuid;
