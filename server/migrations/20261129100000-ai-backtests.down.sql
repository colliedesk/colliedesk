-- For tests only: backtest runs, their calls and their consent events cannot be put back without
-- losing them, so the down migration refuses while any exist.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_backtest_runs)
            OR EXISTS (SELECT 1 FROM ai_usage WHERE feature = 'backtest')
            OR EXISTS (SELECT 1 FROM ai_tasks WHERE kind IN ('backtest_draft', 'backtest_judge'))
            OR EXISTS (SELECT 1 FROM ai_settings_events WHERE kind = 'backtest_confirmed') THEN
        RAISE EXCEPTION
            'AI backtests are in use; restore the backup taken before the upgrade instead';
    END IF;
END
$$;

ALTER TABLE ai_retrieval_docs DROP COLUMN source_last_at;
ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed'
    ));
ALTER TABLE ai_usage DROP CONSTRAINT ai_usage_feature_check,
    ADD CONSTRAINT ai_usage_feature_check
        CHECK (feature IN ('check', 'triage', 'draft', 'chat', 'intake'));
ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_backtest_check,
    DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check CHECK (kind IN ('triage', 'draft', 'intake'));
ALTER TABLE ai_tasks DROP COLUMN backtest_run_id;
DROP TABLE ai_backtest_sources;
DROP TABLE ai_backtest_rows;
DROP TABLE ai_backtest_runs;
