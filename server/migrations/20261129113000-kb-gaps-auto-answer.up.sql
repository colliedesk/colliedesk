-- The daily gap loop of auto-answer (#281, docs/user/knowledge-base.md "Knowledge gaps"): what AI
-- could not answer becomes a knowledge gap the team turns into an article. An automatic draft that
-- found information missing, once a person answered in their own words (draft_missing_info), and a
-- reply AI sent that the customer said did not help (auto_answer_handoff) are signals like a help
-- center search with no result; the source of both is the conversation. An older image ignores
-- them.
ALTER TABLE kb_gap_pending DROP CONSTRAINT kb_gap_pending_kind_check,
    ADD CONSTRAINT kb_gap_pending_kind_check
        CHECK (kind IN ('search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered',
            'article_published', 'draft_missing_info', 'auto_answer_handoff'));
ALTER TABLE kb_gap_signals DROP CONSTRAINT kb_gap_signals_kind_check,
    ADD CONSTRAINT kb_gap_signals_kind_check
        CHECK (kind IN ('search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered',
            'recurring_topic', 'requested', 'draft_missing_info', 'auto_answer_handoff'));

-- A deleted conversation takes its signals of the two kinds with it, as it takes its request.
CREATE OR REPLACE FUNCTION kb_gap_request_deleted() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    gap uuid;
BEGIN
    FOR gap IN
        DELETE FROM kb_gap_signals s
        WHERE s.workspace_id = OLD.workspace_id AND s.source_id = OLD.id::text
            AND s.kind IN ('requested', 'draft_missing_info', 'auto_answer_handoff')
            AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = OLD.workspace_id)
        RETURNING s.gap_id
    LOOP
        PERFORM kb_gap_recount(OLD.workspace_id, gap);
    END LOOP;
    RETURN NULL;
END
$$;
