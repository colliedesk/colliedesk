-- Links an admin adds to a help center's pages: up to 5 in the header after Home and Solutions, up
-- to 10 in the footer row, and one address per social network shown as an icon in the footer. Each
-- link is {"label": ..., "url": "https://..."}; the server checks the label, the address and, for
-- a network, its host before it stores them. Existing help centers have none, so their pages are
-- unchanged. The help center reader already reads help_centers (help-center-row-security).
ALTER TABLE help_centers
    ADD COLUMN header_links jsonb NOT NULL DEFAULT '[]'::jsonb
        CONSTRAINT help_centers_header_links_shape
            CHECK (jsonb_typeof(header_links) = 'array' AND jsonb_array_length(header_links) <= 5),
    ADD COLUMN footer_links jsonb NOT NULL DEFAULT '[]'::jsonb
        CONSTRAINT help_centers_footer_links_shape
            CHECK (jsonb_typeof(footer_links) = 'array' AND jsonb_array_length(footer_links) <= 10),
    ADD COLUMN social_links jsonb NOT NULL DEFAULT '{}'::jsonb
        CONSTRAINT help_centers_social_links_shape CHECK (jsonb_typeof(social_links) = 'object');
