# Results: decisions and traps

The results page (issue #100, `docs/user/results.md`) compares a team's numbers in Colliedesk with the
numbers of the history it imported. This file records what the numbers are built from and why.

## Status history

Nothing recorded when a conversation was resolved or reopened before migration
`20261023110000-conversation-status-changes`: status was overwritten in place and only `updated_at`
moved. Resolution time and reopen rate need both, so every change now leaves a row in
`conversation_status_changes` (`from_status`, `to_status`, `changed_at`, `actor_agent_id`, `source`).

| Decision | Why |
|---|---|
| A row trigger (`AFTER UPDATE OF status`, only when the value changes) writes the row, not the store functions | Five statements change a status today (one conversation, bulk, an inbound reply that reopens, the Freshdesk and Help Scout importers), and an older image after a rollback writes too. A trigger records all of them; a writer that forgets cannot exist. Same reasoning as `conversations.last_public_*` |
| `changed_at` is `clock_timestamp()`, not `now()` | `now()` is when the transaction began. An inbound reply's transaction starts, uploads its files, and only then reopens; a person who resolved meanwhile committed first but would sort after it, and the history would end on the wrong status |
| Inserts are not recorded | Every Colliedesk writer creates a conversation `open` (the column default). An importer creates it with the source status, which is history from before the move |
| Import writes are recorded, as `source = 'import'` | An import re-run overwrites a status with the one it read from the old helpdesk. Skipping it would leave a history that disagrees with the current status, and the export would miss it. The results page reads only `colliedesk` rows |
| Who changed it comes from `app.actor_agent_id`, set with `set_config(…, true)` before the write | The bulk and inbound `UPDATE`s have no actor column to read. `setStatusActor` sets it before every status write, empty for a customer reply, so a second change in one transaction never carries the first writer's name. Importers set `app.status_source = 'import'` and an empty actor in `run.begin` (`store.MarkImportWrites`) |
| `workspaces.status_history_since` | The history is complete only from the upgrade (or the workspace's creation). A metric that needs a resolution or a reopen before that date says when it will be available instead of showing a number built on a gap |
| The history leaves with the export, inside each conversation (`status_changes`), like time entries | No lock-in: the numbers on the results page can be recomputed from the archive |
| The down migration drops the table | Conversations keep their status. The next upgrade sets `status_history_since` again, so the results page never reads the gap |

Trap: a writer that changes a status inside a transaction where another writer already set
`app.actor_agent_id` must call `setStatusActor` itself, or the change is recorded under the
previous name.

## The baseline's import (anchor)

`results_state` names the import the baseline is measured from: `baseline_source` (the ledger source,
`freshdesk:account:<id>`), `baseline_anchor_at` and the reconcile status of its latest run. The first
source whose full run finishes becomes the baseline and its finish time the anchor; a later run of that
source never moves it, only marks the baseline to compute again (`baseline_dirty`) with its new status.
The recent pass of an in-app import is not a full run. Undo of that import clears all three, and the
next full run to finish becomes the baseline. A failure to mark is logged and the next run marks again:
the import itself is already committed. Ticket stats are frozen from the anchor
(`docs/internals/freshdesk-import.md`), so the baseline cannot move with Freshdesk work done after the
move.

## Counting

The rules are in `docs/user/results.md`; `internal/results/metrics.go` applies them, and its tests
work every number out by hand. Decisions behind them (agreed in the #100 design review):

| Decision | Why |
|---|---|
| One rule for both sides: customer-started conversations (first public message incoming) created in a window, measured at a moment M; only events at or before M count | Different cohorts or measuring moments make Colliedesk look faster by construction: a 7-day-old conversation cannot take 20 days to resolve |
| Resolution uses conversations created in the window ending at M − 7 days | A resolution counts only once it stayed for 7 days; younger ones are "still settling", never counted and never subtracted later |
| At most one resolution per conversation: the last one that stuck | Freshdesk's `resolved_at` is its last resolution; the same rule on our side keeps the two comparable |
| Live leaves out conversations an import created (`channel = 'imported'`) and problem reports | An imported ticket's `created_at` is from before the move; counting it would put Freshdesk's work on Colliedesk's side |
| The baseline's windows end at the newest ticket created by the anchor; it reads only the baseline source's tickets (through `import_items`) | An old history (or the e2e fixture from 2024) ends long before the import; a second account's tickets are not that team's history |
| No baseline reopen rate | Freshdesk documents no reopen history (owner agreed, scope note on #100) |
| A median or p90 needs 5 values; p90 is nearest-rank | A small team's 7 days often hold fewer; the page says "Too few (n)" instead of a number that swings |
| Resolution and reopen windows that need status history from before `status_history_since` say when they will be ready | A number built on a gap is wrong, not small |

## Snapshots and the worker

The page never computes: `results.Worker` (started by `serve`, every 15 seconds, so a finished import's
baseline shows within seconds; a look that finds nothing due is one small query) leases due
workspaces through `PrivilegeResultsClaim` (`results_state.claimed_until`, so two servers never compute
one at once) and computes each in its own workspace transaction with a 30-second statement timeout.
Due means: the baseline is dirty, never computed, or an hour old; an hour-old workspace whose inputs
(newest `conversations.updated_at`, status change, AI draft decision, and the UTC day, since
resolutions settle with time alone) did not change is only checked again in an hour. A failure is
kept in `results_state.error` for admins and retried after the lease.

`results_snapshots` holds the numbers (`data`, returned by the API as stored) and `results_members`
the conversations each number counts (`<window>.<metric>`), so every number opens its list. A current
snapshot stays 24 hours after it is replaced, so a number clicked on a page loaded before a refresh
still opens. Members have no foreign key to conversations: a baseline writes tens of thousands of
rows at once and the key tripled that write; the list joins conversations, so a deleted one never
shows.

A workspace that imported before results existed gets, on its first compute only, the import whose
first run finished first as its baseline (by its in-app job, or when its CLI ledger last changed),
with an unknown reconcile status. Later an undone baseline does not come back.

Trap: that first compute can run while a new workspace's first in-app import is still writing tickets
(the worker picks up a workspace it has never computed at once). Taken as an earlier import, half the
tickets became the baseline, and the page showed it as ready until the finished run replaced it a few
seconds later. The backfill now skips a workspace with an in-app import queued, running or waiting;
the finished run names the baseline itself (`TestAnImportStillRunningIsNotTakenAsTheBaseline`).

## Reading and opening a number

`GET /api/v1/results` (`results:read`; MCP `colliedesk_results_get`) returns the newest
current snapshot and the baseline as stored, plus `baseline_state` (`none`, `computing`, `ready`) and
hours saved, which is worked out on the read from the two snapshots (it needs both). The compute error
is shown to admins only. `GET /conversations?result=<snapshot id>:<window>.<metric>` keeps the
conversations a number counts (`EXISTS` on the members' primary key); it is not a saved view filter,
since a snapshot is replaced. A snapshot not kept in the caller's workspace answers 410
`results_refreshed` whether it was pruned or belongs to another workspace, so the answer says nothing
about other workspaces. Every time the API returns is UTC: the loader converts what the database
session returns.

## Help center

`help_center` on `GET /api/v1/results` (`results/help-center.go`, `store/results-help-center.go`): help
center article views next to the conversations opened, for each window. How a view and a use are counted
is in docs/internals/knowledge-base.md › Views and uses.

| Decision | Why |
|---|---|
| Read live on each request, not kept in the snapshot | Views are already one row per article, locale and day, so the read is a few index scans (budget in `TestResultsComputeAndReadStayInBudget`); a snapshot would show views up to an hour old next to a counter written every 30 s |
| Windows are calendar days in the workspace's timezone, today included, as `[from, to)` (`results.Period`) | `kb_article_views.day` is a local day, so the conversations are cut on the same local midnights; UTC days would compare different periods |
| Requests are the conversations created in the window with no `origin` (not imported) and not spam: the inbox's `source=native` with `created_after`/`created_before` | The number opens that inbox list and the list must show exactly that count; imported history is not something the help center could have avoided |
| The score is views ÷ requests to one decimal, `null` when there is no request; the UI writes "No requests" | Never a division by zero, never an infinite or 0 score that reads as a result |
| Weeks start on Monday, the first and the last cut to the window | The weeks add up to the window; a full first week would count days outside it |
| `days` are the days of the window, with views and requests, zero days included | The views number opens them; a gap would read as a missing write |
| The article rows are the articles viewed, used in a reply or that led to a request in the window, most viewed first, at most 50 (`MaxHelpCenterArticles`), with `articles_total` | The answer stays one call for an agent and a bounded size; the editor box and `/stats` read any one article, also one past the first 50 |
| `helpful`, `votes` and `helpful_percent` are what the article's page shows now, not votes cast in the window | Votes can be reset and a reader changes a vote; a per-window count would disagree with the article's own box |
| `uses` counts distinct sent replies (a reply that links and quotes the article counts once) | It answers "how many replies used it"; it opens the list of those replies (`/stats`) |
| `requests_opened` counts the conversations opened from the article in the window (`kb_article_requests_opened`, spam left out), on its row only; there is no total for the window | It opens the list of those conversations (`/stats` `requests`); a window total would open nothing (the inbox has no such filter) and would read as part of the self-service score, which counts every conversation opened |
| The article rows list only articles the help center shows (`publicKBArticle`): an article kept for the team or for help chat that an AI draft quoted is left out, and out of `articles_total` | Results reach members with `results:read` and no knowledge base permission; a team-only title must not reach them |
| `requests_avoided` (#344) counts `kb_requests_avoided` rows in the window (per day, week, article and in total): one per list of articles a customer was shown while writing a request and said answered them, deleted when they sent the request after all | What customers said, like votes; one row per list (keyed by the token's nonce) so two presses or Back never count twice, and the take-back keeps a sent request from also counting as avoided |
| Requests avoided are not part of the self-service score | The score counts views per conversation opened; an avoided request is a claim, and mixing it in would move a number teams already compare week to week |
| Bots, prefetches and the team (an app session, the team mark, a web form post from the app's own origin) are not counted; nothing typed is kept | A test press by the team must not inflate the number; the request's words are customer text the count does not need |
| Not on the share page nor in the weekly email | `results.Shared` is pinned field by field; adding the block there is its own decision |

## Share link and weekly email

| Decision | Why |
|---|---|
| The share page is `/r#<token>` and the token goes in the body of `POST /api/v1/results/shared` | A fragment never reaches a server, a log line or a Referer; a path would be logged on every 4xx (`request-id.go` logs the path) |
| Only the token's SHA-256 is stored; at most one active link per workspace (a partial unique index); creating one turns the old off | Revocable, unlike a signed link; a lost link is replaced, never recovered |
| The public answer is `results.Shared`, built field by field: windows of numbers, no snapshot id, no ledger source (it names the account), no compute error | `TestResultsShareLinkShowsTotalsOnlyAndCanBeTurnedOff` pins every key and that no workspace id, contact, subject or text appears |
| Off, replaced, unknown and (on the cloud) locked answer the same 404 | A guess learns nothing about a workspace |
| `last_viewed_at` is written at most once an hour; the route shares the public web form's per-address limiter; `no-store`, `no-referrer`, `noindex` | A public page must not make the database write without limit, nor be cached or indexed |
| Creating, reading and turning off a link need `results:share` (a token made before roles lost it); the link is returned once, to whoever created it | Data leaves sign-in: only someone the workspace gave that permission makes one |
| The weekly email is claimed per workspace week (`results_state.weekly_sent_week`, the Monday 00:00 of the workspace's timezone as an instant) before sending; a failure is logged, not retried | Two servers never send it twice; comparing instants (not local dates) survives a timezone change mid-week |
| A workspace seen for the first time starts with the next Monday | Otherwise every new workspace would get an email the moment the worker first saw it |
| The worker looks for a due weekly email every 5 minutes, not on every 15-second look | 8:00 is met within minutes; listing every workspace's timezone four times a minute would buy nothing |
| It is plain text with `List-Unsubscribe` pointing at the page's switch, sent from the platform address like import notices, only when SMTP and `MAIL_FROM_DOMAIN` are set | Same system mail as the rest of the server; self-hosted servers work the same |

## In your history

`GET /results/history` (#350; `results/history*.go`, `store/results-history.go`, `historymail`). The
view counts the tickets of the baseline's source (`results_state.baseline_source`, the first import that
finished, read again each time that source finishes a full import) and says what
articles and AI drafts could take off the team.

| Decision | Why |
|---|---|
| The unit is a ticket, the window the 90 days before the latest full import of that source finished, by the ticket's last public message (`kb_import_reads`, the same window as Drafts after an import); below 30 days of history there is no monthly number | The backtest scores only a conversation's first reply, so "replies" could not be added to it |
| "Still asked" counts only the tickets created once customers could read the article: `published_at`, except for an article that was already published when an import first brought it in (its first `import` version), `created_at` kept from the source (its `published_at` is only the source's last update, also after importing again); a published article with none is `published` | A draft published after the import cannot have answered its tickets, also when the import runs again |
| For hours only solved tickets with a team reply count; a ticket is in one question, the published article that answers its subject first, then the gap with the most tickets; every count is a set of conversation ids | A ticket without a reply has no time to save, and two counts added as numbers would count a ticket twice |
| Part 1 is the tickets of questions with a ready draft or an article published since (`published`) × minutes; part 2 every other ticket, still asked (`article`) questions' among them, × the backtest's close share × half the minutes. The run is the first of the newest `purpose='backtest'` group with 20 scored, stopped runs included | The card shows that same run; a person still reads and sends a draft |
| The snapshot (`results_snapshots` kind `history`) stores counts and ids only; totals are worked out on the read from the minutes in effect | Typing minutes gives a total at once, and a title or a customer's words are never copied |
| The read compares the snapshot with the live state of the import's read and the backtest; while a part is computing there is no total, and a part that cannot be measured is null, never 0 | Never a number that changes because a job was half done |
| The worker recomputes when `results_state.history_inputs` changes (day, source, read, runs, gaps, topics, articles, the source's tickets and which are spam), leased by `history_claimed_until` | Counting 5,000 tickets belongs in the background; an unchanged workspace costs one query |
| `result=<snapshot>:history.<metric>` opens a count's conversations, like the other results | One filter for every number |
| `kb_import_reads` and `kb_import_answered` are written when the gaps worker finishes reading an import; an import finished before them reads `import_again`; an import whose report says FAILED adds nothing up; undo removes all of it | Nothing is guessed for data that was not kept |
| Exported: `results_history_settings` (`results-history.ndjson`). Not exported: the reads, the answered tickets, the snapshots (derived) and the emails already sent | The export has the tickets and articles they are counted from |

**Emails** (`historymail`, on every server with SMTP and `MAIL_FROM_DOMAIN`): `history_ready` to
`results:share` once per import source, within a day of it being ready; `old_desk_renewal` from 00:00 of
the day a week before, in the workspace's timezone, once per date; `plan_renewal` (billing only) to
`billing:manage` three days before the period ends, once per period, only with something measured and a
plan that is not cancelled. A locked workspace gets none. Each is claimed per recipient in
`results_history_emails` before it is sent; a failure that may pass gives the claim back.

## Team report

The team report (#121, `docs/user/results.md#team-report`) counts a chosen period per member and per
tag. It shares the results page's cohort and first-response rule (`liveFacts`, `liveCohort`,
`loadChanges` in `results/load.go`) and differs where a daily report must.

| Decision | Why |
|---|---|
| Cohort as Results, plus: a conversation merged into another is left out | A merged copy is closed at once and would pull the resolve median down; its messages count in the one kept |
| Resolved is the last entry into resolved or closed from another status, still resolved or closed now (`lastResolution`), counted at once with no 7-day settle; resolved → closed does not move it; a reopen takes it out of every period | "Last 7 days" would always be empty with a 7-day settle. The comparison keeps its settle rule; both rules are written side by side in the user page |
| Every column goes to the assignee **now**, Unassigned for none; tags are the current ones, a conversation counts under each, No tag for none | There is no assignment or tag history to read. One rule for every column makes the member rows add up to the total. Satisfaction keeps "assigned when resolved", and the user page says the two tables may differ |
| The database gathers each group's whole seconds into arrays and Go takes the median and p90 by selection, both null below `MinSample` | They are the results page's `median` and `p90` (`TestReportSelectionMatchesTheSortedMedianAndP90`); a sort in SQL does not fit the budget without parallel workers (docs/internals/performance.md "Team report budget"); `TestReportMedianAndP90MatchTheResultsPage` checks n = 4, 5, 6, 7, 10, 11 |
| `GET /results/report` answers one group a call (`group=agent` or `tag`), leaving the other's fields out | Both groups at once exceed 100 ms in CI; a missing field cannot be read as a zero |
| Days are cut in the workspace's timezone, `[from 00:00, to+1 00:00)`, at most 366 days, today the latest; a bad period is a 400 that says how to fix it | Cut in UTC, a day would straddle two local days. 366 days is a year with a leap day |
| Resolutions count from `max(from, status_history_since)`, returned as `resolved_from` (JSON, CSV column, MCP) | Before the status history began there is nothing to count; the report says so instead of showing a low number |
| The facts live in `report_conversations` (moments, generated whole-second durations, assignee, tags) and `report_conversation_tags` (the same once per tag, NULL for none), written by the results worker; on the hot path a trigger only queues a conversation id (`report_changes`) | A year counted live from messages is seconds; the facts make it 75 ms (`docs/internals/performance.md` "Team report budget") |
| The refresh has its own lease (`results_state.report_claimed_until`) and mark (`report_until`); it never touches `claimed_until`, `computed_at`, inputs or `baseline_dirty` | An hourly compute in progress must not hold back a report meant to be at most 2 minutes old (`TestReportRefreshDoesNotWaitForTheHourlyCompute`) |
| A refresh counts again the conversations with `updated_at`, a status change, or an AI draft decided `auto_sent` after the mark less one minute, a recent conversation with no facts, and the changes queued in `report_changes`; the mark is the database's `now()` at the transaction's start | Every message, move (`message-moves.go` bumps `updated_at`), status, spam, merge and bulk change bumps `updated_at`; the auto-send decision comes after its message; a channel stamps a new conversation with when its message was received, which can be before the mark |
| `report_changes` is filled by triggers: an `assignee_id` that changes, a tag put on or taken off (a tag deleted takes itself off every conversation). Nothing is queued for a conversation or workspace being deleted, and a workspace deleted takes its queue along | An import (`importjobs/people.go`), an arrival rule (`arrival-rules-run.go`) and an agent's removal change the assignee without `updated_at`; a queue catches every path. The refresh deletes exactly the ids it read, so a change queued meanwhile waits for the next one. Retention leaves nothing (`TestAWorkspaceWhoseConversationHasATagIsDeleted`) |
| The first count of a workspace (after the upgrade) goes 5,000 conversations per transaction from a stored cursor `(report_backfill_created, report_backfill_id)`; `ready` is false until it ends, and the refresh after it looks for changes since it began | A restarted worker goes on instead of starting again; a change made during the backfill is not lost (`TestReportBackfillGoesOnFromWhereItStopped`) |
| The list a count opens (`report=` on `GET /conversations`, `report` of `colliedesk_inbox_search`) reads the same facts by the same conditions, assignee and tags included; it is not a saved-view filter | The list then holds exactly the conversations counted, until the next refresh |
| The JSON answer has at most 200 tags (`tag_limit`), most conversations first, with `tags_total`; the CSV has every tag | One MCP answer stays bounded |
| The fact tables are derived and left out of the workspace export | The export has every message and status change they come from; the next refresh counts them again |

## Logged time (#119)

| Decision | Why |
|---|---|
| One condition (`timeSource` in `store/time-entries.go`) picks the entries for the totals and the CSV rows | The totals on the screen are the sum of the file's `minutes` column |
| The totals add entries up per conversation, then contact, then company spelling | A year of 50,000 entries reads a company name once per contact: 125 ms of query became 33 ms |
| A company is the contact's `organization`, grouped by `lower(btrim())`; the most used spelling names it | Imports write the name as the old help desk had it; two spellings are one customer |
| A cleared company is stored as `''`, read as `null` | An import fills only `NULL`, so it never writes back what an agent removed |
| Delete is soft (`deleted_at`); every reader filters it | Restore works, and a rerun or sync finds the ledger row and writes nothing again |
| The "before the move" handle time counts only entries the baseline import's ledger names, not deleted | Time logged in Colliedesk is not what the old help desk took. A date cannot tell the two apart: a rerun moves the history's window, and time can be logged while the first import runs |
| Undo keeps a conversation with time logged here, or imported time changed here | It is the team's work, like a reply written after the import |
| The CSV is read whole (at most 50,000 rows) before the 200 | A refused period is a 400 with a fix, and no transaction stays open while the file is written |
