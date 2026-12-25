-- What the older image cannot read goes back to what it can: a tool call stop is an "other" stop,
-- a draft excluded for a lookup stays excluded, a stopped send stays stopped.
UPDATE ai_usage SET stop_reason = 'other' WHERE stop_reason = 'tool_use';
UPDATE ai_drafts SET auto_send_excluded = 'missing_info' WHERE auto_send_excluded = 'looked_up';
UPDATE ai_drafts SET auto_send_stopped_reason = 'not_public'
    WHERE auto_send_stopped_reason = 'looked_up';
DELETE FROM ai_settings_events WHERE kind IN ('lookup_server_added', 'lookup_server_changed',
    'lookup_credential_changed', 'lookup_server_removed', 'lookup_tools_changed');

ALTER TABLE ai_usage DROP CONSTRAINT ai_usage_stop_reason_check,
    ADD CONSTRAINT ai_usage_stop_reason_check
        CHECK (stop_reason IN ('done', 'max_tokens', 'refused', 'other'));
ALTER TABLE ai_drafts DROP CONSTRAINT ai_drafts_auto_send_excluded_check,
    ADD CONSTRAINT ai_drafts_auto_send_excluded_check
        CHECK (auto_send_excluded IN ('no_reply_needed', 'not_email', 'missing_info', 'warnings',
            'no_article', 'not_public', 'not_open', 'sender_unverified', 'workspace_not_ready',
            'article_not_ready')),
    DROP CONSTRAINT ai_drafts_auto_send_stopped_reason_check,
    ADD CONSTRAINT ai_drafts_auto_send_stopped_reason_check
        CHECK (auto_send_stopped_reason IN ('stopped', 'used_or_discarded', 'agent_replied',
            'customer_wrote', 'switched_off', 'gate_closed', 'workspace_not_ready', 'not_open',
            'sender_unaligned', 'not_public', 'trial_limit', 'send_failed',
            'synced_from_freshdesk'));
ALTER TABLE ai_settings_events DROP CONSTRAINT ai_settings_events_kind_check,
    ADD CONSTRAINT ai_settings_events_kind_check CHECK (kind IN (
        'provider_added', 'provider_changed', 'provider_key_changed', 'provider_removed',
        'slot_changed', 'automatic_limits_changed', 'chat_deleted', 'channel_level_changed',
        'source_consent_changed', 'backtest_confirmed'
    ));

ALTER TABLE ai_drafts DROP COLUMN looked_up;
ALTER TABLE ai_automatic_limits DROP COLUMN lookup_per_day;
DROP TABLE ai_lookup_calls;
DROP TABLE ai_lookup_tools;
DROP TABLE ai_lookup_servers;
