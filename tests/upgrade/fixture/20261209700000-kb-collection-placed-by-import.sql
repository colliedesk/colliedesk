-- A Freshdesk import placed acme's and beta's top-level collections on their primary help center
-- (#768): a later run may take them off there.
UPDATE kb_collection_help_centers p SET placed_by_import = true
FROM help_centers h
WHERE h.workspace_id = p.workspace_id AND h.id = p.help_center_id AND h.primary_help_center
    AND p.workspace_id IN (md5('ws-acme')::uuid, md5('ws-beta')::uuid);
