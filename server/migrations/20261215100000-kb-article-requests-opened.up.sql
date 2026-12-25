-- A conversation opened from a help center article: a help chat handed off to the team about it
-- (help_chat), or a new conversation whose first email carried the "About this article" line the
-- article's Still need help? link wrote (email). One row per conversation and article; the customer
-- sent the article with the request, so it counts what they said, as votes do.
CREATE TABLE kb_article_requests_opened (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kb_article_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    via text NOT NULL CHECK (via IN ('help_chat', 'email')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, conversation_id, kb_article_id),
    FOREIGN KEY (workspace_id, kb_article_id)
        REFERENCES kb_articles(workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, conversation_id)
        REFERENCES conversations(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX kb_article_requests_opened_article
    ON kb_article_requests_opened(workspace_id, kb_article_id, created_at);
CREATE INDEX kb_article_requests_opened_created
    ON kb_article_requests_opened(workspace_id, created_at);

SELECT secure_workspace_table('kb_article_requests_opened');
