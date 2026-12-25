-- Mail to the knowledge base address is capped per member and per workspace in a sliding hour
-- (kb_email.max_per_sender_per_hour, kb_email.max_per_workspace_per_hour). kb_email_articles
-- counts the mail that made a draft; it now names the member it was proven to come from, since
-- the draft's author can be changed afterwards. Rows from before name no member: they are older
-- than an hour.
--
-- kb_email_drops lists mail dropped over a cap, one row per reason, member and hour (UTC), so a
-- loop adds one row an hour, not one per mail. The email settings show the last 7 days; rows
-- older than 30 days are deleted when a new drop is written.
--
-- An older image ignores the column and the table; rolling back drops them.

ALTER TABLE kb_email_articles ADD COLUMN sender_agent_id uuid,
    ADD FOREIGN KEY (workspace_id, sender_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (sender_agent_id);
CREATE INDEX kb_email_articles_recent_idx ON kb_email_articles(workspace_id, created_at);
CREATE INDEX kb_email_articles_sender_idx
    ON kb_email_articles(workspace_id, sender_agent_id, created_at);

CREATE TABLE kb_email_drops (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    reason text NOT NULL CHECK (reason IN ('sender_hourly_cap', 'workspace_hourly_cap')),
    sender_agent_id uuid,
    -- The hour the mail was dropped in, truncated in UTC.
    hour timestamptz NOT NULL,
    -- The cap of the reason when the last of these mails was dropped.
    "limit" integer NOT NULL CHECK ("limit" > 0),
    count integer NOT NULL CHECK (count > 0),
    first_at timestamptz NOT NULL,
    last_at timestamptz NOT NULL,
    -- Every drop names its member. Rows whose member is gone keep apart (NULLs are distinct), so
    -- removing members never collides here.
    UNIQUE (workspace_id, reason, sender_agent_id, hour),
    FOREIGN KEY (workspace_id, sender_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (sender_agent_id)
);
CREATE INDEX kb_email_drops_recent_idx ON kb_email_drops(workspace_id, last_at DESC);

SELECT secure_workspace_table('kb_email_drops');
