-- For tests only: a comparison or a run again cannot be put back as single runs without losing what
-- links them, so the down migration refuses while any exist.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_backtest_runs
            WHERE group_position > 1
                OR sample_of_run_id IS NOT NULL
                OR sorting_run_id IS NOT NULL
                OR state = 'waiting') THEN
        RAISE EXCEPTION
        'AI backtest comparisons are in use; restore the backup taken before the upgrade instead';
    END IF;
END
$$;

ALTER TABLE ai_backtest_runs DROP CONSTRAINT ai_backtest_runs_ended,
    ADD CONSTRAINT ai_backtest_runs_ended
        CHECK ((state IN ('queued', 'running')) = (finished_at IS NULL)),
    DROP CONSTRAINT ai_backtest_runs_state_check,
    ADD CONSTRAINT ai_backtest_runs_state_check
        CHECK (state IN ('queued', 'running', 'finished', 'failed', 'cancelled',
            'not_enough_replies'));
ALTER TABLE ai_backtest_runs DROP CONSTRAINT ai_backtest_runs_group_place,
    DROP COLUMN sorting_run_id,
    DROP COLUMN sample_of_run_id,
    DROP COLUMN group_position,
    DROP COLUMN group_id;
