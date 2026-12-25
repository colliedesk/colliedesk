-- For tests only: sorted conversations and their calls cannot be put back without losing them, so
-- the down migration refuses while any exist.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_backtest_sorted)
            OR EXISTS (SELECT 1 FROM ai_tasks WHERE kind = 'backtest_sort')
            OR EXISTS (SELECT 1 FROM ai_backtest_runs WHERE sort_size IS NOT NULL) THEN
        RAISE EXCEPTION
            'AI backtest sorting is in use; restore the backup taken before the upgrade instead';
    END IF;
END
$$;

ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_backtest_check,
    DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge')),
    ADD CONSTRAINT ai_tasks_backtest_check
        CHECK ((kind IN ('backtest_draft', 'backtest_judge')) = (backtest_run_id IS NOT NULL));
DROP TABLE ai_backtest_sorted;
ALTER TABLE ai_backtest_runs DROP COLUMN sort_types,
    DROP COLUMN sort_marked_spam,
    DROP COLUMN sort_considered,
    DROP COLUMN sort_size;
