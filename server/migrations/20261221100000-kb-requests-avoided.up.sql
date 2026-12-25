-- Article suggestions while a customer writes a request, and the requests they avoided (#344,
-- docs/internals/results.md "Help center").
--
-- help_centers.request_suggestions and web_form_channels.request_suggestions turn the suggestions
-- of a help center's Submit a request and of a web form on or off; both are on by default.
--
-- kb_requests_avoided holds one row per suggestion shown that the customer said answered them
-- ("This answered my question"): the article, where it was shown and when. A suggestion is named
-- by the SHA-256 of the random nonce its signed token carries, so one suggestion counts once
-- whichever article and however often it is pressed; a request sent afterwards with the same token
-- deletes the row (the request was not avoided after all). Nothing the customer typed, no address
-- and no IP is kept.
ALTER TABLE help_centers ADD COLUMN request_suggestions boolean NOT NULL DEFAULT true;
ALTER TABLE web_form_channels ADD COLUMN request_suggestions boolean NOT NULL DEFAULT true;

CREATE TABLE kb_requests_avoided (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    nonce_hash bytea NOT NULL CHECK (octet_length(nonce_hash) = 32),
    kb_article_id uuid NOT NULL,
    -- The help center whose articles were shown: the request form's own, or the primary one for a
    -- web form.
    help_center_id uuid NOT NULL,
    via text NOT NULL CHECK (via IN ('request_form', 'web_form')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, nonce_hash),
    FOREIGN KEY (workspace_id, kb_article_id)
        REFERENCES kb_articles(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, help_center_id)
        REFERENCES help_centers(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX kb_requests_avoided_article
    ON kb_requests_avoided(workspace_id, kb_article_id, created_at);
CREATE INDEX kb_requests_avoided_created ON kb_requests_avoided(workspace_id, created_at);

SELECT secure_workspace_table('kb_requests_avoided');
-- The reader of a help center adds the rows of its own request form and takes one back when the
-- request is sent after all; it never reads another help center's.
SELECT secure_help_center_table('kb_requests_avoided',
    $$help_center_id = (SELECT NULLIF(current_setting('app.help_center_id', true), '')::uuid)$$,
    'SELECT', 'INSERT', 'DELETE');
