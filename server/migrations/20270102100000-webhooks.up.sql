-- Outbound webhooks (#336, docs/internals/webhooks.md): the addresses a workspace sends
-- conversation events to, and the deliveries that wait or were tried. Triggers queue the
-- events in the same transaction as the change, so no path that changes a conversation can
-- miss one. An older image ignores the new tables; the triggers go on queueing rows it never
-- sends, and a new image marks the ones it never tried as expired after 3 days.
CREATE TABLE webhooks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    url text NOT NULL CHECK (char_length(url) BETWEEN 1 AND 2000),
    events text[] NOT NULL
        CHECK (cardinality(events) >= 1
            AND events <@ ARRAY['conversation.created', 'conversation.assigned',
                'conversation.status_changed', 'conversation.customer_replied']),
    include_message boolean NOT NULL DEFAULT false,
    enabled boolean NOT NULL DEFAULT true,
    off_reason text CHECK (off_reason IN ('person', 'failing', 'gone', 'restored')),
    off_at timestamptz,
    -- When the admins were told it turned itself off, so they are told once.
    off_told_at timestamptz,
    sealed_secret bytea NOT NULL,
    sealed_key_id text NOT NULL,
    -- Secrets a rotation replaced, each signing beside the current one until its own time:
    -- [{"key_id", "sealed", "until"}].
    old_secrets jsonb NOT NULL DEFAULT '[]',
    failing_since timestamptz,
    failed_attempts integer NOT NULL DEFAULT 0,
    last_success_at timestamptz,
    -- What the claim shares slots by: whose turn came longest ago, and who was last slow.
    last_claimed_at timestamptz,
    slow_at timestamptz,
    created_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, id),
    CHECK (enabled = (off_reason IS NULL)),
    FOREIGN KEY (workspace_id, created_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (created_by_agent_id)
);
CREATE INDEX webhooks_on ON webhooks(workspace_id) WHERE enabled;

CREATE TABLE webhook_deliveries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    webhook_id uuid NOT NULL,
    -- One per change, shared by the webhooks that pick it: the webhook-id a receiver sees.
    event_id uuid NOT NULL,
    type text NOT NULL,
    conversation_id uuid,
    message_id uuid,
    changes jsonb,
    occurred_at timestamptz NOT NULL,
    -- Frozen before the first try, so every retry sends the same bytes.
    body text,
    status text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'sent', 'failed', 'not_sent')),
    reason text,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    locked_until timestamptz,
    claim_token uuid,
    last_code integer,
    last_error text,
    last_ms integer,
    last_attempt_at timestamptz,
    log jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, webhook_id) REFERENCES webhooks(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id) REFERENCES conversations(workspace_id, id)
        ON DELETE CASCADE
);
-- The claim takes each webhook's oldest due row, and counts the rows a worker holds: both stay
-- small reads however long the queue and the log are.
CREATE INDEX webhook_deliveries_due ON webhook_deliveries(webhook_id, next_attempt_at, id)
    WHERE status = 'queued';
CREATE INDEX webhook_deliveries_held ON webhook_deliveries(locked_until)
    WHERE status = 'queued' AND locked_until IS NOT NULL;
CREATE INDEX webhook_deliveries_log ON webhook_deliveries(webhook_id, created_at DESC, id DESC);
-- The cascade when conversations are deleted (an import undo deletes many).
CREATE INDEX webhook_deliveries_conversation ON webhook_deliveries(workspace_id, conversation_id)
    WHERE conversation_id IS NOT NULL;
CREATE INDEX webhook_deliveries_old ON webhook_deliveries(created_at);

SELECT secure_workspace_table('webhooks');
SELECT secure_workspace_table('webhook_deliveries');

-- A sandbox sends nothing out, so it holds no webhook at all.
CREATE FUNCTION sandbox_webhooks_refused() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    parent uuid;
BEGIN
    SELECT w.sandbox_of INTO parent FROM workspaces w WHERE w.id = NEW.workspace_id;
    -- workspaces forces row security: a row that cannot be read cannot be judged, so refuse.
    IF NOT FOUND OR parent IS NOT NULL THEN
        RAISE EXCEPTION 'webhooks: a sandbox workspace has none';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER sandbox_webhooks BEFORE INSERT ON webhooks
    FOR EACH ROW EXECUTE FUNCTION sandbox_webhooks_refused();

-- Queues one delivery of an event for each enabled webhook of the workspace that picked it. An
-- importer's writes are the source system's history, not events, and send nothing.
CREATE FUNCTION webhook_queue(
    ws uuid, kind text, conversation uuid, message uuid, what jsonb
) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    event uuid := gen_random_uuid();
    at timestamptz := clock_timestamp();
