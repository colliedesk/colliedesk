-- The author of a help center article (#822). agents.public_name is the name customers see
-- on the articles a member wrote; null shows the display name. It is never an email address:
-- the check refuses "@", and the help center leaves out a display name that holds one.
-- help_centers.show_author is null until someone sets it (null shows no author): the Freshdesk
-- import turns it on only while it is null, so it never undoes an admin's choice.
--
-- The article page reads its author's name as the help center reader. The reader reaches the
-- agents that wrote an article this help center holds, and only the columns of their name:
-- never email, roles or any other column. An older image ignores the columns.
ALTER TABLE agents ADD COLUMN public_name text
    CHECK (char_length(public_name) BETWEEN 1 AND 80 AND position('@' in public_name) = 0);
ALTER TABLE help_centers ADD COLUMN show_author boolean;

CREATE INDEX kb_articles_author_idx ON kb_articles(workspace_id, author_agent_id)
    WHERE author_agent_id IS NOT NULL;

SELECT secure_help_center_table('agents',
    'EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id = agents.workspace_id'
    ' AND a.author_agent_id = agents.id)', 'SELECT');
DO $$
BEGIN
    EXECUTE format('REVOKE SELECT ON agents FROM %I', reader_role());
    EXECUTE format('GRANT SELECT (workspace_id, id, display_name, public_name) ON agents TO %I',
        reader_role());
END
$$;
