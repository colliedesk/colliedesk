-- The customer's one-tap answer to a reply AI sent by itself, and the resolutions it confirms
-- (#281, docs/internals/ai.md "Feedback and confirmed resolutions"). Each reply AI sent carries two
-- links to one page, /f/<token>; only the token's hash is stored, and the page records nothing
-- until the customer presses a button (a link checker only opens it). "It didn't" hands the
-- conversation back to a person and labels the reply wrong; "This helped" is no label (the
-- customer cannot judge the team's policy), it only confirms the resolution. A resolution is also
-- confirmed when the customer stays quiet for 7 days after AI's reply and nobody on the team
-- replied: the worker then resolves the conversation. A confirmed resolution is the meter billing
-- reads later (#262); nothing is charged.
CREATE TABLE ai_auto_answer_feedback (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    draft_id uuid NOT NULL,
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    -- The link works 7 days: "This helped" can still change to "It didn't" until then.
    expires_at timestamptz NOT NULL,
    verdict text CHECK (verdict IN ('helped', 'didnt')),
    voted_at timestamptz,
    -- helped when the customer first said it helped, then that it did not.
    changed_from text CHECK (changed_from IN ('helped')),
    -- "It didn't" took the conversation from the person it was assigned to.
    unassigned boolean NOT NULL DEFAULT false,
    PRIMARY KEY (workspace_id, draft_id),
    FOREIGN KEY (workspace_id, draft_id) REFERENCES ai_drafts(workspace_id, id) ON DELETE CASCADE,
    CHECK ((verdict IS NULL) = (voted_at IS NULL)),
    CHECK (changed_from IS NULL OR verdict = 'didnt'),
    CHECK (NOT unassigned OR verdict = 'didnt')
);
SELECT secure_workspace_table('ai_auto_answer_feedback');

CREATE TABLE ai_auto_answer_resolutions (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    draft_id uuid NOT NULL,
    -- helped: the customer said so; silent: 7 days without a word, the conversation resolved by
    -- itself.
    kind text NOT NULL CHECK (kind IN ('helped', 'silent')),
    confirmed_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, draft_id),
    FOREIGN KEY (workspace_id, draft_id) REFERENCES ai_drafts(workspace_id, id) ON DELETE CASCADE
);
SELECT secure_workspace_table('ai_auto_answer_resolutions');

-- The worker's sweep of replies AI sent whose 7 quiet days are over.
CREATE INDEX ai_drafts_auto_sent_quiet ON ai_drafts(decided_at) WHERE outcome = 'auto_sent';

-- AI's quiet resolve and the customer's "It didn't" are status changes of their own.
ALTER TABLE conversation_status_changes DROP CONSTRAINT conversation_status_changes_cause_check,
    ADD CONSTRAINT conversation_status_changes_cause_check
        CHECK (cause IN ('agent', 'token', 'customer', 'command', 'auto_close', 'import',
            'auto_answer', 'auto_answer_silent', 'customer_feedback'));
