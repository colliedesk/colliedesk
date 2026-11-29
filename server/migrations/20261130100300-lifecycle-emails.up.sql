-- The trial email sequence of a cloud sign-up (#242, docs/internals/lifecycle-emails.md): one row
-- per email and workspace, so each goes out at most once. A pass claims a row before it sends and
-- settles it afterwards; a claim whose send failed for a passing reason is deleted and tried
-- again. E3 is only ever drafted: an operator sends or discards it. subject and body are kept for
-- a draft only. agent_id is the person it went to.
CREATE TABLE lifecycle_emails (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    email_key text NOT NULL CHECK (email_key IN (
        'E0', 'E1', 'E2', 'E3', 'E4', 'E5', 'E6', 'E7', 'E8', 'E9', 'P1', 'P3', 'P7', 'paid_d14'
    )),
    status text NOT NULL CHECK (status IN ('claimed', 'sent', 'rejected', 'drafted', 'discarded')),
    agent_id uuid,
    subject text,
    body text,
    created_at timestamptz NOT NULL,
    sent_at timestamptz,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, email_key),
    FOREIGN KEY (workspace_id, agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (agent_id)
);
-- At most one email a day looks at the latest one a workspace was sent.
CREATE INDEX lifecycle_emails_sent ON lifecycle_emails (workspace_id, sent_at DESC);

SELECT secure_workspace_table('lifecycle_emails');

-- A workspace whose automatic trial emails wait: its team replied (Chinh answers by hand), or an
-- operator paused them. Nothing is sent before paused_until.
CREATE TABLE lifecycle_pauses (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    paused_until timestamptz NOT NULL,
    reason text NOT NULL CHECK (reason IN ('reply', 'operator')),
    created_at timestamptz NOT NULL
);

SELECT secure_workspace_table('lifecycle_pauses');

-- Only workspaces that signed up from this moment on enter the sequence and the setup step funnel
-- events, so an upgrade sends no email in the middle of a trial and no event for an old step. The
-- setting lifecycle.since replaces the moment when an operator sets it (earlier or later).
CREATE TABLE lifecycle_start (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    since timestamptz NOT NULL
);
INSERT INTO lifecycle_start (since) VALUES (now());

SELECT secure_server_table('lifecycle_start');

-- A person who turned the trial emails off gets only the notice two days before the trial ends.
ALTER TABLE agents ADD COLUMN trial_emails_off boolean NOT NULL DEFAULT false;
