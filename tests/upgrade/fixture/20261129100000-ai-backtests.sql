-- acme: a finished backtest on the team's own key, graded by the server's provider: one conversation
-- replayed and scored partly, citing an article and a past conversation, its grade's task kept.
-- beta: a run an agent cancelled before it started. Values are fixture data.
INSERT INTO ai_backtest_runs (id, workspace_id, state, error_code, trigger, knowledge, requested_size, sample_size, considered, eligible,
        kb_edited_after, draft_source, draft_provider_id, draft_provider_label, draft_model, draft_effort, judge_source, judge_provider_id,
        judge_provider_label, judge_model, grader_version, estimate_micro_usd, cost_micro_usd, requested_by_agent_id, requested_by_token_id,
        created_at, started_at, finished_at, email_sent_at, cancelled_by_agent_id) VALUES
    (md5('abr-acme-1')::uuid, md5('ws-acme')::uuid, 'finished', NULL, 'manual', 'as_of_reply', 200, 2, 3, 2, 1,
     'provider', md5('aip-acme-1')::uuid, 'Team key', 'claude-sonnet-5-5', 'medium', 'provider', md5('aip-acme-1')::uuid, 'Team key', 'claude-sonnet-5-5',
     'grade-1', 41000, 39500, md5('agent-acme-ben')::uuid, md5('session-acme-ben')::uuid,
     '2026-11-28 09:00:00+00', '2026-11-28 09:00:02+00', '2026-11-28 09:01:00+00', '2026-11-28 09:01:05+00', NULL),
    (md5('abr-beta-1')::uuid, md5('ws-beta')::uuid, 'cancelled', 'cancelled', 'import', 'current', 50, 0, 0, 0, 0,
     'server', NULL, 'Colliedesk AI', 'claude-haiku-5-5', 'low', 'server', NULL, 'Colliedesk AI', 'claude-haiku-5-5',
     'grade-1', NULL, NULL, NULL, NULL, '2026-11-28 10:00:00+00', NULL, '2026-11-28 10:00:30+00', NULL, md5('agent-beta-admin')::uuid);

INSERT INTO messages (id, workspace_id, conversation_id, author_agent_id, kind, body, created_at) VALUES
    (md5('msg-acme-backtest-2')::uuid, md5('ws-acme')::uuid, md5('conv-acme-2')::uuid, md5('agent-acme-ben')::uuid, 'outgoing', 'We refunded you.', '2026-10-23 10:00:00+00');

INSERT INTO ai_backtest_rows (workspace_id, run_id, conversation_id, position, reply_message_id, replay_at, state, error_code, draft_text, missing_info,
        reply_needed, warnings, source_count, draft_model, score, cause, reason, similarity, cost_micro_usd, provider_cost, has_missing_info, warning_count, draft_latency_ms, draft_cost_micro_usd, draft_provider_cost, drafted_at, scored_at, text_cleared_at) VALUES
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-1')::uuid, 1, md5('msg-acme-numbered')::uuid, '2026-10-22 10:05:00+00', 'scored', NULL,
     'Sorry for the wait, your order ships soon.', 'The tracking number', true, '[{"kind": "number", "value": "1234567"}]', 2, 'claude-sonnet-5-5',
     'partly', 'needed_lookup', 'The agent looked up the shipping date.', 0.412, 39500, 0.0123, true, 1, 2140, 21000, 0.0081, '2026-11-28 09:00:30+00', '2026-11-28 09:01:00+00',
     '2026-11-28 09:02:00+00'),
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-2')::uuid, 2, md5('msg-acme-backtest-2')::uuid, '2026-10-23 10:00:00+00', 'failed', 'refused',
     NULL, NULL, NULL, '[]', 0, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 0, NULL, NULL, NULL, NULL, NULL, NULL);

INSERT INTO ai_backtest_sources (workspace_id, run_id, conversation_id, position, kb_article_id, kb_locale, source_conversation_id) VALUES
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-1')::uuid, 1, md5('kba-acme-1')::uuid, 'fr', NULL),
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-1')::uuid, 2, NULL, NULL, md5('conv-acme-2')::uuid);

INSERT INTO ai_tasks (id, workspace_id, kind, conversation_id, automatic, state, attempts, next_run_at, created_at, started_at, finished_at, backtest_run_id) VALUES
    (md5('ait-acme-backtest-1')::uuid, md5('ws-acme')::uuid, 'backtest_judge', md5('conv-acme-1')::uuid, false, 'done', 1,
     '2026-11-28 09:00:31+00', '2026-11-28 09:00:31+00', '2026-11-28 09:00:31+00', '2026-11-28 09:01:00+00', md5('abr-acme-1')::uuid);
