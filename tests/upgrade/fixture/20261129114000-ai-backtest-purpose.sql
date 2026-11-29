-- acme's finished backtest was started by "Run the replay": it checks the workspace for auto-answer.
-- Values are fixture data.
UPDATE ai_backtest_runs SET purpose = 'auto_answer_gate' WHERE id = md5('abr-acme-1')::uuid;
