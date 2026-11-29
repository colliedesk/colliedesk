-- acme ran again on the conversations of its finished backtest with today's articles, comparing two
-- models: the first finished, showing the earlier run's sorting; the second was cancelled before it
-- started. Values are fixture data.
INSERT INTO ai_backtest_runs (id, workspace_id, group_id, group_position, sample_of_run_id, sorting_run_id, state, error_code, trigger, knowledge,
        requested_size, sample_size, considered, eligible, kb_edited_after, draft_source, draft_provider_id, draft_provider_label, draft_model, draft_effort,
        judge_source, judge_provider_id, judge_provider_label, judge_model, grader_version, estimate_micro_usd, cost_micro_usd, requested_by_agent_id,
        requested_by_token_id, created_at, started_at, finished_at, email_sent_at) VALUES
    (md5('abr-acme-2')::uuid, md5('ws-acme')::uuid, md5('abr-acme-2')::uuid, 1, md5('abr-acme-1')::uuid, md5('abr-acme-1')::uuid, 'finished', NULL, 'manual', 'current',
     2, 2, 3, 2, 0, 'server', NULL, 'Colliedesk AI', 'claude-haiku-5-5', 'low', 'provider', md5('aip-acme-1')::uuid, 'Team key', 'claude-sonnet-5-5',
     'grade-1', 20000, 18000, md5('agent-acme-ben')::uuid, md5('session-acme-ben')::uuid,
     '2026-11-28 11:00:00+00', '2026-11-28 11:00:01+00', '2026-11-28 11:02:00+00', '2026-11-28 11:02:05+00'),
    (md5('abr-acme-3')::uuid, md5('ws-acme')::uuid, md5('abr-acme-2')::uuid, 2, md5('abr-acme-1')::uuid, md5('abr-acme-1')::uuid, 'cancelled', 'cancelled', 'manual', 'current',
     2, 2, 3, 2, 0, 'server', NULL, 'Colliedesk AI', 'claude-sonnet-5-5', 'medium', 'provider', md5('aip-acme-1')::uuid, 'Team key', 'claude-sonnet-5-5',
     'grade-1', 30000, NULL, md5('agent-acme-ben')::uuid, NULL, '2026-11-28 11:00:00+00', NULL, '2026-11-28 11:00:30+00', NULL);
