-- Conversation fields (#443, docs/internals/conversation-fields.md): fields a team keeps on every
-- conversation (Order number, Product, Plan), their dropdown options and each conversation's
-- values.
-- An older image ignores the new tables; a field is archived rather than removed, so no value goes.
CREATE TABLE conversation_fields (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    type text NOT NULL CHECK (type IN ('text', 'number', 'dropdown', 'date')),
    required_on_close boolean NOT NULL DEFAULT false,
    position integer NOT NULL,
    created_by_agent_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    archived_by_agent_id uuid,
    UNIQUE (workspace_id, id),
    UNIQUE (workspace_id, id, type),
    FOREIGN KEY (workspace_id, created_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (created_by_agent_id),
    FOREIGN KEY (workspace_id, archived_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (archived_by_agent_id)
);
CREATE UNIQUE INDEX conversation_fields_name ON conversation_fields(workspace_id, lower(name))
    WHERE archived_at IS NULL;

CREATE TABLE conversation_field_options (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    field_id uuid NOT NULL,
    label text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 500),
    position integer NOT NULL,
    archived_at timestamptz,
    UNIQUE (workspace_id, field_id, id),
    UNIQUE (workspace_id, field_id, label),
    FOREIGN KEY (workspace_id, field_id) REFERENCES conversation_fields(workspace_id, id)
        ON DELETE CASCADE
);

-- A row with no value is one that was cleared here: it keeps its source, so an import does not fill
-- it again. Every reader treats it as empty.
CREATE TABLE conversation_field_values (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id uuid NOT NULL,
    field_id uuid NOT NULL,
    type text NOT NULL,
    value_text text CHECK (char_length(value_text) BETWEEN 1 AND 10000),
    value_number numeric,
    value_date date,
    option_id uuid,
    source text NOT NULL CHECK (source IN ('person', 'token', 'import')),
    updated_by_agent_id uuid,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, conversation_id, field_id),
    FOREIGN KEY (workspace_id, conversation_id) REFERENCES conversations(workspace_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, field_id, type)
        REFERENCES conversation_fields(workspace_id, id, type) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, field_id, option_id)
        REFERENCES conversation_field_options(workspace_id, field_id, id),
    FOREIGN KEY (workspace_id, updated_by_agent_id) REFERENCES agents(workspace_id, id)
        ON DELETE SET NULL (updated_by_agent_id),
    CHECK (num_nonnulls(value_text, value_number, value_date, option_id) <= 1),
    CHECK ((value_text IS NULL OR type = 'text') AND (value_number IS NULL OR type = 'number')
        AND (value_date IS NULL OR type = 'date') AND (option_id IS NULL OR type = 'dropdown'))
);
-- Counting a field's conversations and filtering by an option.
CREATE INDEX conversation_field_values_field
    ON conversation_field_values(workspace_id, field_id, option_id);
-- Which fields an import made (the field list says so), without reading the whole ledger.
CREATE INDEX import_items_ticket_field ON import_items(workspace_id, target_id)
    WHERE entity = 'ticket_field';

SELECT secure_workspace_table('conversation_fields');
SELECT secure_workspace_table('conversation_field_options');
SELECT secure_workspace_table('conversation_field_values');
