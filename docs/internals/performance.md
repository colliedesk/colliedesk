# Performance budgets

Colliedesk targets a usable screen within 200 ms from a user action. The target includes network, server, data, and cached assets. The repository gates the parts it can measure deterministically.

## Inbox server budget

`TestInboxListLatencyBudget` runs against real PostgreSQL. It creates two isolated workspaces with 5,000 conversations each. Every conversation has messages and tags. The test calls the authenticated inbox endpoint 50 times with a status filter and 50 times with a search query, using the maximum page size. Each path must stay at or below 100 ms p95. Three conversations in ten are in a chat (5 to 20 items each, one to one or in one of 50 groups, on a live Zalo channel or a removed one), so every row also reads its chat's channel (`may_tell_customer`). The same test then runs the newer filters and sorts on the same data under the same budget: who replies next with the waiting-longest sort, three tags with `tag_match=all`, a search on the contact name, a search that matches nothing, the priority sort, several statuses and priorities, a waiting draft, a failed delivery, channel with source and assignee, and a date range with an organization (`docs/internals/inbox-filters.md`). Each workspace also has 20 custom fields and five values on every conversation, and the same budget holds for a filter by a dropdown choice, by a range of dates, by "no value" (of a field every conversation holds, so it reads every row, and of one none holds) and by the three together. Each workspace also has 100 groups with the conversations spread over them and over none, the
admin in 20, and the same budget holds for a filter by `mine`, by `none`, by both and by one group, with the status counts. Measured on the dev host: 12 to 22 ms. `GET /api/v1/conversations` does not return fields.

## Conversation fields budget

`TestConversationFieldsLatencyBudget` creates two workspaces with 20 fields and 100,000 values between them, five on every one of 10,000 conversations each. Without parallel query and on one connection, the field list with how many conversations hold each field (`GET /api/v1/conversation-fields?counts=true`) stays within 100 ms p95 and one conversation's fields (`GET /api/v1/conversations/{id}/fields`) within 20 ms. Measured on the dev host: 12 ms and 6 ms. Do not widen the limits.

## Groups list budget

