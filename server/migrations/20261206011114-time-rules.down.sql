-- Rules after a wait (#867) are kept, with their runs: an older image never runs them (their
-- first condition is one it does not know, and they match all), and the timeline still shows what
-- they did. Dropping the new columns drops the checks that read them.
DROP TABLE time_rule_misses;
DROP INDEX conversation_rule_runs_wait_idx;
ALTER TABLE conversation_rule_runs
    DROP COLUMN wait_state,
    DROP COLUMN wait_hours,
    DROP COLUMN wait_started_at;
DROP INDEX conversations_unassigned_idx;
DROP INDEX conversations_waiting_idx;
DROP TRIGGER conversations_wait_started ON conversations;
DROP FUNCTION conversations_wait_started();
ALTER TABLE conversations
    DROP COLUMN wait_started_at,
    DROP COLUMN unassigned_since;
DROP INDEX arrival_rules_time_idx;
ALTER TABLE arrival_rules
    DROP COLUMN trigger,
    DROP COLUMN wait_state,
    DROP COLUMN wait_hours,
    DROP COLUMN active_since,
    DROP COLUMN due_scanned_until;
