-- The journal entries stay; the previous release reads them as dropped mail, so a mailbox proven
-- only by a check waits for its first customer mail again.
DROP INDEX channel_inbound_events_forwarding_checks;
ALTER TABLE email_channels
    DROP COLUMN forwarding_check_sent_at,
    DROP COLUMN forwarding_check_code;
