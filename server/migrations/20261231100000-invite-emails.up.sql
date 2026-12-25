-- Invite emails (#444, docs/internals/auth.md "Invite links"): Colliedesk emails each invited
-- person their link. An invite may now have several working links (a resend never kills the one
-- already in a mailbox), so their hashes live in invite_link_tokens; a link made before this
-- migration still works by pairing_links.token_hash until its expiry. An older image ignores the
-- new tables and column, but the links a new server made sign no one in there: invite again.
ALTER TABLE pairing_links ADD COLUMN opened_at timestamptz;

-- Every link of an invite, as a hash. Each has its own expiry, never extended.
CREATE TABLE invite_link_tokens (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    link_id uuid NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, link_id, token_hash),
    FOREIGN KEY (workspace_id, link_id)
        REFERENCES pairing_links(workspace_id, id) ON DELETE CASCADE
);

-- One row is one email of an invite. It holds no token: the sender makes it when it sends.
CREATE TABLE invite_emails (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    link_id uuid NOT NULL,
    email text NOT NULL,
    status text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'sending', 'sent', 'failed', 'cancelled')),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz,
    sent_at timestamptz,
    error_code text CHECK (error_code IN ('refused', 'gave_up', 'inviter_changed')),
    created_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (workspace_id, link_id)
        REFERENCES pairing_links(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, created_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (created_by_agent_id)
);
CREATE INDEX invite_emails_due ON invite_emails(next_attempt_at)
    WHERE status IN ('queued', 'sending');
CREATE INDEX invite_emails_link ON invite_emails(workspace_id, link_id, created_at DESC);
CREATE INDEX invite_emails_address ON invite_emails(email, created_at);
CREATE INDEX invite_emails_workspace ON invite_emails(workspace_id, created_at);

SELECT secure_workspace_table('invite_link_tokens');
SELECT secure_workspace_table('invite_emails');
