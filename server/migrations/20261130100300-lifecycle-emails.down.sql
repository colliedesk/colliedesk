-- An older image sends no trial email sequence; the trial reminders go to every admin again.
ALTER TABLE agents DROP COLUMN trial_emails_off;
DROP TABLE lifecycle_start;
DROP TABLE lifecycle_pauses;
DROP TABLE lifecycle_emails;
