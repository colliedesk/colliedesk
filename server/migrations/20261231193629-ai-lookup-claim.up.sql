-- Which try at a draft asked for a lookup: the claim of its task then. A server that stops leaves a
-- call open, and only the claim tells it from one the running try waits for. An older image leaves
-- it empty, and its open calls are then not shown while the draft is written.
ALTER TABLE ai_lookup_calls ADD COLUMN claim_token uuid;
