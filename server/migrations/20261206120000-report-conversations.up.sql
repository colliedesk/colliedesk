-- The team report (#121, docs/internals/results.md "Team report"): one row of facts per
-- conversation the report counts (started by a customer, not imported, not a problem report,
-- not in Spam, not merged into another), counted by the results worker every minute; the only
-- trigger on the hot path queues a conversation id (report_changes). It stores moments, so a
-- definition can always be worked out again, and the whole seconds between them the medians
-- sort (generated, never written apart). It keeps the conversation's assignee and tags too, so
-- a year's report reads one table: a trigger queues every change to them for the next refresh,
-- whatever path made it.
-- Derived data: the workspace export leaves it out (messages and status history are in it),
-- and the worker counts it again after an upgrade.
CREATE TABLE report_conversations (
    workspace_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    created_at timestamptz NOT NULL,
    -- The customer's first message, or the first after a reply AI sent by itself.
    first_incoming_at timestamptz NOT NULL,
    -- The team's first reply after it; NULL while none (waiting).
    first_reply_at timestamptz,
    -- AI answered by itself and the customer did not write again: neither answered nor waiting.
    ai_answered boolean NOT NULL,
    -- The last entry into resolved or closed from another status, while it is still resolved
    -- or closed; NULL otherwise.
    resolved_at timestamptz,
    -- The assignee and the tags now (as of the last refresh); names are read live by id.
    assignee_id uuid,
    tag_ids uuid[] NOT NULL DEFAULT '{}',
    -- NULL with the moment it measures to (GREATEST alone would make it 0).
    first_reply_seconds bigint GENERATED ALWAYS AS (CASE WHEN first_reply_at IS NOT NULL
        THEN GREATEST(0, floor(date_part('epoch', first_reply_at - first_incoming_at))) END) STORED,
    resolve_seconds bigint GENERATED ALWAYS AS (CASE WHEN resolved_at IS NOT NULL
        THEN GREATEST(0, floor(date_part('epoch', resolved_at - created_at))) END) STORED,
    PRIMARY KEY (workspace_id, conversation_id),
    FOREIGN KEY (workspace_id, conversation_id) REFERENCES conversations(workspace_id, id)
        ON DELETE CASCADE
);
-- The two cohorts a report reads: created in the period, resolved in the period.
CREATE INDEX report_conversations_created ON report_conversations(workspace_id, created_at)
    INCLUDE (conversation_id, first_reply_seconds, ai_answered);
CREATE INDEX report_conversations_resolved ON report_conversations(workspace_id, resolved_at)
    INCLUDE (conversation_id, resolve_seconds) WHERE resolved_at IS NOT NULL;
SELECT secure_workspace_table('report_conversations');
-- The facts again, once per tag the conversation has (tag_id NULL for none), written with them: a
-- year's report per tag reads these rows in order instead of opening every conversation's tags.
CREATE TABLE report_conversation_tags (
    workspace_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    tag_id uuid,
    created_at timestamptz NOT NULL,
    first_reply_seconds bigint,
    ai_answered boolean NOT NULL,
    resolved_at timestamptz,
    resolve_seconds bigint,
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES report_conversations(workspace_id, conversation_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX report_conversation_tags_key
    ON report_conversation_tags(workspace_id, conversation_id, tag_id) NULLS NOT DISTINCT;
CREATE INDEX report_conversation_tags_created ON report_conversation_tags(workspace_id, created_at);
CREATE INDEX report_conversation_tags_resolved
    ON report_conversation_tags(workspace_id, resolved_at) WHERE resolved_at IS NOT NULL;
SELECT secure_workspace_table('report_conversation_tags');

-- Changes to what the facts keep that may not touch conversations.updated_at: an assignee set by
-- an import, a rule or an agent's removal, a tag added, removed or deleted with its conversations.
-- Each write queues the conversation; the next refresh counts it again and deletes exactly the
-- rows it read. A conversation or workspace being deleted queues nothing (its facts go with it),
-- and a workspace deleted takes its queue along.
CREATE TABLE report_changes (
    id bigserial PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id uuid NOT NULL
);
CREATE INDEX report_changes_workspace ON report_changes(workspace_id, id);
SELECT secure_workspace_table('report_changes');
CREATE FUNCTION report_change_queued() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        -- A tag taken off a conversation that stays; not one deleted with it or its workspace.
        IF EXISTS (SELECT 1 FROM conversations c JOIN workspaces w ON w.id = c.workspace_id
                WHERE c.workspace_id = OLD.workspace_id AND c.id = OLD.conversation_id) THEN
            INSERT INTO report_changes(workspace_id, conversation_id)
                VALUES (OLD.workspace_id, OLD.conversation_id);
        END IF;
    ELSIF TG_TABLE_NAME = 'conversations' THEN
        INSERT INTO report_changes(workspace_id, conversation_id) VALUES (NEW.workspace_id, NEW.id);
    ELSE
        INSERT INTO report_changes(workspace_id, conversation_id)
            VALUES (NEW.workspace_id, NEW.conversation_id);
    END IF;
    RETURN NULL;
END;
$$;
CREATE TRIGGER report_assignee_changed AFTER UPDATE OF assignee_id ON conversations
    FOR EACH ROW WHEN (OLD.assignee_id IS DISTINCT FROM NEW.assignee_id)
    EXECUTE FUNCTION report_change_queued();
CREATE TRIGGER report_tags_changed AFTER INSERT OR DELETE ON conversation_tags
    FOR EACH ROW EXECUTE FUNCTION report_change_queued();

-- The report's own lease and progress, apart from the hourly compute's (claimed_until,
-- computed_at): report_until is the moment the facts are refreshed up to (NULL until the first
-- backfill finished); report_backfill_created and report_backfill_id are the last conversation
-- the first backfill reached, so a restarted worker goes on from there; report_backfill_since is
-- when the backfill began, where the refresh after it starts looking for changes.
ALTER TABLE results_state
    ADD COLUMN report_until timestamptz,
    ADD COLUMN report_claimed_until timestamptz,
    ADD COLUMN report_backfill_created timestamptz,
    ADD COLUMN report_backfill_id uuid,
    ADD COLUMN report_backfill_since timestamptz;
