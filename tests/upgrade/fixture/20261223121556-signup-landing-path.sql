-- acme's admin first opened colliedesk.com on its Zendesk comparison page; beta came from no page.
UPDATE workspace_onboarding SET landing_path = '/vs/zendesk' WHERE workspace_id = md5('ws-acme')::uuid;
