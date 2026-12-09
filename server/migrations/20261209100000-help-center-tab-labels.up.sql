-- The header's Home and Solutions as an admin names them, shown on the pages of the help
-- center's primary language; null is the translated word, which every other language keeps.
-- One label, not one per language: the Freshdesk import reads one, and the translations stay
-- for the rest. The server trims a label and refuses control characters; the checks here keep
-- any other writer to the bounds.
ALTER TABLE help_centers
    ADD COLUMN home_label text CHECK (char_length(home_label) BETWEEN 1 AND 40),
    ADD COLUMN solutions_label text CHECK (char_length(solutions_label) BETWEEN 1 AND 40);
