# Freshdesk import: decisions and traps

Code: `server/internal/freshdesk`. CLI: `server/cmd/collie/import.go` and `undo.go`. Written
from the public Freshdesk API v2 documentation (developers.freshdesk.com/api) only.

## Traps in the Freshdesk API

| Trap | What we do |
|---|---|
| List All Tickets returns only tickets created in the last 30 days unless `updated_since` is set | Always send `updated_since` (default 1970-01-01T00:00:00Z) with `order_by=updated_at&order_type=asc` |
| The list stops after 300 pages (30,000 tickets) | When the cap is hit, start a new window at the last `updated_at` seen and skip ids already seen. If a whole window shares one `updated_at`, the run stops with an error instead of skipping tickets |
| Archived tickets (closed and inactive for 120 days) are not in the list, have no list endpoint, and can have ids above the newest listed ticket | See "Completeness" below |
| Trash and spam are excluded from the list | Not imported. Reported by id |
| Filter (search) endpoints exclude archived tickets and deleted contacts, and return `total` | Used as an independent cross-check, not as a source of items |
| `include=conversations` returns at most 10 conversations | Use `GET /tickets/{id}/conversations` with paging |
| `attachment_url` is a short-lived pre-signed link | Download as soon as the parent is read. A 400/403/410 from the file host counts as expired: re-read the ticket once for a fresh URL and retry |
| Attachment size is `size` in most examples, `file_size` in one | Read both |
| Rate limit: `X-Ratelimit-Remaining`, 429 with `Retry-After` | Remaining `0` pauses the next request one minute. 429 waits `Retry-After` (60 s if absent). 5xx and network errors retry four times with 2–16 s backoff |
| Conversation `source`: 0 reply, 2 note, 8 forwarded email | A forward (`source` 8, not incoming) went to a third party and a public note (`source` 2, not private) was not an email to the customer: both become Colliedesk notes. `origin.kind` keeps the Freshdesk meaning |
| Time entries of archived tickets: no documented endpoint | Warning per ticket; listed under "not imported" |
| View Account (`/api/v2/account`) gives `account_id` | Required. The ledger is keyed by it |
| `include=stats` (List All Tickets, +2 credits per page) documents only `closed_at`, `resolved_at`, `first_responded_at`; no reopen history; the archived view has none | Asked on every list page and kept in `conversations.origin.stats` for the results baseline (`docs/internals/results.md`). Nothing else is read from stats |

## Completeness (never OK from our own listing)

The report may say OK only when the expected totals come from a source other than the list
endpoints the importer reads:

1. **Tickets: per-id walk.** Ticket ids are sequential. Every id from 1 to the highest known id
   (listed, in the ledger, or `--last-ticket-id`) that the list did not return is looked up:
   `/tickets/archived/{id}`, then `/tickets/{id}`. Each id becomes listed, archived, trashed, spam,
   absent, or failed. Probing continues above that bound until 200 ids in a row are absent. Absent
   ids below the highest existing id are stored as `skipped/absent` with `archive_checked`; trailing
   absent ids are not, because Freshdesk may give them to new tickets. While the archive endpoint is
   refused, no absent verdict is stored (the id may be archived); an absent verdict without
   `archive_checked` is probed again. Four lookups run at a time.
2. **Cross-check:** `search/tickets?query="created_at:>'2000-01-01'"` must not report more
   non-archived tickets than were found (listed + unchanged + trashed + spam); contacts
   `active:true` + `active:false` must not exceed the contact list.
3. A refused archive endpoint (HTTP 403) or an unreadable total makes the report **UNVERIFIED**
   (non-zero exit). Any other probe error fails only that id. The report states the method.
4. While the archive endpoint is refused, ids below the highest existing id that answer 404 are
   `Tickets.UnresolvedIDs` (JSON `unresolved_ids`), not `AbsentIDs`. The CLI prints them after the
   report paths. They stay unresolved on purpose: weakening this would hide a possibly archived ticket.

## Operator feedback

`Options.Progress` (stderr in the CLI) gets `progress: ...` lines: phase starts, counters at most
every `ProgressInterval` (30 s), and each rate-limit wait. Stdout keeps its fixed summary.
`Report.RateLimit` counts `X-Ratelimit-Remaining: 0` pauses, HTTP 429 responses and the seconds
waited (requested durations, not measured time). 5xx backoff is not counted.

## Decisions

- **The ledger is the source of idempotency.** `import_items` maps `(workspace, source, entity,
  Freshdesk id)` to a Colliedesk id; `source` is `freshdesk:account:<account_id>`, so renaming the
  Freshdesk subdomain does not import again. Each row is written in the same transaction as the
  row it describes. A ticket's row is `failed` ("incomplete") from the moment its conversation is
  created until every child succeeded, so an interruption at any point resumes correctly.
- **One run at a time per workspace.** `pg_try_advisory_lock` on the workspace, held for the whole
  import or undo on a dedicated connection. A second import (any source) or an undo fails fast with
  `ErrImportRunning`. Per-workspace, not per-source: imports share content-addressed files, so an
  undo deleting unreferenced files must not overlap another import.
- **Merged contacts survive undo.** A contact the import created is deleted by undo only while it has
  no conversations and is not merged into another contact. A merged one has no conversations of its own,
  but deleting it would drop the merge record and let mail from its address recreate the duplicate.
  The import maps a Freshdesk contact whose address is merged to the kept contact.
- **Re-run rule.** A ticket is skipped when its ledger row is `done` and the listed `updated_at` is
  not newer. A newer ticket is processed again: new children are added, existing ones are skipped
  by id, and subject, status, priority, assignee, `origin` and `updated_at` are overwritten. Tags
  are only added. `ticketMeta` keeps source counts so a skipped ticket still counts in the report.
- **A partial import is FAILED.** Any failed ledger row, any count where Colliedesk holds fewer
  items than Freshdesk, a byte total that differs, or a stored file (attachment or inline image) whose SHA-256 no longer matches, or an inline image that could not be brought over.
- **Stored files are re-verified every run.** A missing or changed file turns its attachment and
  ticket back to `failed`; the next run downloads it into the same attachment row.
- **Downloads are bounded.** `Put` takes the expected size and rejects any other length before the
  rename; a `Content-Length` that disagrees fails before reading. The directory is fsynced after
  the rename. Stale temp files (older than 24 h) are removed at startup. The run stops when less
  than 256 MiB would stay free.
- **Egress.** The API key goes only over HTTPS to the account host; next-page links and API
  redirects off that host are refused. Downloads follow at most five HTTPS redirects. The dialer
  refuses loopback, private, link-local, CGNAT and unspecified addresses, so a URL or redirect
  cannot reach the host's network or a metadata service. Error messages strip query strings.
- **Timeouts.** API calls: 60 s per request. Downloads: 60 s to the response header, then an idle
  deadline of 2 minutes without bytes; large files are not limited by total time.
- **Timestamps.** Freshdesk returns UTC; conversations, messages, contacts and time entries keep
  the Freshdesk times. Message inserts never move the conversation's `updated_at`.
- **Bodies.** `body_text` becomes the Markdown body. The original HTML is stored in
  `messages.body_html` and returned by the API; the UI shows it only in an `iframe sandbox=""` whose
  CSP is `default-src 'none'` (no scripts, no network, so no tracking pixels either).
