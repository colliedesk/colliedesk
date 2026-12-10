-- beta opened a second help center for its mobile app at /mobile, which shows only the Mobile app
-- collection and its install article; the Billing collection stays on the primary. Readers searched
-- on both of beta's help centers and on acme's hardware one.
INSERT INTO help_centers (id, workspace_id, handle, primary_help_center, enabled, title, locale) VALUES
    (md5('hc-beta-2')::uuid, md5('ws-beta')::uuid, 'mobile', false, true, 'Beta Mobile', 'en');
INSERT INTO kb_collections (id, workspace_id, parent_id, name, slug, description, position, created_at, updated_at) VALUES
    (md5('kbc-beta-mobile')::uuid, md5('ws-beta')::uuid, NULL, 'Mobile app', 'mobile-app', 'The iOS and Android apps', 4,
     '2026-11-22 08:00:00+00', '2026-11-22 08:00:00+00');
-- A new top-level collection lands on the primary: this one is moved to the mobile help center.
DELETE FROM kb_collection_help_centers
WHERE workspace_id = md5('ws-beta')::uuid AND collection_id = md5('kbc-beta-mobile')::uuid;
INSERT INTO kb_collection_help_centers (workspace_id, collection_id, help_center_id, position) VALUES
    (md5('ws-beta')::uuid, md5('kbc-beta-mobile')::uuid, md5('hc-beta-2')::uuid, 0);
INSERT INTO kb_articles (id, workspace_id, collection_id, number, title, slug, body_md, status, published_at, author_agent_id,
        created_at, updated_at) VALUES
    (md5('kba-beta-5')::uuid, md5('ws-beta')::uuid, md5('kbc-beta-mobile')::uuid, 5, 'Install the app', 'install-the-app',
     'Find Beta in the App Store or on Google Play.', 'published', '2026-11-22 08:10:00+00', md5('agent-beta-cy')::uuid,
     '2026-11-22 08:10:00+00', '2026-11-22 08:10:00+00');
UPDATE help_centers SET last_article_number = 5 WHERE workspace_id = md5('ws-beta')::uuid AND primary_help_center;
INSERT INTO kb_searches (workspace_id, help_center_id, query, query_key, results, opened_article_id, created_at) VALUES
    (md5('ws-beta')::uuid, (SELECT id FROM help_centers WHERE workspace_id = md5('ws-beta')::uuid AND primary_help_center),
     'refund rules', 'refund rules', 1, md5('kba-beta-3')::uuid, '2026-11-22 08:20:00+00'),
    (md5('ws-beta')::uuid, md5('hc-beta-2')::uuid, 'install', 'install', 1, md5('kba-beta-5')::uuid, '2026-11-22 08:21:00+00'),
    (md5('ws-acme')::uuid, md5('hc-acme-2')::uuid, 'warranty', 'warranty', 0, NULL, '2026-11-22 08:22:00+00');
