-- A reply AI would send on a conversation kept in sync with Freshdesk (#98) is not sent: the team
-- still answers there until it switches. The draft says so with its own reason, never as a failed
-- send.
ALTER TABLE ai_drafts DROP CONSTRAINT ai_drafts_auto_send_stopped_reason_check,
    ADD CONSTRAINT ai_drafts_auto_send_stopped_reason_check
        CHECK (auto_send_stopped_reason IN ('stopped', 'used_or_discarded', 'agent_replied',
            'customer_wrote', 'switched_off', 'gate_closed', 'workspace_not_ready', 'not_open',
            'sender_unaligned', 'not_public', 'trial_limit', 'send_failed',
            'synced_from_freshdesk'));
