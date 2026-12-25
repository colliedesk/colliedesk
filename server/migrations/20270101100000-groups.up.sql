-- Groups (#442, docs/internals/groups.md): the queues a team keeps (Billing, Technical), their
-- members, and the one group a conversation may be in. Groups sort work; they never limit who may
-- read a conversation. A group is archived rather than removed once anything used it.
-- An older image ignores the new tables and columns; a rule whose only action is a group does
-- nothing there and says so (no_actions).
CREATE TABLE agent_groups (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    created_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    archived_by_agent_id uuid,
    UNIQUE (workspace_id, id),
    FOREIGN KEY (workspace_id, created_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (created_by_agent_id),
    FOREIGN KEY (workspace_id, archived_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (archived_by_agent_id)
);
CREATE UNIQUE INDEX agent_groups_name ON agent_groups(workspace_id, lower(name))
    WHERE archived_at IS NULL;

-- removed_at: someone removed here. The row stays so a later import does not add them back.
CREATE TABLE agent_group_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    group_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    source text NOT NULL CHECK (source IN ('person', 'token', 'import')),
    added_at timestamptz NOT NULL DEFAULT now(),
    removed_at timestamptz,
    PRIMARY KEY (workspace_id, group_id, agent_id),
    FOREIGN KEY (workspace_id, group_id) REFERENCES agent_groups(workspace_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE CASCADE
);
CREATE INDEX agent_group_members_agent ON agent_group_members(workspace_id, agent_id)
    WHERE removed_at IS NULL;

-- Everyone an import's source put in a group, with or without an account here yet. agent_id is set
-- once they have one, and the membership is made then. dismissed_at: forgotten here.
CREATE TABLE agent_group_waiting (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    group_id uuid NOT NULL,
    source text NOT NULL,
    external_id text NOT NULL,
    name text NOT NULL,
    email text NOT NULL,
    -- The source had them as inactive at the last import.
    inactive_at_source boolean NOT NULL DEFAULT false,
    agent_id uuid,
    dismissed_at timestamptz,
    PRIMARY KEY (workspace_id, group_id, source, external_id),
    FOREIGN KEY (workspace_id, group_id) REFERENCES agent_groups(workspace_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (agent_id)
);
CREATE INDEX agent_group_waiting_email ON agent_group_waiting(workspace_id, lower(email))
    WHERE agent_id IS NULL AND dismissed_at IS NULL;

-- group_source says who put it there. Set with no group_id: someone took it out here, so an import
-- does not put it back. Null: nobody ever set one.
ALTER TABLE conversations
    ADD COLUMN group_id uuid,
    ADD COLUMN group_source text
        CHECK (group_source IN ('import', 'person', 'token', 'rule', 'split'));
ALTER TABLE conversations
    ADD CONSTRAINT conversations_group_fkey FOREIGN KEY (workspace_id, group_id)
        REFERENCES agent_groups(workspace_id, id) NOT VALID;
ALTER TABLE conversations VALIDATE CONSTRAINT conversations_group_fkey;
-- A group's view: its conversations by status, newest first.
CREATE INDEX conversations_group ON conversations(workspace_id, group_id, status, updated_at DESC,
    id DESC) WHERE group_id IS NOT NULL;

ALTER TABLE arrival_rules ADD COLUMN group_id uuid;
ALTER TABLE arrival_rules
    ADD CONSTRAINT arrival_rules_group_fkey FOREIGN KEY (workspace_id, group_id)
        REFERENCES agent_groups(workspace_id, id);
-- Which groups an import made (the group list says so), without reading the whole ledger.
CREATE INDEX import_items_ticket_group ON import_items(workspace_id, target_id)
    WHERE entity = 'ticket_group';

SELECT secure_workspace_table('agent_groups');
SELECT secure_workspace_table('agent_group_members');
SELECT secure_workspace_table('agent_group_waiting');
