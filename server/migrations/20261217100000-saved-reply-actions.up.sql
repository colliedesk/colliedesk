-- Macros (#117): a saved reply may carry actions, what applying it changes on a
-- conversation (status, priority, assignee, tags added and removed), and every application
-- is a row its undo works from.
--
-- actions holds the parts it sets, by id: {"status": ..., "priority": ..., "assignee":
-- "me" | "nobody" | {"agent_id": ...}, "add_tag_ids": [...], "remove_tag_ids": [...]};
-- '{}' is a plain saved reply, so every reply and version stored before reads as one.
-- Versions keep the actions they had, so restoring a version restores them too. Older
-- images ignore the new columns and the new table.
ALTER TABLE saved_replies ADD COLUMN actions jsonb NOT NULL DEFAULT '{}'
    CHECK (jsonb_typeof(actions) = 'object' AND octet_length(actions::text) <= 8192);
ALTER TABLE saved_reply_versions ADD COLUMN actions jsonb NOT NULL DEFAULT '{}'
    CHECK (jsonb_typeof(actions) = 'object' AND octet_length(actions::text) <= 8192);

-- One saved reply applied to one conversation: who applied it and through which token, the
-- reply it sent with it, the conversation's values before, what it changed (with names, as
-- they were) and what it skipped. undone_at, undone_by_agent_id and kept record its undo:
-- kept is what someone changed since, which the undo left. The undo works from before and
-- applied, so applying is never a one-way door.
CREATE TABLE saved_reply_applications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id uuid NOT NULL,
    -- NULL once the reply was purged from the trash; its title stays.
    saved_reply_id uuid,
    saved_reply_title text NOT NULL CHECK (char_length(saved_reply_title) BETWEEN 1 AND 200),
    -- The saved reply's text filled in for the conversation.
    reply_text text NOT NULL,
    message_id uuid,
    applied_by_agent_id uuid,
    token_id uuid,
    token_label text,
    -- {"status", "priority", "assignee_id", "tag_ids"} of the conversation before.
    before jsonb NOT NULL CHECK (jsonb_typeof(before) = 'object'),
    applied jsonb NOT NULL CHECK (jsonb_typeof(applied) = 'object'),
    skipped jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(skipped) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    undone_at timestamptz,
    undone_by_agent_id uuid,
    kept jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(kept) = 'array'),
    UNIQUE (workspace_id, id),
    CHECK ((token_id IS NULL) OR (token_label IS NOT NULL)),
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, saved_reply_id)
        REFERENCES saved_replies(workspace_id, id) ON DELETE SET NULL (saved_reply_id),
    FOREIGN KEY (workspace_id, message_id)
        REFERENCES messages(workspace_id, id) ON DELETE SET NULL (message_id),
    FOREIGN KEY (workspace_id, applied_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (applied_by_agent_id),
    FOREIGN KEY (workspace_id, token_id)
        REFERENCES sessions(workspace_id, id) ON DELETE SET NULL (token_id),
    FOREIGN KEY (workspace_id, undone_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (undone_by_agent_id)
);
CREATE INDEX saved_reply_applications_conversation
    ON saved_reply_applications(workspace_id, conversation_id, created_at DESC);
CREATE INDEX saved_reply_applications_reply
    ON saved_reply_applications(workspace_id, saved_reply_id) WHERE saved_reply_id IS NOT NULL;
CREATE INDEX saved_reply_applications_message
    ON saved_reply_applications(workspace_id, message_id) WHERE message_id IS NOT NULL;

SELECT secure_workspace_table('saved_reply_applications');
