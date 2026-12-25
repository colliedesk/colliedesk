-- For tests only: the offers' tasks cannot be put back without losing them, so the down migration
-- refuses while any exist.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_tasks WHERE kind = 'kb_import_draft')
            OR EXISTS (SELECT 1 FROM kb_gap_pending WHERE kind = 'import_finished') THEN
        RAISE EXCEPTION
            'Drafts after an import are in use; '
            'restore the backup taken before the upgrade instead';
    END IF;
END
$$;

ALTER TABLE ai_tasks DROP CONSTRAINT ai_tasks_kb_import_draft_check,
    DROP CONSTRAINT ai_tasks_kind_check,
    ADD CONSTRAINT ai_tasks_kind_check
        CHECK (kind IN ('triage', 'draft', 'intake', 'backtest_draft', 'backtest_judge',
            'backtest_sort'));
ALTER TABLE ai_tasks DROP COLUMN kb_import_draft_id;
ALTER TABLE kb_gap_pending DROP CONSTRAINT kb_gap_pending_kind_check,
    ADD CONSTRAINT kb_gap_pending_kind_check
        CHECK (kind IN ('search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered',
            'article_published', 'draft_missing_info', 'auto_answer_handoff'));
DROP TABLE kb_import_draft_topics;
DROP TABLE kb_import_drafts;
