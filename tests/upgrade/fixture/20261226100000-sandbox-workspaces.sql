-- acme's sandbox (issue #116): a workspace of its own pointing at acme, its Ada signed in to it from
-- her acme session, and the complimentary plan that keeps it off the trial clock.
INSERT INTO workspaces (id, slug, name, timezone, sandbox_of, sandbox_seeded_at, sandbox_filling_until,
    created_at, trial_ends_at) VALUES
    (md5('ws-acme-sandbox')::uuid, 'acme-sandbox', 'Acme Support', 'Europe/Berlin', md5('ws-acme')::uuid,
     '2026-12-22 09:00:01+00', '2026-12-22 09:02:00+00', '2026-12-22 09:00:00+00', '2126-12-22 09:00:00+00');
INSERT INTO agents (id, workspace_id, email, display_name, role, created_at) VALUES
    (md5('agent-acme-sandbox-ada')::uuid, md5('ws-acme-sandbox')::uuid, 'owner@acme.example', 'Ada Owner', 'admin',
     '2026-12-22 09:00:00+00');
INSERT INTO sessions (id, workspace_id, agent_id, token_hash, role_ceiling, label, created_at, last_seen_at, expires_at,
    opened_from_session_id) VALUES
    (md5('session-acme-sandbox')::uuid, md5('ws-acme-sandbox')::uuid, md5('agent-acme-sandbox-ada')::uuid,
     sha256('fixture-session-sandbox'), 'admin', 'Firefox on Linux', '2026-12-22 09:01:00+00', '2026-12-22 09:01:00+00',
     now() + interval '20 days', md5('session-acme-admin')::uuid);
INSERT INTO workspace_comp_plans (workspace_id, plan, granted_by, granted_at) VALUES
    (md5('ws-acme-sandbox')::uuid, 'team25', 'sandbox', '2026-12-22 09:00:00+00');