`TestGroupsListLatencyBudget` creates two workspaces with 100 groups of 25 people and 100,000 conversations in them each. Without parallel query and on one connection, `GET /api/v1/groups?counts=true` (the Settings page: members and each group's conversations) stays within 100 ms p95. Measured on the dev host: 62 ms. Do not widen the limit. Its fixture inserts the conversations in batches of 5,000: numbering a conversation updates one row per workspace, which turns quadratic in one large transaction.

## Contact page budget

`TestContactPageLatencyBudget` reuses the inbox fixture (one contact owns all 5,000 conversations of
its workspace, with messages and tags) and adds 10,000 filler contacts per workspace. Three calls must
each stay at or below 100 ms p95: `GET /api/v1/contacts/{id}` (contact, count, merges),
`GET /api/v1/conversations?contact={id}&page_size=50` (the history) and a contact search with
`limit=8` (the picker and the inbox's customer matches). Measured on the dev host: 4 ms, 9 ms, 10 ms.
The history uses `conversations(workspace_id, contact_id, updated_at DESC, id DESC)`. The contact detail
no longer embeds every conversation: the unpaged list cost one query per conversation and would not
meet the budget for a customer with years of imported tickets. Do not widen the 100 ms.

## Inbox activity budget

`TestInboxActivityLatencyBudget` holds the query behind `GET /api/v1/inbox/activity` to 20 ms p95. Every open tab polls it every 20 seconds. The fixture is a workspace with 5,000 conversations, one every 20 seconds (about a day), a tenth assigned to the caller by a teammate, two messages on each (every third ends with a customer message), and a second workspace of the same size. The cursor is 30 minutes back; the server treats any cursor older than 10 minutes as 10 minutes old, so the window is 12 minutes with the lookback and the result is a few dozen rows, never the 50-row cap. The test does 10 warm-up calls, then 200 timed calls.

Method: it times the store call (`InboxActivity`: transaction, row-level security setup and the batched queries), not the HTTP request. The HTTP and session hops are the same for every endpoint and are covered by the inbox list budget; timing them here would let a noisy runner fail a budget this query does not own. Do not widen the 20 ms.

Keep each query ordered by `created_at`, `assigned_at` or `updated_at` only: a tie-break on `id` forces a sort of every row after the cursor.

The test runs in the normal Go suite and in CI. It is not behind a build tag. Set `TEST_DATABASE_URL` to run it locally.

If the gate fails:

1. Re-run the focused test on an otherwise idle host.
2. Inspect the query with `EXPLAIN (ANALYZE, BUFFERS)` using the same tenant-sized fixture.
3. Check for N+1 queries, tenant-unscoped scans, missing filter/order indexes, and repeated search scans.
4. Optimize the query or infrastructure. Do not raise the 100 ms threshold.

## Email channel settings budget

`TestEmailChannelSettingsLatencyBudget` holds `store.EmailSettingsState` to 20 ms p95. It is what
`GET /api/v1/channels/email` reads besides the channel: the sending pause, a finished import, and whether
customer mail came through each mailbox (`mail_switch`). The inbox reads it on every load for its line
about moving the mail. The fixture is the worst case for the forwarding rule: three mailboxes, the default
one with 20,000 forwarded customer mail, the other two with none, and 30,000 dropped mail in every journal;
a fourth mailbox without any journal entry; a second workspace of the same size plus 500,000 dropped mail.
Same method as the inbox activity budget: 10 warm-up calls, then
200 timed calls of the store call.

The partial index `channel_inbound_events_channel_messages` (`workspace_id, channel_id`, holding only the
entries that became a message and did not arrive directly) keeps the check of a mailbox that never forwarded
to its own entries. Without it the planner walked every entry of the workspace that became a message
(`channel_inbound_events_message`), growing with the mail of the other mailboxes: 30–45 ms p95 on this
fixture, 0.2–0.5 ms with it. Its condition is the query's own, so a lookup of one message still uses
`channel_inbound_events_message` (`TestTheJournalRowOfAMessageIsFoundByIndex`). The check for a channel
without any journal entry is a scalar subquery, `(SELECT 1 … ORDER BY received_at DESC LIMIT 1) IS NULL`,
read through `channel_inbound_events_channel_idx`. Do not write it as `NOT EXISTS (… LIMIT 1)`: PostgreSQL
drops ORDER BY and LIMIT inside EXISTS, and for a channel without entries the planner then scanned the whole
journal, every workspace's entries (28–33 ms p95 on this fixture, 0.5 ms as a scalar subquery). Do not widen
the 20 ms.

## Import status budget

`TestImportStatusLatencyBudget` holds the store calls behind `GET /api/v1/imports/{id}` to 20 ms p95
and `GET /api/v1/imports` to 100 ms p95. The import screen polls the status every few seconds while an
import runs for hours. The fixture is two workspaces with 300 finished imports each, every preview
naming 50 agents, and the newest import with a 4 MB report: the status and the list never read a
report (`/report` does), so its size must not show. That newest import is kept in sync with Freshdesk
(#98): its `sync` is read from columns of the same row, never from the report or the ledger. Same method as the inbox activity budget: 10
warm-up calls, then 200 timed calls of the store call. No handler talks to Freshdesk; the worker does.
Do not widen either budget.

## Knowledge base search budget

`TestKnowledgeBaseSearchLatencyBudget` seeds two workspaces at the article cap (`domain.MaxKBArticles`,
2,000 articles of about 9,000 characters from a vocabulary of 20,000 words, 20 of them at the
100,000-character limit) and calls the article list 50 times per path at the largest page: a two-word
search, a short prefix, a search that matches nothing, a title search, the published articles, and
the collections. Each path must stay at or below 100 ms p95 (about 11 ms locally). Half the articles have
a position set by hand, scattered, and two more paths are called 20 times each (to spare the latency
runner): a collection's articles in their order, and the published ones in the help center's order
(the reply box's article list). On 2026-10-22 locally: 5–7 ms and 12–17 ms p95. The collection's list
took 17 ms before `kb_articles_order_idx`, which lets it read one page in order instead of sorting the
collection; the gate's run went from 5.1–5.2 s to 5.1–5.4 s, within the noise of the shared host. A search reads every
vector of the workspace, because row-level security keeps Postgres off the GIN index; raise the cap
only with this gate, after reading `docs/internals/knowledge-base.md`.

`TestKnowledgeBaseSearchVectorCostsLinearTime` writes and rewrites one article of 100,000 characters
per run that made the `simple` parser quadratic (`_a`, `~/`, `a1@`, `a-1-`, `a-a.` and others). Each
write must stay at or below 200 ms (10–25 ms locally; unnormalized, seconds to tens of seconds). A
3-second statement timeout makes a regression fail instead of hanging the run.

## AI retrieval budget

`TestAIRetrievalLatencyBudget` holds `store.AIRetrieve` (the knowledge base and the resolved
conversations an AI draft or triage suggestion may quote, `docs/internals/ai-retrieval.md`) to 200 ms
p95 warm. No screen waits for it: it runs inside a background AI task, before the provider is called.
It reads the knowledge base search budget's fixture (1,000 published articles of the 2,000 at the cap
in each workspace, 20 of them at 100,000 characters), builds their rows and adds 5,200 resolved
conversations of about 3,500 characters (more than the 5,000 a search ranks) to one workspace and
300 to the other. The query has 16 words, one in every text and one in half of them, the worst
case. Five warm-up searches, then 20 timed: 50–65 ms locally beside the other latency gates. The
window was cut twice instead of raising the budget: 20,000 conversations took 160–280 ms locally, and
10,000 took 210 ms p95 on the CI runner. If this gate fails, cut the window again.

## Intake queue budget

`TestIntakeQueueLatencyBudget` holds the store calls behind the intake queue to 100 ms p95 for a page
of 50 cards (`IntakeGatherings`: review, decided, review of one channel and scope, decided by the
rules) and 20 ms p95 for one card with its items, decisions and the 30 conversations it may join
(`IntakeGatheringByID`) and for the queue's summary (`IntakeSummaryOf`). The fixture is two workspaces
with 20,000 gatherings of three chat items each (a quarter waiting) in 200 groups, and the card's group
has 300 conversations. The candidates start from the group's items (`channel_thread_items_thread`), never
from the workspace's conversations. Five warm-up calls, then 40
timed. A card and its items are found by uuid: comparing `id::text` to a parameter skips the index and
took 17 ms on the dev host; the uuid compare takes 2 ms. Do not widen either budget.

## Procedures list budget

`TestProceduresListLatencyBudget` holds `GET /api/v1/ai/procedures` to 50 ms p95: 50 procedures, 20
of them live, 10,000 drafts of the last 30 days written under them, each with a billed call, and a
finished trial of 100 conversations for each procedure. The numbers of all procedures are read in one
query, and their last trials in another, never one per procedure, without parallel query and on one
connection; 17–22 ms p95 on a dev host that other work was loading. The count looks a conversation up
for a sent draft alone: joining every draft to its conversation cost a few milliseconds of it. Trial rows are counted before the join: with fifty
trials of 1,000 conversations each, joining first sorted on disk and took the list past the budget.
Do not widen the 50 ms.

## Setup progress budget

`TestSetupProgressLatencyBudget` holds the store call behind `GET /api/v1/workspace/setup` to 50 ms p95. The
inbox reads it on every load while the setup guide shows, and the setup flow polls it every 5 seconds. The
timed path is the slowest one: an admin of a workspace whose reply targets are off, so the median first
reply of the imported history is read for the reply targets suggestion. The fixture is 10,000 imported
conversations in the last 30 days and 2,000 older ones (a customer message, a received notice and a reply
each), beside a second workspace with 4,000. Ten warm-up reads, then 50 timed: 25–32 ms locally on
2026-11-11. On CI runners the same code measured 20 to 50.3 ms, so a round of 50 over budget runs again, up
to three rounds, and the fastest round's p95 counts (`bestOf`). The median is skipped when nobody would use it: reply targets on, an import running, or a
caller without `workspace:update` (`TestSetupSuggestionIsLeftOutWhenTargetsAreOnOrTheCallerCannotChangeThem`).
Seeding 30,000 conversations of five messages took 70 s, so the fixture was cut instead. Do not widen the
50 ms.

## Backtest report budget

`TestBacktestReportLatencyBudget` holds what the AI backtest report page reads to 50 ms p95 in the store,
like the setup progress: the run's report (`ai.Service.BacktestRunByID`: counts, totals, scores per tag
and type, causes, sorting), the first page of its rows (`BacktestRows`) and of its sorted conversations
(`BacktestSorted`). The fixture is the largest run a workspace can have, 1,000 scored and sorted
conversations across 30 tags and 30 types with two cited sources each, compared with two more models (the
report's group reads all three), beside a second workspace with a run as large. Ten warm-up reads, then 200 timed, `bestOf` 3: 12 ms locally on 2026-11-29 on a
loaded machine (30 ms with the comparison, on the same loaded machine). The rows are read by the run's primary key prefix (`workspace_id, run_id`), so no index
of its own was needed. Do not widen the 50 ms.

## AI draft read budget

`TestAIDraftReadLatencyBudget` holds the reads the reply box polls, `ai.Service.GetDraft` and
`ListDrafts` and the article's monthly count (`ArticleDraftsThisMonth`), and the triage card's read
(`LatestTriage`, which loads after the conversation and polls while a suggestion is written), to 20 ms
p95 in the store, like the other per-conversation reads. Two workspaces with 10,000 drafts, 10,000
suggestions and their tasks each, 100 of each on the conversation read: 1–8 ms locally. It is in `internal/httpapi`, which the latency shard builds
anyway; a test in another package would add a test binary to the slowest shard. A
draft's own wait (`?wait=` up to 20 s) holds no connection: a notification wakes it as the draft ends
(a read every 2 s is the safety net). `TestAIDraftWakeLatencyBudget` holds commit of a written draft to
the held request's answer to 100 ms p95 (100 rounds through the handler; 2–8 ms locally). The draft itself is written in the background: its sources are the AI retrieval budget
above, and the model's time belongs to no screen.

## Media library budget

`TestKBMediaLibraryLatencyBudget` reads the knowledge base search budget's fixture, to which
`seedKBMediaBudget` adds 10,000 library items (`domain.MaxKBMedia`) in the first workspace, spread
evenly between the rows of 20 other workspaces of 2,000 items each (as interleaved uploads leave a
workspace's rows, one in five on a page), and five links on each of its 2,000 articles (three
current). It first calls the unused page with the visibility map as stale as right after a large
import, which reads a heap page per row, and holds it to the 100 ms list budget (11–14 ms locally on
2026-10-20); then it runs `VACUUM ANALYZE`, the steady state autovacuum keeps, and holds the first page,
a search, the unused items largest first with their summary, the items in use, and the items missing
alt text sorted by name to 25 ms p95 (4–12 ms locally). Each path is called 20 times, not 50, since the
gate shares its CI runner with every other latency gate. The design asked for 10,000 items in each
other workspace too; the measured workspace stays at the cap, but the others hold 2,000 because 10,000
took 4 s more of seeding on the latency runner, against the 120-second CI budget.

## Help center request pages budget

`TestHelpCenterRequestPagesLatencyBudget` (#290) holds the request pages to 100 ms p95, HTML included, on
a workspace of 50,000 conversations from 5,000 contacts where the signed-in address has 200 (each with its
own mail, a private note on each) and one of 100 messages, beside a second workspace where the same address
has 200 more: Submit a request, the sign-in form, My requests' first page and its tenth (`?page=10`, past
the 200) and the request of 100 messages. My requests reads the address's contact first (unique
`(workspace_id, email)`), then its conversations by `conversations_workspace_contact_updated_idx` and their
messages by `messages_workspace_conversation_idx`, so the workspace's size does not count. Locally with
`max_parallel_workers_per_gather = 0` and one pooled connection, as CI runs: 2–8 ms p95 on 2026-12-17. The
pages send no email in the request: they queue it (`TestPublicPagesMakeNoExternalCall`).

## Request suggestions budget

`TestHelpCenterRequestSuggestionsLatencyBudget` (#344) holds the articles suggested for a request to the
inbox budget (100 ms p95) on the shared knowledge base fixture at the article cap: a web form's
`/suggestions` for a subject and a 4,500-character message, in English and in French, words that match
nothing, and Before you send (the help center's Submit a request answered with its suggestions, HTML
included). The ranking is the related articles' (`wordMatchSQL`): the shown articles' vectors read once,
no index (row security keeps Postgres from one), only the 24 longest words of the message counted.
Locally with `max_parallel_workers_per_gather = 0` and one pooled connection: 22–35 ms p95 on 2026-12-21.

## Help center pages budget

`TestHelpCenterPagesLatencyBudget` reads the knowledge base search budget's fixture, seeded once per
test binary for both gates (`sharedKBBudget`; seeding twice cost 33 s of the 120-second CI budget):
half of the articles published, all in one collection, help centers on. It loads each public
page 50 times, HTML rendering included: the home page, the first and last page of the collection
(1,000 published articles, 50 a page), a 9,000- and a 100,000-character article, searches with two
words, a short prefix, no match and a title, and the files for crawlers and AI assistants:
`sitemap.xml` and `llms.txt` (all 1,000 published articles; 17 and 19 ms p95 locally on 2026-10-28)
and the 100,000-character article's Markdown (4 ms). `TestPublicPagesMakeNoExternalCall` fails when
a help center source other than the admin's domain check names an outbound client (HTTP, DNS, SMTP). Each must stay at or below 100 ms p95 (6–16 ms locally).
A page is five short scoped transactions at most (slug lookup, settings and lock, collections,
articles, neighbours), and an article page a sixth for its related articles when they are not kept
yet; a 304 stops after the second. Workspace A carries a full theme with about
31 KiB of custom CSS, the worst case of what every page reads and hashes into the brand sheet's name
(page p95 unchanged, and the gate took 0.4 s longer locally).
`TestHelpCenterSignedInPagesLatencyBudget` holds the same pages, on the same fixture and budget, for a
visitor signed in to My requests (#343): one more short app-role statement checks the session and its
contact, the pages read `kb_help_center_shown_articles` with `app.help_center_signed_in` on, and nothing
is answered 304. A visitor without the session cookie pays nothing for it.

An article page also lists its related articles. That query reads every shown article's vector, so
the list is kept per knowledge base `content_version` and served from memory on later visits: the
gate's article pages went from 15 and 20 ms p95 without the list to 21 and 26 ms with it (44 and
90 ms before the list was kept). `TestHelpCenterPagesAfterAnEditLatencyBudget` holds the first visit
after a write, when the list is ranked again, to the same 100 ms p95: on the same fixture it grows
`content_version` before each of 20 visits to the 9,000-character article and to its French
translation (48 to 74 ms and 67 to 82 ms locally on 2026-11-22, about 30 ms of them the ranking).
On a knowledge base of 300 articles of 250 to 750 words with a French translation each, the query
alone took 7 ms median and 8 ms p95, 8 and 9 ms in French.

A workspace's help center analytics (GA4 or Plausible) is sent by the server after the page is
written: `PageViewed` only puts the delivery in a buffered queue and returns, and the sends run on
their own goroutines with a 5 s timeout each (docs/internals/knowledge-base.md › Analytics).
`TestAPageNeverWaitsOnAHangingAnalyticsServiceAndTheFailureIsShown` loads 20 pages while the stub
GA4 never answers and fails when one takes more than 100 ms.

`TestHelpCenterCustomHostLatencyBudget` gives workspace A of the same fixture an active custom domain
and loads it by host name: the first request, which looks the host up (cold cache, 15 ms locally),
then the home page, the collection and an article 20 times each (warm, 8–9 ms p95), all under the same
100 ms. The host lookup adds one indexed privileged query per host name per 30 s per process; requests
to `APP_ORIGIN`'s host and the slug hosts never make it (`TestAppRequestsNeverLookUpACustomHost`
counts the statements). A name no cache knows is charged to the client first (10 a minute), so 20
random names from one client make at most 10 queries (`TestRandomHostNamesCostABoundedNumberOfLookups`),
and a domain write forgets only its own names (`TestDomainWritesForgetOnlyTheirOwnHostNames`). The gate adds about 0.5 s to the timed shard once the fixture is seeded.

`TestHelpCenterOldFreshdeskAddressesLatencyBudget` adds to the same fixture the import ledger a real
migration leaves (a `kb_article` row per article and 25,000 ticket rows in each workspace, by
`generate_series`) and times old Freshdesk addresses 20 times each: a mapped article (301), a draft
and an unknown id (302 to the search) and a folder (301, which also reads the collection tree), all
under 100 ms (3–7 ms p95 locally). It checks that `import_items_source_id_idx` is partial (knowledge
base rows only), and runs `EXPLAIN (GENERIC_PLAN)` on the store's own statement for each entity
(`store.HelpCenterLegacyTargetSQL`), so a drift in the query or a plan that cannot use the partial
index fails. Its rows are removed by a cleanup registered before the insert. Seeding takes about
0.9 s, the visits about 0.3 s. Measured on a scratch database with 505,000 ledger rows (5,000 of them
`kb_article`): the partial index is created in 73 ms and takes 264 kB; the full index it replaced took
1.1 s and 24 MB.

`TestHelpCenterHostileArticlesLatencyBudget` holds an article page to the same 100 ms when its
100,000 characters are built to be slow to parse: one line of quote or list markers (`>`, `> `,
`1. `, `+ `, mixed), 1,500 quoted players, same-named ATX and setext headings, open links and
images, and emphasis runs (goldmark's quadratic paths: up to 24 s before `tame`, `headingIDs` and
`linkify`). Each article's first visit renders it cold and is held to the budget (6–35 ms locally);
then 20 visits (not 50, to spare the shared latency runner) read the kept page (4–12 ms).
`TestHelpCenterRenderedPagesAreNeverSharedAcrossWorkspaces` keeps that memory per workspace.

`TestHelpCenterThemePreviewLatencyBudget` holds the brand preview to the same 100 ms p95. A person
waits for it 300 ms after each pause in typing, so it is a keystroke path. On the same fixture,
workspace A with a full candidate brand (logo, favicon, links, seven colors, two fonts): the home page
and the first published article (100,000 characters) are each previewed 50 times through
`POST /api/v1/help-center/theme/preview`, after one warm-up. The article is also timed cold: its first
render on the fixture's new server, held to the budget, and it must be the rendered page, not the text
shown while a render runs late. It reuses the fixture's server and adds about 1 s to the latency
shard. On 2026-10-22 locally, before the
change: home 16 ms p95 (22 KB answer), article 19 ms (127 KB), cold 24–37 ms. After it: home
9–12 ms (6 KB), article 11–13 ms (110 KB), cold 13–30 ms. The change has two parts. The reads became
one transaction sent as one batch (`TestHelpCenterThemePreviewReadsInOneTransaction` counts the
transactions: as many as reading the saved theme). `site.css` is linked by its immutable address
instead of being inlined in every answer.

## Help center suggestions budget

`GET <help center>/search/suggest?q=` runs `SearchHelpCenterIn` with limit 8: the results page's query,
so it reads every vector of the workspace and costs time linear in the number of articles.
`TestHelpCenterPagesLatencyBudget` (the search budget's fixture, 1,000 published articles; five suggest paths) and
`TestHelpCenterSuggestionsAt5000ArticlesLatencyBudget` (5,000 short articles seeded by SQL; Done-when
of #733) hold p95 under 100 ms and 200 ms (measured with `max_parallel_workers_per_gather=0` and
`pool_max_conns=1`, as CI is slower and has no parallel query). CI runs no `Benchmark*`, so the
Done-when's "Go benchmark" is that latency test. The cap is still `domain.MaxKBArticles` (2,000);
5,000 is a safety margin, not a promise, and no budget was raised. An answer for the same words, help
center and hour is a 304 before the database is touched.

## Help chat page budget

`TestHelpChatSetupReadLatencyBudget` reads `GET /api/v1/help-chat`, what Settings → Help chat opens on,
on the knowledge base search budget's fixture (1,000 published articles): the help center, the AI the
chat would answer with, how many articles it answers from and the two read most in 30 days (counted in
a help chat transaction, as the chat reads them). It holds 100 ms p95 over 30 reads (18 ms locally),
the fastest of up to three rounds (`bestOf`).

## AI chat turn budget

`TestAIChatTurnSetupLatencyBudget` reads the knowledge base search budget's fixture (1,000 published
articles of workspace A, 20 of them 100,000 characters: too large to send whole) with a help chat
channel and the AI chat feature on the server's provider (the recording fake). It times 40 questions,
each from a new browser, from the request to the call of the provider: the channel and feature checks,
the chat and its turn, the set of articles and its fingerprint (read once per question, without
bodies), the excerpt search and the prompt, at or below 100 ms p95 (41 ms locally). Reading a chat back
by its cookie (`GET …/chat/session`) stays at or below 50 ms p95 (4 ms locally). The first question
measures the set of articles (and, with Claude, asks `count_tokens`) and is left out: it happens once
per set of articles and model. The time the AI takes is the provider's, not the server's. The chat page
and an article with its chat box are help center pages and keep the inbox's 200 ms p95 (4 ms and 6 ms
locally). A round of 40 questions whose setup p95 is over budget runs again, up to three rounds, and the
fastest round's p95 counts (`bestOf`; one CI run measured 128 ms on unchanged code); the chat read p95 is
the fastest of the rounds that ran. Their scripts have budgets of their own, gzip: chat.js 25 KB (11 KB), widget.js 6 KB (2 KB),
chat.css 8 KB (6 KB), `TestTheChatFilesStayInTheirBudget`; none of them is in the web app's bundle.

On 2026-11-10 and 11 the gate failed on main in 3 of 6 runs (106 to 119 ms) with nothing new on its
path: since 2026-11-05 the same code measured 50 to 157 ms from one CI run to the next, so the gate
had no headroom. Measured per step on the dev host, median of 20 turns per language: the database took
28 ms (the excerpt search's scoring 18 ms, the set of articles 2 to 3 ms, the size of the knowledge
base 1.5 ms), and Go took 19 ms before the call: the chat filter's phone number pattern over the
excerpts (up to 180 KB) 12 ms, and the folding of every long article the search excerpts 6 ms. Both
scale with the CPU a busy runner leaves. The filter now reads the articles' phone numbers only at the
first sentence of an answer that holds one, and then only in the runs of characters a number is made
of; folding sends only the characters outside ASCII through NFD. Go before the call is now about
6 ms: median 47 to 30 ms (primary language) and 50 to 35 ms (French) locally, and p95 102–106 ms to
64–69 ms with the test on one CPU beside a busy loop. The scoring is the floor of what is left:
reading each vector directly or through `strip` instead of `|| ''::tsvector` took the same time.

The same day the gate was found to pass without measuring: run again in one binary (`-count=2`), it
found no AI retrieval rows (the first run's cleanup had removed them and nothing was queued to build
them again), every turn ended `no_source` before the provider, and it passed at p95 −2562047 h.
Every timed turn must now call the provider, or the gate fails. It and `TestAIRetrievalLatencyBudget`
clear the fixture's retrieval rows before they seed their own and when they end; this gate queues
every published article and builds its rows as the worker does. Both measure in any order and
with any `-count`.

## Results budget

`TestResultsComputeAndReadStayInBudget` (in `internal/httpapi`, so the latency shard builds no new test
binary) holds the background compute of one workspace's results page to 2 s, best of three: no screen
waits for it (the page reads a stored snapshot), but it holds a connection. The fixture is a busy team:
5,000 Colliedesk conversations over 30 days (a customer message and a reply each, half resolved) and
20,000 imported Freshdesk tickets in the baseline's window, with stats and time logged on a quarter.
The help center has 200 published articles read in two languages on each of the 30 days (12,000 view
rows) and a link in every Colliedesk reply, a quarter of them also to article 1.
Measured on the dev host: current numbers 130 to 175 ms, baseline 550 to 790 ms; seeding takes about
5 s. The baseline cost is mostly writing the ~65,000 rows of the conversations behind its numbers; a
foreign key from those rows to conversations tripled it and was dropped (`docs/internals/results.md`).
On the same data the page's read (`store.ReadResults`: the state row, one snapshot of each kind and the
help center section, read live) is held to 20 ms p95 over 200 calls (9.4 ms locally, 1.5 ms before the
help center), the stats of the most used article (`store.KBArticleStats`, the editor's box and the
replies behind "Used in replies") to 20 ms p95 (5 ms locally) and the list a number opens (`result=` on
the 5,000 conversations of the 30-day volume, a page of 50) to the inbox's 100 ms p95 (9 ms locally);
one seed serves all four. Do not widen any of them.

