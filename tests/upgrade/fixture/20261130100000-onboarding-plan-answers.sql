-- acme answered every About your team question; beta skipped them; cobalt is a self-hosted
-- workspace that answered one.
UPDATE workspace_onboarding SET agent_count = 5, current_tool = 'freshdesk',
    tickets_per_month = '100_500', renewal_month = '2026-12-01', pain = 'cost',
    answers_updated_at = '2026-11-30 10:00:00+00'
    WHERE workspace_id = md5('ws-acme')::uuid;
UPDATE workspace_onboarding SET agent_count = 2, current_tool = 'email_only',
    tickets_per_month = 'under_100', renewal_month = '2027-03-01', pain = 'slow_replies',
    answers_updated_at = '2026-11-30 10:05:00+00'
    WHERE workspace_id = md5('ws-beta')::uuid;
INSERT INTO workspace_onboarding (workspace_id, created_at, agent_count, current_tool,
    tickets_per_month, renewal_month, pain, answers_updated_at, cloud_signup, goal, role, source,
    utm_source, utm_medium, utm_campaign, utm_content, utm_term, ttclid, fbclid, click_id_seen_at,
    referrer_host) VALUES
    (md5('ws-cobalt')::uuid, '2026-11-30 10:10:00+00', 3, 'helpscout', 'over_2000', '2027-01-01',
    'other', '2026-11-30 10:10:00+00', false, 'other', 'other', 'other', 'x', 'y', 'z', 'w', 'v',
    't', 'f', '2026-11-30 10:10:00+00', 'example.com');
