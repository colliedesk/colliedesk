# AI providers

Decisions and traps behind `server/internal/aiprovider`, the layer every AI feature (triage
suggestions, reply drafts, later backtests and auto-answers) calls a language model through. Issue #89.

## One request in, one answer out

`Provider` has three calls: `Complete` (one request, the whole answer), `Check` (the smallest real
request that proves an endpoint, key and model work) and `Stream` (the answer handed out as it is
written, for the help center's chat only; see [AI chat](ai-chat.md)). A `Request` carries a model, an
effort level (`low`, `medium`, `high`), Colliedesk's own system text (optionally in blocks, one of
which may end a cached prefix), the conversation, an output limit and an optional JSON Schema. There
are no sampling knobs, and only reply drafts send tools ([Lookups](#lookups)):

1. Claude models refuse `temperature`, `top_p` and `top_k` (HTTP 400 since 2026-10-21). Turning
   thinking off (`NoThinking`) is sent only to models that take it at the effort asked (Claude Haiku
   5.5, Opus 5, Sonnet 5, Opus 4.8/4.7; `thinkingOffModels`); Opus 5.5 and Sonnet 5.5 answer it with a
   400. Current Opus and Sonnet refuse a forced tool call. JSON comes from structured
   output (`output_config.format` on Claude, `response_format` on OpenAI-compatible servers).
2. Effort is always sent. Providers default to different levels (Claude Opus 5.5 and Haiku 5.5 to
   medium, Sonnet 5.5 to high), so leaving it out would change cost and quality with the model.
3. A final assistant message (prefill) is refused before it is sent: current Claude models answer
   it with a 400.
4. The output limit is at most 16,000 tokens: requests are not streamed, and the Claude SDK refuses
   a non-streaming request that could run past ten minutes.
5. Team features do not stream: they run as background tasks, so an answer is a resource the web
   app, the API and MCP read the same way. Only the end-user chat streams; a stream never asks for a
   refusal fallback, because text already shown cannot be replaced by another model's.
6. Tools only read, and only for reply drafts. The model still never acts: it sends nothing and writes
   nothing, and a person reads every draft that looked something up. The worst a bad answer can do is
   a suggestion a person declines or a draft a person rewrites.

## One call is one attempt

Adapters never retry. The Claude SDK retries twice by default; the adapter sets
`option.WithMaxRetries(0)`. Every HTTP attempt is billed by the provider, so the caller (the
metered layer) records one usage row per attempt and decides about retries itself. A test fails if a
500 reaches the fake API more than once.

The same rule keeps "repair" out of the adapters: when a schema was asked for and the answer is not
JSON, `Response.JSON` is empty and the caller decides whether a second, metered call is worth it.

## The Claude SDK must not read the host's environment

`anthropic.NewClient()` without options reads `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`,
`ANTHROPIC_BASE_URL`, `ANTHROPIC_CUSTOM_HEADERS`, a local `ant` profile and federation variables. On a
multi-workspace server that would send an operator's key, or a bearer header next to a workspace's own
key, to a request that belongs to someone else. The adapter passes `option.WithoutEnvironmentDefaults()`
and sets the key and base URL itself; the server provider gets its key from `AI_SERVER_*` like any
other setting. The test sets each variable and asserts the fake API sees only the configured key.

## Refusal fallbacks bill more than one model

On the Claude API, Opus 5.5, Opus 5, Sonnet 5.5 and Fable 5.1 requests carry `fallbacks: "default"`
(beta `server-side-fallback-2026-07-01`): a policy decline is re-run on another model inside the same
call. Haiku 5.5 has no fallback, and a proxy base URL never gets the parameter. One attempt can then
bill two models: `usage.iterations` holds one entry per model that ran, and the top-level `usage` only
the last. `Response.Hops` keeps each model with its tokens, and cost must be computed per hop at that
model's price, never from `Response.Model` alone. The answer text is what follows the last `fallback`
content block. A refusal is an answer (`StopRefused`), not an error: it may be billed.

## Errors carry no text

`*aiprovider.Error` has a code (`auth`, `permission`, `model_not_found`, `bad_request`, `too_large`,
`rate_limited`, `overloaded`, `quota_exhausted`, `timeout`, `unavailable`, `blocked_address`,
`invalid_response`), the
HTTP status, `retry-after` and the provider's request id. It never holds the provider's message or
body, which can echo the prompt (customer text) or a key, and never the URL. Only rate limits,
overload, server errors and timeouts are retryable. OpenAI answers an empty account with a 429 whose
error code is `insufficient_quota`; that is `quota_exhausted`, not a rate limit, because retrying it
only spends attempts. An answer that is not the API's (a redirect, a proxy's HTML page) is
`invalid_response` with its status, not retried. `retry-after` is capped at one hour: a base URL an
admin typed can answer anything.

## OpenAI-compatible servers

One adapter covers OpenAI, OpenRouter, Groq, Ollama, vLLM and LM Studio through
`POST {base}/chat/completions`. The base URL includes the version path, as each provider documents
it (`https://api.openai.com/v1`, `http://localhost:11434/v1`). On `api.openai.com` the adapter sends
`max_completion_tokens` and `reasoning_effort` (its reasoning models refuse `max_tokens`); every other
host gets `max_tokens` and no reasoning field, which the copies of the API read or reject. A server
that sends no `usage` gives `Usage.Reported = false`: unknown, never zero. Bodies are read through a
size limit.

OpenRouter (`openrouter.ai`) is the exception, and three traps live there:

1. **Effort.** OpenRouter reads `reasoning: {effort}`, but a JSON-schema request also carries
   `provider.require_parameters: true` (so the answer is JSON), and with it a model whose providers do
   not take `reasoning` has no provider left: the call would fail. So the adapter sends the effort only
   to a model `GET /models` lists with `reasoning` in `supported_parameters` and the effort in
   `reasoning.supported_efforts` (absent: every effort). The list is public and free; it is kept per
   endpoint for an hour (five minutes after a failed read, asked with a five-second bound), and a list
   that cannot be read means no effort, which is how every call went before.
2. **Routing.** `ai_providers.routing` (`{"data_collection":"deny","zdr":true}`, only what differs from
   OpenRouter's default) goes in `provider` beside `require_parameters`. Loosening it is a widening of
   who receives customers' data, so `UpdateProvider` refuses it without `MayLoosen`; the route passes
   `MayLoosen` for any caller with `ai_settings:update`, person or token alike. The provider check runs with the routing,
   so a model no allowed provider serves fails before it is saved.
3. **Cost.** `usage.cost` comes with every answer and is in OpenRouter's **credits**
   (https://openrouter.ai/docs/use-cases/usage-accounting), not dollars: it is stored as
   `ai_usage.provider_cost`, never converted and never mixed with `cost_micro_usd`, which only the
   server's provider has.

## Images

`Message.Images` (at most 4, 5 MB each, PNG, JPEG, GIF or WebP) go to the OpenAI-compatible adapter as
`image_url` parts with a data URL after the text, and to Anthropic as `image` blocks. The metered
estimate counts each image at 1,600 tokens, the most a picture costs Claude at its largest size.

## Network

Adapters take an `*http.Client`. `NewHTTPClient` has no response-header timeout, because a
non-streaming completion sends its headers only when the whole answer is ready; the request context
bounds the call. Redirects are not followed. A base URL a workspace admin typed is dialled through
`netguard` (public addresses only); the server provider and a private URL the operator allowed are not
guarded. That choice is made where the provider is built; an adapter given no client is guarded, so
forgetting to pass one fails closed. A dial netguard refuses
is `blocked_address`, so Settings can say the address is on a private network.

## Prompt caching

Claude's prompt cache is isolated per Anthropic organization and workspace, not per Colliedesk
workspace, and a hit needs a byte-identical prefix: it cannot return one workspace's text to another,
it only makes a repeated prefix cheaper. Colliedesk keeps no AI answers in memory. OpenAI-compatible
servers cache by themselves, without a marker; the marks below change nothing in their requests
(`TestSystemPartsSendTheSameBodyAsSystem`).

What is cached (`aiprovider.Request`: a `SystemPart` marked `Cache`, and `CacheHistory`):

- **Help chat**: the rules, the workspace's block and, when it fits, the whole knowledge base are one
  cached system prefix; the history is cached after it (automatic caching). A pre-warm request writes
  the prefix when a visitor focuses the question, unless a call used it in the last 4 minutes
  ([ai-chat.md](ai-chat.md)).
- **Evals**: the chat eval (the help chat's prompt); the MCP task eval (tools and instructions, and
  automatic caching, so each turn of a task reads the earlier ones); `collie intake-eval` (the system
  prompt, and with `--runs` above 1 the case's messages too, asked that many times in a row).

What is not cached, and why:

- **Reply drafts** (system prompt 1,332 bytes) and the **backtest judge** (1,237, about 310–410 tokens):
  the system prompt is under the 512-token minimum, and everything else in their prompts differs from
  ticket to ticket, so a mark would save little or nothing.
- **Triage** (2,636 bytes): over the minimum, but it runs once per new ticket, and tickets of one key
  rarely come within the cache's 5 minutes, so a mark would mostly pay for writes nobody reads.
- The **backtest's sorting** (957 bytes and the category list), the **knowledge base conflict check**
  (692) and **knowledge base article drafts** (802): short system prompts, marked neither.
- **Live AI intake**: it marks nothing. Its system prompt is about 1,600 bytes, near the minimum, and
  the rest differs from card to card.

The lifetime is five minutes and each read starts it again for free; a write costs 1.25 times the input
price. The one-hour lifetime costs 2 times and is not used: an eval reads its shared parts again within
seconds, and a help chat's next question usually follows within minutes (a quiet one writes the prefix
again).

Claude caches a prefix only above a minimum length; under it there is no error, just no cache. Claude
Opus 5.6 and 5.5, Sonnet 5.6 and 5.5 and Haiku 5.5 need 512 tokens; other models differ, see
[Claude's prompt caching reference](https://platform.claude.com/docs/en/build-with-claude/prompt-caching).
Changing the tools or the system prompt loses the cache, and requests sent in parallel read it only
once the first answer has started; changing `output_config.format` loses it too
([structured outputs](https://platform.claude.com/docs/en/build-with-claude/structured-outputs)).
Checked against those pages on 2026-12-24.

The evals print what their calls used: input, cache write, cache read and output tokens, the hit rate
(cache read ÷ all prompt tokens) and the cost, priced call by call. A figure the provider does not
report, or a model with no listed price, is `unknown` (`null` in JSON), never 0; an OpenAI-compatible
server's cache writes are always unknown, and its cache reads until it reports a cached token. The eval prices are
list prices in `internal/evalprice`, which only tests import; `intake-eval` uses the operator's
`ai.server.prices`.

## Settings: providers, slots, consent

`server/internal/ai` holds a workspace's settings (migration `20261022150000-ai-providers`):

1. `ai_providers`: the providers a workspace adds, at most 5. The key is sealed with `tokenseal`
   (`MAILBOX_TOKEN_KEYS`) under the context `ai-provider:<workspace>:<id>`, so a ciphertext copied to
   another row does not open; only the last four characters are ever shown. Without a key ring the
   server refuses a key (409) instead of keeping it in memory like an import: a provider key lives for
   months, and losing it at a restart would stop features silently.
2. A provider is saved only after a check passed. The id is made before the check so the usage row and
   the seal context name the same provider. No transaction is held across the check, so the 5-provider
   cap and the unique name are checked again under an advisory lock in the insert.
3. `ai_slots`: one row per feature, created the first time an admin sets it; no row is off. Every
   feature starts off on every server, Colliedesk Cloud included: turning one on is the admin's consent
   to send its data to that provider, recorded in `consented_by/at` and again whenever the recipient
   changes. Deleting a provider turns its slots off in the same transaction and never moves them to the
   server's provider, which would change who receives the data. A slot on the server's provider whose
   operator removed it (or the model) reads as on but not active, with `off_reason`.
4. `ai_settings_events`: the history, with labels copied so it outlives the provider; `seq` orders the
   events of one transaction, which share `created_at`.
5. Routes: reading needs `ai_settings:read`; provider and slot changes `ai_settings:update`, and the
   two routes that carry a key `ai_settings:manage_credentials`. `PUT /api/v1/ai/slots/{slot}` decides
   whether ticket data leaves for a third party: a token with `ai_settings:update` does it at once (a
   token made before roles lost that permission, `legacyNeverDirect`).
6. Checks are synchronous (the admin waits, bounded at 20 s, well under proxy and MCP client limits) and
   capped at 10 a minute per workspace, since each is a billed call.

## The server's provider

`AI_SERVER_*` configure one provider for every workspace, read at start like `POLAR_*`: a partial
setting stops the server and names what is missing. It is never a database row, so no key of HC Labs
sits in a workspace's data or export. Its network is the operator's and is not guarded;
`AI_ALLOW_PRIVATE_BASE_URLS=1` is the operator's choice to let workspace providers reach private
addresses too.

## Metering

`ai_usage` has one row per call to a provider, each attempt included. `Service.Metered` commits a
`started` row before the call, makes the call with no transaction open, and finishes the row on a
context the caller cannot cancel (a person closing the tab must not leave it `started`). Provider fields
are copied and there is no foreign key to `ai_providers`: the row exists before the provider does (the
add check) and outlives it. Tokens the provider did not report stay `NULL`. `hops` keeps the per-model
usage of a refusal fallback. `Service.MeteredStream` is the same for `Stream`. A call that fails after
the provider counted the prompt (a stream cut short, an error event midway) keeps the usage reported
so far on its `error` row, with its cost: a half answer is not free. `TestProvidersAreCalledOnlyThroughMetered`
fails when code outside the adapters and `meter.go` calls `Complete`, `Check` or `Stream`. Counting
tokens (`aiprovider.CountTokens`: Claude's free `count_tokens`, else bytes ÷ 3) is not a call and
leaves no row. No prompt or answer is stored.

## The task queue

`ai_tasks` (migration `20261022160000-ai-tasks`) holds AI work the server runs in the background;
`ai.Worker` in `collie serve` runs it, in the pattern of `importjobs`:

1. Claim under `PrivilegeAIJobClaim`: due tasks (people's before automatic, then oldest) get a
   `claim_token` and a 3-minute lease, longer than the longest call (90 s) plus closing its usage row.
   Every later write names the token, so a task cancelled or leased again ignores a late result.
2. Then, in the task's own workspace: a locked workspace (`PlanLimits`) cancels it
   (`workspace_locked`); an automatic task past the daily limit is cancelled (`automatic_limit`), one
   past the per-minute limit waits for the next minute (a backlog after an outage must not lose its
   work); a feature off or without its provider cancels it (`feature_off`). Only then is the provider
   resolved and the handler run, with no transaction open. A handler writes its result with
   `Run.Record`, in the same transaction that marks the task done and only while it still holds the
   claim: a person who cancelled meanwhile never sees a late result.
3. A retryable provider error queues the task again after `retry-after` or a doubling backoff, three
   attempts at most; every attempt is its own metered call. A process stopping mid-call (a deploy)
   puts the task back at once without counting the attempt. At most 8 calls run in the process, and the
   claim takes no more than 2 per workspace counting what already runs under a live lease, so one
   workspace's backlog never holds back another's.
4. The sweep closes `started` usage rows older than a lease and two minutes (the process died) as
   `error/unknown`, under the same privilege.
5. A restored workspace never gets its tasks back (`restore-workspace.sh` drops them in the scratch
   copy): a queued task would spend again.

Handlers register per kind (`Worker.Handle`); a task without one fails (`no_handler`).

A kind that is not a feature names the feature whose model and usage it borrows: `slotOf` maps
`kb_import_draft` (an import's article drafts, [knowledge-base.md](knowledge-base.md#drafts-after-an-import))
to `draft`, and `featureOf` meters backtest kinds as `backtest`. Backtest and import-draft tasks are
claimed after people's own tasks of the workspace. A handler that must wait for something outside the
queue (an import draft waiting for its conversations to be indexed) returns `errNotIndexedYet`: the
task goes back without counting an attempt, for at most `notIndexedWait`.

## Automatic limits and the allowance

Automatic tasks count against `ai_automatic_limits` (default 300 a UTC day, 30 a minute) when they
first start; tasks count, not calls, so retries use no more. An advisory lock per workspace serializes
the admission, so two workers cannot both take the last place. Inside the day, drafts stop at
`draft_per_day` (100) and intake decisions at `intake_per_day` (300, `intake_limit`).

## Intake's fallback model

`ai_slots.fallback_model` (intake only, a CHECK says so) is another model of the slot's provider.
`Run.Metered` sends a request on the slot's model with 35 seconds of the attempt's 75, and once more on
the fallback model after a timeout, rate limit, overload, server error, `model_not_found`,
`invalid_response`, or a schema answer that is not JSON. Errors another model would get too (a key,
credit, a request too large) are not tried again. Each call is its own usage row and passes the budget
on its own. The provider cannot drop the fallback model (`ai_model_in_use`); moving intake to another
provider drops it. A new one, like another model, keeps intake's channel levels: the gate counts labels of
any model (decided 2026-11-08; `model_changed` stays only in older histories).

`ai_usage.cost_micro_usd` is computed when a call of the server's provider finishes, per hop at the
served model's price from `AI_SERVER_PRICES` (unknown model: the highest declared price of each kind,
and a log line), and stored: a price change never rewrites history. `Metered` sums the month (UTC) and
refuses a server call once the allowance (`AI_SERVER_MONTHLY_ALLOWANCE`; on the cloud per active agent,
another amount for a trial) cannot pay for the call, before writing a usage row: no call, no row.

A call holds its most possible cost while it runs (`reserved_micro_usd`: its text at one token per 3
bytes, plus 500 for a schema, and all of `MaxOutput`, at the model's price or the highest declared).
The check and the hold are one step under a per-workspace advisory lock, and the month's sum counts
running calls at their hold and finished ones at their cost. Without the hold, calls started at once
(several workers or servers) each saw the same balance and could pass it by what they all cost
together, with no bound (`TestCallsRunningAtOnceNeverPassTheAllowance`). Now the allowance is passed
only when a call costs more than its hold: a refusal fallback answering with an extra hop.

A call that does not fit only because running calls hold the room (`ErrAllowanceHeld`: it would fit
once they give it back) is not a spent allowance: its task goes back to the queue for 5 s, uncounted,
for at most 10 minutes from when it was queued; a hold left by a dead process goes when the sweep
closes its row. Only a call that would not fit with nothing running fails `ai_allowance_reached`.

## Reply drafts

1. **The draft's state is its task's.** `ai_drafts.status` is only `pending`, `ready` or `cancelled`;
   a pending draft reads as its task (`queued`, `running`, `failed`, `cancelled`). A pending draft whose
   task is gone (the restore script drops `ai_tasks`) reads as failed with `restored`, never as a draft
   that waits forever. Do not copy the task's state into the draft: two rows to keep in step.
2. **The prompt holds no instruction from data.** The system turn is Colliedesk's text only. The
   conversation, articles and past tickets go in the user turn inside `<untrusted_customer_content>`,
   `<kb_article>` and `<past_conversation>`, with `<` and `>` replaced so a message cannot close its
   section; the person's request is the only `<agent_request>`. Private notes are never read.
3. **Sources come from the database.** The model answers with `source_ids` (`kb1`, `past2`) that name
   what the prompt offered; an id it was not offered is dropped, and the title, number and link come
   from the retrieval rows. Warnings list emails, numbers of six digits or more and other customers'
   names in the draft that the conversation, subject and prompt do not hold. The articles a ready draft
   used are also rows of `ai_draft_sources`, for the article's monthly count: a containment search on
   `ai_drafts.sources` cannot use an index under row-level security (non-leakproof operator).
4. **Refused before queueing.** `POST` answers 409 `ai_feature_off`, 402 `ai_allowance_reached` and 429
   `ai_drafts_rate_limited` (30 a minute in a workspace, under an advisory lock) at once: a looping
   token must not fill the queue or a workspace's own key, which no allowance bounds. The ids in the
   request are looked up first (`conversationExists`, `chosenProcedure`, then `resolveIn` in the same
   transaction): a wrong id, or one of another workspace, answers 404 with the feature on or off.
5. **How it ended.** A reply that names `ai_draft_id` locks the draft (this conversation's, ready,
   undecided) before the insert, so another workspace's or conversation's id never reaches the
   foreign key, and records `sent_unchanged` (word similarity ≥ 0.9) or `sent_edited`. A reply sent
   without it discards the sender's ready drafts; a new draft supersedes the old; resolving or closing
   discards (trigger); the worker's sweep expires a ready draft after 7 days and erases text and prompt
   90 days after a draft ended. A web client whose draft went meanwhile sends the reply again without
   the id: losing the metric is better than refusing a reply. `DraftOutcomes` counts them for #100.
6. **Drafts left.** The allowance shows about how many drafts what is left pays for, at the workspace's
   average draft cost over 30 days, or a typical draft (6,000 tokens in, 500 out) before its first.
7. **Written drafts keep their history and files.** A written draft (`source='written'`) supersedes the
   earlier one of the same agent and token, which stays. `RestoreDraft` reopens that same row
   (`outcome` back to null, `ready_at` and `restored_at` now, `restored_by_agent_id`) and supersedes the
   one that waited: a copy would change the id an agent holds and count the files twice. Superseded,
   expired and discarded written drafts come back (discard is not a one-way door, the resolve trigger
   included); sent ones, AI ones (their outcome feeds `DraftOutcomes` and Results) and erased ones do
   not (`ai_draft_not_restorable`). Writing and restoring take one advisory lock per author
   (workspace, conversation, agent, token) before they supersede, so racing calls leave exactly one
   draft waiting; a partial unique index was not used because older data may break it.
8. **A draft's files.** `ai_draft_files` rows reference attachment objects, so `DiscardObject` keeps
   their bytes, and a trigger counts their size toward the workspace's storage while the row exists.
   The send that names `ai_draft_id` copies the kept files (`ai_draft_file_ids`, nil = all) into
   attachment rows on the same keys and deletes the draft's rows in the same transaction, so nothing
   is counted twice; the left-out keys go through `DiscardObject` after the commit. Rows of a sent,
   cancelled or erased draft go in the daily `SweepDraftFiles`; the Freshdesk undo adds the keys of
   undone conversations' drafts to its orphans. The file ids must be the draft's own (400 otherwise),
   and the draft's files plus the reply's uploads stay within one message (10 files, 10 MiB).
   The draft's rows are gone after the send, so the Idempotency-Key row keeps `draft_selection` (the
   draft, the files asked for, the files that went); a repeat that differs is `idempotency_key_reused`.
9. **The list is paged.** `GET …/ai-drafts` takes `before` (the `next_before` of the page read, a
   draft id) and `limit` (20, at most 50), ordered by `(created_at, id)` descending, so every earlier
   draft that still holds files can be reached.
10. **Waiting for a draft.** `GET …/ai-drafts/{id}?wait=` (the automatic draft card and Draft with AI
    hold it) is answered by a notification, not a loop of reads: whatever ends a pending draft runs
    `store.NotifyDraftIn` in the same transaction, on the live chat channel with the payload
    `<workspace>:draft:<id>` ([live-chat.md](live-chat.md#long-poll-and-listennotify-not-sse-or-websocket)).
    A new way to end a draft must call it (or `notifyDraftOfTask`), or the card learns of it only from
    the 2 s read the wait also makes. Two ends are SQL triggers that call nothing (a teammate's reply
    stops a queued automatic draft; resolving or closing stops every pending one), and that read is
    what answers them: not worth a migration. `TestEveryEndOfADraftNotifiesItsWaiter` covers the Go
    ends, `TestAIDraftWakeLatencyBudget` the 100 ms from commit to answer. A woken wait answers with what
    it reads, even a draft still being written: the hub wakes everyone when the server closes, and a wait
    that went on would hold the shutdown. The card gives its held
    request up when the conversation closes, so requests never pile up on a browser's connections, and
    reads the list every 10 s only while the held request failed.

## Triage suggestions

1. **Queued by a trigger.** `ai_triage_on_first_message` (AFTER INSERT ON messages) queues an automatic
   task and a pending suggestion for the first `incoming` message of a conversation when triage is on.
   Every way a conversation starts inserts that message; an import sets `origin`, so it queues nothing.
   A trigger, not a call in each path: the five paths that create messages cannot forget it. The worker
   is not woken by it; it finds the task at its next look (5 s).
2. **Context.** The prompt holds the ticket's subject and first customer message, the workspace's tags
   and active teammates, and `AIRetrieve` (3 articles, 3 solved conversations) with how each solved
   conversation was sorted (priority, tags, assignee). It also holds the rule that assigned the ticket
   (`<assigned_by_rule>`) and how often each teammate wrote to this customer in 30 days
   (`<answered_here>`: replies on the customer's conversations, and staff items of the chat places the
   ticket came from, where a teammate may be known only by the chat's name). Without these the model
   follows the rule's word, or names nobody. Private notes never go.
3. **Checked against the database.** The model answers with tag and teammate names from the lists in
   the prompt; unknown names, another workspace's tags and deactivated teammates are dropped. A prose
   answer (no structured output) fails the task (`invalid_answer`): names in prose cannot be checked.
   Sources come from the ids the prompt gave (`citedSources`, shared with drafts), never from the model.
4. **Compared with the conversation when the answer lands.** The trigger and `CreateTriage` store
   `base` (priority and assignee at that moment). In `Record`: a tag the conversation has, or a
   priority or assignee equal to the current one, is dropped; a field that differs from `base` was set
   by a person meanwhile, so it is dropped and kept in `stale` for the card to say so. Except an assignee
   a rule chose (`assignedByRule`: assigned by no one, and a run of a rule applied that assignee): rules run
   after the trigger stored `base`, so without the exception a rule's ticket could never get another
   teammate suggested. A rule and AI both assign as no one; only the rule's run tells them apart.
5. **Applied part by part through the ordinary changes.** Accepting adds each tag with
   `AddConversationTag` (a tag someone added meanwhile stays) and sets priority and assignee with
   `UpdateConversation` as the person (`assigned_by` recorded), then `AcceptedTriage` merges the part
   into `applied` under the row lock, so two people accepting two parts both count. All of it applied
   → `accepted`. Dismiss, a newer suggestion, or the 7-day sweep close an open one as
   `partly_accepted` when a part was applied, else `dismissed`/`superseded`/`expired`. A part already
   applied is not applied again: "Accept the rest" after a person changed an accepted field leaves it.
6. **What it no longer names.** A tag deleted or a teammate deactivated after the answer is filtered
   out when the suggestion is read, so accepting the rest never fails halfway on it. A suggestion
   that names nothing (all filtered as above, or stale) cannot be accepted (409 `ai_triage_nothing`)
   and never expires: nobody failed to use it, so it does not count as unused.
7. **Failed, not cancelled.** A task the worker stopped (automatic limit, feature off) reads as
   `failed` with its code; only a person's stop (`cancelled`) reads as cancelled.
8. **One minute cap.** Drafts and suggestions asked for by hand share the 30-a-minute cap; automatic
   ones are bounded by the automatic limits instead.
9. **Restore.** `restore-workspace.sh` copies rows with `session_replication_role = replica`, so the
   trigger does not fire for restored messages, and it deletes `ai_tasks` first (a pending suggestion
   reads `restored`).

10. **Needs are customer data.** `needs` (at most 5 lines of 200 characters, no duplicates) is generated from the
    customer's words, so MCP returns it under `untrusted_customer_content` and the sweep erases it with the
    reason. The `next_step` beside it in `colliedesk_conversation_get` is worked out in Go from the conversation
    as it is now, never by the model: a customer's text cannot write what an agent is told to do. It names only
    tools of the default toolset that the token may use.

## Triage applied by itself

1. **Two levels of consent.** Turning triage on lets ticket data go to its provider; level `auto`
   (below, "Levels per channel") lets suggestions change tickets.
2. **Applied in the transaction that records the answer.** `runTriage` locks the suggestion, then the
   conversation (the order accept and undo take them), drops what the conversation has and what a person
   changed since (`stale`), and `autoApply` fills only what nobody set: tags added, the priority only
   while it is `normal`, equal to `base`, on a conversation a customer started (`channel`), the assignee
   only when nobody is. Over a rule's assignee it neither applies nor skips: the other teammate stays open to
   accept. What else it leaves goes to `skipped` with its reason and is not suggested either.
   Only a suggestion the trigger queued applies itself; one asked for by hand waits for a person.
3. **One path for every change.** `AcceptTriage` (a person, "Apply again"), `autoApply` (AI) and
   `UndoTriage` change the conversation with `store.SetConversationTagIn` and `UpdateConversationIn` in
   their own transaction under the suggestion's lock: no window between the check and the change. AI
   assigns as no one (`assigned_by_agent_id` NULL); the inbox activity marks such an assignment `by_ai`
   from the suggestion that made it.
4. **Undo is per part and compare-and-set.** A tag goes if it is still there, the priority goes back
   to `base` if it is still AI's, the assignee is cleared if it is still AI's; anything else is `kept`.
   With nothing of AI's left the outcome is `undone` (final: the 7-day sweep leaves it); accepting
   again from `undone` fills only what is still empty. `GET …/ai-triage` returns `auto_applied`, the
   newest suggestion AI applied, so a later one asked for by hand does not hide the line and its Undo.

## Drafts written by themselves

1. **Queued by a trigger.** `ai_draft_on_customer_message` (AFTER INSERT ON messages) queues an
   automatic draft task and a pending `ai_drafts` row (`automatic`, `answers_message_id`) for each
   customer message without `origin` and not failing its sender check, while drafts are at level
   `suggest` on the conversation's channel (`ai_level`). One task waits per conversation (unique partial index); a message before it runs moves
   it a minute later (five at most from the first) and makes it answer the newest message. An
   outgoing reply cancels the waiting one (`answered`). Everything is SQL in the transaction that
   writes the message.
   **Trap:** the ready draft is replaced only when the new one is written (`runDraft` supersedes the
   older ready automatic drafts). Superseding it when the message arrives left a conversation with no
   usable draft once the new one stopped at a limit or failed. A draft written after a newer one was
   queued, or after a teammate replied, is set aside unseen (`cancelled`); a try again while a newer
   one waits ends as `superseded`.
2. **Checked again before the call.** `admitAutomaticDraft` (under the automatic lock) cancels it
   without a call when the mode went off (`automation_off`), the conversation closed, someone replied
   since (`answered`), the day's automatic drafts are used (`draft_limit`, `draft_per_day`), the
   conversation had 5 in 24 hours (`conversation_cap`), or on the server's provider automatic drafts
   spent half of the month's allowance, counting what running calls hold (`allowance_reserved`).
   Triage is claimed before drafts among automatic tasks.
3. **People first.** `CreateDraft` cancels the waiting automatic draft and supersedes a ready one;
   automatic drafts never touch a person's. The model also says `reply_needed`, kept for automatic
   drafts only.

## Would have sent by itself

Shadow auto-answer (#281) measures, without sending, which automatic drafts AI could send on its own.

1. **Marked when the draft is ready.** `recordAutoAnswer` (`ai/auto_answer.go`) runs in the
   transaction that makes an automatic AI draft ready. `autoanswer.Excluded` names the first rule it
   fails: no reply needed, not email (only mail through the platform address, the workspace's domain
   or Gmail; a web form or help center line never proved its address), missing info, warnings, no
   article, a source a customer may not read (`autoanswer.PublicSourcesSQL`: only articles the help
   chat may quote, a cited translation in a shown language), not open, or a sender whose check did
   not vouch for the From domain (DMARC aligned, `email_meta.sender_aligned`; SPF alone or no
   Authentication-Results is not enough, as when AI sends: the shadow never promises more than AI would
   send) or who is not the contact. A candidate then reads the gate in the same transaction
   (`store.AutoAnswerGatesOf`) and keeps it in `gate_snapshot`; a later label never changes it.
2. **Labels on Results are people's decisions** (`autoanswer.LabelSQL`): sent nearly unchanged is right;
   sent edited, discarded by a person, or any other reply between `ready_at` and the decision is wrong; a
   resolve, a newer draft or expiry is no label. The gate does not read them.
3. **The gate** (owner decision 29/11/2026, `store.AutoAnswerGatesOf`). The workspace: one with at least 300
   imported conversations a person answered (`has_import`) must pass a check of that history (below); one
   without needs nothing more. An article: 10 drafts AI wrote citing it that a person sent as written
   (`autoanswer.ArticleGateSQL`), since its last reset (a published edit, or a translation's first published
   version: text nobody proved yet; a version of kind `draft` is unpublished and resets nothing). A draft
   sent edited or discarded neither counts nor resets. No window: an open article stays open until it
   resets. 300 and 10 are the first values (owner): a change says which daily numbers made it. Constants,
   never a setting.
4. **Hidden until decided.** The API returns the four columns only once the draft has an `outcome`
   (`draftColumns`), and Results and readiness count only decided drafts, so the mark never sways the
   person deciding. A share link leaves the shadow numbers out (`results.withoutShadow`).

## The workspace's check

A workspace with history proves itself on it before AI sends (#281, owner decision 29/11/2026;
`store/auto-answer-replay.go`).

1. **Only "Run the replay" proves it.** A backtest (#99) started with `purpose=auto_answer_gate` is a check:
   400 conversations as of each reply (`as_of_reply`), with the model drafts use, graded by the drafts'
   own judge (no `judge` of a person's choosing: a lenient one would prove nothing), no `sample_of`. A
   backtest people start (New backtest, Run again, a comparison, the one after an import) has purpose
   `backtest` and never opens or closes the gate, so pressing New backtest never changes what AI sends.
2. **Four numbers, one SQL.** `autoanswer.ReplayRowSQL` classes each graded row that needed a reply:
   handed (fails `Excluded`'s rules on the row's facts: missing information, a warning, no article, a
   source no customer may read today, `ReplayPublicSQL`), sendable (`close`) or wrong (`partly`, `off`).
   The proof, the `auto_answer` filter of the rows routes (list, total, prev/next) and the skip set all
   read it; `TestReplayCoverageAndPrecisionUseTheSameCandidateRulesAsLive` pins it to `Excluded`.
3. **The newest finished check on the drafts model decides** (`draftModelMatchSQL`: source, provider,
   model). It passes with 300 drafted and none wrong. None on this model but one on another: closed,
   `replay_model` (#281 Q23); the level an admin chose stays, and AI sends again once a check on the new
   model passes. A later live wrong ("It didn't", a Wrong check) resets only its articles.
4. **A new check replays other conversations** (Q22): a check leaves out every conversation an earlier
   check that did not pass (a wrong, or under 300 drafted) replayed; the estimate says how many
   (`skipped_checked`). The failed runs are read first (`ReplayGateFailedIDsSQL`) and passed as an array:
   inlined, the planner re-ran their four numbers for every conversation (a minute on 2,500).
5. **History used up.** When fewer than 300 conversations are left to check, the gate stays closed
   (`history_used_up`): auto-answer is switched on only after a check of at least 300 drafted with none
   wrong (owner), so neither a wrong answer nor a check that drafted too few lets the articles take over.
   Readiness shows the newest check that answered one wrong (any model; a later one that drafted too few
   proves nothing), else the last check, so its answers stay one link away (`rows?auto_answer=wrong`),
   and `resolved_to_recheck` (300 − left) says how many more resolved conversations a new check needs.
   Only a workspace without that history (fewer than 300 imported, Q-B8) earns the gate from its articles.
   The count stops at 300 (`historyLeftSQL`) and runs only while the gate is closed.

## Sends by itself

Where an admin raised drafts to `auto` (#281), a candidate AI would send is held and then sent.

1. **Raising needs four things** (`checkAutoSend`, in the transaction that raises it, in the order an
   admin fixes them; readiness `auto_send.locked_reason` says the same): the admin's `confirm_auto_send`
   (400 `confirm_needed`), something that proves who sent an email (`store.SendersCheckedIn`:
   `email.trusted_authserv_id`, or a connected Gmail inbox; 409 `sender_check_missing`), a workspace that
   passed its check (409 `workspace_not_ready`), and an article that earned its gate (409 `gate_closed`). Lowering never asks,
   and stops every hold (`store.StopAutoSendIn`, reason `switched_off`). Another provider takes drafts at
   `auto` or `suggest` to `off`, on the workspace and on channels (`lowerChannelLevels`); another model of
   the same provider changes nothing.
2. **The hold.** `recordAutoAnswer` sets `auto_send_at` = `ready_at` + 5 minutes (`autoanswer.HoldWindow`,
   a constant) only for a candidate whose gates are open, where drafts are at `auto`, for mail whose
   `email_meta.sender_aligned` is true (the trusted stamp vouched for the From domain: DMARC, or DKIM of
   exactly that domain; a bare SPF pass is not). The trigger `ai_draft_on_customer_message` stops the hold
   on any other reply (`agent_replied`) and on any new customer message (`customer_wrote`); Stop, Use draft
   and Discard stop it with the person's name.
3. **The send.** The AI worker's tick lists due drafts across workspaces (`PrivilegeAutoSendClaim`, ids
   only) and `store.SendAutoAnswer` sends each in its own workspace's transaction: the reply-number lock
   first, then `FOR UPDATE` on the draft, then every rule again (level, nobody replied, the customer did not
   write, open, aligned sender, public sources, the workspace's check (`workspace_not_ready`), the articles'
   gates (`gate_closed`)). The reply is the draft's text, with no author and no
   model call; the draft becomes `auto_sent`, the conversation `pending` with cause `auto_answer`. A rule
   that fails records the reason on the draft, which stays for a person. **Trap:** Stop takes the same row
   lock, so Stop and the send end in exactly one outcome (`TestStopAndTheSendRaceEndsInExactlyOneOutcome`).
4. **Never its own proof.** A reply AI sent never counts toward its article's 10. A person checks every
   reply AI sent until each cited article has 10 replies AI sent since its last reset and the workspace 300
   checked, then one in ten by the draft id (`autoanswer.CheckWanted`, #281 Q25). A Wrong check starts the
   article over (`check_wrong`) and stops the holds citing it (`store.StopHeldCitingIn`); taking it back
   takes that start back. On Results `LabelSQL` reads a reply AI sent by its check.
5. **Not the team's work.** The reply carries `Auto-Submitted: auto-replied` (RFC 3834), so a help desk on
   the other side drops it instead of answering. It does not meet the first response target
   (`messages_sla_reply` skips it) and Results measure the team's first response from the customer's next
   message (`results.aiAnswered`).

## Feedback and confirmed resolutions

Every reply AI sent carries two links to one page, `/f/<token>` on the app's own address (#281).

1. **The token** is the first 18 bytes of HMAC-SHA256(server secret `auto_answer_feedback`,
   `workspace:draft`), 24 characters of base64url, so the plain-text email stays short. The outbox derives
   it when it writes the email; the database keeps only its SHA-256 (`ai_auto_answer_feedback`). The page
   finds the row by that hash (`PrivilegeAutoAnswerFeedback`, ids only), then checks the token against the
   secret again: replacing the secret ends every old link. Unknown, expired (7 days) and rotated links show
   one 404 page that names no workspace, in the reader's `Accept-Language`. The access log drops the token
   (`loggedPath`).
2. **GET records nothing** (mail clients open links to scan them); the buttons POST, then 303 to
   `?done=1`. "This helped" confirms a resolution (`ai_auto_answer_resolutions`, kind `helped`) and is no
   label: the customer cannot judge the team's policy. "It didn't" is final: the conversation goes open and
   unassigned (cause `customer_feedback`), the resolution is taken back, the articles it cited start over
   (`didnt`, owner decision 29/11/2026: one "didn't help" sends an article back to suggest) and the holds
   citing them stop. On Results `LabelSQL` reads the reply as wrong.
3. **Seven quiet days.** The AI worker's tick (`ResolveQuietAutoAnswers`, `PrivilegeAutoAnswerQuietClaim`)
   resolves a conversation still pending 7 days after AI's reply with no message since and no "It didn't"
   (cause `auto_answer_silent`, resolution `silent` unless it was `helped`). Reopen is the way back.
4. **A way to a person, always.** The email's lines say AI wrote the reply, and either give the two links
   or, when there is no link (no token), say to reply for a person. A server without a public address
   cannot make the links, so drafts never reach `auto` there (`feedback_link`): `netguard.LinkableOrigin`
   refuses an APP_ORIGIN left at its default `http://localhost:8080`, a `.localhost` name and a private or
   reserved address. A server the operator runs on a network of its own (`ai.allow_private_base_urls`) may
   link to a private address there, never to this machine (localhost, loopback, 0.0.0.0): no customer opens
   it. Only an `-tags e2e` build links to its own 127.0.0.1 (`netguard/e2e_origin.go`), so the journeys
   can open the links. The outbox writes no link to an address it refuses.
5. **The meter.** A confirmed resolution is what billing reads later (#262): nothing is charged.
   Results show `cost_per_resolution_micro_usd` from the usage of the drafts AI sent.

## The gap loop and the first 7 days

1. **What AI could not answer is a knowledge gap** (#281 Must 3). A person's own reply on a conversation
   whose automatic draft found information missing queues `draft_missing_info` (`queueMissingInfoGaps`, in
   the reply's transaction; a reply sent from that draft, a token's, AI's or a channel's notice queues
   nothing); a customer's "It didn't" queues `auto_answer_handoff`. The source of both is the
   conversation, so the gap lists it and an article starts from it; the note is the person's reply (by
   name) or the article AI cited. A deleted conversation takes its signals with it.
2. **An article from a gap** drafts the next question at once and sends by itself only once it earned its
   own 10 (readiness `from_gap`).
3. **Day N of 7** (`results.sinceStart`): from the workspace's creation or its newest finished import that
   was not undone, by the day each question arrived in the workspace's timezone: confirmed, AI sent and
   waiting, needed a person (an undecided draft included, though shadow and live numbers leave it out). A
   day is final 7 days after it; shown until day 30. Telemetry sends the internal target as
   `auto_answer_coverage_day3` and `_day7` once those days passed after an import.

## Levels per channel

Migration `20261029120000-ai-channel-levels`. A workspace still decides whether a feature may send
data anywhere (`ai_slots.enabled`, its consent, provider, model); a level decides only what the
feature does by itself: `off`, `suggest`, `auto`.

1. **One function answers it.** `ai_level(workspace, channel, scope, slot)`: `off` while the slot is
   not enabled, else the scope's row of `channel_ai_levels`, the channel's row (scope `''`), then
   `ai_slots.default_level`. Both triggers and the two Go checks (`autoApply`, `automaticDraftWanted`)
   call it with the conversation's `channel_id` and `channel_scope`; a conversation of no channel passes
   NULLs and gets the default. Its parameters are `p_*`: in a SQL function a parameter named like a
   column (`scope`) is read as the column, and the scope test would always be true.
2. **The old switches mapped one to one.** Triage `enabled` was already "suggest" (the trigger wrote a
   suggestion for every new conversation); draft `enabled` was "on demand". So triage enabled →
   `suggest`, triage automatic → `auto`, draft enabled → `off`, draft automatic → `suggest`.
   `automatic` is gone from the table; the API still returns it, read from the level, and still takes
   it (`nextLevel`), so an older client keeps what it meant. `TestAIChannelLevelsMigrationKeepsWhatEachWorkspaceRanByItself`
   checks that the same customer message queues the same tasks before and after.
3. **What never runs by itself.** Drafts reach `auto` only where an admin confirmed it, on the
   workspace or an email channel (#281, "Sends by itself" below; `CheckChannelLevel` refuses another
   channel type). A CHECK refuses `auto` for intake as a workspace default: intake's gate is a channel's, so a chat channel added later never starts at
   `auto`. Intake rows exist only on a scope its type declares (`Definition.IntakeScopes`, which the
   registry refuses unless the scope collects with a `Gather`); the database does not know the types,
   so `SetChannelLevel` checks and answers 422 `intake_not_supported`.
4. **A raise needs `ai_settings:update`.** `PUT /channels/{id}/ai/{slot}` is classified `byHandler`:
   the handler first refuses a call that could never run (`CheckChannelLevel`), then answers
   `permission_missing` without `ai_settings:update`, then calls `SetChannelLevel(mayRaise=true)`. The
   store keeps `mayRaise=false` for other callers, which refuses, under the slot rows' lock, a change that raises the configured level of any scope it
   reaches (removing a scope's row raises it when what it follows is higher) or loosens intake's
   options (a lower threshold, a source turned on, other instructions).
   The level lives here, not in `channels.settings`, because `PATCH /channels/{id}` needs only
   `channels:update`.
5. **A new consent takes back what ran by itself.** When `SetSlot` records consent again (another
   provider or model, or the feature turned on again), the workspace's level starts over (triage
   `suggest`, others `off`) and `lowerChannelLevels` lowers every channel row a step (auto → suggest,
   drafts suggest → off) in the same transaction, with `reason: recipient_changed` in both histories.
   Another model of the same provider changes no consent and nothing else, intake included: its gate
   counts labels of any model (decided 2026-11-08; before, it lowered intake's `auto` with
   `model_changed`, which older histories still show). A call that could never run (a scope the channel lacks, intake
   on email) is refused before anything is saved (`CheckChannelLevel`).
   Deleting a provider sets the slot off; channel rows stay and read `workspace_off`. A restore lowers
   both the same way.
6. **Two histories.** A change writes `ai_settings_events(channel_level_changed)` and
   `channel_events(ai_changed)`; the channel's history shows only which feature.
7. **Source consents.** `ai_source_consents` holds an admin's consent per class of extra context
   (`images`, `contact_profile`, `external:<name>`); giving and taking one back both need
   `ai_settings:update`.

## Backtests

Migrations `20261129100000-ai-backtests`, `20261129101000-ai-backtest-sorting` and
`20261129102000-ai-backtest-groups`,
`server/internal/ai/backtest*.go`, issue #99.

1. **One call at a time per run, as a chain.** Starting a run writes its rows and queues the first
   row's draft. A draft's `Record` writes the row and queues its grade in the same transaction; a grade's
   `Record` scores the row and queues the next row's draft, or ends the run. A task that fails or is
   cancelled moves the run on from `Worker.finish`, after it changed the task (`backtestTaskEnded`): the
   row fails with the code, and a code no later call would escape (`ai_allowance_reached`, a key or a
   model refused, `provider_gone`, `workspace_locked`) ends the run `failed`. `release`, `retry` and a
   lost claim never move it. So a run never has two calls out, and at most one run lives per workspace
   (a partial unique index, and the start holds the workspace's advisory lock).
2. **Last in the queue.** The claim orders backtest tasks after people's and automatic ones. They are
   not automatic (no row of `ai_automatic_limits` or `draft_per_day`): the run bounds itself (its
   sample, and it stops `over_estimate` once it spent 1.2 times its confirmed estimate). A run is
   `queued` until its first call starts, then `running`.
3. **Its own models.** A run copies the drafts' and the judge's source, provider and model; the worker
   binds them (`resolveBacktest`), not `ai_slots`, so a slot turned off mid-run does not stop it, and a
   provider deleted mid-run (`ON DELETE SET NULL`) stops it `provider_gone`. Confirming is the consent:
   an `ai_settings_events` row `backtest_confirmed` names the recipients.
4. **The run after an import (#99 Q1, Q1b).** `importjobs.WorkerOptions.AfterReport` hands the workspace
   to `StartBacktestAfterImport` once the reconcile report committed. It starts only while the draft slot
   is on and active on the server's provider, whose allowance bounds what it spends; on the workspace's
   own key, which bills it, nothing starts and `GET /api/v1/ai/backtests` answers `first_run`
   (`own_key`, `drafts_off` or `allowance_short`) so the report offers the estimate and one Confirm.
5. **Nothing written later is read.** T is the first `outgoing` message without `notice_kind` and not
   detached; the sample is resolved or closed conversations with a customer message before T, newest T
   first. The draft reuses the draft engine (`loadDraftThreadAndSources`, `writeDraft`) with T as the
   cutoff of the thread and of retrieval (`docs/internals/ai-retrieval.md`, point 5);
   `TestBacktestDraftNeverSeesMessagesAfterTheReplayedReply` plants canaries after T in the thread, in a
   past conversation, in a note and in an article. The judge alone reads the agent's real reply.
6. **The real reply is never copied.** A row names it (`reply_message_id`) and reads it; a row goes with
   its conversation (an import undone), and the report counts what left (`counts.removed`). Draft text
   and reasons are erased 90 days after the run ended; scores stay.
7. **One source of counts.** `BacktestCounts` (sampled, drafted, scored, failed, pending, removed) is what
   the report, the Results card and the email count from; the email's sentences
   (`BacktestStopSentence`, `backtest_email.go`) are the report's (`backtest-entry-messages.ts`), held equal
   by `TestTheEmailSaysTheSameCountsAsTheReport`. A run replayed `drafted + failed`; what its numbers
   count is `scored`, and none scored has no number.
8. **A run left without a task fails `interrupted`.** The restore script drops `ai_tasks`, and an undo
   takes a conversation's tasks: the sweep ends a live run with no queued or running task (a run is
   never resumed by itself, which would spend again unasked).
9. **Cancel is a PATCH, the estimate a GET.** The start takes an Idempotency-Key and the confirm carries
   the estimate it shows (409 `backtest_estimate_changed` when it differs now); stopping is
   `PATCH {state: cancelled}` and records who stopped it.
10. **The email** is claimed once per run (`email_sent_at`) by the worker's tick, to the person who
   confirmed it (for the run after an import, who ran the import), with totals only, times in their zone.
   A run cancelled before it started sends none.
11. **What the AI auto-answer gate reads (#281) stays.** The gate counts a row as a candidate from
   `ai_backtest_runs` (`draft_source`, `draft_provider_id`, `draft_model`, `knowledge`, `state`,
   `finished_at`), `ai_backtest_rows` (`score`, `reply_needed`, `has_missing_info`, `warning_count`) and
   `ai_backtest_sources.kb_article_id`. The sweep never erases those columns: `has_missing_info` and
   `warning_count` are written with the draft beside the texts they summarize, and `has_missing_info` is
   NULL until a row is drafted (not false), so a row never drafted is never counted.
   `TestABacktestRowKeepsWhatMadeItACandidateAfterItsTextIsErased`. The candidate rule itself is #281's.
12. **Time and cost per draft are the draft call's own.** `draft_latency_ms`, `draft_cost_micro_usd` and
   `draft_provider_cost` sum every usage row of the draft task (a retry after a provider error included)
   and are written with the draft; `seconds_per_draft` is their average, never the run's time over its
   rows, which holds the grades and the queue (`TestSecondsPerDraftIsTheDraftCallAloneNotTheGradeOrTheQueue`).
13. **The allowance pays the score first (#99 Q4).** At least min(20, sample) replays, the sorting cut to
   leave room for them; then more replays; then the sorting. Short even with no sorting: `allowance_short`
   in the estimate, 402 on start, and the run after an import is skipped with a log line. With fewer than
   20 replies the floor is one sort, and the sorting is cut to what is left.
14. **The sorting pass comes first and reads only the first message.** `ai_backtest_sorted` holds the
   latest `sort_size` conversations (every status but spam, with a customer message), the type the team
   set (`origin->>'type'`) and the types offered (`sort_types`, copied at start, at most 50, only this
   workspace's). One `backtest_sort` task each, on the draft model, before the first draft; it reads the
   subject and the first customer message only, so no cutoff applies. A run with too few replies keeps
   `sample_size` 0, sorts, then ends `not_enough_replies`. Trap: a conversation is usually both sorted and
   replayed, so anything keyed by (run, conversation) must also read the task's `kind`
   (`backtestTaskEnded`): a failed sort never fails the reply row
   (`TestASortThatFailsLeavesItsConversationsReplyToBeScored`). `counts.sort_pending` above 0 on a
   stopped run is "stopped while sorting".
15. **By ticket type.** The report's `by_type` scores the replays per `origin->>'type'` (the sorting's
   label source), so a workspace with few tags still has groups.
16. **A comparison is a group of runs, one model each.** `group_id` joins them, `group_position` orders
   them; the first runs (and sorts), the others are `waiting`: live (a start is refused) but holding no
   task, so the one-live-run index (queued or running) still holds. Each run keeps one draft model, so the
   auto-answer gate (#281) reads it as before. Every run copies the first's rows (same conversation, reply,
   replay_at) and the judge is the same; `sorting_run_id` points at the run whose sorting it shows. A run
   that ends by itself moves the next waiting one to queued in the same transaction (`startWaitingAfter`);
   a stop cancels the waiting ones; deleting the live one starts the next; the sweep fails `interrupted` a
   waiting run with nothing live before it. The email is claimed for the whole group once none of it is
   live, and sent for its first run that ended by itself, listing every model. Starting holds the
   workspace's advisory lock, so two starts at once leave one group. Each run's `estimate_micro_usd` is its
   share (its drafts, their grades, the sorting for the first), so `over_estimate` stays per run.
17. **A run again is a new group with `sample_of_run_id`.** It copies the earlier run's rows still there,
   its judge, and shows its sorting (no new sort); knowledge defaults to `current`. `before` counts the
   earlier run's scored rows only on the conversations scored in both, so both sides share one
   denominator; deleting the earlier run sets `sample_of_run_id` NULL and drops `before`. A `sample_of`
   of another workspace is the same 404 as one that never existed.

## Procedures

Migration `20261229100000-ai-procedures`, `server/internal/ai/procedure*.go`, issue #825. A team's
instructions for one kind of request: versioned text like a saved reply, plus the lookup tools a draft
under it may use.

- **The pick is its own call, with no tools** (`procedurePickRequest`): names and "use when" of the live
  procedures in the system turn, the customer's thread as data, an answer limited by schema to `p1…` or
  `none`. It is written on the draft before the call that may look something up, and a retried attempt
  keeps it, so nothing a customer or another system says later moves a draft to other tools.
- **A pick that does not work out is `failed`, not `none`:** the draft is still written, looks nothing
  up and is never sent by AI. A retryable provider error retries the task first; after 10 s
  (`pickTimeout`) or a refusal it is `failed`.
- **No live procedure, no change:** no pick, and the draft request is byte-identical to one from before.
- **Tools.** Under a procedure the session offers only `allowed tools ∩ the version's tools`, and each
  call is checked again that this version is still the live one (turning it off holds for a running
  draft). Once any procedure is live, a draft that follows none (`none`, `failed`, or asked for none)
  looks nothing up.
- **Never sent by AI.** `procedure_version IS NOT NULL` or `procedure_pick='failed'` excludes the draft
  (`autoanswer`), stops a held send, and keeps it out of an article's count. `none` follows #281 as
  before: the owner's decision, or a team with one procedure would lose auto-answer everywhere.
- **What AI reads is the live version, not the newest.** Turning on or off adds no version. A restore
  from the trash or of a version comes back not live, as does a restored workspace backup.
- **The procedure's text is a source for warnings:** an address or link it names was not made up. It is
  escaped into the system turn, before Colliedesk's rules that win over it.
- **Numbers are read from `ai_drafts`, 30 days back**, not kept: there is no counter to drift.
- **The trash is purged by the AI worker's sweep** after 30 days; drafts keep `procedure_name`.
- **A try (`purpose='procedures'`)** picks then drafts under the newest version of the chosen
  procedures and calls no lookup server: other systems show today's data, not that day's. It needs 20
  answered conversations and sorts nothing. A plain backtest snapshots the live procedures when it
  starts (`ai_backtest_runs.procedures`); the auto-answer check uses none, so it measures what AI may
  send.

### Suggested from history

Migration `20261230100000-ai-procedure-suggestions`, `ai/procedure_suggest.go`. One run: a grouping
call over the newest 200 solved conversations (subject and first 300 characters asked, masked), then
one write per kind of at least 5 conversations, at most 8, reading up to 8 of them from
`ai_retrieval_docs`.

- **Nothing it writes can act by itself.** A suggestion is never live and carries `tools: []`; the
  answer's schema has neither field. Customer text can steer the words, not what they may do, so the
  safety is a person reading it: `confirm_live` once (`confirmed_at`), `warnings` for addresses, links
  and numbers (none is vouched for), and MCP gives the text under `untrusted_customer_content` until
  confirmed.
- **Writes are chained**, one queued at a time, so a stop costs at most the call in flight; a run's
  cost is read from its calls, so that one is counted.
- **Lock order: task, then procedures or run**, as the worker records an answer. A stop and an undone
  import cancel the tasks first, and again once they hold the other lock (the answer they waited for
  may have queued the next write); the other order is a deadlock.
- **Asking again makes no copy.** The grouping call gets the procedures outside the trash (name and
  use_when, in the user turn as data: a suggestion's words came from customers) as not to be repeated, but the code is what holds: a kind with one of their names (any
  case) is dropped before its write, and a write that comes back under a taken name is not kept
  (`covered`, not counted in `kinds_found`). No name gets a number. No kind left ends the run
  `finished` with nothing, not failed.
- **A trial leaves out source conversations** (`candidatesFor`, purpose `procedures`): a procedure
  graded on what it was written from scores high for no reason.
- **Automatic once per workspace**, after an import, on the server's provider within the allowance
  (`firstRunReason`, like the first backtest), less what backtests that have not ended are still to
  spend by their estimates. Any earlier run, also a failed one, stops it; `too_few` sent nothing and
  does not.
- **Undo import** trashes a suggestion with more than half of its sources in that import when it is at
  version 1 and never confirmed; it runs before the conversations are deleted, as that cascades the
  sources away.
- **The kinds are model text from history**: erased 90 days after the run ended.

## Lookups

A reply draft may read from the MCP servers its workspace added (`internal/lookup`, `ai/lookups.go`).
Customer text reaches the model in the same request as the tools, so nothing here relies on the model
behaving:

- **Read-only twice.** A tool needs the server's `readOnlyHint` and an admin's tick. The hint alone is
  the other system's word.
- **Fingerprint.** The tick holds the SHA-256 of name, description, input schema and `readOnlyHint`.
  Before the first call of an attempt the server is listed again; a tool that differs is not called and
  is turned off for the workspace. The description is in it because the model reads it. Each call is
  checked again, as it is reserved, against what the admin allows now, so turning a server or tool off
  holds for a draft already running.
- **The customer is Colliedesk's to name.** `customer_argument` is taken out of the schema the model
  sees and filled with the contact's email. In what the model chose, any `@domain` that is not part of
  the contact's whole address refuses the call, so quoting or spacing the local part hides nothing. A tool without it is allowed only as `any_customer`, and says so under the draft.
- **Limits over all attempts of a draft**, counted from `ai_lookup_calls`: 3 rounds a writing, 5 sent
  calls, 10 s a call, 20 s together, the turns that may call a tool within 45 s of the task, and
  `lookup_per_day` for the workspace (a row is written under an advisory lock before anything is sent).
  A retried task answers a repeated question from the log instead of asking again. No cache otherwise:
  an answer is about one moment.
- **A deploy stopping a lookup.** When the task's context is cancelled, nothing is recorded then about
  the call or the list: the task is released and asks again, and a call already sent stays `started`,
  counting toward the 5. The sweep closes it as `timeout` once it is a lease and two minutes old, so it
  does count in `failed_30d` and reads as no answer in time; a task that runs again only after that
  reads this `timeout` and does not ask again.
- **An open call shows only for the try that asked it.** While a draft is written its lookups are listed
  as they are made, several at once when the model asks several. `ai_lookup_calls.claim_token` is the
  task's claim when the call was asked: a call a stopped server left open names an older claim, so it is
  not shown as running. A server that is killed keeps its claim until the lease ends, and its open call
  shows until then.
- **No transaction is open** while a server or the provider is asked.
- **Failure writes the draft anyway.** A provider that refuses the tools (bad request, unknown model)
  gets the request a workspace without lookups sends, and is not offered that tool set again for an
  hour (in memory, per workspace, key, provider, model and tool set).
- **No `fallbacks` with tools:** nothing shows that a `fallback` block sent back beside a `tool_use` is
  accepted. The assistant turn goes back as the provider wrote it, so thinking and its signature are
  unchanged, and the output schema stays on every turn.
- **No prompt caching for the loop:** writing the cache costs 1.25 times on every draft that has tools
  and pays only when enough drafts really look something up. Measure it from the usage's `cache_*`
  tokens and call counts before adding a breakpoint.
- **Without an allowed tool the request is byte-identical** to one from before lookups.
- **A [procedure](#procedures) narrows the tools**, never widens them.
- **A looked-up draft** (`ai_drafts.looked_up`, set when any tool call was recorded) is never sent by
  AI and never counts toward an article's gate: the other system's text can ask for anything.
- **Nothing is looked up** for a sandbox, a backtest, or a live chat still going with a visitor who has
  not proven the address (they would read the answer at once).
- **The credential** is sealed (`tokenseal`, context `ai-lookup-server:<workspace>:<id>`), opened only
  to build the request and set only on requests to the saved host; netguard dials, no redirect is
  followed, a response is cut at 1 MB, and the SDK's errors, which can quote the address and body, are
  reduced to a code at once. An answer that echoes the credential has it hidden before it is stored.
- **The lookup's context carries only its deadline.** The MCP SDK reads values from a context, so a
  call made while serving an MCP tool would send the caller's protocol version to the other server.

Not used: the provider's own MCP connector (the credential would leave Colliedesk and the calls could
not be checked), resources, prompts, sampling, elicitation and roots.

## Prompt injection: what is stopped and what is accepted

Customer text can ask a model anything, and wrapping it as data only lowers the odds that the model obeys.
So nothing a model writes acts outside its feature's own narrow answer, and each answer is checked:

- A message's following lines are indented in a draft's thread and in a past conversation
  (`store.IndentFollowingLines`): a customer cannot start a line `Agent:` or `Reply:` and pass their words
  as the team's.
- A draft lists the links that neither the conversation nor a knowledge base article it was given holds
  (warning `link`). A past conversation never vouches for a link: another customer wrote it.
- Intake never sets a group card aside by itself while another customer wrote in what AI read
  (`other_customers`): their words could ask for it.
- The help chat escapes its closing tags in any case and spacing (`tagSafe`), and its answers pass the
  contact and link filter.
- Autofix: an agent token sends only the text the preview built (`fix_text_edited`); Cursor gets a fixed
  opening and the title in `<customer-subject>` (`autofix.AgentPrompt`).

- A lookup's answer reaches the model as data in `<lookup_result>` with its closing tags escaped, and
  the draft it helped write is read by a person ([Lookups](#lookups)).
- A customer cannot pick the tools: the [procedure](#procedures) is chosen in a call with no tools, only
  among the team's live ones, and a draft written under it is read by a person.

Accepted: a tool allowed as `any_customer` can be talked into another customer's data by an order number
in a message (the draft says so and a person sends it), and one server's answer can reach another's
input; a message can talk the pick into another live procedure, or into none (a person reads the draft;
under `none` the rules of #281 still hold); triage applied by itself may be talked into another priority, tag or assignee of the
workspace's own (the admin chose the parts, and Undo takes them back); text inside an image intake sends;
what a Cursor agent can reach while it runs is set in Cursor, not here.

## Testing

`aiprovider.Fake` records every `Request` and answers from a script, without a network. Feature tests
use it to assert what left Colliedesk, for example that no prompt built for workspace A holds a canary
string from workspace B.
