-- Sandbox workspaces (issue #116): a separate workspace with sample conversations where replies
-- look sent and reach nobody, so an AI agent and its prompts can be tried safely. An older image
-- does not know sandbox_of, but the trigger below lives in the database, so even a rolled-back
-- image cannot queue a reply of a sandbox for delivery.

-- The sandbox of a workspace points at it and goes with it.
ALTER TABLE workspaces
    ADD COLUMN sandbox_of uuid REFERENCES workspaces(id) ON DELETE CASCADE,
    ADD COLUMN sandbox_seeded_at timestamptz,
    -- Set while the samples are being written: one request at a time, without holding a connection.
    ADD COLUMN sandbox_filling_until timestamptz,
    ADD CONSTRAINT workspaces_sandbox_not_itself CHECK (sandbox_of <> id);
-- One sandbox per workspace.
CREATE UNIQUE INDEX workspaces_sandbox_of_idx ON workspaces(sandbox_of)
    WHERE sandbox_of IS NOT NULL;

-- A session opened by a link into the sandbox remembers which session of the workspace it was
-- opened from, the only way back on a server where both run on one address.
ALTER TABLE sessions
    ADD COLUMN opened_from_session_id uuid REFERENCES sessions(id) ON DELETE SET NULL;
CREATE INDEX sessions_opened_from_idx ON sessions(opened_from_session_id)
    WHERE opened_from_session_id IS NOT NULL;

-- A reply of a sandbox is recorded as sent, and says that it was not.
ALTER TABLE channel_outbox ADD COLUMN simulated boolean NOT NULL DEFAULT false;

-- No row of a sandbox is ever queued: whatever writes it, it is stored as already sent.
CREATE FUNCTION sandbox_outbox_never_queued() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    parent uuid;
BEGIN
    IF NEW.status <> 'queued' THEN
        RETURN NEW;
    END IF;
    SELECT w.sandbox_of INTO parent FROM workspaces w WHERE w.id = NEW.workspace_id;
    -- workspaces forces row security: a row that cannot be read cannot be judged, so refuse.
    IF NOT FOUND THEN
        RAISE EXCEPTION 'channel_outbox: workspace % is not visible here', NEW.workspace_id;
    END IF;
    IF parent IS NOT NULL THEN
        NEW.status := 'sent';
        NEW.sent_at := now();
        NEW.simulated := true;
        NEW.last_error := NULL;
        NEW.last_error_code := NULL;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER sandbox_outbox BEFORE INSERT OR UPDATE OF status ON channel_outbox
    FOR EACH ROW EXECUTE FUNCTION sandbox_outbox_never_queued();

-- A sandbox has a complimentary plan of the largest size, so no trial clock runs on it.
ALTER TABLE workspace_comp_plans DROP CONSTRAINT workspace_comp_plans_plan_check,
    ADD CONSTRAINT workspace_comp_plans_plan_check CHECK (plan IN ('team', 'team25'));
