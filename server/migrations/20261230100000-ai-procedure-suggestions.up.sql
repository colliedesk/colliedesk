-- Procedures suggested from the workspace's history (#825, docs/internals/ai.md "Suggested from
-- history"): a run groups the newest solved conversations into kinds of request and writes a
-- procedure for each, not live and with no tool. A suggestion keeps the conversations it was
-- written from, so a trial of it leaves them out, and goes live the first time only once a person
-- confirmed reading it (confirmed_at). An older image ignores the new tables and columns.
ALTER TABLE ai_procedures
    ADD COLUMN origin text NOT NULL DEFAULT 'person' CHECK (origin IN ('person', 'history')),
    ADD COLUMN run_id uuid,
    ADD COLUMN warnings jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(warnings) = 'array'),
    ADD COLUMN confirmed_at timestamptz;

ALTER TABLE ai_backtest_runs ADD COLUMN procedure_sources_left_out integer NOT NULL DEFAULT 0
    CHECK (procedure_sources_left_out >= 0);

-- One run of suggestions. kinds holds the kinds of request the model found, with the conversations
-- of each: its words come from customers' history, so they are erased after 90 days (the sweep);
-- kinds_found stays.
CREATE TABLE ai_procedure_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    state text NOT NULL
        CHECK (state IN ('queued', 'running', 'finished', 'failed', 'cancelled', 'too_few')),
    trigger text NOT NULL CHECK (trigger IN ('import', 'manual')),
    conversations integer NOT NULL DEFAULT 0 CHECK (conversations >= 0),
    conversations_read integer NOT NULL DEFAULT 0 CHECK (conversations_read >= 0),
    kinds jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(kinds) = 'array'),
    kinds_found integer NOT NULL DEFAULT 0 CHECK (kinds_found >= 0),
    written integer NOT NULL DEFAULT 0 CHECK (written >= 0),
    error_code text,
    -- What the person confirmed; null on a workspace's own key, which bills the calls.
    estimate_micro_usd bigint,
    cost_micro_usd bigint,
    requested_by_agent_id uuid,
    requested_by_token_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    UNIQUE (workspace_id, id),
    FOREIGN KEY (workspace_id, requested_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (requested_by_agent_id),
    FOREIGN KEY (workspace_id, requested_by_token_id) REFERENCES sessions(workspace_id, id)
        ON DELETE SET NULL (requested_by_token_id)
);
CREATE UNIQUE INDEX ai_procedure_runs_live ON ai_procedure_runs(workspace_id)
    WHERE state IN ('queued', 'running');
CREATE INDEX ai_procedure_runs_newest ON ai_procedure_runs(workspace_id, created_at DESC);

ALTER TABLE ai_procedures ADD CONSTRAINT ai_procedures_run_fkey
    FOREIGN KEY (workspace_id, run_id) REFERENCES ai_procedure_runs(workspace_id, id)
    ON DELETE SET NULL (run_id) NOT VALID;
ALTER TABLE ai_procedures VALIDATE CONSTRAINT ai_procedures_run_fkey;

-- The conversations a suggested procedure was written from.
CREATE TABLE ai_procedure_sources (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    procedure_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, procedure_id, conversation_id),
    FOREIGN KEY (workspace_id, procedure_id) REFERENCES ai_procedures(workspace_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id) REFERENCES conversations(workspace_id, id)
        ON DELETE CASCADE
);
CREATE INDEX ai_procedure_sources_conversation
    ON ai_procedure_sources(workspace_id, conversation_id);

ALTER TABLE ai_tasks ADD COLUMN procedure_run_id uuid;
ALTER TABLE ai_tasks ADD CONSTRAINT ai_tasks_procedure_run_fkey
    FOREIGN KEY (workspace_id, procedure_run_id) REFERENCES ai_procedure_runs(workspace_id, id)
    ON DELETE CASCADE NOT VALID;
ALTER TABLE ai_tasks VALIDATE CONSTRAINT ai_tasks_procedure_run_fkey;
CREATE INDEX ai_tasks_procedure_run ON ai_tasks(workspace_id, procedure_run_id)
    WHERE procedure_run_id IS NOT NULL;
ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge',
            'backtest_sort', 'kb_import_draft', 'procedure_kinds', 'procedure_write')) NOT VALID,
    ADD CONSTRAINT ai_tasks_procedure_run_check
        CHECK ((kind IN ('procedure_kinds', 'procedure_write')) = (procedure_run_id IS NOT NULL))
        NOT VALID;
ALTER TABLE ai_tasks VALIDATE CONSTRAINT ai_tasks_kind_check;
ALTER TABLE ai_tasks VALIDATE CONSTRAINT ai_tasks_procedure_run_check;

ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed', 'backtest_confirmed', 'lookup_server_added',
        'lookup_server_changed', 'lookup_credential_changed', 'lookup_server_removed',
        'lookup_tools_changed', 'procedure_live', 'procedure_off', 'procedure_suggestions_confirmed'
    )) NOT VALID;
ALTER TABLE ai_settings_events VALIDATE CONSTRAINT ai_settings_events_kind_check;

SELECT secure_workspace_table('ai_procedure_runs');
SELECT secure_workspace_table('ai_procedure_sources');