- **Inline images** (ledger entity `inline_image`). An `<img src>` in a message HTML that Freshdesk
  hosts is downloaded, stored through `attachments.Storage` (SHA-256, content-addressed) as an
  `attachments` row on the message, and the stored `body_html` gets a `data:` URI in its place.
  Why `data:`: the locked frame is `sandbox=""` with `img-src data:` and no network, so a URL to our
  API would not load there (no origin, no session cookie), and relaxing the CSP would let every
  stored original load remote content. It is the email channel's representation (`email.inlineImages`,
  `email.md`). The attachment row is the stored copy: it gives the file a SHA-256, re-verification,
  the storage cap and undo for free, and shows in the message's file list. It is not counted in
  `Attachments`, which compare with Freshdesk's own attachment totals.
  - *Hosts.* Exact patterns only (`inline-image-hosts.go`): the importing account's host
    (case-insensitive), the attachment gateways `attachment.freshdesk.com`, `euc-attachment.freshdesk.com`
    and `indattachment.freshdesk.com`, and Freshdesk's public buckets `cdn.freshdesk.com` and
    `assets.freshdesk.com` (path style `s3[.-]<region>.amazonaws.com/<bucket>/...` or virtual host
    `<bucket>.s3[.-]<region>.amazonaws.com`). Seen on hclabs.freshdesk.com (18/10): the gateway
    answers 302 to `<tenant>.freshdesk.com`, which answers 302 to `<tenant>.attachments<N>.freshdesk.com`
    (image/png or image/jpeg); old content sits in `s3.amazonaws.com/assets.freshdesk.com/...`. Those
    redirect hops are allowed by a second predicate (`allowedRedirectURL`: any tenant or tenant CDN host)
    that applies to hops only, never to the address written in a message. A tenant portal of another Freshdesk account, a
    bucket anyone can name, and a custom support domain are not fetched: a URL that names Freshdesk
    but is not fetched raises `inline_images_not_rehosted` for its ticket (no silent skip). `http://`
    links of an allowed host are upgraded to https. The same predicate runs on every redirect hop of
    the download (a context-carried guard on the files client), so a redirect off the list fails with
    "redirect refused". The dialer guard of "Egress" still applies; the API key goes only to the
    account host. Unverified against a live account: whether the account host's
    `/helpdesk/attachments/<id>` accepts the API key and which hosts it redirects to.
  - *Type.* The stored media type never comes from the response header. The bytes are sniffed
    (`http.DetectContentType`) and must be PNG, JPEG, GIF or WebP; the declared type must agree or be
    `application/octet-stream`. SVG and anything else fails. The `data:` URI is built from that fixed
    type and HTML-escaped; header text echoed in an error is reduced to a safe character set.
  - *Id.* `<entity>:<message source id>:<hash of host + path + query without signing parameters>`.
    Pre-signed URLs change on every read, so the signature, expiry and `X-Amz-*` parameters are not
    part of the hash. The same image twice in one message is one item.
  - *Atomic.* All images of one message are stored first, then their attachment rows, ledger rows
    and one `body_html` rewrite commit in one transaction, so a resumed run never double-stores and
    never leaves HTML and ledger disagreeing. Only `<img src>` values (not `data-src`) equal to an
    image are rewritten; text that happens to hold the URL is not.
  - *Limits.* 5 MiB per image, and 5 MiB of embedded `data:` images per message, the email channel's
    budget (`email/files.go`); the bytes already stored for the message count, so a resumed run keeps
    the total. An image over the message budget is still stored and `done` (the bytes are kept) but
    its link stays in the HTML, with warning `inline_image_not_embedded` for the ticket. A too large
    image, a non-image, 404, expired link, refused redirect or 5xx makes that image `failed`.
    `body_html` is returned with every timeline message, so the budget also bounds that payload.
  - *A failed image makes the report FAILED.* The image is lost the day the account closes; the
    report must not say OK. The ticket stays `failed`, the next run reads it again and retries the
    image. The HTML keeps the original link. This covers every transient or fixable cause: 5xx,
    timeout, an expired link (400/403), a refused redirect, a wrong or hostile type, an image over 5 MiB.
  - *An image Freshdesk no longer has is not a failure (owner decision 18/10).* HTTP 404, or 410
    (`errGone`, which also matches `errURLExpired` so attachments still refresh), from an allowed host
    cannot be fixed by a rerun, and failing forever would stop the customer from ever seeing OK. The
    ledger row becomes `skipped` with the redacted error (no target). Reconcile lists it under
    `inline_images.gone_images` and in the Markdown section "Images already gone in Freshdesk (not
    recoverable)" (ticket + message), subtracts it from the expected count (`Recoverable()`), and
    leaves the status alone. The link stays in the HTML. The ticket finishes `done`, so a rerun skips
    it and does not ask again; if the ticket's `updated_at` moves, the ticket is read again and the
    skipped image is retried once (it is not `done`), which recovers a file that came back. Undo drops
    the row with the rest.
  - *Counts.* `ticketMeta.inline_images` is the number of distinct hosted images per ticket
    (`Report.InlineImages.Source`). Freshdesk reports no size, so there is no source byte total;
    `ImportedBytes` and the SHA-256 re-verification (`verifyAttachments`) cover the stored files.
  - *Storage cap.* The sizing pass counts each image not yet `done` by its announced Content-Length
    (it reads the body only when none is announced), so bytes count before any write and images are
    not downloaded twice. An image the sizing cannot read counts 0 and fails later in the real run.
    The cap and the workspace counter measure stored objects. The base64 copy in `body_html` (about
    4/3 of the embedded bytes, at most 5 MiB of images per message) lives in the database like message
    text and is not counted; counting it in the sizing only would refuse imports the counter would
    accept.
  - *Undo.* The attachment rows go with their messages; the files go with the orphan sweep.
- **People.** Agents match Colliedesk agents by email in the same workspace; `author_name` is
  always stored. Contacts reuse a contact with the same email in the same workspace. A contact
  without email gets `freshdesk-contact-<id>@import.invalid` (RFC 2606). Companies become
  `contacts.organization`; companies without contacts are reported.
- **Undo** (`collie import undo`) deletes the conversations an import created and the contacts
  and tags it created (`meta.created`) that nothing else uses, then stored files no longer
  referenced. Conversations with a message not written by the import are kept with their ledger
  rows, so a later import does not duplicate them.
- **Canned responses** become `saved_replies` (ledger entity `saved_reply`, source id = canned response
  id). Title is `<folder> / <title>` (the folder name keeps the origin visible; there is no folder
  column). Text is Freshdesk's plain `content`, else `content_html` through `email.HTMLToText`.
  `{{ticket.requester.name}}`, `{{ticket.from_name}}` and `{{ticket.agent.name}}` map to the two
  Colliedesk variables; other placeholders stay and are reported by name. A ledger-`done` reply is never
  rewritten or recreated, so an agent's edit or deletion survives a rerun. Files on a canned response
  are not imported (saved replies carry none) and are listed. Personal folders are listed by response id and skipped unless `Options.IncludePersonalCannedResponses` (CLI `--include-personal-canned-responses`). HTML fallback keeps `<a href>` as `text (url)` and warns when an `<img>` is dropped. A folder list that fails for a reason other than 403/404 is a `saved_reply_folder` failure with id `all`; tickets still import. Verification compares the sum of folder
  `responses_count` with the responses listed; a refused or missing endpoint (403 or 404: a plan without
  canned responses) is only a note (`not_available`) and never makes the run `UNVERIFIED`; an
  unreadable folder is a `saved_reply_folder` failure that the next successful read clears. Undo
  deletes imported replies whose `updated_at` equals `created_at` and keeps (with their ledger rows)
  the ones an agent edited.
- **Trial extension.** On Colliedesk Cloud, a real (not dry) run that leaves at least one ticket `done`
  in the ledger moves `workspaces.trial_ends_at` forward by 16 days (14 + 16 = 30 days from the trial
  start) and sets `trial_extended_at`, once. The update is one statement guarded by
  `trial_extended_at IS NULL AND trial_ends_at > now`, so a repeat or resumed run, or a run after the
  trial ended, changes nothing and an import never unlocks a workspace. Undo does not revoke it. The
  report prints `trial: extended to <UTC>` on Cloud only (`Options.Cloud`, set when billing is configured);
  self-hosted installs write the column and say nothing. If the extension fails, the report of the
  finished import is kept, says `trial: extension failed`, and the same import run again retries it.
- **Downloads are never rendered inline.** `GET /api/v1/attachments/{id}` answers
  `application/octet-stream`, `Content-Disposition: attachment` (RFC 5987 `filename*`) and
  `nosniff`, and refuses a row whose storage key belongs to another workspace.
- **Ticket stats are frozen at the results anchor.** Each ticket's `stats` are kept in
  `origin.stats` with its status at that moment (`origin.stats.status`): Freshdesk does not document
  whether `resolved_at` is cleared on a reopen, so the baseline counts a resolve time only while the
  ticket was still resolved or closed. Until the account's first full run has finished
  (`results_state.baseline_anchor_at`, set by `run.finish` through `results.MarkImportFinished`), a run
  replaces them with the newest it reads, so an interrupted first import resumed later does not keep
  stale ones. After it, the re-run `UPDATE` keeps them (`origin = $new || {stats: old}`) and a ticket
  the run skips as unchanged gets them only when it has none (an import that predates them), in
  batches of 500, without touching `updated_at`: a later value is newer Freshdesk work (a reopen and
  resolve after the move), which must not shift the baseline. Undo of that import forgets the anchor
  (`results.MarkImportUndone`), and the next full run to finish becomes the baseline.

## In-app import (#97): importer hooks

The in-app import runs this importer in a background job of `collie serve`. The importer gained
options for it; with their zero values the CLI behaves as before.

- **`Mode: ModeRecent`** imports the tickets the list returns for `Since`, newest updated first, and
  nothing account-wide: no knowledge base, no contact or saved-reply list, no id probe, no totals.
  Its report is `INTERIM` (`interim: true`), never OK, or FAILED when an item failed. The job then runs `ModeFull`, the same run as
  the CLI, which skips the recent tickets by the re-run rule and alone can report OK. The probe is
  left out on purpose: it imports every ticket the list does not return (`ticket_not_listed`), so a
  first `Run` with `Since` imports the whole account and the recent tickets come last. The list is
  still read oldest first (the 300-page window needs it) and the slice is sorted in memory.
  Contacts and saved replies are left out because they are written before the slice is sized.
- **Capped plans in `ModeRecent`** size only the slice (`sizeRefs`) before its first write. The full
  run sizes everything left with `guardStorage` before its own first write. When that does not fit,
  the slice stays imported, the job ends FAILED with `storage_cap` and offers undo: a deliberate
  exception to "nothing is imported" that the owner accepted, so recent tickets do not wait for hours
  of sizing. The CLI never runs `ModeRecent`.
