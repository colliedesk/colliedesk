-- The setup plan falls back to the goal's order; a self-hosted row keeps no answer an older image
-- reads.
ALTER TABLE workspace_onboarding
    DROP COLUMN agent_count,
    DROP COLUMN current_tool,
    DROP COLUMN tickets_per_month,
    DROP COLUMN renewal_month,
    DROP COLUMN pain,
    DROP COLUMN answers_updated_at,
    DROP COLUMN cloud_signup;
