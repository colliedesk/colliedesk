-- The facts are worked out from conversations, messages and status history, which stay; the next
-- upgrade counts them again.
DROP TRIGGER report_tags_changed ON conversation_tags;
DROP TRIGGER report_assignee_changed ON conversations;
DROP FUNCTION report_change_queued();
DROP TABLE report_changes;
DROP TABLE report_conversation_tags;
DROP TABLE report_conversations;
ALTER TABLE results_state
    DROP COLUMN report_until,
    DROP COLUMN report_claimed_until,
    DROP COLUMN report_backfill_created,
    DROP COLUMN report_backfill_id,
    DROP COLUMN report_backfill_since;
