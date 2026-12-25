-- For tests only: procedures and their history cannot be put back without losing them, so the down
-- migration refuses while any exist.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_procedures) THEN
        RAISE EXCEPTION
            'procedures are in use; restore the backup taken before the upgrade instead';
    END IF;
END
$$;

-- What the older image cannot read goes back to the nearest value it can: a draft excluded for a
-- procedure stays excluded, a stopped send stays stopped, a trial of procedures becomes a backtest.
UPDATE ai_drafts SET auto_send_excluded = 'looked_up'
    WHERE auto_send_excluded IN ('procedure', 'procedure_pick_failed');
UPDATE ai_drafts SET auto_send_stopped_reason = 'looked_up'
    WHERE auto_send_stopped_reason IN ('procedure', 'procedure_pick_failed');
UPDATE ai_backtest_runs SET purpose = 'backtest' WHERE purpose = 'procedures';
UPDATE ai_backtest_rows SET state = 'failed', error_code = 'interrupted'
    WHERE state = 'no_procedure';
DELETE FROM ai_settings_events WHERE kind IN ('procedure_live', 'procedure_off');

ALTER TABLE ai_backtest_runs DROP CONSTRAINT ai_backtest_runs_purpose_check,
    ADD CONSTRAINT ai_backtest_runs_purpose_check
        CHECK (purpose IN ('backtest', 'auto_answer_gate'));
ALTER TABLE ai_backtest_rows DROP CONSTRAINT ai_backtest_rows_state_check,
    ADD CONSTRAINT ai_backtest_rows_state_check
        CHECK (state IN ('queued', 'drafted', 'scored', 'failed')),
    DROP CONSTRAINT ai_backtest_rows_check2,
    ADD CONSTRAINT ai_backtest_rows_check2
        CHECK ((state = 'queued') OR (state = 'failed' AND drafted_at IS NULL)
            OR has_missing_info IS NOT NULL);
ALTER TABLE ai_drafts DROP CONSTRAINT ai_drafts_auto_send_excluded_check,
    ADD CONSTRAINT ai_drafts_auto_send_excluded_check
        CHECK (auto_send_excluded IN ('no_reply_needed', 'not_email', 'looked_up', 'missing_info',
            'warnings', 'no_article', 'not_public', 'not_open', 'sender_unverified',
            'workspace_not_ready', 'article_not_ready')),
    DROP CONSTRAINT ai_drafts_auto_send_stopped_reason_check,
    ADD CONSTRAINT ai_drafts_auto_send_stopped_reason_check
        CHECK (auto_send_stopped_reason IN ('stopped', 'used_or_discarded', 'agent_replied',
            'customer_wrote', 'switched_off', 'gate_closed', 'workspace_not_ready', 'not_open',
            'sender_unaligned', 'not_public', 'trial_limit', 'send_failed',
            'synced_from_freshdesk', 'looked_up'));
ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed', 'backtest_confirmed', 'lookup_server_added',
        'lookup_server_changed', 'lookup_credential_changed', 'lookup_server_removed',
        'lookup_tools_changed'
    ));

ALTER TABLE ai_backtest_rows DROP COLUMN procedure_id, DROP COLUMN procedure_version,
    DROP COLUMN handed_off;
ALTER TABLE ai_backtest_runs DROP COLUMN procedures;
ALTER TABLE ai_drafts DROP COLUMN procedure_asked, DROP COLUMN procedure_pick,
    DROP COLUMN procedure_id, DROP COLUMN procedure_version, DROP COLUMN procedure_name,
    DROP COLUMN handed_off, DROP COLUMN handoff_reason;
DROP TABLE ai_procedure_versions;
DROP TABLE ai_procedures;
