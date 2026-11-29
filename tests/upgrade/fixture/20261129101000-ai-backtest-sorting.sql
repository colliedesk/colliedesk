-- acme's finished backtest sorted three conversations: an automated notice, one that needed a lookup,
-- typed Billing by the team and guessed Billing, and one whose sort failed; its sort task kept.
-- Values are fixture data.
UPDATE ai_backtest_runs SET sort_size = 3, sort_considered = 40, sort_marked_spam = 1, sort_types = '{Billing,Shipping}'
WHERE id = md5('abr-acme-1')::uuid;

INSERT INTO ai_backtest_sorted (workspace_id, run_id, conversation_id, position, state, error_code, automated, need, type_expected, type_guess,
        reason, cost_micro_usd, sorted_at, text_cleared_at) VALUES
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-1')::uuid, 1, 'sorted', NULL, false, 'lookup', 'Billing', 'Billing',
     'The customer asks where the order is.', 2600, '2026-11-28 09:00:10+00', '2026-11-28 09:02:00+00'),
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-2')::uuid, 2, 'sorted', NULL, true, NULL, NULL, NULL,
     'A delivery notice.', 2600, '2026-11-28 09:00:12+00', NULL),
    (md5('ws-acme')::uuid, md5('abr-acme-1')::uuid, md5('conv-acme-3')::uuid, 3, 'failed', 'refused', NULL, NULL, 'Shipping', NULL,
     NULL, NULL, NULL, NULL);

INSERT INTO ai_tasks (id, workspace_id, kind, conversation_id, automatic, state, attempts, next_run_at, created_at, started_at, finished_at, backtest_run_id) VALUES
    (md5('ait-acme-backtest-sort-1')::uuid, md5('ws-acme')::uuid, 'backtest_sort', md5('conv-acme-1')::uuid, false, 'done', 1,
     '2026-11-28 09:00:05+00', '2026-11-28 09:00:05+00', '2026-11-28 09:00:05+00', '2026-11-28 09:00:10+00', md5('abr-acme-1')::uuid);
