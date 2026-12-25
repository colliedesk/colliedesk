-- People and agent tokens log time now, and change or delete it (issue #119). Who did what and
-- when is kept, and a delete is soft so it can be restored. An older image ignores the new columns,
-- so after rolling back the image (not this migration) it would count deleted entries again.
ALTER TABLE time_entries
    ADD COLUMN agent_token_id uuid,
    ADD COLUMN updated_at timestamptz,
    ADD COLUMN updated_by_agent_id uuid,
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN deleted_by_agent_id uuid;

-- NOT VALID: the columns are new, so every existing row is NULL and nothing needs scanning.
ALTER TABLE time_entries
    ADD CONSTRAINT time_entries_token_fkey FOREIGN KEY (workspace_id, agent_token_id)
        REFERENCES sessions(workspace_id, id) ON DELETE SET NULL (agent_token_id) NOT VALID,
    ADD CONSTRAINT time_entries_updated_by_fkey FOREIGN KEY (workspace_id, updated_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (updated_by_agent_id) NOT VALID,
    ADD CONSTRAINT time_entries_deleted_by_fkey FOREIGN KEY (workspace_id, deleted_by_agent_id)
        REFERENCES agents(workspace_id, id) ON DELETE SET NULL (deleted_by_agent_id) NOT VALID;

-- The time report reads a period of one workspace's entries that are not deleted.
CREATE INDEX time_entries_workspace_executed_idx ON time_entries(workspace_id, executed_at)
    WHERE deleted_at IS NULL;

-- Whether an entry came from an import is read by its id, for the entry list and for import undo.
CREATE INDEX import_items_time_entry_idx ON import_items(workspace_id, target_id)
    WHERE entity = 'time_entry';
