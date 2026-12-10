-- The public site keeps a help center search, and the article opened from it, as the reader of the
-- help center it serves (#787), not as the app role: a public request adds one row and needs no
-- more. Row security already keeps the reader to the rows of its own help center (help_center_id)
-- and workspace (workspace_id), so it may add a search of that help center only.
--
-- The reader may insert the columns a search is kept with, never its id, time, open or contact
-- click. It may read and set opened_article_id, the article opened from a search of its own help
-- center (the first open only, so it reads the column); it still never reads the stored words.
--
-- The cap on searches kept a minute counts the whole workspace, every help center, which the reader
-- cannot see: kb_searches_in_last_minute() counts them as the app role, for the workspace of the
-- transaction only, and returns a number, never a row. A search that found nothing queues a gap
-- through kb_gap_search_logged(), which writes kb_gap_pending, out of the reader's reach: it now
-- runs as the app role too and, like the vote trigger, queues only inside the search's own
-- workspace transaction. Restored with --no-owner, both functions belong to the restoring
-- superuser; each still reads or writes only the workspace in app.workspace_id.
DO $$
BEGIN
    EXECUTE format('GRANT INSERT (workspace_id, help_center_id, query, query_key, results) '
        'ON kb_searches TO %I', reader_role());
    EXECUTE format('GRANT SELECT (opened_article_id), UPDATE (opened_article_id) '
        'ON kb_searches TO %I', reader_role());
END
$$;

CREATE FUNCTION kb_searches_in_last_minute() RETURNS integer LANGUAGE sql STABLE SECURITY DEFINER
AS $$
    SELECT count(*)::integer FROM kb_searches
    WHERE workspace_id = (SELECT NULLIF(current_setting('app.workspace_id', true), '')::uuid)
        AND created_at > now() - interval '1 minute';
$$;

CREATE OR REPLACE FUNCTION kb_gap_search_logged() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
AS $$
BEGIN
    INSERT INTO kb_gap_pending(workspace_id, kind, source_id)
        SELECT NEW.workspace_id, 'search_no_result', NEW.id::text
        WHERE NEW.workspace_id
                = (SELECT NULLIF(current_setting('app.workspace_id', true), '')::uuid)
            AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = NEW.workspace_id);
    RETURN NULL;
END
$$;

-- Both functions belong to the app role, with a fixed search path, as kb_gap_vote_changed() does. A
-- new owner needs CREATE on the schema; the app role has it only for these statements.
DO $$
BEGIN
    EXECUTE format('ALTER FUNCTION kb_searches_in_last_minute() SET search_path = %I, pg_temp',
        current_schema());
    EXECUTE format('ALTER FUNCTION kb_gap_search_logged() SET search_path = %I, pg_temp',
        current_schema());
    EXECUTE format('GRANT CREATE ON SCHEMA %I TO %I', current_schema(), app_role());
    EXECUTE format('ALTER FUNCTION kb_searches_in_last_minute() OWNER TO %I', app_role());
    EXECUTE format('ALTER FUNCTION kb_gap_search_logged() OWNER TO %I', app_role());
    EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM %I', current_schema(), app_role());
    EXECUTE format('GRANT EXECUTE ON FUNCTION kb_searches_in_last_minute() TO %I', reader_role());
END
$$;
REVOKE EXECUTE ON FUNCTION kb_searches_in_last_minute(), kb_gap_search_logged() FROM PUBLIC;
