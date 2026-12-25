-- acme's conversation fields (issue #443): one of each type, an archived field that still holds a
-- value, a dropdown with an archived option, and values written by a person, a token and the import,
-- one of them cleared.
INSERT INTO conversation_fields (id, workspace_id, name, type, required_on_close, position,
    created_by_agent_id, created_at, updated_at, archived_at, archived_by_agent_id) VALUES
    (md5('cf-order')::uuid, md5('ws-acme')::uuid, 'Order number', 'text', true, 0,
     md5('agent-acme-admin')::uuid, '2026-12-27 08:00:00+00', '2026-12-27 08:00:00+00', NULL, NULL),
    (md5('cf-amount')::uuid, md5('ws-acme')::uuid, 'Amount', 'number', false, 1,
     md5('agent-acme-admin')::uuid, '2026-12-27 08:00:00+00', '2026-12-27 08:00:00+00', NULL, NULL),
    (md5('cf-product')::uuid, md5('ws-acme')::uuid, 'Product', 'dropdown', false, 2,
     md5('agent-acme-admin')::uuid, '2026-12-27 08:00:00+00', '2026-12-27 08:00:00+00', NULL, NULL),
    (md5('cf-renewal')::uuid, md5('ws-acme')::uuid, 'Renewal date', 'date', false, 3,
     md5('agent-acme-admin')::uuid, '2026-12-27 08:00:00+00', '2026-12-27 09:00:00+00',
     '2026-12-27 09:00:00+00', md5('agent-acme-admin')::uuid);
INSERT INTO conversation_field_options (id, workspace_id, field_id, label, position, archived_at) VALUES
    (md5('cfo-desk')::uuid, md5('ws-acme')::uuid, md5('cf-product')::uuid, 'Desk', 0, NULL),
    (md5('cfo-chair')::uuid, md5('ws-acme')::uuid, md5('cf-product')::uuid, 'Chair', 1,
     '2026-12-27 09:00:00+00');
INSERT INTO conversation_field_values (workspace_id, conversation_id, field_id, type, value_text,
    value_number, value_date, option_id, source, updated_by_agent_id, updated_at) VALUES
    (md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, md5('cf-order')::uuid, 'text', 'A-1024',
     NULL, NULL, NULL, 'person', md5('agent-acme-admin')::uuid, '2026-12-27 09:10:00+00'),
    (md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, md5('cf-amount')::uuid, 'number', NULL,
     123456789012345678, NULL, NULL, 'token', md5('agent-acme-admin')::uuid,
     '2026-12-27 09:10:00+00'),
    (md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, md5('cf-product')::uuid, 'dropdown', NULL,
     NULL, NULL, md5('cfo-chair')::uuid, 'import', NULL, '2026-12-27 09:10:00+00'),
    (md5('ws-acme')::uuid, md5('conv-acme-1')::uuid, md5('cf-renewal')::uuid, 'date', NULL,
     NULL, '2027-01-31', NULL, 'import', NULL, '2026-12-27 09:10:00+00'),
    (md5('ws-acme')::uuid, md5('conv-acme-2')::uuid, md5('cf-order')::uuid, 'text', NULL,
     NULL, NULL, NULL, 'person', md5('agent-acme-admin')::uuid, '2026-12-27 09:12:00+00');
