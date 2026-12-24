# Help center requests

Your help center can take requests the way a Freshdesk portal does, without sending your customers
anywhere else: a **Submit a request** page (email address, subject, description and up to 5 files)
and **My requests**, where a customer signs in with a one-time email link and sees the requests sent
from their address, their status and your replies. There is no password.

A request becomes a conversation only once its sender **confirms their address** from the email the
help center sends them. Until then it waits, outside the inbox; one not confirmed within 7 days is
deleted. A confirmed request is a normal conversation, and a Colliedesk Cloud **trial** can reply to
it: the sender proved the address, so the trial's "customer wrote first" rule passes (a [web
form](web-form.md) cannot prove it, so the trial refuses replies there).

It works the same on self-hosted installs and on Colliedesk Cloud. It needs a server that sends email
([outgoing email](../self-host/email.md): SMTP and `MAIL_FROM_DOMAIN`); Colliedesk Cloud has it.

## Turn it on

1. Open **Knowledge base → Settings** and find **Customer requests** on the help center's card (for
   another help center, its own settings page).
2. Tick **Show Submit a request and My requests**. It saves at once.

Turning it on needs `help_center:update` and `channels:update` (admins hold both): it opens a way for
anyone to write in. On a server that sends no email it is refused with **Customer requests need
outgoing email** and nothing changes.

Each help center has its own switch: a request sent from a help center opens its conversation on that
help center (the inbox and Results tell them apart). The switch is the help center's **request
channel**: **Settings → Channels** lists it as *Help center requests*, and turning the channel off
there turns the pages off too. Its rules (default tags, priority, assignee, number series, closing by
itself) are set there like any channel's. Deleting a help center removes its request channel with it.

While it is on, every page of the help center shows **Submit a request** and **My requests** in its
header, and an article's **Still need help?** links Submit a request. Off, both pages answer as pages
that do not exist, and the links go.

## What a customer does

1. **Submit a request**: email address, subject (up to 200 characters), description (up to 20,000)
   and up to 5 files, each up to 10 MB and 25 MB together. A field the page refuses keeps what was
   typed and says what to fix; files must be attached again, since a page without script cannot keep
   them.
2. **Check your inbox**: the help center emails a link to the address typed. The email comes from
   `noreply@<MAIL_FROM_DOMAIN>`, named after the help center's title (the workspace's name while it
   has no title, the help center's host name when the title imitates a well-known brand), in the help
   center's language. It names the help center's address and never repeats what was typed: whoever typed the
   address may not own it.
3. **Confirm request**: the link opens a page with the subject and a **Confirm request** button.
   Opening the link changes nothing (mail scanners open links); the button sends it. The customer
   lands on their request in My requests, signed in.

Sending the same request twice within 10 minutes keeps one request and sends one email. One address
can have 5 requests waiting at once.

**My requests** later: the customer enters their address and gets a sign-in link that works once,
for 30 minutes; the page says the same whether or not the address has requests, and an email goes
only to an address that has one. A confirmation link signs in once, when it confirms; to come back,
ask for a sign-in link. A sign-in lasts 7 days on that browser; **Sign out** ends it.

## Articles before you send

