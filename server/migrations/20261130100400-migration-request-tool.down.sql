-- An older image knows Freshdesk requests only: the others are removed (support has their email).
DELETE FROM workspace_migration_requests WHERE tool <> 'freshdesk';
ALTER TABLE workspace_migration_requests
    DROP CONSTRAINT workspace_migration_requests_tool_address,
    DROP COLUMN tool_name,
    DROP COLUMN tool,
    ALTER COLUMN freshdesk_address SET NOT NULL;
