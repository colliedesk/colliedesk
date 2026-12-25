-- An image from before this migration does not know deleted_at: drop the deleted entries first,
-- or it would count them again.
DELETE FROM time_entries WHERE deleted_at IS NOT NULL;
DROP INDEX import_items_time_entry_idx;
DROP INDEX time_entries_workspace_executed_idx;
ALTER TABLE time_entries
    DROP CONSTRAINT time_entries_token_fkey,
    DROP CONSTRAINT time_entries_updated_by_fkey,
    DROP CONSTRAINT time_entries_deleted_by_fkey,
    DROP COLUMN agent_token_id,
    DROP COLUMN updated_at,
    DROP COLUMN updated_by_agent_id,
    DROP COLUMN deleted_at,
    DROP COLUMN deleted_by_agent_id;
