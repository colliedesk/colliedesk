-- A support person's first and last name (#1028). The assignee list shows the first name;
-- display_name stays the full name and is not touched: nothing is guessed by splitting it, so
-- everyone already in a workspace starts with both empty.
--
-- name_asked_at is when a person without a name answered the web app's question for one, with a
-- name or with Not now. Null: they were never asked.
--
-- An older image ignores the columns; the people it adds get the defaults.
ALTER TABLE agents
    ADD COLUMN first_name text NOT NULL DEFAULT '' CHECK (char_length(first_name) <= 80),
    ADD COLUMN last_name text NOT NULL DEFAULT '' CHECK (char_length(last_name) <= 80),
    ADD COLUMN name_asked_at timestamptz;
