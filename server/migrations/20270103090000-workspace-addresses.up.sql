-- Every address (slug) a workspace has or had (#332). A former address stays its own: links,
-- bookmarks and mailbox forwarding still name it after a rename, so no other workspace gets it.
-- The primary key decides, also between two changes at once, and a workspace reads only its own
-- rows. An older image keeps working: the trigger fills the table for it too.
CREATE TABLE workspace_addresses (
    slug text PRIMARY KEY,
    workspace_id uuid NOT NULL,
    first_used_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO workspace_addresses(slug, workspace_id, first_used_at)
    SELECT slug, id, created_at FROM workspaces;

-- Deferred: a new workspace's address is written just before the workspace.
ALTER TABLE workspace_addresses
    ADD CONSTRAINT workspace_addresses_workspace_id_fkey FOREIGN KEY (workspace_id)
        REFERENCES workspaces(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED;
CREATE INDEX workspace_addresses_workspace ON workspace_addresses(workspace_id);
SELECT secure_workspace_table('workspace_addresses');

-- A new workspace whose address is another's is not inserted, as with ON CONFLICT (slug) DO
-- NOTHING, so whoever creates it tries the next name. A rename fails like any taken address.
CREATE FUNCTION keep_workspace_address() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO workspace_addresses(slug, workspace_id) VALUES (NEW.slug, NEW.id)
        ON CONFLICT (slug) DO NOTHING;
    IF FOUND OR EXISTS (SELECT 1 FROM workspace_addresses
            WHERE slug = NEW.slug AND workspace_id = NEW.id) THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'INSERT' THEN
        RETURN NULL;
    END IF;
    RAISE EXCEPTION 'workspace address is taken' USING ERRCODE = 'unique_violation';
END;
$$;

CREATE TRIGGER workspaces_keep_address
    BEFORE INSERT OR UPDATE OF slug ON workspaces
    FOR EACH ROW EXECUTE FUNCTION keep_workspace_address();