## In your history budget

`GET /results/history` reads the newest history snapshot, the live state of the import's read and the
backtest, and the workspace's switch steps: `TestResultsHistoryLatencyBudget` holds it to 100 ms p95 on
5,000 imported tickets, 20 questions and 200 backtest rows, beside a second workspace of the same size,
with one database connection and no parallel workers. Counting them is the worker's job, never a
request's. Do not widen it.

## Team report budget

`TestReportStaysInBudget` (in `internal/httpapi`) holds the team report (#121) to: the last 30 days
50 ms p95, 366 days 100 ms p95 for each group (`group=agent`, the total and the team; `group=tag`, the
tags), the list a count opens (a year's resolved conversations of one member, a page of 50) the inbox's
100 ms p95, and a refresh after 5,000 conversations changed 2 s, best of three. The fixture is a busy
team's year: 100,000 conversations over 366 days, 8 members (one left), 30 tags with one or two on each;
the newest 5,000 have messages and status history for the refresh, the facts of the rest are written
directly. The conversations are inserted in one statement with their numbers, the numbering trigger
off for it in the test's own database (on, it bumps one counter row per insert: 15 s locally, 38 s in
CI). Measured on the dev host with `max_parallel_workers_per_gather=0`, also with `pool_max_conns=1`:
30 days 5 ms (by tag 6), 366 days 30 ms (by tag 37), the list 8 ms, the refresh 150 ms, the seed 6 s.
CI ran the same reads about 2.2 times slower (run 47617208538).

How it fits: the report reads only its fact tables, never conversations or messages. Live counting from
messages was ruled out (a year is seconds). The assignee and tags are kept in the facts
(`report_conversations.assignee_id`, `tag_ids`) instead of joined (the join alone cost 35 ms on a year);
the per-tag numbers read `report_conversation_tags`, the facts once per tag, instead of unnesting every
conversation's tags (45 ms). Durations are generated whole-second columns. Each group is one statement
that only gathers: a hash aggregate collects each row's seconds into an `int` array, and Go takes the
median and p90 by selection (`medianAndP90`, the results page's own numbers, checked against its sort).
Ordered-set aggregates (`percentile_cont`/`percentile_disc`) sorted each group: 211 ms for a year, 170
with `work_mem` raised, 120 with both groups in one statement; only parallel workers brought them under
the budget, and CI does not promise them (168 ms there). Both groups in one call stay above it without
parallel workers (about 60 ms locally, so 130 in CI): one call answers one group, and the By tag tab
asks for its own. The CSV reads both, outside the budget.

## Milestone checks on the message path

Every stored inbound channel message runs `milestones.RecordCustomerMessage` and every stored reply runs
`milestones.RecordReply` (`docs/internals/workspace-milestones.md`), inside the transaction that stores the
message. Each is one statement. The usual case is a workspace that has recorded the milestone already: the
statement finds it through the unique index `workspace_events_first` (workspace, kind), and then writes and
reads nothing else. The rules (live sender, channel, queued delivery) are evaluated only for the one message,
by its id, and only when the milestone is missing, so the cost does not grow with the workspace's messages.
`TestMilestoneHotPathLatencyBudget` holds each check to 5 ms p95 on a workspace with 5,000 live inbound
messages, 5,000 delivered replies and 500 conversations, next to a second workspace of the same size. Measured
on the dev host: 0.09 ms for each, about 0.1% of the 100 ms request budgets they run in. Do not widen the 5 ms.
A workspace's first customer message and first reply each write one row, once.

## Arrival rules on the message path

A customer's message that opens a conversation runs the workspace's arrival rules (`docs/user/rules.md`,
`applyArrivalRules` in `store/arrival-rules-run.go`) inside the transaction that stores it, on its
connection only. The read is one statement through the partial index `arrival_rules_order_idx`
(workspace, position; enabled and not in the trash), sent with its savepoint in one round trip; the rule
that matches writes its actions and its run in a second. Conditions come as two text arrays, not JSON.
Matching is plain Go (`internal/arrivalrules`): the message is lowercased once, a body condition reads at
most 64 KB and searches from the needle's rarest byte in that body, handing over to `strings.Contains`
when that keeps failing, so a body made against it still costs linear time. A workspace keeps at most 100
rules of at most 10 conditions. `TestArrivalRulesHotPathLatencyBudget` (package `store`) holds the rules
to 5 ms p95 with 100 enabled rules of 10 conditions, every one read against a 64 KB body, the last one
matching, and 5,000 runs stored. Measured on the dev host under load (load average about 38): 3.6 to
4.8 ms, of which matching is about 0.4 ms. Do not widen the 5 ms.

The rule list (`GET /api/v1/rules`) counts each rule's matches over 30 days through the index
`conversation_rule_runs (workspace_id, rule_id, ran_at DESC)`; the same test holds it to 200 ms with 100
rules and 50,000 runs (measured 8 to 16 ms).

## Rules after a wait

The time rule worker (`internal/timerules`, every minute on every server) lists, across every workspace,
the pairs of an enabled rule after a wait and a conversation that are due (`TimeRulesDue` in
`store/time-rules-run.go`), then runs each in its own workspace. Joining every rule with every waiting
conversation and checking each pair for a run costs rules × conversations: 3.3 s for 100 rules and 50,000
conversations already handled (#867). So each rule keeps a scan mark (`arrival_rules.due_scanned_until`):
a round that went through everything due without an error moves it to the database's time as the round
began, and the next round looks only at waits (and unassignments) that began after the mark less the
rule's hours and a two-minute overlap, through `conversations_waiting_idx` and
`conversations_unassigned_idx`. A save, turning the rule on or a restore clears the mark. A wait is
always stamped with the time of the write, never earlier, so nothing becomes due before a mark. A miss
(other conditions that did not match) is recorded in `time_rule_misses`, and a run claims its row in the
unique index `conversation_rule_runs_wait_idx`, so the overlap never acts twice.
`TestTimeRulesDueLatencyBudget` (package `store`) holds one listing to 100 ms with 50,000 open and
pending conversations whose waits span 30 days, 100 rules of 1 to 48 hours with a body condition, each
scanned a minute ago, and what came due since already run. Measured 4.6 to 12.5 ms. Do not widen it.

## Conversation presence budget

`TestConversationPresenceLatencyBudget` holds the store call behind
`PUT /api/v1/conversations/{id}/presence` to 20 ms p95. Every tab with a conversation open sends it
every 5 seconds. One transaction removes the workspace's expired rows, upserts the tab's row, trims
the person to 20 rows and reads who else has the conversation open. The fixture is three workspaces
of ten people on 2,000 conversations, each person with three tabs and an agent token: 40 live rows in
the timed workspace, 16 on the timed conversation, and 40 expired rows in each other workspace. Every
statement is bounded by the workspace (`workspace_id` leads every index of `conversation_presence`).
Measured on the dev host: 2 ms. Do not widen the 20 ms. The presence statement also reads whether the
tab was writing (in the same batch, no extra round trip) and notifies a live chat only when that changes.

## Live chat budget

`TestLiveChatReadLatencyBudget` holds the store reads behind a visitor's `GET /chat/live` (the chat and
its timeline) and the team's `GET /api/v1/live-chats` to 20 ms p95 each. The fixture is 2 workspaces of
5,000 conversations, 200 live chats each (20 going), 50 lines a chat; 10 warm-up calls, then 200 timed.
Measured on the dev host: visitor 2.7 ms, team 5.9 ms. `TestLiveChatWakeLatencyBudget` holds a commit
that notifies to the waiter's return to 50 ms p95: 50 waiters on 50 conversations of 2 workspaces, 100
commits; a waiter of the other workspace never wakes. Measured: 0.6 ms. A waiter holds no database
connection (`livechat.Hub`, one `LISTEN` connection a process), so held requests never take the pool.
Do not widen either budget.

A held request takes a connection of the browser's own: on Colliedesk Cloud (HTTPS through Caddy) it is
multiplexed over HTTP/2; on a self-hosted install served over plain HTTP/1.1 it holds 1 of the browser's
6 connections per tab, and only while a help chat answers live. An open conversation waiting for an
automatic draft holds one more, so 3 windows visible at once, each in a live chat team and waiting for a
draft, use all 6 and other requests wait for one to end (hidden tabs start no new one). The visitor's held `GET /chat/live` ends
after at most 25 seconds (half the time a chat counts as open, at most).

## Bulk conversation update budget

`TestBulkUpdateOfFiftyConversationsCostsNoMoreStatementsThanOneAndStaysInBudget` runs against real PostgreSQL. It updates 50 conversations (status, assignee and a tag) through `PATCH /api/v1/conversations`. Two gates:

1. The number of SQL statements for 50 ids must equal the number for 1 id. This gate is deterministic: the cost never grows with the ids, so the API never runs one statement per conversation.
2. The best of five runs for 50 ids must take at most 100 ms. The best of five keeps one scheduling stall on a shared host from failing the gate.

Every conversation of the gate is in a chat whose channel tells each status, so the gate covers the status notices too: the update only marks each conversation with the status to tell (`conversations.status_notice_due`, in the same `UPDATE`), and the status notice worker (`autoclose.Notices`, every 5 seconds) sends them after the commit, one transaction per conversation that takes the mark. Sending them inside the update cost 368 statements for 50 ids. A status change of the conversation by any other way clears its mark (trigger `conversations_status_notice_clear`), so a notice never tells a status the conversation left.

If the gate fails, look for a statement inside a loop over the ids. Do not raise the 100 ms threshold.

The bulk update locks the conversation rows first (`ORDER BY id`), then touches `conversation_tags`. The single-conversation tag endpoints use the same order, so the two never wait for each other. `TestBulkAndSingleTagAddsOnOneConversationDoNotDeadlock` pins this.

## Outbound webhooks

Queuing is a row trigger inside the change, so it counts against the change's own budget (bulk update,
100 ms for 50 conversations). `TestWebhooksAddLittleToAChange` runs 30 interleaved rounds of a bulk
status change of 50 with the trigger off and with 0, 1 and 10 webhooks: without a webhook the fastest
run may cost at most 2 ms more, and with 10 the fastest stays inside the budget. Measured on
2026-12-25 (Apple silicon, loaded machine, p50): no trigger 10.5 ms, none 8.2, one 12.1, ten 13.3.
`TestWebhookClaimLatencyBudget`: claiming with 100,000 deliveries queued in 100 workspaces takes at most
50 ms (measured p50 4.3, p95 16.0). `TestDeletingConversationsStaysFastWithALongWebhookLog`: deleting
5,000 conversations with 100,000 log rows (about 0.9 s).

## MCP tool budget

`TestInboxSearchLatencyBudget` (package `mcpserver`) runs against real PostgreSQL with two workspaces and 100,000 contacts in all. The first workspace has 5,000 conversations of 3 messages each, spread over 50 customers; the rest of the contacts are filler. A client calls `colliedesk_inbox_search` (once with a status filter, once with a text search, 50 rows each) and `colliedesk_conversation_get` 50 times each through the real `/mcp` endpoint. Each path must stay at or below 100 ms p95, the same as the inbox gate above: the tools add a few small REST calls (identity, team, customers by id) to one list query.

The contact lookup by id is the call that depends on table size. It must compare uuid values so that the `(workspace_id, id)` index is used; comparing `id::text` scanned all 100,000 contacts and put the status page at 133 ms and the text search at 160 ms. If this gate fails, run the contact query by id with `EXPLAIN (ANALYZE, BUFFERS)` before anything else.

It runs in the normal Go suite and in CI (about 11 seconds, most of it seeding). Do not raise the threshold or shrink the fixture to pass.

## MCP tool list budget

A client that loads every tool pays the whole tool list in its context on each session, before any
work. `TestToolsListStaysWithinItsBudget` (package `mcpserver`) lists the tools through the real `/mcp`
endpoint with no toolsets named, which is the default toolset (`docs/internals/mcp.md`, "Toolsets"),
and holds the JSON at or below 600,000 bytes. It logs the size of `?toolsets=all` too, with no gate: a
client that asks for every tool chose to pay for it. Clients with tool search (Claude Code) load a
tool only when it is needed; others load all of it. A tool that would take the default over the budget
goes in another toolset, or the default's schemas get shorter; never raise the budget.

Output schemas are most of the list, and many tools return the same shape (an article, a fix attempt,
an import). A shape of 500 bytes or more, as compact JSON, is listed in one tool only
(`advertisedOutputs` in `output_shapes.go`). The tool that lists it is, in order: one of the start tools
the server's instructions name (`colliedesk_whoami`, `colliedesk_inbox_search`,
`colliedesk_conversation_get`), the place nearest the top of an output, a `_get` tool, a read tool, the
shortest name. A place inside an `anyOf`, `oneOf` or `allOf` never lists a shape, because a reader
cannot name it. Every other tool carries the shape's `type` and the description "Same shape as
`field` in tool's output.". The listed copy may itself name the tool of a smaller shape inside it.
Two tests in `output_shapes_test.go` hold this: `TestNoOutputShapeIsSpelledOutInTwoTools` fails when a
shape of that size is listed twice, and `TestASharedOutputShapeNamesTheToolThatSpellsItOut` follows
each reference and requires the full shape at its end. `Spec.Output` stays the full schema, and the
tool tests check every result against it, so a new tool writes its full output schema and never trims
it by hand. The operator endpoint lists full schemas; it has no budget.

