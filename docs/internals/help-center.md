# Help center internals

Decisions and traps only. Code: `server/internal/helpcenter` (routing, pages, Markdown),
`server/internal/store/help-center.go` (queries), `server/internal/httpapi/help-center-handlers.go`
(wiring, limits, `tls-ask`). Issue #90; the data model is in `knowledge-base.md`.

## Decisions

- **Signed-in customers (#343).** A visitor signed in to My requests on the help center reads the
  articles kept for signed-in customers (`internal/helpcenter/signed-in.go`). On every page a person reads
  (`signedInPage`: not `robots.txt`, `sitemap.xml`, `llms.txt`, `.md` copies or the request pages) a
  request that carries this help center's session cookie is checked once by `HelpCenterSignedInVisitor`
  (app role: a live session of this help center, Customer requests on, the address still a contact not
  merged); then the request's context carries `database.WithSignedInVisitor`, so the reader's
  transaction sets `app.help_center_signed_in` and `kb_help_center_shown_articles` adds those articles.
  Every answer then goes through `privateResponse` (`private, no-store`, no ETag, `noindex`) with the
  conditional headers dropped, and the page leaves out structured data and Open Graph. A visitor without
  that cookie takes no query more. While requests are on and the visitor did not sign in, every 404 of an
  article, a collection or a page below them carries the sign-in box (`writeMissingPage`), whether
  something is kept there or not. Its `return_path` (checked by `returnPath`: a path below the help
  center, no other site, no request page, no file for bots, at most 500 characters, kept on the sign-in
  link's row) is where the link leads once used, and Check your inbox links back to the box. A legacy
  address leads a signed-in visitor with 302, never 301. For a visitor who did not sign in, an old address
  whose item a signed-in customer would read (`keptForSignedIn`: the lookup again as a signed-in visitor,
  only while requests are on) is the missing page with the sign-in box, `return_path` the old address,
  the migration case of a Freshdesk folder for logged-in users; any other address goes to the search as
  before. Submit a request is a request page, so it is not in `signedInPage`: a request page that lists
  articles uses `signedInContext` for its store reads.
- **Requests: Submit a request and My requests (#290).** Pages below every help center's root at
  `/requests` (in any language customers see, `/<locale>/requests`; the handle `requests` is reserved
  with them): `/requests/new` (form), `/requests/sent`, `/requests/confirm/<token>`, `/requests`
  (sign-in form or the list, `?page=`), `/requests/check`, `/requests/sign-in/<token>`,
  `/requests/<number>`, `POST /requests/sign-out` (`internal/helpcenter/requests.go`). They are not under
  `/api/v1` and not in the contract, like a vote. The switch is the help center's request channel
  (`channels.type = help_center_request`, one live per help center, `help_center_id` always set):
  `HelpCenterSite.RequestForm` is its being live and on, read with the site; a change bumps
  `content_version` (every page links the two tabs, and the ETag holds it), and turns `TabsRow` on, since
  two more tabs do not fit beside the search on a phone. No script, like every page: each state is
  rendered by the server, each action a form that posts and answers 303. Every request page sends
  `Cache-Control: no-store`, `Referrer-Policy: same-origin` (a token in the address never leaves in a
  Referer to another site; `no-referrer` would make a browser send `Origin: null` with the pages' own posts,
  which the Origin check refuses) and `X-Robots-Tag: noindex`, has no search box script (`script-src 'none'` stays), emits no
  page view and is in no sitemap or `llms.txt`.
  - **Proof before a conversation.** A post (Origin checked and the client address charged, 5 a minute,
    before the body is read) is read as a stream: each file goes to storage as it arrives, bounded
    (10 MB each, 25 MB together, 5 files, 20 parts); a refused post discards what it stored
    (`DiscardObject`: unless another row uses the bytes). It writes `help_center_requests` as the reader,
    with `mail_status = queued` and no token. The email sender (`internal/requestmail`, every 5 seconds on
    a server that sends email) claims the row, makes the token, keeps its SHA-256 and sends the link: a
    token never waits in the database, and a retry sends a new one. The email names the help center's
    host and never repeats what was typed. Opening the link (GET) shows the request and confirms nothing;
    the button (POST) runs it through the channel's pipeline (`hcrequest.Confirmed`, the message's
    external id `request:<id>`, so a second confirmation finds the same conversation), marked
    `via = help_center`, `authentication = pass`, `submitted_at`. Only that path writes the mark: the
    trial's `customerWroteFirst` counts it, and a feedback line (`via = help_center`, `none`) never.
    The request then keeps no text (it is in the conversation); its row names the conversation. No
    transaction is held while the pipeline writes (it takes a connection of its own).
  - **Caps.** One address gets 3 emails an hour and 10 a day from every workspace (a privileged count of
    `help_center_requests` and the sign-in links, `PrivilegeHelpCenterRequestEmails`); a workspace sends 50
    a day on its trial, 500 otherwise; its waiting files take at most 200 MB (not counted as storage until
    confirmed); one address has at most 5 requests waiting; the same address, subject and description
    within 10 minutes is the request already waiting. A refused cap keeps nothing.
  - **My requests.** The session cookie `cd_requests_<8 hex of the help center id>` (`__Host-` on a host of
    its own, `__Secure-` below a path, `HttpOnly`, `SameSite=Lax`, never `Domain`) carries a token whose
    hash is a `help_center_request_sessions` row of that help center, read as the reader on every request:
    two help centers on one origin never read each other's. A sign-in link works once for 30 minutes; a
    session 7 days; a confirmation signs in once (posting its link again shows "already confirmed" and
    opens no session, or an old email would be a key for good). Asking for a link answers the same 303 for
    every address: only an address with something to see is queued a link, and a cap reached holds it back
    silently (an answer of its own would tell which addresses have requests). What shows is `myRequestConversation` and
    `myRequestMessage` (`store/help-center-my-requests.go`): what went through the address, never a note,
    a draft, a failed reply, a message moved in (`message_moves`, `other_contact_id`), what was written
    before a contact merge brought the conversation to the address's contact (`contact_merges`), or an
    address typed into a form or a chat. Bodies are
    text in `<pre>`, escaped by the template; times print in UTC (the page has no script to know the
    visitor's timezone).
  - **Expiry.** The daily sweep deletes requests 7 days old and not confirmed, with their files, ended
    sessions, and sign-in links a day old (the caps count them a day). A confirmation checks `expires_at`
    itself, so a request past it is gone to the visitor before the sweep runs.
  - **Before you send and requests avoided (#344).** A post that passes every check, carries no file and
    no `suggested` token, on a help center with `request_suggestions` on, is first answered with up to 3
    articles (`HelpCenterRequestSuggestions`: `wordMatchSQL`, the related articles' ranking with the
    subject as the title and the description as the body, only articles that share a counted word, no fill
    from a collection; the typed words lose English's and the help center language's Postgres stop words (short words stay: a Korean noun is often two syllables), since the rarity filter keeps "and" on a knowledge base of a few articles; read through `visibleKBArticle` in `signedInContext`, so a visitor signed in to My requests also gets the articles kept for signed-in customers, and a request avoided with one counts only with that session) as a page of its own (`request-before.html`, a POST answer, `no-store`); nothing is
    stored. The list carries a token (`request-suggest.go`): a random 16-byte nonce, the article numbers and
    an expiry 2 hours on, HMAC-signed with the search key over `rs`, the kind (`hc` + help center, `wf` +
    web form channel) and the workspace, so it opens nothing on another help center, form or workspace.
    "This answered my question" (`POST /requests/avoided`, Origin checked; past 10 an hour per client address it still shows Glad it helped and counts nothing)
    inserts one `kb_requests_avoided` row keyed by the nonce's SHA-256 (`ON CONFLICT DO NOTHING`: one list
    counts once) as the help center's reader, only for an article the list held and a reader there may
    open, never for a bot, a prefetch or the team (`countsAvoided`); a bad token still shows Glad it helped
    and counts nothing. The request sent afterwards with the token deletes that row (the take-back). The
    form's text travels in hidden fields of the pages, never in the database or a log. The web form's
    `/suggestions` (a read, `routeEffects`) and `/avoided` run the same code through
    `Site.WebFormSuggestions` and `WebFormAvoided`, on the primary help center, as anyone (no visitor
    session crosses to a web form). The words a visitor types are never logged as a search.
- **Search in the help chat (#344).** `/chat/search?q=` (`httpapi/help-chat-handlers.go`) is the help
  center search's first 3 (`Site.SearchForChat`: `SearchHelpCenterIn` as the help center's reader, never
  the chat's reader, so an article kept for help chat is never listed); `/chat/articles/<n>?embed=1` the
  article for the frame (`Site.ArticleForChat`, `HelpCenterArticleIn`, rendered as its page renders it;
  no script, `frame-ancestors` the channel's widget origins). Typing keeps nothing; `log=1` (Enter) keeps
  the search as the results page does and the links carry `s=`; otherwise they carry the signed `sq=` of
  search-as-you-type, so opening an article keeps that search once. Both are charged to the client address
  with the help center's suggestions (120 a minute). `ai/chat_reader_guard_test.go` lists both calls.

- **One script, on the pages with a search box (#733).** `static/suggest.js` is served at
  `<help center>/_/suggest.<hash>.js` (hash of its bytes in the name, `immutable`, `nosniff`). A page
  whose markup names it (home, search, solutions, collection, article; not print, 404, busy, preview)
  gets `helpcenter.SearchPolicy`: the page policy with `script-src <that file's full address>` (plus the
  chat's on an article that has its box), `connect-src 'self'` and `require-trusted-types-for 'script'`;
  never `'self'` (the help center shares the app's origin at `/help/<slug>`, and any other file there
  would run). `writePage` decides from the body: a page that names a script has exactly that script in
  its policy (`TestOnlyPagesWithASearchBoxAllowTheSearchScript`). The script builds the DOM with
  `createElement` and `textContent` only, sets no `style` (style-src has no `unsafe-inline`), and the
  server sends segments (`{t, m}`), never HTML. Without it the forms work as before. It writes
  nothing: see knowledge-base.md › Searches. Its limiter (`helpCenterSuggestionsPerAddress`, 120 a
  minute, besides the pages') exists because the searches' 30 a minute ends after three typed
  questions; it is about four times the database work of 30 searches.

- **Rendered on the server; the one script is the search box's.** A single-page app would load the web app's bundle (about
  204 KB) before the first request, which misses the 200 ms budget and indexes poorly. On a
  self-hosted server the help center shares the app's origin, and the session cookie has `Path=/`
  and no `Domain`, so a script running there could act as a signed-in agent. Pages are Go
  `html/template` with goldmark (GitHub Flavored Markdown, like the editor's preview), without
  `html.WithUnsafe`: each piece of raw HTML goes through `kbhtml` instead (see "Video players"
  below), and a transformer drops links whose scheme is not http, https, mailto or tel (after
  decoding references and dropping the control characters browsers ignore). The CSP is
  `default-src 'none'; img-src 'self'; style-src 'self'; font-src 'self'; frame-src https://www.youtube-nocookie.com
  https://player.vimeo.com; media-src 'self'; script-src 'none'; form-action 'self'; frame-ancestors
  'none'; base-uri 'none'` (`frame-src` comes from the allowlist); table alignment is an `align`
  attribute because a `style` attribute would be refused. Fonts are the system's, except the served serif
  (`font-src 'self'`, below).
- **Video players, and no other HTML.** `server/internal/kbhtml/allowlist.json` is the only raw HTML
  an article may show; the editor preview (`web/src/features/kb/kb-html.ts`) reads the same file and
  both run `testdata/cases.json`, so they cannot drift. goldmark hands raw HTML over in pieces (an
  HTML block, or each inline tag on its own: `<video …>` and `</video>` are two pieces), so each piece
  is parsed alone (`x/net/html` on the server, `DOMParser` in the preview, both HTML5 parsers):
  - An `<iframe>` is kept only for a YouTube or Vimeo player, and is written again from the video id,
    so no host, path or query of the author's comes through; `youtube.com/embed` becomes
    `youtube-nocookie.com/embed`. An address with a space, control character or backslash, a port,
    a user or another scheme is refused: browsers read those differently from a server parser.
  - The rebuilt tag must pass bluemonday unchanged (a second gate; anything it would alter is left
    out). Then `sandbox="allow-scripts allow-same-origin allow-presentation allow-popups"`,
    `referrerpolicy="strict-origin-when-cross-origin"` and `loading="lazy"` are added; the author
    cannot set them. `allow-scripts allow-same-origin` is safe only because `src` is always the
    player's own origin, never relative and never `srcdoc`.
  - Everything else in a piece is left out, text included, as raw HTML always was, so imported
    articles that still hold HTML read as before; a player nested in another element is still found,
    except inside `dropWithContent` elements (`svg`, `object`, `template`…). Words between inline
    tags are Markdown, not part of a piece, and stay, except between an inline `dropWithContent` tag
    (`<script>`, `<style>`, `<iframe>`…) and its closing tag or the end of the paragraph (the
    `hiddenText` transformer; the preview does it on mdast). A paragraph left with nothing to show
    is removed. `testdata/articles.json` holds whole articles both sides render. Words on the lines of an HTML block (CommonMark
    runs one from a line starting with `<iframe` to the next blank line) belong to the piece, so they
    go too; the preview names them ("text in an HTML block"). The Freshdesk import therefore gives
    each player a paragraph of its own, except in a table cell.
  - Why so strict: an iframe of any site would let an article frame a phishing page under the help
    center's address, leak readers' addresses to sites nobody chose, and break when that site
    goes away; only these two players have a stable, documented embed address (No lock-in: the
    article's Markdown keeps the HTML as written, and the export carries it).
  - `<video>` of the media library (`src="/api/v1/kb/media/<id>"`, nothing else) is shown with
    `controls` always and `preload` `metadata` or `none`; `muted`, `loop` and `playsinline` are the
    author's, `autoplay` never is. An article cannot set a `poster`: `kbhtml.FragmentIn` takes the
    page's library (`HelpCenterArticle` reads the videos its current text links, in the same
    transaction, only when the text names a media path) and writes `<help center>/media/<id>`, the
    library's poster `…/media/<id>/poster/<last 8 hex of its content address>` and, when the author
    gave none, the width and height (scaled to 4,096 on the long side), so a new poster never edits
    an article. A video the library does not know (trash, an image, another workspace) is left out.
    The render cache key holds each video's id, size and poster version, so a new poster is a new
    page for the same text; the goldmark node renderers are shared, so the page's library travels
    in its writer (`pageWriter`) and, for `hiddenText`, in the parser context.
  - The preview shows the same `<video>` from its API address, without a poster yet (PR 5 adds the
    library to the editor).
  - Cost: a 100,000-character article of nothing but raw HTML (about 4,500 pieces, 900 of them
    players) renders in about 12 ms on an M-series Mac (plain text: 1 ms); pages are cached by
    content version.
- **Images from other sites become links.** `img-src 'self'` would show them broken, and on a
  shared origin an image pointing at an API path would fire a request with the reader's cookies.
  Article images (`/api/v1/kb/images/<id>`) are rewritten to `<help center>/images/<id>`.
- **An image is public only while a published article's current text names it.**
  `kb_article_media` links an image to every article whose version ever named it (so restoring a
  version never shows a deleted image); the public route also checks `strpos(body_md, path)` on the
  published, live articles linked to it, and an image in the media library's trash is never served.
  `/media/<id>` is the same rule for a video (`HelpCenterVideo`, path `/api/v1/kb/media/<id>`),
  served with ranges by `attachments.Serve` (`http.ServeContent` on local disk), the app's route
  too; its poster is public under the same rule, at its versioned address only. Every range request
  counts toward the 600 pages a minute per address, and since that counts requests, not bytes, at
  most 4 video responses are sent at once to one address and 64 on the server (503 with
  `Retry-After`; `streams.go`): a player reads one or two ranges at a time. Like an image, a video
  is public once a published text names its path anywhere, a code block or an HTML comment
  included, not only in a `<video>` the page shows. Images are `immutable` for a year: an id always names the
  same bytes. A cache that kept one keeps it after the article is unpublished; the id is a random
  UUID that was public while the article was.
- **Two addresses, one handler.** `APP_ORIGIN/help/<slug>` always works. With `HELP_CENTER_DOMAIN`,
  `<slug>.<domain>/help` serves the same pages and the path redirects there (301), whether or not the
  workspace exists, so the redirect tells nothing. The rest of `<slug>.<domain>` runs the workspace's
  desk (owner decision, 2026-10-29; `docs/internals/workspace-isolation.md#workspace-hosts`): a page of
  the app there is served for an existing workspace and is the 404 otherwise, so it tells whether a
  slug exists, as the hosted mail address already does. The help center's paths from before the move
  (`/a/…`, `/c/…`, `/images/…`, `/media/…`, `/_/…`, `/search`, `/sitemap.xml`, `/llms.txt`) answer 301 to
  the same path under `/help`; none of them is a page of the app. Old Freshdesk paths go straight to
  their page; `robots.txt` stays at the root, where crawlers read it. The tls-ask answers 200 for every
  existing workspace's host for the same reason. Custom domains keep the help center at their root. A slug `email.ValidateHostedSlug` refuses (reserved
  names such as `app`, `www`, `help`) never becomes a host, so the app's own host never turns into a
  help center. The help center wraps everything else in `serve.go`: a request to a help center host
  never reaches the app, the API or `/mcp`. `helpcenter.URL` and `ArticleURL` build every address;
  `GET /api/v1/help-center` returns `url` from them.
- **Channel types serve below the help center.** A type's `HelpCenterRoutes` (a chat) answer on every
  address of an open help center, after the workspace was resolved and found open, and only on paths
  the help center's own pages do not use; the help center code names no type
  ([channels](channels.md#decisions)). They are the only writes a help center takes: a write reaching
  an address that moves gets the 404, never a 301 a browser would follow with a GET.
- **Unknown, off, locked and malformed are one 404.** Same status, headers and bytes (one copy for
  host names and one for paths, which differ in the style sheet's address), as for the web form
  (`web-form.md`). A locked workspace is a trial that ended unpaid (`locked.go`): it keeps sign-in,
  billing and the export, not a public website, or a trial would host a site forever. Paying opens
  it again at once; self-hosted servers are never locked. As with the web form, timing can still
  tell the cases apart; slugs are not secret (hosted mail addresses carry them).
- **No new privileged path.** The slug is resolved with `WorkspaceForMailSlug`
  (`PrivilegeWorkspaceBySlug`, already reviewed); everything after runs in the workspace's scope.
  `OpenHelpCenter` checks on, then lock, in one scoped transaction.
- **ETag = slug, `content_version`, trial, title, locale, workspace name, base path, build version,
  a hash of the templates and what the page shows of the brand** (brand sheet name, the logo and
  favicon shown with the logo's size, logo text, links). The brand part counts what is shown, not
  the saved theme: moving the logo to the library's trash changes no `content_version`, but the
  page loses its logo. It is computed only after the workspace is found open, so a locked
  or turned-off help center never answers 304. `content_version` grows with every knowledge base
  write (`bumpKB`), so unpublishing an older article invalidates every page, which `max(updated_at)`
  would miss. Pages are `public, max-age=0, must-revalidate`; a 404 and a redirect are `no-store`.
  The style sheet is named by its hash and `immutable`; it lives under `/_/` (below the help center
  and below `/help/`), and `_` is never a slug.
- **Collections are hidden unless something published is in or below them**, so a collection of
  drafts never shows its name. Collection addresses are the slug path (`/c/billing/cards`): a slug
  is unique only among siblings. Collections and the articles of a collection follow the order set by
  hand (`position`, then name or title; see `knowledge-base.md`); a reorder bumps `content_version`,
  so cached pages and their neighbours list move with it.
- **Search** reuses the knowledge base search (`kbQuery` and the title `ILIKE`), published only,
  best 25, and reads the first 600 characters of only those 25 for the excerpt; no `ts_headline`.
  The query is cut at 200 characters.
- **Related articles** (`store.HelpCenterRelatedArticles`, one query) rank the shown articles by
  the source's title words and its 24 longest body words without digits, each weighted by rarity
  (`ln((N+1)/(df+0.5))`, doubled in the title); a word more than half of the candidates hold is not
  counted. The rest of the home collection fills up to five, in its order. Ranking reads every shown
  article's vector (no index under row-level security), 25–37 ms on 1,000 articles of 9,000
  characters, so the page keeps the list in memory per workspace, `content_version`, language and
  article (`helpcenter/related-lists.go`, 8,192 lists, least recently used out). The version in the
  key is the guard: every knowledge base write grows it, so a trashed or hidden article never stays
  listed (`TestAnArticleListsRelatedArticlesBelowItsText` trashes one and reads the page again). The
  admin preview shows no list. The public JSON and Markdown have no `related`.
- **Limits per client address** (the web form's limiter and `TRUSTED_PROXIES` handling): 600 pages
  and 30 searches a minute across all workspaces. A search reads every article vector of the
  workspace (no index under row-level security).
- **Structured data is JSON from encoding/json in a `<script type="application/ld+json">`**
  (`structured-data.go`), passed as `template.JS`. encoding/json escapes `<`, `>`, `&`, U+2028 and
  U+2029, so no title or text can close the element; the CSP's `script-src 'none'` does not apply to
  JSON-LD, which is data. A BreadcrumbList is on home, collection, article and search pages with
  absolute addresses on the serving host; an article adds `Article`, and `FAQPage` when
  `questionList` reads it as one: at least two headings of the text's highest level, all ending with
  `?`, each with an answer (plain words, at most 1,000 characters) before the next. The rule runs in
  the render cache with the page, so it costs nothing on a warm visit.
- **An article's search title replaces the whole `<title>`** (no ` · <help center>` suffix), and its
  meta description the excerpt; both default when empty. Versions keep them and a restore brings them
  back.
- **Trial pages ask not to be indexed** (`<meta name="robots">`, `X-Robots-Tag`, and `robots.txt`
  on a help center host). A trial's `sitemap.xml` and `llms.txt` list nothing and carry
  `X-Robots-Tag: noindex`, as its Markdown files do.
- **Files for crawlers and AI assistants are per address** (`seo-files.go`): `robots.txt` (only on
  a host of its own, with a `Sitemap:` line), `sitemap.xml` (home, every visible collection's first
  page, every published article with `lastmod`), `llms.txt` (llmstxt.org: one section per collection,
  links to each article's Markdown) and `<article address>.md` (the text as written, images and
  videos on the help center's address, HTML comments dropped, `Link: rel="canonical"` to the page).
  They are read from the workspace's own rows and name only `view.address`, so a slug host that moved
  to a custom domain answers 301 for them like for pages. `store.HelpCenterIndex` reads the published
  articles in one query, bounded by the article cap.
- **One address per page; every other one is 301, never a canonical tag on a copy.** The home page
  has no trailing slash below `/help/` and no query; a collection has no empty path part, no query but
  `page` past 1; an article and its Markdown have no query and the current slug. Search pages keep
  their query and carry `noindex`. Freshdesk keeps answering 200 on its old host behind a canonical
  tag, which is what this rule avoids.
- **Languages below `/<locale>`** (`languages.go`; owner decision 2026-11-05). The primary language
  keeps every address it had. A first path segment counts as a language only when it names one of
  `HelpCenterSite.Languages` (shown languages, read with `OpenHelpCenterWorkspace`), in any case (301 to
  its case), and only for a page path (`languagePage`: home, search, `/c/`, `/a/`, an old Freshdesk
  path); everything else keeps its meaning, so `/fr/images/…`, `/fr/sitemap.xml` and a hidden language
  are the help center's 404 (`TestHelpCenterLanguagesLeaveEveryExistingPathAsItWas`).
  `/<primary>/...` moves to the path without it. A view carries `lang`: `base`/`address` stay the help
  center's own (style sheets, images, videos, brand, chat), `root`/`rootAddress` are where its pages
  are. The store reads a language with the `…In` queries (`HelpCenterCollectionsIn` names collections
  and counts per language in one query, `HelpCenterArticlesIn`, `HelpCenterArticleIn` with the
  article's `Alternates`, `SearchHelpCenterIn` on the translation's own `search` column); every one
  joins only a published translation, of a published live article, in a visible language.
- **An article not published in a language is a 302 to the primary page**, not a 404: a link a reader
  shares from the language menu keeps working, and the translation may come later. One step, to the
  primary article's own address (its slug read first), never through `/a/<n>-`.
- **Browser language only on the primary home** (`homeLanguage`, `x/text/language` matcher, High
  confidence or better): 302 `no-store`, `Vary: Accept-Language` on the home. Crawlers send no header;
  the menu's link back is `?lang=<primary>`, which keeps the primary home (any other query still moves).
- **One rule for the language menu and hreflang, on every page** (`view.languages`,
  `TestTheLanguageMenuIsTheSameOnEveryPage`). The menu lists every language customers see, primary
  first, in the admin's order: each links this page in that language where it exists, that language's
  home otherwise (the primary home as `?lang=<primary>`). hreflang lists only the versions that exist:
  the article's published translations in shown languages, a collection's languages with something
  published below it (`shownIn`), the homes of languages with content; `x-default` is the primary page.
  A shown language with nothing published yet has its home, which says so and links the primary
  language (`ReadIn`); it is in the menu but not in hreflang or the sitemap, and is `noindex`. A help center with one
  language has no menu and sends what it sent before (own language and `x-default`), and so does its
  sitemap (no `xhtml` namespace). Structured data names the page's language (`inLanguage`).
- **The help center's own words** (`ui-text.go`) follow the page's language: built-in sets for 15
  languages, a language's base set for a regional tag (`fr-CA` → `fr`), English otherwise, never
  Simplified Chinese for `zh-TW`/`zh-Hant`. The help chat's link and button on the page ("Ask AI") use
  the set's `AskAI`. The chat's own words (`chat-text.go`, `ChatText`) have a set for each of those
  languages, found by the same `textKey`: an article's box reads its page's set (`data-text`, so the
  box config stays one per help center), the chat page and the site's frame get theirs in
  `data-config` (`?lang` when shown, else the primary language), and `widget-config` returns the
  button's labels and `lang` for the widget's optional `data-lang`. chat.js fills `{name}`-style
  placeholders; `TestTheChatHasEveryWordInEveryLanguageTheHelpCenterHas` keeps every set complete
  with the English placeholders, and the sets' hash is in the page ETag. The redaction marker
  (`[contact details hidden — not in the articles]`) is part of the answer, not a word of the chat,
  and stays English. Primary-language pages use the primary language's set, so a
  help center whose primary language is not English changed words on upgrade. Labels an admin edits
  are a later change. Formats with `%[n]` keep the order a language needs.
- **ETag** adds the shown languages and the page's language, so a language shown or hidden (a content
  version bump too) invalidates every page.
- **Media of translations.** An image or video is public when a published article's current text, or
  one of its published translations in a shown language, names it (`shownTextNames`).
- **Help chat in a language.** The chat sends `?lang` (the chat page's own, or the `lang` of the help
  center page holding the box); the server keeps it only when it is a shown language. Prompts read
  `ChatKBArticlesIn`: an article published in that language is given in it, the others in their own;
  the knowledge base fingerprint adds the language and translation only for a translated article, so
  the primary language's cache key is what it was. Sources link `/<lang>/a/<number>`, which moves to
  the primary page while no translation is published.
- **The brand is a second style sheet, not inline style** (`theme.go`). `style-src 'self'` refuses
  inline style, and the CSP stays as it is, so `brandCSS` writes the theme as custom
  properties of `site.css` into `<base>/_/brand-<sha256[:16]>.css`, served after `OpenHelpCenter`,
  `immutable` like `site.css`; any other `brand-*.css` name is the help center's 404, so a cache
  never keeps an old look under a live name. The name keeps 128 bits because an admin writes every
  byte of the custom CSS: with 48 bits, a second sheet with the name of the current one is a few
  seconds of brute force, and caches would serve it for a year after the owner restored the first. It loads after `site.css`, so its `:root` also wins
  over the dark palette: with any color set, it sets every color and `color-scheme: light` (owner
  decision: brand colors are chosen for light; the `<meta name="color-scheme">` says `light` too).
  A theme without colors, fonts or custom CSS has no sheet, so an untouched help center sends what
  it sent before. Only validated `#rrggbb` colors, the fixed font stacks (system fonts, plus the
  served Noto Serif below) and checked custom CSS (below) reach it; `TestTemplatesCarryNoBrandingScriptOrInlineStyle`
  checks it with every font.
- **The serif heading font is served, every other font is the reader's own** (`static/fonts`,
  `hashedFonts` in `pages.go`; owner decision 2026-11-12). On a Mac the old first choice, Iowan Old
  Style, lacks Vietnamese letters such as ử and ợ, so a browser drew those letters from another font
  and a heading mixed two typefaces (help.hclabs.co, 2026-11-12). The serif stacks now start with
  Noto Serif (SIL OFL 1.1, no reserved name), subset by `static/fonts/subset.sh` to Latin, Latin Extended
  and Vietnamese (400 and 600, about 32 and 36 KB of WOFF2) and to Cyrillic (about 8 KB each), with
  `font-display: swap`, so text shows at once in the next font of the stack. `unicode-range` keeps the
  Cyrillic files off a page that shows none; its digits, spaces and signs come from the Latin files.
  A font with only part of a language's letters mixes typefaces, the bug it is there to fix, so the
  stacks start with `var(--served-serif)`: `site.css` sets it to Noto Serif for the listed `:lang()`
  whose every letter it has, and leaves it empty for any other language (Japanese, Chinese, Korean, Greek,
  Arabic, ...), whose headings keep the reader's own fonts. To add a language: its letters in
  `headingLanguages` (`fonts_test.go`), then the list in `site.css`. Each file is named by its hash like `site.css`, served
  beside it under `immutable`, and allowed by `font-src 'self'` (the preview: `font-src <origin>/help/_/`).
  `TestHeadingsUseOneTypefaceInEveryLanguage` reads each file's cmap and fails when a language on the
  list lacks a letter, or when a language of the help center is in neither group. Sans stacks stay system fonts: system-ui covers Vietnamese on every
  platform.
- **Custom CSS is the end of the brand sheet, not a sheet of its own** (`custom-css.go`). Appended
  after the `:root` variables, it overrides them, its bytes are in the sheet's hash (a new text is a
  new immutable name, the old one the help center's 404) and it costs no extra request or route;
  the CSP stays byte for byte. It is stored and served exactly as the admin wrote it (reject, never
  rewrite), so the export round-trips. `CheckCustomCSS` runs in the theme handlers (save, check,
  preview) before anything else sees the text; the column only bounds its size (32 KiB, `octet_length`),
  since the store cannot import the checker. It reads the text with gorilla/css's tokenizer and
  refuses, at a line and column: a URL token or a function that takes an address or an image
  (`url`, `image`, `image-set`, `cross-fade`, `element`, `src`, `paint`, `image-rect`, vendor prefix
  dropped) and `expression()`; the properties `behavior` and `-moz-binding` (the name followed by `:`,
  not after `.` or `:`, so the class `.behavior` stays); a control character other than tab and line
  ends; at-rules other than `@media`,
  `@supports`, `@keyframes`, `@layer`, `@container` (an allowlist, so a new at-rule is refused); a
  backslash outside a string token, so no escape spells a refused name; an unbalanced bracket, an
  unclosed string or comment, `<!--`/`-->`. Two checks do not trust the tokenizer: `</` anywhere
  (the preview inlines the sheet in a `<style>` element), and, after decoding escapes and
  lowercasing, `url(`, `@import`, `image-set(`, `image(`, `cross-fade(`, `element(`, `src(`, `paint(`,
  `expression(`, `javascript:`, `vbscript:` or `</` anywhere, strings and comments included. The
  image functions are in that list because the tokenizer's names are not the browser's: it reads
  `U+0-image(` as a unicode range and a function `-image(`, which no vendor prefix explains. The
  tokenizer follows CSS 2.1 and is stricter than a browser; the one difference people hit, a raw tab
  in a string (an unclosed string to it), is read as a space before tokenizing (same length, so every
  line and column stays). Any other difference refuses rather than lets through;
  `FuzzCheckCustomCSS` holds the property, and the browser's `img-src 'self'` and
  `default-src 'none'` are the second gate. Contrast is not checked: the docs and the field say so.
  A 32 KiB text takes 7–57 ms to check (the regex tokenizer), once per save or preview. The limit
  is 32,768 bytes of UTF-8, not characters: the contract and the MCP schema carry no `maxLength`
  (a JSON schema counts characters) and the settings field counts bytes.
- **A save must name `custom_css`** (`HelpCenterThemeSave`, `customCSSRequired`). The save replaces the
  whole theme, so a body without the field, from a web bundle loaded before it existed or an agent
  that does not know the field, would clear the CSS silently. It is 422 `validation_failed` instead;
  null or `""` clears it. The check and the preview save nothing and keep it optional.
- **Fields added after `custom_css` keep what is saved when left out** (`domain.ThemeKept`,
  `sent[T]` in the handler). A newer field that a whole-replace save reset when left out would let a
  page loaded before it, or an agent's saved request, wipe what an admin or the Freshdesk import set,
  and making it required like `custom_css` would break those clients. So `home_label` and
  `solutions_label` (and later fields) are: left out, kept; null or `""`, removed. The save writes
  `CASE WHEN keep THEN column ELSE value END` in the row it locked; the preview reads the saved value in
  its one transaction (`store.HelpCenterPreview`); the check only validates. The older fields keep the
  whole-replace rule, so an agent still reads the theme before an update.
- **Tab labels are one string, shown on the primary language's pages.** `view.in("")` puts
  `home_label` and `solutions_label` in place of the translated Home and Solutions, so the header, the
  breadcrumb, the Solutions page's heading and title and the structured data all follow; a page in
  another language keeps its translation (an admin writes in one language, and the import reads one
  label). With a label shown, the tabs take a row of their own after the header's first
  (`page.TabsRow`, template `siteNav`, `.masthead-tabs`): a 40-character label would otherwise squeeze
  the title. The labels are part of `brand.key`, so the ETag changes with them. The API answers
  `tab_defaults`, the words a null label shows.
- **The contact link defaults to the support address and has an off switch (#804).** `contactOf`
  (`theme.go`) decides it once per view: `contact_off` hides it on every page (footer, "Still need
  help?", the empty search; the phone number stays); else `contact_url`; else mailto: the
  `support_address` of the workspace's default email channel, on and not removed
  (`helpCenterContactDefault`, read in `OpenHelpCenterAt`'s own query, so no extra transaction), and
  only when it is one plain address (`domain.ContactDefaultLink`). Email channels belong to no help
  center, so every help center of a workspace has the same default. The resolved link is part of
  `brand.key`: a changed default address changes the ETag, never a stale 304. The theme API answers it
  as `contact_default`. `contact_off` is a field added after `custom_css`, so a save or preview that
  leaves it out keeps what is saved (`domain.ThemeKept`).
- **Article counts are `data-count`, shown (#821).** `show_article_counts` adds a badge beside each home
  card's name and section chip and each Solutions name, and ends every home card with `ViewAllN`. The
  number is the `Count` the element already carries in `data-count` (home: `node.total`, topic and
  sections; chip: the section's `total`; Solutions: `Published`, its own), so no query is added and a
  team's old `attr(data-count)` CSS still matches. A Solutions topic with no article of its own shows no
  0. The digits are `aria-hidden` and a `.visually-hidden` `ArticlesN` follows the link, so the link's
  name stays the topic's. Every new class (`has-count`, `topic-count`) is printed only while it is on,
  so a help center that never turned it on renders byte for byte as before, and its ETag is unchanged:
  `brand.key` gains `counts` only while on. The column is nullable: NULL (nobody set it) reads false,
  and the theme save writes a value only when it differs from the one in effect (`keptOrChanged`), so a
  form or an agent sending `false` back for a box it did not touch keeps NULL for an import to turn on
  (`store.CarryOverHelpCenterArticleCounts` writes only a NULL one).
- **A click on the empty search's contact link is counted at `/search/contact`.** It lies below
  `/search`, a reserved handle, so no other help center can shadow it (`/contact` could, since
  `contact` is a valid handle). The route is a 303 with no body, so the CSP is unchanged, and its
  target is built from the settings only (see `knowledge-base.md`, "Contact clicks").
- **Search Console tokens are their own resource** (`/api/v1/help-center/search-console`), not theme
  fields. A field left out stays, because two optional tokens in a whole-replace body would let a
  client that knows only one erase the other, and losing a token breaks a verified property. The
  tag goes in the `layout.html` head from `domain.HelpCenterSite.SearchConsole`, so it exists only
  where a workspace's pages are rendered (never on the 404 of an unknown host). The token is held
  to `[A-Za-z0-9_-]{16,100}` in the domain, the SQL check and the template's attribute escaping;
  any one of the three keeps a quote or angle bracket out of the head. A save bumps
  `content_version`, which is in every page's ETag.
- **Header, footer and social links are theme fields, rendered by the server** (`domain/theme-links.go`,
  `helpcenter/theme-links.go`, columns `header_links`, `footer_links`, `social_links`). Up to 5 header
  links join Home and Solutions in the tab row (`page.TabsRow`, so a 40-character label never squeezes
  the title), up to 10 footer links take a row under the footer's first, and the social accounts are
  icons at the end of that first row, in the fixed order of `domain.SocialNetworks`. Every address is
  an absolute `https` one with a host and no user name (`checkThemeURL`), and a social address must be
  on its network's host or a subdomain of it, so the footer never shows an "X" icon that opens
  somewhere else; `html/template` escapes them again. The icons are inline SVG paths, constants of
  `socialIcons` (Simple Icons, CC0; LinkedIn is not in Simple Icons and is drawn here), named by
  `aria-label` on the link: no sr-only span, which overflowed a wrapping flex row by 1 px (#269).
  Nothing loads from another origin and the CSP is unchanged. Labels are one string shown as written
  in every language: no translation exists for them. Like the tab labels, the three fields keep what
  is saved when a save leaves them out (`ThemeKept`), and an error names the item, 0-based:
  `header_links.2.url`, `footer_links` (too many), `social_links.x`. The JSON body decoder's
  `DisallowUnknownFields` does not reach into a custom `UnmarshalJSON`, so `sent[T]` decodes its value
  with its own strict decoder: an unknown key inside a link or `social_links` is a 400, not dropped.
  The body decoder does not say which field a custom unmarshaler refused, so the two lists are types
  of their own (`headerLinkList`, `footerLinkList`) and `themeShapes` maps the refused type to a line
  that names the field and its shape.
  The links are in `brand.key` and every save bumps `content_version`, so the ETag follows them.
- **The Freshdesk head snippet is built from `SiteURL` and the ledger** (`FreshdeskHeadSnippet`,
  `Site.LegacyRedirects`, `GET /api/v1/help-center/freshdesk-redirect`). The script's target is a JSON
  string of the help center address plus either a path from the map (collection and article paths the
  import made public), a fixed path, or the digits of a Freshdesk id, so it cannot be steered to another
  host: `//evil.example/support/...` fails the anchored patterns and nothing moves. The id map is bounded
  (`maxSnippetMapBytes`); a larger knowledge base sends every old id to the help center's own old-address
  handler (`legacy.go`), which holds the whole mapping. There is no `meta refresh` in `<noscript>`: it
  cannot tell help pages from sign-in and would move every visitor of the portal. `TestSnippet…` run the
  script in Node with a stub `location` (they skip where Node is missing). The plan question exists
  because Freshdesk Growth has no portal customization (checked 28/10/2026): that state returns no snippet.
- **Every color pair the pages show reads (WCAG AA), not only the six the save checks.**
  `domain.ThemeBrandPalette` derives surface, muted, rule and the accent tints from the saved
  colors and falls back (surface to the background, muted to the text, tints to the surface) when
  text or links would not read on them, so a derived color never refuses a save. The focus ring
  (`--ring`) is drawn on the page, the cards and the tints: it is the primary color where that
  reaches 3:1 on all of them, else the link color (4.5:1 on each by the fallbacks above); a primary
  that passes the save on a dark page can still fade on its lighter cards. Header and footer each
  get their own link hover and focus ring color: the link (or primary) color where it reads on the
  band, 4.5:1 (3:1 for the ring), else the band's ink, which the save already checks. The skip
  link, focused, sits on the header band and takes its ring; the header's search button draws its
  ring inside itself in its own ink, since a ring around it would cross both the field and the band.
  A button under the pointer (`--accent-hover`) moves the primary 12% away from its ink, so the
  button text only gains contrast; a brightness filter took text near 4.5:1 below it. Proved by
  `TestBrandPaletteKeepsEveryShownPairReadable` (with the default look's hover by
  `TestDefaultLookKeepsButtonTextReadableOnHover`) and `web/e2e/help-center-branding.spec.ts`:
  axe on every page with the default look in light and dark, with the brand in light (it is light
  only; the test proves that under dark), the rings and hover color of the header, and no sideways
  scroll at 320 px with a long website host (the link ends in an ellipsis, its `title` holds it).
- **Logo and favicon are public only while the theme names them** (`brand-media.go`):
  `<base>/_/logo/<id>` and `<base>/_/icon/<id>` serve the id the page's theme names in that field,
  an image of the workspace's library outside its trash (`OpenHelpCenter` joins `kb_media`, and
  `HelpCenterBrandImage` checks again that the help center names it), with the article images'
  headers (`immutable`, `default-src 'none'; sandbox`, `nosniff`). The logo's `width` and
  `height` come from `kb_media`, so the header does not move as it loads.
- **No product name in the pages.** The templates and the style sheet never name Colliedesk (#125);
  `TestTemplatesCarryNoBrandingScriptOrInlineStyle` and the HTTP test check it.
- **`tls-ask`** (`GET /api/v1/public/help-center/tls-ask?domain=`) answers Caddy's on-demand TLS
  question: 200 only for exactly one valid label below `HELP_CENTER_DOMAIN` whose help center is
  open. Without `HELP_CENTER_DOMAIN` it is always 404. A claim target or custom domain goes through
  `Site.CertifyHost`: a name nobody claims is remembered (30 s, forgotten by a domain write), and a
  name no cache knows is charged to the client's address (`TRUSTED_PROXIES`-aware, the same 10
  unknown-name lookups a minute as `Wrap`) before any query, while names found claimed or served
  are never charged, so random names cannot make the server query without bound.

- **An article renders once per text, behind a guard (`render.go`).** goldmark cannot be stopped and
  has quadratic paths (Traps), so a public page must not parse Markdown on every visit nor let one
  workspace's texts take the CPU. The page and its meta description are kept in memory, least
  recently used out first within 64 MiB, under a key of the renderer version, workspace, article
  number, address and text (so never served to another workspace or for an older text; restart and
  each replica render again once). At most a quarter of the processors (at least two) render at
  once, one per workspace (its other first visits wait for it), and visitors of one text share its
  render. A visitor waits at most 1 s, then gets the text escaped as written, under a line saying
  to reload, with `no-store` and no ETag. A render that had started finishes in the background and
  its page serves the next visit; one still waiting for a slot does not start, and the next visit
  tries again (no queue of renders builds up). Left over: many
  workspaces with slow texts can hold every slot for as long as one render takes (under 50 ms for every known text, see Traps),
  delaying others' first visits to the 1 s fallback. Chosen over rendering on write, which still
  needs the same guard for older articles and would add a migration and a render to every write path.

- **The brand preview is the real page, rendered by the server and shown without scripts.**
  `POST /api/v1/help-center/theme/preview` runs `Site.Preview`: the same templates (`homeOf`,
  `articleOf`) as the public pages, from the workspace's live collections and published articles
  (lowest article number, or a fixed sample), with the candidate theme; nothing is stored, so there
  is no draft table or token to clean up.
  - *One transaction.* `Store.HelpCenterPreview` reads the site, the logo and favicon check (the
    rule of a save, `themeMediaProblem`), the collections and the page's articles (home: the first
    of each top collection; article: the text, its videos and its neighbours) in one workspace
    transaction whose statements go out as one pgx batch. Before, a preview was five to seven
    transactions in a row; the session's own read stays apart.
  - *Style.* The document links `site.css` by its hashed, immutable address under `/help/_/` (the
    browser keeps it between previews; it is not sent again in every answer) and carries only the
    brand sheet inline, last in the head so it overrides the sheet's defaults (a theme not saved has
    no hashed brand sheet). The custom CSS ends that block, alone in its `<style>` element, so text
    that leaves a selector or an at-rule open (`x`, `@media print`, accepted since its brackets
    balance) runs into the end of the element instead of into the next rule. The home answer went from 22 KB to 6 KB. `vite.config.ts` proxies `/help/` so the sheet loads in development too.
  - *Policy.* Its own meta policy comes first: `default-src 'none'; img-src <origin>/api/v1/kb/images/
    <origin>/api/v1/kb/media/; style-src <origin>/help/_/ 'unsafe-inline'; script-src 'none';
    form-action 'none'; base-uri 'none'` (`previewPolicy`, origin = `APP_ORIGIN`). The frame is
    same-origin and sends the cookie, so it names paths, as the email frame does: a CSS `url()` cannot
    reach any other route. A session's writes must come from `APP_ORIGIN` (CSRF check), so the web
    app compares the policy with its own `location.origin` and refuses a document without exactly
    this one. The templates keep no inline style; `'unsafe-inline'` covers the brand block only.
  - *Links and media.* Links and media point below `/api/v1/kb` (images at `/api/v1/kb/images/<id>`,
    the logo at `/api/v1/kb/media/<id>`), which serve the session's own workspace whether the help
    center is on or off. Videos and players would be blocked boxes under this policy, and loosening
    it for them is not worth it, so each becomes "Video shown on the live help center"
    (`playerElement`: kbhtml writes both as an empty element with escaped attributes).
  - *Inert links.* The first `<style>` element, right after the policy, sets `pointer-events: none
    !important` on links, buttons, inputs, labels and summaries, everything inside them and their
    `::before`/`::after` boxes, inside an anonymous `@layer`. For `!important` the first-declared layer
    wins over every later layer and unlayered rule whatever their specificity or order, and no sheet
    can add to a layer without a name, so custom CSS cannot hand a link its pointer back (specificity,
    `@layer x`, `a *`, a `::before` box over the frame, `all: unset`). A rule placed after the custom
    CSS was beaten all those ways; the e2e test clicks each one in a frame without the app's listener.
    The web app keeps the frame `inert` until its document has loaded and its capture listener (which
    also holds a link opened from the keyboard) is attached, again on every new preview.
  - *Frame.* The web app shows it in `<iframe sandbox="allow-same-origin" srcdoc>`, never with
    `allow-scripts`; same origin lets the images load with the session and lets the page stop link
    clicks inside the frame. The e2e test runs the preview with CSP enforced (only the axe tests on
    the public pages bypass it).
  - *Requests.* Previews count against the help center page limiter under a per-person key (600 a
    minute). The form asks for nothing until the saved theme is loaded, waits 300 ms after the last
    change, keeps one request in flight, drops an answer for a theme that is no longer the latest and
    sends nothing after it is gone. A link or phone number not yet of a shape the server accepts, like
    a color being typed, goes to the preview as empty and its field says the shape; Save sends what
    is written. An edit clears the refusal of the fields it changes.

- **Custom domains: ownership by a CNAME to the claim's own target or a TXT token, never by address
  or slug.** Every custom domain resolves to the same proxy, so an `A`/`AAAA` match would let any
  workspace claim any other's domain. A claim (`help_center_domains`, one per workspace) is proven when
  the end of the name's CNAME chain (`net.Resolver.LookupCNAME`) is exactly the claim's target
  `hc-<claim>.<HELP_CENTER_DOMAIN>` (`helpcenter.ClaimHost`), or `_help-center-verify.<name>` holds its
  128-bit token. The claim is 96 random bits made with the claim; setting another name, or removing and
  setting the same one, makes a new claim, so a target is never reused. The workspace's slug host used
  to be the target: a slug can be renamed and taken by another workspace, and a CNAME left at the
  customer's DNS provider then proved the other workspace's claim (`TestACNAMELeftBehindNeverProvesAnotherWorkspacesClaim`).
  `email.HelpCenterClaimLabel` reserves exactly the `hc-<24 hex>` shape, not the `hc-` prefix, so a
  team called "HC Labs" keeps the slug `hc-labs`. A request on a target redirects to the help center's
  current address, and `tls-ask` answers for it. Without `HELP_CENTER_DOMAIN` every workspace shares
  the app's host, so only the token proves anything. The host name is stored lower-case ASCII (Unicode
  goes through `idna.Lookup`), never an IP address, a single label, `APP_ORIGIN`'s host or a name at or
  below `HELP_CENTER_DOMAIN` (`helpcenter.CustomHost`).
- **A passing DNS check also opens the address, and the answer must carry the workspace's marker.**
  DNS alone said "served" while the proxy had no certificate (`ERR_SSL_PROTOCOL_ERROR`). After a check
  (the button or the daily re-check, never `tls-ask`) proves an active claim whose help center serves
  there, `helpcenter.CheckAddress` sends one GET to `SiteURL` for the domain (APP_ORIGIN's scheme and
  port, so a server without TLS uses http) and records `address_checked_at` / `address_error`. It
  never follows a redirect, sends no credentials, reads only headers (16 KiB cap) and is bounded by
  8 s, long enough for on-demand issuance: on Cloud this first request is what makes Caddy ask
  `tls-ask` and issue the certificate. The pages on a custom domain carry `Help-Center-Check:
  helpcenter.Marker(workspace id, host)`; the workspace id is not public, so another server answering on
  the name cannot send it, and a missing or other value is "answers, but not with this help center".
  The admin typed the name, so the request is an SSRF risk: it runs only after DNS proved the claim,
  inside the existing 10-an-hour check limit, and `helpcenter.NewAddressTransport` dials through
  `netguard.Control` (no loopback, private, link-local or reserved address). Only the `e2e` build
  (`cmd/collie/e2e_dns.go`) dials the local server instead. The workspace reads a plain cause; the
  network's error goes to the log (`TestHelpCenterDomainCheck*`, `TestAddressCheckRefusesInternalAddresses`).
- **A check records only the claim it looked up.** Activation and failure match `workspace_id` and
  `claim`, never the host name: a remove and re-add of the same name during the 3 s lookup answers
  `domain_changed` instead of activating the new claim with the old claim's proof.
- **What DNS answered stays in the log.** `check_error` says which record to set ("points somewhere
  else", "has no CNAME record pointing at", "the TXT record ... was not found"); the CNAME chain's end
  and the lookup errors go to the server log (`DomainEvidence.Detail`), never TXT values. An admin may
  type any name, and the server's resolver may answer for names inside its network.
- **Active domains are released.** Pending claims of several workspaces coexist, any number of them;
  the partial unique index on active names allows one active claim per name. A failed check of an
  active domain keeps it serving and sets `failing_since`; the first failed check
  `domain.HelpCenterDomainRelease` (7 days) later puts it back to pending with `pending_reason`
  `proof_lost`. The daily re-check (`Server.RecheckHelpCenterDomains`, from `serve` at start and
  daily) is what usually finds it, so a DNS provider's hiccup does not take a help center off line,
  and a domain that changed hands stops receiving the old addresses' 301s within 7 to 8 days. The
  time since the first failure counts, not the number of failed checks: every restart runs a re-check.
- **Takeover is one transaction.** A claim proven while another workspace is active on the name runs
  `takeOverHelpCenterHost` (`PrivilegeHelpCenterDomainTakeover`): it locks the holder's row, compares
  the holder's claim and token with the same DNS answer inside the database, and either refuses
  (`domain_taken`, the holder still proves it) or puts the holder back to pending (`taken_over`) and
  activates the claim. Two takeovers of one name serialize on the holder's row; one that finds the
  holder gone retries, so a name never has two active claims or none by accident (`TestATakeoverIsAtomic`).
  `PUT` therefore accepts a name that is active elsewhere.
- **One DNS change is enough.** `tls-ask` checks a pending name live (2 s) and activates it, so the
  first visitor after the CNAME change gets a certificate. `helpcenter.LiveChecks` bounds those checks
  to 4 at once and one per name every 30 s (4,096 names remembered; full of recent names it refuses),
  and only names with a pending claim are checked at all, so `tls-ask` cannot make the server flood
  DNS. It looks DNS up once and asks the database which pending claims that answer proves
  (`HelpCenterHostProvenClaims`), so squatters' claims never crowd out the real one; a cap on claims
  read per name would. Every refusal is the same 404. For an active name it records
  `certificate_requested_at` at most once an hour per name (an in-process window plus the same
  condition in the `UPDATE`): the question is public and must not write on every call.
- **The app answers only on its own host.** `Wrap` passes a request to the app, the API and MCP only
  when `Host` is `APP_ORIGIN`'s host, `localhost` or an IP address (the health check and Caddy's
  `ask` use loopback). Every other name is the help center's: a slug host, a claim target or an active
  custom domain serves it, and anything else, a domain just removed included, gets the help center's
  404. A removed domain whose certificate Caddy still holds would otherwise serve the sign-in page,
  and a login there sets a session cookie for that name. Proxies must keep `Host`
  (`docs/self-host/running-behind-proxy.md#the-host-header`).
- **Host lookups are cached, bounded and charged.** `Wrap` looks a host up only when it is a valid
  name of two labels or more that is not `APP_ORIGIN`'s host, not at or below `HELP_CENTER_DOMAIN` and
  not an IP address. The lookup (`store.HelpCenterHost`, `PrivilegeHelpCenterHost`, read-only) returns
  only a workspace id. Known and unknown names have caches of their own, 30 s and 4,096 entries each,
  so random names only evict random names. A name neither cache holds is charged to the client's
  address first (`Config.AllowLookup`, 10 a minute; the busy page beyond); a known name whose entry
  expired is looked up again without the charge. Concurrent misses are merged (`singleflight`). A
  domain write forgets only the names it changes (`Site.ForgetDomain`: the old and new host, the claim
  target, the workspace's address), and a check that changes no status forgets nothing; a generation
  counter per cache keeps a lookup that started before a forget from storing its answer. The cache
  only names a candidate: the page's own query (`OpenHelpCenterWorkspace`) reads the active domain, and
  a host that no longer matches gets the 404, so a removal is served nowhere from the next request on.
- **The TXT token is readable with `help_center:read`.** `GET /help-center/domain` and its MCP tool
  show the token. It is public in DNS once the record exists and proves only its own
  claim, so hiding it below admin would protect nothing; it still never leaves in an export or a log.
- **Old addresses move with a 301 built from the stored name.** The slug host and `/help/<slug>`
  redirect (no-store) to the custom domain with the escaped path and query, while the help center is
  open; the target never uses a host name or path prefix the request names. `tls-ask` keeps answering
  for the slug host so the redirect keeps its certificate.
- **One address builder.** `helpcenter.SiteURL(origin, domain, slug, custom)` gives the help center's
  address everywhere: the API's `url` fields (through `Site.Address`, cached per workspace like the
  hosts), article `url`s, canonical links and the ETag, which holds the address so a page cached
  under the old one is stale.

- **Old Freshdesk addresses are one handler on every address** (`legacy.go`). A path the help
  center does not know that `ParseLegacyPath` reads as `[/<lang>]/support/...` (language
  `[a-z]{2,3}(-[a-z0-9]{2,8})?`; the language and the fixed words in any case) is answered after `OpenHelpCenter`, so the slug host, `/help/<slug>`
  and an active custom domain all serve it (the path address first moves to the help center's address
  with the old path kept), behind the page limiter. Home, `/support/home` and `/support/solutions` are
  301 home; a category, folder or article id is looked up by `HelpCenterLegacyTarget`: one scoped query
  that probes `import_items_source_id_idx` `(workspace_id, entity, source_id)`, partial on the three
  knowledge base entities (the primary key leads with the source, which the old address does not
  carry; ticket rows, most of the ledger, never maintain it). The entity is a literal in the statement
  (`HelpCenterLegacyTargetSQL`), never a parameter: a generic plan could not prove the index predicate
  from `$2`, `source LIKE 'freshdesk:%'`, `status='done'`,
  joined to the article (published, outside the trash) or collection (outside the trash). An article is
  301 to `ArticlePath`; a collection 301 to its slug path only while something is published in or
  below it (the collection tree, as the pages decide). Anything else is 302 to `/search?q=<words of the
  old slug>`, or home without words: 302 so a later publish takes over, and never a 404, since these
  addresses live in emails and search engines. `/support/search?term=` is 302 to the search. Every
  target is `SiteURL` plus our own path, never a host or path the request names; the redirect is
  `no-store`. `/support/...` on `APP_ORIGIN` outside `/help/` is the app's and looks nothing up.
  Workspace B never reaches A's pages: the query is scoped and filters `workspace_id`, and Freshdesk
  ids repeat across accounts (`TestOldFreshdeskAddressesStayInTheirWorkspace`). Two accounts imported
  into one workspace with the same id: a row whose target is public now (or a collection outside the
  trash) wins, then the newest row, so a newer account's draft never hides the older one's page.
- **Callouts are GitHub's alert syntax, decided on the AST.** A quote at the top level whose first
  line is only `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` or `[!CAUTION]` becomes an `<aside
  class="callout callout-…" role="note">` whose first child is the type's label in the page's language,
  so a screen reader reads the type first. The marker is taken out of the tree, so excerpts and the
  description read only the words. The preview (`web/src/features/kb/callouts.ts`) applies the same rule. The
  colours are a fixed palette per type, not the brand colour: one brand colour cannot tell five types
  apart. The Freshdesk import turns `<pre class="fd-callout fd-callout--TYPE">` into the same syntax
  (note and info → NOTE, tip and idea → TIP, warning → WARNING, any other type a plain quote); left to
  the converter, the `<pre>` would be a code block.
- **Code is coloured with classes, never inline styles.** chroma splits a fenced block whose language
  it knows into spans with its short token classes, and `site.css` colours them for light and dark.
  Its HTML formatter's inline styles would be refused by `style-src 'self'`, so the CSP did not change.
  The language is looked up by exact name, alias or plain file extension in `codeLanguages`, a short
  list of common languages (Traps). An article colours its blocks in order while their code totals at
  most `highlightLimit` (10,000 characters) and their lexing at most `highlightTime` (30 ms); the block
  that passes either, and every block after the time runs out, stays plain. Lexing costs up to about
  3 ms per KB and colouring multiplies a block's HTML by up to 18, so the limit bounds the page too
  (about 180 KB more). The editor preview does not colour code; it would add a highlighter to the
  editor's chunk.
- **On this page is built from the rendered headings.** `contentsOf` lists the H2 and H3 headings at
  the top level of the text with the ids `headingIDs` gave them, so every item links to a heading
  that exists. `headingIDs` starts with the ids the page templates and the chat use (`reservedIDs`:
  `main`, `q`, `chat-title`, …), so "## Main" gets `main-1` and the skip link still reaches `<main>`;
  `TestEveryIDOfThePageTemplatesIsReserved` fails when a template adds an id the list lacks. An item's
  words are `plainText` of the heading, with entities and backslash escapes resolved once ("Tom &amp;
  Jerry" shows "Tom & Jerry"), the same words the FAQ data, the description and excerpts read. Fewer
  than 3 give no list, and it stops at 50 because it shows twice on the page. `show_contents` is a column of the article, not of a
  translation, so one switch covers every language. It is kept in each version and exported, but a
  version restore leaves it as it is: a restore brings back words, not page settings. A rendering
  change raises `renderVersion`, so no cached page is served in the old shape.
- **Several help centers, one knowledge base (#680).** A workspace has one primary help center
  (`help_centers.primary_help_center`) and may have more, each with a `handle`. Collections and
  articles stay one set: a help center shows the top-level collections linked to it in
  `kb_collection_help_centers` (with its own home order) and everything inside them; an article is
  on it when its home collection or one of its extra collections is. Visibility applies first, so an
  `agents`-only collection is public nowhere. Every public read binds `$H` (`onHelpCenter` in
  `store/help-center-placement.go`), where `""` is the primary, so an article only on B is the 404
  of A, in search, `sitemap.xml`, `llms.txt`, votes, files, images and old Freshdesk addresses too.
  Domains, languages and analytics are keyed by help center; `content_version` and
  `last_article_number` are read from the primary row only, because they count the whole
  knowledge base. The custom host cache holds `<workspace id> <help center id>`.
- **Another help center lives at `/<handle>` until it has a domain.** On every address of the
  primary (`/help/<slug>`, `<slug>.<domain>/help`, the primary's custom domain) `/<handle>/…` is
  that help center, with its own name, collections and canonical links. The handle shares the
  first path segment with the site's own routes, so `domain.CheckHelpCenterHandle` and the
  `help_centers_handle_not_a_route` CHECK refuse every route name (`a`, `b`, `c`, `search`,
  `images`, `media`, `files`, `_`, `robots.txt`, `sitemap.xml`, `llms.txt`, `support`, `chat`) and
  every language-tag shape (`vi`, `pt-br`, also `api` or `eu-store`: 2 or 3 letters, then
  `-` parts). A new route adds its first segment to both, or
  `TestEveryFirstPathSegmentTheSiteRoutesIsRefusedAsAHandle` (site routes) and
  `TestEveryChannelRouteBelowTheHelpCenterIsRefusedAsAHandle` (channel routes) fail. A first
  segment that names no open help center stays the primary's path, so it gets the primary's 404.
  `/b/<handle>` is gone (404). Once its own custom domain is active, the `/<handle>` address moves
  there with a 301. Help chat and the other channel pages answer on the primary only; the help
  center API and the help chat's article set still act on the primary.

## Traps

- **Nothing a customer receives names the product** (#125). `TestCustomerFacingSourcesNeverNameTheProduct`
  reads the served files and Go strings, `TestEveryPublicPageIsFreeOfTheProductName` every public
  route's answer, `TestEveryEmailToACustomerIsFreeOfTheProductName` the sent mail; a new public route
  says who reads it in that test's table. Every help center and chat page names a tab icon
  (`/_/blank-icon.png` without a favicon): a browser named none takes `/favicon.ico`, the product's
  logo on the app's address, and `img-src 'self'` refuses a `data:` icon. `/r/` and `/f/` name no tab
  icon: their `default-src 'none'` already stops the browser from fetching one. Every customer page,
  those two included, names an `apple-touch-icon`: iOS takes `/apple-touch-icon.png` of the address for
  a page that names none, and that path stays as it is (`server.json` names it).
- **goldmark has quadratic paths, and every visit renders.** Measured on 100,000 characters: one line
  of `>` (or `1. `, `+ `) markers 2.7 s; one line of `[a](` or `![](` (links that never close) 3.6 s;
  25,000 headings of one name 24 s (goldmark looks for a free id suffix from 1 each time); `*a`, `_a`,
  `~a` 0.7 s (Linkify starts an e-mail search at every `*`, `_`, `~`, space and `(`, and it read the
  rest of the line). `tame` escapes, per line outside fenced code, the 17th nested marker and every
  link start past 16 whose `(` does not close before the next one; `headingIDs` gives goldmark's ids
  (`a`, `a-1`, …) remembering the next free suffix; `linkify` asks goldmark's Linkify only where a
  URL prefix or an `@` within 65 characters follows, with a local part of at most 64. Every known
  text now renders cold in under 50 ms locally (8,000 newlines in 12 C or Java blocks the slowest, about
  45 ms); the render guard above bounds what is not known. `TestHelpCenterHostileArticlesLatencyBudget` holds them.
- **chroma can cost seconds per article.** `lexers.Get` with a name it does not know matches it as a
  file name and then against every lexer (3 to 15 ms a block, so 11,000 blocks of an unknown language
  took over 1 s); the lexers that pick another one from the code (Markdown, Svelte, Org, SQL dialects
  with an embedded language) reach that fallback from inside a block; and some lexers are quadratic
  on crafted code (8,000 newlines in C or Java, colons in YAML). So the language is a map lookup in
  `codeLanguages`, never `lexers.Get`, and `highlightTime` counts only the token reads: the first use
  of a lexer compiles its rules, which is not the article's cost.

- **The author line never reads an email (#822).** An article page with `show_author` names its author
  by `public_name`, else `display_name` when it holds no `@`, else nothing (`helpCenterAuthorName`,
  `shownKBAuthor`); the reader has column `SELECT` on `agents` without `email`, so a query that falls back
  to the email fails with permission denied instead of publishing it. The name is its own `p.meta.meta-author`
  line (a " · " separator would clash with the `In` word of Korean and Chinese), and JSON-LD `author` appears
  only with that line. A rename or a new public name of an agent who wrote an article, a changed author and
  the setting itself bump `content_version`, and `show_author` is in the ETag.
- **A build without a version still changes its ETag.** Development builds have an empty version;
  the template hash in the ETag keeps an edited page from being revalidated as the old one.
- **The labels follow the page's language.** `locale` (or the language of a `/<locale>/` page) sets
  `<html lang>` and picks the help center's words (`ui-text.go`) and the chat's (`chat-text.go`); a
  language without a built-in set shows English. Labels an admin edits are not done.
- **The limiter is per process**, like the web form's. It counts per client address, so a scraper
  slows only itself; behind a proxy that address comes from `TRUSTED_PROXIES`, without it every
  visitor shares the proxy's address and one budget.
- **The server does not compress.** The proxy in front does (Caddy `encode zstd gzip`); pages are
  small (about 4 KB, the style sheet 13 KB, 3.6 KB compressed).
- **Search text is cleaned first.** Postgres refuses NUL and invalid UTF-8 in text, which would turn
  a crafted query into a 500; both are dropped before the query runs.
- **Image sizes are unknown** (not stored), so an article image can shift the text below it as it
  loads. Search and result pages carry `noindex`; other pages a canonical link and, for articles and
  collections, a description.

- **A wildcard CNAME breaks the CNAME check.** The check compares where the name's chain ends; if
  `*.<HELP_CENTER_DOMAIN>` is itself a CNAME, every chain ends at its target and no claim matches the
  slug host. Keep the wildcard as `A`/`AAAA` records, or the owner uses the TXT record. Comparing the
  two chains' ends instead would let any workspace claim a name CNAME'd to another's slug host.
- **A flattened or proxied CNAME looks like an `A` record.** Cloudflare's proxied records and apex
  CNAME flattening answer with addresses, so the chain ends at the name itself; the TXT record is the
  way there.
- **Cloud needs the catch-all site in its proxy.** The `https://` on-demand site of
  `docs/self-host/running-behind-proxy.md` lives in the Cloud operator's infrastructure repository,
  not here; without it a verified domain gets no certificate on Cloud.
- **Other processes may lag 30 s.** A domain activated through one process gets the help center's
  404 on another until its unknown-name entry expires, and API `url` fields there keep the previous
  address as long. A removal is never served late (the page's query decides).
- **`TRUSTED_PROXIES` matters for host lookups.** Behind an untrusted proxy every visitor has the
  proxy's address and shares its 10 unknown-name lookups a minute; known names are unaffected.
