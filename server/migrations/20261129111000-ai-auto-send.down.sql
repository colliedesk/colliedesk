-- Drafts go back to suggest at most and AI sends nothing: a draft slot or a channel at auto
-- writes drafts as at suggest, and a reply AI sent becomes a draft discarded with no one deciding,
-- which is no label (a reply AI sent must never read as a person's right label). Its message stays,
-- naming the draft. The checks of those replies go with their table. A status change AI made is
-- kept as the channel's own (auto_close), the only cause that names no person.
UPDATE ai_slots SET default_level = 'suggest' WHERE slot = 'draft' AND default_level = 'auto';
UPDATE channel_ai_levels SET level = 'suggest' WHERE slot = 'draft' AND level = 'auto';
UPDATE ai_drafts SET outcome = 'discarded', decided_by_agent_id = NULL, auto_check_wanted = NULL
    WHERE outcome = 'auto_sent';
UPDATE conversation_status_changes SET cause = 'auto_close' WHERE cause = 'auto_answer';
ALTER TABLE conversation_status_changes DROP CONSTRAINT conversation_status_changes_cause_check,
    ADD CONSTRAINT conversation_status_changes_cause_check
        CHECK (cause IN ('agent', 'token', 'customer', 'command', 'auto_close', 'import'));

CREATE OR REPLACE FUNCTION ai_draft_on_customer_message() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    waiting uuid;
    task uuid;
BEGIN
    IF NEW.kind = 'outgoing' AND NEW.notice_kind IS NULL THEN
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
    IF NEW.origin IS NOT NULL OR NEW.email_meta->>'authentication' = 'fail'
            OR NEW.intake_reply_kind = 'acknowledgement' THEN
        RETURN NULL;
    END IF;
    IF (SELECT ai_level(NEW.workspace_id, c.channel_id, c.channel_scope, 'draft')
            FROM conversations c
            WHERE c.workspace_id = NEW.workspace_id AND c.id = NEW.conversation_id)
            IS DISTINCT FROM 'suggest' THEN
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

CREATE OR REPLACE FUNCTION messages_sla_reply() RETURNS trigger
    LANGUAGE plpgsql AS $$
BEGIN
    UPDATE conversations SET sla_stale = true, sla_first_met_at = NEW.created_at,
            sla_first_state = CASE WHEN sla_first_state IS NULL THEN NULL ELSE 'met' END,
            sla_first_due_at = NULL, sla_first_warn_at = NULL
        WHERE workspace_id = NEW.workspace_id AND id = NEW.conversation_id AND sla_applies
            AND sla_first_met_at IS NULL;
    RETURN NULL;
END
$$;

DROP TABLE ai_auto_answer_checks;
DROP INDEX IF EXISTS ai_drafts_auto_sent;
DROP INDEX IF EXISTS ai_drafts_auto_send_due;
ALTER TABLE ai_drafts
    DROP COLUMN auto_check_wanted,
    DROP COLUMN auto_send_stopped_reason,
    DROP COLUMN auto_send_stopped_by_agent_id,
    DROP COLUMN auto_send_stopped_at,
    DROP COLUMN auto_send_at,
    DROP CONSTRAINT ai_drafts_outcome_check,
    ADD CONSTRAINT ai_drafts_outcome_check
        CHECK (outcome IN ('sent_unchanged', 'sent_edited', 'discarded', 'superseded', 'expired'));
ALTER TABLE channel_ai_levels ADD CONSTRAINT channel_ai_levels_check
    CHECK (NOT (slot = 'draft' AND level = 'auto'));
ALTER TABLE ai_slots DROP CONSTRAINT ai_slots_level_auto,
    ADD CONSTRAINT ai_slots_level_auto CHECK (default_level <> 'auto' OR slot = 'triage');
