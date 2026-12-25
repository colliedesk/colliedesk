-- Nothing a person typed is lost: links and the record of emails sent go with their tables, and
-- invites made by this version stop signing anyone in.
DROP TABLE invite_emails;
DROP TABLE invite_link_tokens;
ALTER TABLE pairing_links DROP COLUMN opened_at;
