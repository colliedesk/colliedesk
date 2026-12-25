DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channels WHERE type = 'help_center_request')
        OR EXISTS (SELECT 1 FROM conversations WHERE channel = 'help_center_request') THEN
        RAISE EXCEPTION 'help center requests rollback refused: '
            'request channels or their conversations exist';
    END IF;
END
$$;
DROP TABLE help_center_request_sessions;
DROP TABLE help_center_request_files;
DROP TABLE help_center_requests;
DROP INDEX channels_help_center_request_idx;
ALTER TABLE channels DROP CONSTRAINT channels_help_center_request_names_help_center,
    DROP CONSTRAINT channels_help_center_type,
    ADD CONSTRAINT channels_help_center_type
        CHECK (help_center_id IS NULL OR type IN ('help_chat', 'web_form'));
DELETE FROM channel_types WHERE type = 'help_center_request';
ALTER TABLE help_centers DROP CONSTRAINT help_centers_handle_not_a_route,
    ADD CONSTRAINT help_centers_handle_not_a_route
        CHECK (
            handle !~ '^[a-z]{2,3}(-[a-z0-9]{1,8})*$'
            AND handle NOT IN (
                'a', 'b', 'c', 'search', 'images', 'media', 'files', '_', 'robots.txt',
                'sitemap.xml', 'llms.txt', 'support', 'chat'
            )
        );
