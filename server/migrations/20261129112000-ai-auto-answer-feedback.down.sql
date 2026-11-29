-- The causes of this migration become AI's own answer (auto_answer), the cause before it.
UPDATE conversation_status_changes SET cause = 'auto_answer'
    WHERE cause IN ('auto_answer_silent', 'customer_feedback');
ALTER TABLE conversation_status_changes DROP CONSTRAINT conversation_status_changes_cause_check,
    ADD CONSTRAINT conversation_status_changes_cause_check
        CHECK (cause IN ('agent', 'token', 'customer', 'command', 'auto_close', 'import',
            'auto_answer'));
DROP INDEX IF EXISTS ai_drafts_auto_sent_quiet;
DROP TABLE ai_auto_answer_resolutions;
DROP TABLE ai_auto_answer_feedback;
