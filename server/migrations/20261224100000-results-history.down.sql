DROP TABLE results_history_emails, results_history_settings, kb_import_answered, kb_import_reads;
ALTER TABLE workspace_billing DROP COLUMN operator_told_at, DROP COLUMN first_active_at;
ALTER TABLE results_state DROP COLUMN history_claimed_until, DROP COLUMN history_inputs;
DELETE FROM results_snapshots WHERE kind = 'history';
ALTER TABLE results_snapshots DROP CONSTRAINT results_snapshots_kind_check,
    ADD CONSTRAINT results_snapshots_kind_check CHECK (kind IN ('baseline', 'current'));
