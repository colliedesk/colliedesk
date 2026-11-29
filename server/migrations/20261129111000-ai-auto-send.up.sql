-- AI sends by itself (#281, docs/internals/ai.md "Sends by itself"). An admin may raise reply
-- drafts to auto, on the workspace or on an email channel; it stays off until one does. Then an
-- automatic draft AI would send (would_auto_send) waits auto_send_at, five minutes after it was
-- written, for anyone to stop it. When it is due, every rule is checked again in the transaction
-- that sends: the reply goes out with no author (outcome auto_sent), or the draft stays for a
-- person with the reason it stopped. A reply AI sent is never its own label: only a person's check
-- (ai_auto_answer_checks) labels it.
ALTER TABLE ai_slots DROP CONSTRAINT ai_slots_level_auto,
    ADD CONSTRAINT ai_slots_level_auto
        CHECK (default_level <> 'auto' OR slot IN ('triage', 'draft'));
ALTER TABLE channel_ai_levels DROP CONSTRAINT channel_ai_levels_check;

ALTER TABLE ai_drafts DROP CONSTRAINT ai_drafts_outcome_check,
    ADD CONSTRAINT ai_drafts_outcome_check
        CHECK (outcome IN ('sent_unchanged', 'sent_edited', 'discarded', 'superseded', 'expired',
            'auto_sent')),
    ADD COLUMN auto_send_at timestamptz,
    ADD COLUMN auto_send_stopped_at timestamptz,
    ADD COLUMN auto_send_stopped_by_agent_id uuid,
    -- stopped: Stop; used_or_discarded: a person used or discarded the draft while it waited; the
    -- others are the rule that failed when it was due (workspace_not_ready: the workspace's check
    -- closed, gate_closed: an article's).
    ADD COLUMN auto_send_stopped_reason text
        CHECK (auto_send_stopped_reason IN ('stopped', 'used_or_discarded', 'agent_replied',
            'customer_wrote', 'switched_off', 'gate_closed', 'workspace_not_ready', 'not_open',
            'sender_unaligned', 'not_public', 'trial_limit', 'send_failed')),
    -- Whether a person is asked to check the reply AI sent (every one while labels are few, then
    -- one in ten), decided when it was sent.
    ADD COLUMN auto_check_wanted boolean,
    ADD FOREIGN KEY (workspace_id, auto_send_stopped_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (auto_send_stopped_by_agent_id),
    ADD CHECK (auto_send_at IS NULL OR would_auto_send),
    ADD CHECK ((auto_send_stopped_at IS NULL) = (auto_send_stopped_reason IS NULL)),
    ADD CHECK (auto_send_stopped_at IS NULL OR auto_send_at IS NOT NULL),
    ADD CHECK (outcome IS DISTINCT FROM 'auto_sent'
        OR (auto_send_at IS NOT NULL AND auto_send_stopped_at IS NULL)),
    ADD CHECK ((outcome IS NOT DISTINCT FROM 'auto_sent') = (auto_check_wanted IS NOT NULL));
-- The worker's claim of the replies due.
CREATE INDEX ai_drafts_auto_send_due ON ai_drafts(auto_send_at)
    WHERE auto_send_at IS NOT NULL AND outcome IS NULL AND auto_send_stopped_at IS NULL;
-- Replies AI sent, newest first: what to check, and today's count.
CREATE INDEX ai_drafts_auto_sent ON ai_drafts(workspace_id, decided_at DESC)
    WHERE outcome = 'auto_sent';

-- A person's check of a reply AI sent: right or wrong. A wrong one closes the gate of every
-- article the reply cited at once. Removing the check takes the label back.
CREATE TABLE ai_auto_answer_checks (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    draft_id uuid NOT NULL,
    verdict text NOT NULL CHECK (verdict IN ('right', 'wrong')),
    checked_by_agent_id uuid,
    checked_by_token_id uuid,
    checked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, draft_id),
    FOREIGN KEY (workspace_id, draft_id) REFERENCES ai_drafts(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, checked_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (checked_by_agent_id)
);
SELECT secure_workspace_table('ai_auto_answer_checks');

-- AI sending its answer moves the conversation to pending: a status change of cause auto_answer.
ALTER TABLE conversation_status_changes DROP CONSTRAINT conversation_status_changes_cause_check,
    ADD CONSTRAINT conversation_status_changes_cause_check
        CHECK (cause IN ('agent', 'token', 'customer', 'command', 'auto_close', 'import',
            'auto_answer'));

-- Drafts at auto write themselves as at suggest. Any other reply, and any new message of the
-- customer, stops a reply waiting to be sent by AI; the row lock it takes is the one the send
-- waits on.
CREATE OR REPLACE FUNCTION ai_draft_on_customer_message() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    waiting uuid;
    task uuid;
BEGIN
    IF NEW.kind = 'outgoing' AND NEW.notice_kind IS NULL THEN
        UPDATE ai_drafts
            SET auto_send_stopped_at = now(), auto_send_stopped_reason = 'agent_replied'
            WHERE workspace_id = NEW.workspace_id AND conversation_id = NEW.conversation_id
                AND auto_send_at IS NOT NULL AND outcome IS NULL AND auto_send_stopped_at IS NULL
                AND id IS DISTINCT FROM NEW.ai_draft_id;
        WITH stopped AS (
            UPDATE ai_tasks SET state = 'cancelled', error_code = 'answered', finished_at = now()
                WHERE workspace_id = NEW.workspace_id AND conversation_id = NEW.conversation_id
                    AND kind = 'draft' AND automatic AND state = 'queued'
                RETURNING id)
        UPDATE ai_drafts SET status = 'cancelled'
            WHERE workspace_id = NEW.workspace_id AND task_id IN (SELECT id FROM stopped)
                AND status = 'pending';
        RETURN NULL;
    END IF;
    -- The channel's own notice answers nobody: what the customer asked still waits for its draft.
    IF NEW.kind = 'outgoing' THEN
        RETURN NULL;
    END IF;
    IF NEW.kind = 'incoming' THEN
        UPDATE ai_drafts
            SET auto_send_stopped_at = now(), auto_send_stopped_reason = 'customer_wrote'
            WHERE workspace_id = NEW.workspace_id AND conversation_id = NEW.conversation_id
                AND auto_send_at IS NOT NULL AND outcome IS NULL AND auto_send_stopped_at IS NULL;
    END IF;
    IF NEW.origin IS NOT NULL OR NEW.email_meta->>'authentication' = 'fail'
            OR NEW.intake_reply_kind = 'acknowledgement' THEN
        RETURN NULL;
    END IF;
    IF COALESCE((SELECT ai_level(NEW.workspace_id, c.channel_id, c.channel_scope, 'draft')
            FROM conversations c
            WHERE c.workspace_id = NEW.workspace_id AND c.id = NEW.conversation_id), 'off')
            NOT IN ('suggest', 'auto') THEN
        RETURN NULL;
    END IF;
    SELECT id INTO waiting FROM ai_tasks
        WHERE workspace_id = NEW.workspace_id AND conversation_id = NEW.conversation_id
            AND kind = 'draft' AND automatic AND state = 'queued'
        FOR UPDATE;
    IF waiting IS NOT NULL THEN
        UPDATE ai_tasks
            SET next_run_at = LEAST(now() + interval '60 seconds',
                created_at + interval '5 minutes')
            WHERE workspace_id = NEW.workspace_id AND id = waiting;
        UPDATE ai_drafts SET answers_message_id = NEW.id
            WHERE workspace_id = NEW.workspace_id AND task_id = waiting;
        RETURN NULL;
    END IF;
    -- The ready draft stays usable until the new one is written: a new draft that is never written
    -- (a limit, a failure) leaves the team the one it had.
    INSERT INTO ai_tasks(workspace_id, kind, conversation_id, automatic, state, next_run_at)
        VALUES (NEW.workspace_id, 'draft', NEW.conversation_id, true, 'queued',
            now() + interval '60 seconds')
        RETURNING id INTO task;
    INSERT INTO ai_drafts(workspace_id, conversation_id, task_id, status, automatic,
            answers_message_id)
        VALUES (NEW.workspace_id, NEW.conversation_id, task, 'pending', true, NEW.id);
    RETURN NULL;
END
$$;

-- A reply AI sent by itself is no reply of the team (#281 Q12): it does not meet the team's first
-- response target. The conversation waits as pending (the targets pause), and the customer writing
-- again starts the team's clock.
CREATE OR REPLACE FUNCTION messages_sla_reply() RETURNS trigger
    LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.ai_draft_id IS NOT NULL AND NEW.author_agent_id IS NULL
            AND EXISTS (SELECT 1 FROM ai_drafts d
                WHERE d.workspace_id = NEW.workspace_id AND d.id = NEW.ai_draft_id
                    AND d.auto_send_at IS NOT NULL) THEN
        RETURN NULL;
    END IF;
    UPDATE conversations SET sla_stale = true, sla_first_met_at = NEW.created_at,
            sla_first_state = CASE WHEN sla_first_state IS NULL THEN NULL ELSE 'met' END,
            sla_first_due_at = NULL, sla_first_warn_at = NULL
        WHERE workspace_id = NEW.workspace_id AND id = NEW.conversation_id AND sla_applies
            AND sla_first_met_at IS NULL;
    RETURN NULL;
END
$$;
