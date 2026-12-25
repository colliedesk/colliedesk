-- The first colliedesk.com page of the visit that ended in a cloud sign-up (/vs/zendesk), so the
-- team can count trials by the page that brought them. Only the lowercase path is kept, never a
-- host, a query or a fragment, so the value cannot carry what a person searched for or typed.
-- The length is bounded apart from the pattern: PostgreSQL caps a repeat count at 255.
-- Older images ignore the column.
ALTER TABLE workspace_onboarding
    ADD COLUMN landing_path text
        CHECK (landing_path ~ '^/[a-z0-9/._-]*$' AND length(landing_path) <= 201);
