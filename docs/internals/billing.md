# Billing internals

Decisions and traps only. Code: `server/internal/polar` (the Polar boundary: signature check, event
parsing, checkout and portal calls, env config), `server/internal/domain/billing.go` (plans, limits,
what counts as paid), `server/internal/store/billing.go`, `server/internal/httpapi/billing-*.go`.
User page: `docs/user/billing.md`.

## Switch

Billing is on only when every `POLAR_*` variable is set. None set means self-hosted: the billing
routes are not registered (404), `/api/v1/config` says `billing.enabled=false`, the UI hides the page.
Some set but not all stops `serve` at startup and names the missing keys (never the values).
All set on a build without the locked screen (`lockedScreenShipped` false) starts `serve` with billing
off and logs why, so an image older than its configuration never stops the inboxes.

| Variable | Meaning |
|---|---|
| `POLAR_ACCESS_TOKEN` | Organization access token. Scopes: checkouts write, customer sessions write. |
| `POLAR_WEBHOOK_SECRET` | The `whsec_...` secret of the webhook endpoint. |
| `POLAR_API_URL` | Optional. Default `https://api.polar.sh`; sandbox `https://sandbox-api.polar.sh`. |
| `POLAR_PRODUCT_TEAM_MONTHLY`, `POLAR_PRODUCT_TEAM_YEARLY`, `POLAR_PRODUCT_FOUNDING` | Polar product ids. |
| `POLAR_PRODUCT_TEAM25_MONTHLY`, `POLAR_PRODUCT_TEAM25_YEARLY`, `POLAR_PRODUCT_SOLO_MONTHLY`, `POLAR_PRODUCT_SOLO_YEARLY`, `POLAR_PRODUCT_SMALL_MONTHLY`, `POLAR_PRODUCT_SMALL_YEARLY` | Optional. Polar product ids of Team 25, Solo and Small. Unset: checkout for that price answers 400 like an unknown plan (the message lists only the plans the server sells), no event maps to it, `GET /billing` leaves it out of `checkout_plans` so the web app shows no button for it, and a seat refusal never points to a plan without both its products (`Config.PlansOnSale`, `domain.UpgradeFor`). Existing deployments keep starting. |
| `BILLING_ALERT_EMAIL` | Optional. Operator address told about a paid subscription that matches no workspace, and the summary of `collie billing reconcile`. Needs `SMTP_HOST` and `MAIL_FROM_DOMAIN`. |

Webhook URL to register in Polar: `https://<host>/api/v1/webhooks/polar`, event types
`subscription.*`. The path is under `/api/` because the web handler forwards only that prefix to
the API.

## Decisions

- **The workspace id is the Polar external customer id.** Before a checkout the server finds or
  creates the Polar customer with `external_id` = the session's workspace id, then creates the
  checkout with that `customer_id`. Events come back with `customer.external_id`, which names the
  workspace. The client sends only the plan name; any other field is rejected, so a browser can
  neither pay for nor link to another workspace.
- **The checkout opens as an overlay in the app.** The server sends `embed_origin` (`APP_ORIGIN`)
  on every checkout session it creates; Polar refuses to embed a session without it. `success_url`
  stays, because the fallback and the provider's own redirect still use it. The web app
  (`web/src/features/billing/open-checkout.ts`, used by the billing page and the locked screen)
  loads `@polar-sh/checkout/embed` lazily, so the inbox does not pay for it. On `success` it
  prevents Polar's redirect and goes to `/settings/billing?checkout=success`. That event only
  changes what the page shows: the plan changes only when the webhook arrives, as before. A
  script that fails to load (a stale chunk after a deploy) falls back at once to
  `window.location.assign(<checkout url>)`. `PolarEmbedCheckout.create` never rejects: its promise
  settles only when the iframe reports `loaded`, and the close button is inside the iframe. So
  `openCheckout` races it against a 15 s timeout, removes the frame the SDK left, and opens
  Polar's own page, so the user is never trapped behind the overlay and no purchase is lost. While
  the checkout starts or an overlay is open the plan buttons are disabled, so a second click
  cannot open a second one. Setup in Polar: Settings, Embedding, Embed hosts must list the app
  host without a scheme (`app.colliedesk.com`), and it must equal `APP_ORIGIN` (the SDK sends
  `window.location.origin`). A host not listed makes Polar refuse the frame; the user then waits
  up to 15 s before the full page opens. Apple Pay and Google Pay stay off in embeds until Polar
  validates the domain (a request to Polar support).
- **Polar customers are unique by email too.** The customer is created with the admin's real email,
  so receipts reach them. If Polar refuses the create (422, the email belongs to another customer:
  the same person pays for a second workspace), the server retries once with the address tagged
  `+cd<8 hex of the workspace id>` before the `@` and logs a WARN with the workspace id (no
  address). Identity is the external id, never the email. A mail provider without subaddressing
  would not deliver receipts to the tagged address; the portal and the page still work.
- **Nothing is read before the signature verifies.** The webhook route is public in the permission
  table, but the handler checks the Standard Webhooks signature first. A bad, missing or stale
  (more than 5 minutes either way) signature is 401 and touches no table.
- **Two key derivations.** Polar secrets issued before 2026-09-08 use the whole `whsec_...` string
  as UTF-8 key; newer ones follow Standard Webhooks (base64 after the prefix). Both are accepted.
- **Replay and order.** The webhook id is stored in `billing_webhook_events` in the same
  transaction as the state change, so a redelivery is a no-op and a failure rolls both back (Polar
  retries a 5xx). The id is unique per workspace. Events of one subscription are ordered by the
  subscription's `modified_at`; an older one is ignored (`stale`). The ordering check is inside the
  upsert (`ON CONFLICT ... WHERE source_modified_at <= EXCLUDED.source_modified_at`), so two events
  racing for a subscription with no row yet cannot overwrite each other with the older state.
- **One row per subscription.** `workspace_billing` is keyed by (workspace, subscription). Two
  checkouts can leave two subscriptions; the plan in effect comes from the best one that is still
  paid, so cancelling or revoking the spare never drops the plan while the other still charges.
  `GET /api/v1/billing` returns `active_subscriptions`, and the page tells the admin to cancel the
  extra one when it is above 1.
