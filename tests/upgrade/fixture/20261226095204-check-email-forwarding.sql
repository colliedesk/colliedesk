-- A forwarding check that left for a support mailbox and has not come back.
UPDATE email_channels SET forwarding_check_code='a1b2c3d4e5f60718', forwarding_check_sent_at='2026-12-26 10:00:00+00'
    WHERE channel_id=md5('channel-beta-billing')::uuid;