- **`ReserveRateLimit`** makes the run pause once `X-Ratelimit-Remaining` is at most
  max(10, 20 % of `X-Ratelimit-Total`), capped at half the limit, instead of at 0. The limit is per
  Freshdesk account and shared with the customer's own apps and webhooks; the in-app job runs for
  hours while the team still works in Freshdesk. Without a `X-Ratelimit-Total` header the reserve is 10.
- **`OnProgress`** receives every phase, counter and rate-limit wait with the API call count; the
  progress lines of the CLI are unchanged. The sizing run of a capped plan reports to the callback
  but writes no lines.
- **`Preview`** reads `/account`, the agents, the companies, the contact and ticket search totals,
  the newest listed ticket (with `updated_since=1970-01-01`, or the list answers only the last 30
  days), one archive lookup and the first page of canned responses and solution categories. It
  writes nothing. The ticket numbers are "at least": search leaves out archived tickets and archived
  tickets can have ids above the newest listed one. A 401 is `ErrKeyRejected`, a 403 on `/account` or
  `/agents` `ErrNeedsAdminKey`.
- **A refused key or a plan without API calls ends the run.** A 401 (`ErrKeyRejected`) or any
  answer with `X-Ratelimit-Total: 0` (`ErrPlanNoAPI`) stops the run at once instead of failing every
  item or waiting for a limit that never returns; what was imported stays (undo removes it). The
  Freshdesk Free plan has 0 API calls a minute (support article 225439); a Free account can start a
  14-day trial of a higher plan (support article 50000010099) and import during it, and when that
  trial ends mid-import the key stops working this way. Before this, the CLI recorded each ticket of
  a revoked key as a failure and went on.
- **Author ids.** Messages keep the Freshdesk agent who wrote them (`origin.author_external_id`)
  and conversations the agent they were assigned to (`origin.responder_external_id`), so a Freshdesk
  agent can be linked to a Colliedesk agent after the import. Messages imported before this have no
  id; a re-run updates the conversation origin but not existing messages.

## In-app import (#97): the job

Code: `server/internal/importjobs`. A row of `import_jobs` is the durable state of one in-app import
(or undo); `collie serve` runs the worker. No HTTP handler talks to Freshdesk.

### States

