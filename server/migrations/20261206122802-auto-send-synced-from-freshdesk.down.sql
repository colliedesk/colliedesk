-- An older server knows no synced_from_freshdesk: those drafts read as not sent for a reason it
-- shows (the reply was not written), and stay for a person as before.
UPDATE ai_drafts SET auto_send_stopped_reason = 'send_failed'
    WHERE auto_send_stopped_reason = 'synced_from_freshdesk';
ALTER TABLE ai_drafts DROP CONSTRAINT ai_drafts_auto_send_stopped_reason_check,
    ADD CONSTRAINT ai_drafts_auto_send_stopped_reason_check
        CHECK (auto_send_stopped_reason IN ('stopped', 'used_or_discarded', 'agent_replied',
            'customer_wrote', 'switched_off', 'gate_closed', 'workspace_not_ready', 'not_open',
            'sender_unaligned', 'not_public', 'trial_limit', 'send_failed'));
