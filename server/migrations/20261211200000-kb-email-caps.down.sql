DROP TABLE kb_email_drops;
DROP INDEX kb_email_articles_sender_idx;
DROP INDEX kb_email_articles_recent_idx;
ALTER TABLE kb_email_articles DROP COLUMN sender_agent_id;
