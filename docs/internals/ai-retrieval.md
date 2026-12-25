# AI retrieval

What an AI feature (a reply draft, a triage suggestion) may quote, and how it is found. The feature
calls `store.AIRetrieve(ctx, tx, workspaceID, AIRetrievalQuery)` inside the scoped transaction of the
task's own workspace, ends that transaction, and only then calls the provider. Nothing here calls a
provider or needs one: a self-hosted server without AI builds the same rows, and they never leave the
database.

## What is in it

`ai_retrieval_docs` holds one row per source, derived and rebuilt at will:

1. A published knowledge base article, once in its own language (`kb_locale` NULL) and once per
   published translation outside the trash, unless an admin excluded it from AI
   (`kb_articles.ai_excluded`). Drafts and the trash, of articles and of translations, are never in
   it: a translation follows its article's rule (owner decision 2026-11-05). The translations
   migration leaves the index as it was (an upgrade never removes rows): a row an older build made
   for a draft translation is skipped before scoring (`aiPublishedTranslationOf`) and dropped at the
   next build of its article. The trigger on a translation's status or `deleted_at` removes its row
   in the same transaction, and a search checks it again (`aiReadableTranslation`). Help chat on the help center searches for its reader
   (`AIRetrievalQuery.KBReader`): each article once, its row in the reader's language where it has
   one, else its own, so a workspace with many languages costs a chat search no more than one
   (`TestAIChatTurnSetupLatencyBudget` measures a French reader on 2,000 translations). The text sent
   is read again through `store.ChatKBArticlesByIDIn` (one query, ai-chat.md, "The prompt"), which
   also requires the language to be shown. Drafts and triage leave `KBReader` nil and search every
   language. Retrieval itself does not check that a language is shown: its callers are reply drafts (a
   draft is never sent by AI, `levelAllowed`) and triage (labels, never text to a customer), both read
   by a person first, and the upgrade adds every imported language hidden, so a visibility check here
   would take every imported translation away from drafts until an admin shows its language. A new
   caller that answers a customer without a person must add it (owner rule 2026-11-05: what reaches a
   customer is published, in a shown language).
2. A resolved or closed conversation: its subject, its first customer message (1,800 characters at
   most) and its last public reply, 4,000 characters in all. Private notes are never read. The names and companies
   of that conversation's contact and of the contacts merged into it become `[customer]` and
   `[company]`, with every name and company the contact had since this release
   (`ai_retrieval_former_names`, written by the trigger on `contacts`, so a rename never unmasks the
   text; `TestAIRetrievalMasksAContactRenamedAfterTheConversation`): whole in any case, with or without accents, and each word of a name of two letters or
   more on its own only capitalized as a name ("Long", "Tran" for Trần), so English text about Trần
   Văn Long keeps "too long" (`TestAIRetrievalMasksNamesWithoutEatingWords`). Every email address
   becomes `[email]` and every run of six or more digits, with spaces, dots, dashes, slashes or
   brackets allowed between them, `[number]`. A conversation without a customer message yet has no row.

`folded` is `kb_search_vector` of the text after `store.FoldForAIRetrieval`: lower case, accents
dropped (NFD without combining marks; đ, ł, ø by hand), so "dang nhap" finds "đăng nhập". It is done
in Go, not with the `unaccent` extension (not IMMUTABLE, and it would be the first extension of the
schema), and in a table of its own: a generated column on `messages` rewrites that table under an
exclusive lock (13.8 s for 120,000 rows).

## Keeping it current

Triggers queue a source in `ai_retrieval_pending` when it changes: an article's title, text, status,
trash or exclusion; a translation written; a conversation's status, subject or contact while it is or
becomes resolved or closed; a contact renamed, given another company, merged or unmerged (its
resolved conversations and those of the contact it is merged into); a reply, or an imported message, on a resolved conversation (an import
writes the conversation before its messages, each in its own transaction). New mail from the inbox
never fires one: it reopens the conversation instead. A conversation that is open, as every new one
is, costs nothing.

Rows are only added to the queue, never updated: a change that commits while the worker builds a
source leaves a row of its own, so it is built next instead of being lost under the worker's delete
(`TestAIRetrievalKeepsAChangeThatCommitsDuringABuild`). The worker (`Store.RunAIRetrieval`, every 2
seconds from `serve`) lists the workspaces with queued rows under `PrivilegeAIRetrievalQueue` (ids
only), then per workspace, in its own scope and under a transaction advisory lock, reads up to 200
rows, replaces those sources' rows and deletes the rows it read. A workspace gets 25 such batches per
pass and the next one goes on, so one large import does not hold up the others. The upgrade queues
every published article and resolved or closed conversation; 82,000 conversations took 43 s to build
locally (120,000 conversations, 360,000 messages; the migration itself 0.34 s, writes to
`conversations` waited at most 0.3 s for it).

