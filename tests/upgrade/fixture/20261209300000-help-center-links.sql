-- acme's help center links its pricing page in the header, two pages in the footer and two social
-- accounts; beta's links its status page and its GitHub.
UPDATE help_centers SET
    header_links = '[{"label": "Pricing", "url": "https://acme.example/pricing"}]',
    footer_links = '[{"label": "Blog", "url": "https://acme.example/blog"},
        {"label": "Status", "url": "https://status.acme.example"}]',
    social_links = '{"x": "https://x.com/acme",
        "linkedin": "https://www.linkedin.com/company/acme"}'
WHERE workspace_id = md5('ws-acme')::uuid AND primary_help_center;
UPDATE help_centers SET
    header_links = '[{"label": "Status", "url": "https://status.beta.example"}]',
    footer_links = '[{"label": "Terms", "url": "https://beta.example/terms"}]',
    social_links = '{"github": "https://github.com/beta"}'
WHERE workspace_id = md5('ws-beta')::uuid AND primary_help_center;
