# Outbound webhooks

Decisions and traps behind the webhooks a workspace sends conversation events to (#336). What a team
sees is in [the user guide](../user/webhooks.md).

Code: `domain/webhooks.go`, `store/webhooks.go` (settings and secrets), `store/webhook-deliveries.go`
(claim, finish, resend, prune), `store/webhook-event.go` (the body), `webhooks/` (sender, worker, the
email), `httpapi/webhook-handlers.go`, `mcpserver/tools-webhooks.go`, the triggers in
`migrations/20270102100000-webhooks.up.sql`.

## Events are queued by database triggers

Conversations are created, assigned and moved between statuses in many places, and a new one is easy
to write. A trigger queues the event in the same transaction as the change, so no path can miss one
and a rolled-back change sends nothing. The trigger stores ids and what changed, builds no body and
calls nothing; a workspace without an enabled webhook pays one index lookup.

- **An importer's transaction sends nothing** (`app.status_source = 'import'`, `store.MarkImportWrites`).
  A new import or bulk rewrite that is not marked floods the receiver;
  `TestImportsSendNoWebhooks` guards the ones there are.
- The triggers run after `conversation_status_changes_record` (name order), whose newest row says who
  changed the status (`changes.status.by`).
- A conversation that starts in Spam is announced as `conversation.created` when it first leaves it.
- A sandbox is refused twice: by `sandboxRoutes` and by a trigger on `webhooks`.

Row-level triggers were kept after measuring a bulk status change of 50 with 0, 1 and 10 webhooks
against no trigger (`TestWebhooksAddLittleToAChange`, [performance](performance.md#outbound-webhooks)).

## The body is frozen before the first try

The worker builds the body from the conversation as it is then and commits it before sending, so every
retry and every "Send again" sends the same bytes under the same `webhook-id`. The format is public:
fields are only added (`version` 1).

Turning **Include what the customer wrote** off is applied when a body is sent, not by rewriting the
queue: a retry or a resend drops the text and keeps the shortened body. So there is no race with a
worker freezing a body at that moment, and the log of a delivery never sent again still shows what was
sent.

## Secrets

Standard Webhooks (`internal/standardwebhooks`), `whsec_` secrets sealed with the server's key ring
(context `webhook:<workspace>:<id>`), shown once when made and when rotated, never read back
([auth](auth.md)). A replaced secret signs for another 24 hours, and so does each one before it that is
still inside its own day (at most 10): a second rotation must not drop the one the receiver is on. A server without a key ring
stores no webhook. `collie config reseal` covers settings only: a key that webhook secrets were sealed
with must stay in the ring.

## Sending safely

The address is chosen by a workspace admin, so the server must not become a way into its own network.

- `aiprovider.NewHTTPClient{Guarded}`: the IP is checked as the connection is dialled, after DNS; no
  proxy, no redirect, TLS 1.2 or later. Saving an address refuses the obvious private ones early
  (`netguard.CheckURL`); the operator's `ai.allow_private_base_urls` turns both off.
- The receiver's answer body is read up to 64 KB and thrown away; only the status or an error code is
  kept, so a webhook cannot read a page for someone. Go's network errors hold the URL: log a code,
  never `err.Error()`. URLs and secrets are never logged.
- The test button is limited to 10 a minute in a workspace, so it cannot scan ports.
- Reading webhooks needs `workspace:update`: an address often holds a key. Pointing one, reading its
  log and resending also need `conversations:read` and `messages:read`, or a role without them would
  read conversations through a webhook.

## Thresholds

Chosen by us, not measured; change them when real use says so.

| What | Value |
| --- | --- |
| Webhooks in a workspace | 10 |
| One try | 10 seconds |
| Tries | 8: at once, then after 1 m, 5 m, 30 m, 2 h, 5 h, 10 h, 10 h |
| `Retry-After` on 429 and 503 | honoured up to 1 hour |
| Turned off | 3 days without a success and at least 10 tries; at once on 410 |
| Never tried | `not_sent` (`expired`) after 3 days |
| In flight | 1 per webhook, 2 per workspace, 8 per process; slow webhooks 1 per workspace, 4 in all |
| Slow | a try of 2 s or more, remembered for 1 hour |
| Log kept | 30 days |

## Sharing the eight slots

One in flight per webhook and two per workspace are not enough alone: four workspaces with hanging
addresses filled all eight slots, and claiming the oldest row first gave a healthy webhook nothing. So:

- webhooks take turns, the one claimed longest ago first (`webhooks.last_claimed_at`);
- a webhook whose try took 2 s or more is slow for an hour (`slow_at`), and slow ones hold at most 4
  slots together. An hour, so an address that answers quickly now and then does not get out of it;
- inside a workspace a slow one holds at most one of its two places: two webhooks on one stuck server
  (the same n8n) left the third waiting 10 s a round.

The email about a webhook that turned off and the expiry of old rows run on their own ticker: a pass
lasts as long as there is anything due, which can be hours.

## Traps

- An older image ignores the tables while the triggers go on queueing. A newer one marks what it never
  tried as expired after 3 days, so a rollback and upgrade does not replay old events.
- `restore-workspace.sh` brings every webhook back off (`restored`) and what waited as not sent: a
  restore must not send again, or to an address removed after the backup.
- The claim counts attempts when it leases a delivery, so a process that dies mid-send still uses one.
