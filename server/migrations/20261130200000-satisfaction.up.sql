-- Customer ratings after the team resolves (#120, docs/internals/satisfaction.md). An hour after
-- the team sets an open or pending conversation of an email customer to resolved or closed, the
-- customer gets an email asking good or bad, with an optional comment, through one page,
-- /r/<token>. The token is derived from a server secret and the survey, so the outbox writes it
-- into the email and the database holds only its hash: the request on the timeline carries no
-- link, and nobody on the team can rate their own conversation from it.
--
-- A workspace that exists now starts with ratings off (they would email customers right after
-- an upgrade); a workspace created from now on starts with them on.
ALTER TABLE workspaces ADD COLUMN satisfaction_survey boolean NOT NULL DEFAULT false;
ALTER TABLE workspaces ALTER COLUMN satisfaction_survey SET DEFAULT true;

CREATE TABLE satisfaction_surveys (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    conversation_id uuid NOT NULL,
    -- The resolve that asked: the request goes only while it is still the conversation's
    -- last status change, or a close after it.
    status_change_id uuid NOT NULL,
    -- Whom the rating counts for: the assignee when it was resolved (null: unassigned).
    agent_id uuid,
    -- scheduled (waits for due_at), sent, cancelled (cancel_reason says why).
    state text NOT NULL DEFAULT 'scheduled' CHECK (state IN ('scheduled', 'sent', 'cancelled')),
    cancel_reason text CHECK (cancel_reason IN ('reopened', 'turned_off', 'not_asked')),
    cancelled_at timestamptz,
    due_at timestamptz NOT NULL,
    -- Rounds that failed to send it (the worker waits longer after each, and gives up after 5).
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    -- The request on the timeline (a message with notice_kind satisfaction_survey).
    message_id uuid,
    sent_at timestamptz,
    -- The links work until expires_at; the rating may change until then.
    expires_at timestamptz,
    token_hash bytea UNIQUE CHECK (octet_length(token_hash) = 32),
    rating text CHECK (rating IN ('good', 'bad')),
    comment text CHECK (char_length(comment) <= 1000),
    rated_at timestamptz,
    -- The customer changed the rating after they first gave one.
    changed boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, conversation_id) REFERENCES conversations(workspace_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, status_change_id)
        REFERENCES conversation_status_changes(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (agent_id),
    FOREIGN KEY (workspace_id, message_id)
        REFERENCES messages(workspace_id, id) ON DELETE SET NULL (message_id),
    CHECK ((state = 'cancelled') = (cancel_reason IS NOT NULL)),
    CHECK ((state = 'cancelled') = (cancelled_at IS NOT NULL)),
    CHECK ((state = 'sent') = (sent_at IS NOT NULL)),
    CHECK ((sent_at IS NULL) = (expires_at IS NULL) AND (sent_at IS NULL) = (token_hash IS NULL)),
    CHECK ((rating IS NULL) = (rated_at IS NULL)),
    CHECK (rating IS NULL OR state = 'sent'),
    CHECK (comment IS NULL OR rating IS NOT NULL),
    CHECK (NOT changed OR rating IS NOT NULL)
);
SELECT secure_workspace_table('satisfaction_surveys');

-- The worker's sweep of requests whose hour is over.
CREATE INDEX satisfaction_surveys_due ON satisfaction_surveys(due_at) WHERE state = 'scheduled';
-- A conversation's newest request (the conversation, the list, the filter, the 7-day rule).
CREATE INDEX satisfaction_surveys_conversation
    ON satisfaction_surveys(workspace_id, conversation_id, created_at DESC);
-- The requests sent in a window (results) and the request of a message (the timeline).
CREATE INDEX satisfaction_surveys_sent ON satisfaction_surveys(workspace_id, sent_at)
    WHERE state = 'sent';
CREATE INDEX satisfaction_surveys_message ON satisfaction_surveys(workspace_id, message_id)
    WHERE message_id IS NOT NULL;

-- Every way a conversation goes back to open or pending (the team, the customer writing again,
-- a reopen command, an undo, a move of messages) or to spam cancels the request still waiting:
-- kept by a trigger on the status history, so no writer forgets it.
CREATE FUNCTION satisfaction_surveys_cancel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE satisfaction_surveys
        SET state = 'cancelled', cancelled_at = NEW.changed_at,
            cancel_reason = CASE WHEN NEW.to_status = 'spam' THEN 'not_asked' ELSE 'reopened' END
        WHERE workspace_id = NEW.workspace_id AND conversation_id = NEW.conversation_id
            AND state = 'scheduled';
    RETURN NULL;
END
$$;
CREATE TRIGGER satisfaction_surveys_cancel AFTER INSERT ON conversation_status_changes
    FOR EACH ROW WHEN (NEW.to_status IN ('open', 'pending', 'spam'))
    EXECUTE FUNCTION satisfaction_surveys_cancel();
