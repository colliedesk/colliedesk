-- Procedures (#825, docs/internals/ai.md "Procedures"): a team writes how AI reply drafts should
-- handle each kind of request, with the read tools they may use. A procedure is versioned like a
-- saved reply; live_version is the one drafts follow, apart from the newest one being edited. A
-- draft written under a procedure records which and at what version, and AI never sends it by
-- itself. An older image ignores the new tables and columns.
CREATE TABLE ai_procedures (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    use_when text NOT NULL CHECK (char_length(use_when) BETWEEN 1 AND 300),
    steps text NOT NULL CHECK (char_length(steps) BETWEEN 1 AND 8000),
    hand_off_when text NOT NULL DEFAULT '' CHECK (char_length(hand_off_when) <= 1000),
    -- [{"server_id": "...", "tool": "..."}]: names, so a tool turned off later shows unavailable.
    tools jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(tools) = 'array' AND jsonb_array_length(tools) <= 10),
    version integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    live_version integer,
    created_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    deleted_by_agent_id uuid,
    UNIQUE (workspace_id, id),
    CHECK (deleted_at IS NULL OR live_version IS NULL),
    CHECK (live_version BETWEEN 1 AND version),
    FOREIGN KEY (workspace_id, created_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (created_by_agent_id),
    FOREIGN KEY (workspace_id, deleted_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (deleted_by_agent_id)
);
CREATE UNIQUE INDEX ai_procedures_name ON ai_procedures(workspace_id, lower(name))
    WHERE deleted_at IS NULL;
-- The daily purge finds procedures deleted more than 30 days ago in every workspace.
CREATE INDEX ai_procedures_trash ON ai_procedures(deleted_at) WHERE deleted_at IS NOT NULL;

-- Every version of a procedure, only ever added to (a live_version names one of them).
CREATE TABLE ai_procedure_versions (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    procedure_id uuid NOT NULL,
    version integer NOT NULL CHECK (version >= 1),
    kind text NOT NULL CHECK (kind IN ('create', 'edit', 'delete', 'restore', 'undelete')),
    restored_from_version integer CHECK ((kind = 'restore') = (restored_from_version IS NOT NULL)),
    name text NOT NULL,
    use_when text NOT NULL,
    steps text NOT NULL,
    hand_off_when text NOT NULL,
    tools jsonb NOT NULL CHECK (jsonb_typeof(tools) = 'array'),
    changed_by_agent_id uuid,
    -- The agent token that made the change. The label outlives the token.
    token_id uuid,
    token_label text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, procedure_id, version),
    CHECK (token_id IS NULL OR token_label IS NOT NULL),
    FOREIGN KEY (workspace_id, procedure_id)
        REFERENCES ai_procedures(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, changed_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (changed_by_agent_id),
    FOREIGN KEY (workspace_id, token_id) REFERENCES sessions(workspace_id, id)
        ON DELETE SET NULL (token_id)
);

-- What a draft asked for and what it followed. procedure_pick NULL: nothing chosen yet, or no
-- procedure is live. procedure_version set marks a draft written under a procedure for good, even
-- after the procedure is deleted. handoff_reason is the model's words, erased with the draft's
-- text; handed_off stays for the numbers.
ALTER TABLE ai_drafts
    ADD COLUMN procedure_asked text NOT NULL DEFAULT 'auto'
        CHECK (procedure_asked IN ('auto', 'person', 'none')),
    ADD COLUMN procedure_pick text CHECK (procedure_pick IN ('picked', 'none', 'failed')),
    ADD COLUMN procedure_id uuid,
    ADD COLUMN procedure_version integer,
    ADD COLUMN procedure_name text,
    ADD COLUMN handed_off boolean NOT NULL DEFAULT false,
    ADD COLUMN handoff_reason text;
ALTER TABLE ai_drafts ADD CONSTRAINT ai_drafts_procedure_fkey
    FOREIGN KEY (workspace_id, procedure_id) REFERENCES ai_procedures(workspace_id, id)
    ON DELETE SET NULL (procedure_id) NOT VALID;
ALTER TABLE ai_drafts VALIDATE CONSTRAINT ai_drafts_procedure_fkey;
CREATE INDEX ai_drafts_procedure ON ai_drafts(workspace_id, procedure_id, created_at DESC)
    WHERE procedure_id IS NOT NULL;

-- A trial of procedures over past conversations (purpose procedures): the versions it tries, and
-- per conversation the one chosen. A conversation no procedure fits ends as no_procedure.
ALTER TABLE ai_backtest_runs ADD COLUMN procedures jsonb NOT NULL DEFAULT '[]'
    CHECK (jsonb_typeof(procedures) = 'array');
ALTER TABLE ai_backtest_rows
    ADD COLUMN procedure_id uuid,
    ADD COLUMN procedure_version integer,
    ADD COLUMN handed_off boolean NOT NULL DEFAULT false;
ALTER TABLE ai_backtest_runs DROP CONSTRAINT ai_backtest_runs_purpose_check,
    ADD CONSTRAINT ai_backtest_runs_purpose_check
        CHECK (purpose IN ('backtest', 'auto_answer_gate', 'procedures')) NOT VALID;
ALTER TABLE ai_backtest_runs VALIDATE CONSTRAINT ai_backtest_runs_purpose_check;
ALTER TABLE ai_backtest_rows DROP CONSTRAINT ai_backtest_rows_state_check,
    ADD CONSTRAINT ai_backtest_rows_state_check
        CHECK (state IN ('queued', 'drafted', 'scored', 'failed', 'no_procedure')) NOT VALID,
    DROP CONSTRAINT ai_backtest_rows_check2,
    ADD CONSTRAINT ai_backtest_rows_check2
        CHECK (state IN ('queued', 'no_procedure') OR (state = 'failed' AND drafted_at IS NULL)
            OR has_missing_info IS NOT NULL) NOT VALID;
ALTER TABLE ai_backtest_rows VALIDATE CONSTRAINT ai_backtest_rows_state_check;
ALTER TABLE ai_backtest_rows VALIDATE CONSTRAINT ai_backtest_rows_check2;

ALTER TABLE ai_drafts DROP CONSTRAINT ai_drafts_auto_send_excluded_check,
    ADD CONSTRAINT ai_drafts_auto_send_excluded_check
        CHECK (auto_send_excluded IN ('no_reply_needed', 'not_email', 'looked_up', 'procedure',
            'procedure_pick_failed', 'missing_info', 'warnings', 'no_article', 'not_public',
            'not_open', 'sender_unverified', 'workspace_not_ready', 'article_not_ready'))
        NOT VALID,
    DROP CONSTRAINT ai_drafts_auto_send_stopped_reason_check,
    ADD CONSTRAINT ai_drafts_auto_send_stopped_reason_check
        CHECK (auto_send_stopped_reason IN ('stopped', 'used_or_discarded', 'agent_replied',
            'customer_wrote', 'switched_off', 'gate_closed', 'workspace_not_ready', 'not_open',
            'sender_unaligned', 'not_public', 'trial_limit', 'send_failed',
            'synced_from_freshdesk', 'looked_up', 'procedure', 'procedure_pick_failed'))
        NOT VALID;
ALTER TABLE ai_drafts VALIDATE CONSTRAINT ai_drafts_auto_send_excluded_check;
ALTER TABLE ai_drafts VALIDATE CONSTRAINT ai_drafts_auto_send_stopped_reason_check;

ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed', 'backtest_confirmed', 'lookup_server_added',
        'lookup_server_changed', 'lookup_credential_changed', 'lookup_server_removed',
        'lookup_tools_changed', 'procedure_live', 'procedure_off'
    )) NOT VALID;
ALTER TABLE ai_settings_events VALIDATE CONSTRAINT ai_settings_events_kind_check;

SELECT secure_workspace_table('ai_procedures');
SELECT secure_workspace_table('ai_procedure_versions');
