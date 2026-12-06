-- Rules after a wait (#867, docs/user/rules.md): a rule with trigger 'time' acts on an open or
-- pending conversation that has been in one state (waiting on the team, pending, open and
-- unassigned) for more than its hours, once per wait. A wait begins when the conversation opens,
-- its status changes or a public message (the customer's or the team's) arrives:
-- conversations.wait_started_at. A run of a rule after a wait names that wait, and a unique index
-- lets each rule run once per wait even with two servers at once.
--
-- An older image reads every enabled rule as an arrival rule. A rule after a wait always stores a
-- first condition {"field": "waited", ...}, which no older image knows and never matches, and match
-- 'all', so an older image lists it as a rule that matches nothing and never runs it. Its runs read
-- as arrival rule runs on the timeline.
ALTER TABLE arrival_rules
    ADD COLUMN trigger text NOT NULL DEFAULT 'arrival' CHECK (trigger IN ('arrival', 'time')),
    ADD COLUMN wait_state text
        CHECK (wait_state IN ('waiting_on_team', 'pending', 'open_unassigned')),
    ADD COLUMN wait_hours integer CHECK (wait_hours BETWEEN 1 AND 8760),
    -- A rule after a wait counts its hours from here at the earliest: when it was created on,
    -- turned on again or restored, so a backlog that waited long already is not acted on at once.
    ADD COLUMN active_since timestamptz,
    -- The time rule worker went through every conversation due for the rule up to here; a later
    -- round looks only past it (with an overlap). Cleared when the rule is saved or restored.
    ADD COLUMN due_scanned_until timestamptz,
    ADD CHECK ((trigger = 'time') = (wait_state IS NOT NULL AND wait_hours IS NOT NULL)),
    ADD CHECK (trigger = 'time' OR active_since IS NULL),
    ADD CHECK (trigger = 'arrival'
        OR (match = 'all' AND conditions -> 0 ->> 'field' = 'waited'));
-- A rule after a wait kept through a rollback (the down migration keeps it) is one again, from its
-- waited condition; one that is on counts its hours from now. The checks above hold for each row.
UPDATE arrival_rules SET trigger = 'time',
        wait_state = split_part(conditions -> 0 ->> 'value', ':', 1),
        wait_hours = split_part(conditions -> 0 ->> 'value', ':', 2)::integer,
        active_since = CASE WHEN enabled AND deleted_at IS NULL THEN now() END
    WHERE match = 'all' AND conditions -> 0 ->> 'field' = 'waited'
        AND CASE WHEN conditions -> 0 ->> 'value'
                ~ '^(waiting_on_team|pending|open_unassigned):[1-9][0-9]{0,3}$'
            THEN split_part(conditions -> 0 ->> 'value', ':', 2)::integer <= 8760 END;
-- What the time rule worker reads: the enabled rules after a wait.
CREATE INDEX arrival_rules_time_idx ON arrival_rules(workspace_id)
    WHERE deleted_at IS NULL AND enabled AND trigger = 'time';

-- When the conversation's current wait began, and when it was last unassigned (null while assigned,
-- and for one never assigned: then its wait counts). Filled before the trigger exists, so the
-- backfill changes nothing else.
ALTER TABLE conversations
    ADD COLUMN wait_started_at timestamptz,
    ADD COLUMN unassigned_since timestamptz;
UPDATE conversations c SET wait_started_at = GREATEST(c.created_at, c.last_public_at,
    (SELECT max(h.changed_at) FROM conversation_status_changes h
        WHERE h.workspace_id = c.workspace_id AND h.conversation_id = c.id));
ALTER TABLE conversations
    ALTER COLUMN wait_started_at SET DEFAULT clock_timestamp(),
    ALTER COLUMN wait_started_at SET NOT NULL;

-- A status change starts a new wait; a newer public message too (last_public_at leaves notes and a
-- channel's automatic notices out). Unassigning stamps unassigned_since; assigning clears it. Each
-- is stamped with the time of the write, never an older one (an imported message dated earlier
-- still starts the wait now), so a wait is never due before the worker's last scan.
CREATE FUNCTION conversations_wait_started() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status IS DISTINCT FROM OLD.status THEN
        NEW.wait_started_at := clock_timestamp();
    ELSIF NEW.last_public_at > OLD.last_public_at
        OR (OLD.last_public_at IS NULL AND NEW.last_public_at IS NOT NULL) THEN
        NEW.wait_started_at := clock_timestamp();
    END IF;
    IF NEW.assignee_id IS NULL AND OLD.assignee_id IS NOT NULL THEN
        NEW.unassigned_since := clock_timestamp();
    ELSIF NEW.assignee_id IS NOT NULL THEN
        NEW.unassigned_since := NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER conversations_wait_started
    BEFORE UPDATE OF status, last_public_at, assignee_id ON conversations
    FOR EACH ROW EXECUTE FUNCTION conversations_wait_started();
-- What the time rule worker scans: the open and pending conversations of a workspace by their wait.
CREATE INDEX conversations_waiting_idx ON conversations(workspace_id, wait_started_at)
    WHERE status IN ('open', 'pending');
CREATE INDEX conversations_unassigned_idx ON conversations(workspace_id, unassigned_since)
    WHERE status = 'open' AND unassigned_since IS NOT NULL;

-- A run of a rule after a wait names the wait it ran for, and the rule's wait as it was then.
ALTER TABLE conversation_rule_runs
    ADD COLUMN wait_state text
        CHECK (wait_state IN ('waiting_on_team', 'pending', 'open_unassigned')),
    ADD COLUMN wait_hours integer,
    ADD COLUMN wait_started_at timestamptz,
    ADD CHECK ((wait_started_at IS NULL) = (wait_state IS NULL)),
    ADD CHECK ((wait_hours IS NULL) = (wait_state IS NULL));
-- Once per rule, conversation and wait; also how two servers at once claim a run.
CREATE UNIQUE INDEX conversation_rule_runs_wait_idx
    ON conversation_rule_runs(workspace_id, rule_id, conversation_id, wait_started_at)
    WHERE wait_started_at IS NOT NULL;

-- A conversation that was due for a rule after a wait whose other conditions did not match, so the
-- worker does not read it again each minute: until a new wait, or the rule is saved again. One row
-- per rule and conversation; derived, so it can be rebuilt and an export leaves it out.
CREATE TABLE time_rule_misses (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    rule_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    wait_started_at timestamptz NOT NULL,
    rule_updated_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, rule_id, conversation_id),
    FOREIGN KEY (workspace_id, rule_id)
        REFERENCES arrival_rules(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX time_rule_misses_conversation_idx
    ON time_rule_misses(workspace_id, conversation_id);
SELECT secure_workspace_table('time_rule_misses');
