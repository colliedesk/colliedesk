package store

// The conditions every reader outside the team uses to decide which articles and translations it may
// read. They go through the visibility views (migration kb-visibility), never the status column, so an
// article kept for the team or for help chat cannot leak through a query that forgot it.

// publicKBArticle holds for an article a of workspace $1 the help center shows: published, outside the
// trash and visible to everyone through every collection it is in.
const publicKBArticle = `a.workspace_id=$1 AND EXISTS (SELECT 1 FROM kb_help_center_public_articles kv WHERE kv.workspace_id=a.workspace_id AND kv.id=a.id)`

// visibleKBArticle holds for an article a of workspace $1 the visitor of the help center may read: what
// publicKBArticle holds, and the articles kept for signed-in customers too once the help center checked
// the visitor's session (database.WithSignedInVisitor sets app.help_center_signed_in). Every page a
// person reads uses it. sitemap.xml, llms.txt, the .md copies and structured data use publicKBArticle
// (indexedKBArticle): bots and caches never sign in (TestTheBotSurfacesReadOnlyThePublicViews).
const visibleKBArticle = `a.workspace_id=$1 AND EXISTS (SELECT 1 FROM kb_help_center_shown_articles kv WHERE kv.workspace_id=a.workspace_id AND kv.id=a.id)`

// signedInOnlyKBArticle is true for an article a (an id) of workspace $1 that visibleKBArticle holds only
// because the visitor signed in: the page marks it "Signed-in customers". For a visitor who did not sign
// in it is false without reading anything.
const signedInOnlyKBArticle = `CASE WHEN (SELECT kb_help_center_audience_rank()) = 0 THEN false
	ELSE NOT EXISTS (SELECT 1 FROM kb_help_center_public_articles kp WHERE kp.workspace_id=$1 AND kp.id=a.id) END`

// pageKBArticle holds for an article a of workspace $1 that some visitor of the help center may read,
// the app role reading it: published, outside the trash, and on the help center for everyone or for
// signed-in customers. What an email from an article's Still need help? link counts.
const pageKBArticle = `a.workspace_id=$1 AND EXISTS (SELECT 1 FROM kb_published_articles kp WHERE kp.workspace_id=a.workspace_id AND kp.id=a.id)
	AND EXISTS (SELECT 1 FROM kb_article_visibility kw WHERE kw.workspace_id=a.workspace_id AND kw.id=a.id AND (kw.visibility_rank & 1) = 0)`

// helpChatKBArticle holds for an article a of workspace $1 help chat may read: one the help center
// shows, or one kept for help chat. It reads kb_help_center_chat_articles, which returns rows only in
// a help chat transaction (database.InHelpChat), so it holds for the reader of the chat's help center
// alone, whose policies keep that help center's articles.
const helpChatKBArticle = `a.workspace_id=$1 AND EXISTS (SELECT 1 FROM kb_help_center_chat_articles kv WHERE kv.workspace_id=a.workspace_id AND kv.id=a.id)`

// shownArticleKBTranslation holds for a translation t of an article a the help center shows once the
// same statement holds publicKBArticle for a: a published translation outside the trash is all
// kb_help_center_public_translations adds to its article. Checking that view instead, in a list of
// articles, makes the planner expect one row per collection and run the whole join for each.
const shownArticleKBTranslation = `EXISTS (SELECT 1 FROM kb_published_translations kt WHERE kt.workspace_id=t.workspace_id AND kt.article_id=t.article_id AND kt.locale=t.locale)`

// publishedKBTranslation holds for a published translation t of a published article, whoever may read
// it: what the team counts and its AI drafts read.
const publishedKBTranslation = `EXISTS (SELECT 1 FROM kb_published_translations kt WHERE kt.workspace_id=t.workspace_id AND kt.article_id=t.article_id AND kt.locale=t.locale)`

// chatArticleKBTranslation holds for a translation t (its language aside) of an article a once the
// same statement joins kb_help_center_chat_articles for a: a published translation outside the trash
// is all kb_help_center_chat_translations adds to its article. That view decides the article again
// and computes every collection's rank once more; kb_published_translations does not.
const chatArticleKBTranslation = `EXISTS (SELECT 1 FROM kb_published_translations kt WHERE kt.workspace_id=t.workspace_id AND kt.article_id=t.article_id AND kt.locale=t.locale)`

// visibleKBArticleFlag is visibleKBArticle as a value: an old helpdesk address of an article leads to it
// only when the visitor may read it.
const visibleKBArticleFlag = `EXISTS (SELECT 1 FROM kb_help_center_shown_articles kv WHERE kv.workspace_id=a.workspace_id AND kv.id=a.id)`

// publicKBCollection holds for a collection c the help center shows: outside the trash and visible to
// everyone, its parents included.
const publicKBCollection = `EXISTS (SELECT 1 FROM kb_collection_visibility kc WHERE kc.workspace_id=c.workspace_id AND kc.id=c.id AND kc.visibility_rank=0)`

// visibleKBCollection is publicKBCollection with the collections kept for signed-in customers too, for a
// visitor who signed in (visibleKBArticle).
const visibleKBCollection = `EXISTS (SELECT 1 FROM kb_collection_visibility kc WHERE kc.workspace_id=c.workspace_id AND kc.id=c.id
	AND kc.visibility_rank IN (0, (SELECT kb_help_center_audience_rank())))`

// signedInOnlyKBCollection is true for a collection c that visibleKBCollection holds only because the
// visitor signed in.
const signedInOnlyKBCollection = `CASE WHEN (SELECT kb_help_center_audience_rank()) = 0 THEN false
	ELSE NOT ` + publicKBCollection + ` END`
