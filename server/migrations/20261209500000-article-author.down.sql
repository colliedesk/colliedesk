-- Removes article authors from the help center: the reader reaches agents no more, and no
-- member has a public name.
SELECT release_help_center_table('agents');
DROP INDEX kb_articles_author_idx;
ALTER TABLE help_centers DROP COLUMN show_author;
ALTER TABLE agents DROP COLUMN public_name;
