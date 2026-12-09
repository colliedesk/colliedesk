-- acme renamed its header's tabs as its Freshdesk portal had them; beta names only Solutions, and
-- acme's hardware help center has labels of its own.
UPDATE help_centers SET home_label = 'Start', solutions_label = 'Knowledge base'
WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center;
UPDATE help_centers SET home_label = 'Hardware home', solutions_label = 'Guides'
WHERE id = md5('hc-acme-2')::uuid;
UPDATE help_centers SET home_label = 'Help', solutions_label = 'Docs'
WHERE workspace_id = md5('ws-beta')::uuid AND primary_help_center;
