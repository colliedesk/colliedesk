-- acme's help center shows each topic's number of articles; beta's never set it (NULL, no number).
UPDATE help_centers SET show_article_counts = true
WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center;
