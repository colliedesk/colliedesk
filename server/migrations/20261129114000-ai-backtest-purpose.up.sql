-- A replay of past conversations started to check the workspace for auto-answer (#281,
-- docs/user/ai.md "AI sends by itself"): "Run the replay" marks its run auto_answer_gate. Only such
-- runs prove the workspace's gate, and only they skip the conversations an earlier one answered
-- wrong; a backtest people start themselves stays a backtest and changes nothing in auto-answer.
-- An older image ignores the column.
ALTER TABLE ai_backtest_runs
    ADD COLUMN purpose text NOT NULL DEFAULT 'backtest'
        CHECK (purpose IN ('backtest', 'auto_answer_gate'));

CREATE INDEX ai_backtest_runs_gate ON ai_backtest_runs(workspace_id, finished_at DESC)
    WHERE purpose = 'auto_answer_gate';
