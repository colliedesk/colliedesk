-- Ben gave a first and last name, and his display name stays the one he had; beta's admin was asked
-- for a name and pressed Not now. Everyone else was never asked.
UPDATE agents SET first_name = 'Ben', last_name = 'Okafor' WHERE id = md5('agent-acme-ben')::uuid;
UPDATE agents SET name_asked_at = '2026-12-30 15:00:00+00' WHERE id = md5('agent-beta-admin')::uuid;
