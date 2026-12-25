-- Articles imported from Freshdesk before the import read its search title and description kept
-- them in source_meta->'seo_data'. A rerun of the import skips an article Freshdesk did not change,
-- so this fills them once, as the import cleans them (domain.CleanKBSEO): runs of white space
-- become one space, the ends are trimmed, and a value longer than the limit stays empty for a
-- person, never cut. A value that is not a string is ignored, as the import ignores it.
--
-- Only an article the import wrote last, as a rerun of the import decides
-- (store.KBImportedLastSQL), and only a field that is still empty: a change made in Colliedesk,
-- published or not, stays. The newest import version gets the same fields, so restoring it keeps
-- them. An older image reads the filled fields as if a person had set them.
WITH imported AS (
    SELECT a.workspace_id, a.id, a.source_meta->'seo_data' AS seo,
        a.seo_title AS old_title, a.seo_description AS old_description, v.version, v.kind
    FROM kb_articles a
    -- The newest version that holds the article's text: not a draft save, a review or a new author.
    CROSS JOIN LATERAL (
        SELECT n.version, n.kind FROM kb_article_versions n
        WHERE n.workspace_id = a.workspace_id AND n.article_id = a.id
            AND n.kind NOT IN ('draft', 'review_request', 'review_approve', 'review_changes',
                'review_withdraw', 'author_change')
        ORDER BY n.version DESC LIMIT 1
    ) v
    WHERE jsonb_typeof(a.source_meta->'seo_data') = 'object'
        AND (a.seo_title = '' OR a.seo_description = '')
        AND NOT EXISTS (
            SELECT 1 FROM kb_article_drafts d
            WHERE d.workspace_id = a.workspace_id AND d.article_id = a.id AND d.locale IS NULL
        )
), source AS (
    SELECT workspace_id, id, version, old_title, old_description,
        -- The class is what Go's unicode.IsSpace counts as white space (strings.Fields).
        btrim(regexp_replace(
            CASE WHEN jsonb_typeof(seo->'meta_title') = 'string'
                THEN seo->>'meta_title' ELSE '' END,
            '[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+',
            ' ', 'g'), ' ') AS title,
        btrim(regexp_replace(
            CASE WHEN jsonb_typeof(seo->'meta_description') = 'string'
                THEN seo->>'meta_description' ELSE '' END,
            '[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+',
            ' ', 'g'), ' ') AS description
    FROM imported
    WHERE kind = 'import'
), filled AS (
    SELECT workspace_id, id, version,
        CASE WHEN old_title <> '' THEN old_title
            WHEN char_length(title) <= 120 THEN title ELSE '' END AS seo_title,
        CASE WHEN old_description <> '' THEN old_description
            WHEN char_length(description) <= 320 THEN description ELSE '' END AS seo_description
    FROM source
), articles AS (
    UPDATE kb_articles a SET seo_title = f.seo_title, seo_description = f.seo_description
    FROM filled f
    WHERE a.workspace_id = f.workspace_id AND a.id = f.id
        AND (a.seo_title, a.seo_description) IS DISTINCT FROM (f.seo_title, f.seo_description)
    RETURNING a.workspace_id, a.id, f.version, a.seo_title, a.seo_description
), versions AS (
    UPDATE kb_article_versions v SET seo_title = a.seo_title, seo_description = a.seo_description
    FROM articles a
    WHERE v.workspace_id = a.workspace_id AND v.article_id = a.id AND v.version = a.version
)
-- Help center pages cached before the upgrade are stale, as after any knowledge base write.
UPDATE help_centers h SET content_version = h.content_version + 1, updated_at = clock_timestamp()
WHERE h.primary_help_center AND h.workspace_id IN (SELECT workspace_id FROM articles);
