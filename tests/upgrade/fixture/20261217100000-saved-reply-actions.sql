-- acme's "Closing" reply became a macro: it resolves, tags billing and unassigns. Ben applied it to a
-- conversation and undid it; someone had set the priority since, which the undo kept.
UPDATE saved_replies SET actions = jsonb_build_object('status', 'resolved', 'assignee', 'nobody',
        'add_tag_ids', jsonb_build_array(md5('tag-acme-billing')::uuid))
    WHERE id = md5('reply-acme-2')::uuid;
INSERT INTO saved_reply_applications (id, workspace_id, conversation_id, saved_reply_id, saved_reply_title, reply_text,
        applied_by_agent_id, before, applied, skipped, created_at, undone_at, undone_by_agent_id, kept) VALUES
    (md5('application-acme-1')::uuid, md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, md5('reply-acme-2')::uuid, 'Closing',
        E'Thanks,\nBen Agent', md5('agent-acme-ben')::uuid,
        '{"status": "pending", "priority": "normal", "assignee_id": null, "tag_ids": []}',
        jsonb_build_object('status', jsonb_build_object('from', 'pending', 'to', 'resolved'), 'priority', NULL, 'assignee', NULL,
            'added_tags', jsonb_build_array(jsonb_build_object('id', md5('tag-acme-billing')::uuid, 'name', 'billing')), 'removed_tags', '[]'::jsonb),
        '[{"part": "assignee", "name": "Nobody", "reason": "already_set"}]',
        '2026-12-16 10:00:00+00', '2026-12-16 10:05:00+00', md5('agent-acme-ben')::uuid, '[]');
-- An AI agent's token sent the reply with the macro and applied it in one call; it is not undone.
INSERT INTO saved_reply_applications (id, workspace_id, conversation_id, saved_reply_id, saved_reply_title, reply_text, message_id,
        applied_by_agent_id, token_id, token_label, before, applied, skipped, created_at) VALUES
    (md5('application-acme-2')::uuid, md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, md5('reply-acme-2')::uuid, 'Closing',
        E'Thanks,\nBen Agent', md5('msg-acme-1-2')::uuid, md5('agent-acme-ben')::uuid, md5('token-acme-read')::uuid, 'Reporting (read)',
        '{"status": "open", "priority": "normal", "assignee_id": null, "tag_ids": []}',
        '{"status": {"from": "open", "to": "resolved"}, "priority": null, "assignee": null, "added_tags": [], "removed_tags": []}',
        '[]', '2026-12-16 11:00:00+00');
