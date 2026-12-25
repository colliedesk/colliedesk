-- acme's groups (issue #442): one with members (one removed here) and someone waiting to join, one
-- empty, one archived, conversations put there by every source, one taken out here, and a rule that
-- puts new conversations in a group.
INSERT INTO agent_groups (id, workspace_id, name, description, created_by_agent_id, created_at,
    updated_at, archived_at, archived_by_agent_id) VALUES
    (md5('grp-billing')::uuid, md5('ws-acme')::uuid, 'Billing', 'Invoices and refunds',
     md5('agent-acme-admin')::uuid, '2027-01-01 08:00:00+00', '2027-01-01 08:00:00+00', NULL, NULL),
    (md5('grp-tech')::uuid, md5('ws-acme')::uuid, 'Technical', '', NULL,
     '2027-01-01 08:00:00+00', '2027-01-01 08:00:00+00', NULL, NULL),
    (md5('grp-old')::uuid, md5('ws-acme')::uuid, 'Legacy', '', md5('agent-acme-admin')::uuid,
     '2027-01-01 08:00:00+00', '2027-01-01 09:00:00+00', '2027-01-01 09:00:00+00',
     md5('agent-acme-admin')::uuid);
INSERT INTO agent_group_members (workspace_id, group_id, agent_id, source, added_at, removed_at)
VALUES
    (md5('ws-acme')::uuid, md5('grp-billing')::uuid, md5('agent-acme-admin')::uuid, 'person',
     '2027-01-01 08:05:00+00', NULL),
    (md5('ws-acme')::uuid, md5('grp-old')::uuid, md5('agent-acme-admin')::uuid, 'import',
     '2027-01-01 08:05:00+00', '2027-01-01 09:00:00+00');
INSERT INTO agent_group_waiting (workspace_id, group_id, source, external_id, name, email, agent_id,
    dismissed_at) VALUES
    (md5('ws-acme')::uuid, md5('grp-billing')::uuid, 'freshdesk:account:1', '501', 'Ann',
     'ann@example.com', NULL, NULL),
    (md5('ws-acme')::uuid, md5('grp-old')::uuid, 'freshdesk:account:1', '502', 'Admin',
     'admin@example.com', md5('agent-acme-admin')::uuid, '2027-01-01 09:00:00+00');
UPDATE conversations SET group_id = md5('grp-billing')::uuid, group_source = 'person'
    WHERE id = md5('conv-acme-1')::uuid;
UPDATE conversations SET group_id = NULL, group_source = 'token'
    WHERE id = md5('conv-acme-2')::uuid;
UPDATE conversations SET group_id = md5('grp-tech')::uuid, group_source = 'import'
    WHERE id = md5('conv-acme-3')::uuid;
UPDATE conversations SET group_id = md5('grp-tech')::uuid, group_source = 'rule'
    WHERE id = md5('conv-acme-4')::uuid;
UPDATE conversations SET group_id = md5('grp-old')::uuid, group_source = 'split'
    WHERE id = md5('conv-acme-5')::uuid;
UPDATE arrival_rules SET group_id = md5('grp-billing')::uuid
    WHERE workspace_id = md5('ws-acme')::uuid;