| State | Meaning | Next |
|---|---|---|
| `previewing` | Waiting for a worker to read the account (`freshdesk.Preview`) | `previewed`, `failed` |
| `previewed` | Counts shown, nothing written; the key is kept one hour | `queued` (start), `discarded` (cancel, a new preview, or one hour) |
| `queued` | Started, waiting for a worker | `running`, `cancelled` |
| `running` | A worker holds the lease; `phase` is `recent`, `full` or `undo` | `finished`, `failed`, `cancelled`, `retry_wait`, `waiting_key` |
| `retry_wait` | Freshdesk unavailable, another import holds the lock, or failed items are retried; runs again at `next_run_at` | `running`, `failed`, `cancelled` |
| `waiting_key` | The key cannot be opened (server restarted without `MAILBOX_TOKEN_KEYS`, or its key left the ring) | `queued` (new key), `cancelled` |
| `syncing` | Kept in sync with Freshdesk (#98): waits for its next pass (`next_run_at`), key kept | `running` (phase `sync`), `queued` (switch), `waiting_key`, `sync_paused`, `finished` (stop) |
| `sync_paused` | Sync paused by a person or by the plan, or a switch that found something missing (phase `switch`); key kept | `syncing` (resume), `queued` (switch), `finished` (stop, accept_incomplete) |
| `finished` | The full pass returned a report (`status` OK, UNVERIFIED or FAILED), or an undo finished | |
| `failed` | The run stopped; `error_code` says why. Imported data stays | |
| `cancelled`, `discarded` | Stopped by a person; imported data stays | |

One job per workspace is `queued`, `running`, `retry_wait`, `waiting_key`, `syncing` or `sync_paused` (partial unique index):
a second start answers "an import is running". The worker also takes the importer's advisory lock,
so the CLI and a job never run together; a job that finds it taken waits in `retry_wait`.

The key is erased (`sealed_key` and the in-memory copy) in the same update that moves a job to
`finished`, `failed`, `cancelled`, `discarded` or `waiting_key`; a check constraint refuses a key on
any of them. An undo job holds no key.

### Error codes

| Code | Cause | State |
|---|---|---|
| `freshdesk_key_rejected` | Freshdesk answered 401 (`ErrKeyRejected`) | `failed` |
| `freshdesk_needs_admin_key` | 403 on the account or the agents (`ErrNeedsAdminKey`) | `failed` |
| `freshdesk_plan_no_api` | `X-Ratelimit-Total: 0` (`ErrPlanNoAPI`): the Free plan, or a trial of a higher plan that ended | `failed`, never retried |
| `freshdesk_unavailable` | 5xx, 429 or network after the client's retries (`ErrUnavailable`) | `retry_wait`, backoff 1, 2, 5, 10, then 30 minutes; `failed` after 24 hours without progress |
| `import_running_elsewhere` | Another import or undo (CLI) holds the lock | `retry_wait` 1 minute, same 24 hours |
| `retrying_failed_items` | The full pass reported FAILED; it runs again (twice at most, while failures go down) | `retry_wait` 1 minute |
| `storage_cap` | The full pass does not fit the plan's storage; the recent tickets stay | `failed` |
| `knowledge_base_limit` | The knowledge base passes a limit (`KnowledgeBaseLimitError`) | `failed` |
| `key_unavailable` | The key cannot be opened | `waiting_key` |
| `no_progress` | Found running after a crash five times without progress in between | `failed` |
| `end_failed` | The write that closes a run over Freshdesk was refused: the end of an import with its other writes (relinks, the `import_finished` milestone), the start of a sync, the check of a switch, the move from the recent to the full pass, the wait before failed items, or an undo's end (its people). Counted in `end_failures`, apart from the crash count: a rerun ticks progress for every ticket it skips, which clears `attempts_without_progress`. An undo has committed what it removed (and its ledger) before its end, so a rerun counted here only ends the job, with the report saved by the refused end | `retry_wait` 1, then 2 minutes; on the third in a row `failed` without those writes, keeping the run's report, or for a switch `sync_paused` (`switch_paused`) with its key and the report with its `status`. A recorded move to the full pass or wait for failed items sets the count back to 0 |
| `import_error` | Anything else: never retried, the message is kept | `failed` |

An end that writes only the job (a preview that failed, a stop, a failure with its own code) is never `end_failed`:
waiting would let a preview take the one-active slot, or, with an import active, leave it `previewing` to
run again for ever. When that write is refused, the end is written again with only the columns that end
a job (no imported-conversation count), keeping its state and code; the third `end_failed` falls back to
the same write. A write refused with its report is made once more without it (`withReport`). A job found with `cancel_requested_at` (its cancelled end did not commit) ends `cancelled`
without asking Freshdesk again.

`status` and `report` of a switch are one: the pause saves both, and when it is written
again without the report leaves both, so the page never heads a report with missing items "Import complete".

An undo removes everything and its ledger in one transaction before its job ends, and the fault that refuses
the end may refuse every other write of the job too. So nothing depends on a mark: an undo that finds no import
(`ErrNoImport`) has nothing left to remove, and ends `finished` with the usual end writes. Its report is the
newest one an earlier undo of the same import (`undo_of`) saved, or none. This covers a rerun, an undo given
up or cancelled in `retry_wait`, and an import that brought nothing in. What was imported in between is undone as
usual, with a report of its own. The command line's `import undo` still answers `ErrNoImport`.

A preview's own end (`previewed`, with the Freshdesk agents it read in `import_people`) is the one
end with other writes that does not wait: a `previewing` claim does not count toward `no_progress`, so a
refused write would keep the claim and read Freshdesk again each lease, for ever. It fails at once with
`end_failed` (`end_failures` 1), written with only the columns that end a job; the person asks again.

### Lease

The claim crosses workspaces (`PrivilegeImportJobClaim`) and returns only ids; everything else runs
in the job's workspace. A claim sets `claim_token` and a two-minute lease; the worker renews it every
30 seconds and reads `cancel_requested_at` then. Every write of a run presents the claim token; a
write that matches no row means another worker took the job, and the run stops. After a restart the
lease expires and the job runs its saved phase again; the ledger skips what is done. The recent
window ends at `started_at` minus `recent_days` (default 90; 0 skips the recent pass), so a rerun
reads the same window. The phase moves to `full`, with the interim report saved, before the full
pass starts.

A worker claims only the jobs it can open the key of: sealed with a key id of its ring, or held in its
memory. Without `MAILBOX_TOKEN_KEYS` the key stays in the memory of the process that received it and the
job is pinned to that process (`owner_instance`). A job nobody leased or saved for one lease (its process
is gone, or its key left every ring) is taken by any worker and moves to `waiting_key`. Replicas with
different rings therefore never take each other's jobs while those are alive. Cloud sets the ring; it is shared with Gmail grants, so rotate it by
putting a new key in front (`k2:new,k1:old`), never by replacing it.

### Notice to the admins

When an import ends on its own (`finished`, or `failed`), the worker mails the person who started it
and every active admin, one message each, from `noreply@MAIL_FROM_DOMAIN` like the retention notice
(`importjobs/notice.go`). A preview, a cancel and an undo send none. It is sent after the end is
committed, at most once: a crash in between, or a relay failure (logged), means no mail; the page and
the job always hold the result. Without SMTP the page alone says it. No telemetry event is added (#105).

### Freshdesk agents (import_people)

The preview records the agents of the account (`import_people`, keyed by workspace, ledger source and
Freshdesk agent id) and links the ones whose email matches an active agent. Redeeming an invite links
the unlinked ones with that email (`Service.LinkByEmail` in the redeem handler; a failure never stops a
sign-in). A person links or unlinks through the API. A changed link sets `relink_pending`, and
`relink_from` keeps the agent the rows are taken from until the worker applies it: in the person's
workspace, one transaction moves the replies (`origin.author_external_id`) and the tickets
(`origin.responder_external_id`) that this account's ledger wrote, from `relink_from` to nobody, then from
nobody to the linked agent. A ticket someone reassigned keeps its assignee; `author_name` and the
timestamps never change. The end of a full pass marks every link of the account pending again, for the
rows written while nobody matched. Messages imported before author ids existed are not relinked.

## Sync until the team switches (#98)

Code: `freshdesk/sync.go` (`ModeSync`), `importjobs/sync.go` (pause, sync now, switch),
`importjobs/worker-sync.go` (a pass, its errors), `store/synced-from.go` (the reply guard). An import
started with `options.keep_in_sync` does not end after its full pass: `startSync` saves the report,
the links and the milestone as an end would, and the job waits in state `syncing`, phase `sync`, with
its key. The admins get the usual "import complete" mail, with a paragraph on the sync.

**A pass.** Every `SyncInterval` (5 minutes; `next_run_at`) a worker claims the job like any other
and runs `ModeSync` from `sync_watermark` less 10 minutes of overlap: the tickets Freshdesk changed
since, oldest first, then up to 100 tickets the ledger holds as failed (so a ticket that failed is
tried again after the watermark passed it). A pass stops after 200 changed tickets or 5 minutes and
says `More`; the next pass then runs at once. The watermark is the newest `updated_at` Freshdesk listed
and the pass processed (Freshdesk's clock, never ours), and only moves forward (`GREATEST`). The
ledger skips a ticket whose `updated_at` did not change, so two passes never write a row twice. A
pass never extends the trial and never lists companies or time entries account-wide: a new requester's
company is read by id (`GET /companies/{id}`), time entries per changed ticket.

**Cost.** An idle pass makes 3 calls: `/account` (kept on purpose: it proves the key still belongs to
the same account before anything is written), `/agents` and one page of `/tickets`. A changed ticket
adds about 1 to 2 (its conversations, its time entries; attachments are downloads). The pass keeps the
20 % reserve of the import. The API limits of each Freshdesk plan are not verified (below).

**Errors never fail the job.** 401 or a non-admin key: `waiting_key`, key erased, one mail; the new key
(`PUT /key`) goes on from the same watermark. A plan without API calls, a full storage or the knowledge
base limit: `sync_paused` with the key, one mail; resume runs a pass. Anything else (5xx, 429, network,
the lock held by another import): `syncing` again at the backoff of `retry_wait` (1 minute for the lock),
`sync_error_*` set; after 24 hours of failures one mail (`sync_error_notified_at`), and it keeps trying.
A pass that ends clears the error columns and the crash counter.
A pass whose end the database refuses is one more such error (`end_failed`): the watermark did not move,
so the next pass lists the same tickets from there, never the whole account. A mail about a refused end leaves
the database's error out; `error_message` and `sync_error_message` keep it.

**Switch.** `POST /switch` sets `switched_at`, phase `switch` and `queued`: the reply guard lets replies
through from that moment. The worker runs one last `ModeFull` with its reconcile. OK: `finished`, key
erased. FAILED or UNVERIFIED: `sync_paused`, phase
`switch`, `error_code switch_incomplete`, key kept, no pass runs; `POST /switch` again tries again,
`accept_incomplete` ends it with that report (`switch_accepted_incomplete`). A catch-up that stops
before its reconcile (no API calls, storage cap, knowledge base limit) is `sync_paused`, phase `switch`
too, but `error_code` is that cause (`sync.state switch_paused`): there is no report to accept, so
`accept_incomplete` needs `error_code switch_incomplete` and only `POST /switch` again goes on.
A switch whose end is refused three times in a row stops there as well, with `error_code end_failed`.

**A person's action on a running pass takes the claim.** Stop (cancel), pause, switch and undo null
`claim_token` in their own update: the running pass gets a lost lease at its next heartbeat (every 30
seconds) and writes nothing more, so a stopped sync never comes back. A switch or an undo queued
behind it waits for the workspace's import lock the pass still holds (`import_running_elsewhere`, 1
minute). Cancel while switching, or at `switch_incomplete`, ends the job as stopped (`sync_stopped_at`),
key erased; there is no way back to syncing but a new import with `keep_in_sync` (the ledger skips what
is there). An undo stops the sync in the transaction that queues it.

**Claim order.** `claimDue` orders `state='syncing'` last: a preview, an import or an undo a person
waits for goes first when the worker's slots are full.

**The reply guard (D2).** `createMessage` refuses an outgoing message (`ErrSyncedFromFreshdesk`, 409
`synced_from_freshdesk`) on a conversation the import ledger of an active `keep_in_sync` job wrote, until
`switched_at` is set or the job ends: one query in the same transaction (the job by the active index,
the ledger row by its primary key and `origin->>'external_id'`). Notes and drafts pass. The automated
senders skip instead of failing: auto-send records `send_failed`, a rating request is cancelled as not
asked, a chat status notice and a received notice are not sent. `GET /conversations/{id}` says
`synced_from: freshdesk`; lists do not read it.

**A conversation deleted in Colliedesk.** When its ticket changes in Freshdesk, the pass makes a new
conversation for it with what is new only: the old replies stay deleted, since their ledger rows are
done. This is the behaviour of a re-run too.

**Migration down** (`20261206122801-import-jobs-sync.down.sql`) ends every job in `syncing` or
`sync_paused`, or active in phase `sync` or `switch`, as `finished` with its key erased, before it
restores the old constraints: an older server cannot run a sync.

## Custom ticket fields

`freshdesk/ticket-fields.go`. `GET /api/v2/ticket_fields` gives the definitions; values are
`custom_fields` on a ticket, on list pages too, so filling them costs no request per active ticket. The
public documentation gives examples of types, not a full list, so an unknown type with a single text or
number is imported as that, and anything else is not mapped.

- **The ledger is the mapping.** Entity `ticket_field` points at the Colliedesk field. Definitions are
  written on the first import only; later runs add new dropdown choices and touch nothing else (name,
  needed, order, archived, `updated_at`), because the team owns them. A mapped field keeps importing even
  when a later run is refused the list.
- **Values a person or an agent wrote or cleared are kept** (`source` is not `import`) and counted as
  `kept_changed_here`. Status and subject are overwritten by a sync; typed values are not, because
  losing them is losing data.
- **A choice is mapped once.** The `ticket_field` entry records the option each Freshdesk choice went to
  (`meta.choices`), read before the labels: by label alone, a renamed option would come back under its
  old name and its tickets would move to it.
- **Nothing is dropped silently.** What does not fit goes to `conversations.origin.custom_fields` as
  `{name, label, value}`, recomputed from each ticket read; an unchanged ticket's are placed again from
  there on every full or recent run (room made since), without reading Freshdesk; a sync pass does not, so
  that an idle one lists no ticket fields. NUL is dropped (`storableJSON`):
  PostgreSQL holds it nowhere. A value that does not fit clears the imported one in its field. A read without `custom_fields` must keep the
  old list, and the old values. The reconcile counts values per field (`countTicketFields`); a missing
  one fails the report, and a refused field list makes it `UNVERIFIED`.
- **Teams that imported before fields existed.** An unchanged ticket is skipped by `updated_at`, so the
  ledger entry records `fields`; an entry without it is filled from the list page, and an archived ticket
  is read once. A sync pass only lists changed tickets: the full run at the switch fills the rest.
- A dependent field (`nested_field`) is one dropdown per level; which choice belongs under which is not
  kept. A level is not made needed when a choice above it leads to nothing to pick.

## Groups

`freshdesk/ticket-groups.go`; the model is in [groups](groups.md). `GET /api/v2/groups` is documented without
`agent_ids`, which `GET /api/v2/groups/{id}` has, so a listed group lacking the key is read alone. Tickets
carry `group_id` on lists, single reads and the archive. `/admin/groups` is not used: only newer accounts
have it.

- **The ledger is the mapping** (entity `ticket_group`, `meta.created`). A team group with the same name is
  shared; later runs rename, unarchive and remove nothing.
- **A sync pass** reads the ledger only, and reads Freshdesk for a group id it has not seen.
- **Teams that imported before groups existed.** A ledger entry without `meta.group` was never read: the
  rerun fills it from the list page, an archived ticket is read once (the read it shares with fields), and
  `updated_at` does not move.
- **The source group is kept** on `conversations.origin.group` whatever happens here, also when Freshdesk
  refuses the list (`ticket_groups_unavailable`, status `UNVERIFIED`).
- **An import does not unassign**: group and assignee both come from Freshdesk.

## Knowledge base (solutions)

Code: `solutions*.go`; the writes are `store/kb-import.go`, which take the same lock, limits,
numbering and versions as the API (`docs/internals/knowledge-base.md`).

- **Listed in full before any write**, on every run: categories, the folders of each category, the
  subfolders of every folder, the articles of every folder, `/settings/helpdesk` and, for every
  supported language other than the primary one, the translated articles of every folder; then
  `/products`. `--since` applies to tickets only. Settings and products are read only when there is at
  least one category, so an account without a knowledge base costs one call.
- **Folders are kept once by id and placed by `parent_folder_id`.** With Flexible Hierarchy the
  category's folder list already returns nested folders (the docs' example does) and `/subfolders`
  returns them again. Category → collection level 1, folder → 2, subfolder → 3. Deeper folders become
  level-3 collections named after the folders from level 3 down (`Advanced / Deep`) next to the level-3
  one, and warn `kb_folder_flattened`. A slug taken by a sibling gets `-<Freshdesk id>`.
- **HTML to Markdown** with html-to-markdown v2 (MIT; base, commonmark, table, strikethrough). Before
  converting, an iframe of a YouTube or Vimeo player is replaced by a marker word (a random nonce, so
  no article text can match it) and put back after conversion as the HTML the editor's Insert video
  writes (`kbhtml.PlayerSnippet`: rebuilt from the video id, `youtube.com` becomes
  `youtube-nocookie.com`), which the help center shows; it is not a warning. Other iframes, video,
  audio, embeds, objects, forms, scripts, styles, SVG and MathML are removed and named in
  `kb_article_markup_dropped`, as are a table cell with `colspan`/`rowspan` (its
  content is repeated in the cells it spans), a table cell holding a line break or a block (a Markdown
  cell is one line, so the converter writes that table as plain text: the words stay, the grid goes),
  subscript and superscript, a link whose scheme is not http, https or mailto (its text stays), and
  any tag the converter left in the Markdown (only players' raw HTML is shown). A rerun takes an
  article again only when Freshdesk changed it, and undo removes it whole, so neither behaves
  differently. Files on an article or translation
  (`attachments`, not in the documented attributes) become media library files listed on it in their
  order: one `kb_file` ledger row each, source id `<article>:<attachment>` or
  `<article>:<lang>:<attachment>`. The reported size is checked before the download, the bytes after it
  (25 MiB per file, 100 MiB per article, magic bytes and extension); a refused or failed file fails the
  article's ledger row with the file name and reason, so the reconcile is `FAILED` and a rerun retries it.
  The list is written straight to the live list, as the body is, not as a draft. Undo deletes the
  created files nothing lists, except a file a person kept or replaced in place. `source_html` keeps the original; `source_meta` keeps `tags`, `seo_data`, `hits`,
  `thumbs_*`, `type`, `status`, `hierarchy`, `agent_id` and the draft reason. Timestamps are
  Freshdesk's; `published_at` is `updated_at` (Freshdesk has no publish time). The author is the
  Colliedesk agent with the Freshdesk agent's email.
- **Published only under the strictest reading.** `status` 2 and the category in a portal. A folder's `visibility` does not make a draft: it becomes the collection's visibility
  (1 everyone, 3 agents, 5 help_chat; 2, 4, 6 and 7 limit a folder to some customers, which has no
  equivalent yet, so agents with `kb_folder_limited_to_some_customers`). Effective visibility is the
  most restrictive along the collection path, so a collection takes only its own folder's; a folder
  flattened beside its parents (`collectionPlacement`) takes the most restrictive of `chain[1:]`. The docs say
  `visible_in_portals` is "allowed only if the account is configured with multiple portals"
  (category attributes), so: no category with the field → one portal, every category in it, on the
  primary help center; the field present → the category is published on the help center of each
  portal it names; an empty array → draft; a category without the field while others have it → draft
  (portal unknown). `/products` only adds a note when
  the account has products and no category names a portal. Everything else is a draft, counted by
  reason in `knowledge_base.drafts`.
- **One help center per portal.** Freshdesk's API names a portal only in the ticket forms
  (`/ticket-forms` → `portals`); a portal it does not name is `Portal <id>` with a note. The portal
  with the most categories (lowest id on a tie) maps to the primary help center, which is never
  renamed; each other one gets a help center from `store.ImportHelpCenter` (handle from the name,
  `portal-<id>` when the name gives none, `-2`, `-3` on a collision). The mapping is sticky: a ledger
  row `kb_help_center` per portal id, the primary's included (not `Created`), so a rerun reuses it
  even when another portal has more categories now. A help center deleted in Colliedesk is not made
  again (`trashed`, its categories on the primary), and a portal past `domain.MaxHelpCenters` goes on
  the primary (`over_limit`). A dry run reads that mapping without writing (`dryPortalPlan`, below).
  Undo moves the help centers with a `Created` row to the trash and keeps one
  with a custom domain or a live channel on it (`kept_kb_help_centers`): the domain claim would
  otherwise go with it, and the channel would serve a help center in the trash.
  `help_center_portal` (CLI flag, import option) is accepted from earlier clients and ignored.
  The primary is the help center the ledger maps, not the portal with the most categories now: when
  no mapped portal is left on it, no portal is (`primaryIndex` stays -1 once anything is mapped).
  A collection an earlier run made is added to the non-primary help centers its category is on now
  (`portalOwn`, `AddImportedKBCollectionHelpCenters`), never to the primary, so a team that took it
  off the primary keeps that. The category's ledger meta lists every help center a run linked it to
  (`help_centers`), and a run adds only the ones not listed, so taking it off a portal's help center
  lasts too. A row from before that list gets its portal links once. A collection made again, after
  the trash purged the old one, always writes a new list, even an empty one. A category whose portals no longer include the primary while its
  collection is still on it leaves the primary (#768, `placeOnPrimary`, after `addCollectionHelpCenters`
  in one transaction that locks the collection), only when `kb_collection_help_centers.placed_by_import`
  is true for the primary row (every import writer sets it: `ImportKBCollection` for every row of a new
  collection, the trigger's primary row too, `AddImportedKBCollectionHelpCenters`, `TrashImportedHelpCenter`;
  a person's `placeKBCollection` upserts false for every id they save; the default false is a person, so
  the trigger and an older image are safe) and a help center the category is on, where the collection
  is placed, serves its address (`store.ServingHelpCenterSQL`: on, and primary, own active domain or
  primary on; with `Options.Cloud` a trial workspace's custom domain does not count and a locked one
  serves nothing). Otherwise `kept_on_primary` says `placed_by_person` (the row is not the import's: a person's, a
  row of a collection changed before the column (the backfill reads any change), or a command line
  import's from before the column) or `help_center_off`: an imported
  portal help center starts off, and taking the collection off at once would hide its articles from
  every public site. Taking it off sets `off_primary` (the primary id) in the category's ledger meta
  (SQL `meta||`, not `ledger.mark`, so the run's `help_centers` list is not overwritten; `ticketMeta`
  carries the field so later marks keep it). With the mark, Freshdesk showing the category on the
  primary portal again puts the row back (`back_on_primary`) unless a person placement exists
  (`kept_off_primary`), and clears the mark; without it the team took it off and it stays off. Undo
  (`undoKBOffPrimary`, after `undoKBHelpCenters`) puts each marked collection that stays back on the
  primary unless it has a person placement (`kept_kb_collections_off_primary`), and clears the mark.
  A dry run skips the knowledge base, so `planPrimaryPlacements` reads the portal mapping from the
  ledger (`dryPortalPlan`, which follows `ensurePortalHelpCenters` without writing) and reports what a
  run would do; `knowledge_base.help_centers` of a dry run is that mapping (the portal an earlier run
  put on the primary stays there, `existing` with the help center's name and handle, `trashed` on the
  primary, `planned` for a portal no run mapped, which counts as a help center that is off, or
  `over_limit` once the workspace would have `domain.MaxHelpCenters`; no portal named, no mapping), and only with no mapping yet the category count
  order of a first run (`plannedPortalHelpCenters`, also the preview's). The migration that added the column
  (`20261209700000`) backfills true only where nobody could have chosen the placement: a done
  `kb_category` target, top-level, `kb_collections.updated_at` before the account's first in-app
  import job (`min(import_jobs.created_at)` of that workspace and `account_source`; an import writes
  Freshdesk's older timestamps, a person's save moves `updated_at` to now, `import_items.updated_at`
  moves on every mark and cannot tell), on the primary or a help center the ledger's `help_centers`
  lists (so undo can still give it back). A command line import writes no job: its rows stay false and
  its collections stay on the primary, as before; a restricted collection also moved `updated_at`.
  Known gap: an account imported from the command line, then placed by a person ("Shown on"), then
  imported in the app for the first time, has the person's rows backfilled true (nothing records
  when a placement was made); a run may take it off the primary, lists it in `taken_off_primary`,
  and undo or "Shown on" puts it back. Old Colliedesk addresses of its articles on the primary
  (`/a/<n>`) answer 404 after the take-off; old Freshdesk addresses (`/support/...`) redirect to the
  primary's search (`legacy.go`). Links an earlier run wrote to `<primary>/a/<n>` are written again by
  the same run's link step (`writtenLinkPattern`, after the knowledge base) to the help center that
  shows the article. A dry run (`dryPortalPlan`) maps each portal as the run would, so
  its `taken_off_primary`, `kept_on_primary`, `back_on_primary` and `kept_off_primary` are the run's
  (`TestADryRunSaysWhatTheRunDoesWithThePortals`); a help center it would make has no id yet: no `help_center_id` or `help_center_name` in
  `help_centers`, and in the placement lists an empty `help_center_id` with the portal's name. No run makes `category_in_another_portal` drafts now; one an earlier
  import made for that reason alone is imported again, published, on the unchanged-article path
  (`keptForAnotherPortal`). A `kb_help_center` row that failed fails the report; a portal now over
  the limit marks its row `skipped`, so an earlier failure stops counting. Links resolve to the help
  center that shows each item (see "Old help center links").
- **Images** go through the same host allowlist, type sniffing, 5 MiB limit and SHA-256 as message
  images, into `kb_media` with `counted` false (an imported file, like imported attachments), and
  the `src` becomes `/api/v1/kb/images/<id>` before converting. 404/410 is gone (ledger `skipped`,
  link kept, listed); any other failure fails the image and marks the article `failed`, which keeps the
  link; the next run tries again and writes the article again. Ledger id `<article>:<key>`
  (`<article>:<language>:<key>` for a translation); no `parent_source_id`, so the ticket reconcile
  queries, which group by parent, never see knowledge base rows. Translation images are linked to
  their article in `kb_article_media`, or the purge would delete them.
- **Translations** go to `kb_article_translations` as language versions of the article: `status` 2 is
  published, anything else a draft (they reach customers only through a published article in a shown
  language); `seo_data.meta_title` / `meta_description` become the search fields when they fit (a
  longer one is left empty, never cut); tags stay in `source_meta` (articles have no tags column);
  `source_meta` also says whether the language is in `portal_languages`. A 404 on a folder's
  translated list means nothing there is translated. The API documents no "outdated" attribute, so
  an imported translation is up to date; a reimported article whose text changed marks its
  translations outdated, and a newer translation clears it.
- **Rerun of a translation by its own history** (`PutKBArticleTranslation`): written while its newest
  translation version is `import` (or it has none), otherwise kept and warned
  `kb_translation_changed_in_both` (`knowledge_base.translations_changed_in_both`). The check runs
  before any image is fetched and again under the article's row lock. This replaced "a newer Freshdesk
  translation always replaces it" (owner decision 2026-11-05).
- **Languages** (`importKBLanguages`, before collections): `AdoptImportedPrimaryLanguage` makes
  `primary_language` the help center's while it lists no language and holds no article without
  `source_meta` (none written in Colliedesk), else warns `kb_primary_language_differs`.
  `ImportHelpCenterLanguages` adds each supported language not listed yet, visible when it is in
  `portal_languages`; an existing row is never touched, so a rerun never undoes an admin's choice.
  Ledger `kb_language` (source id the locale, meta `created`). A run that changed the primary language
  records `kb_primary_language` (source id the new one, `meta.previous` the one it replaced); a later
  run that finds it already set writes nothing, so the first record stays. Undo gives `previous` back
  while `help_centers.locale` is still the import's and `previous` is not a listed language (a primary
  language never is), else keeps it and says so (`kept_kb_primary_language`); the ledger row goes once
  the locale is no longer the import's (`targetExists`).
- **Collection names** (`listCollectionNames`): one GET per category and folder and language
  (`/solutions/categories/{id}/{lang}`, `/solutions/folders/{id}/{lang}`; 404 means not translated), so
  languages × (categories + folders) calls on top of the lists. A flattened folder's name is built from
  the names of its path in that language, each falling back to the primary name. Written by
  `ImportKBCollectionTranslation` after the collections (ledger `kb_collection_name`, id
  `c<id>:<lang>` / `f<id>:<lang>`), counted in `knowledge_base.collection_names` and part of the
  reconcile.
- **Limits are checked before the first write** (`kbLimitProblems`): articles and collections of the
  workspace (trash included) plus the new ones against `domain.MaxKBArticles` and
  `MaxKBCollections`, and every title, name, description, locale and converted body (images counted at
  the length of their Colliedesk address) against its column. A real run that would pass one stops
  with `KnowledgeBaseLimitError` and writes nothing; a dry run lists them in `knowledge_base.refused`.
  The write-time checks under `lockKB` stay authoritative (a race with the web app fails that item).
  Image bytes join the storage-cap sizing and the dry run's `storage_cap`.
- **Reconcile.** A folder's `articles_count` and `sub_folders_count` are compared with what was
  listed in it; categories and folders directly in a category are listed only (Freshdesk reports no
  count for them), which `Verification.Method` says. A mismatch, unreadable settings or an unreadable
  translated list is `UNVERIFIED`. A failing list is a failure (`kb_category`/`kb_folder`) and the rest
  imports. The category list: 404 is a note (`not_available`), 403 is `UNVERIFIED` (the key may only
  lack the right; the knowledge base is what customers fear losing), unlike canned responses.
- **Rerun by version.** An article is written again when Freshdesk's `updated_at` is newer than the
  ledger's or its last run failed, and only while its newest version is of kind `import`; the row is
  locked (`FOR UPDATE`) before that check. Otherwise Colliedesk's version stays and
  `kb_article_changed_in_both` lists it. An article deleted for good is not brought back. Collections
  are never renamed by a rerun. A category's portal can change without touching the article's
  `updated_at`, so every run judges publication again: an untouched published article whose category
  left the portal becomes a draft (a new import version, `kb_article_unpublished`); one changed in
  Colliedesk stays published with `kb_article_published_but_not_public`. A portal change the other
  way never publishes an unchanged article. A folder shown to fewer people restricts an existing
  collection (`RestrictImportedKBCollection`, only ever upward in rank, `kb_collection_restricted`);
  one shown to more never opens it, and a restriction made in Colliedesk survives the rerun.
- **Undo** keeps an article whose newest version is not the import's or that has a translation whose
  newest version is not (a person's translation would go by cascade otherwise); removes from kept
  articles the translations only the import wrote (`kb_translations`, kept ones in
  `kept_kb_translations`), the collection names still the import's (`kb_collection_names`) and the
  languages it added that hold nothing (`kb_languages`). It removes imported articles whose newest version is the import (`updated_at > created_at`
  cannot tell: the article carries Freshdesk's timestamps), then imported collections left with no
  article and no collection (deepest first), then images the import added (`meta.created`) that no
  article links, with their files. `targetExists` covers every `kb_*` entity, so a kept article keeps
  its ledger row and a later import does not add it twice.

### Old help center home page

Code: `portal-home.go` (one read, the parser, the report's `portal_home`), `search-console.go`,
`portal-tabs.go`, `store.CarryOverSearchConsole`, `store.CarryOverHelpCenterTabs`. Step "reading the
old help center's home page" runs in the full run after the links step (never in a dry run,
`ModeRecent` or a sync pass). It was "reading Search Console tokens" before; the web app's step map
keeps the old key for a job already running.

- **One read, several parts.** `carryOverPortal` reads `/support/home` once and hands the parsed page
  (`portalPage`) to each part: the Search Console tokens, then the tabs. A part added later (the
  contact link, the header and footer links) is one more call there and one more field of
  `PortalHomeReport`; it never fetches again. The page cannot be read: the import stays OK, both
  sections are UNVERIFIED with the reason. A cancelled import stops there.
- **The page is read without the key.** `client.readPortal` builds its own request on the download
  client rather than `client.do`, which sends the API key to the account host. Redirects may only stay on
  the account host. Only `/support/home` is read, from `client.base` (the account host the API uses); the
  old custom domain serves the same page and may already point elsewhere. So only the primary help
  center is written; an account with several portals gets a line saying only the main one was read.
- **Only the head counts for tokens.** `parsePortalHome` walks the `golang.org/x/net/html` tokens; a
  meta tag counts until `</head>` or `<body>`. A `<script>` or `<style>` is raw text to the tokenizer, so
  a tag or a link written by a script is never seen; links inside `<template>` are skipped too. The
  first tag of each name wins.
- **Header and footer by element and class.** An anchor counts inside `<header>` or `<footer>`, or an
  element whose class has the word `banner` or `page-tabs` (header: Freshdesk's default theme puts the
  tab bar outside `<header>`), `footer` or `copyright` (footer: the credit line follows the footer).
  Anything else on the page is content and left out. Its text is the visible text, else `aria-label`,
  `title`, then an image's `alt`; `Image` marks a logo or icon.
- **A tab is known by its path, not its class.** `client.portalPageOf` names `/support/<page>` with an
  optional language segment (`/fr/support/home`) on any host (a portal on a custom domain writes its
  links absolute). Home and Solutions are the first such anchors of the header that hold no image (a
  logo linking home is not the tab). Every other page of the old portal the header links (Tickets,
  Forums, sign in, sign up) has no page here and is listed in `not_copied`, once
  (`PortalHomeReport.notCopied` drops a repeat); a link out of the portal is not a tab and is left
  to the header links.
- **A default word is not stored.** A label equal, ignoring case, to the help center's own word in its
  primary language (`helpcenter.TabLabels`) stays NULL, so every other language keeps its translation
  (`same_as_default`). One the theme would refuse (empty, over 40 characters, a control character) is
  `not_copied` with the reason, never cut.
- **Never replace.** Both carry-overs lock the primary help center row (`FOR UPDATE`) and write only
  NULL columns, in one `content_version` bump. A token that fails `domain.ValidSearchConsoleToken` is
  reported as `invalid` and not stored.
- **The contact link (#804, `portal-contact.go`, `store.CarryOverHelpCenterContact`).** Where the
  primary help center has no `contact_url`, the first `mailto:` of the header or footer becomes it (its
  `?subject=` or other fields dropped; it must pass the theme's one-plain-address rule). A mail to
  Freshdesk's own mailbox (`*.freshdesk.com`) is listed, never carried: it stops with the account, and
  the help center's default (the email channel's support address) is the one to keep; without one, the
  first absolute https link to another host (not the account host, not `*.freshdesk.com`, not a
  `/support/` page) whose text is a contact word ("Contact us", "Submit a ticket", the help center's
  contact link in its 15 languages, `helpcenter.ContactWords`). An http one or a refused address is
  `invalid` and listed in `not_copied`. `/support/tickets/new` (the request form) is listed, never
  copied (#290). `contact_off` is never changed. States: carried (with `kind` mailto or https),
  already_set, not_found, invalid.
- **Undo leaves them**, like the help center settings; they hold no customer data.
- **The article author (#822, `portal-author.go`, `store.CarryOverHelpCenterShowAuthor`).** The home
  page does not tell whether the old theme shows authors, and the API has no such setting, so one more
  public page is read without the key (`readPortalPage`, the same 1 MiB limit and host-only redirects):
  `/support/solutions/articles/<id>` of the lowest-id article that is published, on the main portal,
  in folders of visibility 1 all the way up, by an agent with a name that is not in its title or text.
  The page counts only when that name is found outside the article's text (the smallest element holding
  its first and last 40 characters, or a class `article-body`), the header and footer (`regionOf`),
  scripts, styles and templates. The name, not a word or a class, is searched: themes word the line in
  every language. A hit writes `show_author=true` only while it is NULL (Q-B: a save that turns it off
  after on stores false and is kept), with a bump. States: turned_on, already_set,
  not_shown_on_old_portal, unverified (no such article; the page could not be read). `unlinked` counts
  the listed articles whose Freshdesk agent matched no account by email: their `author_agent_id` is
  NULL until the person is invited and the import runs again. Full runs only.

### Old help center links

Code: `solutions-links.go`, `solutions-link-targets.go`, `report-links.go`; the writes are
`store/import-links.go`. The help center's redirect of the same addresses is `helpcenter/legacy.go`
(`help-center.md`), and both read them with `helpcenter.ParseLegacyPath`.

- **One pass after everything it may link is written.** Step "rewriting help center links" runs after
  the knowledge base (saved replies are written before it), so a link to an article imported later
  than the one holding it is found, and after the old home page is read, so a link to the old ticket
  form finds the request form that page turned on (`portal-request-form.go`). It runs in the full run only, never in a dry run or `ModeRecent`,
  so the CLI and the in-app job (the same `Run`) do the same thing; `Options.Origin` and
  `HelpCenterDomain` (APP_ORIGIN, HELP_CENTER_DOMAIN, passed by `collie import` and the worker) give
  `helpcenter.SiteURL`, the address every new link uses. `collie import` passes APP_ORIGIN as set,
  never the `http://localhost:8080` the other commands fall back to: a rewritten link no longer holds
  `/support/`, so a wrong origin could never be repaired by a rerun. Without it every link is listed
  (`no_server_address`). The worker passes the server's own origin, which is where it serves.
- **Which links.** `oldLinkPattern` finds candidates, `resolveLink` decides. Ours: an absolute
  address on the API host, the account's `account_domain` (View Account), `Options.OldHelpCenterDomain`
  (the old portal's own custom domain: CLI `--old-help-center-domain`, in-app and MCP
  `options.old_help_center_domain`, normalized by `OldHelpCenterHost`) or the hostname of the
  workspace's help center domain claim (an old portal's custom domain usually becomes it); or a
  relative path that is a Markdown link's, "text (url)"'s or a quoted attribute's address. Paths match
  in any case (`ParseLegacyPath`). `/support/solutions/...` on any other host is listed
  (`unknown_host`; the detail names the old help center address as the fix) and makes the section
  UNVERIFIED; other `/support/...` paths there are someone else's site and are ignored. A match that
  goes on as a word (`/supporters`, `/support.html`) is not an address. Trailing `.,;:!?*` are not
  part of the address. Matches inside a code fence or inline code span (`codeRanges`) are examples and
  are neither changed nor listed; a span over two lines is not seen as one. `source_html` is left as
  Freshdesk sent it.
- **Where they lead.** Home, `/support/home`, `/support/solutions`: the help center's address. The old
  search: `helpcenter.SearchPath` of its `term`. An item: `linkTargets`. The old ticket form
  (`/support/tickets/new`) and ticket list (`/support/tickets`, `/support/tickets/<n>`,
  `LegacyNewRequest` / `LegacyRequests`): the primary's `/requests/new` and `/requests` while its request
  form is on (`linkSite.requests`), else listed (`request_form_off`). Any other old portal page (sign-in)
  has no counterpart and is listed (`no_new_page`). The fragment is
  kept. A collection link points at its slug path (`/c/billing/cards`): the help center has no address
  for a collection by id, so a later rename or move breaks the rewritten link (not redirected), while
  the old Freshdesk address keeps resolving through the ledger. Accepted and stated in the user doc.
- **Which help center.** `linkSite` reads every live help center (primary first, then by handle: the
  order of `GET /api/v1/help-centers`), its address (`helpcenter.HelpCenterAddress`, the one the site
  pages use) and whether it serves (`store.ServingHelpCenterSQL`: on, and the primary, or with an
  active custom domain, or the primary on, since `<primary>/<handle>` 404s while the primary is off).
  `linkTargets` reads, in one query, the help centers each imported article is on (its home collection
  or another listing, through every placed collection's subtree) and per help center the collection
  paths (`HelpCenterCollectionsIn`, `PublicCollectionPaths`: a sub-collection placed alone has a
  shorter path there). `linkSite.lead` picks: the first serving help center that shows both the item
  and the article holding the link (a reader stays on that help center), else the first serving one
  that shows the item; none serving is `help_center_off`, and the detail names the non-primary ones to
  turn on. Home and search stay the primary's. Old addresses are counted the same way without a
  holder; one whose item only off non-primary help centers show is listed (`help_center_off`), while
  one the off primary shows is counted as the primary's own addresses always were (neither). On the
  hosted cloud (`Options.Cloud`) the run reads the workspace's plan as the site does
  (`OpenHelpCenterAt`): on its trial no custom domain serves (`store.CustomDomainsServe`), so links go
  to `<primary>/<handle>` and the primary's own address, and a locked workspace serves nothing. The
  detail names only non-primary help centers that are off themselves; one on below the off primary
  needs the primary on, which its own sentence says. `links.help_centers` lists each help center an address or link led to (or
  would, while off), with `redirected` per help center.
- **Links an earlier run wrote.** `writtenLinkPattern` finds `<base>/a/<number>[-slug][#frag]` below
  every address a run may have written for a live help center of the workspace (the primary's
  workspace address, path address and active custom domain; `/<handle>` below each; a help center's
  own active custom domain). Only a number the ledger of this account and workspace holds counts, and
  only when the help center in the link no longer shows the article, or the article holding the link
  is not on that help center while a serving one shows both (a portal's help center starts off, so
  the first run writes such a link to the primary; once it is on, the link joins its holder's help
  center): it is written again to the one `lead` picks, fragment kept, under the same
  unchanged-content rule. A link still leading to its article on its holder's help center is not
  touched or listed, so reruns never move it back and forth, also after that help center is turned off. The item queries pick texts with `/a/` and `/c/` as well as `/support`. Collection
  links (`/c/<slugs>`, no id) are re-read only on the primary's bases (`writtenCollectionPattern`) and
  only when the path is exactly the one an imported collection of this account has on a help center
  now (a path names one live collection of the workspace, `kb_collections_slug_idx`) and the primary no
  longer shows it (#768 took it off): written again to the one `lead` picks, query and fragment kept,
  listed `help_center_off` when none serves (a path exists only for a collection with a public article,
  so `not_public` cannot happen). A link the primary still serves, or a path
  no imported collection has, is not touched. The legacy redirect (`helpcenter/legacy.go`) is
  unchanged: it reads the help center serving the host, so an old portal address redirects to a
  portal help center's article only on that help center's own domain or below its handle.
- **Translations** (`kb_article_translations`) by their own history: rewritten
  (`RewriteImportedKBTranslationBody`, article row locked first, text compared) while the
  translation's newest version is `import`, as a new `import` version; listed `changed_in_colliedesk`
  otherwise, whatever happened to the article. The translation keeps Freshdesk's timestamps. Listed
  as entity `kb_translation`, id `<article id>:<locale>`.
- **Only content nobody changed.** An article only while its newest version is `import` and it is
  outside the trash; the article row is locked and its text compared with what was read
  (`RewriteImportedKBArticleBody`); the change is a new version of kind `import`, so undo and the
  rerun rule treat it as the import's and the earlier text stays restorable. The article keeps
  Freshdesk's timestamps. A saved reply only while `updated_at = created_at` and the text is unchanged
  (`RewriteImportedSavedReplyBody`): the version kind is `create` with no person (the kind the importer
  writes; the CHECK has no import kind) and `updated_at` does not move, so undo still removes it and a
  rerun may still rewrite it. Anything else is listed (`changed_in_colliedesk`).
- **Only to pages public now, only while a help center showing them serves.** A link to a draft, an
  item in the trash, an item no live help center shows or a collection with nothing published is left
  (`not_public`), one to an id this account's ledger lacks too (`not_imported`); the next run rewrites
  it once it is public. With every help center showing the item off (`help_center_off`) or no Origin
  (`no_server_address`) it is not rewritten: a saved reply would send customers to a 404 while the
  Freshdesk link still works.
- **Idempotent.** A rerun finds the new addresses, which are not Freshdesk's, and writes nothing;
  `links.rewritten` counts this run's changes only.
- **Report `links`.** Its own `OK`/`UNVERIFIED`; links are not data, so the import's status ignores it.
  Old addresses are counted from what the import listed: `/support/home`, `/support/solutions`, every
  category with a folder every visitor sees, every such folder, every article the import publishes;
  each also below `/<lang>/` for the primary and portal languages when the portal has any. UNVERIFIED
  when the help center is off, an old address leads to no public page, or a link was left. Absent from a
  dry run, `ModeRecent` and an account with no knowledge base and no such link. The in-app page shows a
  summary; the Markdown and JSON list each address and link.
- **Trap: an edit open in a browser.** The saved reply rewrite does not move `updated_at`, so an agent
  who opened the reply before the import and saves after overwrites the rewritten text without a
  conflict. The rewrite is in the history and a rerun rewrites again.

### Old help center header and footer links

Code: `portal-links.go`, `store.CarryOverHelpCenterLinks`; it reads the page `carryOverPortal` read
(`portal-home.go`) and reports in `portal_home.links`.

- **Sorted by address, not by class.** An anchor of the old header or footer that names a page of the
  old portal (`portalPageOf`) is left to the tabs; a `mailto:` to the contact link. The rest: a link to
  the portal's own host or a relative one is a page Colliedesk has no copy of; `freshdesk.com` is
  Freshdesk's credit; `http:` and other schemes are not https. All are listed in `not_copied`.
- **A social account is known by its host** (`domain.SocialNetworkOf`), with or without text, so an
  icon linking `twitter.com` becomes the X account; the first account of each network is taken, a
  second is listed. An icon of any other host has no label and is listed.
- **The logo's link becomes the website link.** The first header anchor holding an image, https to
  another host, fills `linkback_url`; the help center's header already shows that link.
- **The rest keep their order** as header links (first 5) or footer links (first 10); the label is the
  anchor's text and is never cut: one the theme would refuse is listed with the reason.
- **Group by group, never replace.** `CarryOverHelpCenterLinks` locks the primary help center row and
  writes each of header links, footer links, social links and the website link only while the help
  center has none, in one `content_version` bump. A group it kept is named in `already_set`, and the
  old portal's links of that group are listed as not copied, so nothing disappears unexplained.
- **Undo leaves them**, like the tabs.

### Old help center article counts

Code: `portal-counts.go`, `portal-setting.go`, `store.CarryOverHelpCenterArticleCounts`; it reads the
page `carryOverPortal` read and reports in `portal_home.article_counts` (`PortalSettingReport`, shared
with the other settings the import reads off the old portal).

- **Folder links, not classes.** `parsePortalHome` also keeps each anchor outside the header and footer
  whose path is `/support/solutions/folders/<id>` or `/support/solutions/<id>` (a category), with its
  text, the text of a child element holding a whole number alone (`CountText`), and the text of its
  nearest parent when at most 200 bytes (`Lead`, for a number outside the link). Script, style and
  template text is not read. A link counts only for a folder the API listed.
- **A number beside the name decides.** A folder shows a count when `CountText` is a number, or when its
  text or `Lead` without its name (known from the API) is one number, maybe in brackets. "View all 7"
  counts a folder only alongside such a name, never alone, since its words depend on the portal's
  language, and alone it reports no count at all. Turned on when one folder's name shows a number and
  at least half the folders do. Category links are kept by the parser but never counted, on either
  side: Freshdesk shows the count beside folders only, so a portal with more categories than folders
  would otherwise fall under half (decision of run10, #821). The numbers are never compared with
  Colliedesk's: the portal counts what an anonymous visitor may read.
- **Nullable, never replace.** The column is NULL until someone sets it; the import writes `true` only
  into NULL (one `UPDATE … WHERE show_article_counts IS NULL`, one `content_version` bump), so a re-run
  or a sync never turns back on what an admin turned off (`already_set`). Undo leaves it.
- **Seen in HTML only.** A count a portal's custom CSS hides is still seen, one it draws with CSS is not.

### Not verified against a live account

1. Whether the article list returns draft articles (and whether `articles_count` counts them; a
   difference makes the run `UNVERIFIED`, never `OK`).
2. Which version the API returns for a published article with an unpublished draft.
3. On which hosts article images live (the message-image allowlist is used).
4. Which rights the API key needs for solutions, `/settings/helpdesk` and `/products`.
5. Whether a single-portal account really omits `visible_in_portals`, and what the field holds on an
   account with several products.
6. Whether an article can carry attached files in the API (the docs list no `attachments` attribute).

Stored knowledge base images are not re-hashed by the reconcile, unlike attachments and message images.

## Not verified against a live account

The test suite uses a fake server built from the documentation. Before the first customer
migration, run a dry run and a full import against a real Freshdesk trial account and check:
that ticket ids are sequential from 1, the archive endpoint's status on plans without archive,
the expiry status of attachment URLs, `size` versus downloaded bytes, the filter query syntax and
totals (including whether spam is counted), rate-limit headers on the plan, conversation `source`
values for forwards and public notes, and the agent-as-requester case.

For the in-app import, also check (each is handled the safe way until then):

1. What Freshdesk answers on the Free plan, which has no API calls (support article 225439), and
   after a trial of a higher plan ends. The importer assumes an `X-Ratelimit-Total` of 0 (reported
   as `ErrPlanNoAPI`), a 401 (key refused) or a 403 on `/account` (needs an admin key, or a plan
   with the API); a 403 on every ticket is reported as item failures, so the report is FAILED.
2. Whether `X-Ratelimit-Remaining` reflects the per-endpoint limits (Tickets List 40 a minute on
   Growth) or only the account total, and whether every plan sends `X-Ratelimit-Total`; without it
   the reserve falls back to 10 calls.
3. Whether the rate limit of the plans whose table says "/hr" is per hour or per minute.
4. Whether `/account` and the archive endpoints need an admin key (a 403 on `/account` is reported
   as "needs an admin key"; a 403 on the archive as the archive refused, so the report is UNVERIFIED).
5. Whether the archive lookup of a ticket that is not archived answers 404 (the preview counts a 404
   as "archive readable").
6. How long an `attachment_url` stays valid (an expired one is read again, as for the CLI).

For the sync (#98), also check:

1. The API limit of each plan against a pass every 5 minutes (3 calls idle, about 2 more a changed
   ticket), and that `updated_at` of a ticket changes when only a reply, a note or an attachment is
   added.
2. That `updated_since` with an overlap of 10 minutes covers Freshdesk's own lag between a change and
   its listing.
3. Whether a ticket deleted or marked spam in Freshdesk still lists with `updated_since` (the sync
   does not delete anything in Colliedesk).
