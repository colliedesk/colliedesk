-- The setup steps a team set aside (#242): a dismissed step that is not done counts as finished
-- for the setup plan, until someone brings it back (the row is deleted). The step names are the
-- keys of GET /api/v1/workspace/setup. An older image ignores the table.
CREATE TABLE workspace_setup_dismissals (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    step text NOT NULL CHECK (step IN (
        'email', 'import', 'ai_drafts', 'reply_targets', 'agent', 'invite', 'saved_replies',
        'tags', 'first_reply'
    )),
    dismissed_by uuid,
    dismissed_at timestamptz NOT NULL,
    PRIMARY KEY (workspace_id, step),
    FOREIGN KEY (workspace_id, dismissed_by)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (dismissed_by)
);

SELECT secure_workspace_table('workspace_setup_dismissals');
