DROP TRIGGER IF EXISTS satisfaction_surveys_cancel ON conversation_status_changes;
DROP FUNCTION IF EXISTS satisfaction_surveys_cancel();
-- The requests sent are messages on their timelines and stay; their ratings go.
DROP TABLE satisfaction_surveys;
ALTER TABLE workspaces DROP COLUMN satisfaction_survey;
