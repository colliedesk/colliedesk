-- The contact link of a help center (#804). contact_off turns it off on every page, whatever
-- contact_url says; while it is on and contact_url is null, the pages link the support address of
-- the workspace's default email channel. An older image ignores the column and shows contact_url
-- only, as before.
--
-- kb_searches.contacted_at is when the reader of a search that found nothing clicked the contact
-- link under it (the first click, within 24 hours). The public site writes it as the help center
-- reader, so the reader now reaches the rows of its own help center: it may read the columns that
-- find the row and update contacted_at alone, never the stored search words or the opened article.
-- The app role is unchanged: logging a search and the report stay on it.
ALTER TABLE help_centers ADD COLUMN contact_off boolean NOT NULL DEFAULT false;
ALTER TABLE kb_searches ADD COLUMN contacted_at timestamptz;

SELECT secure_help_center_table('kb_searches',
    $$help_center_id = (SELECT NULLIF(current_setting('app.help_center_id', true), '')::uuid)$$,
    'SELECT', 'UPDATE');
DO $$
BEGIN
    EXECUTE format('REVOKE SELECT, UPDATE ON kb_searches FROM %I', reader_role());
    EXECUTE format('GRANT SELECT (workspace_id, id, help_center_id, results, created_at, '
        'contacted_at) ON kb_searches TO %I', reader_role());
    EXECUTE format('GRANT UPDATE (contacted_at) ON kb_searches TO %I', reader_role());
END
$$;