A source that may no longer be read loses its rows in the same transaction as the change (unpublish,
trash, exclusion, reopen), and a search checks every returned row against its source again, so a
queue that is behind never hands AI what it should not read. Deletes need nothing: foreign keys
cascade from the conversation, the article and the translation (undo of an import, retention, purge of
the trash). `restore-workspace.sh` copies the rows like any other table; they match the restored data, and the
queue's ids are uuids, not a sequence, so copied rows never collide with live ones.

## Ranking

The query's words are folded and split like the text, the 16 longest kept. A search ranks two sets of
candidates: the workspace's article rows, and its 5,000 newest conversation rows. For each word,
`df` is how many candidates match it (as a prefix) and its weight is `ln((N + 1) / (df + 0.5))`; a
candidate scores the sum over the words it matches. A word in every candidate weighs almost nothing,
so no stop word list is needed in any language. `ts_rank` is not used: on stripped vectors it only
counts matches, so "the", "a" and "of" outranked the one rare word. `kbQuery` (every word must match)
is not used either: a customer's email rarely contains every one of its words in one article.

An article comes once, in its best language; five are returned by default, each cut to the run of
paragraphs (about 1,500 tokens) holding the most query words. A knowledge base whose articles' own
language totals 15,000 tokens or less is returned whole, matching articles first. Three conversations
by default, never the one being answered.

## Traps

1. Under row-level security Postgres never uses a GIN index for `@@` (`docs/internals/knowledge-base.md`),
   so a search reads every vector of its candidates. Read each once: `folded` stays in the row
   (`STORAGE MAIN`), and each vector is copied once per row (`OFFSET 0` keeps the copy from being
   inlined into every word's test). A vector fetched from TOAST for every word, or copied into a
   materialized CTE (it spills past `work_mem`), took most of a second at 20,000 rows.
2. The budget is `TestAIRetrievalLatencyBudget` (`docs/internals/performance.md`). If it fails, cut
   `aiRetrievalWindow`, never the budget.
3. Known gaps, by design; the AI backtest (#99, `docs/internals/ai.md` "Backtests") measures them,
   its report per tag and its `missing_knowledge` cause showing where retrieval misses: no stemming
   (`emails` does not find `email`; the prefix match saves some), scripts written without spaces barely match, and an article
   in another language than the customer's is not found unless it has a translation in theirs.
   Embeddings (pgvector) would close the last one; the official Postgres image has no pgvector, and
   Anthropic has no embeddings model.
4. Indexing runs for every workspace, AI on or off, so turning AI on finds history at once. The rows
   do not count toward the storage cap (only attachments and media do).
5. The worker never waits for a row someone else holds. A delete that removes many sources (an
   import undone: its conversations, then its articles) takes the parent row, then its sources; the
   worker used to take sources (deleting and writing them), then wait for a parent the delete held,
   and the delete then came for those sources: a deadlock (`40P01`) that failed `collie import undo`.
   Now a batch first locks its workspace, articles (with their translations) and conversations
   `FOR KEY SHARE SKIP LOCKED`, builds only what it locked, and leaves the rest queued for a later
   batch (`TestAIRetrievalBuildsBesideALargeDeleteWithoutDeadlock`). Never add a step that waits on
   a parent row after a source row is touched.
6. **A cutoff (`AIRetrievalQuery.Before`, backtests).** Past conversations are kept by
   `ai_retrieval_docs.source_last_at`, the newest public message of the conversation (written by the
   build, backfilled by migration `20261129100000-ai-backtests` in one UPDATE), and the filter runs
   inside the window of newest rows, never after it: filtered after the window, an old replay would find
   no source and be scored off for nothing. `conversations.updated_at` is not a cutoff (a tag change
   moves it). With `KBAsOf`, an article (and a translation) counts when its `updated_at` is at or before
   the cutoff: every edit in the app moves it, and an import keeps the source's
   (`TestImportedArticlesKeepTheirFreshdeskEditTimeForBacktests`). The rule is conservative (a move or a
   publish leaves an article out too), never leaky.
