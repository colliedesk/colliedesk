-- A fourth visibility, signed_in (#343): customers signed in to My requests on the help center
-- read the article there; nobody else does, and help chat never uses it. docs/internals/
-- knowledge-base.md, "Visibility".
--
-- signed_in and help_chat do not compare: help_chat has no page but answers everyone, signed_in
-- has a page for the customers who signed in. A rank is now a set of two restrictions, one bit
-- each: 1 no page on the help center, 2 not for a visitor who did not sign in. everyone is 0,
-- help_chat 1, signed_in 2 and agents 3, both. The most restrictive of several is their bitwise
-- OR, so signed_in with help_chat is agents. Ranks are only computed, never stored: agents moving
-- from 2 to 3 changes no row. The help chat views keep "rank <= 1" and "> 1": with 0 to 3 that is
-- the same test as "rank & 2 = 0" and "<> 0"; the public ones keep "= 0" and "> 0".
--
-- kb_help_center_shown_articles and kb_help_center_shown_translations are what a visitor of a help
-- center reads: the public articles, and the signed_in ones too while app.help_center_signed_in is
-- on. Only the help center sets it, for a visitor whose session of My requests it checked
-- (database.WithSignedInVisitor). sitemap.xml, llms.txt, the .md copies and structured data keep
-- reading the public views. Like the public views they belong to the app role.
--
-- help_center_request_sessions.return_path keeps where a sign-in link asked from an article page
-- leads back to.
--
-- No existing row changes.
ALTER TABLE kb_articles DROP CONSTRAINT kb_articles_visibility_check;
ALTER TABLE kb_articles ADD CONSTRAINT kb_articles_visibility_check
    CHECK (visibility IN ('everyone', 'help_chat', 'signed_in', 'agents'));
ALTER TABLE kb_collections DROP CONSTRAINT kb_collections_visibility_check;
ALTER TABLE kb_collections ADD CONSTRAINT kb_collections_visibility_check
    CHECK (visibility IN ('everyone', 'help_chat', 'signed_in', 'agents'));

-- 0 everyone, 1 help_chat, 2 signed_in, 3 agents; NULL and anything else 3.
CREATE OR REPLACE FUNCTION kb_visibility_rank(visibility text) RETURNS integer
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE visibility WHEN 'everyone' THEN 0 WHEN 'help_chat' THEN 1
        WHEN 'signed_in' THEN 2 ELSE 3 END;

CREATE OR REPLACE FUNCTION kb_visibility_name(visibility_rank integer) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE visibility_rank WHEN 0 THEN 'everyone' WHEN 1 THEN 'help_chat'
        WHEN 2 THEN 'signed_in' ELSE 'agents' END;

-- The rank a help center visitor may also read besides 0: 2 (signed_in) when the help center
-- checked their session of My requests, else 0 again.
CREATE FUNCTION kb_help_center_audience_rank() RETURNS integer
    LANGUAGE sql STABLE PARALLEL SAFE
    RETURN CASE WHEN current_setting('app.help_center_signed_in', true) = 'on' THEN 2 ELSE 0 END;

CREATE OR REPLACE FUNCTION kb_parents_visibility_rank(workspace uuid, parent uuid)
    RETURNS integer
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
        most := COALESCE(most, 0) | level_rank;
        parent := next_parent;
    END LOOP;
    RETURN most;
END $$;

CREATE OR REPLACE VIEW kb_collection_visibility WITH (security_invoker = true) AS
SELECT c.workspace_id, c.id,
    kb_visibility_rank(c.visibility)
        | COALESCE(kb_parents_visibility_rank(c.workspace_id, c.parent_id), 0) AS visibility_rank
FROM kb_collections c
WHERE c.deleted_at IS NULL;

CREATE OR REPLACE VIEW kb_article_collection_ranks WITH (security_invoker = true) AS
SELECT a.workspace_id, a.id AS article_id, COALESCE(v.visibility_rank, 3) AS visibility_rank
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
    kb_visibility_rank(a.visibility) | r.collection_rank AS visibility_rank
FROM kb_articles a
JOIN (SELECT workspace_id, article_id, bit_or(visibility_rank) AS collection_rank
    FROM kb_article_collection_ranks GROUP BY workspace_id, article_id) r
    ON r.workspace_id = a.workspace_id AND r.article_id = a.id;

CREATE OR REPLACE VIEW kb_help_center_collection_ranks AS
SELECT c.workspace_id, c.id,
    kb_visibility_rank(c.visibility) | COALESCE((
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
        SELECT bit_or(visibility_rank) FROM up), 0) AS visibility_rank
FROM kb_collections c
WHERE c.workspace_id = (SELECT NULLIF(current_setting('app.workspace_id', true), '')::uuid)
    AND c.deleted_at IS NULL;

-- kb_help_center_public_articles with the signed_in rank allowed too while the help center says
-- its visitor signed in. Its collections may be 0 or that rank; an article's own visibility is
-- compared by name, as in the public view. With app.help_center_signed_in off it returns exactly
-- the public view's rows.
CREATE VIEW kb_help_center_shown_articles AS
SELECT a.workspace_id, a.id FROM kb_articles a
WHERE a.workspace_id = (SELECT NULLIF(current_setting('app.workspace_id', true), '')::uuid)
    AND a.status = 'published' AND a.deleted_at IS NULL
    AND a.visibility IN ('everyone', (SELECT kb_visibility_name(kb_help_center_audience_rank())))
    AND EXISTS (SELECT 1 FROM kb_help_center_collection_ranks h
        WHERE h.workspace_id = a.workspace_id AND h.id = a.collection_id
            AND h.visibility_rank IN (0, (SELECT kb_help_center_audience_rank())))
    AND NOT EXISTS (SELECT 1 FROM kb_article_collections x
        JOIN kb_help_center_collection_ranks v
            ON v.workspace_id = x.workspace_id AND v.id = x.collection_id
        WHERE x.workspace_id = a.workspace_id AND x.article_id = a.id
            AND v.visibility_rank NOT IN (0, (SELECT kb_help_center_audience_rank())));

CREATE VIEW kb_help_center_shown_translations AS
SELECT t.workspace_id, t.article_id, t.locale FROM kb_article_translations t
WHERE t.workspace_id = (SELECT NULLIF(current_setting('app.workspace_id', true), '')::uuid)
    AND t.status = 'published' AND t.deleted_at IS NULL
    AND EXISTS (SELECT 1 FROM kb_help_center_shown_articles a
        WHERE a.workspace_id = t.workspace_id AND a.id = t.article_id);

DO $$
DECLARE
    view_name text;
BEGIN
    -- A new owner needs CREATE on the schema; the app role has it only for these statements.
    EXECUTE format('GRANT CREATE ON SCHEMA %I TO %I', current_schema(), app_role());
    FOREACH view_name IN ARRAY ARRAY['kb_help_center_shown_articles',
        'kb_help_center_shown_translations']
    LOOP
        EXECUTE format('ALTER VIEW %I OWNER TO %I', view_name, app_role());
        EXECUTE format('GRANT SELECT ON %I TO %I', view_name, reader_role());
    END LOOP;
    EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM %I', current_schema(), app_role());
END
$$;

ALTER TABLE help_center_request_sessions ADD COLUMN return_path text
    CHECK (return_path IS NULL OR (char_length(return_path) BETWEEN 1 AND 500
        AND left(return_path, 1) = '/' AND left(return_path, 2) <> '//'));
