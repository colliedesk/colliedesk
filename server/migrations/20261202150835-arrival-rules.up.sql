-- Arrival rules (#103, docs/user/rules.md): when a customer's message opens a new conversation, the
-- first enabled rule whose conditions match assigns it, adds tags and sets its priority and status.
-- Each run is kept on the conversation (its timeline names the rule) and counts toward the rule's
-- matches. An older image ignores these tables and runs no rule; a status a rule set reads as the
-- cause before it (customer) once rolled back.
CREATE TABLE arrival_rules (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80 AND btrim(name) <> ''),
    enabled boolean NOT NULL DEFAULT true,
    -- The order rules are tried in, 1 first. Not unique: a move shifts the others one by one under
    -- the workspace's advisory lock. A rule in the trash keeps the place it returns to.
    position integer NOT NULL CHECK (position >= 1),
    match text NOT NULL DEFAULT 'all' CHECK (match IN ('all', 'any')),
    -- [{"field": "from"|"from_domain"|"to"|"subject"|"body", "value": "..."}], 1 to 10, checked
    -- by the server.
    conditions jsonb NOT NULL
        CHECK (jsonb_typeof(conditions) = 'array'
            AND jsonb_array_length(conditions) BETWEEN 1 AND 10),
    assignee_id uuid,
    priority text CHECK (priority IN ('low', 'normal', 'high', 'urgent')),
    status text CHECK (status IN ('open', 'pending', 'resolved', 'closed', 'spam')),
    created_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    -- A delete waits 30 days in the trash and can be restored.
    deleted_at timestamptz,
    deleted_by_agent_id uuid,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, assignee_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (assignee_id),
    FOREIGN KEY (workspace_id, created_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (created_by_agent_id),
    FOREIGN KEY (workspace_id, deleted_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (deleted_by_agent_id)
);
CREATE UNIQUE INDEX arrival_rules_name_idx ON arrival_rules(workspace_id, lower(name))
    WHERE deleted_at IS NULL;
-- What every new conversation reads: the enabled rules in order.
CREATE INDEX arrival_rules_order_idx ON arrival_rules(workspace_id, position)
    WHERE deleted_at IS NULL AND enabled;
SELECT secure_workspace_table('arrival_rules');

-- The tags a rule adds. A tag deleted from the workspace leaves every rule.
CREATE TABLE arrival_rule_tags (
    workspace_id uuid NOT NULL,
    rule_id uuid NOT NULL,
    tag_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, rule_id, tag_id),
    FOREIGN KEY (workspace_id, rule_id)
        REFERENCES arrival_rules(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, tag_id) REFERENCES tags(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX arrival_rule_tags_tag_idx ON arrival_rule_tags(workspace_id, tag_id);
SELECT secure_workspace_table('arrival_rule_tags');

-- Each rule that ran as a conversation opened: the one that matched, after any that failed. The
-- name is the rule's then, so a renamed or deleted rule still reads as it ran. Written once, never
-- updated: the rule's row is not touched on the message path.
CREATE TABLE conversation_rule_runs (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    conversation_id uuid NOT NULL,
    rule_id uuid,
    rule_name text NOT NULL,
    ran_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    outcome text NOT NULL CHECK (outcome IN ('applied', 'failed')),
    -- [{"action": "assign"|"add_tags"|"priority"|"status", ...}] as the API shows them.
    applied jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(applied) = 'array'),
    skipped jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(skipped) = 'array'),
    error text CHECK (char_length(error) <= 1000),
    PRIMARY KEY (workspace_id, id),
    CHECK ((outcome = 'failed') = (error IS NOT NULL)),
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, rule_id)
        REFERENCES arrival_rules(workspace_id, id) ON DELETE SET NULL (rule_id)
);
CREATE INDEX conversation_rule_runs_conversation_idx
    ON conversation_rule_runs(workspace_id, conversation_id);
-- The rule list counts matches of the last 30 days and reads the newest failure.
CREATE INDEX conversation_rule_runs_rule_idx
    ON conversation_rule_runs(workspace_id, rule_id, ran_at DESC);
SELECT secure_workspace_table('conversation_rule_runs');

-- A status a rule set is a status change of its own.
ALTER TABLE conversation_status_changes DROP CONSTRAINT conversation_status_changes_cause_check,
    ADD CONSTRAINT conversation_status_changes_cause_check
        CHECK (cause IN ('agent', 'token', 'customer', 'command', 'auto_close', 'import',
            'auto_answer', 'auto_answer_silent', 'customer_feedback', 'rule'));
