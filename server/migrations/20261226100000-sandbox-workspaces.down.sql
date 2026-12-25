-- The sandboxes go first: without their mark an older image would treat one as a real workspace
-- and send its replies. The migration runner sees every row; the constraint below reads every row
-- whoever runs this, so nothing is dropped while a sandbox is left.
DELETE FROM workspaces WHERE sandbox_of IS NOT NULL;
ALTER TABLE workspaces ADD CONSTRAINT workspaces_no_sandbox_left CHECK (sandbox_of IS NULL);

DROP TRIGGER sandbox_outbox ON channel_outbox;
DROP FUNCTION sandbox_outbox_never_queued();
ALTER TABLE channel_outbox DROP COLUMN simulated;
ALTER TABLE sessions DROP COLUMN opened_from_session_id;
ALTER TABLE workspaces DROP COLUMN sandbox_filling_until, DROP COLUMN sandbox_seeded_at,
    DROP COLUMN sandbox_of;
ALTER TABLE workspace_comp_plans DROP CONSTRAINT workspace_comp_plans_plan_check,
    ADD CONSTRAINT workspace_comp_plans_plan_check CHECK (plan IN ('team'));
