-- beta turned its help center on: its refund rules article in Billing is public. It keeps a team
-- handbook for agents only, whose chargeback article sits three collections below it, where a view that
-- read only two parents up showed it on the help center (20261122031331). acme keeps an article for
-- help chat only.
--
-- acme's custom domain stopped proving its claim a day ago, as 20261028102052 says: its fixed date
-- has since passed the 7 days after which a server takes the domain back, so the failure moves to a
-- day before the upgrade and the upgraded server still serves acme's help center there.
UPDATE help_center_domains SET failing_since = now() - interval '1 day' WHERE workspace_id = md5('ws-acme')::uuid;
UPDATE help_centers SET enabled = true, title = 'Beta Docs', last_article_number = 4
WHERE workspace_id = md5('ws-beta')::uuid;
UPDATE help_centers SET last_article_number = 2 WHERE workspace_id = md5('ws-acme')::uuid;
INSERT INTO kb_collections (id, workspace_id, parent_id, name, slug, description, position, visibility, created_at, updated_at) VALUES
    (md5('kbc-beta-team')::uuid, md5('ws-beta')::uuid, NULL, 'Team handbook', 'team-handbook', 'For the support team', 3, 'agents',
     '2026-11-21 02:00:00+00', '2026-11-21 02:00:00+00'),
    (md5('kbc-beta-team-2')::uuid, md5('ws-beta')::uuid, md5('kbc-beta-team')::uuid, 'Refunds', 'refunds', '', 0, 'everyone',
     '2026-11-21 02:00:00+00', '2026-11-21 02:00:00+00'),
    (md5('kbc-beta-team-3')::uuid, md5('ws-beta')::uuid, md5('kbc-beta-team-2')::uuid, 'Disputes', 'disputes', '', 0, 'everyone',
     '2026-11-21 02:00:00+00', '2026-11-21 02:00:00+00'),
    (md5('kbc-beta-team-4')::uuid, md5('ws-beta')::uuid, md5('kbc-beta-team-3')::uuid, 'Chargebacks', 'chargebacks', '', 0, 'everyone',
     '2026-11-21 02:00:00+00', '2026-11-21 02:00:00+00');
INSERT INTO kb_articles (id, workspace_id, collection_id, number, title, slug, body_md, status, published_at, author_agent_id,
        visibility, created_at, updated_at) VALUES
    (md5('kba-beta-4')::uuid, md5('ws-beta')::uuid, md5('kbc-beta-team-4')::uuid, 4, 'Chargeback playbook', 'chargeback-playbook',
     'Answer a chargeback within seven days.', 'published', '2026-11-21 02:10:00+00', md5('agent-beta-admin')::uuid, 'everyone',
     '2026-11-21 02:10:00+00', '2026-11-21 02:10:00+00'),
    (md5('kba-acme-2')::uuid, md5('ws-acme')::uuid, md5('kbc-acme-1')::uuid, 2, 'Warranty claims', 'warranty-claims',
     'Send the serial number and a photo of the receipt.', 'published', '2026-11-21 02:20:00+00', md5('agent-acme-admin')::uuid, 'help_chat',
     '2026-11-21 02:20:00+00', '2026-11-21 02:20:00+00');
