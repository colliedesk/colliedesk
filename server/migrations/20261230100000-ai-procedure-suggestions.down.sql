-- For tests only: a suggestion keeps what it was written from and that a person has to confirm it,
-- so the down migration refuses while any suggestion or run of them exists.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_procedures WHERE origin = 'history')
        OR EXISTS (SELECT 1 FROM ai_procedure_runs) THEN
        RAISE EXCEPTION
            'suggested procedures are in use; restore the backup taken before the upgrade instead';
    END IF;
END
$$;

DELETE FROM ai_tasks WHERE kind IN ('procedure_kinds', 'procedure_write');
DELETE FROM ai_settings_events WHERE kind = 'procedure_suggestions_confirmed';

ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed', 'backtest_confirmed', 'lookup_server_added',
        'lookup_server_changed', 'lookup_credential_changed', 'lookup_server_removed',
        'lookup_tools_changed', 'procedure_live', 'procedure_off'
    ));
ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_procedure_run_check,
    DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge',
            'backtest_sort', 'kb_import_draft'));
ALTER TABLE ai_tasks DROP COLUMN procedure_run_id;
DROP TABLE ai_procedure_sources;
ALTER TABLE ai_procedures DROP COLUMN origin, DROP COLUMN run_id, DROP COLUMN warnings,
    DROP COLUMN confirmed_at;
DROP TABLE ai_procedure_runs;
ALTER TABLE ai_backtest_runs DROP COLUMN procedure_sources_left_out;
