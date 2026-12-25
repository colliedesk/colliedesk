-- Says who placed a collection on a help center: the Freshdesk import (true) or a person (false).
-- An import run again takes a collection off the primary help center once Freshdesk shows its
-- category only on another portal (#768), but only where the import put it there: a placement a
-- person chose stays. The default is a person, so every writer that does not know this column (a
-- person's "Shown on", the trigger that places a new top-level collection, an older image after a
-- rollback) keeps its placement. See docs/internals/freshdesk-import.md, "Several portals".
ALTER TABLE kb_collection_help_centers
    ADD COLUMN placed_by_import boolean NOT NULL DEFAULT false;

-- Placements made before this column are the import's when nobody could have chosen them since:
-- the collection is a category an in-app import of the account made (done in its ledger), and the
-- collection was last changed before the account's first import job started. An import writes the
-- collection's Freshdesk timestamps, which are older, and never moves them later; a person who
-- saves "Shown on" moves updated_at to that moment. The primary row counts, and so does each help
-- center the ledger lists as one the import added (meta.help_centers), so undo can still give a
-- collection back to the primary. An import from the command line writes no job: its placements
-- stay a person's, and the import keeps them, as before, unless the account was later imported in
-- the app too. Then a "Shown on" saved between the two counts as the import's (nothing records when
-- a placement was made); the run that takes such a collection off the primary lists it, and undo
-- or the "Shown on" setting puts it back. A restricted visibility moves updated_at too, so such a
-- collection also stays a person's: the safe side.
UPDATE kb_collection_help_centers p SET placed_by_import = true
FROM import_items i, kb_collections c, help_centers h
WHERE i.workspace_id = p.workspace_id AND i.target_id = p.collection_id
    AND i.entity = 'kb_category' AND i.status = 'done'
    AND c.workspace_id = p.workspace_id AND c.id = p.collection_id AND c.parent_id IS NULL
    AND h.workspace_id = p.workspace_id AND h.id = p.help_center_id
    AND (h.primary_help_center
        OR COALESCE(i.meta -> 'help_centers', '[]'::jsonb) ? p.help_center_id::text)
    AND c.updated_at < (
        SELECT min(j.created_at) FROM import_jobs j
        WHERE j.workspace_id = i.workspace_id AND j.kind = 'import'
            AND j.account_source = i.source
    );
