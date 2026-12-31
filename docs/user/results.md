# Reports

**Reports** in the sidebar shows how your team did in Freshdesk next to how it does in Colliedesk,
for the last 30 days (the default) or the last 7. Every number is a link: it opens the inbox on the
conversations it counts, in any status, so you can check it. Every role can read the page.

Each row is a metric's name, its number and one short line. The ⓘ beside the name says how the
number is counted and which days it covers. Until you import from Freshdesk (or Help Scout) the
page describes Colliedesk alone: there is no "before" column and nothing to compare.

The numbers are worked out in the background, never while you wait: the page says when they were
last updated (usually within the hour). Nothing on the page changes your conversations.

## In your history

After an import, **Reports** has a second view, **In your history**: from the tickets you brought over,
the questions that keep coming back, how much of that work a help center article or an AI draft could
take, and what is left to do before you can cancel your old help desk. While a team is on trial it is
the view Reports opens on; **Before and after** is the other one.

It is worked out in the background after the import. A part that is still being counted says so, and
there is no total until every part has finished: you never see a number that is going to change
because a job was half done.

### Which tickets are counted

The tickets imported from your help desk (the first one you imported) whose last public message is in
the 90 days before its latest import finished, spam left out. A history shorter than 90 days is counted over the days it has. A "a month" number is
the count × 30 ÷ those days; below 30 days there is no monthly number.

For hours, only **solved tickets your team replied to** count: a ticket nobody answered took no reply
time to save. Each ticket counts once.

### Repeat questions

A question is two tickets or more that ask the same thing: tickets a published article answers, or
tickets in the same [knowledge gap](knowledge-base.md#gaps). A ticket belongs to one
question only, the article's first. The list shows the 20 asked most, how many tickets each has, how
many of the tickets the backtest replayed had a close AI draft, and what its article is: **still asked**
(customers could read it and tickets still came in), published since those tickets, a draft, or
missing. The questions' words are your customers', with names and numbers hidden; you
need access to the knowledge base to read them.

### Minutes per reply

Hours need one number: the minutes your team takes to write a reply. If your import brought time
entries, Colliedesk uses the median, per ticket, of the minutes logged ÷ your team's replies (from at
least 5 tickets). You can type your own number, which wins, and remove it to go back to the measured
one. With neither, there are no hours: Colliedesk does not guess.

### Hours a month

- **Questions an article answers**: solved tickets in a question with a ready draft, or with an article
  published since those tickets, as a monthly number × the minutes. An article saves the whole reply.
  A question that is **still asked** is not here: its article was there and did not stop the tickets,
  so no whole reply is promised for it. Its tickets count in the next line.
- **Other replies AI drafts closely**: every other solved ticket × the share of
  [backtest](ai-backtest.md) drafts that were close × **half** the minutes, because a person still
  reads and sends a draft. The backtest used is the first run of your newest comparison with at least
  20 tickets scored; a run you stopped counts, and the page says where it stopped.

The total adds the two, each rounded to one decimal of an hour. A part that cannot be measured (no AI
provider, too few tickets, or an import from before this view existed, which asks you to import
again) says so and is not counted as zero. It is an estimate from your past tickets, not a promise.

An import whose report says **FAILED** adds nothing up: import again, the tickets already there are
skipped. Undoing the import removes the view's numbers.

### After you pay

On a paid plan (and on a self-hosted server) the view also shows what happened in the last 30 days:
AI drafts sent nearly unchanged (half the minutes each), replies AI sent by itself and requests a
customer said an article answered (all the minutes each). These are counts of what happened, not
estimates. **Hours saved** in Before and after is worked out differently, and is an upper bound: it
takes the whole time logged on a conversation.

### Switching from your old help desk

The view keeps the six steps of the move: bring your history, publish the answers, invite your team,
move the help center to your domain, forward your support email, and cancel your old help desk. Most
follow your workspace by themselves: "publish the answers" counts the drafts waiting for the view's
questions, however they were written, and bringing your history is to do again after an undo removed
the imported tickets. You can skip publishing the answers, inviting, the domain and cancelling, and
undo a skip. Only you know the last one: mark it cancelled when you have done it.

