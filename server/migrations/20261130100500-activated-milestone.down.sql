-- An older image knows no activated milestone. The log is append-only for every role; its owner
-- lifts the trigger for this one delete only.
ALTER TABLE workspace_events DISABLE TRIGGER workspace_events_append_only;
DELETE FROM workspace_events WHERE kind = 'activated';
ALTER TABLE workspace_events ENABLE TRIGGER workspace_events_append_only;
ALTER TABLE workspace_events DROP CONSTRAINT workspace_events_kind_check;
ALTER TABLE workspace_events ADD CONSTRAINT workspace_events_kind_check CHECK (kind IN (
    'signed_up', 'first_customer_message', 'import_finished', 'first_reply',
    'teammate_invited', 'trial_ended', 'paid', 'cancelled'
));
DROP VIEW workspace_milestones;
CREATE VIEW workspace_milestones WITH (security_invoker = true) AS
SELECT workspace_id,
    min(at) FILTER (WHERE kind = 'signed_up') AS signed_up_at,
    min(at) FILTER (WHERE kind = 'first_customer_message') AS first_customer_message_at,
    min(at) FILTER (WHERE kind = 'import_finished') AS import_finished_at,
    min(at) FILTER (WHERE kind = 'first_reply') AS first_reply_at,
    min(at) FILTER (WHERE kind = 'teammate_invited') AS teammate_invited_at,
    min(at) FILTER (WHERE kind = 'trial_ended') AS trial_ended_at,
    max(at) FILTER (WHERE kind = 'paid') AS paid_at,
    max(at) FILTER (WHERE kind = 'cancelled') AS cancelled_at
FROM workspace_events
GROUP BY workspace_id;
SELECT limit_app_role('workspace_milestones', 'SELECT');
