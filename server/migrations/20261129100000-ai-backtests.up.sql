-- AI backtests (#99, docs/internals/ai.md "Backtests"): reply drafts written again for resolved
-- conversations as of the moment their first agent reply was sent, and scored against that reply by
-- a second model. A run is one sample; each row is one replayed conversation. Nothing here reaches
-- the inbox, ai_drafts or Results: a backtest only measures.

CREATE TABLE ai_backtest_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    -- queued and running hold the workspace's one live run; not_enough_replies ends a run whose
    -- sample was too small to score.
    state text NOT NULL
        CHECK (state IN ('queued', 'running', 'finished', 'failed', 'cancelled',
            'not_enough_replies')),
    error_code text CHECK (error_code ~ '^[a-z_]{1,60}$'),
    trigger text NOT NULL CHECK (trigger IN ('import', 'manual')),
    -- as_of_reply: the knowledge base as it stood when the reply was sent (articles edited since
    -- are left out); current: today's knowledge base. Past conversations are always as of the
    -- reply.
    knowledge text NOT NULL CHECK (knowledge IN ('as_of_reply', 'current')),
    -- What was asked, what the sample holds, and the counts behind it: resolved or closed
    -- conversations (considered) and those of them with an agent reply after a customer message
    -- (eligible).
    requested_size integer NOT NULL CHECK (requested_size BETWEEN 1 AND 1000),
    sample_size integer NOT NULL CHECK (sample_size BETWEEN 0 AND 1000),
    considered integer NOT NULL CHECK (considered >= 0),
    eligible integer NOT NULL CHECK (eligible >= 0),
    -- Published articles a replay could not read because they were edited after its reply.
    kb_edited_after integer NOT NULL DEFAULT 0 CHECK (kb_edited_after >= 0),
    -- The model that writes the drafts and the one that grades them, copied: a run keeps its own
    -- recipients whatever the AI settings become. source server is the server's provider (never a
    -- row of ai_providers); a provider deleted meanwhile leaves the id NULL and the run stops.
    draft_source text NOT NULL CHECK (draft_source IN ('server', 'provider')),
    draft_provider_id uuid,
    draft_provider_label text NOT NULL CHECK (char_length(draft_provider_label) BETWEEN 1 AND 200),
    draft_model text NOT NULL CHECK (char_length(draft_model) BETWEEN 1 AND 200),
    draft_effort text NOT NULL CHECK (draft_effort IN ('low', 'medium', 'high')),
    judge_source text NOT NULL CHECK (judge_source IN ('server', 'provider')),
    judge_provider_id uuid,
    judge_provider_label text NOT NULL CHECK (char_length(judge_provider_label) BETWEEN 1 AND 200),
    judge_model text NOT NULL CHECK (char_length(judge_model) BETWEEN 1 AND 200),
    -- The version of the grading prompt, so a changed way of grading never mixes with older runs.
    grader_version text NOT NULL CHECK (grader_version ~ '^[a-z0-9_.-]{1,40}$'),
    -- The cost shown when the run was confirmed (NULL: the provider bills the workspace and no
    -- price is known) and what its calls cost, summed when it ended.
    estimate_micro_usd bigint CHECK (estimate_micro_usd >= 0),
    cost_micro_usd bigint CHECK (cost_micro_usd >= 0),
    requested_by_agent_id uuid,
    requested_by_token_id uuid,
    -- Who stopped it (NULL: it was not stopped by a person), for the report's "Stopped by" line.
    cancelled_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    -- When the email saying it ended was claimed for the person who started it (once, never again).
    email_sent_at timestamptz,
    UNIQUE (workspace_id, id),
    CONSTRAINT ai_backtest_runs_ended
        CHECK ((state IN ('queued', 'running')) = (finished_at IS NULL)),
    CHECK (state NOT IN ('failed', 'not_enough_replies') OR error_code IS NOT NULL),
    FOREIGN KEY (workspace_id, draft_provider_id)
        REFERENCES ai_providers(workspace_id, id) ON DELETE SET NULL (draft_provider_id),
    FOREIGN KEY (workspace_id, judge_provider_id)
        REFERENCES ai_providers(workspace_id, id) ON DELETE SET NULL (judge_provider_id),
    FOREIGN KEY (workspace_id, requested_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (requested_by_agent_id),
    FOREIGN KEY (workspace_id, cancelled_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (cancelled_by_agent_id)
);
-- One live run per workspace: a second start is refused (409 backtest_running).
CREATE UNIQUE INDEX ai_backtest_runs_live ON ai_backtest_runs(workspace_id)
    WHERE state IN ('queued', 'running');
CREATE INDEX ai_backtest_runs_workspace ON ai_backtest_runs(workspace_id, created_at DESC, id DESC);

-- One replayed conversation. Its row goes with the conversation (an import undone takes it): the
-- report counts the rows a run lost (sample_size minus its rows). The agent's real reply is read
-- from its message, never copied; the draft's text goes 90 days after the run ended, its numbers
-- stay.
CREATE TABLE ai_backtest_rows (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    position integer NOT NULL CHECK (position >= 1),
    -- The first agent reply and when it was sent: nothing written at or after replay_at is read.
    reply_message_id uuid NOT NULL,
    replay_at timestamptz NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'drafted', 'scored', 'failed')),
    error_code text CHECK (error_code ~ '^[a-z_]{1,60}$'),
    draft_text text,
    missing_info text,
    reply_needed boolean,
    warnings jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(warnings) = 'array'),
    source_count integer NOT NULL DEFAULT 0 CHECK (source_count >= 0),
    draft_model text,
    score text CHECK (score IN ('close', 'partly', 'off')),
    cause text
        CHECK (cause IN ('needed_image', 'needed_lookup', 'needed_fix_status', 'missing_knowledge',
            'other')),
    reason text CHECK (char_length(reason) <= 2000),
    -- Word similarity of the draft to the real reply (the measure of a draft sent unchanged).
    similarity numeric(4, 3) CHECK (similarity BETWEEN 0 AND 1),
    -- What this row's calls cost on the server's provider, and what a provider that reports its own
    -- cost said (OpenRouter's credits), summed when the row was scored.
    cost_micro_usd bigint CHECK (cost_micro_usd >= 0),
    provider_cost numeric,
    -- What made the draft one a person could have sent as it was, kept when its texts are erased
    -- (the AI auto-answer gate, #281, reads them): whether it asked for missing information (NULL
    -- until drafted) and how many warnings it had.
    has_missing_info boolean,
    warning_count integer NOT NULL DEFAULT 0 CHECK (warning_count >= 0),
    -- The draft call alone (not its grade, not the queue): how long it took and what it cost on the
    -- server's provider, from its usage row, written with the draft.
    draft_latency_ms integer CHECK (draft_latency_ms >= 0),
    draft_cost_micro_usd bigint CHECK (draft_cost_micro_usd >= 0),
    -- What the draft model's provider itself said the draft cost, in its own unit (OpenRouter:
    -- credits), so a run on a workspace's own key still shows a cost a draft.
    draft_provider_cost numeric CHECK (draft_provider_cost >= 0),
    drafted_at timestamptz,
    scored_at timestamptz,
    text_cleared_at timestamptz,
    PRIMARY KEY (workspace_id, run_id, conversation_id),
    UNIQUE (workspace_id, run_id, position),
    CHECK (state <> 'failed' OR error_code IS NOT NULL),
    CHECK (state <> 'scored' OR score IS NOT NULL),
    CHECK ((state = 'queued') OR (state = 'failed' AND drafted_at IS NULL)
        OR has_missing_info IS NOT NULL),
    FOREIGN KEY (workspace_id, run_id)
        REFERENCES ai_backtest_runs(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, reply_message_id)
        REFERENCES messages(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ai_backtest_rows_conversation ON ai_backtest_rows(workspace_id, conversation_id);
CREATE INDEX ai_backtest_rows_reply ON ai_backtest_rows(workspace_id, reply_message_id);

-- The articles and past conversations a draft cited (from the ids the prompt offered, like
-- ai_draft_sources). Titles are read from their rows, never stored.
CREATE TABLE ai_backtest_sources (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    position integer NOT NULL CHECK (position >= 1),
    kb_article_id uuid,
    kb_locale text,
    source_conversation_id uuid,
    PRIMARY KEY (workspace_id, run_id, conversation_id, position),
    CHECK ((kb_article_id IS NULL) <> (source_conversation_id IS NULL)),
    CHECK (kb_locale IS NULL OR kb_article_id IS NOT NULL),
    FOREIGN KEY (workspace_id, run_id, conversation_id)
        REFERENCES ai_backtest_rows(workspace_id, run_id, conversation_id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, kb_article_id)
        REFERENCES kb_articles(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, source_conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ai_backtest_sources_article ON ai_backtest_sources(workspace_id, kb_article_id)
    WHERE kb_article_id IS NOT NULL;
CREATE INDEX ai_backtest_sources_conversation ON ai_backtest_sources(workspace_id,
    source_conversation_id)
    WHERE source_conversation_id IS NOT NULL;

SELECT secure_workspace_table('ai_backtest_runs');
SELECT secure_workspace_table('ai_backtest_rows');
SELECT secure_workspace_table('ai_backtest_sources');

-- A backtest's calls run as tasks of the AI queue, one at a time per run: a draft, then its grade.
ALTER TABLE ai_tasks ADD COLUMN backtest_run_id uuid;
ALTER TABLE ai_tasks ADD FOREIGN KEY (workspace_id, backtest_run_id)
    REFERENCES ai_backtest_runs(workspace_id, id) ON DELETE CASCADE;
CREATE INDEX ai_tasks_backtest ON ai_tasks(workspace_id, backtest_run_id)
    WHERE backtest_run_id IS NOT NULL;
ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge')),
    ADD CONSTRAINT ai_tasks_backtest_check
        CHECK ((kind IN ('backtest_draft', 'backtest_judge')) = (backtest_run_id IS NOT NULL));
ALTER TABLE ai_usage DROP CONSTRAINT ai_usage_feature_check,
    ADD CONSTRAINT ai_usage_feature_check
        CHECK (feature IN ('check', 'triage', 'draft', 'chat', 'intake', 'backtest'));

-- Confirming a run is the admin's consent to send its sample to the providers it names.
ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed', 'backtest_confirmed'
    ));

-- When a conversation's newest public message was written: a replay reads a past conversation only
-- when all of its text came before the reply being replayed. NULL for articles.
ALTER TABLE ai_retrieval_docs ADD COLUMN source_last_at timestamptz;
UPDATE ai_retrieval_docs d SET source_last_at = (
    SELECT max(m.created_at) FROM messages m
    WHERE m.workspace_id = d.workspace_id AND m.conversation_id = d.conversation_id
        AND m.kind IN ('incoming', 'outgoing'))
WHERE d.conversation_id IS NOT NULL;