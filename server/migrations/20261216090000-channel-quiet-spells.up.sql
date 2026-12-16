-- A quiet mailbox (docs/user/email-channel.md "When no email arrives"): an email channel that got
-- mail on at least 5 of 7 days and then none for 24 hours. A spell is keyed by the time of the
-- last email before the silence, so the next email ends it without a write: the channel is quiet
-- only while that time is still its last email. Each admin is emailed once per spell; a claim is
-- written before the email goes out, so two servers never send it twice, and a send that failed
-- for a passing reason deletes its claim so the next pass tries again. The tables hold agent ids,
-- not addresses.
CREATE TABLE channel_quiet_spells (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    channel_id uuid NOT NULL,
    since timestamptz NOT NULL,
    detected_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, channel_id, since),
    FOREIGN KEY (workspace_id, channel_id) REFERENCES channels(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE channel_quiet_emails (
    workspace_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    since timestamptz NOT NULL,
    agent_id uuid NOT NULL,
    status text NOT NULL CHECK (status IN ('claimed', 'sent', 'rejected')),
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, channel_id, since, agent_id),
    FOREIGN KEY (workspace_id, channel_id, since)
        REFERENCES channel_quiet_spells(workspace_id, channel_id, since) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents(workspace_id, id) ON DELETE CASCADE
);

SELECT secure_workspace_table('channel_quiet_spells');
SELECT secure_workspace_table('channel_quiet_emails');
