-- The app role keeps help center searches again: the reader may no more add a search or record an
-- open, only a contact click, as before. The gap trigger runs as whoever writes the search again.
DO $$
BEGIN
    EXECUTE format('REVOKE INSERT (workspace_id, help_center_id, query, query_key, results) '
        'ON kb_searches FROM %I', reader_role());
    EXECUTE format('REVOKE SELECT (opened_article_id), UPDATE (opened_article_id) ON kb_searches '
        'FROM %I', reader_role());
END
$$;

DROP FUNCTION kb_searches_in_last_minute();

DROP TRIGGER kb_gap_search_logged ON kb_searches;
DROP FUNCTION kb_gap_search_logged();
CREATE FUNCTION kb_gap_search_logged() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO kb_gap_pending(workspace_id, kind, source_id)
        SELECT NEW.workspace_id, 'search_no_result', NEW.id::text
        WHERE EXISTS (SELECT 1 FROM workspaces w WHERE w.id = NEW.workspace_id);
    RETURN NULL;
END
$$;
CREATE TRIGGER kb_gap_search_logged AFTER INSERT ON kb_searches
    FOR EACH ROW WHEN (NEW.results = 0) EXECUTE FUNCTION kb_gap_search_logged();
