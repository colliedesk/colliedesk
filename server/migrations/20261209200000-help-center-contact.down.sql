-- Removes the contact switch and the contact clicks of searches; the reader reaches kb_searches no
-- more. Every help center shows contact_url only, as before.
SELECT release_help_center_table('kb_searches');
ALTER TABLE kb_searches DROP COLUMN contacted_at;
ALTER TABLE help_centers DROP COLUMN contact_off;
