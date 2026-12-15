-- acme's Freshdesk import offered drafts for its most frequent questions; one was drafted, one waits.
INSERT INTO kb_import_drafts (id, workspace_id, source, import_finished_at, status, conversations_read,
        collection_id, cost_micro_usd, started_by_agent_id, started_at, finished_at, created_at, chosen, ended) VALUES
    (md5('kbid-acme-1')::uuid, md5('ws-acme')::uuid, 'freshdesk:account:acme', '2026-12-15 09:00:00+00',
        'done', 42, md5('kbc-acme-1')::uuid, 12000, md5('agent-acme-ben')::uuid, '2026-12-15 09:10:00+00',
        '2026-12-15 09:12:00+00', '2026-12-15 09:00:00+00', 1, 1);
INSERT INTO kb_import_draft_topics (workspace_id, run_id, gap_id, rank, conversations, askers, status,
        kb_article_id) VALUES
    (md5('ws-acme')::uuid, md5('kbid-acme-1')::uuid, md5('gap-acme-3')::uuid, 1, 9, 7, 'drafted',
        md5('kba-acme-1')::uuid);
-- A later run of the import offered two new topics; an agent token started them, a person stopped
-- the run after the first one failed when the included AI ran out, and folded the offer.
INSERT INTO kb_import_drafts (id, workspace_id, source, import_finished_at, status, stop_reason,
        conversations_read, collection_id, cost_micro_usd, hidden_at, started_by_token_id, started_at,
        finished_at, created_at, chosen, ended, stopped_by_agent_id) VALUES
    (md5('kbid-acme-2')::uuid, md5('ws-acme')::uuid, 'freshdesk:account:acme', '2026-12-15 10:00:00+00',
        'stopped', 'stopped', 44, md5('kbc-acme-1')::uuid, 6000, '2026-12-15 10:20:00+00',
        md5('token-acme-read')::uuid, '2026-12-15 10:05:00+00', '2026-12-15 10:06:00+00',
        '2026-12-15 10:00:00+00', 1, 1, md5('agent-acme-ben')::uuid);
INSERT INTO ai_tasks (id, workspace_id, kind, automatic, requested_by_token_id, state, attempts, next_run_at,
        error_code, created_at, started_at, finished_at, kb_import_draft_id) VALUES
    (md5('task-acme-kbid-2')::uuid, md5('ws-acme')::uuid, 'kb_import_draft', false, md5('token-acme-read')::uuid,
        'failed', 1, '2026-12-15 10:05:00+00', 'ai_allowance_reached', '2026-12-15 10:05:00+00',
        '2026-12-15 10:05:01+00', '2026-12-15 10:06:00+00', md5('kbid-acme-2')::uuid);
INSERT INTO kb_import_draft_topics (workspace_id, run_id, gap_id, rank, conversations, askers, status,
        ai_task_id, error_code) VALUES
    (md5('ws-acme')::uuid, md5('kbid-acme-2')::uuid, md5('gap-acme-1')::uuid, 1, 3, 3, 'failed',
        md5('task-acme-kbid-2')::uuid, 'ai_allowance_reached');