- **The product is kept, the price is read from it.** `workspace_billing.polar_product_id` holds the
  Polar product the subscription runs on (a plan switch in the portal sends the new product, so it follows).
  `GET /api/v1/billing` turns it into `purchased_plan`, a checkout plan name such as `team25_yearly`
  (`polar.Products.CheckoutPlanOf`, the inverse of checkout's name-to-product table), and the web app
  reads the price of the Plan row from `plan-options.ts` with it. It is null for a complimentary plan,
  for a product no longer on sale (it may have sold at another price) and for a row stored before the
  column existed; the page then shows the plan name and the charge date without a price. A second
  period of one plan (a yearly Founding) needs only its product, its checkout name and its price.
  The next subscription event or `collie billing reconcile` fills a row that has no product.
- **Unknown means 200, and a warning.** An unknown workspace, a non-UUID or missing external id, a
  product we do not sell and a non-subscription event all return 200 `ignored` and store nothing.
  Polar stops retrying, and the endpoint reveals nothing about which workspaces exist. A
  subscription event that is ignored is logged at WARN with event type, subscription id and
  webhook id (no customer data), because it may be a payment nobody sees.
- **A payment without a workspace emails the operator.** When the ignored event is for a missing
  workspace id or an unknown workspace and the subscription is `active`, the server mails
  `BILLING_ALERT_EMAIL` from `noreply@MAIL_FROM_DOMAIN` through `SMTP_*`: buyer email (from Polar's
  customer), plan, product, subscription and customer ids, never a secret. Unset, or without
  `SMTP_HOST` and `MAIL_FROM_DOMAIN`, it only logs a WARN. One mail per subscription id per process
  (created, active and redelivered events share it); a restart can repeat one. The alert is best effort: a failed send is logged at ERROR and the answer
  stays 200, so Polar does not redeliver; a later event for the same subscription sends again, and the
  planned reconciliation of Polar subscriptions against workspaces is the safety net. The static checkout link is the usual source; the in-app
  `/settings/billing?buy=<plan>` link avoids the case.
- **A new Polar status never fails the webhook.** A status outside the known list is stored as
  `unknown` (not paid) with a WARN log. Failing would make Polar retry until it disables the endpoint.
- **Row-level security without a privileged lookup.** The workspace id in the event is used as the
  scope of an ordinary workspace transaction. A workspace that does not exist is invisible to it,
  so no cross-workspace query is needed. Both billing tables carry the same policies as the other
  workspace tables.
- **Effective plan is computed on read.** `workspace_billing` mirrors the last event; the plan is
  derived with `Subscription.Entitled(now)`. A canceled subscription with a future period end is
  still paid, so no timer has to flip the plan when the period ends.

## Telling the operator of a new subscription

A subscription that becomes `active` is told to `billing.alert_email` once: the webhook claims
`workspace_billing.operator_told_at` and sends; a send that fails gives the claim back. The history mail
worker (`historymail`, every 5 minutes) sweeps active rows with no claim, that started to pay
(`first_active_at`) within 7 days and not written for 5 minutes (`store.PendingOperatorNotices`): it
has no price from the event, so the amount is "-". Rows the migration found (other than `trialing` and
`incomplete`, which have not paid yet) were marked told. The table has one row per subscription, so a
team that cancels and buys again is told again. Only a subscription that started to pay within 7 days
is ever told, so an address set up later never tells an old one as new at its next renewal. A row the previous image wrote
while both ran has no `first_active_at`: its last write stands in.

## Status mapping

| Polar status | Plan in effect |
|---|---|
| `active`, `trialing` | paid plan |
| `past_due` | paid plan, flagged on the page (Polar retries the card) |
| `canceled` | paid plan until `current_period_end`, then the trial rule below |
| `unpaid`, `incomplete`, `incomplete_expired`, `paused`, `unknown` | the trial rule |
| any status with `ended_at` in the past (revoked) | the trial rule |

The trial rule: no paid plan and `now < workspaces.trial_ends_at` is `trial`; otherwise `none`, which is
**locked**. There is no Free plan.

## Traps

- Polar answers 404 or 422 to a customer session for an external id it has never seen. The portal
  route checks `workspace_billing` first and returns 404 without calling Polar, and maps both Polar
  answers to the same 404.
- A second checkout for a paying workspace would bill twice; the checkout route returns 409.
- Client errors from Polar never include its response body or the token; they are logged as a
  status code only.
- The access token travels only in the `Authorization` header of server-to-Polar calls.

## Trial and lock

Enforced only when billing is enabled (`Store.WithPlanLimits`, `auth.Service.WithPlanLimits`, both set
from `POLAR_*` in `httpapi.New`); self-hosted instances never refuse anything. The plan is the effective
plan on read (`domain.NewAccess`, `effectivePlan` in `store/plan-limits.go`), so a canceled subscription
that is still inside its paid period keeps the paid limits and no timer flips a plan. A new workspace
gets `trial_ends_at = created + 14 days` (`domain.TrialLength`); a Freshdesk import adds 16 days once
(`workspaces.trial_extended_at`). Operators move the end or grant a complimentary plan with `colliedesk
trial set` / `plan grant` (see the end of this page). Code: `store/plan-limits.go`, `auth/invites.go`,
`auth/links.go`, `httpapi/locked.go`.

### Locked

- Expired trial with nothing paid is `plan=none`, `locked=true`. Every authenticated route answers
  **402 `workspace_locked`**, reads included, except the literal allowlist `lockedAllowed` in
  `httpapi/locked.go` (sign-in state, sessions, billing, checkout, portal, export, email channel read,
  disconnect and secret rotation). A new route is locked by default; `TestLockedAllowlistOnlyNamesRealRoutes`
  fails when an entry names no route.
- Inbound mail to a locked workspace is refused as a permanent failure (`mailbox_closed`), so the sender
  gets a bounce and nothing is stored.
- `GET /api/v1/auth/me` carries `plan` (`plan`, `trial_ends_at`, `locked`) so agents, who cannot read
  `/billing`, see the trial banner and the locked page.
- The old Free-plan hold (`conversations.held_at`, the monthly quota, `held_count`) is gone from the code. The column
  stays in the database until the cleanup pull request that drops it (see "Rollback of the cleanup").

### Web app

- The shell reads `me.plan`. Locked: `LockedRoute` replaces the view (identity bar stays) with plan choices
  (admin: checkout; agent: "Ask a workspace admin"), Export all data (admin) and Sign out. A 402
  `workspace_locked` from any request marks the cached `me` locked (`query-client.ts`), so a workspace that
  locks while a tab is open changes at the next request, not at the next reload.
- Trial: `PlanBanner` shows "Trial: N days left" (`ceil((trial_ends_at - now - 5 min) / 24 h)`, the slack keeps a browser
  clock that runs a little behind from turning a new trial into "15 days"), an admin button, an extension note
  from `me.plan.trial_extended` (`workspaces.trial_extended_at IS NOT NULL`, read in the same row as the session),
  and for admins a storage warning from `limits.storage_warn_bytes`. The reply cap shown on Billing is
  `limits.replies_per_24h` from the API.
- The locked screen focuses its heading on mount, offers Manage billing when a subscription exists (a failed card
  is fixed in the portal, not by a second checkout), and says retention is "at least 12 months" with "at least 30
  days" notice: the app shows no deletion date, on purpose, because deletion is an operator switch.
- `lockedScreenShipped` in `cmd/collie/serve.go` keeps billing off (and logs why) in a build whose web app cannot show
  the lock. It is true because this screen exists; do not set it back.
- Cloud sign-up: `GET /api/v1/config` reports `signup.enabled` (cloud sign-in and billing both on and sign-up not turned
  off at start, the same condition as the route; the web app maps 503 `signup_unavailable` too). After Clerk authenticates, the exchange answers 403 `forbidden` for an email that
  belongs to no workspace; the sign-in page then shows the workspace-name form and posts to
  `/auth/cloud/signup` with a token fetched at that moment (Clerk tokens live about a minute).
- Plan picker (`plan-options.ts`, `plan-picker.tsx`): while `checkout_plans` holds `founding` the cards are Founding
  (greyed with the server's reason when the workspace does not fit) and Team 25 (only when the server sells it);
  Small and Team wait, as on colliedesk.com. Solo waits too, except for a workspace of one seat (agents plus pending
  invites, the count the server refuses Solo on): Founding is for 3 to 10 agents, so one person gets Solo
  (owner, 26/11/2026). A larger Freshdesk account does not hide or grey Solo, since only the person who moves
  needs a seat; it still decides which card leads. The Monthly or Yearly choice above them is Team 25's, and Solo's when Solo
  is shown. If the workspace can buy none of the cards (Founding refused, no Team 25 or Solo products) the whole ladder is shown, so the buyer
  is never left with nothing. Once Founding closes the ladder is back on its own.
- Plan intent: the website's Team 25 link is `/sign-in?intent=trial&plan=team25`. `plan` is not `buy`: it starts no
  checkout. The sign-in route remembers it in `sessionStorage` (`plan-intent.ts`, one day), `RedeemRoute` sends
  `next=/?plan=team25` so it crosses to the workspace host (`continue_url` carries `next`; that host's storage is
  not APP_ORIGIN's), and `HandoffSignIn` remembers it there and removes it from the address. The billing page and
  the locked screen put that plan's card first with "Your pick". Only `team25` is accepted; a Founding `buy` wins
  over it. A plain sign-in forgets it, like `buy`.
- Export: `POST /api/v1/export/link` (admin, on the locked allowlist) runs the 409 and 429 checks and returns
  `/api/v1/export/download/<token>`; the web app navigates the browser to it, so the ZIP streams to disk. The
  token is random, kept as a SHA-256 in process memory, valid 60 s, single use, bound to the workspace, and a
  new link replaces the workspace's previous one. The download route is public in the permission table because
  the token is the credential.
- **Links are per process: single replica.** Grants and the export limiter live in the memory of one server
  process. A restart invalidates links (one more click). A second replica behind the same address would answer
  `link_invalid` for links made on the other one, so exports need either one replica or shared state first.
- A refused download is never a JSON page, because the browser is navigating: it is a `303` to
  `/settings?export_error=<link_invalid|busy|server_busy|failed>`, and `ExportAllData` (Settings and the locked
  screen, both render it whatever the path) shows the sentence and removes the parameter. Order on download:
  check the token (without spending it), take the export slot, then spend the token and stream, so a busy server
  costs a retry and not the link. HEAD answers 405 and spends nothing. The grant does not record the session:
  revoking a session within 60 s of minting does not cancel the link.

### Agent seats

- Cap: 1 on Solo, 3 on Small, 10 on Team and Founding, 25 on the trial and Team 25 (a team of 11 to 25 agents tries
  Colliedesk with everyone before it buys Team 25; Founding stays at 10). A refusal names the next plan
  up that the server sells (`domain.UpgradeFor`); Founding and Team 25 say "contact us". A seat is an active agent, or a person with an unused, unrevoked, unexpired invite.
  A deactivated agent holds no seat. Pending invites count by distinct address: re-sending an invite to the
  same address, or inviting someone who is already an active agent (a role change), takes no new seat.
- Checked when an invite is created, when one is redeemed and when a deactivated agent is reactivated.
  Redeem excludes the invite itself and skips someone who is already an active agent. Redeem matters after a
  downgrade: the invite stays unused (the transaction rolls back), so it works after an upgrade.
- All three checks take `pg_advisory_xact_lock("agent-seats:<workspace>")`, so concurrent invites and
  reactivations see each other. `PATCH /api/v1/agents/{id}` takes the same lock before its last-admin check.
- Agents are never deleted. An admin deactivates them (`agents.deactivated_at`): the seat is freed at once,
  sessions and unused links and invites of the agent are revoked, and the open and pending conversations move
  to Unassigned or to another active agent in the same transaction. Reactivating takes a seat again
  (402 `plan_limit_reached` when none is free) and does not restore assignments or sessions. An invite for the
  address of a deactivated agent is refused with 409 `agent_deactivated`: reactivate instead. Downgrading a
  plan still removes nobody; the admin frees seats by deactivating agents or revoking invites.
- Checkout refuses a plan the workspace does not fit (409 `plan_does_not_fit`, `domain.PlanFitRefusal`): more
  seats than the plan's cap, or `stored_storage_bytes` (imported files included, as every paid plan counts
  them) above its storage cap. `GET /billing` lists the same refusals in `checkout_refusals` and the web app
  disables those plan cards with the reason. Checkout only serves the trial and a locked workspace.
- A smaller plan chosen in the Polar portal cannot be refused: the webhook stores it. Then the agents beyond
  the cap are paused. Authentication counts the active agents in its existing query; only when they exceed
  the cap does it rank them (`store.AgentSeatRank`): admins before agents, so the owner (the first admin added)
  comes first and whoever can fix billing keeps access longest; within each role by `created_at`, oldest
  first. An agent ranked beyond the cap gets 402 `seat_paused` on every route except `GET /auth/me`, sign
  out, the session list and problem reports, and the web app shows a paused screen. A paused admin also
  keeps `GET /billing`, the portal and checkout (the billing account may be theirs), and the paused screen
  offers Manage billing.
- Trap: the order is by when an agent was first added, not when it was last activated. Reactivating
  a deactivated agent keeps its old `created_at`, so it ranks where it did before, not as the newest.
  There is no column for the last activation; add one only if this order proves wrong for customers.
- An invite to the address of a deactivated agent holds a seat (`pendingSeatEmails` ignores only
  active agents): redeeming it would bring that person back.
  `plan.agents_over` on `/auth/me` drives an admin banner on every page and an alert on Plan and billing.
  Invites stay refused because the seats are already over the cap. Deactivating agents (or upgrading)
  restores access on the next request; nothing is stored about the pause.
- Error: HTTP 402, code `plan_limit_reached`, message names the plan, the cap and the way out.

### Rollback of the cleanup

Two cleanup migrations ship in their own pull request, to be merged only after no image older than the trial
code can be rolled back to (the rollback target on 2026-10-15 was `f2d22dd`, digest `47edf4e7`, found in the
infra pins):

- `drop-conversation-holds` drops `conversations.held_at` and its index. The old image reads the column in the
  inbox list and writes it for inbound mail, so without the column both fail.
- `drop-trial-ends-at-default` drops the default of `workspaces.trial_ends_at`. The old image inserts workspaces
  without it, so workspace creation fails.

Fixtures that insert workspaces set `trial_ends_at`, and a test asserts an insert without it fails. Rolling back
past either migration needs the dump taken before the migrating deploy.

### Trial outbound controls

Anti-abuse for trial workspaces, so a fresh trial cannot be used as a mail relay. Only when plan
limits are on and the plan in effect is `trial`; paid and self-hosted workspaces are untouched.
Code: `checkTrialOutbound` in `store/plan-limits.go`, called from `enqueueReply`, the only place a
reply enters `email_outbox` (composer, a future "start conversation", MCP send all pass it). Notes
and workspaces without an email channel never reach it.

- **Replies only to customers who wrote first**, unless the support address domain is verified
  (`email_channels.domain_verified_at`). A conversation qualifies when it has an `incoming` message
  that is imported history (`origin IS NOT NULL`) or inbound mail that came through the platform
  forwarder (`email_meta.via = 'platform'`) and whose authentication verdict is not `fail`.
  Refusal: HTTP 403 `trial_outbound_restricted`.
- **Said before the reply is written.** `trial_reply_refusal` of `GET /conversations/{id}` runs the send
  route's own steps with `PrepareRequest.Check` (`trialReplyRefusal` in `store/channel-outbound.go`): the
  live chat first, then the channel that carries the reply, then `checkTrialOutbound`, which then reads the
  cap without its lock. Nothing is written. Never judge it from the conversation's channel or in the web app.
  `TestAConversationSaysBeforeTheReplyWhatTheTrialWillAnswer` reads the field and sends the reply in every
  state; a new rule for trial replies adds its state there. Only a trial pays for it
  (`TestOnlyATrialPaysForTheForeseenRefusal`). It names no address: a reader of a conversation may lack `contacts:read`.
- **Cc addresses are recipients too.** A trial reply with an unverified domain may copy only
  addresses found on mail that qualifies above: its sender or its Cc line (`email_meta.from`,
  `email_meta.cc`), or the `from` and `cc` of imported history. Anything else is the same 403
  `trial_outbound_restricted`, and the refusal names the refused addresses. Code: `checkTrialCC`
  in `store/message-cc.go`, run beside `checkTrialOutbound`. Workspace-posted mail and `fail` mail
  add no addresses. This rule does not stop a determined sender: the Cc line is written by whoever
  sends the mail, so a trial user can mail their own hosted address (verdict `none` or `pass`) with
  strangers in Cc and then copy all of them. What bounds that is the daily cap below, which counts
  every recipient, not every reply.
- **Mail posted to a workspace's own inbound secret never qualifies.** The admin writes that whole
  message, `Authentication-Results` included, so it proves nothing about the sender. `IngestEmail`
  records the door in `email_meta.via` (`platform` or `workspace`). Mail stored before `via`
  existed has none and does not qualify; no trial users existed when this shipped.
- **Spoof-From trade-off.** A trial user can send a forged `From: victim@...` through the hosted
  address and then reply to the victim through our relay. `fail` is refused. `none` is allowed for
  now because many small senders publish no DMARC and refusing it would block real customers; the
  200-recipient daily cap, the hourly 300 worker limit and the signup controls bound the abuse. "Require
  `pass`" is not the hardening: without a DMARC record, any `spf=pass` or `dkim=pass`, even for an
  unrelated domain, makes the verdict `pass`. The real step is requiring an *aligned* `dmarc=pass`,
  which needs the parser to record the DMARC result on its own.
- **200 recipients per rolling 24 h per workspace**: the sum of `email_outbox.recipients` (the
  contact plus every Cc address of the reply, set at enqueue) over rows with
  `created_at > now-24h` that are queued, sent, or failed after they were handed to the relay
  (`status <> 'failed' OR sent_at IS NOT NULL`). A delivery that failed before leaving does not
  count. A failure after `sent_at` never frees the slot: a delivery report fails the reply, and
  anyone can post a forged report to the workspace's inbound address, so counting only
  non-failed rows would let a trial user reset the cap at will. A row exactly
  24 h old no longer counts. A reply is refused when it would take the sum past 200, so a reply
  copying ten people costs 11 and at most 200 people are reached a day however the Cc lists are
  built. Refusal: HTTP 429 `trial_outbound_limit`, with `Retry-After` and `retry_after_seconds`
  (time until enough counted rows leave the window for this reply). The existing 300/hour worker
  limit stays.
- Both a new reply and the retry of a failed delivery pass `checkTrialCap`, because a retried row
  counts again once it is queued (429 on retry too). The retry moves the row's `created_at` to the
  retry time. When the row had already left (`sent_at`) inside the window, its earlier people are
  added to the retry's (`recipients` grows); the sum then lasts a full window from the retry. This
  counts too much rather than too little, so forged-bounce-and-retry loops still fill the cap.
- Both checks run under `pg_advisory_xact_lock("outbound-cap:<workspace>")` inside the message
  transaction, so two replies racing for the last slot admit exactly one, and a refusal rolls back
  the whole message (no orphan reply in the timeline).
- `enqueueReply` stamps `email_outbox.created_at` from the store clock, so tests that move
  `httpapi.Config.Now` move the window with it.
- Replies queued before a lock are still sent: the worker does not check the plan.
- Index `email_outbox_workspace_created_idx (workspace_id, created_at)` serves the count;
  `TestTrialCapCountStaysFastOnALargeOutbox` asserts the plan uses it and a reply takes under
  200 ms with 200k outbox rows (measured ~12 ms).
- `GET /billing` reports `usage.replies_last_24h` (0 off-trial). Despite the name it is the people
  reached, the number the cap compares; `limits.replies_per_24h` is the cap. The field names predate Cc.
- Imported history qualifies, for the contact and for Cc. Imports run only through the operator CLI
  today; if import becomes self-service for trial workspaces, this gate must be revisited: a trial
  user could import from their own Freshdesk trial, where they create tickets with any requester and
  any Cc, and every imported address would become copyable. Until then the recipient cap bounds it.
- Cc addresses also count from platform mail whose verdict is `none`, the same trust as the contact
  rule; only `fail` is refused. The web composer prefills Cc only from `pass` mail. Requiring an
  aligned `dmarc=pass` is the planned hardening for both rules.

### Storage cap

Trial and locked (`none`) workspaces may hold 2 GiB (`domain.TrialStorageBytes`, 2147483648) of
attachments; self-hosted has no cap, and paid plans have their own caps that count imported files (below). Used bytes are `sum(attachments.size)` over
messages with `origin IS NULL`: files of imported (Freshdesk) messages never count, because an import
is history the customer already owned. The number is `workspaces.counted_storage_bytes`, kept by triggers on
`attachments` (migration `storage-counter`; `attachments.counted` is false for files of imported messages
and is decided when the file is stored). It covers every way a file is added, resized or removed, so
reading it costs one row however many files exist; `TestStorageUsageStaysFastWithAHugeAttachmentTable`
holds 300k files under the 200 ms budget. Code: `Store.CheckStorage` in `store/plan-limits.go`.

- Reaching the cap exactly is allowed; one byte over is refused with `*domain.StorageLimitError`
  (HTTP 403 `storage_limit_reached`, nothing stored).
- Inbound mail checks `used + raw size + decoded file sizes` before anything is written. This is an
  upper bound, because the stored `.eml.gz` is smaller than the raw message. The 403 is a permanent
  failure for the Worker and the pipe, like `mailbox_closed`: the mail bounces.
- No lock is taken, so inbound is never serialized: messages that arrive at the same moment can pass
  the cap together by at most one message each.
- Any path that stores a new attachment must call `CheckStorage` in its transaction before writing the
  bytes and map the error through `writeStoreError` (it answers 403 with the same code). Web reply
  attachments, when they land, are one such path.
- **Founding plan: 20 GiB, imports included.** `domain.FoundingStorageBytes` (21474836480). Founding is
  $99 every 3 months ($396 a year) for life and attachments are the one cost that grows without bound (break-even is
  roughly 41-56 GB), so it has a cap. Unlike the trial, imported files count: the number is
  `workspaces.stored_storage_bytes`, the sum of every attachment, kept by the same triggers (migration
  `founding-storage-counter`, additive; the three trigger functions now update both counters). Solo
  (10 GiB, 1 agent, $19 or $190), Small (30 GiB, 3 agents, $39 or $390), Team
  (100 GiB, `domain.TeamStorageBytes`, $69 or $690) and Team 25 (250 GiB, `domain.Team25StorageBytes`, 25 agents,
  $149 or $1,490) have the same shape: imports count, warn at 80%, same inbound exemption. The rule is
  `domain.StorageCountsImports`: every capped plan except the trial and a locked workspace. When one
  workspace holds several paid subscriptions, the better plan wins (`planRank`: Team 25 > Team > Founding > Small > Solo, by agents then storage), and the
  storage cap is the largest among the paid plans held (`Access.StorageLimit`): Founding with Small keeps
  Founding's 10 agents and Small's 30 GiB. Storage refusals name `domain.StorageUpgradeFor`: the first plan on
  sale with more storage and as many agents (Solo to Small, Small or Founding to Team, Team to Team 25). The migration `allow-team25-plan` cannot be rolled back while a subscription row is on `team25` (it raises, naming the count; deleting or downgrading the row would lock or shrink a paying workspace, and Polar does not redeliver an event it already delivered). Move those subscriptions to another plan in Polar first; `allow-solo-and-small-plans` refuses the same way while a row is on `solo` or `small`. A workspace at its last seat is told to upgrade to the next plan up the ladder Solo, Small, Team, Team 25 that is on sale (`domain.UpgradeFor`); Founding and Team 25 are told to contact us; the switch itself happens in the Polar portal, there is no in-app flow. Over the cap nothing is deleted. Inbound customer mail is exempt (`Store.CheckInboundStorage` lets a paid plan
  through, so it is stored in full and its bytes still count: a bounced customer email hurts the paying
  team's own customers and looks like an outage; the cost is bounded by real mail). The cap still refuses
  what an agent or an import supplies (`Store.CheckStorage`, the importer's guard). There is no agent
  upload or reply-attachment endpoint yet: `CheckStorage` has one production caller, `CheckInboundStorage`,
  and its tests (`TestCheckStorage...`) prove the store function, not an upload route. **Any future
  upload route must call `CheckStorage` before writing and get a test of its own.** Reading, replies
  without new files and export are untouched. The trial and a locked workspace still refuse inbound mail.
- **Import on a paid plan: one check, before any write; then admitted.** The ticket list does not carry
  attachment sizes, so `freshdesk.guardStorage` runs a read-only pass first: the dry-run
  listing and id probing (`listTickets`, `classifyTickets`, which the real run then repeats), then a
  read of each ticket and of its conversations (paged, so at least two calls per ticket), adding up
  the reported sizes of attachments the ledger does not hold yet. It then re-reads the room (the pass
  can take hours) and, if `used + needed` passes the cap, returns `*freshdesk.StorageCapError` (human
  sizes) and writes nothing. A ticket whose read fails is tried `sizingAttempts` times, each with the
  client's own retry and backoff; a persistent failure stops the run before any write. A ticket that
  is gone (404) or forbidden (403) is not retried: it is skipped and listed, as the real import fails
  that ticket and goes on (`Report.StorageCap.SkippedTickets` in a dry run). **No cap check
  after that:** an admitted import is never stopped by the cap, so bytes that arrive meanwhile (inbound
  mail is exempt; uploads and a file added at the source after the pass) may take usage past
  the plan's cap, by whatever arrives while the import runs (the real run lists the tickets again, so tickets
  created at the source during the sizing window are imported without being sized; on a busy account that
  is not small), which is accepted, and there is no partial-import path from the cap (only a full disk still
  stops a run, as before). `--dry-run` reports the same comparison in `Report.StorageCap` without
  refusing. The counter counts logical rows: a file attached twice counts twice although the local
  disk stores it once, which is safe for cost. `import undo` deletes the files, and the triggers
  release the bytes. `Options.PaidStorageBytes` and `Store.WithPaidStorageBytes` are test-only
  seams that shrink the cap of every plan that counts imports (kept as options because an unexported hook would mean threading a
  package-private value through the `store` and `freshdesk` packages).
- `GET /billing` reports (for every plan) `usage.storage_bytes`, `limits.storage_bytes` (null when uncapped) and
  `limits.storage_warn_bytes` (80%: 1717986918 on the trial, 17179869184 on Founding, 85899345920 on Team, 214748364800 on Team 25), the usage at which the web app
  warns. On a paid plan `usage.storage_bytes` is the stored counter, imports included.

### Clock

`httpapi.Config.Now` feeds the store and the auth service. Tests move it across a month boundary
instead of sleeping. The webhook signature check keeps the real clock.

## Trial-ending emails

`internal/trialreminder` (started by `serve` when billing and outgoing mail are both configured) mails the
active admins of a trial workspace twice: from three days before `trial_ends_at`, and from midnight of the
day it ends in the workspace's timezone (`workspaces.timezone`). A pass runs every 5 minutes. It lists the
workspaces whose trial ends within three days (`PrivilegeTrialReminder`, ids only) and does the rest in each
workspace's scope: the plan is read with `store.WorkspaceAccess`, so a workspace that pays or is locked gets
nothing; a workspace first seen on its last day gets only the second email.

Idempotence is a row in `workspace_trial_reminders`, one per admin, kind and trial end. The row is inserted
(`claimed`) and committed before the mail is sent, so two servers or a restart cannot send one twice; the
send then settles it `sent`, or `rejected` when the relay refuses the address for good. A failure that may
pass deletes the claim, so the next pass retries. A crash between the claim and the send loses that one
email, never duplicates it. The trial end is part of the key on purpose: an operator or an import that moves
it makes the old email untrue, and the new end gets its own two. The emails go from the platform address with
`Reply-To` set to the support address; they carry no unsubscribe link, because they are about the admin's own
workspace. There is no other mail opt-out in the server to respect: `agents.results_email` is the weekly results
email's own switch and does not apply. Tests: `trialreminder/trialreminder_test.go` (real PostgreSQL, a fixed clock).

## Retention of locked workspaces

A workspace that stays locked (no entitled subscription or comp grant, trial over) for 12 months is
hard-deleted, after its admins got an email at least 30 days before. Cloud only: `serve` starts the job
when billing is configured, and `collie retention plan|run` refuse without billing, so self-hosted
never deletes.

- **Lock start** is `domain.LockedSince`: the latest end among `trial_ends_at`, each subscription that
  ever gave access (`ended_at`, canceled period end, or last change for unpaid states; abandoned
  checkouts do not count) and each ended comp grant (`until`, or `revoked_at`). An end ahead of our clock
  counts as now, never skipped. `store.LoadAccessHistory` supplies the ended grants.
- **Floors** (`domain.RetentionLockStart`): the lock never starts before `domain.RetentionReleasedAt` (the
  release of this feature) nor before the latest `workspace_trial_changes.changed_at`. So a trial end set
  into the past, or a backfill, cannot make a workspace due early: it gets 12 months from the change.
- `retention.Decide` is the one decision: notice from lock start + 12 months - 30 days; delete from lock
  start + 12 months and only when `workspaces.retention_notice_sent_at` is at least 30 days old and not
  older than the lock. A job that was down sends the notice late and the delete waits 30 days after it.
  Gaining access again clears the notice; a notice from an earlier lock is cleared or replaced.
- **Notice**: every admin gets one email from `noreply@MAIL_FROM_DOMAIN` through `SMTP_*`, never through
  the workspace's own channel. `workspace_retention_notices` records per admin (agent id, no address) who
  was reached or refused for good (5xx), so a partly failed pass never mails an admin twice. The 30 day
  clock starts when no admin is left to mail and at least one was reached. Without SMTP or
  `MAIL_FROM_DOMAIN` nothing is sent and so nothing is ever deleted (logged as an error each pass).
  "Reached" means the relay accepted the message (SMTP 2xx); an asynchronous bounce is not seen.
  The email says where to export: Settings, or `GET /api/v1/export`. The in-app banner with the
  deletion date belongs to phase 06 and must ship before the first notice (about 2027-09).
- **Fail-safes** (an irreversible job):
  - `RETENTION_DELETE=on` turns deletion on; unset or `off`, the pass sends notices and logs what it would
    delete (`held back` in the result). `retention plan` works either way.
  - `RETENTION_MAX_DELETIONS_PER_DAY` (default 5, `0` deletes nothing) caps deletions in any rolling
    24 hours, counted in `retention_deletions` (one row per deletion: id, slug, time; the slug is the workspace's address, usually a company name, and stays after the deletion).
  - Before each deletion Polar is asked (`GET /v1/subscriptions/?external_customer_id=<workspace id>`)
    whether the workspace has a paid subscription. A paid one, a Polar error or a missing client keeps the
    workspace and logs an error.
  - Decisions use the database clock (`SELECT now()`); a pass refuses to run when it differs from the
    application clock by more than 5 minutes (`ErrClockSkew`).
  - `collie retention run` needs `--yes`; read `retention plan` first.
- **Settings never stop `serve`.** A bad `RETENTION_DELETE` or `RETENTION_MAX_DELETIONS_PER_DAY` is logged as an
  error (variable name, not the value) and the job runs with deletion off; the CLI is strict and refuses.
  `retention plan|run` follow the same billing decision as `serve` (`billingAtStart`): while the build has no
  locked screen, billing is off and both refuse.
- **Delete** runs in one transaction under `FOR UPDATE` on the workspace row (the notice step takes only
  `FOR NO KEY UPDATE`, so a payment webhook is never blocked by a slow mail relay): the workspace
  directory is renamed to `<attachments>/.trash/<workspace id>-<unix time>` (atomic), then the row is
  deleted (cascade) and recorded in `retention_deletions`. When the transaction does not commit, the
  directory is renamed back, but only while the workspace row still exists (a commit that reached the
  database and failed on the way back leaves the files in the trash to be purged). A workspace that lists
  attachments in the database but has no directory in the storage (wrong `ATTACHMENTS_DIR`) is not deleted.
  After a crash between the rename and the commit, each pass moves a trash entry older than one hour back
  when its workspace row still exists, and never purges such an entry.
  Runbook: if the log says a trash entry "could not be restored", the workspace directory already exists
  (the customer paid and uploaded files after the crash). Merge the two by hand
  (`cp -an .trash/<id>-<unix>/. <id>/`, then remove the trash entry); the entry stays and the error repeats
  hourly until you do. Each pass purges trash entries older than 30 days, so an operator can undo a
  deletion for 30 days by renaming the directory back and restoring the database rows from a backup.
- Deleted data stays in the nightly database dumps and the attachment volume backup until they expire
  (collie-01 backup retention). Restoring one workspace from a full dump is a manual job.
- `collie retention plan` prints `action slug id locked_since notice_at delete_at` per workspace to act
  on and changes nothing; `retention run --yes` does one pass. The job runs at start and hourly. The
  hourly list is pre-filtered in SQL: a workspace with an entitled subscription or a comp grant in force
  is not evaluated.
- Platform-level reads and the delete use `PrivilegeRetention`. The log line of a deletion carries workspace
  id, slug and counts, no addresses.

## Operator commands: trial end and complimentary plan

Run on the server shell (`docker compose exec server /app/collie ...`).

- `collie trial offer` / `trial offers` / `trial offer revoke` (operator guide: docs/self-host/trial-offers.md)
  make a one-time link an admin accepts. Table `trial_offers` stores only the token's SHA-256; state is
  derived (accepted, revoked, expired by `expires_at`, else open). Accepting goes through the same
  `setTrialEndTx` as `trial set`, so `workspace_trial_changes.changed_by` reads `trial offer <id> accepted
  by <admin>`. The end becomes `max(trial_ends_at, now + 14 days)`: never shortened; the offer is spent
  either way. `GET /api/v1/trial-offer` and `POST /api/v1/trial-offer/accept` are on `lockedAllowed`.
  The token is looked up in the session's workspace first; only when absent, `PrivilegeTrialOffer`
  tells "another workspace" from "unknown" without returning anything else. The funnel event
  `trial_offer_accepted` carries only the workspace id and `extended`.
- `collie trial set --workspace <slug> --ends <RFC3339>` sets `trial_ends_at`, prints the old
  and new value and records who changed it, when, and from what to what in `workspace_trial_changes`
  (`--by`, default the OS user). It never touches `trial_extended_at`. Undo a mistake by running it again.
- `collie plan grant --workspace <slug> --plan team --until <RFC3339|forever> [--by <name>]` puts
  a workspace on a complimentary Team plan: no payment, no trial clock. `plan revoke --workspace <slug>`
  ends it, and the workspace is locked again once its trial is over.
- A grant is a row in `workspace_comp_plans` (who, when, until, who revoked and when); at most one is in
  force, and a new grant replaces it. `store.LoadSubscriptions` returns it as a subscription
  (`comp:<id>`; `active` when forever, `canceled` with the end as period end otherwise), so
  `domain.NewAccess` treats it as paid. It is not a Polar customer: do not use checkout or the portal
  for such a workspace. Images older than this table ignore it, so a rollback past it drops the plan.
- `plan grant` reports what happened to the grant in force: replaced (still running) or expired (past
  its end). `workspace_comp_plans.revoke_reason` keeps `revoked`, `replaced` or `expired`. Two grants at
  the same moment: one wins, the other fails with a clear message. `plan revoke` takes no `--plan` or
  `--until`.
- `GET /api/v1/billing` returns `complimentary` and `complimentary_until` for such a workspace. The web
  billing page shows "Complimentary Team plan (until ...)" and hides Manage billing; checkout answers
  409 `already_subscribed` without a portal hint.
- A sandbox (docs/user/sandbox.md) holds a complimentary `team25` plan with `granted_by='sandbox'` so
  that no trial clock or seat cap runs on it; its storage cap stays a trial's (`Subscription.Sandbox`,
  2 GiB on Cloud), since it is free. It is no customer: it records no sign-up, trial, milestone
  or funnel event, and every count of workspaces leaves it out (`sandbox_of IS NULL`).

## Founding slot cap

`domain.FoundingSlots` (10) limits the Founding plan. A slot is a Polar subscription of the Founding
product in status active, trialing or past_due. The count comes from Polar (`GET /v1/subscriptions/`
with repeated `status` parameters, `pagination.total_count`), not from the local database, because a
buyer of the static checkout link has no workspace and the webhook ignores that event.

- State lives in API memory: unknown until the first refresh succeeds, then taken plus the archive flag.
  Refreshes run once at start (background, `serve.go`) and after every signature-verified subscription
  webhook for the Founding product, including events ignored for lack of a workspace. A failed refresh
  is logged and never changes the webhook answer.
- Closed means taken >= 10 or the product is archived at Polar. At the cap the server archives the
  product (`PATCH /v1/products/{id}`), the hard stop for every checkout path. Closing is one-way: nothing
  unarchives, even when a subscription later ends. Reopening is a manual unarchive in Polar plus a restart.
- Unknown counts as open in the app; the Polar archive is the hard stop. `GET /api/v1/founding` (public,
  memory only) reports `taken: null` while unknown.
- Trap: two buyers who pay at the same moment at slot 9 both get in (11 of 10). Accepted.
- Trap: if the archive call fails, the app is already closed but the checkout link stays live until the next
  Founding event or restart retries it. The token needs the product write scope.

## Changing a plan price

1. In Polar, add the new price to the plan's existing product and archive the old price
   (`PATCH /v1/products/{id}` with only the new price archives the ones left out).
2. Before that, list the subscriptions on the product. A subscription keeps the price it was bought at,
   so an archived price still renews; say so to the owner when one exists.
3. Never create a new product for a new price and swap the `POLAR_PRODUCT_*` id. The webhook maps
   events by product id, so a subscription on the old product would be "not sold here" and lose its plan.
4. Change the price shown in `web/src/features/settings/plan-options.ts` and `docs/user/billing.md` in the
   same release, and deploy soon after the Polar change: until then the app shows the old price, while
   Polar's checkout page shows the new one before anyone pays.

## Reconcile with Polar

`collie billing reconcile [--dry-run]` compares every subscription of the Polar organization with
`workspace_billing`. It is the safety net for a lost webhook and for the operator alert that fires
only once per process. Run it from the server shell like the other operator commands; it needs the
same `POLAR_*` variables as `serve` (and `BILLING_ALERT_EMAIL`, `SMTP_*`, `MAIL_FROM_DOMAIN` for the mail).

- It lists all subscriptions first (`GET /v1/subscriptions/`, 25 a page, `sorting=started_at`, the stable sort Polar offers (it has no `created_at` sort); every page;
  a listing reply may be up to 8 MiB because items embed product and customer). A failed page, or a reply
  without `pagination`, fails the command (non-zero) before anything is written, so a partial list never
  makes a live subscription look gone.
- Write path: `store.ApplySubscription`, the webhook's own path. The same rule orders both: a row is
  replaced only by a subscription whose `modified_at` is not older, so a late reconcile cannot undo a
  newer webhook and a late webhook cannot undo a newer reconcile. The webhook id recorded is
  `reconcile:<subscription>:<modified_at>:<product>`, so running twice applies once.
- Applied: Polar's `modified_at` is newer than the stored `source_modified_at`, the same but the stored
  row has no product yet (a row from before `polar_product_id`), or the subscription
  is paid at Polar and was never stored. A subscription that was never stored and grants nothing
  (ended, unpaid) is skipped.
- Reported, never written: an `active` or `past_due` subscription with no workspace (no external id,
  or, for a product sold here, an id that matches no workspace), and a subscription stored as paid that Polar no longer
  lists. Subscriptions of products not sold here are ignored.
- Any applied or reported item sends one summary mail to `BILLING_ALERT_EMAIL` (the unmatched buyer's
  email is in the mail, not in stdout). A run that finds nothing prints `in sync` and sends nothing.
  An unmatched payment is reported on every run until someone resolves it. Without the alert
  configuration the command only warns on stderr; a mail that fails to send exits non-zero, after
  the changes were applied.
- Every change line and the mail show what the store did: `applied`, `stale` (a newer webhook won in the
  meantime), `duplicate`, `failed` or `not attempted` (after a failure). The summary counts match. When an
  apply fails midway the partial report is still printed and mailed, then the command exits non-zero.
- `--require-alert` makes the command exit non-zero when `BILLING_ALERT_EMAIL`, `SMTP_HOST` or
  `MAIL_FROM_DOMAIN` is missing, even with nothing to report. The production timer passes it; self-hosters
  keep the default.
- `--dry-run` prints what it would apply and report, writes nothing and sends nothing.
- `PrivilegeBillingReconcile` reads all workspace ids and stored Polar rows in one repeatable-read
  read-only transaction; the writes are scoped.
- Infra: run it daily, for example a timer on the cloud host that runs the command in the server
  container. It is not wired by this repository.

Verified against the Polar sandbox (listing shape, pagination fields, apply, second run applies
nothing) with a free sandbox product and a free subscription created through the API.

## Sandbox end-to-end: why there is none

A Playwright journey that buys Founding at the Polar sandbox checkout cannot run unattended. The
checkout fills and validates (address, Stripe card `4242 4242 4242 4242`), but "Subscribe now" then
stops: Stripe's invisible hCaptcha frame answers "Please try again" and no confirm request is sent
(only a `PATCH /v1/checkouts/client/<id>` and a beacon to `r.stripe.com`). Observed from the cook
host with headless Chromium and with headed Chrome under Xvfb. The card fields are reachable: they
are inputs named `number`, `expiry` and `cvc` inside one Stripe frame titled "Secure payment input
frame". Passing the captcha would mean evading a bot check, so the journey was not built. What the
sandbox does support without a browser: a free product and `POST /v1/subscriptions/` with a customer
whose `external_id` is a workspace id, which is enough to exercise `collie billing reconcile` against
the real API.