On 2026-11-12 the list was 574,966 bytes for 246 tools. On 2026-11-20 it was 599,776 bytes for 254
tools before shared shapes and 430,547 bytes after, with 105 references, none more than 2 deep.
On 2026-11-30 it was 599,933 bytes for 310 tools; the id pattern (`uuid` in `catalog.go`, about 300 ids)
then wrote its three middle groups once (`(-[0-9a-fA-F]{4}){3}`, the same ids in 24 fewer bytes each),
and with the two help chat tools of #405 the list was 594,570 bytes for 312. On 2026-12-03 it was
599,462 bytes for 315 tools; the list was then split into toolsets (#857): the default toolset is
146,628 bytes for 57 tools, and `?toolsets=all` is 600,403 bytes for 315 (whoami now names the
toolsets).
The three arrival rule tools of #103 (delete and restore as one `colliedesk_rule_trash`) took it to
599,462 bytes for 315.
Then tools of the same resource, effect and permissions were merged (#857): the default toolset is
147,073 bytes for 55 tools (the trash lists folded into the inbox list tools add a few hundred bytes),
and `?toolsets=all` is 569,648 bytes for 277.
On 2026-12-29 the default toolset is 188,404 bytes for 66 tools: `colliedesk_conversation_chat_get` and
`colliedesk_ai_triage_decide` joined it (6,558 bytes) because the `next_step` of a conversation names them.

When a new tool does not fit, shorten output schemas and descriptions or merge tools. When that is not
enough, split the list into toolsets a client chooses, with the daily inbox tools as the default. Do
not raise the budget to pass.

## Ticket open (timeline read and request order)

A ticket opens on three independent reads: the list, the conversation detail and its messages (plus time entries). `inbox-route.test.tsx` pins that a ticket opened by its address requests messages, time entries, list and detail at once, before the list or the detail answers, and that these go out before the side lists (agents, tags, saved replies, email channel). A browser allows six HTTP/1.1 connections per host, so a request queued behind the side lists is a request the person waits for. `TestTimelineReadWithHeavyHTMLMailStaysInBudget` holds `GET .../messages` for 60 HTML messages with 30 remote images each (HTML rewritten to proxy addresses, no image host called) to 100 ms p95 (measured 38 ms).

Measured on a local stack with 304 conversations, cold page load of a ticket by address, Chrome, median of 12 runs (server answers in 3 to 5 ms): at 0 ms RTT the last conversation API response ends at 217 ms and is bound by the JavaScript boot (first API request leaves at about 175 ms, JS 197 KB gzip); with 60 ms RTT it ended at 601 ms before the change and 355 ms after. What code cannot remove: bundle download and boot before the first request, and one round trip. The infra levers that reach 200 ms for users far from the server: serve the app and API from a region near the users (a VN user to a Hetzner EU host pays about 250 ms per round trip alone), HTTP/2 or HTTP/3 and brotli at the proxy, and long-lived cache headers on hashed assets so only the first visit pays for the bundle.

Warm open (a click on a list row, synthetic data, 5 tickets including a 285 KB HTML report, Chrome, local stack, medians of 16 to 20 runs): the first open of a ticket in a page costs 118 to 146 ms and an open of a ticket seen a moment before costs 47 to 54 ms, the same at `ed2400b` (plain-text view) and at the head (formatted view: 143/50 ms and 140/52 ms by click, 140/52 ms and 118/54 ms by `history.pushState`). A report of 70 ms "warm" against 192 ms came from comparing runs with a warm cache against all runs including each ticket's first open; they are different measurements. `inbox-route.test.tsx` pins what keeps the warm open fast: a ticket opened from the list renders its header and composer from the row and makes no detail request, and an address that is in the list does not wait for a pending detail.

## Configuration reload cost

Each `collie serve` reads which configuration version it should run every 5 seconds (one privileged
transaction: the state row, the current version's values, the products) and writes its heartbeat
(`server_processes`, one upsert and one delete): about 0.4 queries a second per process on the owner
pool, and one idle connection held by `LISTEN colliedesk_config`. A request never waits on it: the handler
swap is an atomic pointer, and settings read at each use are an atomic load.

## Attachment thumbnail budget

The timeline and the gallery's strip show a picture attachment as its thumbnail
(`GET /api/v1/attachments/{id}/thumbnail`, at most 320 px), not the original: before it, a conversation
with 12 phone photos downloaded tens of megabytes on every open, since the original is `private, no-store`.
`TestAttachmentThumbnailLatencyBudget` makes the thumbnails of six 12-megapixel JPEGs (4000x3000, the first
view of each) and reads a kept one 50 times. Making one must stay at or below 400 ms for the slowest of the
six; reading a kept one at or below 20 ms p95. Each make is timed up to three times, the kept thumbnail
forgotten before each, and the fastest counts; the 50 reads run again, up to three rounds, only while their
p95 is over budget (`bestOf`). Noise only adds time: on CI runners the same code's slowest make measured
107 to 498 ms, while a 500 ms sleep in the make still fails the gate at 625 ms. On 2026-11-05 on an Apple M4: made in 96 ms median, 101 ms
slowest; read 4.7 ms p95. A thumbnail is made once, on its first view, and kept with the attachment
(`attachments.thumb_storage_key`); a file that is no readable picture is recorded as having none, so it is
not decoded again. Nothing waits for it before the screen is usable: the images load lazily after the
timeline renders. Decoding shares the media package's 128 MiB budget with knowledge base thumbnails, so a
12-megapixel photo (48 MB decoded) runs two at a time: the first view of a conversation with 12 new photos
fills its thumbnails over about 0.6 s. A picture over the budget (above about 32 megapixels) gets none and
shows its original. Do not widen either budget; make the decode cheaper instead.

## Web bundle budget

`corepack pnpm bundle:check` reads the production Vite output. The largest JavaScript asset must be at most 200 KiB gzip. The largest CSS asset must be at most 30 KiB gzip. `make test` builds the bundle before running this gate; in CI it runs in the e2e job, after that job's Vite build of the same commit, and a failure fails CI like any other step.

On 2026-10-20 the first bundle was 203,268 bytes of 204,800. Plan and billing, the locked screen, the trial survey and their strings (and those of Report a problem) moved to their own chunks, which brought it to 200,433; the knowledge base then added only its rail link and routes (201,420). Its pages with the preview and `remark-gfm`, and the help center card in Settings are lazy parts; the rail link preloads them on hover and focus. The article editor (CodeMirror 6) is a chunk of its own, 117,572 bytes gzip plus 1,502 bytes of CSS, loaded only by an article page; `kb-chunk` is 20,890 bytes. The first bundle went from 201,430 to 201,440 bytes (+10, the names of React hooks the chunks now import) and its CSS from 14,267 to 14,263.

On 2026-10-25 Settings → Channels (its pages, the channel registry and every channel's panels) went into lazy parts; the first bundle reached 204,742 bytes with the routes, the composer's channel notices and the nav. The agent request card imported the "Send from Gmail" part from the email channel section, which pulled the whole section (and its forms) into the first bundle; the part is now its own module (`settings/gmail-part.ts`), bringing it to 202,301.

On 2026-10-27 Autofix (the bridge to the customer's own coding agent) kept in the first bundle only the rail's Fixes link with its wrench icon and count (`useAutofixStatus`, one `GET /api/v1/autofix/status` a minute), the two routes, the slots in the conversation details and under the thread header, the Settings menu item, the request card's branch for Autofix calls, the composer's listener for a reply put in from elsewhere (`colliedesk:insert-reply`, used by Draft reply): 203,612 → 204,698 bytes (+1,086), CSS 16,828 → 16,833. Every Autofix screen (the conversation block, the send dialog, Fixes, Settings → Autofix, the request detail) is one lazy part, `autofix-chunk`: 25,451 bytes gzip plus 4,339 of CSS; the rail link preloads it on hover and focus. That leaves 102 bytes under the gate: the next feature has to move something out first. Measured with Playwright on a local `collie serve` (Chromium, 1,280 px, the Autofix routes answered by the test page, median of 5): rail → Fixes with its groups 68 ms, a click on a conversation → its Autofix block with the track 37 ms. Going to GitHub to confirm a fix leaves the app and is not counted; the page it comes back to shows the fix as Sending at once and reads it again every 3 seconds while it sends. On 2026-10-28 the Autofix end-to-end test (P6) measured it again against a real `collie serve`, PostgreSQL and the GitHub stand-in (`cmd/github-stand-in`), not routes answered by the test page: Chromium, 1,280 px, an Apple M4, assets cached, median of 5, each time read in the page (`performance.now()` checked every animation frame, since Playwright's own retries add up to 250 ms that are not the app's). Rail → Fixes with its groups 28 ms; a click on a conversation → its Autofix block with the track 38 ms; back from GitHub (the callback's redirect and a full load of the conversation's address) → the block's Sending or Sent badge 116 ms from the start of that navigation. The first bundle is 204,705 bytes (raw size unchanged; +7 gzip only from the new chunk names it references), `autofix-chunk` 25,782 bytes gzip (P6 fixes: the GitHub address is checked before leaving and a refusal is said; the issue's creator on the timeline) plus 4,312 of CSS.

On 2026-10-29 the AI chat (Settings → Built-in AI → AI chat, a chat's transcript at `/settings/ai/chats/<id>`, the Help chat channel's panels) went into the existing lazy parts: the first bundle keeps only the `help_chat` value of the conversation channel and the AI settings route as a splat (`/settings/ai/$`, one route for the page and its transcripts instead of one more). The help chat panels read the help center's address with their own small request rather than the knowledge base's API module, which would have become a shared chunk the first bundle lists. On top of the lazy-only words moved out of `messages.ts` the same day, the first bundle is 199,668 bytes, CSS 17,312.

On 2026-10-30 the setup flow (`/setup`, one step per screen) became a lazy part, `setup-flow` (3.4 KB gzip plus 1.4 KB of CSS); the steps it embeds come from their existing chunks (the email channel's panels, `import-route`) and a small shared one (`use-invites`). The first bundle keeps the two routes, the full-screen branch of the layout and `preloadSetupStep`, which the guide's step links call on hover and focus to fetch the flow, the setup data and what the step embeds together: 201,094 → 201,421 bytes (+327), CSS unchanged at 17,695.

On 2026-11-23 a page whose chunk is gone after a deploy loads the app again by itself (#776): a tab opened before a deploy runs the old build, and the server only keeps the current build's hashed files, so the first page it opens that it has not loaded yet answered 404 and showed "This part of the page could not be loaded". Route loaders pass the address being opened to `lazyPart.ready`, and a failure there makes one full load of that address (`lib/stale-build.ts`; a mark in session storage stops a second reload within a minute, so a real network fault still shows `PartUnavailable`). A load ahead of a click (hover) reloads nothing; a part drawn inside another page (a picker, a dialog, a block in a conversation) never reloads by itself, as the person may be typing. Keeping old builds' files on the server was not chosen: the assets are embedded in the binary. The recovery adds about 320 bytes to the first bundle. The same change took `kb-api` out of it: the inbox reads the help center list from `help-centers-api`, which imported the languages schema from `kb-api` and so pulled the whole knowledge base API in; the schema now lives in `help-centers-api` (`kb-api` re-exports it). Measured locally: 204,072 on `main` → 202,135 bytes, CSS unchanged.

On 2026-10-21 the reply box got **Articles** (link a help center article in a reply). Its first version kept the button, its strings, the link format and the extended saved reply picker in the first bundle: 201,985 → 202,563 (+578). The saved reply picker and the articles picker then moved together into one lazy part, `reply-pickers` (1.7 KB gzip, plus a 4.0 KB chunk of the API calls and strings it shares with the knowledge base pages), which the composer starts loading when it mounts; the first bundle keeps the two buttons and the part's loading and failure states: 201,776 bytes (−209 against 201,985), CSS 14,267 → 14,317.

On 2026-10-22 the help center card got its brand settings and preview. They are a chunk of their own
(`help-center-theme-form`, 5.9 KB gzip, 0.8 KB CSS) that the card asks for when its own chunk runs,
by a plain `import()`: through `ui/lazy-part`, or with its CSS in the card's chunk, the first bundle
would have had to export `lazyPart` to it or list one more file to preload. The library picker
comes from `kb-chunk` when someone opens it, so it adds no shared chunk. The first bundle holds the
same modules and went from 203,371 to 203,370–203,372 bytes across builds (the content hashes of the
chunk names it preloads compress differently; the refusal's `detail` moved from `ConflictError` to
`InvalidRequestError`, so a 422 keeps its field messages, at no cost). Its CSS stayed at 14,413.

On 2026-10-22 the in-app Freshdesk import (#97) brought the first bundle to 203,852 bytes, and collision detection (#101) needed about 1,100 more. Settings (its route and every section: team, email channel, saved replies, web form, help center, preferences) moved to a lazy part, `settings-route` (7,988 bytes gzip), as Plan and billing already was: the first bundle went from 203,852 to 196,712. The rail link starts loading the chunk on hover and focus; while it loads, `/settings` keeps an empty Settings page (`aria-busy`), so nothing jumps when the sections arrive. Measured with Playwright on the dev host against the e2e server: from a click on the rail link to the Settings heading 29 to 88 ms (5 runs), a full load of `/settings` 64 to 86 ms (3 runs).

On 2026-10-22 presence (issue #101: who else has a conversation open) first kept its list marks, the lines under the conversation title and the tab's heartbeat in the first bundle and went over the gate (204,929). They moved to one lazy part, `presence-view`, loaded once a conversation is open (after the ticket's own requests) or somebody else is on a listed one; the first bundle keeps the two small hooks, the API calls and the schemas: 204,078 bytes, CSS 14,641, before Settings moved out; with it, 197,547.

On 2026-10-22 Settings → AI (#89: AI providers and features) became its own lazy part, `ai-route` (9,400 bytes gzip plus 2,380 bytes of CSS), with its strings, schemas and calls. The first bundle keeps the menu link, the route and the `ai` field of the public config: 198,143 → 198,290 bytes (+147), CSS unchanged at 15,444. The page asks for nothing before it opens, and no inbox or conversation request waits for an AI provider.

The same day its Usage tab, the paused and allowance notices and the automatic-runs dialog grew `ai-route` to 12,071 bytes gzip plus 2,854 of CSS; the first bundle did not change. The usage of a month is asked for only when the tab opens. AI work runs as background tasks (`ai.Worker`): no request waits for a provider.

On 2026-10-23 the results page (#100) became its own lazy part, `results-route` (its strings, schemas, page and CSS); the first bundle keeps the rail link with its chart icon, the route, the `result` inbox filter, the public share page's route and the strings of a refreshed list: 201,489 → 202,056 bytes (+567); the share page is a lazy part of its own. Its CSS went from 15,890 to 15,893: the mobile filter chips now wrap instead of scrolling sideways, so a filter is never out of view.

On 2026-10-31 the Zalo OA pages, conversation numbers and response targets (their Settings pages are lazy parts) left 24 bytes under the gate with what the inbox itself needs (a conversation's code and target mark, the Targets filter, one timer that reads the list again when a mark comes due). The Markdown renderer of replies and notes (`react-markdown` with micromark and mdast, which `kb-chunk` shares) moved to a lazy part, `markdown-render`: the inbox starts it when it opens, before a conversation does, and a reply reads as plain text until it is there. First bundle 204,776 → 167,383 bytes (`bundle:check`); the renderer's shared chunk is about 37 KB gzip. Measured with Playwright on a local `collie serve` (Chromium, 1,280 px, an Apple M4, a new browser context each run so no chunk is cached, median of 7), against the same build without the lazy part: a conversation opened by its address, from navigation to its note's Markdown on screen, 131 ms (137 before; the plain text shows at 122 ms and turns into Markdown 9 ms later); opened from the inbox, from the click, 26 ms (19 before; the renderer has loaded by then). Cumulative layout shift is the same with and without it (0.030 to 0.034, from the page's own load): the plain text and the Markdown of a reply take the same lines.

On 2026-11-20 the grey placeholders of the list, the timeline and sign-in (#639) added 545 bytes (204,142 → 204,687 measured locally; CI measured 205,073 and failed the gate). `settings-nav.tsx`, which the app shell imports for the sidebar's Settings links and menu slot, pulled the whole Settings menu and every string of `settings-messages.ts` into the first bundle. Those shell-facing pieces (the link renderer, `NavItemContent`, `hrefFor`, the menu slot and the page paths) moved to `settings-nav-link.tsx`, and the strings now load with Settings: 204,687 → 199,089 bytes. CI's Node compresses the same file about 390 bytes larger than a local Node 22.22, so a local measurement within 400 bytes of the gate is not a pass.

On 2026-11-21 the knowledge base's visual editor (#675) added 65 bytes to the first bundle (199,306 → 199,371 measured locally; CSS unchanged at 29,369): the editor choice in `/me` and its strings. Tiptap and ProseMirror are a lazy part of their own, `visual-editor` (140.84 KB gzip, 0.80 KB of CSS), and hold no CodeMirror; the toolbar both editors share is `editor-frame` (8.38 KB, 1.80 KB of CSS), so the Markdown editor's chunk went from 123.57 to 118.27 KB and `kb-chunk` from 81.59 to 84.47 KB (CSS 12.15 → 12.40). An article page loads only the editor the person writes in (`preloadEditor` in `features/kb/editor-part.ts`; both while `/me` has not answered yet), and the other chunk loads when they switch.

On 2026-11-29 the sign-in page (`/sign-in`: a pairing or invite link, the sign-in form, a hand-off from APP_ORIGIN) became a lazy part, `sign-in-part` (4.9 KB gzip plus 0.4 KB of CSS), as the AI app consent and the trial offer already were, to make room for the empty inbox's next step (#267) and AI sending by itself (#281). Its words moved with it (`features/auth/sign-in-messages.ts`): 203,290 → 199,446 bytes measured locally, CSS 30,074 → 29,192. The route's loader starts the server config and the link's preview with the chunk, not after it, so a first visit pays the chunk's round trip once. `src/sign-in-chunk.test.ts` pins the chunk and `src/sign-in-loader.test.tsx` runs the loader: a link asks for both, a hand-off for no preview.

On 2026-11-29 auto-answer in shadow (#281, PR 1) kept in the first bundle only the new fields of an AI draft and the schema of the gate they carry (`api/auto-answer-gate.ts`; the readiness call is in the Settings chunk), the helper that picks the decided automatic drafts, and the timeline's slots for the marks: each slot holds the line's height (`calc(var(--fs-label) * 1.34 + 8px)`, inline, no CSS rule) while its chunk loads, so nothing moves when it arrives. The marks, their words, their tip and their CSS are a lazy part of their own, `auto-answer-marks` (`features/inbox/auto-answer-part.ts`), loaded only by a conversation that has a decided automatic draft. The readiness list is in the Settings → AI chunk and the Reports block in `results-route`. First bundle 203,290 → 203,990 bytes (+700) on `main`, CSS unchanged at 30,074. PR 2 (AI sends by itself) added the draft's hold fields and Stop call, the reply's `auto_answer` and its byline ("Sent by AI · cites …", words and one link, no icon), the slot of its check line (`var(--control)` tall while the part loads), the `ai_to_check` filter key and the touch-tablet rule of the chip × (O1): 203,990 → 204,637 (+647), CSS 30,074 → 30,089. The hold card is in `ai-draft-part`, the check line in `auto-answer-marks`, the filter row and its touch rule (`filter-panel.css`) in `filterPart`, Auto and its dialog in the Settings → AI chunk. PR 3 (the customer's answer) added its fields to the reply's `auto_answer` and the helper that places the timeline lines of a reply AI sent at their times (Pending, the customer's answer, the quiet resolve; the lines themselves are in `auto-answer-marks`): 204,637 → 204,868 (+231) measured on `main` alone, which is over the gate there; #281 merges only after #267 PR 0 (−3.5 KB), on which it passes. PR 4 (the gap loop and Day N of 7) added the two gap kinds to the list's schema (+7); Day N is in `results-route`, the gap lines in the KB chunk. After the owner's gate decision of 29/11 (the gate's new fields and the server's lock reason), PR 1–4 measure 204,959 on `main` alone, and 200,747 (CSS 29,295) on `main` with #267 PR 0–2, the base #281 merges on.

On 2026-12-25 the sign-in page of Colliedesk Cloud got a form of its own that downloads Clerk only once a person touches it (#268, `features/auth/cloud-sign-in-start.tsx`; the traps are in `auth.md`). The first bundle did not grow (204,231 → 204,222 bytes measured locally, CSS 29,753 → 29,750). `sign-in-part` went from 6,363 to 8,394 bytes gzip, `cloud-sign-in` from 2,370 to 2,829 and the sign-in CSS from 2,197 to 2,584. The form's styles stay in `auth.css`: a CSS file of its own for a lazy part adds a line to the first bundle's preload list.

What held the page back was Clerk (about 370 KB, and its bot check probes the network until about the ninth second) and analytics (116 KB), not the app. Lighthouse 12, mobile defaults, from Vietnam, the same day:

| `/sign-in?intent=trial` | time to interactive, median | JS |
|---|---|---|
| Production before | 7,325 ms (5 runs; 8,984 ms in 5 later runs on a busy machine) | 734 KB |
| … Clerk and analytics blocked | 3,359 ms (3 runs) | 253 KB |
| … also the chunk that wraps Clerk blocked (the choice) | 2,812 ms (3 runs) | 227 KB |
| A page of its own with React and the form only (tried, not built: a second build to keep) | 1,691 ms (3 runs) | 69 KB |
| Local server before (production's Clerk key refuses `localhost`, so this flatters it) | 5,401 ms (5 runs) | 375 KB |
| Local server with the form | 2,548 ms (5 runs, 2,386–2,608) | 216 KB |

The time to interactive falls because Clerk is not loaded when Lighthouse looks, not because Clerk got lighter, so the work that moved was measured too: the real Clerk on its real origin (the branch's build served in place of production's), 390 px touch, Slow 4G and 4× CPU, medians of 5.

| | Before | With the form |
|---|---|---|
| (a) opening the page → the email can be typed | 10.1 s | 3.5 s |
| (b) touching the email field → Clerk is ready | 0.2 s (it was the form) | 6.4 s |
| (c) opening the page → Clerk has answered, the email typed in 4 s | 21.5 s | 16.7 s |

(b) is what got worse: a person who presses Continue now waits on "Continuing…" about 9 s where Clerk took about 6.6 s to answer before. They still get there 4.8 s sooner, and someone who fills the field and presses at once is no later than before (3.5 + 6.4 s against 10.1 s). In these runs Clerk asked the automated browser to pass its human check, as it does on the page before the change, so (c) ends where that check appears; from there to the code field it is Clerk's own form and was not measured.

If the gate fails, inspect the generated assets and remove or lazy-load the dependency that caused the increase. Do not compare raw file size with the gzip threshold, and do not loosen the limits to pass CI.

A lazy part renders nothing until its chunk is there. That is right for a piece of a page, and wrong for a whole page: until 2026-11-12 the router showed a route whose page was a lazy part at once, so the first visit to most Settings pages, Knowledge, Results, Review, Contacts and the setup flow showed no page at all, rail aside, for as long as the chunk took (65 to 274 ms measured locally at 150 ms a request); people took it for a reload. A route whose page is a lazy part now has `loader: pageChunk(part)`: moving inside the app, the router keeps the current page on screen until the next one can show; on the first load nothing is on screen to keep, so the loader only starts the chunk and the rail and the page's frame show at once (waiting there held the whole app, rail included, until the chunk came). A loader also starts what the page reads outside its chunk (Billing, Channels, the setup flow), with the chunk and not after it. Every router `Link` and every plain link to a page of the app (`lib/in-app-links.ts`) loads its page ahead on hover and focus. The gate is `src/routes-never-blank.test.tsx`: in a fresh module graph (no chunk loaded, no request answered) it opens the app on the inbox, moves to every route of the app, and fails when the first render after the move has no page frame (`main`) or shows a placeholder waiting for the chunk (`data-chunk-loading`); it also opens a page whose chunk never arrives and expects the rail. A `beforeLoad` with side effects returns early on `preload`.

## Operator console bundle

The operator console is a build of its own (`web/vite.operator.config.ts`, served under `/operator/`): none
of it is in the workspace app's bundle, and the workspace app's code is not in it. `corepack pnpm
bundle:check` also measures the console's first bundle (the JavaScript and CSS `operator.html` loads)
against its own ceilings, set on 2026-10-29 to the first measurement plus 5%: 78,652 bytes of JavaScript
and 9,076 of CSS gzip (`OPERATOR_JS_LIMIT`, `OPERATOR_CSS_LIMIT` in `web/scripts/check-bundle-budget.mjs`).
Never raise them to pass; move a screen into a lazy part. Measured then: 75,443 and 8,734 bytes; History,
Requests, the audit log and Operators are lazy parts of 0.8 to 2 KB each. The workspace app's first
bundle is unchanged (199,617 bytes). With the dangerous groups (the review's server guards in the first
bundle; the trial band and the Polar products table as lazy parts): 76,691 and 8,774. Measured with
Playwright on a local `collie serve` (Chromium, 1,440 px, an Apple M4, median of 5): a full load of the
overview to its numbers 41 ms; from a nav link to a settings page 16 ms.

On 2026-10-29 cloud sign-in on the console (email and code, then the authenticator) kept in the first
bundle only the sign-in page's branch, the meta read and a few strings: 77,416 → 77,843 bytes (+427), CSS
unchanged at 9,006. Clerk's form with its strings is the lazy part `cloud-sign-in`, loaded only by the
sign-in page of a server with cloud sign-in. The workspace app's first bundle: 200,409 → 200,411 (its cloud
sign-in now uses the shared `ClerkSession`).

On 2026-11-14 the console's first bundle was 78,459 bytes against its 78,652 ceiling: any change to a string it
bundles could fail the gate by a few bytes. Its entry is mostly `react-dom` (169 KB of 248 KB before gzip); the
workspace app's `messages.ts` is not in it. What the entry did carry without using was the words of the lazy
pages (Requests, History, the audit log, Operators, the products, the review, the trial band): 6.8 KB of
strings in `operator/messages.ts`, and six strings nothing read. The lazy pages' strings now live in
`operator/page-messages.ts` (Vietnamese in `vi/page-messages.ts`, joined through `lazyWords.pm` like the
other lazy message files) and load with the first page that needs them. First bundle 78,459 → 76,334 bytes of
JavaScript locally (76,532 in CI); the ceiling went from 78,652 to 77,500, so the gain is kept. A string used by the first bundle and
by a lazy page (`tryAgain`) stays in `messages.ts`. The console does not use `HelpTip`: it brings Floating UI
and the workspace app's strings, so its helper lines are one true line of 60 characters or less.

## Reply box lists (saved replies, articles)

Measured on 2026-10-21 against a local `collie serve`, Chromium, a new browser context with the cache disabled for each run, median of 5: open a conversation by its address, wait until the reply box is enabled, then a programmatic click, timed with `performance.now` in the page until the first option shows. The list's box (loading state or list) shows in the same frame as the click in every run (2–10 ms), so nothing moves when the list arrives.

| From the click to the first option | 1×, 0 ms RTT | 4×, 0 ms RTT | 1×, 150 ms RTT | 4×, 150 ms RTT |
| --- | --- | --- | --- | --- |
| Insert saved reply | 2 ms | 7 ms | 285 ms | 261 ms |
| Articles | 8 ms | 21 ms | 443 ms | 408 ms |

At 150 ms RTT the `reply-pickers` chunk was already there (its search box showed 2–11 ms after the click); the wait is data. Saved replies are fetched when the inbox opens, and were still in flight: before the lazy part the same measurement gave 239 ms at 4×, so the chunk's own requests cost about 20 ms there. Articles asks the server for the help center and the published articles, side by side, each time it opens (one round trip, then the search). Over 200 ms at that distance is the round trip, which the infra levers under Ticket open address.

On 2026-10-21 the knowledge base pages were redesigned (one head row, actions in fixed bars, the media panel in tabs, the upload tray, the library picker as a dialog). The first bundle went from 202,775 to 202,773 bytes (the rail logo became a link, `useReturnFocus` takes a flag, `dialogKeys` skips hidden controls) and its CSS from 14,385 to 14,388. The lazy `kb-chunk` grew from 37,905 to 47,238 bytes gzip and its CSS from 3,662 to 7,780; the editor chunk from 120,029 to 121,259. Measured the same way as below (local `collie serve`, Chromium, 1×, 1,440 px, median of 5, click to the first frame with content): rail → article list 51 ms, list → editor 35 ms, Articles → Media 30 ms.

## Knowledge base editor open and typing

Measured on 2026-10-20 against a local `collie serve` (PostgreSQL on the same host), Chromium, median of 5 runs, from a programmatic click (no hover preload) to the first frame with the content (`performance.now` in the page):

| From the click | 1×, 1,440 px (Side by side) | 4×, 1,440 px | 1×, 1,024 px (Write) | 4×, 1,024 px |
| --- | --- | --- | --- | --- |
| Rail → article list | 56 ms | 63 ms | 52 ms | 55 ms |
| List → editor, 30 characters | 44 ms | 43 ms | 34 ms | 42 ms |
| List → editor, 10,000 characters | 44 ms | 52 ms | 34 ms | 54 ms |
| List → editor, 99,600 characters | 40 ms | 54 ms | 38 ms | 61 ms |
| … and its preview drawn (Side by side) | 145 ms | 435 ms | – | – |

Those articles are flat text. On a structured one (sections of a heading, a paragraph with a link, a numbered and a bulleted list), measured from the click to the second frame after the editor appears, 1,440 px wide, median of 5: 19,500 characters, which opens side by side, 86 ms at 1× and 172 ms at 4× (the preview then draws in one task of 100 ms); 99,600 characters, which opens in Write (`splitLimit`, 20,000), 66 ms and 86 ms. The same 99,600 characters side by side took 269–302 ms at 4× before the limit and the preview's wait for the first frame (`previewReady`).

The editor never waits for the preview: it renders through `useDeferredValue` starting from nothing (without that start value, the first render drew the preview too and 99,600 characters took 359 ms at 4×). Typing in that article, from the key to the frame that shows it (Event Timing, 19 keys 80 ms apart): Write 40 ms median at 1× and 4×; Side by side 48 ms (max 72) at 1× and 64 ms (max 104) at 4×, with `contain: content` on both panes (before it, a key at 4× once took 272 ms). The preview's own render (react-markdown, 51–88 ms at 1× for 100,000 characters) runs 120 ms after typing stops, not between keys.

## CI phase budget

CI has no wall-clock phase budget. Until 2026-10-24 it had 120 seconds from the workflow trigger, enforced by a step in `ci-ok` and two-minute job deadlines; the HC Labs owner exempted Colliedesk CI from that rule, so the gate is gone and jobs have ten-minute deadlines, which only stop a hung job. The layout below was built for the old budget and still keeps CI fast; the timings and the "120 seconds" in it are the record of that work, not a gate. CD keeps its 60-second budget (`ci-budget.py --phase cd` in `publish-edge.yml`, see `release.md`). A provider-green result is still the acceptance evidence for CI: every job in `ci-ok` passed or was skipped.

### Layout since 2027-01-01

Where the record below this section differs, this section holds. The median of 24 green pull request runs was 447 seconds while the average job took 233: the run waited for its longest job.

- **Go:** six shards, two of them for the latency gates. `go-test-run.py` runs the binaries the shard built. `go test` links every binary again each time it starts, 48 CPU seconds for 86 of them on a fast host, and a shard called it four times. `go vet` runs in full, once, on shard 1.
- **Go, when nothing it reads changed:** a pull request that changes only `web/`, `docs/internals`, `docs/changelog`, `docs/self-host`, `docs/feature-spec.md`, `docs/general-availability.md` or a root `*.md` file skips the six shards (`go-scope`, `.github/scripts/go-scope.py`). Anything else runs them, `docs/user` included, because the server embeds it. 15 of the 100 pull requests merged up to 2027-01-01 qualify.
  - The Go tests that do read those files are listed in `.github/go-tests-reading-web-or-docs.txt` and run for every pull request in `go-reads-web-and-docs`. The shards compile and run with the files unreadable, so a new test or `go:embed` that reads one fails with "permission denied" until it is listed.
  - `main` runs the shards after such a merge: `pr-verified` reuses a pull request run only when its Go shards passed.
- **Migrate:** it reads the ledger once. It used to ask once per migration, in almost every API test.
- **Large fixtures:** insert conversations `conversationSeedBatch` at a time. Numbering one updates a row of its workspace, and each dead copy of that row slows the next until the transaction ends: 50,000 in one transaction took 82 of 88 seconds.
- **Browser:** four `e2e` shards of three workers (a fourth worker made a live chat journey miss a five-second wait), and one `onboarding` job of two. Journeys that import in the app share the fake Freshdesk's fixed address, and `FakeFreshdesk.start` makes them take turns. `tests/ci-tools-test.py` fails when more than 15% of the spec files have no measured time.
- **Traces:** CI records one only when it runs a failed test again, and keeps it, with what the first failure left, for 7 days as `e2e-traces-N` or `onboarding-traces`. The job stays failed.
- **Web:** the type check and the unused-code check run in `web-checks`. It starts when `roadmap` ends, as do `osv-scan` and `codeql-actions`.
- **PostgreSQL 19 upgrade:** the owner layout runs in `image`, the superuser layout in `upgrade-postgres`. Both start while the image builds and wait for it where they first need it.

To measure, compare runs by their job times over several runs: GitHub hands out processors of different speed, and the same shard has taken 188 and 302 seconds.

### Earlier layouts

The Go matrix partitions the inventory printed by `go test -list . ./...` into seven disjoint name sets: four regular shards and three for the large latency fixtures (names containing `LatencyBudget`, `StaysInBudget`, `StayInBudget`, `StaysFast` or `CostsLinearTime`; run beside other packages' tests on the shared database, `TestStorageUsageStaysFastWithAHugeAttachmentTable` measured 389 ms against its 200 ms budget); the shard count comes from the matrix (`strategy.job-total`). Tests, examples and fuzz seed cases all run once; selecting a parent runs its subtests. `.github/scripts/go-test-shard.py` fails on an empty inventory and anchors each selected name. Each name weighs its time in CI, from `.github/go-test-timings.json`, the median over four runs (one slow runner slows every test it measures; the gates took 57 seconds a shard in one run and 18 to 25 in another); a name the file lacks (a test added since) weighs the median of the file. By 2026-11-20 the file lacked 1,227 of 2,749 names, two 17 to 19 second gates among them, so the last latency shard was estimated at 49 seconds and ran its tests in 157 to 161 (runs 44698122766 and 44698890999); the file was refreshed from four green runs of that day, and `tests/ci-tools-test.py` fails when a gate has no time or fewer than 85% of the tests have one. The shards' `go test` runs `-v`, and `.github/scripts/go-test-timings.py` reads the `--- PASS: TestX (1.23s)` lines of a run's log back into that file (its docstring has the commands; average a few green runs). A regular shard runs its names as three disjoint patterns in three `go test` processes at once (`--parts 3`): its tests mostly wait on PostgreSQL one at a time per package binary, and `httpapi` took most of the shard. Each latency shard runs its gates in one process, alone, with `go test -p 1` on only the packages that hold its gates (the line `go-test-shard.py` prints for them is `gates <pattern> <package>...`, packages read from the `ok <package>` lines of the listing), so the gates of one package never measure beside another package's gates; on all of `./...` the 40 or so packages without gates started their binaries one after another first, 12 seconds of run 43801727626; the gates that share the knowledge-base seed (`HelpCenterPages`, `KnowledgeBase`, `KBMedia`) stay on the first latency shard so the seed is built once, and every other gate goes, longest first, to the latency shard whose gates end first. Then every regular name, longest first, goes to the part that would end first: a part's estimate is its process start (`--process-seconds 11`) plus its tests' summed times divided by `--parallel 2.7`, since a part's package binaries run at once (`go test -p`), while gates count in full, one after another. The values were fitted to run 39903507509 (`--parallel 2.7`: a regular shard's test step took about 11 seconds plus 0.37 times its fullest part's summed test times, and a latency shard's step its gates' summed times). With the suite of PR #276 that estimate was too kind to the regular shards: all five were estimated at 41 seconds and took 30 to 57, while the latency shards, estimated at 33, took 28 to 39 and took no regular names. Lowering `--parallel` to move regular names onto the latency shards was tried and undone: `--parallel 1.9` gave each latency shard about 80 regular names after its gates, and one then ran 121 seconds and hit the two-minute job limit (run 40099174970). Two timed tests whose names the markers missed ran on regular shards and failed there beside the other tests: `TestKnowledgeBaseSearchVectorCostsLinearTime` (203 ms against 200 ms, run 40098866967) and `TestResultsComputeAndReadStayInBudget`; `CostsLinearTime` and `StayInBudget` are gate markers now. A latency shard whose gates end early also takes regular names, after its gates (a `--` line in its pattern list makes the job wait for them). Before (counts, not times, with two latency shards and `--latency-share 0.5,0`), the AI pull requests' tests left the first latency shard at 109 seconds against 62 to 81 for the rest (run 39901392514): its knowledge-base gates took 27 seconds and its half share of regular tests 28 more, and the gates totalled about 100 seconds in CI. With the measured times and the AI pull requests' tests merged in, the last Go job ended at 94 to 103 seconds instead of 118 (runs 39905403828, 39906379551 and 39906928735); what is left is mostly per-runner speed (the same estimated shard took 26 to 43 seconds) and the 21 to 26 seconds of compiling a pull request that changes Go code. Against PostgreSQL's default `max_connections` of 100, shard 1 of 8 in three processes with `-p 4` peaked at 19 client connections (sampled every 0.3 seconds, locally, where pgxpool's default pool is 10 connections against 4 on the CI runner), so there is headroom; the other shards were not measured. `tests/ci-tools-test.py` verifies coverage, determinism, the time-based balance and the elapsed-time boundary. PostgreSQL services use disposable tmpfs data directories; the production database configuration is unchanged.

The email-layout fixtures reload after the inbound API creates their synthetic email. This avoids waiting for the inbox's 20-second activity poll; all layout stability and security assertions remain. The web job owns the unit tests, as two jobs that each run half the test files (Vitest's `--shard=i/2`, which splits them by a hash of the path; with the per-file times of three runs of 2026-11-20 the halves came to 114 and 117, 143 and 139, and 181 and 189 seconds of test time). One job ran all 236 files in 152 to 243 seconds, and each file's jsdom environment and setup took 40% of its three workers' time (run 44698890999); the Go matrix went from eight shards to seven to keep the runner count; the production bundle gate runs in the e2e job after its Vite build. The API drift and TypeScript checks run once, after Vitest on the second web shard, and go vet with migration validation after the tests of Go shard 1. They used to run in the background on the last e2e shard, where they started its tests later than the first shard's and made it the gate (236 seconds against 210, run 44709008096); the web and Go jobs end 65 to 130 seconds before the e2e shards. They run in the foreground there: beside Vitest's three workers they would take cores from a suite that missed a wait under load, and the latency shards time their gates alone. The e2e job runs its Vite build and compiles both test servers (`go build`, with and without `-tags e2e`) in the background too, to the paths `web/e2e/support/cli.ts` runs them from, so each test server's `go build` finds its binary current and the server starts without linking; run serially at the start of the test step they took about 20 seconds (run 39889928477), and linked to `/dev/null` they left the first `go run` of each kind to link again (3.3 and 3.7 seconds before its server answered, against 1.4 for the next, run 44712766738). The e2e and onboarding jobs build Go with `CGO_ENABLED=0`, as the release image does, and `go-cache.yml` compiles both test servers that way on main. These jobs run on Ubuntu 24.04 and main's cache is built on ubuntu-latest; gcc's version is part of the cache key of `runtime/cgo`, so with cgo on that package missed and `go list` reported every package above it stale, 107 of 484 in each e2e shard (run 44719216506); most of them were then found in the cache, and the Go part of the background build took 18 to 21 seconds. The first run without cgo, still from a cache built with it, took 39 and 42 (run 44720603740), because `net` and the packages above it really missed; on four cores locally, from a cache built like main's, both builds took 12.3 seconds with cgo on and another gcc, 27.9 without cgo from the cgo-on cache, and 2.2 without cgo from a cache that holds that build. Without cgo the gcc version does not reach the key: locally, a gcc that reports another version made 106 of 472 packages stale with cgo on and 1 with it off, `cmd/collie` itself, which `go list` always reports stale. `internal/freshdesk` has an e2e file, so the packages that import it (`httpapi`, `mcpserver`, `importjobs`) compile again under the tag; `go-cache.yml` caches the tagged build too. The step before the background build prints how many packages the restored cache misses. Linking the two servers side by side was tried and taken out: 2.1 seconds against 5.6 on four cores locally, but 24 to 26 seconds against 18 to 21 one after the other on the CI runner (run 44718075968). The image and the other browser jobs build the same Vite assets without repeating those checks, so a `docker build` outside CI no longer type-checks; releases take a commit whose CI passed. The non-onboarding fixtures each own a workspace and run on three Playwright workers in each of two `e2e` shards In one job they took 48 of its 117 seconds and that job ended the run at 126 seconds (run 39902604105). Each shard runs whole test files, given to it as one file filter by `.github/scripts/e2e-shard.py` from the unsharded `--list --reporter=json` output, in the background while Chromium installs. Playwright's own `--shard=i/2` split by test count, and with tests that take 1 to 70 seconds the first shard ran 221 to 273 seconds of tests against the second's 118 to 136 (eight runs up to 2026-11-19). Each file weighs its time in `.github/e2e-test-timings.json`: the sum of its tests over a run's shards, retries included, as a median over runs; a file the timings lack weighs the median of the listed files. Files go longest first to the shard predicted to end first: its summed time divided by `--parallel 2.75` (three workers ran 2.6 to 2.9 tests at once, six runs of 2026-11-20), with `--last-shard-delay 0`: the last shard also starts the shard check below, but once both shards' Go builds hit main's cache they started their tests 0.7 seconds apart (run 44722352815). The delay used to be 17 seconds, measured when the builds missed; with the refreshed timings it would put 378 seconds of test time on the first shard against 331 on the second, at the six runs' medians. `.github/scripts/e2e-test-timings.py` reads the list reporter's lines of a run's log back into the timings file (its docstring has the commands); with the timings of runs 44712766738, 44715763293, 44718075968, 44719216506, 44720603740 and 44722352815 (2026-11-20) the shards are predicted at 129 seconds each, 355 seconds of test time each at those runs' medians; the timings and delay they replaced put 363 on the first shard and 346 on the second. In two of those six runs the second shard's runner was slow from its start: its Vite build took 12 seconds against 6 to 9, and every one of its test files took a median 1.3 times its usual time, so no split of the files would have evened those runs. Each shard builds the app and the servers itself, in the background while Chromium installs; a shared build would put a job in front of both. The last shard also runs `.github/scripts/e2e-shard-check.py` in the background, which lists the tests of the unsharded run and of every shard through the filter `e2e-shard.py` gives it, and fails unless each test is in exactly one shard. A third shard would pass `RunnerConcurrency`. Their stability observation windows remain unchanged. Onboarding separates import journeys from the remaining journeys using complementary title filters. Both jobs have separate databases and servers; their journeys remain sequential. Native file sharding grouped seven tests against three, putting every expensive import case on the busier runner.

Journeys that wait for a timer the product runs do not wait for it on the wall clock. The inbox reads its activity every 20 seconds, an open fix its status every 15, and the cached inbox list is reused for 15: `untilShown` (`web/e2e/support/clock.ts`) moves the page's clock (`page.clock.install()` before the page loads) 5 seconds ahead between tries of the same check, so the next refresh runs at once. The server's timers are shortened only in the e2e build: `COLLIEDESK_E2E_CURSOR_READ_SECONDS=1` makes the Autofix worker look for due fixes and read a sent Cursor run every second instead of every 5 and 15. The operator console's trial band reads the status again as soon as its time is up, every 2 seconds until it goes, so the journey sees the server's revert within seconds instead of on the console's 30-second read; that is a product change, not a test knob. Measured on the dev host on 2026-11-20, the 25 slowest non-onboarding tests (12 files, three workers) summed 445.7 seconds of test time before and 255.5 after; the Cursor fix journey went from 69.1 to 12.7 seconds, the customer-reply thread from 41.8 to 9.9, the trial band from 45.7 to 20.7. Turning either poll off in the app made the journeys that rely on it fail, so they still check the poll.

Independent guards run before the final gate. Full vet and migration validation run once, in the background of the last e2e shard: on the latency runner, the last Go job in most runs, vet added 6 to 8 seconds, and beside the tests of a regular shard 9.

Every job that sets up Go first resolves the newest Go 1.27 release from setup-go's manifest (`.github/scripts/go-release.py`), restores that toolchain from the Actions cache (`go-toolchain-<os>-<arch>-<version>`, saved by the first job that misses it) and hands setup-go the exact version, so setup-go finds it in the tool cache instead of downloading it, and a cached older patch never wins over a new release. When the manifest cannot be read, setup-go resolves `1.27.x` and downloads as before. Before this, the download took 7 to 19 seconds in each of the twelve Go jobs (runs of 2026-10-20). The image's Go stage builds on `golang:1.27-alpine`, a 75 MB pull against 302 MB for bookworm, whose pull took about 25 seconds in CI before the Go stage could start; the binary is static (`CGO_ENABLED=0`) and the runtime image is unchanged.

Measuring: the phase is the run's `updated_at` minus its `created_at`. Before this layout the last eight green main pushes took 115 to 133 seconds and pull requests 95 to 123; the jobs that ended last were the Go shards, `web`, `image` and CodeQL's Go analysis, all within a few seconds of each other.

The image builds from a layer cache in the Actions cache (`type=gha,scope=image`). The Go stage compiles the dependencies from `/deps.txt`, the list of non-main-module packages `./cmd/collie` imports, which a separate stage writes from the source: BuildKit keys the copied file by its content, so a commit that adds no import reuses the compiled dependencies and only the Colliedesk packages compile. Before, that compile sat after `COPY server ./` and every commit ran it cold: 52 of main's 117 seconds in the image job (run 39889234546, after the Anthropic SDK). An earlier remote cache was removed because restoring and exporting it cost more than it saved; that cache was invalidated by every commit for the same reason. Both events now use the container builder (the Docker driver cannot read the cache). CI only reads the cache: `.github/workflows/image-cache.yml` writes it after every finished CI run of a main push (`workflow_run`, red and cancelled runs too: a cold image job passes its two-minute timeout and GitHub ends the run as cancelled, so skipping those kept main cold until a write by hand; runs 39893295025 and 39893508473), outside the CI clock and after CI rather than beside it: a main push that runs every job takes 18 runners, `go-cache.yml` and Scorecard two more, and a 21st would queue a CI job. It can also be started by hand to refill an evicted cache; until it has written once, main's image job builds cold. Writing it inside the image job took 52 seconds after a dependency change (28 to compress the layers, 24 to upload them; run 39891145772), which the job's two minutes cannot hold. A pull request that changes the imported packages therefore builds them cold on every run (it cannot write an entry of its own: a writer beside its CI would be a 20th runner, over `RunnerConcurrency`'s 19, and a `workflow_run` writer runs in main's ref, where `scope=image` would replace main's entry with the pull request's), and so does the first main push after it: the image job then took 112 seconds against 72 to 79 warm (run 39892766124 against 39891583193 to 39892155463; 96 to 117 seconds before the cache, when every run was cold). Six of the 108 merges to main in the week to 2026-10-23 changed `go.sum`. A rerun does not help a red run, since the budget counts from the run's creation. Keep image boot, real installer and compose smoke checks before publishing.

GitHub Free runs at most 20 GitHub-hosted jobs at once for the whole account. A pull request starts 18 CI jobs plus the Docs site build, leaving one runner for another repository (`osv-scan` waits for `roadmap`, about 40 seconds, and takes about 20, so the second e2e shard has a runner at the start); a twenty-first job would queue and its wait counts toward the 120 seconds (measured on 2026-10-19: a 21-second queue pushed a clean run to 134 seconds). The compose smoke test therefore shares the `image` runner, started in the background by `.github/scripts/ci-background.sh` after the image is built: compose builds through the same builder, which holds every layer but the one with `VERSION`. On the `roadmap` runner it built the image again from nothing, 44 to 54 seconds after the quick gates (roadmap ended at 77 to 93 seconds). `tests/ci-tools-test.py` fails when the jobs a pull request starts together exceed 19.

That limit is shared by every run, so a push to main that lands while other pull requests are testing queues behind them: on 2026-10-22 three pushes to main took 126 to 135 seconds, their jobs waiting 20 to 33 seconds for a runner while up to 20 ran, and edge did not move for four hours. A push to main therefore first asks `.github/scripts/pr-verified.py` whether a pull request run from this repository already passed on the same files: the push must be a merge commit whose tree equals its second parent's (the branch already contained main, so the pull request run tested exactly this tree), and that head must have a successful `pull_request` CI run whose head repository is this one. Then the Go shards, `web`, `e2e`, `onboarding` and CodeQL are skipped, and the run keeps `image` (it builds, checks and pushes the `sha-<commit>` image that edge moves to), `roadmap` (the issue tracker changes independently of the files) and `ci-ok`, three runners instead of eighteen; `go-cache.yml` takes a fourth at the same time to save main's Go cache, outside the CI clock. Any other push (a branch behind main, a direct push, a fork, an API error) runs every job. Of the 40 merges before 2026-10-22, 23 were up to date. Pull requests are unchanged: `pr-verified` is skipped and the other jobs start at once. CodeQL's results for main come from the weekly scheduled run and from the full runs.

Test jobs start PostgreSQL and Mailpit with `.github/scripts/ci-services.sh start` as their first step and wait for them just before the tests, instead of a `services:` block: GitHub boots services before the first step, so their 9 to 18 seconds of pull and start used to delay checkout and toolchain setup. Every push to main saves the Go module and build cache under its commit (`go-<os>-<go version>-<go.sum hash>-<sha>`) from `.github/workflows/go-cache.yml`, which compiles every test binary from the newest entry. Until 2026-10-23 Go shard 1 saved it, but a merge `pr-verified` passes skips the shards, so main's newest entry stayed at an older commit and never held a module added since: every Go and browser job of the AI pull requests downloaded and compiled the Anthropic SDK (17 modules; 32 to 46 seconds of compiling per Go shard against about 9, runs 39878081880 and 39878438182). A workflow of its own adds nothing to the CI run's clock or to edge. A pull request whose `go.sum` has no entry yet saves once, on its own ref, from Go shard 7 (one shard pays for the upload); its later runs restore it, since a pull request reads its own ref before main. Its first run still compiles the new modules. Every Go and browser job restores the newest entry with the same `go.sum`, falling back to the newest entry of any `go.sum`, so a dependency change no longer starts from an empty cache and the cache follows the code instead of freezing at its first save. Browser jobs install only Playwright's headless shell. No restore key may match `setup-go-*`: actions/cache searches every key on the pull request's own ref before it tries main, and CodeQL's setup-go saves a build-only `setup-go-*` entry on that ref. Until 2026-10-22 that entry shadowed main's, so every Go shard of a pull request's second and later runs compiled the test packages again: 24 to 42 seconds before the first test, against about 20 with main's entry. The last fallback is `go-<os>-`, an older Go patch's entry from main. A Go shard compiles and links its test binaries (`go test -c`) before it waits for PostgreSQL, and lists them, and `go test` then reuses the cached binaries; `go test -c -o <dir>/` fails loudly if two test packages ever share a base name.

Go tests that need a migrated database clone one (`internal/database/databasetest`): each test gets `CREATE DATABASE … TEMPLATE` of a template that holds every migration and drops it with `DROP DATABASE … WITH (FORCE)`. Until 2026-10-23 each test created a schema, applied every migration into it and dropped it with `DROP SCHEMA … CASCADE`: 200 to 250 ms per test locally on tmpfs (more on Docker for Mac), and the drop took a lock per object, so parallel drops ran out of the lock table ("out of shared memory", 53200). The template is named after a hash of the migration files, the connecting role and `TEST_DATABASE_URL`'s database, so a changed migration builds a new one; the first test process builds it under an advisory lock on that database and the others wait for it. The lock covers only that database while database names are cluster-wide, hence the database in the name: two base databases on one server build two templates instead of dropping each other's half-built one. Traps: nothing may connect to the template (a clone fails while anyone is, so it is built with `ALLOW_CONNECTIONS false`); the row-level security migrations name the app role and the help center reader after the database, so every clone shares the template's `colliedesk_app_colliedesk_tpl_<hash>` and `colliedesk_reader_colliedesk_tpl_<hash>` (the server reads the reader's name back from its policy), as every test schema shared one before; every clone shares the one `instance` row the migrations insert (its install id and creation time). The migration, upgrade and isolation tests in `internal/database` and `TestMigrateCreatesTheRequestLoginFromDatabaseRequestURL` still run every migration, in a schema of their own (`databasetest.EmptySchema`). The test role needs `CREATEDB`. Clones use PostgreSQL 17's default `WAL_LOG` strategy: `FILE_COPY` was faster on tmpfs (12 against 18 ms per clone and drop, 28 against 51 ms with eight at once) but takes a checkpoint per clone, which on a disk-backed local server would flush beside the latency gates. Old templates stay on a local server until it is reset; CI's PostgreSQL is thrown away with the job.

Earlier layout: the Go test shards and both browser jobs restored the Go module and build cache keyed on `server/go.sum`; CodeQL keeps a cold build. The browser jobs export the restored `GOPATH`, `GOMODCACHE` and `GOCACHE`, and `web/e2e/support/cli.ts` passes them to every `go run` and `go build`; a test that hard-codes its own Go paths compiles cold inside its 30-second timeout. Measured on 2026-10-19 ([run](https://github.com/colliedesk/colliedesk/actions/runs/39297304159)): 111 seconds from trigger to `ci-ok`, against 122 seconds before; the browser job fell from 109 to 71 seconds and the image job from 104 to about 80. A change to `go.sum` runs cold: the first such run measured 147 seconds, including a 15-second queue.

Measured on 2026-10-19: the original PR CI took 370 seconds. Removing idle polling reduced the browser step from 248 to 56 seconds before parallel workers; removing the remote image cache reduced its build from 103 to 54 seconds. The final partition's [full run](https://github.com/colliedesk/colliedesk/actions/runs/39260278182) passed every test and security job, but the phase gate rejected its 199 seconds: 84 seconds waiting for the previous run, then 115 seconds through the final job. These numbers do **not** establish budget compliance. Go CodeQL was the longest execution job at 107 seconds. The workflow has no Go, pnpm or Docker GHA cache to warm; acceptance requires the completed phase clock, never execution time with the queue subtracted.

## Pages that need data and chunks

A page asks for its data and its chunks together, never one after another. The inbox asks for the
setup guide's data (`/api/v1/workspace/setup`) and its chunk when it opens, beside the session
request, so a guide the session says is hidden has cost one small request. The email setup page
(`/settings/channels/type/email`) starts its page chunk, its panels chunk and `GET /api/v1/channels`
when a link to it is pointed at, focused or followed (`channels-preload.ts`). The e2e test
`setup-loads-in-parallel.spec.ts` adds 150 ms to every request and fails when one of these requests
waits for another to come back. A new page with a lazy chunk and a query follows the same rule.

The knowledge base pages with the tab row (`KBHead`) follow it too: their route loader (`kbHeadPage`, `app.tsx`)
asks the three answers the Reviews tab waits for (`prefetchReviewsTab`, in the KB chunk) together with the chunk,
on a hover, a focus or a click, so moving inside the app draws the row once with no tab moving (issue #789). The
loader waits for them at most 150 ms (`prefetchWaitMs`): a hung request must never hold up the move, and past that
the page draws with the Reviews tab undecided, its place kept (`routes-never-blank.test.tsx` leaves every request
unanswered and catches a loader that waits without a cap). Measured on 2026-12-10 with Playwright on a local
`collie serve` (Chromium, 1,280 px, Apple M4, 3 runs): Inbox → rail Knowledge base, click to the tabs on screen
99–119 ms without a hover first, 24–63 ms with one; the row never waited in either. First bundle 204,327 → 204,394
bytes (the loader and its dynamic import).

Articles and Media show the article count in the Articles tab, and it comes with the collections, later than the tabs.
Its place is kept from the start, three digits wide, so the tabs show at once and the count moves none of them (issue
#951). Waiting for the count with the tabs after it unseen, as for Reviews, was tried and dropped: with a slow answer it
hid tabs that were already on screen on a move inside the app. A count of 1,000 or more is wider than its place and
still moves the tabs after it once.
