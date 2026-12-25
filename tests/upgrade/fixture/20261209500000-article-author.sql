-- acme shows the author on its help center articles (#822), and Ben set the name customers see on
-- them; beta never set the switch (null: no author shown).
UPDATE help_centers SET show_author = true WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center;
UPDATE agents SET public_name = 'Ben from Acme Support' WHERE id = md5('agent-acme-ben')::uuid;
