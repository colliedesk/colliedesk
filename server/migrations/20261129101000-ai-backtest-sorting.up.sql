-- The sorting pass of an AI backtest (#99, docs/internals/ai.md "Backtests"): the latest
-- conversations of the inbox, with a reply or not, each sorted once by the draft model from its
-- subject and first customer message: automated mail, or what a person needed (code change, lookup,
-- knowledge, operation), and its ticket type from the workspace's own list, compared with the type
-- the team set.

-- sort_size: how many conversations the run sorts (NULL: a run with no sorting step, as before this
-- migration); sort_considered: the conversations it could pick from; sort_marked_spam: those the
-- team marked spam in the same span, left out and counted apart; sort_types: the workspace's ticket
-- types the model picks from, copied when the run started.
ALTER TABLE ai_backtest_runs
    ADD COLUMN sort_size integer CHECK (sort_size BETWEEN 0 AND 1000),
    ADD COLUMN sort_considered integer CHECK (sort_considered >= 0),
    ADD COLUMN sort_marked_spam integer CHECK (sort_marked_spam >= 0),
    ADD COLUMN sort_types text[] NOT NULL DEFAULT '{}' CHECK (cardinality(sort_types) <= 50),
    ADD
        CHECK ((sort_size IS NULL) = (sort_considered IS NULL)
            AND (sort_size IS NULL) = (sort_marked_spam IS NULL));

-- One sorted conversation. It goes with its conversation (an import undone); the reason goes 90
-- days after the run ended, what it was sorted as stays.
CREATE TABLE ai_backtest_sorted (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    position integer NOT NULL CHECK (position >= 1),
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'sorted', 'failed')),
    error_code text CHECK (error_code ~ '^[a-z_]{1,60}$'),
    automated boolean,
    need text CHECK (need IN ('code_change', 'lookup', 'knowledge', 'operation')),
    -- The type the team set when the run started (NULL: none), and the one the model picked.
    type_expected text CHECK (char_length(type_expected) BETWEEN 1 AND 200),
    type_guess text CHECK (char_length(type_guess) BETWEEN 1 AND 200),
    reason text CHECK (char_length(reason) <= 2000),
    cost_micro_usd bigint CHECK (cost_micro_usd >= 0),
    sorted_at timestamptz,
    text_cleared_at timestamptz,
    PRIMARY KEY (workspace_id, run_id, conversation_id),
    UNIQUE (workspace_id, run_id, position),
    CHECK (state <> 'failed' OR error_code IS NOT NULL),
    CHECK ((state = 'sorted') = (automated IS NOT NULL)),
    CHECK (need IS NULL OR automated = false),
    FOREIGN KEY (workspace_id, run_id)
        REFERENCES ai_backtest_runs(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ai_backtest_sorted_conversation ON ai_backtest_sorted(workspace_id, conversation_id);
SELECT secure_workspace_table('ai_backtest_sorted');

ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_backtest_check,
    DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge',
            'backtest_sort')),
    ADD CONSTRAINT ai_tasks_backtest_check
        CHECK ((kind IN ('backtest_draft', 'backtest_judge', 'backtest_sort'))
            = (backtest_run_id IS NOT NULL));
