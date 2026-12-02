-- A status a rule set becomes the customer's, the cause of a conversation opening before rules.
UPDATE conversation_status_changes SET cause = 'customer' WHERE cause = 'rule';
ALTER TABLE conversation_status_changes DROP CONSTRAINT conversation_status_changes_cause_check,
    ADD CONSTRAINT conversation_status_changes_cause_check
        CHECK (cause IN ('agent', 'token', 'customer', 'command', 'auto_close', 'import',
            'auto_answer', 'auto_answer_silent', 'customer_feedback'));
DROP TABLE conversation_rule_runs;
DROP TABLE arrival_rule_tags;
DROP TABLE arrival_rules;
