-- A workspace is activated (#242) when its team answered a customer who wrote in: the first reply
-- that left Colliedesk (the same rule as first_reply) on a conversation where a live customer
-- message arrived through a channel (the same rule as first_customer_message). A reply on an
-- imported conversation, or to a test message, does not count. The server records it with the
-- reply; workspace_milestones gains activated_at. An older image refuses no row it writes.
ALTER TABLE workspace_events DROP CONSTRAINT workspace_events_kind_check;
ALTER TABLE workspace_events ADD CONSTRAINT workspace_events_kind_check CHECK (kind IN (
    'signed_up', 'first_customer_message', 'import_finished', 'first_reply',
    'teammate_invited', 'trial_ended', 'paid', 'cancelled', 'activated'
));

CREATE OR REPLACE VIEW workspace_milestones WITH (security_invoker = true) AS
SELECT workspace_id,
    min(at) FILTER (WHERE kind = 'signed_up') AS signed_up_at,
    min(at) FILTER (WHERE kind = 'first_customer_message') AS first_customer_message_at,
    min(at) FILTER (WHERE kind = 'import_finished') AS import_finished_at,
    min(at) FILTER (WHERE kind = 'first_reply') AS first_reply_at,
    min(at) FILTER (WHERE kind = 'teammate_invited') AS teammate_invited_at,
    min(at) FILTER (WHERE kind = 'trial_ended') AS trial_ended_at,
    max(at) FILTER (WHERE kind = 'paid') AS paid_at,
    max(at) FILTER (WHERE kind = 'cancelled') AS cancelled_at,
    min(at) FILTER (WHERE kind = 'activated') AS activated_at
FROM workspace_events
GROUP BY workspace_id;

-- Backfill with the server's rules (internal/milestones), as the first backfill did: the spam
-- status of a conversation is left out, since it may be a later decision.
INSERT INTO workspace_events(workspace_id, kind, at, source, detail)
SELECT DISTINCT ON (m.workspace_id) m.workspace_id, 'activated', q.at, 'backfill',
    jsonb_build_object('message_id', m.id, 'conversation_id', m.conversation_id)
FROM messages m
CROSS JOIN LATERAL (SELECT min(o.created_at) AS at FROM channel_outbox o
    WHERE o.workspace_id = m.workspace_id AND o.message_id = m.id AND o.status <> 'failed') q
WHERE m.kind = 'outgoing' AND m.origin IS NULL AND m.notice_kind IS NULL AND q.at IS NOT NULL
    AND (m.author_agent_id IS NOT NULL OR m.agent_token_id IS NOT NULL)
    AND NOT EXISTS (SELECT 1 FROM conversations c
        JOIN contacts k ON k.workspace_id = c.workspace_id AND k.id = c.contact_id
        JOIN agents a ON a.workspace_id = c.workspace_id AND a.email = lower(k.email)
        WHERE c.workspace_id = m.workspace_id AND c.id = m.conversation_id)
    AND EXISTS (SELECT 1 FROM messages i
        WHERE i.workspace_id = m.workspace_id AND i.conversation_id = m.conversation_id
            AND i.kind = 'incoming' AND i.origin IS NULL AND i.channel_id IS NOT NULL
            AND i.email_meta->>'authentication' IS DISTINCT FROM 'fail'
            AND lower(i.email_meta->>'from') IS DISTINCT FROM 'forwarding-noreply@google.com'
            AND NOT EXISTS (
                SELECT 1 FROM agents a
                WHERE a.workspace_id = i.workspace_id AND a.email = lower(i.email_meta->>'from')
            ))
    AND NOT EXISTS (SELECT 1 FROM workspace_events e
        WHERE e.workspace_id = m.workspace_id AND e.kind = 'activated')
ORDER BY m.workspace_id, q.at, m.id;
