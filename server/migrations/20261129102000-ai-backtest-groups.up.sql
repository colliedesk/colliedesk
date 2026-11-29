-- AI backtest groups (#99 comment 4, docs/internals/ai.md "Backtests"): two or three draft models
-- compared on one sample under one confirm, one run per model, one after another; and a run again
-- on an earlier run's conversations (sample_of), to see whether an edit to the knowledge base
-- helped.

-- group_id: the runs compared on one sample (a run alone is its own group); group_position: its
-- place in the group, the order the models run in. sample_of_run_id: the run whose conversations
-- this one replays again. sorting_run_id: the run whose sorting this one shows (the group's first,
-- or the earlier run's), since a sample is sorted once.
ALTER TABLE ai_backtest_runs
    ADD COLUMN group_id uuid,
    ADD COLUMN group_position integer NOT NULL DEFAULT 1 CHECK (group_position BETWEEN 1 AND 3),
    ADD COLUMN sample_of_run_id uuid,
    ADD COLUMN sorting_run_id uuid,
    ADD FOREIGN KEY (workspace_id, sample_of_run_id)
        REFERENCES ai_backtest_runs(workspace_id, id) ON DELETE SET NULL (sample_of_run_id),
    ADD FOREIGN KEY (workspace_id, sorting_run_id)
        REFERENCES ai_backtest_runs(workspace_id, id) ON DELETE SET NULL (sorting_run_id);
UPDATE ai_backtest_runs SET group_id = id;
-- A run started alone gets a group of its own.
ALTER TABLE ai_backtest_runs ALTER COLUMN group_id SET NOT NULL,
    ALTER COLUMN group_id SET DEFAULT gen_random_uuid(),
    ADD CONSTRAINT ai_backtest_runs_group_place UNIQUE (workspace_id, group_id, group_position);

-- waiting: a model of a comparison that runs after the one before it ends. It is live (a start is
-- refused while one waits) but holds no task, so the one live run per workspace stays queued or
-- running.
ALTER TABLE ai_backtest_runs DROP CONSTRAINT ai_backtest_runs_state_check,
    ADD CONSTRAINT ai_backtest_runs_state_check
        CHECK (state IN ('queued', 'running', 'waiting', 'finished', 'failed', 'cancelled',
            'not_enough_replies')),
    DROP CONSTRAINT ai_backtest_runs_ended,
    ADD CONSTRAINT ai_backtest_runs_ended
        CHECK ((state IN ('queued', 'running', 'waiting')) = (finished_at IS NULL));