BEGIN
    IF current_setting('app.status_source', true) = 'import' THEN
        RETURN;
    END IF;
    INSERT INTO webhook_deliveries(workspace_id, webhook_id, event_id, type, conversation_id,
            message_id, changes, occurred_at, next_attempt_at, created_at)
        SELECT w.workspace_id, w.id, event, kind, conversation, message, what, at, at, at
        FROM webhooks w WHERE w.workspace_id = ws AND w.enabled AND kind = ANY(w.events);
END
$$;

CREATE FUNCTION webhook_conversation_opened() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM webhooks w WHERE w.workspace_id = NEW.workspace_id AND w.enabled)
    THEN
        RETURN NULL;
    END IF;
    PERFORM webhook_queue(NEW.workspace_id, 'conversation.created', NEW.id, NULL, NULL);
    IF NEW.assignee_id IS NOT NULL THEN
        PERFORM webhook_queue(NEW.workspace_id, 'conversation.assigned', NEW.id, NULL,
            jsonb_build_object('assignee',
                jsonb_build_object('from', NULL, 'to', NEW.assignee_id)));
    END IF;
    RETURN NULL;
END
$$;
-- A conversation that starts in Spam is announced when it first leaves it, not now.
CREATE TRIGGER webhook_conversation_opened AFTER INSERT ON conversations
    FOR EACH ROW WHEN (NEW.status <> 'spam')
    EXECUTE FUNCTION webhook_conversation_opened();

-- Runs after conversation_status_changes_record (triggers fire in name order), whose newest row
-- says who changed the status.
CREATE FUNCTION webhook_conversation_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    by_whom text;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM webhooks w WHERE w.workspace_id = NEW.workspace_id AND w.enabled)
    THEN
        RETURN NULL;
    END IF;
    -- Rescued from the Spam it started in: it is new to the receiver.
    IF OLD.status = 'spam' AND NEW.status <> 'spam' AND NOT EXISTS (
        SELECT 1 FROM conversation_status_changes h
        WHERE h.workspace_id = NEW.workspace_id AND h.conversation_id = NEW.id
            AND h.to_status = 'spam')
    THEN
        PERFORM webhook_queue(NEW.workspace_id, 'conversation.created', NEW.id, NULL, NULL);
        IF NEW.assignee_id IS NOT NULL THEN
            PERFORM webhook_queue(NEW.workspace_id, 'conversation.assigned', NEW.id, NULL,
                jsonb_build_object('assignee',
                    jsonb_build_object('from', NULL, 'to', NEW.assignee_id)));
        END IF;
        RETURN NULL;
    END IF;
    IF OLD.status IS DISTINCT FROM NEW.status THEN
        SELECT h.cause INTO by_whom FROM conversation_status_changes h
            WHERE h.workspace_id = NEW.workspace_id AND h.conversation_id = NEW.id
            ORDER BY h.changed_at DESC, h.id DESC LIMIT 1;
        PERFORM webhook_queue(NEW.workspace_id, 'conversation.status_changed', NEW.id, NULL,
            jsonb_build_object('status', jsonb_build_object(
                'from', OLD.status, 'to', NEW.status, 'by', by_whom)));
    END IF;
    IF OLD.assignee_id IS DISTINCT FROM NEW.assignee_id AND NEW.status <> 'spam' THEN
        PERFORM webhook_queue(NEW.workspace_id, 'conversation.assigned', NEW.id, NULL,
            jsonb_build_object('assignee',
                jsonb_build_object('from', OLD.assignee_id, 'to', NEW.assignee_id)));
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER webhook_conversation_changed AFTER UPDATE OF status, assignee_id ON conversations
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status
        OR OLD.assignee_id IS DISTINCT FROM NEW.assignee_id)
    EXECUTE FUNCTION webhook_conversation_changed();

-- A customer's reply: not the message that opened the conversation, not an imported one, and not
-- one in Spam.
CREATE FUNCTION webhook_customer_replied() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM webhooks w WHERE w.workspace_id = NEW.workspace_id AND w.enabled)
    THEN
        RETURN NULL;
    END IF;
    IF EXISTS (SELECT 1 FROM messages m WHERE m.workspace_id = NEW.workspace_id
            AND m.conversation_id = NEW.conversation_id AND m.id <> NEW.id)
        AND EXISTS (SELECT 1 FROM conversations c WHERE c.workspace_id = NEW.workspace_id
            AND c.id = NEW.conversation_id AND c.status <> 'spam')
    THEN
        PERFORM webhook_queue(NEW.workspace_id, 'conversation.customer_replied',
            NEW.conversation_id, NEW.id, NULL);
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER webhook_customer_replied AFTER INSERT ON messages
    FOR EACH ROW WHEN (NEW.kind = 'incoming' AND NEW.origin IS NULL)
    EXECUTE FUNCTION webhook_customer_replied();
