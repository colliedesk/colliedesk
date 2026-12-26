# Customer satisfaction ratings: decisions and traps

Issue #120; the user guide is [docs/user/satisfaction.md](../user/satisfaction.md). Code:
`server/internal/store/satisfaction.go`, `httpapi/satisfaction-page.go`, `satisfaction/texts.go`,
migration `20261130200000-satisfaction`.

## Decisions (owner review 29/11/2026)

- **A rating request is a "tell".** Resolving a conversation that would ask is a status change that
  writes to the customer, so it rides the status notice machinery: `status_notices` and `rating_on` on
  the conversation, `may_tell_customer` in lists, the 403 `permission_missing` for a token without
  `messages:send` (`refuseStatusThatTells`), the agent request preview, the bulk `told` count and
  `notify: false`. One function (`surveysAsked`) decides who is asked; the preview, the gate and the
  scheduling all read it, so a token can never send what the gate did not see.
- **An hour later.** The request is scheduled in the status change's transaction (`scheduleSurveys`,
  only from `UpdateConversation` and the bulk update, never from AI triage or a channel command) and
  sent by a worker (`SendDueSatisfactionSurveys`, every 30 s) while the conversation stays resolved or
  closed. Undo, a reopen, the customer writing again or spam before then cancels it.
- **Cancelling is a trigger** on `conversation_status_changes` (to open, pending or spam), like the
  status notice mark: every writer of a status gets it, a future one included.
- **Email only.** The link must not be in the stored body (see below) and chat adapters send the stored
  body, so a conversation whose replies leave through a chat channel is not asked.
- **7 days.** A conversation sent a request in the last 7 days is not asked again; each resolve after
  that asks again, and each request keeps its own rating (`Message.satisfaction`).
- **30 days.** The links work 30 days; the rating and comment may change until then; Reports count the
  last rating, by the day the request was **sent** (one date for asked and answered).
- **Whom it counts for:** the assignee at the resolve, stored on the request.
- **New workspaces on, upgraded ones off** (migration default).

## Which address the links use

- **The outbox picks it when it sends** (`linkOrigin`, the same for `/r/` and `/f/`): the custom domain of
  the conversation's help center, else the primary's for one served below it, only while the help center
  is open there and the domain's last DNS and address checks passed (`store.CustomerLinkHost`); else
  APP_ORIGIN. A domain just paid for or never opened by a check waits for **Check now** or the daily check.
- **APP_ORIGIN opens every link; a custom domain opens its own workspace's** (`serveCustomerLink`,
  `movedCustomerLink`), also while the help center is off or locked. Another workspace's link, and any link
  on a name no help center has now, answer 307 to APP_ORIGIN and record nothing.
- **The desk's session never reaches a custom domain**, so a team member who opens a link quoted in a
  customer's reply is known there only by `cd_team` (set when they opened the help center from the app),
  which moves them to APP_ORIGIN. Without it their rating counts, as in a private window.

## Traps

- **The token is never stored.** It is HMAC(server secret `satisfaction_survey`, workspace:survey),
  18 bytes; the database keeps its SHA-256 with a `satisfaction:` prefix (a `/f/` token never finds a
  request). The outbox writes the two links into the email when it sends (`withSurvey`), SMTP and
  mailbox alike; the timeline, the API and the export never have them. Rotating the secret ends every
  link.
- **Opening the page records nothing.** Mail scanners open links; only the POST of the button records.
- **A quoted request in a customer's reply shows the links to the team** (inbound mail keeps quotes).
  A POST from a browser signed in to the same workspace records nothing and says so. A team member in a
  private window can still rate: accepted, not prevented.
- **No public address, no request.** `WithSurveyLinks(netguard.LinkableOrigin(APP_ORIGIN, …))` is set
  on both stores (the API's and the workers'); without it nothing is scheduled or sent, and
  `blocked_reason` says `no_public_address`. The workers' store also needs `WithOutbound`, or the
  request's email is saved as failed ("Outgoing email is not configured").
- **A request that fails to send** (a database error, a locked workspace) waits 5, 10, 20… minutes
  (`attempts`) and is given up as `not_asked` after 5 rounds, so it never holds up the queue
  (`TestARatingRequestThatFailsDoesNotHoldUpTheOthers`).
- **A request whose email failed asked nobody.** Reports and the 7-day rule count a sent request only
  while its message has an outbox row that has not failed (`store.SurveyLeftSQL`, as a team reply
  counts); a retry that queues it counts it again.
- **CRLF, NUL, bad UTF-8.** A browser sends a text area's line breaks as CRLF and `maxlength` counts each as one
  character: the comment is normalised to `\n` before it is counted and kept; a NUL is dropped and bytes
  that are not UTF-8 replaced (the database refuses both).
- **Bulk cost.** `surveysAsked` reads candidates and reply routes in a fixed number of queries
  (`emailRoutes`), so a bulk resolve of 50 costs what one does
  (`TestBulkUpdateOfFiftyConversationsCostsNoMoreStatementsThanOneAndStaysInBudget`).
