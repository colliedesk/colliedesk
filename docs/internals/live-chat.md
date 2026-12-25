# Live chat: the team answers in the help chat

Decisions and traps behind **Answer live** on a help chat channel (issue #124, migration
`20261130300000-live-chat`). What people see is in [help-chat.md](../user/help-chat.md#answer-live).

## A mode of help chat, not a channel of its own

Live chat is `help_chat_channels.live`. The widget, the chat's cookie (`ai_chat_sessions`), the
hand-off and the conversation are the help chat's; only the durable record of a live chat is new
(`live_chats`, one per session that asked for a person, so the `ai` package keeps sole ownership of its
tables). With the AI off and live on the chat runs person first: `openHelpChat` opens the routes while
the AI chat is active **or** live is on, and a hand-off with no chat yet starts the session
(`ai.StartChatAtHandoff`, no turn; such a session is left out of every AI chat list and count).

## Long-poll and LISTEN/NOTIFY, not SSE or WebSocket

Two held requests: the visitor's `GET /chat/live?wait=1` (at most 25 s, and at most half of
`store.LiveVisitorHere`, so a visitor who keeps polling never looks gone) and the team's
`GET /api/v1/live-chats?wait=` (at most 25 s; MCP holds 20). A writer runs
`pg_notify('colliedesk_live', '<workspace>:<conversation>')` in its own transaction, so a rollback
wakes nobody. One `LISTEN` connection per process (`livechat.Hub`, `DB.ListenPayload`) wakes the
waiters of that conversation and of the workspace; a waiter holds no database connection and reads
again under row-level security once woken, so a payload holds ids only. A waiter registers before
it reads (`Hub.Subscribe`), so a commit between the read and the wait still wakes it. The hub caps a
process at 5,000 waiters (503 with `Retry-After`). An AI draft's wait (`?wait=` on one draft) is a
waiter too, keyed `draft:<id>`: a `<workspace>:draft:<id>` payload wakes it alone, never the team's
list, and past the cap that wait reads every 250 ms instead of failing ([ai.md](ai.md#reply-drafts)). After a lost connection it listens again with a
backoff and wakes everyone (`ListenPayload` calls back with an empty payload each time it listens).
Each answer is complete JSON: no proxy setting (buffering, HTTP/2) matters, unlike SSE.

## The fallback carrier

Help chat is a fallback type ([channels.md](channels.md)): `ReplyTo` is the session identity
(`help_chat_session`, recorded on the help chat channel at the hand-off), `RepliesVia` is email.
`Prepare` delivers into the chat when the conversation (or one merged into it) has a live chat going,
its visitor polled in the last 40 s, and the reply has no Cc and no file; otherwise `DeliveryFallback`
with a reason (`not_live`, `visitor_left`, `cc`, `files`). An old help chat conversation has no session
identity, so it goes by email as before, never `no_recipient` from the chat. The first reply in the
chat sets `answered_at/by` and assigns an unassigned conversation (`AnswerLiveIn`, after the reply's
insert, so the conversation lock follows the numbering lock as `presence.md` requires). `Send` marks
the reply sent once the open chat showed it (`seen_through`), defers itself every 5 s until 2 minutes
(`store.LiveUnseenFor`), then answers `OutcomeFallback` (`not_seen`): one email per reply, the carrier's
rules, a trial's refusal makes it `failed`. A visitor without an email who left gets `no_recipient`
from email; once they give one (`POST /chat/live/email`) the reply is retryable.

On a trial the reply into the chat is allowed: it reaches only the browser that wrote into the widget
on an allowed origin, so the spam-relay risk the trial rule guards against does not apply. The email
that continues the chat keeps the trial rule.

## UNLOGGED presence: a duplicate, never a loss

`live_chat_visitors` (seen, typing, `seen_through`) and `live_chat_agents` (who of the team waits) are
`UNLOGGED`, like `conversation_presence`: true for seconds, emptied by a crash, refilled by the next
poll. A crash that loses `seen_through` makes the 2-minute rule email replies the chat already showed:
a duplicate email, never a lost reply. Accepted. They are never exported; `live_chats` is
(`live-chats.ndjson`). A chat ends by the visitor (`End chat`) or by itself 30 minutes after its
visitor was last seen (the AI worker's sweep, `sweepChats`), or when live answers are turned off; a chat session with a live chat going is never
deleted by the 90-day transcript sweep and is found past the AI's 30 days.

## Who is around

An app tab or an agent token that called `GET /api/v1/live-chats` in the last 60 s. A hand-off then
starts as `waiting`, unless 20 chats of the workspace already wait (then `email`). An AI agent's
token counts as the team: accepted, and the 2-minute rule covers silence.

## Merges

Every read follows `conversations.merged_into_id` (at most 8 steps), so a merge never strands a
visitor. An email a visitor gives that another contact has merges the chat's contact into it, by the
channel (`contact_merges.merged_by_channel_id`), undone like any merge.

## Limits

Lines: 2,000 characters, 120 in 10 minutes per chat (the `live` scope's `RateLimits`, apart from the
hand-off's 5 an address), 20 a minute per address; typing at most once in 2 s per chat; 2 held waits a
chat and 4 an address; emails 5 a minute an address.

## The AI never talks over a person

`POST /chat/turns` answers 409 `live_chat` while a live chat goes on, and AI's auto-send holds stop as
`agent_replied` on its conversation (`auto_answer.go`, `store.SendAutoAnswer`). Drafts for the team still
come.

## End-to-end windows

An e2e build (`//go:build e2e`, `cmd/collie/e2e_chat.go`) shortens the two windows with
`COLLIEDESK_E2E_LIVE_HERE_SECONDS` and `COLLIEDESK_E2E_LIVE_UNSEEN_SECONDS`; a release has no knob.

## Rollback

Revert, and before the old image starts move what it cannot send out of the queue, as the owner role:

```sql
UPDATE channel_outbox SET status='failed', last_error_code='channel_reverted',
    last_error='Live chat was turned off by a rollback; retry to send by email.'
WHERE channel_type='help_chat' AND status='queued';
```

A person then retries them: on the old image a help chat sends nothing itself, so the retry routes
them by email (`retryDelivery` takes the conversation's reply route, the carrier). The down migration
drops the live chat tables and columns; messages and conversations stay.

## Traps

- **reachable runs before Prepare.** `enqueueReply` checks the recipient's `ReplyTo` identity before it
  calls `Prepare`, so help chat's `ReplyTo` is the session identity; the email check runs on the carrier.
- **The outbox fails an off channel before Send.** For a fallback type the worker moves the row to the
  carrier instead (`FallBackDelivery`), or a queued chat reply would fail `channel_off`.
- **The cookie in a frame.** On plain HTTP the widget's cookie is `SameSite=Lax` without `Partitioned`,
  so a frame on another site never sends it back: test the widget from a same-site page
  (`localhost:<another port>`). Production (HTTPS) sets `SameSite=None; Partitioned`.
- **A deploy runs both images side by side.** The old image's outbox worker may claim a queued `help_chat`
  delivery and fail it ("does not send replies through help_chat"); a person's Retry then sends it (into
  the chat while the visitor is there, else by email). Visitor lines and drafts are bounded as before: an
  automatic AI draft per line is capped per conversation and day (`automaticDraftsPerConversation`).
- **A visitor never rewrites an address.** `POST /chat/live/email` fills an empty address only (409
  `email_set` otherwise), or merges into the contact that has it; a merged contact's identities still
  reach the chat (`replyRecipient` reads the identities of contacts merged into the recipient).

