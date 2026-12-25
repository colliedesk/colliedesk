-- "In your history" of the Results page (issue #350, docs/internals/results.md "In your history"):
-- a third kind of snapshot, what the import's topics read kept, what only the team knows about its
-- history, the emails of this view, and whether the operator was told about a paid subscription.
-- Older images ignore the new tables and columns.
ALTER TABLE results_snapshots DROP CONSTRAINT results_snapshots_kind_check,
    ADD CONSTRAINT results_snapshots_kind_check CHECK (kind IN ('baseline', 'current', 'history'));

-- The worker's lease and what the history counts were computed from.
ALTER TABLE results_state ADD COLUMN history_claimed_until timestamptz,
    ADD COLUMN history_inputs jsonb NOT NULL DEFAULT '{}'::jsonb;

-- The last time the topics of one import source were read: the window the counts are of.
CREATE TABLE kb_import_reads (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    source text NOT NULL CHECK (char_length(source) BETWEEN 1 AND 200),
    window_from timestamptz NOT NULL,
    window_to timestamptz NOT NULL,
    conversations integer NOT NULL CHECK (conversations >= 0),
    read_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, source)
);

-- The tickets of an import whose subject a published article's title already answers.
CREATE TABLE kb_import_answered (
    workspace_id uuid NOT NULL,
    source text NOT NULL CHECK (char_length(source) BETWEEN 1 AND 200),
    conversation_id uuid NOT NULL,
    kb_article_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, source, conversation_id),
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, kb_article_id)
        REFERENCES kb_articles(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX kb_import_answered_article_idx ON kb_import_answered(workspace_id, kb_article_id);
CREATE INDEX kb_import_answered_conversation_idx
    ON kb_import_answered(workspace_id, conversation_id);

CREATE TABLE results_history_settings (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    minutes_per_reply numeric(5,1) CHECK (minutes_per_reply > 0 AND minutes_per_reply <= 480),
    old_desk_renews_on date,
    old_desk_cancelled_at timestamptz,
    skipped_steps text[] NOT NULL DEFAULT '{}'
        CHECK (skipped_steps <@ ARRAY['answers', 'invite', 'domain', 'cancel']),
    updated_by_agent_id uuid,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- One email of a kind per person and key (the source, the renewal date, the end of the period).
CREATE TABLE results_history_emails (
    workspace_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    kind text NOT NULL
        CHECK (kind IN ('history_ready', 'old_desk_renewal', 'plan_renewal')),
    key text NOT NULL CHECK (char_length(key) BETWEEN 1 AND 200),
    status text NOT NULL CHECK (status IN ('claimed', 'sent', 'rejected')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, agent_id, kind, key),
    FOREIGN KEY (workspace_id, agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE CASCADE
);

-- The operator is told about each new paid subscription once; the ones already paying are not new.
-- first_active_at is when it started to pay: an old one is never told as new.
ALTER TABLE workspace_billing ADD COLUMN operator_told_at timestamptz,
    ADD COLUMN first_active_at timestamptz;
UPDATE workspace_billing SET operator_told_at = now()
WHERE status NOT IN ('trialing', 'incomplete');

SELECT secure_workspace_table('kb_import_reads');
SELECT secure_workspace_table('kb_import_answered');
SELECT secure_workspace_table('results_history_settings');
SELECT secure_workspace_table('results_history_emails');
