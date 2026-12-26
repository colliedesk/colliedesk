-- The team typed these addresses and their secrets; an older image cannot send them, so they are
-- not dropped silently.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM webhooks) THEN
        RAISE EXCEPTION 'webhooks exist; delete them before rolling back';
    END IF;
END
$$;
DROP TRIGGER webhook_customer_replied ON messages;
DROP TRIGGER webhook_conversation_changed ON conversations;
DROP TRIGGER webhook_conversation_opened ON conversations;
DROP FUNCTION webhook_customer_replied();
DROP FUNCTION webhook_conversation_changed();
DROP FUNCTION webhook_conversation_opened();
DROP FUNCTION webhook_queue(uuid, text, uuid, uuid, jsonb);
DROP TABLE webhook_deliveries;
DROP TABLE webhooks;
DROP FUNCTION sandbox_webhooks_refused();
