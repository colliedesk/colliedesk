# Webhooks: tell another system when a conversation changes

A webhook sends a message to an address you choose when a conversation is created, assigned, changes
status or gets a reply from the customer. Use it to keep a CRM, a chat room or a spreadsheet up to
date without checking the inbox.

Only admins (the `workspace:update` [permission](roles-and-permissions.md)) see webhooks: an address
often holds a key. Adding or changing one, reading its deliveries and sending again also take
permission to read conversations and messages (`conversations:read`, `messages:read`), because that is
what the address receives. A workspace has at most 10 webhooks.

## Add a webhook

1. Open **Settings → Webhooks** and select **Add webhook**.
2. Paste the **Address (URL)**. In n8n it is the address of a **Webhook** node; in Zapier choose
   **Webhooks by Zapier** with the trigger **Catch Hook** and copy its address.
3. Under **Send when**, keep the events you want.
4. Leave **Include what the customer wrote** off unless the other system needs the text.
5. Select **Add webhook**. Copy the **Signing secret**: it is shown only once.
6. Select **Send test**. The test sends a made-up conversation and says what the address answered.

The address is a public `https` address, on port 443 or a port from 1024. A self-hosted server can
reach addresses on its own network when its operator
[allows private addresses](../self-host/environment-variables.md#private-addresses).

## What is sent, and when

| Event | `type` | Sent when |
| --- | --- | --- |
| A conversation is created | `conversation.created` | A customer writes in, or a person or an AI agent opens a conversation, on any channel |
| It is assigned or unassigned | `conversation.assigned` | The assignee changes, by a person, a [rule](rules.md), AI or any other way; also right after `created` when it starts with an assignee |
| Its status changes | `conversation.status_changed` | The status changes: open, pending, resolved, closed or spam |
| The customer replies | `conversation.customer_replied` | The customer writes again in a conversation. The message that opened it is not a reply |

One change can send more than one event: a customer who writes into a resolved conversation sends
`conversation.customer_replied` and `conversation.status_changed`.

Not sent:

- Nothing from an import from Freshdesk or Help Scout, or from undoing one.
- Nothing for a conversation in Spam, except its status changing into and out of Spam. A conversation
  that started in Spam is sent as `conversation.created` when it first leaves it.
- Nothing from a [sandbox](sandbox.md), which has no webhooks.
- Nothing about changes made while a webhook is off.

## The message

The address gets a `POST` with a JSON body:

```json
{
  "id": "6f0d0b0a-7c1e-4d0e-9a55-2f6f7d1a9c3e",
  "type": "conversation.status_changed",
  "version": 1,
  "created_at": "2026-12-26T03:04:05.123456Z",
  "workspace": {"id": "…", "slug": "acme", "name": "Acme"},
  "data": {
    "conversation": {
      "id": "…",
      "ref": "#1042",
      "subject": "Refund for my order",
      "status": "open",
      "priority": "normal",
      "channel": "email",
      "tags": ["refund"],
      "assignee": {"id": "…", "name": "Sam", "email": "sam@acme.example"},
      "group": {"id": "…", "name": "Billing"},
      "contact": {"id": "…", "name": "Kim", "email": "kim@customer.example", "organization": null},
      "url": "https://app.colliedesk.com/conversations/…",
      "created_at": "2026-12-25T10:00:00Z",
      "updated_at": "2026-12-26T03:04:05Z"
    },
    "changes": {"status": {"from": "resolved", "to": "open", "by": "customer"}}
  }
}
```

- `data.conversation` is the conversation as it was when the event was first sent, usually seconds
  after the change. `assignee` is `null` when nobody has it, and `group` is `null` when it is in no
  [group](groups.md). Moving a conversation to a group that its assignee is not in unassigns it, and
  sends `conversation.assigned`.
- `data.changes` is what changed. On `conversation.status_changed`, `status` has `from`, `to` and `by`:
  `agent`, `token` (an AI agent or the API), `customer`, `rule`, `command`, `auto_close`,
  `auto_answer`, `auto_answer_silent` or `customer_feedback`. Check `by` if your system also changes
  statuses, so the two do not answer each other forever. On `conversation.assigned`, `assignee` has
  `from` and `to`, each a person or `null`.
- `data.message` is there on `conversation.customer_replied`: its `id` and `created_at`. With
  **Include what the customer wrote** on, also `body` (plain text, the first 64 KB) and `truncated`.
  Files, private notes and HTML are never sent. Once you turn it off, nothing carries that text any
  more, not a retry and not **Send again**.
- The subject, the customer's name and email are always sent. The subject of a chat is the start of
  the customer's first message.
- Fields are only ever added. A change that would break a receiver gets a new `version`, which you
  choose.

## Check that a message is from Colliedesk

Each request is signed the [Standard Webhooks](https://www.standardwebhooks.com) way, with the headers
`webhook-id`, `webhook-timestamp` and `webhook-signature`. Use a Standard Webhooks library with the
signing secret as shown (`whsec_…`), and give it the body exactly as it arrived, before reading the
JSON.

Node (`npm install standardwebhooks`):

```js
import { Webhook } from "standardwebhooks";

const webhook = new Webhook(signingSecret); // the whsec_… value
const event = webhook.verify(rawBody, request.headers); // throws when it is not genuine
```

Python (`pip install standardwebhooks`):

```python
from standardwebhooks.webhooks import Webhook

webhook = Webhook(signing_secret)  # the whsec_… value
event = webhook.verify(raw_body, request.headers)  # raises when it is not genuine
```

The library also refuses a message whose timestamp is more than a few minutes old.

**New secret** in a webhook's menu makes another one. The old secret keeps signing for 24 hours, so
nothing breaks while you change it in your system; this holds for each old secret if you make more than
one in a day.

## When the address does not answer

Any answer from 200 to 299 within 10 seconds counts as delivered. Redirects are not followed. Anything
else is tried again after 1 minute, 5 minutes, 30 minutes, 2, 5, 10 and 10 hours: 8 tries over about
28 hours. An answer of 429 or 503 with `Retry-After` waits at least that long (up to an hour), or until the next try above if that is later.

Because of retries, an event can arrive twice or out of order. Use `id` (the same as the `webhook-id`
header) to drop repeats and `created_at` to order them.

Answer fast and do the work afterwards. An address that takes 2 seconds or more to answer shares fewer
sending places with other slow ones, so its events can arrive later.

A webhook turns itself off when:

- nothing got through for 3 days (and at least 10 tries), and the admins get one email when the server
  can send mail;
- the address answers 410 (gone);
- the workspace is restored from a backup. Check the address, then turn it on.

Its page says why. **Turn on** sends changes from then on.

## Deliveries

A webhook's page lists what was sent in the last 30 days, with each try, the answer and **What was
sent**. **Send again** sends one event again with the same `id` (one still waiting for its next try goes now); **Send all failed again** queues every
failed and unsent one, after your system is back. Test messages are left out of it.

An event is not sent, and stays in the list, when the webhook was turned off while it waited, when the
workspace was locked, or when it waited more than 3 days without a first try (the server was down).

## Turn off or delete

**Turn off** pauses a webhook: what waits is marked not sent, and changes made while it is off are not
sent. **Delete** removes the webhook and its deliveries for good.

## Export

The [workspace export](export.md) holds your webhooks, without their secrets or deliveries.

## For developers and AI agents

An agent lists webhooks, and one's deliveries, with `colliedesk_webhooks_get`; adds, edits, turns on
or off and rotates a secret with `colliedesk_webhook_save`; tests and sends again with
`colliedesk_webhook_send`; deletes with `colliedesk_webhook_delete` ([MCP](mcp.md)). The token needs
`workspace:update`; creating, editing, turning on or off, reading deliveries and sending again also need
`conversations:read` and `messages:read`. Setting one up takes two calls: save, then a test.

The API is `GET` and `POST /api/v1/webhooks`, `PATCH` and `DELETE /api/v1/webhooks/{id}`,
`POST /api/v1/webhooks/{id}/secret`, `POST /api/v1/webhooks/{id}/test`,
`GET /api/v1/webhooks/{id}/deliveries` and `POST /api/v1/webhooks/{id}/deliveries/resend`. The message
body is the `WebhookEvent` schema of the
[API contract](https://github.com/colliedesk/colliedesk/blob/main/contracts/openapi.yaml).
