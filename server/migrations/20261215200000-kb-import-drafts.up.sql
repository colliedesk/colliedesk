-- Drafts after an import (#349, docs/internals/knowledge-base.md "Drafts after an import"). A full
-- Freshdesk or Help Scout import that finished queues one offer (kb_import_drafts) and a row in
-- kb_gap_pending (kind import_finished, source the offer): the gaps worker files the import's
-- conversations resolved or closed in the 90 days before it finished as recurring topics, with no
-- AI, and keeps the 10 topics the most people asked that no published article covers
-- (kb_import_draft_topics). A person or agent reads the cost and starts it: each topic becomes one
-- task of the AI queue (kind kb_import_draft) that drafts its article, never published.
--
-- An offer goes with its import (undo) or its workspace; its topics with the offer or their gap;
-- the articles it drafted stay. A topic row is kept after it is drafted so that no later import
-- offers the same gap again. An older image ignores the tables and the new kinds.

CREATE TABLE kb_import_drafts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    -- The import's ledger source: freshdesk:… or helpscout:….
    source text NOT NULL CHECK (char_length(source) BETWEEN 1 AND 200),
    import_finished_at timestamptz NOT NULL,
    status text NOT NULL DEFAULT 'waiting'
        CHECK (status IN ('waiting', 'too_few', 'ready', 'running', 'done', 'stopped')),
    stop_reason text CHECK (stop_reason IN ('stopped', 'ai_allowance_reached')),
    conversations_read integer NOT NULL DEFAULT 0 CHECK (conversations_read >= 0),
    collection_id uuid,
    -- The estimate the start was confirmed with (NULL: the workspace's own provider bills it).
    cost_micro_usd bigint CHECK (cost_micro_usd >= 0),
    hidden_at timestamptz,
    started_by_agent_id uuid,
    started_by_token_id uuid,
    -- How many topics the last start chose, and who stopped it (NULL: nobody, or the server when
    -- the included AI ran out).
    chosen integer NOT NULL DEFAULT 0 CHECK (chosen BETWEEN 0 AND 10),
    -- How many of those ended (drafted, skipped or failed).
    ended integer NOT NULL DEFAULT 0 CHECK (ended BETWEEN 0 AND chosen),
    stopped_by_agent_id uuid,
    started_at timestamptz,
    finished_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, id),
    CHECK ((status = 'stopped') = (stop_reason IS NOT NULL)),
    FOREIGN KEY (workspace_id, collection_id)
        REFERENCES kb_collections(workspace_id, id) ON DELETE SET NULL (collection_id),
    FOREIGN KEY (workspace_id, started_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (started_by_agent_id),
    FOREIGN KEY (workspace_id, stopped_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (stopped_by_agent_id)
);
CREATE INDEX kb_import_drafts_workspace_idx ON kb_import_drafts(workspace_id, created_at DESC);
-- One offer of a source waits for its topics at a time: a run again moves its finish.
CREATE UNIQUE INDEX kb_import_drafts_waiting_idx ON kb_import_drafts(workspace_id, source)
    WHERE status = 'waiting';

CREATE TABLE kb_import_draft_topics (
    workspace_id uuid NOT NULL,
    run_id uuid NOT NULL,
    gap_id uuid NOT NULL,
    rank integer NOT NULL CHECK (rank BETWEEN 1 AND 10),
    conversations integer NOT NULL CHECK (conversations >= 0),
    askers integer NOT NULL CHECK (askers >= 0),
    status text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'queued', 'drafted', 'skipped_covered', 'skipped_closed',
            'failed')),
    ai_task_id uuid,
    kb_article_id uuid,
    error_code text CHECK (error_code ~ '^[a-z_]{1,60}$'),
    PRIMARY KEY (workspace_id, run_id, gap_id),
    UNIQUE (workspace_id, run_id, rank),
    CHECK (status <> 'failed' OR error_code IS NOT NULL),
    FOREIGN KEY (workspace_id, run_id)
        REFERENCES kb_import_drafts(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, gap_id) REFERENCES kb_gaps(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, ai_task_id)
        REFERENCES ai_tasks(workspace_id, id) ON DELETE SET NULL (ai_task_id),
    FOREIGN KEY (workspace_id, kb_article_id)
        REFERENCES kb_articles(workspace_id, id) ON DELETE SET NULL (kb_article_id)
);
CREATE INDEX kb_import_draft_topics_gap_idx ON kb_import_draft_topics(workspace_id, gap_id);
CREATE INDEX kb_import_draft_topics_task_idx ON kb_import_draft_topics(workspace_id, ai_task_id)
    WHERE ai_task_id IS NOT NULL;

SELECT secure_workspace_table('kb_import_drafts');
SELECT secure_workspace_table('kb_import_draft_topics');

-- The gaps worker reads an offer's topics from its queue.
ALTER TABLE kb_gap_pending DROP CONSTRAINT kb_gap_pending_kind_check,
    ADD CONSTRAINT kb_gap_pending_kind_check
        CHECK (kind IN ('search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered',
            'article_published', 'draft_missing_info', 'auto_answer_handoff', 'import_finished'));

-- A topic's draft is a task of the AI queue, on the reply-draft model; it goes with its offer.
ALTER TABLE ai_tasks ADD COLUMN kb_import_draft_id uuid;
ALTER TABLE ai_tasks ADD FOREIGN KEY (workspace_id, kb_import_draft_id)
    REFERENCES kb_import_drafts(workspace_id, id) ON DELETE CASCADE;
CREATE INDEX ai_tasks_kb_import_draft ON ai_tasks(workspace_id, kb_import_draft_id)
    WHERE kb_import_draft_id IS NOT NULL;
ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge',
            'backtest_sort', 'kb_import_draft')),
    ADD CONSTRAINT ai_tasks_kb_import_draft_check
        CHECK ((kind = 'kb_import_draft') = (kb_import_draft_id IS NOT NULL));
