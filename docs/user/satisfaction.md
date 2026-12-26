# Customer satisfaction ratings

An hour after your team resolves a customer's conversation, Colliedesk can email them one question:
was the help **Good** or **Bad**? One click answers it, and they may add a comment. You see the answer
on the conversation and, per team member and period, in [Reports](results.md#customer-satisfaction).

## Turn it on or off

**Settings → General → Customer satisfaction**, with the Update workspace settings permission. A
workspace created after ratings shipped starts with them on; one that existed before starts with them
off, so an upgrade never starts emailing your customers by itself.

Turning ratings off cancels the requests still waiting for their hour. Links already sent keep working
until they expire, so a customer never lands on an error page.

The section says when nothing can go out even though ratings are on:

- **No email channel**: connect or turn on an email channel ([email channel](email-channel.md)).
- **No public address** (self-hosted only): the links must open on your server's address. Set
  `APP_ORIGIN` to an address your customers can reach ([environment variables](../self-host/environment-variables.md)).

## When a customer is asked

The team sets an **open or pending** conversation to **Resolved** or **Closed**, and an hour later,
while it is still resolved or closed, the customer gets the email. Closing a resolved conversation asks
nothing more.

The customer is **not** asked when:

- the conversation was resolved quietly: **Resolve without telling the customer**, or `notify: false`
  through the API and MCP;
- it is reopened, moved back to pending, undone or marked spam before the hour is over (the request is
  cancelled, and the conversation says so);
- your team started it, it was imported, or it is a problem report;
- nobody on your team replied yet;
- the customer has no email address, or the conversation's replies go through a chat channel (Zalo, help
  chat without email): ratings are sent by email only;
- the conversation was already asked in the last 7 days (a customer who writes "thanks" and is resolved
  again is not asked twice).

Because the email goes to the customer, **Resolve** says **Resolve and tell** on a conversation that would
ask, with **Resolve without telling the customer** under the arrow. The toast says when the request goes,
and **Undo** cancels it.

## What the customer sees

The email is a reply in the conversation's thread, from your email channel, in the language of your
primary help center (English without one). It names the subject and carries two links, **Good** and
**Bad**. The request on your timeline shows the same words without the links: nobody on your team can
rate a conversation for the customer.

The link opens a page with your team's name, on the [custom domain](knowledge-base.md#custom-domain) of the
conversation's help center while that domain works, else on your server's address (the domain's last check
failed, the help center is off, or the workspace is on its trial). A help center without a domain of its own
uses the primary's. Links already sent keep opening on either address until they expire, also after you turn
the help center off. If you remove the domain, leave its DNS as it is for 30 days: the links then lead on to
your server's address. Opening the page records nothing (a mail
program may open links to check them); one press records the rating. Then the customer may write a
comment (up to 1,000 characters), edit it, or change the rating. For 30 days after the email they can
come back; after that the link says it no longer works and names no team. A browser signed in to your
workspace records nothing on your server's address: ratings come from customers, not from your team. Your
sign-in does not reach a custom domain, so a link quoted in a customer's reply can record a rating there: do
not press it for the customer.

## On the conversation

The header shows **Rated Good** or **Rated Bad** once the customer answered; it links to the request on
the timeline. The timeline shows each request: when it goes, that it went (with its delivery state, as
any reply), the rating with the customer's comment, or why it was not sent. A conversation asked twice
shows both.

## Who a rating counts for

The team member the conversation was assigned to **when it was resolved**. A conversation nobody was
assigned to counts as **Unassigned**. Reassigning it later does not move the rating.

## Who can see ratings

Everyone who can read conversations sees the rating and comment on a conversation. Every role sees the
per-member numbers in Reports, as with the rest of Reports. A share link of Reports shows the totals only,
never the team's names.

## Find conversations by rating

Click a number in Reports: the inbox opens with the conversations it counts. A saved view keeps a
rating filter too.

## For developers and AI agents

- `PATCH /api/v1/workspace/satisfaction` with `{"enabled": true|false}` (`workspace:update`); the state is
  `satisfaction` in `GET /api/v1/auth/me`. MCP: `colliedesk_workspace_settings_update` (`ratings`), and
  `colliedesk_workspace_settings_get` (`ratings`).
- A status change that would ask a customer needs `messages:send`, like one that tells them in their chat;
  a token without it is refused with the fix (`notify: false`).
- `GET /api/v1/conversations?satisfaction=bad` (also `good`, `unrated`, `asked`, `none`), with
  `rated_after` and `rated_before`; MCP `colliedesk_inbox_search` takes the same.
- `satisfaction` on a conversation and on its request message; `colliedesk_conversation_get` and
  `colliedesk_inbox_search` carry it (the comment is customer text, under `untrusted_customer_content`).
- The export has `satisfaction-surveys.ndjson` ([export](export.md)).
