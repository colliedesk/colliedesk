-- Help center requests (#290, docs/internals/help-center.md "Requests"): a help center's Submit a
-- request and My requests pages, turned on and off as a channel of type help_center_request that
-- names the help center (one per help center, made the first time it is turned on).
--
-- A request a visitor sends waits in help_center_requests, with its files in
-- help_center_request_files, until its address is proven: the visitor opens the link of the email
-- the server sends and confirms. Only then does it become a conversation, through the channel's
-- pipeline. A request not confirmed within 7 days (expires_at) is deleted with its files. After the
-- confirmation the row keeps no text: its subject, description and file rows are in the
-- conversation, and the row only says which conversation a second confirmation opens.
--
-- help_center_request_sessions holds the one-time sign-in links of My requests (kind link, 30
-- minutes) and the sessions they open (kind session, 7 days). Every token is kept as its SHA-256,
-- never as itself; a row waiting for its email has no token yet: the sender makes it right before
-- the email goes, so a token never waits in the database.
--
-- The public site writes these tables as the reader of the help center it serves (#787), never as
-- the app role: row security keeps the reader to the rows of its own help center and workspace.
-- Opening the conversation, the email worker and the sweep run as the app role or a privileged
-- transaction.
INSERT INTO channel_types (type, connectable) VALUES ('help_center_request', true);

-- The request pages are below every help center's root at /requests, so no help center may take
-- it as its handle. One that had it keeps its pages under a handle of its own:
-- requests-<6 hex digits of its id>,
-- which the team sees in Settings and can change.
UPDATE help_centers
    SET handle = 'requests-' || substr(md5(id::text), 1, 6), updated_at = clock_timestamp()
    WHERE handle = 'requests';
ALTER TABLE help_centers DROP CONSTRAINT help_centers_handle_not_a_route,
    ADD CONSTRAINT help_centers_handle_not_a_route
        CHECK (
            handle !~ '^[a-z]{2,3}(-[a-z0-9]{1,8})*$'
            AND handle NOT IN (
                'a', 'b', 'c', 'search', 'images', 'media', 'files', '_', 'robots.txt',
                'sitemap.xml', 'llms.txt', 'support', 'chat', 'requests'
            )
        );

ALTER TABLE channels DROP CONSTRAINT channels_help_center_type,
    ADD CONSTRAINT channels_help_center_type
        CHECK (help_center_id IS NULL OR type IN ('help_chat', 'web_form', 'help_center_request')),
    -- A request channel always names its help center, the primary included.
    ADD CONSTRAINT channels_help_center_request_names_help_center
        CHECK (type <> 'help_center_request' OR help_center_id IS NOT NULL);
-- At most one request channel per help center, removed ones aside.
CREATE UNIQUE INDEX channels_help_center_request_idx ON channels (workspace_id, help_center_id)
    WHERE type = 'help_center_request' AND deleted_at IS NULL;

CREATE TABLE help_center_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    help_center_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    email text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254 AND email = lower(email)),
    subject text CHECK (char_length(subject) BETWEEN 1 AND 200),
    description text CHECK (char_length(description) BETWEEN 1 AND 20000),
    -- SHA-256 of the address, subject and description: the same request sent again within 10
    -- minutes is the request already waiting, with no second email.
    dedupe_hash bytea NOT NULL CHECK (octet_length(dedupe_hash) = 32),
    -- SHA-256 of the confirmation token; null until the email that carries it is being sent.
    token_hash bytea UNIQUE CHECK (octet_length(token_hash) = 32),
    -- The language of the pages it was sent from, and the address of those pages (the help center's
    -- own address, from its stored settings, never from the request's host): the email's words
    -- and link.
    locale text NOT NULL CHECK (char_length(locale) BETWEEN 2 AND 35),
    page_address text NOT NULL CHECK (char_length(page_address) BETWEEN 1 AND 500),
    site_title text NOT NULL CHECK (char_length(site_title) <= 200),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    mail_status text NOT NULL DEFAULT 'queued'
        CHECK (mail_status IN ('queued', 'sending', 'sent', 'rejected')),
    mail_claimed_at timestamptz,
    confirmed_at timestamptz,
    conversation_id uuid,
    UNIQUE (workspace_id, id),
    FOREIGN KEY (workspace_id, help_center_id) REFERENCES help_centers(workspace_id, id),
    FOREIGN KEY (workspace_id, channel_id) REFERENCES channels(workspace_id, id),
    FOREIGN KEY (workspace_id, conversation_id) REFERENCES conversations(workspace_id, id)
        ON DELETE SET NULL (conversation_id),
    -- A confirmed request keeps no text of its own: it is in the conversation.
    CHECK (confirmed_at IS NULL OR subject IS NULL AND description IS NULL),
    CHECK (confirmed_at IS NOT NULL OR subject IS NOT NULL AND description IS NOT NULL)
);
CREATE INDEX help_center_requests_list_idx
    ON help_center_requests (workspace_id, help_center_id, created_at)
    WHERE confirmed_at IS NULL;
CREATE INDEX help_center_requests_expiry_idx ON help_center_requests (expires_at)
    WHERE confirmed_at IS NULL;
CREATE INDEX help_center_requests_address_idx ON help_center_requests (email, created_at);
CREATE INDEX help_center_requests_mail_idx ON help_center_requests (created_at)
    WHERE mail_status IN ('queued', 'sending');

CREATE TABLE help_center_request_files (
    workspace_id uuid NOT NULL,
    request_id uuid NOT NULL,
    position integer NOT NULL CHECK (position BETWEEN 0 AND 4),
    filename text NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 255),
    content_type text NOT NULL CHECK (char_length(content_type) BETWEEN 1 AND 255),
    size bigint NOT NULL CHECK (size >= 0),
    sha256 text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    storage_key text NOT NULL CHECK (char_length(storage_key) BETWEEN 1 AND 500),
    PRIMARY KEY (workspace_id, request_id, position),
    FOREIGN KEY (workspace_id, request_id)
        REFERENCES help_center_requests(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE help_center_request_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    help_center_id uuid NOT NULL,
    email text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254 AND email = lower(email)),
    kind text NOT NULL CHECK (kind IN ('link', 'session')),
    -- SHA-256 of the link's or the session cookie's token; a link waiting for its email has none
    -- yet.
    token_hash bytea UNIQUE CHECK (octet_length(token_hash) = 32),
    locale text NOT NULL CHECK (char_length(locale) BETWEEN 2 AND 35),
    page_address text NOT NULL CHECK (char_length(page_address) BETWEEN 1 AND 500),
    site_title text NOT NULL CHECK (char_length(site_title) <= 200),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    mail_status text CHECK (mail_status IN ('queued', 'sending', 'sent', 'rejected')),
    mail_claimed_at timestamptz,
    FOREIGN KEY (workspace_id, help_center_id) REFERENCES help_centers(workspace_id, id),
    CHECK ((kind = 'link') = (mail_status IS NOT NULL)),
    CHECK (kind = 'link' OR token_hash IS NOT NULL)
);
CREATE INDEX help_center_request_sessions_expiry_idx ON help_center_request_sessions (expires_at);
CREATE INDEX help_center_request_sessions_address_idx
    ON help_center_request_sessions (email, created_at)
    WHERE kind = 'link';