When a customer sends a request with no files, the help center first looks for up to 3 articles that may
answer it, ranked the way [related articles](knowledge-base.md#public-help-center) are: the words of the
subject and the description against every article the customer may read on this help center (one signed in to
[My requests](#what-my-requests-shows) also gets the articles kept for signed-in customers; a subject
word counts twice; words such as "and", "the" or "can you" in the help center's language or in English never count). When some match, a second page, **Before you send**, shows them, each opening in a new
tab, with the request waiting under them. Nothing is sent yet:

- **This answered my question** closes the request without sending it and counts one **request
  avoided** for that article in [Reports](results.md#help-center). One list counts once, whichever
  button is pressed and however often. The customer sees **Glad it helped**, with **Send my request**
  in case they need you after all.
- **Send my request** sends it as usual (the email to confirm follows). Sent after **This answered my
  question**, the request avoided is taken back within 2 hours of the list; later it stays.
- **Edit request** goes back to the form with the text kept.
- While your [help chat](help-chat.md) answers on this help center, **Ask our assistant** links its page.

A request with files never shows this page (a page without script cannot keep files), nor one whose words
match no article: it goes at once, as before. A request avoided is what the customer said, not a sure
count. Bots, link previews and your team's own presses (signed in to Colliedesk in that browser) are not
counted, and Colliedesk keeps nothing of what the customer typed: only the article, the help center and
the time.

To turn the page off, clear **Suggest articles before a request is sent** under **Customer requests** in
the help center's settings (`request_suggestions`). It is on by default.

## What My requests shows

Only what went through the address signed in, on that help center:

- the conversations of the help center whose contact has the address, and that hold a message the
  address wrote and proved (a confirmed request, or email that did not fail its sender check), a
  reply your team sent to it, or a ticket imported from Freshdesk for it;
- in each one, the customer's own messages and the replies sent (queued or sent), as text, with the
  names of their files.

It never shows a private note, an AI draft, a reply not sent or failed, a message moved in from
another customer's conversation, what was written before you merged another contact into the
address's contact, a conversation marked spam or merged into another, or one whose only
sign of the address was typed into a web form or a chat. A number that is not one of the address's
requests answers as a page that does not exist.

Status reads as the customer understands it: **Open**, **Awaiting your reply** (pending), **Resolved**,
**Closed**. Files show by name only, and customers answer by replying to your last email: My requests
has no reply box.

## Articles for signed-in customers

An article or a collection whose [visibility](knowledge-base.md#visibility) is **Signed-in customers**
is on the help center only for customers signed in to My requests on it: its page, the lists, the
search and its images and files. Anyone who has written to you (by email too, on the primary help
center) or sent a request there can sign in. Help chat and auto-answers never use these articles, and
they are not for secrets: anyone who writes to you once can read them. Use **Agents only** for those.

- A visitor who is not signed in gets the same "page does not exist" as for an address with nothing
  there. While the help center takes requests, every such page of an article or a collection offers to
  sign in: they type their email, and the link we send opens the page they were on.
- A signed-in customer sees **Signed-in customers** on such an article and in lists, because its
  address opens for nobody else. Pages they read while signed in are never stored by a cache or shown
  to search engines; **Sign out** in My requests hides the articles again.
- An old Freshdesk address of such an article or folder offers the same sign-in, and the link brings the
  customer to the article once they signed in.
- `sitemap.xml`, `llms.txt`, the `.md` copies and the data for search engines never list these
  articles, even for a customer who signed in.
- Turning **Customer requests** off hides them from everyone, the customers signed in included. The
  editor says so, with the help center to turn it on in.
- A contact merged into another can no longer sign in with the merged address: its session stops
  counting.

## Requests waiting for confirmation

The help center's card lists **Waiting for confirmation**: how many requests wait and the newest 10,
with the address, subject and when each expires. They are not conversations, and your team cannot
open them: one becomes a conversation when its sender confirms it, and is deleted 7 days after it
was sent otherwise (the files with it). The list needs `contacts:read` as well as `help_center:read`. A waiting request is not exported; a confirmed one
is a conversation and is exported with it.

## In the inbox

A confirmed request arrives with the tag `help-center-request`, on channel *Help center requests*.
Its first message is marked **Email confirmed (help center)** with the time the customer sent the
form; the conversation is dated when they confirmed. Arrival rules, AI triage and the channel's
rules apply as to any new conversation. Replies leave by email from your default mailbox, as a web
form's do.

## Limits

- A client address may post to the request pages 5 times a minute; more waits a minute.
- A workspace sends at most 50 of these emails (confirmations and sign-in links) a day on its trial,
  500 once paid or self-hosted; one address gets at most 3 an hour and 10 a day from every workspace
  of the server. Past a cap Submit a request says **We could not send the email now**, with your
  contact link, and keeps nothing; a sign-in link is simply not sent (the page answers the same for every
  address, so it never tells which ones have requests).
- The files of waiting requests take up to 200 MB per workspace and count against your storage only
  once confirmed.
- The hidden **Leave this empty** field catches robots: a post that fills it gets the same page and
  keeps nothing.

## Moving from Freshdesk

When the old portal's header or footer linked **New support ticket** or **Check ticket status**, the
[Freshdesk import](import-freshdesk.md) turns the primary help center's requests on (on a server that
sends email, and only if the help center has no request channel yet), and the old addresses
`/support/tickets/new` and `/support/tickets` lead to Submit a request and My requests.

## For developers and AI agents

`GET /api/v1/help-centers/{id}/pending-requests` lists the waiting requests; `request_form` on
`PATCH /api/v1/help-centers/{id}` (or `PUT /api/v1/help-center` for the primary) turns the pages on or off.
`colliedesk_help_center_update` with `request_form: true` turns the pages on (`help_center_id` for a
help center other than the primary; it needs `channels:update`). `colliedesk_help_center_get` says
`request_form` and, with `contacts:read`, `pending_requests_count` and the newest 10
`pending_requests`. A confirmed request is a conversation every conversation tool reads.
`request_suggestions` (on both routes and on `colliedesk_help_center_update`) turns [Articles before you
send](#articles-before-you-send) on or off; `colliedesk_results_get` and `colliedesk_kb_article_stats` count
the requests avoided (`requests_avoided`).
