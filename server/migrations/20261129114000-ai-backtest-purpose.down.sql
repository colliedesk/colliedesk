-- For tests only: a run that checked the workspace for auto-answer cannot be told from a backtest
-- without the column, so the down migration refuses while one exists.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_backtest_runs WHERE purpose = 'auto_answer_gate') THEN
        RAISE EXCEPTION
        'auto-answer replays are in use; restore the backup taken before the upgrade instead';
    END IF;
END
$$;

DROP INDEX ai_backtest_runs_gate;
ALTER TABLE ai_backtest_runs DROP COLUMN purpose;