CREATE INDEX help_center_request_sessions_mail_idx ON help_center_request_sessions (created_at)
    WHERE mail_status IN ('queued', 'sending');

SELECT secure_workspace_table('help_center_requests');
SELECT secure_workspace_table('help_center_request_files');
SELECT secure_workspace_table('help_center_request_sessions');

-- The reader of a help center may add a request and its files to that help center, read back the
-- request it just added (the same request sent twice) and its files' count, and add, read, use and
-- delete the sign-in links and sessions of that help center. It never reads a request's text once
-- written, nor anything of another help center.
SELECT secure_help_center_table('help_center_requests',
    $$help_center_id = (SELECT NULLIF(current_setting('app.help_center_id', true), '')::uuid)$$,
    'SELECT', 'INSERT');
SELECT secure_help_center_table('help_center_request_files',
    'request_id IN (SELECT id FROM help_center_requests)', 'SELECT', 'INSERT');
SELECT secure_help_center_table('help_center_request_sessions',
    $$help_center_id = (SELECT NULLIF(current_setting('app.help_center_id', true), '')::uuid)$$,
    'SELECT', 'INSERT', 'UPDATE', 'DELETE');
DO $$
BEGIN
    EXECUTE format('REVOKE SELECT, INSERT ON help_center_requests FROM %I', reader_role());
    EXECUTE format('GRANT INSERT (workspace_id, help_center_id, channel_id, email, subject, '
        'description, dedupe_hash, locale, page_address, site_title, expires_at) '
        'ON help_center_requests TO %I', reader_role());
    EXECUTE format('GRANT SELECT (workspace_id, id, help_center_id, email, dedupe_hash, '
        'created_at, expires_at, confirmed_at) ON help_center_requests TO %I', reader_role());
    EXECUTE format('REVOKE SELECT ON help_center_request_files FROM %I', reader_role());
    EXECUTE format('GRANT SELECT (workspace_id, request_id, position) '
        'ON help_center_request_files TO %I',
        reader_role());
    EXECUTE format('REVOKE UPDATE ON help_center_request_sessions FROM %I', reader_role());
    EXECUTE format('GRANT UPDATE (used_at) ON help_center_request_sessions TO %I', reader_role());
END
$$;
