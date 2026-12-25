-- Live chat (docs/internals/live-chat.md): a help chat channel may answer live. After Talk to a
-- person the visitor chats with whoever of the team is around, and a reply goes into the open chat
-- while the visitor is there, else by email (a fallback carrier). The durable part of a live chat
-- is live_chats; who is here and typing is presence, true for seconds, so those tables are
-- UNLOGGED like conversation_presence: a crash empties them and the next poll refills them.

ALTER TABLE help_chat_channels ADD COLUMN live boolean NOT NULL DEFAULT false;

-- One per chat session that asked for a person on a live channel.
CREATE TABLE live_chats (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    session_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    -- The hand-off's message: the visitor's chat shows what follows it.
    handoff_message_id uuid,
    requested_at timestamptz NOT NULL,
    -- waiting: someone of the team was around; email: nobody was, replies go by email.
    started_as text NOT NULL CHECK (started_as IN ('waiting', 'email')),
    -- The first team reply delivered in the chat, and who wrote it.
    answered_at timestamptz,
    answered_by_agent_id uuid,
    ended_at timestamptz,
    ended_by text CHECK (ended_by IN ('visitor', 'expired')),
    PRIMARY KEY (workspace_id, session_id),
    FOREIGN KEY (workspace_id, session_id)
        REFERENCES ai_chat_sessions(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, channel_id)
        REFERENCES channels(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, handoff_message_id)
        REFERENCES messages(workspace_id, id) ON DELETE SET NULL (handoff_message_id),
    FOREIGN KEY (workspace_id, answered_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (answered_by_agent_id),
    CHECK ((ended_at IS NULL) = (ended_by IS NULL)),
    CHECK ((answered_at IS NULL) OR (answered_at >= requested_at))
);
CREATE INDEX live_chats_conversation ON live_chats(workspace_id, conversation_id);
CREATE INDEX live_chats_active ON live_chats(workspace_id, requested_at DESC)
    WHERE ended_at IS NULL;
CREATE INDEX live_chats_answered ON live_chats(workspace_id, requested_at)
    WHERE answered_at IS NOT NULL;
SELECT secure_workspace_table('live_chats');

-- The visitor's open chat: when it was last seen, typing, and the newest team reply it showed.
CREATE UNLOGGED TABLE live_chat_visitors (
    workspace_id uuid NOT NULL,
    session_id uuid NOT NULL,
    seen_at timestamptz NOT NULL,
    typing_at timestamptz,
    seen_through timestamptz,
    PRIMARY KEY (workspace_id, session_id),
    FOREIGN KEY (workspace_id, session_id)
        REFERENCES live_chats(workspace_id, session_id) ON DELETE CASCADE
);
SELECT secure_workspace_table('live_chat_visitors');

-- The app tabs and agent tokens waiting for live chats: someone of the team is around.
CREATE UNLOGGED TABLE live_chat_agents (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    auth_session_id uuid NOT NULL,
    client_id text NOT NULL CHECK (char_length(client_id) BETWEEN 1 AND 64),
    seen_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, auth_session_id, client_id),
    FOREIGN KEY (workspace_id, auth_session_id)
        REFERENCES sessions(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX live_chat_agents_seen ON live_chat_agents(workspace_id, seen_at);
SELECT secure_workspace_table('live_chat_agents');

-- A reply a fallback type (help chat) could not deliver itself leaves by its carrier (email): the
-- type it fell back from and why, for the people reading the delivery.
ALTER TABLE channel_outbox
    ADD COLUMN fallback_from text CHECK (char_length(fallback_from) <= 40),
    ADD COLUMN fallback_reason text CHECK (char_length(fallback_reason) <= 40),
    ADD CONSTRAINT channel_outbox_fallback_reason
        CHECK ((fallback_from IS NULL) = (fallback_reason IS NULL));

-- A help chat visitor who gives an address another contact has is merged into that contact by the
-- channel itself (undone like any merge); the merge says which channel did it.
ALTER TABLE contact_merges ADD COLUMN merged_by_channel_id uuid,
    ADD CONSTRAINT contact_merges_channel_fkey FOREIGN KEY (workspace_id, merged_by_channel_id)
        REFERENCES channels(workspace_id, id) ON DELETE SET NULL (merged_by_channel_id);
