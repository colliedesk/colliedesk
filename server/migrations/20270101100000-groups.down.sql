-- Groups, who is in them and which conversations they hold are the team's own work; an older image
-- cannot show them, so they are not dropped silently.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM agent_groups) THEN
        RAISE EXCEPTION 'groups exist (archived ones included); export what you need '
            'and delete them before rolling back';
    END IF;
END
$$;
DROP INDEX import_items_ticket_group;
ALTER TABLE arrival_rules DROP COLUMN group_id;
DROP INDEX conversations_group;
ALTER TABLE conversations DROP COLUMN group_id, DROP COLUMN group_source;
DROP TABLE agent_group_waiting;
DROP TABLE agent_group_members;
DROP TABLE agent_groups;
