-- "Check forwarding" emails the support address and waits for the message to come back through
-- the mailbox's own forwarding. The code tells that message from any other mail: it is made at
-- the first check and kept for the next ones, so a check that comes back late still counts, and
-- a new support address clears it. An older image ignores the columns and drops the message as
-- automatic mail.
ALTER TABLE email_channels
    ADD COLUMN forwarding_check_code text,
    ADD COLUMN forwarding_check_sent_at timestamptz;

-- The checks that came back are journal entries. The Reply-To of every delivery, the email
-- settings and the setup plan ask whether a channel has one; without the index each asks the
-- channel's whole journal.
CREATE INDEX channel_inbound_events_forwarding_checks
    ON channel_inbound_events(workspace_id, channel_id, received_at DESC)
    WHERE drop_reason = 'forwarding_check';
