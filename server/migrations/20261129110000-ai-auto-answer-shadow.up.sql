-- Shadow auto-answer (#281, docs/internals/ai.md "Would have sent by itself"). When an automatic
-- draft is written, Colliedesk records whether it is a send candidate (a reply is needed, the
-- mail came by email, nothing is missing or flagged, it cites only published knowledge base
-- articles in a shown language, the conversation is open, the email came from the contact and did
-- not fail its check) and whether AI would have sent it: a candidate whose every cited article
-- had earned its gate at that moment, as gate_snapshot shows. AI sends nothing: these columns
-- only measure. Rows written before this migration keep NULL and are never counted; no existing
-- row changes.
ALTER TABLE ai_drafts
    ADD COLUMN auto_send_candidate boolean,
    ADD COLUMN would_auto_send boolean,
    ADD COLUMN auto_send_excluded text CHECK (auto_send_excluded IN ('no_reply_needed', 'not_email',
        'missing_info', 'warnings', 'no_article', 'not_public', 'not_open', 'sender_unverified',
        'workspace_not_ready', 'article_not_ready')),
    ADD COLUMN gate_snapshot jsonb,
    ADD CHECK (auto_send_candidate IS NULL OR (automatic AND source = 'ai' AND status = 'ready')),
    ADD CHECK ((auto_send_candidate IS NULL) = (would_auto_send IS NULL)),
    ADD CHECK (NOT would_auto_send OR auto_send_candidate),
    ADD CHECK ((auto_send_excluded IS NULL) = (would_auto_send IS NULL OR would_auto_send)),
    ADD CHECK (gate_snapshot IS NULL OR auto_send_candidate);

-- Readiness reads the candidates of the last 90 days.
CREATE INDEX ai_drafts_auto_send_candidates ON ai_drafts(workspace_id, ready_at)
    WHERE auto_send_candidate;
