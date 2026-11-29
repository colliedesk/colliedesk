-- Live state is not customer content: the messages and conversations stay in their tables. A
-- reply that fell back keeps its email delivery; only the note of why goes.
ALTER TABLE contact_merges DROP CONSTRAINT contact_merges_channel_fkey,
    DROP COLUMN merged_by_channel_id;
ALTER TABLE channel_outbox DROP CONSTRAINT channel_outbox_fallback_reason,
    DROP COLUMN fallback_reason, DROP COLUMN fallback_from;
DROP TABLE live_chat_agents;
DROP TABLE live_chat_visitors;
DROP TABLE live_chats;
ALTER TABLE help_chat_channels DROP COLUMN live;
