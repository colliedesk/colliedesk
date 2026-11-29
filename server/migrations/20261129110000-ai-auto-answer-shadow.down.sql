DROP INDEX IF EXISTS ai_drafts_auto_send_candidates;
ALTER TABLE ai_drafts
    DROP COLUMN gate_snapshot,
    DROP COLUMN auto_send_excluded,
    DROP COLUMN would_auto_send,
    DROP COLUMN auto_send_candidate;