Enter the date your old help desk renews and, when the server can send email, everyone with
`results:share` is reminded a week before (in the workspace's timezone), unless you marked it
cancelled. They also get one email when the history is ready, and on a paid plan those who manage
billing get one three days before the plan renews, with what was measured in the last 30 days.

## Where the "before" numbers come from

When a Freshdesk import finishes, Colliedesk works out the same numbers from the history it
imported. That import is the **baseline**:

- The first import whose full run finishes becomes the baseline, and the moment it finished is the
  moment the baseline describes. Running the import again later never moves it: it only fills in
  what was missing, so the before numbers stay the same while you keep Freshdesk running.
- The baseline windows end at the newest ticket a customer opened before that moment. An account
  whose history ends long before the import (a quiet Freshdesk) is measured over its last 30 or 7
  days of tickets.
- Undoing that import removes the baseline. The next import to finish becomes the new one.
- An import that ended **FAILED** shows no before numbers: some tickets did not arrive, so the
  numbers would be wrong. An **UNVERIFIED** import shows its numbers with a label saying so; when the only reason is an archive that the Freshdesk plan does not let Colliedesk read, the page shows a plain note instead of a warning. Fix
  what its report names and run the import again.
- Help Scout imports give a baseline too, without resolve times (Help Scout does not share them).
- Freshdesk shares no reopen history, so there is no "before" reopen rate.

A workspace that imported before this page existed gets its earliest import as the baseline. That
import did not read Freshdesk's resolve times: run it again to fill them in (it changes nothing
else).

## How each number is counted

The same rules apply to both sides, so the two columns can be compared.

