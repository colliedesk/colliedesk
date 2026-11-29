-- Move my data for me (#242) is asked from the setup plan for Help Scout, Zendesk or another
-- help desk too: tool says which, tool_name names another one, and only a Freshdesk request keeps
-- a Freshdesk address. Every request so far was a Freshdesk one. An older image reading a request
-- without an address shows none.
ALTER TABLE workspace_migration_requests
    ADD COLUMN tool text NOT NULL DEFAULT 'freshdesk'
        CHECK (tool IN ('freshdesk', 'helpscout', 'zendesk', 'other')),
    ADD COLUMN tool_name text CHECK (char_length(tool_name) BETWEEN 1 AND 60),
    ALTER COLUMN freshdesk_address DROP NOT NULL,
    ADD CONSTRAINT workspace_migration_requests_tool_address CHECK (
        (tool = 'freshdesk') = (freshdesk_address IS NOT NULL)
        AND (tool = 'other') = (tool_name IS NOT NULL)
    );
