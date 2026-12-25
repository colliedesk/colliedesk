-- Fields and their values are what the team typed; an older image cannot show them, so they are not
-- dropped silently.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM conversation_fields)
        OR EXISTS (SELECT 1 FROM conversation_field_values)
    THEN
        RAISE EXCEPTION 'conversation fields exist (archived ones included); export what you need '
            'and delete them before rolling back';
    END IF;
END
$$;
DROP INDEX import_items_ticket_field;
DROP TABLE conversation_field_values;
DROP TABLE conversation_field_options;
DROP TABLE conversation_fields;
