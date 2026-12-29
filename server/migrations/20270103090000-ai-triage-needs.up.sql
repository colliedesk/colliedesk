-- What the customer asks the team for, in a triage suggestion: a list of short lines, generated
-- from the customer's message and erased with the reason. Suggestions made before have none.
ALTER TABLE ai_triage_suggestions
    ADD COLUMN needs jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(needs) = 'array');