**Which conversations.** Only conversations a customer started: the first message that is not a
note came from the customer. Conversations your team started, problem reports and, on the
Colliedesk side, conversations brought in by an import are left out. A conversation counts in a
window by the day it was created. A conversation marked as [spam](inbox.md#spam) is left out, and so
is the time it spent in Spam: one taken out again counts as if it had stayed where it was.

**Measured at a moment.** Each side counts only what had happened by its moment: the Colliedesk
side now, the baseline when its import finished. A reply that came later does not count.

**First response time.** Time from the customer's first message to the first reply your team sent
after it. Notes, automatic replies (a channel's own received notice among them) and forwards are not replies. The page shows the median (half
got a reply faster) and the 90th percentile (90% got one within that time), with how many were
answered and how many still wait for a first reply. Time is calendar time, nights and weekends
included.

**Time to resolve.** Time from when the conversation came in to when it was resolved, counting
only a resolution that stayed resolved (or closed) for 7 days. If it was reopened and resolved
again, the later resolution counts; each conversation counts at most once. Waiting on the customer
(pending) and a customer who went quiet are never resolved. Because a resolution needs those 7 days,
this number uses conversations created a week earlier: for "Last 30 days", conversations created 37
to 7 days ago. The page shows how many were resolved and how many are not resolved or still
settling. On the Freshdesk side the resolve time is the one Freshdesk reports for tickets that were
still resolved or closed when they were read; a ticket without one is counted separately.

**Reopened within 7 days.** Of those resolutions, the share that came back within 7 days: the
customer wrote again (even just "thanks!") or a teammate reopened it.

**Conversations per week.** Conversations in the window divided by its weeks, or by the weeks since
your first conversation if that came later. Until a customer has started a conversation in
Colliedesk (right after you move), there is no weekly number and nothing to compare: the page says
so instead of showing "100% fewer". While less than a week of conversations exists, the row shows
the count ("3 conversations") and how many days it has so far, not a weekly rate that would only
extrapolate them.

**Handle time.** The time your team logged on a conversation in Freshdesk, added up, for the
resolved conversations; the median. Colliedesk does not record time yet
([issue #119](https://github.com/colliedesk/colliedesk/issues/119)).

**Small samples.** A median, a 90th percentile or a reopen rate needs at least 5 conversations; with
fewer the row says what it needs and how many there are so far, for example "Needs 5 answered
conversations · 0 so far · 0 waiting": the counts stay links to the conversations they name.

**Status history.** Colliedesk records every status change since your server was updated to a
version with this page (or since the workspace was created). A window that needs resolutions from
before that shows no number yet. The row says the day it appears and the day your status history starts,
for example "Shows from Dec 9 · status history starts Nov 2". The tip beside the name says how far back the
history must reach today. A [share link](#share-the-numbers) says that day in the row instead.

## AI drafts

For the same window, by the day a person decided: AI drafts sent nearly unchanged (at least 90% the
same as the draft), sent after edits, and discarded. A draft replaced by a newer one, or left until
it expired, is not counted.

**Hours saved** appears only when the baseline has a handle time from at least 5 conversations in
that window. It is an upper bound and the page prints the formula:

> conversations with at least one draft sent nearly unchanged × the median handle time in Freshdesk

It assumes each of those conversations would have taken as long as it did in Freshdesk.

### AI answers by itself

Shown once drafts were at Auto in the window: **Sent by AI** (replies AI sent on its own) and **Checked
right** (of the AI replies a person checked, rounded down; it appears from 5 checks), with the counts
right, wrong and still to check, **Resolved by AI** (the share of customer questions AI resolved: the
customer said it helped, or wrote nothing for 7 days and your team did not reply; with how many said it
did not help) and **Cost per resolution** (the AI spend on the replies AI sent, per confirmed resolution;
no charge yet). Each count opens its conversations. For the first 7 days after you started (or after
your import finished) it opens with **Day N of 7**: one row a day, by the day each question came in the
workspace's timezone, with resolved, awaiting the customer and needed a person, and the 80% target
marked; a day's numbers are final 7 days after it. Shown until day 30. AI replies are not in your team's first response
time. A share link leaves it out.

### Would have sent by itself

Under the AI drafts, for automatic drafts of customer emails that needed a reply ([how AI decides](ai.md#would-ai-have-sent-it-auto-answer-measured)):

- **Precision, at most**: of the drafts AI would have sent that got a label, the share a person sent
  nearly unchanged, rounded down. It is an upper bound: a person read the draft before deciding. It
  appears from 5 labelled drafts.
- **Coverage**: the share of those customer emails AI would have sent a reply to by itself.
- **By day** lists the same numbers day by day, newest first. The days are cut in the workspace's
  timezone, which the list names (the page's other dates are in yours).

The block only measures; once drafts are at Auto it counts the drafts a person decided. A share link leaves it out.

## Help center

For the same window, in the workspace's timezone, today included. With
[several help centers](knowledge-base.md#several-help-centers), the list at the top of the section reads
one help center (**All help centers** to begin with). For one help center, **Requests opened** counts the
conversations that came through it (its web forms and help chats), and the requests link opens the inbox
on the same help center (`help_center:hardware`). A help center's views are the views of the articles it
shows: Colliedesk does not record which help center a view came through.

- **Article views**: readers who opened an article of your [help center](knowledge-base.md#public-help-center)
  in a browser. The same reader on the same article counts once per 30 minutes. Bots, link previews,
  prefetches and your team's own previews are not counted: anyone signed in to Colliedesk in that
  browser, and on your custom domain anyone who opened the help center from a link in Colliedesk (see
  [Views and replies](knowledge-base.md#views-and-replies)). Click the number for the views of each day.
- **Requests opened**: the conversations customers opened in that window, spam and imported
  conversations left out. Click it for those conversations in the inbox.
- **Requests avoided**: customers writing a request (the help center's [Submit a
  request](help-center-requests.md#articles-before-you-send) or a [web form](web-form.md#suggest-articles-while-a-visitor-writes))
  who were shown an article and pressed **This answered my question** instead of sending, one per list
  of articles shown; taken back when they sent the request after all. It is what customers said, not a
  sure count, and it is not part of the self-service score. The weekly table and each article's row
  have it too.
- **Self-service score**: article views divided by requests opened, such as 10.0 for 500 views and 50
  requests. The higher it is, the more answers people found without writing in. A window, or a week,
  without a request says **No requests**. The table under it shows each week from Monday; the first and
  the last week are cut to the window.
- **Articles**: each article viewed, used in a reply, that led to a request or avoided one in the window, most
  viewed first (the 50 most viewed when there are more), with its views, **Helpful** (the votes its
  page shows now, such as "80% · 4 of 5"), **Used in replies**: the sent replies that linked the
  article or were an AI draft that quoted it, each reply once, and **Led to requests**: the
  conversations customers opened from the article's [Still need help?](knowledge-base.md#public-help-center)
  step (see below), spam left out. Click the title to open the article, and a number of replies or
  requests for the conversations themselves. An article outside the first 50 has the same numbers in
  its **Last 30 days** box in the editor. Only articles your help center shows are listed: an article
  kept for the team or for help chat is left out, since a teammate who can see Results may not be
  allowed to read the knowledge base.

A request is counted for an article in two ways, each conversation once:

- A customer reading the article asks the AI in the help chat, then chooses **Talk to a person**: the
  conversation carries the article. A second hand-off of the same chat joins that conversation and is
  not counted again.
- A customer clicks the email link of **Still need help?**: the email it starts begins with "About this
  article:" and the article's address (in the page's language). The first email of a new conversation
  with that line counts; a reply in the same thread does not. A customer who deletes the line, or whose
  mail program breaks the address across two lines, is not counted.

The customer sends the article with the request, so these numbers are what customers said, like the
votes. A contact page on another site, a phone number and a web form are not counted: Colliedesk
cannot see which article the customer came from.

A view reaches this page within a minute. Colliedesk keeps only the number of views of each article,
language and day: never the reader's address, browser or the page they came from. Links in a reply
count when they point to your help center at its Colliedesk address, its custom domain, or an old
Freshdesk article address of an imported article.

## Customer satisfaction

The [ratings](satisfaction.md) your customers gave, for the requests **sent** in the window: how many
were sent (**asked**), how many the customer answered, and the last answer to each (a customer who
changed their mind counts once, with their last rating). **Rated good** is good of the answered ones
and needs 5 answers; **Answered** is the answered share of the requests sent. Requests still waiting
for their hour, cancelled ones and ones whose email failed are not counted. Colliedesk's numbers only: there is no "before".

The table below has the same numbers per team member, the one assigned when the conversation was
resolved, most requests first and **Unassigned** last; a member deactivated since keeps their name.
Every number opens its conversations. Every role sees this block; a share link shows the totals only.

## Team report

**Team report** answers "how did we do this week, and who and what was it": for a period you pick,
how many conversations came in, how fast the team replied and how fast it resolved them, for the
whole team, per team member and per tag. Every role can read it.

**Period.** 7 days, 30 days (the default), This month, Last month, or **Custom days…**: two days of
your choice, both included, today the latest and at most 366 days. Days are cut in the workspace's
timezone (Settings → General), which the report names when yours differs ("Days in …"): "7 days"
here is seven whole days, not the rolling 7 days of the comparison above.

**What each number counts.** The same conversations as the rest of the page: ones a customer
started, not imported, not problem reports, not in Spam. A conversation merged into another is
left out too, since its messages now count in the one it was merged into.

- **Created**: conversations created in the period.
- **First response**: for those, the median and 90th percentile of the time from the customer's
  first message to the team's first reply, as above (notes, automatic notices, forwards and a reply
  AI sent by itself are not replies). Under it, how many were answered and how many still wait. A
  conversation AI answered by itself and the customer did not write again is in neither.
- **Resolved**: conversations whose last resolve (into resolved or closed) fell in the period and
  that are still resolved or closed now. **Time to resolve** is the median and 90th percentile from
  when the conversation came in to that resolve. A resolved conversation that is closed later keeps
  its resolve time.

Unlike the comparison above, a resolve counts at once, without waiting 7 days to settle: a daily
report cannot wait a week. So a reopened conversation leaves **Resolved**, even in a period already
past, and counts again in the period it is resolved again. Each conversation counts once.

**Per team member.** Every number goes to the conversation's assignee **now**: reassigning a
conversation moves its numbers, past periods included, and the rows add up to the total, with
**Unassigned** last when it has conversations. Every active member has a row, even with nothing in
the period; a deactivated member keeps a row, marked "(left)", while they have numbers in it. The
satisfaction table above goes to the member assigned when the conversation was resolved, so the two
tables can differ.

**Per tag.** A conversation counts under each tag it has now, so tag rows do not add up to the
total; **No tag** comes last when some conversations have none. The page lists the 200 tags with
the most conversations and says how many there are; the CSV has every tag.

**Small samples.** A median or 90th percentile needs at least 5 conversations; with fewer the
report shows "Needs 5" and how many there are so far.

**Up to date.** The numbers are counted again within 2 minutes of a change and the report says when
("Updated 10:42"). Right after a server update, the first count of your history takes a few minutes;
until then the report says "Counting your history", and the CSV and the lists behind its counts are
refused with "try again shortly" rather than showing zeros.

**Status history.** Resolutions count from the day Colliedesk started recording status changes (see
above). A period that starts earlier says "Resolutions counted from …"; Created and First response
are not affected.

**Open and download.** Every number opens the inbox on the conversations it counts, as below.
**Download CSV** saves the period's report: one row for the total, one per team member and one per
tag, with each number in seconds and the period, its timezone and the day resolutions count from.
The file is UTF-8 and opens in any spreadsheet.

## Time by company

Below the Team report (or in the last card of the page while no time is logged), **Time by company** adds up the [time logged](inbox.md#log-time) on the same days,
by the company of each conversation's customer: time, billable time and conversations, the most time
first. **No company** holds the customers without one; [set their company](contacts.md#set-the-company-of-a-customer)
to count them under it. Time counts on the date the work was done, in the workspace's timezone.

**Download CSV** gives every entry of those days, one line each, and the button on a company's row gives
that company's only. The columns are `date`, `company`, `contact`, `conversation`, `subject`, `agent`,
`via_token` (the agent token that logged it), `minutes`, `hours`, `billable`, `note`, `entry_id` and
`timezone`. The `minutes` column adds up to the totals on the screen. A cell that would start a spreadsheet
formula starts with `'`.

The table lists up to 500 companies and one file holds up to 50,000 entries: pick fewer days or one company
for more. Seeing it needs permission to read results and conversations.

## Open the conversations behind a number

Click a number (or a count under it, such as "8 waiting for a first reply"). The inbox opens with
the filter **Counted in: …** and every status; **Back to Reports** returns to the page. The numbers
are worked out again every hour or so and the list belongs to the count you clicked; a count
replaced more than a day ago says "These numbers were refreshed. Open Reports again."

## Share the numbers

People with `results:share` (the admins) see **Share and email** at the bottom of the page.

**Share link.** **Create link** makes an address anyone can open without signing in: the page's
totals, medians and sample sizes, the totals of [In your history](#in-your-history), and nothing else (no customer or team names, no subjects, no
message text, and no way into the conversations). Copy it when it appears: it is shown only once.
**Create a new link** turns the old one off; **Turn off** stops it. A link that was turned off says
"This link was turned off. Ask the team for a new one." The page shows who made the link, when, and
when it was last opened (updated at most once an hour). On Colliedesk Cloud a workspace whose plan
ended shares nothing.

**Weekly email.** Every Monday at 8:00 in the workspace's timezone, everyone with `results:share` gets the last 30 days
next to the baseline, last week's volume and the AI drafts, with a link to the page. Totals only,
never customer names or messages. Each of them turns it off (or on again) for themselves with **Email
me on Mondays**; the email has the same link at the bottom. A workspace with no numbers yet gets no
email. It needs the server's outgoing mail settings ([self-host email](../self-host/email.md)); without
them the page says so and shows no switch, and your choice shows again once the server can send.

## AI backtest

Below the AI drafts (or in the last card while none ran), **AI backtest** shows the newest [backtest](ai-backtest.md): how close AI drafts
would have come on the tickets your team already solved, with **Open the backtest**. Before the first
run it says why none ran and gives its next step: **Run backtest** when reply drafts were off at the
import, **Review and confirm** when drafts use your own AI key (an admin confirms the estimate first),
or what to set up first. People who cannot run one are told an admin can. It needs the Read results
permission, and it never appears on a shared results page.

## For developers and AI agents

`GET /api/v1/results` returns the numbers (`results:read`), and `GET /api/v1/conversations?result=…`
the conversations behind one. The MCP tool `colliedesk_results_get` and the `result` argument of
`colliedesk_inbox_search` do the same ([MCP](mcp.md)). Both carry `help_center`: for each window its
`views`, `requests`, `score` (`null` without requests), `days`, `weeks` and `articles` (with
`articles_total`). The replies that used one article are in `colliedesk_kb_article_stats`
([knowledge base](knowledge-base.md#views-and-replies)). The share link needs `results:share`, since
the numbers leave sign-in: with it, a token reads, creates and turns off the link
(`colliedesk_results_share_link_get`, `colliedesk_results_share_link_create`,
`colliedesk_results_share_link_revoke`), and creating one returns the link to the agent at once. A
token created before roles cannot. `colliedesk_my_settings_set` with `results_email` turns the token owner's weekly email
on or off.

In your history is `GET /api/v1/results/history` (`results:read`) and `PATCH` of the same address
(`results:share`) for the minutes, the renewal date, the cancellation and a skipped step; the MCP
tools are `colliedesk_results_history_get` and `colliedesk_results_history_update`. Every count has a
`result` for `GET /api/v1/conversations?result=…`. A question's title is given only with
`kb_articles:read`.

The team report is `GET /api/v1/results/report?from=YYYY-MM-DD&to=YYYY-MM-DD`: the total and the team,
or the tags with `group=tag` (one group a call, as the By team and By tag tabs load them), and its CSV
`GET /api/v1/results/report/export.csv` with the same days and both groups (`results:read`); a period
it cannot read is refused with how to fix it. Names come with every id. `colliedesk_results_report`
returns both groups in one call, or the CSV with `csv: true`, and the `report` argument of
`colliedesk_inbox_search` (for example `resolved:2026-11-01:2026-11-30:agent:<id>`) lists the
conversations behind one of its counts. The report's facts are worked out from your conversations
and are not in the [workspace export](export.md): the export has everything they come from.
- Time by company: `GET /api/v1/time-entries/report` and `GET /api/v1/time-entries/export.csv`, with
  `from`, `to`, `company` (empty for customers without one) and `billable`. MCP tool:
  `colliedesk_time_entries_export`.
