-- Whether a help center shows each topic's number of articles (#821): home cards and the
-- Solutions page show the count beside each topic and section name, and every home card ends
-- with "View all N". NULL is "nobody set it", which shows no number, like false: a Freshdesk
-- import turns it on only while it is NULL, so a re-run or a sync never turns back on what an
-- admin turned off. Existing help centers stay NULL, so their pages are unchanged. The help
-- center reader already reads help_centers (help-center-row-security).
ALTER TABLE help_centers ADD COLUMN show_article_counts boolean;
