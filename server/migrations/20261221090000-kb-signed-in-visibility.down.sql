-- Removes the signed_in visibility. Every article and collection kept for signed-in customers
-- becomes agents only, so none is shown to more people than before; the ranks go back to 0
-- everyone, 1 help_chat, 2 agents, the most restrictive of several being the greatest.
ALTER TABLE help_center_request_sessions DROP COLUMN return_path;

DROP VIEW kb_help_center_shown_translations;
DROP VIEW kb_help_center_shown_articles;

UPDATE kb_articles SET visibility = 'agents' WHERE visibility = 'signed_in';
UPDATE kb_collections SET visibility = 'agents' WHERE visibility = 'signed_in';

ALTER TABLE kb_articles DROP CONSTRAINT kb_articles_visibility_check;
ALTER TABLE kb_articles ADD CONSTRAINT kb_articles_visibility_check
    CHECK (visibility IN ('everyone', 'help_chat', 'agents'));
ALTER TABLE kb_collections DROP CONSTRAINT kb_collections_visibility_check;
ALTER TABLE kb_collections ADD CONSTRAINT kb_collections_visibility_check
    CHECK (visibility IN ('everyone', 'help_chat', 'agents'));

CREATE OR REPLACE FUNCTION kb_visibility_rank(visibility text) RETURNS integer
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE visibility WHEN 'everyone' THEN 0 WHEN 'help_chat' THEN 1 ELSE 2 END;

CREATE OR REPLACE FUNCTION kb_visibility_name(visibility_rank integer) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE visibility_rank WHEN 0 THEN 'everyone' WHEN 1 THEN 'help_chat' ELSE 'agents' END;

DROP FUNCTION kb_help_center_audience_rank();

CREATE OR REPLACE FUNCTION kb_parents_visibility_rank(workspace uuid, parent uuid) RETURNS integer
    LANGUAGE plpgsql STABLE PARALLEL SAFE AS $$
DECLARE
    most integer;
    level_rank integer;
    next_parent uuid;
BEGIN
    FOR level IN 1..9 LOOP
        EXIT WHEN parent IS NULL;
        SELECT kb_visibility_rank(c.visibility), c.parent_id INTO level_rank, next_parent
        FROM kb_collections c
        WHERE c.workspace_id = workspace AND c.id = parent AND c.deleted_at IS NULL;
        EXIT WHEN NOT FOUND;
        most := GREATEST(most, level_rank);
        parent := next_parent;
    END LOOP;
    RETURN most;
END $$;

CREATE OR REPLACE VIEW kb_collection_visibility WITH (security_invoker = true) AS
SELECT c.workspace_id, c.id,
    GREATEST(kb_visibility_rank(c.visibility),
        kb_parents_visibility_rank(c.workspace_id, c.parent_id)) AS visibility_rank
FROM kb_collections c
WHERE c.deleted_at IS NULL;

CREATE OR REPLACE VIEW kb_article_collection_ranks WITH (security_invoker = true) AS
SELECT a.workspace_id, a.id AS article_id, COALESCE(v.visibility_rank, 2) AS visibility_rank
FROM kb_articles a
LEFT JOIN kb_collection_visibility v
    ON v.workspace_id = a.workspace_id AND v.id = a.collection_id
UNION ALL
SELECT x.workspace_id, x.article_id, v.visibility_rank
FROM kb_article_collections x
JOIN kb_collection_visibility v
    ON v.workspace_id = x.workspace_id AND v.id = x.collection_id;

CREATE OR REPLACE VIEW kb_article_visibility WITH (security_invoker = true) AS
SELECT a.workspace_id, a.id, a.status, a.deleted_at, r.collection_rank,
    GREATEST(kb_visibility_rank(a.visibility), r.collection_rank) AS visibility_rank
FROM kb_articles a
JOIN (SELECT workspace_id, article_id, max(visibility_rank) AS collection_rank
    FROM kb_article_collection_ranks GROUP BY workspace_id, article_id) r
    ON r.workspace_id = a.workspace_id AND r.article_id = a.id;

CREATE OR REPLACE VIEW kb_help_center_collection_ranks AS
SELECT c.workspace_id, c.id,
    GREATEST(kb_visibility_rank(c.visibility), COALESCE((
        -- The parents of this one collection, one lookup by key per level, nine levels up at most,
        -- stopping at the first parent in the trash, as kb_parents_visibility_rank does. A
        -- recursive query over every collection would be computed whole for each article read.
        WITH RECURSIVE up(parent_id, visibility_rank, depth) AS (
            SELECT p.parent_id, kb_visibility_rank(p.visibility), 1 FROM kb_collections p
            WHERE p.workspace_id = c.workspace_id AND p.id = c.parent_id AND p.deleted_at IS NULL
            UNION ALL
            SELECT p.parent_id, kb_visibility_rank(p.visibility), u.depth + 1
            FROM up u JOIN kb_collections p
                ON p.workspace_id = c.workspace_id AND p.id = u.parent_id AND p.deleted_at IS NULL
            WHERE u.depth < 9
        )
        SELECT max(visibility_rank) FROM up), 0)) AS visibility_rank
FROM kb_collections c
WHERE c.workspace_id = (SELECT NULLIF(current_setting('app.workspace_id', true), '')::uuid)
    AND c.deleted_at IS NULL;
