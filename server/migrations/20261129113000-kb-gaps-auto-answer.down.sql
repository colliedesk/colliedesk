CREATE OR REPLACE FUNCTION kb_gap_request_deleted() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    gap uuid;
BEGIN
    FOR gap IN
        DELETE FROM kb_gap_signals s
        WHERE s.workspace_id = OLD.workspace_id AND s.source_id = OLD.id::text
            AND s.kind IN ('requested')
            AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = OLD.workspace_id)
        RETURNING s.gap_id
    LOOP
        PERFORM kb_gap_recount(OLD.workspace_id, gap);
    END LOOP;
    RETURN NULL;
END
$$;

-- The signals of the two kinds go first, and their gaps are counted again (a gap left with none
-- goes), so the old CHECKs hold.
DELETE FROM kb_gap_pending WHERE kind IN ('draft_missing_info', 'auto_answer_handoff');
WITH gone AS (
    DELETE FROM kb_gap_signals WHERE kind IN ('draft_missing_info', 'auto_answer_handoff')
        RETURNING workspace_id, gap_id)
SELECT kb_gap_recount(workspace_id, gap_id)
    FROM (SELECT DISTINCT workspace_id, gap_id FROM gone) g;
ALTER TABLE kb_gap_signals DROP CONSTRAINT kb_gap_signals_kind_check,
    ADD CONSTRAINT kb_gap_signals_kind_check
        CHECK (kind IN ('search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered',
            'recurring_topic', 'requested'));
ALTER TABLE kb_gap_pending DROP CONSTRAINT kb_gap_pending_kind_check,
    ADD CONSTRAINT kb_gap_pending_kind_check
        CHECK (kind IN ('search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered',
            'article_published'));
