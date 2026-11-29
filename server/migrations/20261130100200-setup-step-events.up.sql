-- When each setup step of a cloud sign-up first started and first finished (#242), so the funnel
-- events onboarding_step_started and onboarding_step_completed go out once per step and workspace:
-- the pass that sees a step move sets the time only where it is still NULL. An older image
-- ignores the table.
CREATE TABLE workspace_setup_steps (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    step text NOT NULL CHECK (step IN (
        'email', 'import', 'ai_drafts', 'reply_targets', 'agent', 'invite', 'saved_replies',
        'tags', 'first_reply'
    )),
    started_at timestamptz,
    completed_at timestamptz,
    PRIMARY KEY (workspace_id, step)
);

SELECT secure_workspace_table('workspace_setup_steps');
