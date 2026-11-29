-- What the team said on the About your team screens after sign-up (#242): how many agents, the
-- help desk it uses now, tickets a month, the month its current plan renews and what hurts most.
-- The answers build the setup plan; an answer not given is NULL. answers_updated_at is when the
-- team last answered or skipped them (the welcome email waits for it). Every value is a fixed
-- list, never free text, so the funnel can carry it.
--
-- A self-hosted workspace now gets a row too when it answers, so cloud_signup tells the rows of a
-- cloud sign-up apart: every row so far came from one, and only those get the trial emails.
-- An older image ignores the new columns; a self-hosted row it reads has no goal and no tracking.
ALTER TABLE workspace_onboarding
    ADD COLUMN agent_count integer CHECK (agent_count BETWEEN 1 AND 1000),
    ADD COLUMN current_tool text
        CHECK (current_tool IN ('freshdesk', 'helpscout', 'zendesk', 'email_only', 'other')),
    ADD COLUMN tickets_per_month text
        CHECK (tickets_per_month IN ('under_100', '100_500', '500_2000', 'over_2000')),
    -- The first day of the month the current plan renews.
    ADD COLUMN renewal_month date CHECK (extract(day FROM renewal_month) = 1),
    ADD COLUMN pain text CHECK (pain IN (
        'cost', 'slow_replies', 'too_complex', 'missing_features', 'switching_effort', 'other'
    )),
    ADD COLUMN answers_updated_at timestamptz,
    ADD COLUMN cloud_signup boolean NOT NULL DEFAULT true;
-- Existing rows took true above; from now on a row says so itself.
ALTER TABLE workspace_onboarding ALTER COLUMN cloud_signup SET DEFAULT false;
