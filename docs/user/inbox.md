# Inbox overview

The inbox has three panes: the **conversation list** on the left, the **timeline** in the middle
with the composer below it, and **conversation details** on the right. On a narrower screen the
details pane is hidden; open it with **Show details** above the timeline.

While the list or a timeline loads, grey rows and messages hold its place, so nothing moves when the
conversations arrive; a screen reader hears **Loading workspace…**. When that takes more than 5 seconds, it
says "Loading workspace… Still loading. Your connection to Colliedesk is slow." and shows a **Try again** button, which stops waiting
for that request and sends it again.

A conversation opens at its newest message, and a reply or note you just sent is in view. A message
that arrives while you read stays out of your way if you scrolled up, and comes into view if you were at the end.

The details list **Status**, **Priority**, **Assignee**, **Tags** and, while a reply target runs, **Due**,
one row each, then **Time** and **Logged** ([Log time](#log-time)) and the **Customer**: their name, their company and **All conversations of** *name*.
**Tags** names the conversation's tags (**None** without any); select it to tick or untick tags or create
one with **New tag name** and **Create tag**. The menu stays open while you change tags; Escape or a click
elsewhere closes it. The line under the subject says when the reply is due and who wrote; status and
priority are in the details.

On a computer the sidebar on the left starts open. From the top it has:

- the logo and the name of your workspace (one line, cut with "…" when it is long), then
  [Quick start](setup-guide.md) (the ring icon, while setup has a step left) and the pen, **New conversation**,
  which opens the inbox and starts one;
- **Inbox** with the number of open conversations, **Knowledge base** ([guide](knowledge-base.md)) and
  **Reports** (the [results](results.md));
- **Views**: your saved views, each opening the inbox on its filters;
- **Channels**: each channel of the workspace, opening the inbox on its open conversations. A channel that needs
  attention has an orange dot; its page in **Settings → Channels** says why.

The sidebar marks one place: the channel or saved view the list shows, or else **Inbox**. A channel stays marked
while you change the status, the order or the search inside it, and while **Filter** picks narrow it; a second
channel makes the list Inbox again. A view stays marked while you change its order or search, and its status too
when the view saved none. A view that saved only a status is never marked on the plain inbox: that list is **Inbox**;
- at the foot, **Invite teammates** (for someone who may invite; it opens **Settings → Members → Invites**), **Settings**, and
  you: your name and address, which open the account menu.

The top bar over each page names the page. In its middle is the search field, "Search *your workspace*" with
**Ctrl K** (**⌘K** on a Mac) at its end: it opens the search palette (see **Search from any page** below). **Help**, on the
right, opens the Colliedesk docs in a new tab. On a phone the search field is the search icon of that bar.

The sidebar can be made wider or narrower: drag its right edge, or focus the
edge and use the arrow keys. Double-click the edge to restore the default width. **Collapse sidebar** (the
panel icon at the top) folds it into a row of icons, as does dragging the edge far to the left, and each icon is
named when you point at it; **Expand sidebar** or dragging the edge to the right opens it again. The browser remembers the width and the choice.
Folded, on a tablet and on a phone, the workspace name and your address move to the top bar, so you always see
which workspace you are working in. Quick start and the pen stay: stacked under the logo in the folded rail, and
in the top row of a phone, beside the logo.

On a phone the list and the conversation take turns. A conversation you open fills the screen, and its
messages take most of it. The top row has **Back to Inbox** (the arrow), the subject (two lines at most)
and **Show details** (the panel icon), which opens the properties, tags and the customer's other
conversations. Under it the status, priority and customer slide sideways beside **Resolve**. **Back to
Inbox**, or the browser's Back, returns to the list with the same filters and scrolled to where you left
it. The workspace name and your address stay at the top while the page scrolls. While only the list is on
screen, no conversation counts as open: teammates do not see you viewing one, and a note that asks you stays
unread in Mentions until you tap its conversation.

The composer at the bottom is one line with **Send reply** until you tap it; the lock beside it starts a
**Private note** in one tap. Tapped, it opens with the cursor in it, with
**Reply** and **Private note**, the tools, **Send and resolve** and **Send reply**, and it stays open
while it holds text, files, copies or a notice. Tap the conversation above with nothing written and it
goes back to one line. The box and its buttons stay reachable while you type; on Android, where the
page shrinks above the keyboard, the top bar and the status row step aside to make room. A draft AI wrote
waits above the box folded to one line with **Show draft** and **Use draft** (while you write, **Show draft**);
**Insert below**, **Replace** and **Discard** are in the open draft.

While setup is unfinished, [Quick start](setup-guide.md) waits beside the workspace name at the top of the
sidebar; nothing floats over the list. Its amber dot says a step of **Set up** is left (**Receive customer email**,
**Import from Freshdesk**, **Answer your first email**), and a press opens the steps. A new workspace has no
conversations yet: the list says **No conversations yet** in one line, and the centre pane, **Next step**, offers
the first step you may take as its one main button, the one Quick start highlights. For a team that came from a
helpdesk that is **Import from Freshdesk**, with the 30 days a first import adds to a trial and
[Move at your own pace](import-freshdesk.md#move-at-your-own-pace); for others it is **Connect your support
email**, with **Coming from Freshdesk? Import your history** under it. A step already begun says how it stands
(**Waiting for the first email**, **Importing**) and its button opens it. A person whose roles cannot connect email
or import is told whom to ask, by name on Colliedesk Cloud. A workspace
with an email channel also offers **Send yourself a test message**: it opens a conversation from your
own address that you can answer, and the reply comes to your mailbox (see
[Send yourself a test message](email-channel.md#send-yourself-a-test-message)). The pane shows only on the first
page of the unfiltered list once it has loaded: if the list cannot be loaded, it says so with **Try again**
instead.

**Before your mailbox forwards here.** Until customer mail has arrived through a support mailbox, one
line under the **Inbox** title names it. It covers every switched-on email channel with an address of
your own, not only the default one: "support@acme.com and billing@acme.com" when two still wait.

- For a mailbox you had before an import from another help desk finished, the line says: "New customer
  mail to support@acme.com still arrives in your old help desk until you move it. Replies you send here
  come back here." Its action is **Move your mail**.
- Without a finished import, and for a mailbox added after the import, it says: "Customer mail to
  billing@acme.com does not arrive here yet." Its action is then **Forward your mailbox to start** (the
  action follows the first mailbox named). With both kinds, the line says both sentences.
- The action opens step 2 of the [email setup](email-channel.md#2-forward-its-mail-to-colliedesk) of the
  first mailbox named, where you forward that mailbox here. Only people who may change channels see it;
  a teammate reads "An admin can move it." instead.
- A [test message](email-channel.md#send-yourself-a-test-message), Gmail's forwarding confirmation,
  dropped mail and answers to a `reply+…@` address do not count. A mailbox leaves the
  line once a customer's mail arrives through it; the line goes away when none is left.
- A channel still on its Colliedesk Cloud forwarding address (`…@<name>.colliedesk.com`) has no mailbox
  of yours to move: it is never named, also after you change the workspace address name.
- On a server that cannot receive replies on its sending domain, the line has no "Replies you send here
  come back here", and the reply box of an email conversation whose mailbox does not forward yet says:
  "The customer's answer goes to your mailbox until it forwards here."

**Search from any page**

The search field in the top bar (or **Ctrl K**, **⌘K** on a Mac, from any page) opens the search palette over the
page. Close it with **Esc**: the focus goes back to where it was.

- With nothing typed it shows **Recent** (the last five conversations and customers you opened in this browser,
  the newest first; nothing yet, no Recent), **Go to** (**Inbox** with its open count, **Mentions** with its unread
  count, **Knowledge base**, **Reports**, **Settings**) and **Actions** (**New conversation**, **Invite teammates**).
  Only the places and actions your roles allow are listed, as in the sidebar.
- Type a name, an email address or words from a subject: **Conversations** (with their status) and **Customers**
  that match are listed, the matching words in bold, the first row chosen. They are the same searches as the inbox
  search field and its **Customers** list. A place or action whose name matches is listed too.
- The last row, **See all results for "*words*" in the inbox**, opens the inbox list searched for those words in
  every status (`/?search=words&status=all`), with the number of conversations that match.
- **↑** and **↓** move the chosen row, **Enter** opens it, a click opens any row.
- Recent is kept by this browser only, for each workspace; clearing the browser's site data empties it.

**Find conversations**
- The inbox opens on **Open** conversations, the ones that still need an answer. **All statuses** shows every
  status but Spam. When nothing is open but the workspace has conversations, the list says so instead of
  showing the new-workspace steps. Inside a channel or a saved view, or on another status, an empty list says
  what is empty there (**No open conversations in Zalo OA.**, **No pending conversations.**). Only the whole
  Open queue says **Every customer has an answer.**: open conversations may still wait outside a channel or a
  view. **No conversations match these filters.** is kept for a search or a filter you added.
- The top of the list has two rows. The first names where you are: the saved view on screen, else the channel
  you opened from the sidebar, else **All channels**; then **Search** (the magnifier) and **Filter**. The second
  row is the status on the left and the order on the right. Chips of the filters that are on show under it.
- The status button shows the status you are on and how many conversations it holds (**Open 6**). Select it
  for the menu: **Open**, **Pending**, **Resolved** and **Closed**, each with its count (a zero shows as 0),
  **Spam** once it holds a conversation, then **All statuses**. One click picks a status and closes the menu.
  A link or a view with several statuses shows their names on the button (**Open, Pending**), and no item is ticked.
  From the keyboard, the arrow keys move, **Enter** picks and **Esc** closes it. The counts follow the filters
  on screen; while you search they count the results when they fit on one page.
- Narrow further with **Filter**, and change the order with the order on the right; see
  [Filter and sort](#filter-and-sort) below.
- **Search** turns the title into a search field, **Search conversations**, that says where it looks
  (**in Zalo OA**, **in all channels**). The top bar's search field (from any page, **Ctrl K**, or **⌘K** on a
  Mac) leads there too: type your words and choose **See all results** (see **Search from any page** above).
  The field stays while the search is on; refine the words there, or select its **×** to clear the search and
  bring the title back. An empty field closes again when you move on, or when you press **Esc**.
- A search finds the conversations that have every word you typed, each in the subject, the message text or the
  customer's name or email, in any order: **Alan refund** finds Alan's question about a refund. It reads the first
  8 words. It looks in every status but Spam unless you picked a
  status first, so imported closed tickets are found; the list stays on **All statuses** after you clear
  the search. Inside a saved view that saved a status, the search keeps that status and the view stays the place. Characters such as `%` and `_` are matched
  literally.
- With more than one help center, `help_center:hardware` in the search keeps the conversations that came in
  through the help center with the handle `hardware` (its web form or its help chat), and `help_center:primary`
  those of the primary help center: **help_center:hardware printer** finds the Hardware requests about a
  printer. The handle is the last part of the help center's address in Settings › Help center. Email and the conversations the
  team starts came through no help center, so these words never find them.
- A search for a name or an email address also lists the matching customers under **Customers**,
  above the conversations. Select one to open the customer's page with every conversation they had;
  see [Customers](contacts.md).
- The customer's name under the subject of an open conversation opens the same page.
- A conversation you opened stays on screen, with your half-written reply, whenever it leaves the list
  you are looking at: you resolve or close it, assign it out of **Unassigned**, remove the tag you
  filtered on, or reply and it moves behind the conversations still waiting, onto the next page.
- When you open the inbox without picking a conversation, the first one in the list shows beside it. It stays
  there until you pick another, so mail that arrives on top of the list never swaps it, or your half-written
  reply, for another conversation.
- When nothing matches while a search or a filter is on, **Clear filters** below the message resets the search
  and every filter, and returns to **Open**, in one step. In a channel it keeps the channel.
- By default the list is ordered by **Due first** (**Waiting longest** while reply targets are off; see [Filter and sort](#filter-and-sort)); ordered by latest activity it is grouped under **Today** and **Earlier**. Use **Previous page** and **Next page** below the list to move; they appear only when there is more than one page.
- Each row shows, from the top: a status dot and the customer's name, with the time on the right; the
  subject; and the start of what the customer wrote last, on one line. The dot is the status colour (blue
  Open, amber Pending, green Resolved, a ring for Closed and Spam) and red for an urgent conversation or one
  whose reply target passed; a screen reader reads the status in words.
- When the workspace has two or more channels of one type, each row also names its channel. Inside one channel the
  title already names it, so the rows leave it out; the open conversation still shows it above the thread.
- With more than one help center, the open conversation also says which help center it came through, above
  the thread ("via Hardware"), when it came through a web form or a help chat.
- The time on the right is when the customer last wrote: your own replies and private notes never change
  it. A conversation the customer never wrote in shows when it last changed. While a
  [reply target](response-targets.md) runs, the row shows **Due** and the time instead, and once it passed,
  how late it is in red (**12 min late**), counted again each minute while the inbox stays open; the tooltip
  names the clock and says it counts business hours.
- A row under **Today** shows only its time; an earlier row shows its date. Days follow your timezone
  (see [Timezones](timezones.md)). The full date and time are in the tooltip of the row and are read out
  by a screen reader. Tags are in the conversation's details, not on the row.
- Dates from an earlier year show the year, for example imported history.
- **Move with the keyboard:** press **J** to open the next conversation in the list and **K** for the
  previous one. While a row (or its box) has the focus, **Down arrow** and **Up arrow** do the same. The
  focus moves to the row you opened. With no conversation open, **J** opens the first one. Once the open
  conversation leaves the list (you resolved it, for example), **J** opens the one that was below it and **K**
  the one above. In another list without it (a saved view, a channel, the next page), **J** opens the first row. The keys do
  nothing while you type in a box, while you hold Ctrl, Cmd, Alt or Shift, or at the first and last row of the
  page; use **Next page** to go on.
- The list loads again each time you open the inbox, so mail that arrived meanwhile is there.
  You do not need to reload to see new mail.
- The address `/conversations/<id>` opens one conversation, so it can be bookmarked or shared with a teammate.
  A link to a conversation that is not there (a wrong link, one that was deleted when an import was undone, or
  one of another workspace) says **Conversation not found**, with **Back to Inbox**. When the conversation is
  there but could not be loaded (the network or the server failed), the page says so and offers **Retry**.

## Log time

Note the time you spent on a conversation, so you can total it per company later
([Time by company](results.md#time-by-company)).

In the conversation details, type the time next to **Time** and press **Enter**: `30` (minutes),
`1h 30m` or `1:30`. Add a note if you like, untick **Billable** for work you do not charge, and change the
date for work done on an earlier day. One entry holds from 1 minute to 24 hours.

- **Logged** shows the total; select it to see the entries, with who logged each one.
- **Edit** and **Delete** are on each entry you may change: your own, and everyone's for someone who can
  change the workspace's settings (admins). Imported entries with no matching team member are for them too.
- A deleted entry counts nowhere. **Undo** brings it back at once, and **Deleted** lists the deleted entries
  with **Restore**.
- You can log time on a conversation in any status, including one [synced from Freshdesk](import-freshdesk.md#keep-in-sync-until-you-switch).

Logging and changing time needs permission to update conversations.

## Conversation numbers

Every conversation has a number and a code its customer sees and can type back: `#12` in the workspace's
default series. A channel can number what it opens in a series of its own (`settings.number_series` of
the channel), with its own code format, for example `REF-{yyyy}-{n:04}` for `REF-2026-0170`: letters,
digits, `#`, `-`, `_`, `/` and `.`, with `{n}` once (`{n:04}` pads it to four digits, 2 to 8), and `{yyyy}`
for the year it was opened in the workspace's timezone. A series counts on and never restarts with the
year; its next number can be raised, never lowered. A series name, which a channel's settings use to pick
it, is a lowercase letter, then letters, digits, `-` or `_`, 20 characters at most. When you move to Colliedesk from a system that
numbered its own way, set the series' next number (and `start`, `start_year`) to where that system
stopped: codes below it that are not here belong to the system before.

In the web app:

1. A conversation numbered in a series of its own shows its code first on its row and in its header,
   with a button that copies it. The default series' `#12` is not shown, so an inbox of email and web
   forms reads as before.
2. **Settings → General → Conversation numbers** lists the series with the code the next conversation gets.
   Admins add a series and change one: its format (codes already given keep theirs and still find their
   conversations), its next number (it only goes up: a lower one is refused before anything is sent),
   and where it was taken over (**Taken over at**, **In the year**). Agents read the page.
3. A channel picks its series on its own page (Zalo OA: Connection → References).
4. A link with `?ref=` opens the list on that conversation, in every status, with a **Reference** chip
   that removes it.

A code finds its conversation in another case, with spaces around it, or with more or fewer leading
zeros; a code of another year does not. Search words that are a code find that conversation, ahead of the
rest.

## Filter and sort

**Filter** (the three lines at the right of the list's title) holds every filter. Each value has a box, ticked once you
pick it. Ticking several values of one filter shows conversations with any of them; each filter you add narrows the
list further. The menu stays inside the screen and scrolls by itself when its filters do not fit.
- **Priority**: Urgent, High, Normal, Low.
- **Assignee**: **Me**, each other teammate, or **Unassigned**.
- **Group**: **My groups**, each [group](groups.md), or **No group**. The sidebar's **Groups** section opens
  one group's conversations. In a conversation with a group, **Assignee** lists that group's people first,
  and moving an open or pending conversation away from its assignee's group
  [unassigns it](groups.md#who-it-is-assigned-to).
- **Tags**: conversations with any of the ticked tags. Once you tick two or more, **Has every chosen tag**
  appears; tick it to show only conversations with all of them.
- **Fields**: one row per [conversation field](conversation-fields.md#filter-and-save-views) of your
  team: dropdown options, exact words, a number or date range, **Any value** or **Empty**.
- **Needs attention**: **Waiting on us** (the newest message that is not a private note came from the
  customer) and **Reply delivery failed** (a reply that could not be emailed and was not retried since).
  A link with `?has_pending_draft=true` shows the conversations where an AI agent left a reply draft
  that no one has sent or discarded yet (chip **Reply draft waiting to be sent**).
- **Channel**: how the conversation started. **Email**, **Web form**, **Help chat** and **Zalo OA** are
  listed once the workspace has a channel of that type. **Imported** (from another helpdesk) and **Started by the team**
  (created in Colliedesk by a teammate or an agent token) are always listed.
  Conversations that existed before channels were recorded got theirs from their first message; one
  without a message from the customer first counts as started by the team.
- **Email channels**, **Web form channels**, **Zalo OA channels**: shown when the workspace has two or
  more live channels of that type. Each one lists the conversations that came through it or whose replies leave from it. The chip
  names the channel, with "(removed)" for a channel that was removed. In an address it is
  `?channel_id=<id>`, which **Settings → Channels** links use.
- **All conversations of** *name* in the conversation details shows that customer's conversations in
  every status. When the customer belongs to a company (one you [set](contacts.md#set-the-company-of-a-customer),
  a Zalo group's, a Freshdesk company), the details name it under **Company**; selecting it lists that
  company's conversations in every status (`organization=`).

Each active filter shows as a chip under the status and the order, the filter's name then its value
(**Priority Urgent**); select its **×** to remove it, or **Clear** to go back to **Open** in the same place (the
channel the title names stays). While a filter is on,
the Filter icon turns orange and says how many filters are on beside it. The channel the title names has no chip
and is not counted: the title says it. The status, the order and the search have their own places and never show
as chips.

A link can set filters that the menu does not list. They work and show as chips:
`awaiting=customer` (**Waiting on the customer**: the newest message is your team's reply),
`has_pending_draft=true`, `assignee=anyone`, `channel=problem_report`, `source=imported` or
`source=native`, `organization=<exact name, any case>`, and the date ranges `created_after`,
`created_before`, `updated_after` and `updated_before` (UTC instants; the chip shows the days in your
timezone, see [Timezones](timezones.md)). The customer's last rating
([Customer satisfaction](satisfaction.md)) is `satisfaction=good`, `bad`, `unrated`, `asked` or `none`
(chip **Rating Bad**), with `rated_after` and `rated_before` (chips **Rated after Nov 22**, **Rated before
Nov 29**); a number of Reports' Customer satisfaction card opens its conversations the same way, and a saved
view keeps them.

A number of Reports' [Team report](results.md#team-report) opens its conversations with `report=`, in any status.
The chip says what it counts (**Counted in: Team report, resolved · Linh Trần, Nov 1 – Nov 30, 2026**), and
**Back to Reports** returns to the same days. A saved view does not keep it.

The order (at the right of the status, the arrows icon and the order in use in words, such as **Due first**) opens
the **Sort** menu. It orders the list by **Due first** (the default:
the earliest [reply target](response-targets.md) first; while reply targets are off nothing is due, so the list is ordered
Waiting longest and the menu says **Waiting longest**), **Latest activity**,
**Waiting longest** (open conversations waiting on you, the customer who wrote longest ago first, then everything else by
latest activity: pending ones wait on the customer, and a resolved or closed one waits on nobody, even when the customer
wrote last) or **Priority** (urgent first). Only the
latest-activity order is grouped under Today and Earlier. A link can also set `sort=updated_asc`,
`created_desc` or `created_asc`; the menu then shows that order as chosen.

The filters, the sort and the search are part of the page address, so you can bookmark a list or send its
link to a teammate. Back returns to the list you came from. A value the inbox does not know (an old or
mistyped link) is left out, and the rest of the link still applies. The search runs once you pause typing.

## Saved views

**Views** (the bookmark icon after Filter) keeps sets of filters under a name. It shows while you search or a
filter is on; with neither, search or turn a filter on to reach it. The sidebar lists your views at all times, and
the list's title names the view on screen.
- Set the filters, sort and search you want, then under **Save these filters** type a name, choose **Only
  me** or **Everyone in the workspace**, and select **Save view**.
- Select a view to open its filters. The view that matches the list on screen is marked.
- A view's **⋯** menu offers **Replace with current filters**, **Rename**, **Share with the team** (or **Keep
  only for me**) and **Delete**. Anyone may change or delete a shared view; a personal view is seen and
  changed only by its owner. Making a shared view personal gives it to you. If a teammate changed the view
  after you opened the menu, Colliedesk changes nothing and says so; open the menu again and redo the change.
- **Delete** moves the view to the trash; **Undo** in the message brings it back at once. **Recently
  deleted** lists deleted views for 30 days with **Restore**; after that they are gone. Deleting a view
  never changes a conversation.
- Names are unique, ignoring case, among your personal views and among the shared ones. Each person keeps
  at most 50 personal views and a workspace at most 50 shared ones.
- Views are in the [export](export.md) (`saved-views.ndjson`).

**Know when something new arrives**
- Any page of Colliedesk you have open (including Settings) checks every 20 seconds. The inbox reloads the list by itself when a conversation is created, when a teammate or a [rule](rules.md) assigns one
  to you, or when any conversation changes (a customer message, a status, assignee or tag change by a teammate).
  A conversation you have open shows a new customer message within about 25 seconds, without a reload.
  Conversations you assign to yourself do not count.
- A customer message on a conversation that is assigned to you, assigned to nobody, or open on your
  screen counts as a new item and can raise a notification. A message on any other teammate's
  conversation updates the screen quietly.
  Your own replies, notes and changes never raise a notification or a count; they only refresh the screen.
- When the tab is in the background, its title shows the number of new items, for example
  `(2) Colliedesk`. The count clears when you return to the tab.
- To also get a desktop notification, tick **Desktop notifications** in **Settings → Account → Preferences**.
  Your browser asks for permission only when you tick it; untick it to stop. The choice is stored in
  this browser only.
- A notification shows the subject and contact name, never message text. More than three new items at
  once become one summary notification. The title of a customer message notification is **New customer message**.
- If your browser blocked notifications for this site, the checkbox is disabled and the section says so;
  allow them in the browser's site settings, then reload the page. The list refresh and the title count keep working.
- Colliedesk does not email agents about new or assigned conversations.

**Light or dark**
- **Theme** in **Settings → Account → Preferences** switches between **Light** (the default) and **Dark**. It is
  stored in this browser only; other tabs you have open follow at once.

**See who else is on a conversation**
- A row in the list shows the initials of the teammates who have that conversation open right now,
  three at most and then a count. Hover the initials to read the names. **Replying** next to them
  means one of them has a reply to the customer typed and not sent yet: open the conversation before
  you answer, so the customer does not get two replies.
- An AI agent working through an [agent token](sessions.md#agent-tokens) shows as the teammate it acts for,
  "via" the token's name (for example *Lan via Claude Code*).
- Your own tabs are never shown. The marks come with the list's regular refresh, so they can be up to
  20 seconds late; they are there as soon as the inbox opens.
- An open conversation says under its title who else has it open, within about 5 seconds: for
  example *Lan is writing a reply · Ben is viewing*. A reply nobody changed for more than two minutes
  shows as *Lan has a reply not sent yet, untouched since 10:02*: a draft left open in a tab, not
  someone typing now. Times are in your timezone.
- Your tab tells the others the same about you while the conversation is open. A tab in the
  background stops showing you as viewing at once; with a reply typed and not sent it keeps showing
  you as writing, so nobody answers over you. Closing the tab, opening another conversation or
  leaving the inbox takes you off at once; a tab that stops answering (a laptop that sleeps) drops
  off within 15 seconds, or 150 seconds with a reply typed.
- Only the fact that a reply is being written is shared, never its text. Private notes do not count.

**Change many conversations at once**
- At rest the list shows no boxes. Point at a row, or move the focus to it, and its box shows at its left;
  once one row is ticked every row shows its box until the selection ends. Nothing in a row moves when the
  boxes show. On a touch screen the boxes always show.
- Tick a row's box to select it, or press **X** while the row has the focus. Hold Shift and tick a box to
  tick every row between it and the row you ticked last. Ticking a box does not open the conversation; a
  click anywhere else on the row opens it, also while selecting. With the keyboard, press Tab to reach a
  box and Space to tick it.
- While at least one row is selected, the status and the order give their place to the selection: a box that
  ticks every row of this page (**Select all on this page**; a dash means some are ticked), how many are
  selected of the rows on the page (**3 of 23 selected**) and a row of icon buttons; hover or focus one to see its name:
  **Resolve** (one press), **Set status**, **Assign to** (**Me**, **Unassigned** or a teammate),
  **Tags**, **Spam** and **Clear selection**. The title (or the search field), Search and Filter stay in view. There is no bulk delete.
  In **Spam** the bar offers **Not spam** in place of **Resolve** and **Set status**; see [Spam](#spam).
- With a conversation in the selection whose status may tell its customer (one of a Zalo OA, or one a
  Zalo message was moved into), **Tell customers** sits before the icons, ticked for each new selection: **Resolve** and **Set status** then tell each
  customer whose channel has words for the new status (see [Telling the customer](#telling-the-customer)).
  Untick it to change them quietly; the buttons' names say **Resolve quietly** and **Set status quietly**.
- In **Tags**, a check mark means every selected row has the tag and a dash means some do. Choosing a
  checked tag removes it from all of them; choosing any other tag adds it to the rows that lack it.
- Press Escape to close an open menu; press it again, anywhere in the list, to clear the selection. The
  status and the order come back.
- A choice applies to every selected row at once, up to 50 rows. It is all or nothing: if one change
  cannot be made, no conversation changes, the selection stays and a message says so. Try again.
- After a successful change the selection clears, the list reloads and a line says
  **Updated N conversations**. Every choice has a way back: set the status again, assign again, or
  use the other tag action.
- Only rows on the current page stay selected. Changing the page, the filters or the search drops the
  rows that left the list from the selection.

**Who wrote each message**
- A reply or private note shows the name of the teammate who wrote it (their email when they have no
  display name). A message an [agent token](sessions.md#agent-tokens) wrote or drafted names the teammate and the token instead.
- A received email shows the contact's name, with the sender's address below it. Mail from anyone
  else on the thread, such as a colleague the customer copied, shows that sender's address only.
- An imported message keeps the author name it had in the old helpdesk.

**Reply or take a note**
- **Reply** sends an outgoing message on the timeline. With the [email channel](email-channel.md)
  connected, it is also emailed to the contact and shows **Queued**, **Sent** or
  **Delivery failed** (with **Retry delivery**).
- **Private note** is visible only to your team. Type **@** in it to ask a teammate: they are told in
  their [Mentions](mentions.md) list and by email.
- **Send reply** (or Ctrl/Cmd + Enter, shown in the button) sends what you wrote. It leads the row under the
  box, with **Send and resolve** beside it and **Cc** at the end. The writing tools, each with its name
  (**Attach**, **Saved replies**, **Articles**, **Draft with AI**), sit on the row under them, or on the same
  row when the box is wide. On a phone the closed one-line box shows **Send**, **Note** and **AI**.
- **Send and resolve**, next to **Send reply** (or Ctrl/Cmd + Shift + Enter), sends the reply and then sets
  the conversation to **Resolved**, in one step, and opens the next conversation of the list (see
  **Change the conversation** below); its tooltip says it opens the next one, or that this
  is the last one. The status changes only after the reply was accepted: if the
  reply is refused, nothing changes and your text stays in the box with the reason. If the reply was sent but
  the status could not be changed, a message says so; press **Resolve** above the thread to try again.
- On a chat channel with words for Resolved, **Send and resolve** also tells the customer; its tooltip
  says so. To resolve quietly, send the reply, then choose **Resolve without telling the customer**.
- A private note has no **Send and resolve**, because a note is often written while the work goes on. Add
  the note, then press **Resolve** above the thread.
- A conversation an import keeps in sync with Freshdesk says **Synced from Freshdesk ticket #<number>: reply
  there until your team switches.** Its box opens on **Private note** and **Send reply** stays off until an
  admin selects **I have switched** ([Keep in sync until you switch](import-freshdesk.md#keep-in-sync-until-you-switch)).
- Messages support Markdown.
- **An unsent reply is kept.** What you type stays in this browser for you and that conversation, so a
  reload, the browser's Back or a trip to Settings finds it in the box again. It is removed as soon as you
  send the reply or note. If the send fails, or a reload cuts it off, the text is written back, and the
  next time the conversation opens it is dropped if the reply or note did arrive, so it is never offered
  twice. It also goes seven days after you last opened or edited it, and for every conversation when you sign out, so a
  teammate who signs in on the same browser never sees it. The **Cc** is kept with the text as you left it, so an
  address you removed is not copied when you come back. Attached files are not kept. Another browser or
  device does not see it. Two tabs of the same browser share it, **Cc** included: when you type in one, the other tab's
  box takes the newer text and says **Updated from another tab**, unless you typed different text in that
  tab too. Then your text stays, and the tab says **Another tab has a different draft** with **Use it**
  and **Keep mine**.
- **One press sends once.** The button is disabled while a message is being sent, and every send carries
  its own key, so pressing twice, or retrying after a lost connection, never posts the same note or reply
  twice.
- **Someone replied while you were writing.** When a teammate's reply (or one you sent from another
  tab, or an AI agent's) reached the customer after you started your reply, Colliedesk does not send
  yours. Your text stays in the box, their reply shows above it with its time (an imported reply keeps
  its own time and says where it came from), and you choose **Send anyway** or **Edit reply**. Either
  way you are asked about those replies once. Private notes never trigger it.
- A reply draft an AI agent left shows above the reply box with the
  token's name; you edit it, send it or discard it. Sending it is a reply like any other, so the same
  check applies.
- A draft can carry files (up to 10, like a message). They are listed on the draft, each a download,
  and only your team sees them. Each has a box that is ticked: untick a file to leave it out, and
  **Send** sends the reply with the files still ticked. The customer receives a draft's files only
  when someone sends the draft with them.
- A new draft from the same agent goes on top. The ones before it stay under **Earlier drafts** below
  the waiting draft, with how each ended (replaced by a newer draft, expired after a week, or
  discarded, by whom or when the conversation was resolved or closed), their text and files.
  **Bring back** puts one above the reply box again, files included; the draft that waited there moves
  to **Earlier drafts**. **Show older drafts** loads the ones before. A sent draft does not come back,
  and earlier drafts and their files go 90 days after they ended.
- **Cc** (under the message box) copies colleagues of the customer on a reply; see [Copy other people on a reply](email-channel.md#copy-other-people-on-a-reply-cc).
- **Saved replies** (or `/`) puts a [saved reply](saved-replies.md) into the box, with the customer's name and yours filled in. You can edit it before you send. A saved reply with actions (a [macro](saved-replies.md#macros-actions-with-a-saved-reply)) also sets the status, priority, assignee and tags when you send, and **Undo** takes them back.
- **Articles** puts a link to a published [knowledge base article](knowledge-base.md#link-an-article-in-a-reply) into the box: its title and its help center address on two lines.
- **Attach** (the paperclip under the message box) attaches files to a reply or a private
  note. A message carries at most 10 files and 10 MiB in total. Each chosen file is listed with its
  size; select the **x** next to it to remove it before you send. Over the limit, Colliedesk says so,
  holds the **Send** button and sends nothing until you remove a file. A file you sent stays on the
  message. A reply emails its files to the contact; a private note and its files never leave your team.
- Attachments appear under their message with name and size. Select a file name to download it.
- **Pictures, videos and voice clips** show on the timeline itself, for customer messages, replies and
  private notes alike. Colliedesk goes by the file's type as it was received, not by its name, so a
  photo from a chat app named `image-1` shows too. A picture is a small thumbnail (a few kilobytes,
  made from the photo the first time someone views it); the gallery shows the original; a video and a voice clip
  get a player with play and pause, a bar to move through it, the time, volume, speed (1×, 1.25×,
  1.5×, 2×, 0.75×) and, for a video, full screen. With the player focused, `k` or Space plays and
  pauses, `m` mutes and `f` goes full screen; the arrow keys move the bar or the volume. Nothing loads
  until it is near the screen, and a video or voice clip is not downloaded whole before you play it.
- Select a picture (or the expand button of a player) to open the **gallery** (a clip playing on the
  timeline stops): every picture, video
  and voice clip of the conversation in timeline order, with its position (3 / 7), its name, who sent
  it and when, a **Download** button and a strip of all of them. **Previous** and **Next**, the arrow
  keys or a swipe move through it; **Escape** or **Close** closes it. Pictures embedded in a formatted
  email are part of that email and are not in the gallery.
- Every other file, and a picture or clip the browser cannot show (an SVG drawing, a HEIC photo, a
  voice clip in a format the browser does not play), stays a row to download. Files are never opened
  as a page inside Colliedesk.

**Start a new conversation**
- Select **New conversation**, the pen at the top of the sidebar beside the workspace name (on a phone, in the top
  row beside the logo), or **New conversation** under **Actions** in the search palette.
- **To**: find the customer by name or email, or select **Add a new customer** and enter a name and an
  email address. The new customer is saved together with the conversation: if the email is refused,
  neither is stored. An address that is already a customer says so under the email field, with
  **Use <name>** to pick that customer instead (for a merged address, the customer it was merged into).
- While something is missing, a line next to **Send** says what (a customer, a subject, a message).
- Write a **Subject** and the **Message** (Markdown). **Cc** and **Add attachment** work as in a reply,
  with the same limits.
- **Send** opens the conversation and emails the message from the [email channel](email-channel.md),
  with the subject as you wrote it. The customer's answer joins the same conversation. You land on the
  new conversation, where the message shows **Queued**, **Sent** or **Delivery failed** like any reply.
- If the email is refused, nothing is stored and your text stays in the window with the reason.
- The workspace needs a connected email channel; without one the window says so and cannot send.
- On the hosted cloud trial, email goes only to customers who wrote to you first, so a new conversation
  cannot be sent until you verify your sending domain or choose a plan. The window says so before you
  type, links to Settings and the plans, and takes no input. See [Plan and billing](billing.md).

**Change the conversation**
- **Resolve** above the thread sets an open or pending conversation to Resolved in one press, at any
  screen width, without opening the details. A resolved or closed conversation shows **Reopen** there
  instead, which sets it back to Open. If the change fails, a message under the button says so. Once it is
  resolved with **Send and resolve**, or with **Resolve** while nothing unsent is in the reply box, the next
  conversation of the list opens in its place (the one under it, or the one above at the end of the list;
  one a teammate is writing a reply in is passed over), and a note at the foot of the list says
  **Resolved:** and its subject, with **Undo** (or **Z**). Undo puts it back to Open or Pending, as it was,
  without telling the customer, and opens it again. With a draft not sent in the box, or from the details'
  **Status**, the conversation stays: the note says **Conversation resolved.** (and that your draft is still
  there) with **Next conversation** (or **J**). Resolving the last one of a list says **That was the last
  one in this list.** In Mentions the conversation stays. On a phone the note sits above the reply box.
  When a chat already told the customer, the note names that chat: Undo cannot take that message back.
  The note leaves after 8 seconds (it stays while the pointer is on it); **Reopen** above the thread stays
  the way back. Opening another conversation yourself clears the note. While the change is
  on its way, the button reads **Resolving…**. When the
  change would tell the customer (below), the button reads **Resolve and tell** or **Reopen and tell**,
  and the arrow beside it offers **Resolve without telling the customer** or **Reopen without telling
  the customer** (to add a note or fix a detail).
- Where the workspace asks for ratings ([Customer satisfaction](satisfaction.md)), resolving an email
  conversation a customer started and the team answered also asks the customer, an hour later, by email,
  whether the help was good or bad. The button then reads **Resolve and tell** (its tip: **Resolve and ask
  the customer for a rating by email**), the arrow's **Resolve without telling the customer** says **No
  rating request**, and the note says when it goes (**Ada Lovelace gets a rating request at 3:42 PM.**).
  **Undo** cancels the request before it goes, and the note says **The rating request is cancelled.**
  The timeline shows the request waiting, then as the channel's message **Rating request · not a reply**
  (its Good and Bad links are left out, so no one on the team can rate for the customer), then the
  customer's answer with their comment. The newest answer shows in the header as **Rated Good** or
  **Rated Bad**; pressing it opens the request.

In the details pane (**Show details** on a narrower screen):
- **Status**: a menu; a status changes only once you choose it. Every status can be changed back, for
  example Resolved → Open to reopen. On a conversation whose status may tell the customer, **Tell the
  customer** comes first, ticked each time the menu opens, and says which statuses its channel tells
  (and, where it asks for ratings, **Resolved and Closed ask for a rating by email.**); untick it and the
  status you pick is set quietly, with no rating request.
- **Priority**: Urgent, High, Normal, Low.
- **Assignee**: **Me** first, then each teammate, then **Unassigned**.
- **Tags**: see [Tags](tags.md).
- A change shows the value you picked at once, while it saves. If it cannot be saved, a message under the
  row says so (**Priority not saved. Try again.**) and the row shows the value the conversation still has.

## Live chats

When a help chat [answers live](help-chat.md#answer-live), a visitor who chooses **Talk to a person**
waits for you in the inbox:

- **A notification** tells of each new waiting chat, once, when notifications are on, and the tab's title
  counts the waiting chats. Select it to open the conversation.
- **The list** marks the conversation **Live**, with how long the visitor has waited while nobody answered.
- **The conversation's header** says whether the visitor is here, typing, has left (and where replies
  go: by email to their address, or nowhere while they gave none), or ended the chat, and who answered
  first.
- **The timeline** shows the chat as short bubbles (the visitor on the left, the team on the right) and
  switches to email cards from the first reply that went by email, with a line that says so.
- **Reply** in the reply box as always. While you write, the visitor sees that you are typing. Each reply
  says where it went: **In chat · not seen yet**, **Seen in chat**, **Sent by email**, or **Not delivered · no email**.

## Spam

Junk that reached the support address (adverts, phishing) does not belong in the queue. **Spam** sits
beside **Resolve** above the thread, and in the action bar when rows are selected.

- **Spam** moves the conversation out of the inbox and every view, **All statuses** and search
  included, into **Spam** (in the status menu). Its [response clocks](response-targets.md) stop and
  [Results](results.md) stop counting it. Nobody is told, the customer included.
- The sender is marked too: their later mail opens (or joins) a conversation straight in **Spam**, with
  no notification, no clock and no received notice. Mail from the same address to another workspace is
  not touched.
- A message at the foot of the list names the sender, with **Undo**. Undo is the same as **Not spam**.
- **Spam** in the status menu lists these conversations under one line that says what Spam does. Open one and
  press **Not spam** above the thread, or select several and press **Not spam** in the action bar: each
  goes back to the status it had (a conversation that arrived in Spam goes to **Open**), and mail from its
  sender reaches the inbox again.
- A conversation in Spam keeps its status until it is taken out: **Resolve**, **Set status** and the
  details' **Status** do not apply to it.
- Spam is a status in the [export](export.md) (`spam`); a marked sender's contact carries `spam_since`.

**Move messages to another conversation**
A customer's message that landed in the wrong conversation can be moved, with its files: to another
conversation, into a new conversation of its own (a split), or, for a message of a chat channel's group or
chat, back to the [intake queue](channels.md#intake-queue) as a card to be decided again. Only customer
messages move; the team's replies and notes stay where they are. Nothing is sent to the customer.

In the timeline, the menu beside a customer message's time offers **Move to another conversation…**,
**Split into a new conversation…** and, for a chat message, **Take back to Review**. Moving shows the
customer's other conversations first, or finds one by subject, customer or text; tick the other customer
messages to move with it. When every customer message goes, the move can close this conversation as no new
request. A chat conversation nobody replied in or wrote a note in yet also offers **Not a new request?
Move it…** above its messages (closing is still refused once a person assigned it). The moves out of and into a conversation are listed above its
messages, newest first, with who moved what and where, and **Undo** while the move can be undone; a chat
message says why it is in the conversation (a reply to a message here, a command, a person in
[Review](review.md), or AI). One AI added says how sure it was, the model it asked (or the fallback model that
answered when that one failed), when, and the reason it gave (kept 90 days). A chat message
keeps every line break the customer typed, and a batch of chat messages put together shows each on its own
line. A message taken back waits in Review as a card that says who took it back.
- A message taken back to the queue leaves the conversation (it is kept, not deleted). Until its card is
  decided it is in no timeline, search, AI suggestion or reply thread, and a customer's reply quoting it
  does not find that conversation. Deciding the card adds the message to the conversation chosen, or opens
  one with it; setting it aside keeps it out. One card holds the messages of one customer in one place;
  email and web forms have no queue.
- A resolved or closed conversation that gets a moved message reopens, as it does when the customer
  writes again.
- When every customer message of a conversation goes to another and nobody replied in it, wrote a note
  or assigned it yet, the move can also close it as no new request; it then points to
  where its messages went. Once someone worked on it, closing is refused and only the messages move.
- A message moved into a conversation of another customer stays theirs: replies go to the conversation's
  customer only, never suggest copying the writer and never thread on their mail. The move says so, and
  says when the message came through another channel.
- A customer's later answer to a moved message follows it to where it went.
- Every move can be undone: the messages go back, a conversation the move closed reopens, a status it
  changed comes back while nobody changed the conversation or wrote in it since, and a conversation a
  split opened closes and points back. Only the newest move of a message can be undone, and a message
  taken back to the queue only while its card waits.

**Trial and locked workspaces** (hosted cloud only)
During the trial a banner under the workspace name shows the days left. When the trial or the
subscription ends, the inbox is replaced by a page that says so, with the ways forward for admins.
See [Plan and billing](billing.md).

## Request an article

When a conversation asks something the help center does not answer, select **Request article** at
the top of the conversation (with the rights to read conversations and articles,
`conversations:read` and `kb_articles:read`). The question is filled in from the subject and the note
from the customer's last message; change them or select **Request** at once. The request shows in
[Knowledge gaps](knowledge-base.md#gaps) within a moment, counted with the other conversations that
asked and linked back here. The customer is not told and nothing is sent.

- When an open request with close words exists, the dialog names it and the button becomes **Add this
  conversation to it**, so the conversation joins that request instead of opening a second one.
- A conversation asks once. Asking again with the same words changes nothing; other words move its
  request.
- **Undo** in the confirmation takes the request back. A gap left with no signal goes away.
- Email addresses, numbers of 6 digits or more and the customer's name and company are hidden before
  the request is saved.

## Telling the customer

- A conversation of a chat (a Zalo OA) tells its customer when its status is set to Pending, Resolved or
  Closed, or reopened, if its channel has words for that status (an email conversation a Zalo message was
  moved into is told on that chat) (a Zalo OA's **When a conversation's
  status changes**, see [Zalo OA](zalo.md#when-the-status-of-a-conversation-changes)). The words come from the
  channel, as its own message, shown in the timeline as **Sent by the channel · not a reply**. Email and
  web form conversations are never told.
- Every way to set a status has a quiet one: the arrow next to **Resolve** / **Reopen**, unticking **Tell
  the customer** in Status, or **Tell customers** in the bulk bar.
- When a status was set by something other than a person on your team (an AI agent, the customer
  writing or typing Reopen, the import, or the channel closing it by itself), a quiet line in the
  timeline says who, at the time it happened.
- A status change that would tell a customer needs `messages:send`.

## For developers and AI agents

The routes are in `contracts/openapi.yaml`; the MCP tools are in [MCP](mcp.md).

- Moving your email: `GET /api/v1/channels/email`, or the MCP tool `colliedesk_email_channel_get`, gives
  the same facts in one call: `mail_switch` (the mailboxes, each with `old_help_desk`, and whether the
  workspace finished an import), `mail_through_mailbox` and `answers_before_forwarding`.
- A wrong id: `GET /api/v1/conversations/{id}` and `GET /api/v1/contacts/{id}` answer `404 not_found` for an id
  that is not there, also for something that is not an id. Other requests under such an id, for example its
  messages, can answer `400 invalid_request` for something that is not an id.
- Search: AI agents search the same way as the inbox with `colliedesk_inbox_search` (conversations) and
  `colliedesk_contacts_find` (customers).
- Filters and counts: the inbox filters are the filters of `GET /api/v1/conversations` and of
  `colliedesk_inbox_search`. `counts=true` on `GET /api/v1/conversations` returns the status counts
  (`status_counts`).
- Reply drafts: an AI agent leaves a reply draft with `colliedesk_reply_draft`.
- Conversation numbers: `GET /api/v1/conversation-number-series` lists the series.
  `PUT /api/v1/conversation-number-series/{series}` adds or changes one. It needs `workspace:update`, which
  the Admin role holds; an agent token with it does it at once. The MCP tools are
  `colliedesk_number_series_list` and `colliedesk_number_series_set`.
- Find by code: `?ref=` on `GET /api/v1/conversations`, or `ref` of `colliedesk_inbox_search`, finds a
  conversation by its code, with the same matching as the inbox.
- Saved views: AI agents use them through the `colliedesk_saved_view_*` tools.
- Live chats: AI agents wait for visitors with `colliedesk_live_chats` and answer with `colliedesk_reply_send`;
  the route is `GET /api/v1/live-chats?wait=`.
- Who else is on a conversation: the `viewing` field of `GET /api/v1/inbox/activity` gives the same list.
  `PUT /api/v1/conversations/{id}/presence` reports presence on one conversation.
- Change many conversations: `PATCH /api/v1/conversations` with `{"ids": [...], "changes": {...}}` makes
  the same change as the bulk bar.
- Send once: send the same `Idempotency-Key` header on every retry of one message, so it is posted once.
- Start a conversation: AI agents use the MCP tool `colliedesk_conversation_start`, or
  `POST /api/v1/conversations` with `body` (and `contact: {name, email}` to add the customer with it).
- Spam: AI agents use `colliedesk_conversations_spam` (permission `conversations:update`). The route is
  `PUT /api/v1/conversations/spam` with `{"ids": [...], "spam": true}` (or `false` for Not spam).
- Request an article: AI agents use `colliedesk_kb_article_ask` (one call; `gap_id` joins an open
  request, `colliedesk_kb_gaps_list` with `similar` finds the close ones); `withdraw`
  true on it takes the request back. The routes are `POST` and `DELETE
  /api/v1/conversations/{id}/article-request`.
- Move messages: AI agents use the MCP tools `colliedesk_messages_move`, `colliedesk_message_moves_list`
  and `colliedesk_message_move_undo`. The routes are `POST /api/v1/conversations/{id}/messages/move`
  (`message_ids`, `to: {conversation_id}`, `{new: {subject}}` or `{queue: true}`, `close_source` to close
  the emptied conversation), `GET /api/v1/conversations/{id}/message-moves` (the moves out of and into a
  conversation) and `POST /api/v1/message-moves/{id}/undo`. Moving and undoing need
  `conversations:update`. The answer flags a message moved to another customer (`other_contact`) or from
  another channel (`other_channel`). Send the same `Idempotency-Key` header on every retry of one move or
  undo: a repeat answers what the first one got.
- Telling the customer: `notify: false` on `PATCH /api/v1/conversations/{id}` and on the bulk change sets
  a status quietly. An AI agent whose token lacks `messages:send` is refused with the channel that would
  tell the customer, and can set the status quietly with `notify: false` instead.
- Time: `GET` and `POST /api/v1/conversations/{id}/time-entries`, `PATCH` and `DELETE`
  `/api/v1/conversations/{id}/time-entries/{entryId}`, `POST .../{entryId}/restore`. MCP tools:
  `colliedesk_time_entry_save`, `colliedesk_time_entry_delete`, `colliedesk_time_entries_list`.
