# Import from Freshdesk

Colliedesk copies a Freshdesk account into a workspace through the Freshdesk API: in the app under
**Settings > Data > Import from Freshdesk** (admins, no terminal needed), or with the `collie import freshdesk`
command on your own server. Both end with a reconcile report that compares what Freshdesk holds with
what Colliedesk now holds. If anything is missing, the report says **FAILED** and lists the Freshdesk
ids. If the totals could not be confirmed, it says **UNVERIFIED**. Run the import again to retry:
finished items are never copied twice. Your Freshdesk account is not changed.

## What is imported

| Freshdesk | Colliedesk |
|---|---|
| Contacts | Contacts (matched by email when the contact already exists) |
| Companies | The contact's **company** |
| Agents | Matched by email to your Colliedesk agents; otherwise the author name is kept |
| Tickets, including archived tickets | Conversations with the original subject, status, priority, assignee, tags and timestamps |
| Ticket description, replies, incoming replies, private and public notes, forwards | Timeline messages with the original author, time, from/to/cc/bcc and Freshdesk kind. A forward to a third party and a public note become notes, never replies to the customer |
| Automatic replies Freshdesk flagged (an out-of-office, a messenger or bot acknowledgement) | Shown as one line, "<sender> sent an automated response", with a chevron that opens the message. Tickets imported before this was added keep those replies as ordinary messages; import them again to fold them |
| Ticket type, channel, due dates, cc and forwarded-to addresses | Shown in the conversation details |
| Custom ticket fields and their values | [Conversation fields](conversation-fields.md). See "Ticket fields" below |
| Groups, who is in them and each ticket's group | [Groups](groups.md). See "Groups" below |
| The Freshdesk mailbox a ticket was sent to | Kept with the conversation (`origin.mailboxes`). With [several email channels](email-channel.md#several-mailboxes), replies leave from the channel with that support address, otherwise from the default one. If Freshdesk does not list its mailboxes, the report warns `email_configs_unavailable` and the ticket's other addresses are used |
| Original message HTML | Shown formatted on the message in a locked frame that runs no scripts; **Show plain text** switches to the text. Remote images load through the Colliedesk image proxy |
| Attachments | Files stored by Colliedesk, each with a SHA-256 checksum |
| Images inside a message that Freshdesk hosts | Stored by Colliedesk with a SHA-256 checksum, embedded in the formatted message, and also listed as files in the plain-text view. See "Images inside messages" below |
| Time entries | Time entries (agent, minutes, note, billable, time), shown under **Logged** in the conversation details ([Log time](inbox.md#log-time)) |
| Canned responses | [Saved replies](saved-replies.md), titled `<folder name> / <title>` so the folder is still visible. See below |
| Knowledge base (solutions): categories, folders, articles and their translations | Knowledge base collections and articles with the original dates and author. See "Knowledge base" below |

Status mapping: Open → Open, Pending → Pending, Resolved → Resolved, Closed → Closed. Custom
statuses become Pending and are listed in the report. Priority: Low → Low, Medium → Normal, High → High, Urgent → Urgent. An unknown priority becomes
Normal and is listed in the report.

The report lists what is **not** imported, for example custom contact fields.

### Ticket fields

Each custom ticket field becomes a [conversation field](conversation-fields.md) with the same name:

| Freshdesk field | Colliedesk |
|---|---|
| Text, paragraph | Text |
| Number, decimal | Number; long numbers keep every digit |
| Dropdown | Dropdown with the same choices. A value that is no longer a choice in Freshdesk comes over as an archived option |
| Date | Date |
| Checkbox | Dropdown with **Yes** and **No**. Freshdesk asks for a tick when the field is required; here **No** also fills it in |
| Dependent field (up to 3 levels) | One dropdown per level. Every value comes over; which choice belongs under which is not kept |
| Any other type with a single text or number | Text or number, noted in the report |

- A field Freshdesk requires to close a ticket arrives **Needed to resolve**; the report names these.
  Turn it off in **Settings → Conversation fields** if your team does not want it. Imported tickets
  keep the status they had.
- A field your team already has with the same name and type is used as it is. With another type, the
  import makes `<name> (Freshdesk)`.
- A value that does not fit (too long, of another kind, or a field past the limit of 100) is kept
  in the conversation's **Imported ticket** details and in the export, and the report counts it. Once
  there is room (you archived another field, say), the next full import puts it into its field (a sync
  pass does not). A field name
  longer than 80 characters is shortened.
- **Running again or syncing** brings Freshdesk's changes to values the import wrote. A value someone
  set or cleared in Colliedesk stays, and the report counts it. Field names, the needed setting, order
  and archiving are yours after the first import; a later run only adds new dropdown choices, and a
  choice you renamed keeps your name. If Freshdesk's new value does not fit, the old imported one is
  cleared rather than left to read as current.
- **You imported before Colliedesk had fields?** Run the import again: it fills them on the tickets
  already here. While a sync is on, a pass only reads changed tickets; the full run when you select
  **I have switched** fills the rest.
- If Freshdesk refuses the list of ticket fields to your API key, the report warns
  `ticket_fields_unavailable`, the status is `UNVERIFIED` and the values stay in **Imported ticket**.

### Groups

Each Freshdesk group becomes a [group](groups.md) with the same name and description, its people and the
tickets Freshdesk has in it.

- A group your team already has with the same name (case does not matter) is used as it is, and gets the
  people added. A name longer than 80 characters is shortened, and the report says so.
- People who have no account here yet are listed on the group as **Waiting to join**. They are in it as
  soon as they join the team with the same email address, or when you link them on the import page. Linking
  a Freshdesk agent to another person moves the places the import gave them.
- Importing does not unassign anyone: the group and the assignee both come from Freshdesk.
- **Running again or syncing** brings a ticket's new group from Freshdesk. A group someone picked or
  cleared in Colliedesk, a person or an AI agent or a rule, stays, and the report counts it. Group names are
  yours after the first import, and someone you removed from a group is not added back. Someone Freshdesk
  took out of a group before they joined your team stops waiting for it. A group you deleted here comes
  back only for a ticket whose group nobody chose in Colliedesk.
- **You imported before Colliedesk had groups?** Run the import again: it fills them on the tickets
  already here, without changing when they were last updated.
- A ticket whose group no longer exists in Freshdesk keeps the group's number in its details, and the
  report lists it.
- Automatic assignment, business hours and escalation settings of a group are not imported.
- If Freshdesk refuses the list of groups to your API key, the report warns `ticket_groups_unavailable`
  and the status is `UNVERIFIED`. Past the limit of 100 groups in use, the report warns
  `ticket_group_limit`.

### Canned responses

Each canned response becomes a shared saved reply. The text is the plain-text version Freshdesk
provides; when there is none, the HTML version is reduced to text. Placeholders are changed where
Colliedesk has the same meaning:

| Freshdesk | Colliedesk |
|---|---|
| `{{ticket.requester.name}}`, `{{ticket.from_name}}` | `{{customer.name}}` |
| `{{ticket.agent.name}}` | `{{agent.name}}` |

Every other placeholder, for example `{{ticket.url}}`, stays in the text as written and is listed in
the report under **Freshdesk placeholders left as written**. Edit those saved replies before you use
them.

The report also lists, by Freshdesk id, what does not come over:

- **Files attached to a canned response.** Saved replies hold text only. Download the files from
  Freshdesk if you still need them.
- **A canned response with no text.** There is nothing to import.
- **A personal folder.** Saved replies are shared by the whole workspace, so responses in a personal
  folder are **not imported** by default. The report lists their Freshdesk ids under **Canned
  responses in personal folders, not imported**. To share them, run the import again with
  `--include-personal-canned-responses`.
- **An image in the HTML** of a canned response. Saved replies hold text only, so the image is dropped
  and the report warns (`saved_reply_images_dropped`). Links are kept as `text (address)`.

A canned response whose title is already taken by another saved reply is imported as
`<title> (Freshdesk <id>)`. An existing reply is never changed. If the workspace would pass 500 saved
replies, or a text is longer than 20 000 characters, that item is listed under **Failures** and the
status is `FAILED`. If Freshdesk fails to list the folders (not a refusal, for example server errors),
the tickets still import; the report shows a failure for the canned responses and the status is
`FAILED` until you run the import again. Running the import again never adds a canned response twice and never overwrites
a saved reply your team edited or deleted. If your Freshdesk plan has no canned responses (Freshdesk
refuses them), the report says so and this does not change the status.

### Knowledge base

The whole knowledge base is imported on every run, whatever `--since` says:

| Freshdesk | Colliedesk |
|---|---|
| Category | Top-level collection |
| Folder, subfolder | Collection inside it, then a collection inside that one |
| A folder nested deeper | A third-level collection named after its folders, for example `Advanced / Deep`, listed under the warning `kb_folder_flattened` |
| Article | Article in Markdown with its title, search title and description, original created and updated dates, and the author when a Colliedesk agent has the same email. Its Freshdesk votes count toward the article's [helpful count](knowledge-base.md#votes-from-readers) until someone resets it. Tags and views stay in the export (`source_meta`) |
| Article images hosted by Freshdesk | Stored by Colliedesk in the knowledge base media library, named after the file in the image address, with the alt text of the image (at most 500 characters); the article points at the stored copy. Their bytes stay as Freshdesk served them |
| Files attached to an article or a translation | [Files](knowledge-base.md#attach-files) in the knowledge base media library, listed under the article (or translation) in the same order. A file over 25 MB, of a type Colliedesk does not accept, or past 100 MB per article fails, and the report gives the file name and the reason |
| Translations | [Translations](knowledge-base.md#translations) of the same article, with their status (published in Freshdesk stays published, everything else is a draft), search title and description. The votes of a published translation count toward its article's [helpful count](knowledge-base.md#votes-from-readers) until someone resets it. Tags and views stay in the export (`source_meta`) |
| Category and folder names in other languages | The collection's [names in other languages](knowledge-base.md#collection-names) |
| Supported languages | The help center's [languages](knowledge-base.md#languages): those your Freshdesk portal shows (`portal_languages`) are shown, the others hidden. The Freshdesk primary language becomes the help center's while it has no languages or articles of its own; otherwise it stays and the report warns `kb_primary_language_differs`. `import undo` gives back the primary language the help center had, unless someone changed it since (undo then says it kept it) |

An article is **published** only when it is published in Freshdesk and its category is in a
Freshdesk portal. Everything else is imported as a **draft**. Each folder's visibility becomes its
collection's [visibility](knowledge-base.md#visibility), so an internal article never becomes public by
mistake: **All Users** is Everyone, **Logged-in users** is Signed-in customers (customers read it after
[signing in to My requests](help-center-requests.md#articles-for-signed-in-customers)), **Agents** is
Agents only, **Bots** is Help chat only. A folder limited to selected companies or segments is kept for
**Agents only** until Colliedesk has that limit; the report lists each one under
`kb_folder_limited_to_some_customers`. While the help center takes no customer requests, the report lists
the folders for logged-in users under `kb_folder_for_signed_in_customers`: customers sign in through
Customer requests, so nobody reads them until you turn it on. Folders for logged-in users imported before Colliedesk had
Signed-in customers stayed **Agents only**, and an import never shows a collection to more people: in the
knowledge base list, keep **Who can see: Agents only** and set those collections to **Signed-in
customers** (it needs the right to publish). A subfolder that becomes a collection beside its parent gets
the most restrictive visibility of the folders it no longer sits in. The report lists the
drafts by reason; publish the ones that should be public.

If your Freshdesk account has several portals, each portal becomes a
[help center](knowledge-base.md#several-help-centers) of its own:

- The portal with the most categories goes on your primary help center, which keeps its name.
- Every other portal gets a new help center, named after the portal in Freshdesk, at
  `<primary address>/<handle>`. The handle comes from that name (`portal-<id>` when the name gives
  none, `-2`, `-3` when it is taken). When Freshdesk gives no name, the help center is called
  `Portal <id>` and the report says so: rename it in Knowledge base → Settings → Help centers.
- A new help center starts **off**, so nothing new is public before you look at it: select **Turn on**
  on its row in Knowledge base → Settings → Help centers.
- A category shown in several portals is shown in each of their help centers.
- A workspace has at most 20 help centers. A portal past that goes on the primary help center, and
  the report says so.

The preview lists the help center each portal will get, and the report lists the one it got (Settings
→ Import, the Markdown report, and `knowledge_base.help_centers` in the JSON). Running the import again
keeps each portal on its help center and makes no new ones; the preview does not read that, so it
can list a portal as getting a help center that an earlier run already made (a dry run on the command
line does read it). A help center your team
deleted is not made again: that portal's categories go on the primary. `import undo` deletes the help
centers the import made, unless your team gave one a custom domain or pointed a help chat or web
form at it (undo then names it), and never
touches the primary or the help centers your team made.

When Freshdesk moves a category to another portal after an import (or an import from before portals
had help centers put every category on the primary), the next run shows its collection on that
portal's help center and takes it off the primary help center, where the earlier import put it. The
report lists each collection it took off (`knowledge_base.taken_off_primary`). On the primary help
center, its articles' old Freshdesk addresses (`/support/...`) now lead to the search, and their
Colliedesk addresses there (`/a/...`) are not found. Links an earlier run wrote to those articles, or
to the collection on the primary (`/c/...`), in articles and saved replies nobody changed, are written
again in the same run to the help center that shows them; while that help center is off they stay
and the report lists them (see "Old help center links"). A collection stays on the primary, and
the report says why (`kept_on_primary`), when:

- it was not placed by an import: someone on your team chose where it is shown (saved its **Shown
  on** setting) since the import, or changed the collection before this version, or it was imported
  from the command line before this version;
  change that setting to take it off yourself, or
- the portal's help center does not serve its address yet: it is off (the import makes new help
  centers off), or it has no custom domain while the primary help center is off. Turn it on, then
  run the import again to take the collection off the primary.

A dry run lists what an import would do with each collection and changes nothing. When Freshdesk shows
the category on the primary portal again, the next run puts the collection back on the primary
(`back_on_primary`), unless your team chose where it is shown since. `import undo` puts a collection
it keeps back on the primary too, unless your team placed it since (undo names it). A help center
your team takes a collection off stays that way when you import again. Articles that an import from before
this change kept as drafts only because their category was in another portal are published by the
next run, unless your team changed them since. A portal that failed to get its help center on an
earlier run and is now past the limit no longer fails the report. Old portal links lead to the help
center that shows each article or collection (see "Old help center links").

A Freshdesk callout card becomes a [callout](knowledge-base.md#callouts): Note and Info as Note, Tip
and Idea as Tip, Warning as Warning. A card of another type becomes a plain quote.

Markdown cannot hold everything HTML can. A YouTube or Vimeo video embedded in an article is kept and
plays on the help center (see [Videos](knowledge-base.md#videos)). Other embedded video and iframes,
forms and scripts are left out of the article, a table cell that spans several columns is repeated in each, and a table whose cells hold
several lines or a list becomes plain text (the words stay). The report names the
articles under the warning `kb_article_markup_dropped`. The original HTML stays with the article and
is in the export.

An image Freshdesk no longer has stays a link and is listed. An image that fails to download for
another reason makes the status `FAILED`; run the import again. A file that cannot come over (too
large, a refused type, a failed download) also makes the status `FAILED`: the report lists it under
**Knowledge base files** with its reason, and the article keeps the other files. Save that file
from Freshdesk, or convert it to an accepted type and attach it in Colliedesk.

The import refuses, before it writes anything, a knowledge base that does not fit: more than 2,000
articles in the workspace (articles in the trash count), 1,000 collections or 10,000 images in the media
library (counting its trash and every image and file the import would bring in), or an article longer than
100,000 characters once converted. A text is never cut. `--dry-run` lists what does not fit.

Running the import again updates an article that changed in Freshdesk, unless your team changed it in
Colliedesk since, or it has [unpublished changes](knowledge-base.md#unpublished-changes): then your
version stays, published text and unpublished changes alike, and the report lists the article under
`kb_article_changed_in_both`. Unpublished changes you discarded do not count. If a folder is shown to fewer people in Freshdesk, the next run
restricts its collection to match and the report lists it under `kb_collection_restricted`; a folder
shown to more people never opens its collection, so change it in Colliedesk. If an article's category
left the portal, the next run makes it a draft again, unless your team changed it since: then it stays
published and the report warns (`kb_article_published_but_not_public`). When a portal changes the
other way, the article stays a draft; publish it in Colliedesk. The same goes for each translation: a newer Freshdesk translation replaces one nobody
changed in Colliedesk and with no unpublished changes, and the report lists the others under
`kb_translation_changed_in_both`. An
article whose text changed in Freshdesk while its translation did not gets that translation marked
**Outdated**. `import undo` removes the imported articles and collections, but keeps an
article your team edited, restored or deleted since, one with unpublished changes, or one of whose
translations your team changed, added or has unpublished changes on, and the collections that hold it or your own articles. From an article that stays, undo
removes the translations only the import wrote; it also removes the collection names the import
wrote (not one a person set) and the languages it added that hold nothing any more. An imported image someone kept in the media library stays too, and undo says how many. Undo removes the imported files no article lists any more, but keeps a file someone kept in the media library or replaced, and says how many. If Freshdesk has no knowledge base, the report says so. If Freshdesk refuses it (the API key
may lack the right), the status is `UNVERIFIED`.

### Old help center links

Your customers, search engines and old emails know the addresses of your Freshdesk help center
(`https://acme.freshdesk.com/support/solutions/articles/12345-reset-your-password`). After the import
they keep working on every address of your Colliedesk help center: its own address, and your custom
domain once it points at Colliedesk (see [Public help center](knowledge-base.md#public-help-center)).

| Old address | Goes to |
|---|---|
| `/support`, `/support/home`, `/support/solutions` | The help center's home page (permanent redirect, 301) |
| A category `/support/solutions/<id>` or folder `/support/solutions/folders/<id>` | Its collection, while something in it is published (301) |
| An article `/support/solutions/articles/<id>-<title>` | The article, while it is published (301) |
| An article, folder or category that is a draft, in the trash or was never imported | The help center search for the words of the old address (temporary redirect, 302, so publishing it later takes over) |
| `/support/search?term=...` | The help center search for the same words |
| Any other `/support/...` page (sign-in, tickets) | The home page (302) |

A language prefix such as `/de/support/...` and capital letters (`/Support/Solutions/...`) are
understood the same way. The redirects work only while the help center is on.

The import also rewrites Freshdesk links inside the imported articles, their translations and the
saved replies, so they point at the new pages. It rewrites links on your account's address
(`acme.freshdesk.com`), on the custom domain you set for the help center, on the old help center
address you give (below), and relative links such as `/support/solutions/folders/12`. A link keeps
its `#section` part. An old search link goes to the help center search for the same words. It does
this only:

- while the help center is on. Turn it on first, or run the import again after turning it on;
- when the import knows the server's address. On the command line that is `APP_ORIGIN`, as the
  server has it; without it nothing is rewritten and the report says so;
- for articles and saved replies nobody changed in Colliedesk since the import. Changed ones are left
  as they are and listed. A translation has its own history: a translation someone changed is left,
  even when its article was not;
- for links to a page that is public now. A link to a draft, or to something not imported, stays as
  written and is listed. So does a link to an old portal page the help center has no counterpart for,
  such as the sign-in page. A link to the old ticket form (`/support/tickets/new`) or to the old
  ticket list (`/support/tickets`, `/support/tickets/<number>`) points at the help center's
  **Submit a request** or **My requests** page while its [request form](#request-form) is on; while
  it is off, the link stays as written and is listed.

An address written as code (`` `https://acme.freshdesk.com/support/...` `` or in a code block) is an
example, not a link: it is left as written.

If your Freshdesk help center had a domain of its own, such as `support.acme.com`, give it so its
links are rewritten too: `--old-help-center-domain support.acme.com` on the command line, or **Old
help center address** when you import in the app. A `/support/solutions/...` link on a host the
import does not know is listed with that advice, and the section stays `UNVERIFIED`.

With [several help centers](knowledge-base.md#several-help-centers), each article, folder or category
leads to the help center that shows it: `<primary address>/<handle>/a/...` for a portal's help center,
or that help center's own custom domain once it is active.

- A link inside an article goes to the help center that shows that article, when it shows the linked
  item too, so readers stay on the same help center. Otherwise, and in saved replies, the primary help
  center comes first, then the others in the order of Knowledge base → Settings → Help centers.
- A help center counts while it is on. One at `<primary address>/<handle>` also needs the primary on,
  since its pages are below the primary's address; one with its own active custom domain does not. A
  link to something only help centers that are off show stays as written and is listed; the report
  names the help centers to turn on. Turn them on, then run the import again.
- A link an earlier import wrote to a help center that does not show the article (before this,
  every link went to the primary) is written again to one that does, on the next run, while nobody
  changed the article or saved reply holding it. So is a link inside an article that went to the
  primary while the article's own help center was still off: once you turn that help center on and
  run the import again, the link moves there. A link that already leads to the article on its
  article's help center is left as it is, also when that help center is turned off later.
- An old address of a portal (`/support/solutions/articles/<id>`) is counted for the help center
  that shows its item. It redirects there when the old portal's domain points at that help center
  (its custom domain), or below its handle (`<primary address>/<handle>/support/...`). On the
  primary's address, an article the primary does not show goes to the search.

A link to a folder or category points at the collection's address, which is made of collection
names (`/c/billing/cards`). If you rename or move that collection later, the link breaks, since that
change is not redirected. The old Freshdesk address keeps leading to the collection.

Running the import again changes nothing that already points at the help center. `import undo` removes
the rewritten articles and saved replies like every other imported item; an earlier text stays in the
article's or saved reply's history. The original HTML of an article is never changed.

The report has a section **Old help center links** (`links` in the JSON and in the app) with its own
status: `OK` when the help center is on, every old address leads to a public page and no Freshdesk
link was left behind. Otherwise it is `UNVERIFIED` and says why; this does not change the import's
status. Links on `acme.freshdesk.com` itself, in emails your customers keep, stop working when you close
the Freshdesk account: move your custom domain to Colliedesk before you close it.

### Search Console and the move of your domain

If your team verified the old help center in Google Search Console or Bing Webmaster Tools by pasting
a `<meta>` tag into the Freshdesk portal head, the import copies that verification, so the new help
center stays verified when your DNS switches. It reads the public home page of the old help center
(`https://acme.freshdesk.com/support/home`, without your API key) and takes the `content` of the
`google-site-verification` and `msvalidate.01` meta tags in its `<head>`. A tag in the body or in a
script does not count.

- A token is copied only when the help center has none of that kind yet. One you set in
  [Knowledge base → Settings → Search Console](knowledge-base.md#search-console-and-bing-webmaster-tools)
  is never replaced.
- A value that is not 16 to 100 letters, digits, `-` or `_` is not copied; the report says so.
- A dry run reads nothing. `import undo` leaves the tokens: they only prove who owns the address.
  Remove them in Settings if you do not want them.

The report has a section **Search Console** (`search_console` in the JSON and in the app) that says,
for Google and for Bing, whether the token was carried over, the help center already had one, the old
head had none, or the token had the wrong shape. It never prints a token. If the old home page could
not be read, the section is `UNVERIFIED` and says why; add the tokens in Settings by hand. This does
not change the import's status.

### Header and footer of the old help center

The same read of the old home page (`/support/home`, once, without your API key) carries the
labels of its tabs into [Brand](knowledge-base.md#home-and-solutions-labels):

- The **Home** and **Solutions** tabs keep their words as the help center's Home and Solutions labels.
  A label is copied only when the help center has none yet: one you set in Brand is never replaced.
  A word the help center already uses in its primary language (Home, Solutions, in any case) is not
  copied, so every language keeps its translation. A label longer than 40 characters, or empty, is not
  copied.
- The **Tickets** tab is not copied as a label: it turns on the help center's
  [request form](#request-form), whose **Submit a request** and **My requests** links the header
  shows. Tabs that lead to a page Colliedesk does not have, such as **Forums**, and the sign-in and
  sign-up links, are not copied.
- A dry run reads nothing. `import undo` leaves the labels; change or clear them in Brand.
- Only the account's main portal is read, and only the main help center is written. With several
  portals, the report says so; set the others in Brand.

The report has a section **Old help center home page** (`portal_home` in the JSON and in the app). It
says, for each tab, whether its label was carried over, the help center already had one, it was the
same as the help center's own word, or the tab was not there, and lists under **Not copied** each tab
and link it did not copy (Forums, sign-in and sign-up links, a label it cannot use, the ticket links
while the request form is off), with the reason. If the old home
page could not be read, the section is `UNVERIFIED` and says why; set the labels in Brand by hand. This
does not change the import's status.

### Contact link

The same read of the old home page also carries its contact link to the help center's
[brand](knowledge-base.md#brand), when the brand has none yet:

- the first `mailto:` link in the old header or footer (a subject it carries is dropped: the help
  center writes its own), else
- a link to a page on another site (not `*.freshdesk.com`, not the portal itself) whose text is
  **Contact us**, **Submit a ticket** or the word for Contact in a language the help center speaks.

A link to Freshdesk's ticket form (`/support/tickets/new`) is not the contact link: it turns on the
help center's [request form](#request-form) instead. A contact link you already set is never
replaced, and **Show a contact link** is left as it is. `import undo` leaves the link. The report's
section **Old help center home page** (`portal_home.contact` in the JSON) says whether the link was
carried over (an email address or a contact page), the brand already had one, the old page had none,
or one was found but not carried over (**Not copied** says why); **Open Brand settings** goes on from there.
Without a contact link the pages link your support address anyway (see
[brand](knowledge-base.md#brand)).

### Header, footer and social links

From the same home page, the import copies the links of the old portal's header and footer to
[Knowledge base → Settings → Brand](knowledge-base.md#brand) of the primary help center:

- A link in the header to another site becomes a **header link** (up to 5), one in the footer a
  **footer link** (up to 10), with the text it showed as its label. The old
  [contact link](#contact-link) is never also a footer link; when Brand already has a contact link,
  the old contact page is listed under **Not copied**.
- A link to X (or Twitter), LinkedIn, Facebook, YouTube, GitHub or Instagram becomes that network's
  **social account**; the first one of each network wins.
- The website the old logo opened becomes **Your website**.
- Each group is copied only while Brand has nothing in it: links you set are never replaced. A dry
  run reads nothing, and `import undo` leaves the links.

The report's section **Old help center home page** (`portal_home` in the JSON) says how many header,
footer and social links were carried over, and lists each link it did not copy with the reason: an
`http://` address, no text to use as a label (an icon that is not a social network), a label longer
than 40 characters, more links than Brand holds, a page of the old portal Colliedesk does not have,
or Freshdesk's own link. Add those by hand in Brand if you need them. An account with several portals
has only its main portal's home page read; the section says so. If the page could not be read, the
section is `UNVERIFIED` and says why; this does not change the import's status.

### Request form

When the old home page's header or footer links Freshdesk's ticket pages (**Submit a ticket** at
`/support/tickets/new`, the **Tickets** tab, **Check ticket status** at `/support/tickets`), your
customers sent requests from the old help center. The import then turns on the primary help center's
[request form](help-center-requests.md) (**Customer requests** in **Knowledge base → Settings → Help
center**): its pages **Submit a request** and **My requests**, which the help center's header links.
Those old links are not also copied as header or footer links.

- The form sends a confirmation email, so the server must be able to send email (SMTP and
  `MAIL_FROM_DOMAIN`, see [email](../self-host/email.md)). When it cannot, the import does not turn
  the form on and the report says what to set.
- It is turned on only while the help center has no request form yet. Once someone turned it on or
  off, an import or a sync never changes it again: a form you turned off stays off, and the old
  ticket links are then listed under **Not copied** with how to turn it on.
- Links to the old ticket pages in imported articles and saved replies point at the new pages while
  the form is on (see [Old help center links](#old-help-center-links)), and the old addresses
  redirect there: `/support/tickets/new` to **Submit a request**, `/support/tickets` and
  `/support/tickets/<number>` to **My requests**. While the form is off they go to the help center's
  home page.
- A dry run reads nothing, and `import undo` leaves the form as it is: turn it off in the help
  center settings.

The report's section **Old help center home page** (`portal_home.request_form` in the JSON) says
whether the form was turned on, the help center already had it (on, or kept off), the old page had no
ticket form, the server cannot send email (`needs_email`), or the page could not be read.

### Article counts

A Freshdesk portal can show each folder's number of articles beside its name ("Getting Started 7").
When the old home page did, for the folders that the import brought over (a number beside at least
half of the folders it lists; category headings, which Freshdesk shows without a number, do not
count), the import turns on
[article counts](knowledge-base.md#article-counts) in **Knowledge base → Settings → Brand → Topics** of
the primary help center. It reads the same home page as above, once, and only its HTML: a number the
old portal hid with its own CSS still counts as shown, and one it added with CSS is not seen. A "View
all 7" link alone never turns it on.

The setting is turned on only while nobody set it. Once someone turns it on, or turns it off after it
was on, in Brand or through the API, an import or a sync never changes it again. Saving Brand with the
box left unticked on a help center that never had it on changes nothing, so an import can still turn
it on. A dry run reads nothing, and `import undo`
leaves it. The report's section **Old help center home page** (`portal_home.article_counts` in the
JSON) says whether it was turned on (and for how many of the old page's folders a number showed),
Brand already had it set, it was left off (the old page showed no number, or lists no folder), or the
page could not be read.

### Article author

Freshdesk shows an article's author on its page only when the portal's theme turns it on, and the API does
not say whether it does. After the knowledge base, a full import reads one public article page of the old
main portal (no API key; the lowest-numbered published article everyone may read, whose author is a named
agent whose name is not in its title or text) and looks for the author's name outside the article's text,
header and footer. When the page names the author, the import turns on **Show the author on articles**
([help center settings](knowledge-base.md#help-center-settings)) on the main help center. It does so only
while nobody has set it: a help center whose setting was turned on, or turned on and off again, keeps it, and
a re-run or a sync never turns it back on. A dry run reads nothing, and `import undo` leaves the setting.

Every imported article keeps its Freshdesk author when that agent has an account here (matched by email
address); the help center shows their [public name](team.md#set-a-public-name), never the email address.

The **Old help center home page** card of the report adds **Article author**: turned on, as on the old article
page; kept (help center settings already had it); left off (the old article page showed no author); or not
checked, with the reason. A line counts the articles whose Freshdesk author has no account here: invite them,
then run the import again to show their names. **Open help center settings** leads to the switch. In the
JSON it is `portal_home.author`: `state` (`turned_on`, `already_set`, `not_shown_on_old_portal`,
`unverified`), `detail` and `unlinked` (that count). It never changes the import's status.

### Old `*.freshdesk.com` addresses

If your help center had its own domain, point it at Colliedesk with a 301 at your DNS provider (see
[Custom domain](knowledge-base.md#custom-domain)). If it was only on `acme.freshdesk.com`, Freshdesk
cannot answer 301 from that address, so **Knowledge base → Settings → Old Freshdesk links** gives you a
snippet to paste into the portal before you cancel:

1. Say which Freshdesk plan the account is on. Only the **Pro** and **Enterprise** plans can add code to
   the portal (Admin → Channels → Portals → Customize portal → Layout & Pages → Head). On **Growth**
   old `*.freshdesk.com` links cannot be redirected: the app says so and gives no snippet. Point the
   links on your own website, product and emails at the new help center instead.
2. Copy the snippet and paste it into the portal head.

The snippet sends a visitor of an old help page (home, solutions, search, and each article, folder and
category the import brought over) to its new address, and nowhere else: the target always starts with
your help center's address. Sign-in and ticket pages stay. It is a JavaScript redirect, not a 301, and
it works only while the Freshdesk account exists: keep the account and the snippet for at least 4 weeks
after the switch. Freshdesk suspends a cancelled account after 24 hours and deletes it after 14 days.
There is no `meta refresh` fallback, because it cannot tell a help page from the sign-in page.

When the knowledge base is too large to list every address in the snippet, the app says so. The snippet
then sends each old address by its id to the help center, which finds the new page, so the redirect still
works.

## Before you start

1. Create the Colliedesk workspace (on your own server, see
   [self-host](../self-host/README.md)).
2. Invite your team. With the CLI, replies by an agent link to that agent only when a Colliedesk
   agent with the same email exists when you run it. In the app you can also invite them from the
   import page, before or after the import: joining links them (see "Import in the app").
3. Get a Freshdesk API key from an **admin** account with access to all tickets. The import reads
   the account id (View Account), which needs an admin key:
   1. Sign in to Freshdesk.
   2. Select your profile picture, then **Profile settings**.
   3. Copy the key under **Your API Key**.

The key gives read access to the whole account. Keep it in an environment variable. Colliedesk
never accepts it as a command-line argument and never prints it.

The Freshdesk Free plan has no API calls, so Colliedesk cannot import it: start a 14-day trial of a
higher Freshdesk plan, then import. If the trial ends during an import from the app, the import stops
and keeps what it imported.

## Import in the app

1. Open **Settings > Data > Import from Freshdesk** (it needs the `imports:` permissions, which admins hold; an empty inbox links to it).
2. Enter your `<account>.freshdesk.com` address and the API key of a Freshdesk **admin** (see
   "Before you start"). If your Freshdesk help center had a domain of its own, enter it under **Old
   help center address** (optional; see "Old help center links"). Then select **Read account**. Colliedesk reads the account and shows what it
   found: tickets, contacts, companies and agents, and whether the key can read archived tickets,
   canned responses and the knowledge base. Nothing is written yet. Freshdesk does not count archived
   tickets ahead of time, so the ticket number is "at least". A plan that does not allow the archive API
   gets a calm note, not a warning: those archived tickets are listed in the report to check. The page
   also gives a time range for the import, from the ticket count and the API limit of your plan. The ⓘ beside the API key
   says how the server keeps it, and the one beside the old help center address says what it changes.
   **Keep Colliedesk in sync with Freshdesk until you switch** is ticked: after the import, Colliedesk
   keeps bringing over what changes in Freshdesk until you select **I have switched** (see "Keep in sync
   until you switch"). Untick it to import once.
   The key is encrypted on the server and erased when the import ends, or, kept in sync, when you
   switch or stop the sync.
3. Select **Start import** within the hour. The tickets updated in the last 90 days come first, newest
   first: once they are in, the page says so and your team can work on them while older and archived
   tickets, contacts, saved replies and the knowledge base follow. The page lists the steps (done, in
   progress, waiting) with the counts, an estimate of the time left, and a quiet line when it waits for
   the Freshdesk API limit, which is normal and automatic. The import leaves a fifth of that limit to
   your other Freshdesk apps. **Open the inbox** is there from the first
   minute. You can close the page or sign out: the import runs on the server and survives a restart.
4. At the end the page shows the result, **In Freshdesk** next to **In Colliedesk** for each kind of
   data, with **Download report** for the Markdown report. When the only open point is an archive that
   your Freshdesk plan does not let Colliedesk read, the headline is **Import done** and a short note
   names the ticket numbers to check in Freshdesk. Any other unverified total keeps **Import done, not
   verified**. **Undo import** is a quiet link below the buttons; it asks before it removes what the
   import brought in.

Under **Freshdesk agents** the page lists the agents of the account. Each one linked to a Colliedesk
agent becomes the author of their imported replies and the assignee of the imported tickets they held
(unless someone reassigned a ticket since); the original times do not change. Agents with the same email
are linked when the account is read, and an agent links by itself when they join Colliedesk with the same
email as in Freshdesk. **Invite** in their row has Colliedesk email that person their invite link, and
**Invite all N** does it for everyone not linked yet, with the Agent role. On a server that cannot send email the
buttons are **Make link** and **Make links for all N**: you get a one-time link per person to pass on, shown once in their row. See
[Invite your team](invites.md) for how long a link works.
When they join they are linked by their email, before or after the import. **Revoke invite** takes a waiting
invite back. To link someone whose email differs, choose
the agent and select **Link**; **Unlink** takes it back. A link is applied within seconds.

When an import ends on its own (complete, incomplete or stopped by an error), the admins of the
workspace and the person who started it get an email with the result and a link to the page, on
Colliedesk Cloud and on a server whose operator set up outgoing email (SMTP and the mail domain). A preview and
an import you stop yourself send none.

When the import's report is ready, the first [AI backtest](ai-backtest.md) starts by itself if
**Reply drafts** is on with the server's built-in AI: it replays the imported conversations to show how
close AI drafts would have come, and emails the person who ran the import when it is ready. A line
under the import's report says where it is. With drafts off, that line offers **Run backtest**; with
drafts on your own AI key, it waits for an admin to **Review and confirm** its estimate, because your
provider bills those calls.

If the server cannot record the end of an import (a database fault, not a Freshdesk problem), the page
says so and when the import tries again. After three tries the import stops with what it brought in kept
and its reconcile report shown; start a new import to finish it (nothing is copied twice), or report the
problem. A sync pass or a switch that cannot be recorded: see [Keep in sync until you switch](#keep-in-sync-until-you-switch).
A preview whose result cannot be recorded stops at once and says so: Freshdesk was read, nothing was
imported, and **Try again** reads it again.

**Stop import** stops it within a minute; what was imported stays. Start a new import to finish it, or
undo it. Only one import or undo runs in a workspace at a time.

If the server restarted without `MAILBOX_TOKEN_KEYS` (see
[environment variables](../self-host/environment-variables.md)), it no longer holds the key. The page
says **Enter the API key again**; enter it and select **Continue import**. The import goes on where it
stopped.

## Move at your own pace

You do not have to switch in one day. Under the import, on **Settings > Data** and on the setup flow's import step
(and in the empty inbox), **Move at your own pace** lists the way most teams move:

1. Keep answering in Freshdesk while you try Colliedesk. The import changes nothing in Freshdesk.
2. Import again to bring over new replies. A new import of the same account never copies a ticket twice: replies
   written in Freshdesk since the last run come over. Run it once more just before you switch.
3. Forward your support email here to switch ([Email channel](email-channel.md)).

While an import keeps Colliedesk in sync, step 2 reads **Colliedesk stays in sync every 5 minutes** and step 3
**Forward your support email here, then switch**: there is nothing to import again.

Under the steps, **We use AI agents with Freshdesk** opens a line with **See the tools**: the page that names the
[Colliedesk tool for each Freshdesk action](freshdesk-mcp-map.md), for a team that works its queue with an AI agent
through a Freshdesk MCP server.

Above the import, a line says what your plan gives the move, on Colliedesk Cloud and for an admin who sees
**Plan and billing**: during a trial no import has extended yet, **Your first import extends your trial to 30
days.**; while Founding has places, **On Founding, we do the move for you.** with **See Founding**. On a paid
Founding plan, **Request the move** opens the same form as **Plan and billing**, with the address of your last
import filled in; once sent, the line says **Move requested** and the day, in your timezone. Team 25's line is
**Plan it**. A self-hosted server shows no such line.

## Keep in sync until you switch

With **Keep Colliedesk in sync with Freshdesk until you switch** ticked (the default in the app), the
import does not end when its report is ready: every 5 minutes Colliedesk asks Freshdesk what changed
and brings it over, so the team can keep answering in Freshdesk and compare the two side by side, with
no freeze day. The sync works the same on Colliedesk Cloud and on your own server.

What comes over on each pass:

| Changed in Freshdesk | In Colliedesk |
|---|---|
| A new ticket | A new conversation, with its requester (a new contact when needed) |
| A new reply, note or forward, with its attachments and inline images | Added |
| Status, priority, assignee, subject | Replaced by Freshdesk's: Freshdesk is where the team answers until the switch |
| A tag added | Added. A tag removed in Freshdesk stays here |
| A time entry added | Added. One changed or deleted in Colliedesk stays as you left it |
| A ticket field value | Replaced by Freshdesk's, unless someone set or cleared it in Colliedesk |
| A reply or a description edited | Not changed: what came over stays as it was |
| A ticket deleted, spammed or archived | Nothing is removed here; the last check of the switch reports them |
| Contacts, companies, saved replies, the knowledge base | Brought over again by the last catch-up of the switch |

A pass never copies anything twice. Notes, replies and tags written in Colliedesk are never removed by a
pass.

**Replies wait for the switch.** On a conversation the sync brought over, a reply to the customer
from Colliedesk is refused, whoever sends it (a person, an AI agent, an automatic notice): the
conversation says **Synced from Freshdesk ticket #<number>: reply there until your team switches.** and the
reply box opens on **Private note**. Notes, AI drafts, status, assignee and tags work as usual (a change
made in Freshdesk later replaces status, priority, assignee and subject). Conversations that did not
come from this Freshdesk account are answered as usual. A reply sent from Colliedesk would start a
thread Freshdesk never sees, so the customer could get two answers; the refusal ends the moment you
switch, or when you stop the sync.

On **Settings > Data**, **Sync with Freshdesk** shows where it stands:

- **In sync**, with the last and the next sync, the tickets the last sync changed, how many are
  **Behind** (still to do, or failed and tried again on every pass), and since when the Freshdesk key
  is kept. **Sync now** runs a pass at once.
- **Syncing now**, with the count of changed tickets done.
- **Paused**: **Pause sync** stops calling Freshdesk and keeps the key; replies stay in Freshdesk.
  **Resume sync** runs a pass at once. A sync also pauses by itself when your Freshdesk plan no longer
  has API calls, or when what changed does not fit your attachment storage: the page says why; resume
  once it is fixed.
- **Needs the API key**: Freshdesk refused the key (it was changed or revoked), or the server restarted
  without a key ring ([environment variables](../self-host/environment-variables.md)). Enter a
  Freshdesk admin's key and select **Continue sync**: it goes on where it stopped, and what changed
  meanwhile comes over.
- **Can't reach Freshdesk, retrying**: Freshdesk did not answer. Colliedesk tries again by itself
  (**Try now** to try at once); nothing is lost meanwhile. The admins get one email when it lasts a day.
- **Could not record the last sync, retrying**: Freshdesk answered, but the server could not save where the
  sync stands (a database fault). It tries again by itself in the same way and lists the same changes again.
- **Stop sync** (a quiet link, it asks first) ends the sync without a last check: what came over stays,
  the key is erased and the team can reply here. **Sync again** starts a new import of the same account
  with the sync on; what is already here is not copied twice.

Each pass is a handful of requests to Freshdesk (about two when nothing changed, three or four per
changed ticket) and leaves a fifth of your Freshdesk API limit to your other apps, like the import.

### I have switched

When your team is ready to answer in Colliedesk:

1. Forward your support email to Colliedesk ([Email channel](email-channel.md)), so new mail stops
   arriving in Freshdesk.
2. Select **I have switched** and confirm. The question says whether email has reached Colliedesk yet;
   it reminds you, it does not stop you.

From that moment your team can reply here. A last catch-up brings over everything that changed in
Freshdesk, contacts, saved replies and the knowledge base included, then every ticket is checked as at
the end of an import (see "How completeness is checked"). The page shows **Switching to Colliedesk**
with its steps; you can close it.

- When the check is OK: **Switched to Colliedesk**. The sync stops, the Freshdesk key is erased and the
  admins get an email.
- When something is missing: **Switch not finished** lists the Freshdesk tickets with a missing item and
  keeps the key. **Try again** runs the last catch-up and check again; **Switch anyway** (it asks first)
  ends the switch with that report, and the key is erased. When the only open point is archived tickets
  your Freshdesk plan does not let Colliedesk read, the note is calm and names them to check in Freshdesk.
- When the last catch-up stops on an error before the check (your Freshdesk plan has no API calls left, or what
  changed does not fit your attachment storage): **Switch not finished** says why, keeps the key and offers only
  **Try again**, once it is fixed. **Switch anyway** is not offered, since nothing was checked.
- When the server cannot record the end of the switch (a database fault) three times: **Switch not finished** says
  so, keeps the key and the report, and offers **Try again**.

**Undo import** stays available after the switch. During the sync, undo stops the sync first, in the
same step.

## Run the import

1. Put the key in an environment variable:
   ```sh
   read -rs FRESHDESK_API_KEY && export FRESHDESK_API_KEY
   ```
2. Preview the import. A dry run counts contacts, companies, agents and tickets, lists the groups and writes nothing:
   ```sh
   docker compose exec -e FRESHDESK_API_KEY server /app/collie import freshdesk \
     --workspace <slug> --domain <account>.freshdesk.com --dry-run --report-dir /data/import-reports
   ```
3. Run the import:
   ```sh
   docker compose exec -e FRESHDESK_API_KEY server /app/collie import freshdesk \
     --workspace <slug> --domain <account>.freshdesk.com --report-dir /data/import-reports
   ```
4. Copy the reports out of the container:
   ```sh
   docker compose cp server:/data/import-reports ./import-reports
   ```

Options:

- `--api-key-env NAME`: read the key from another variable. Default `FRESHDESK_API_KEY`.
- `--since YYYY-MM-DD`: list only tickets updated on or after this UTC date. Use it for a final
  catch-up import just before you switch. It does not make a first import smaller: the ticket id
  check still finds every ticket the list leaves out and imports it (the report warns
  `ticket_not_listed`), so the first run into a workspace brings the whole account. On a later run
  the tickets already imported are not checked again, so the run is shorter.
- `--dry-run`: count only.
- `--last-ticket-id N`: the highest ticket number you see in Freshdesk. Recommended: the ticket
  check then covers at least this far (see "How completeness is checked").
- `--old-help-center-domain HOST`: your Freshdesk help center's own domain, such as
  `support.acme.com`, so links on it are rewritten too (see "Old help center links").
- `--report-dir DIR`: where to write the report. Default: the current directory.

The import respects Freshdesk's rate limit. It waits when Freshdesk says the limit is used up,
so a large account can take hours. You can stop it at any time with Ctrl+C.

The ticket list also asks for each ticket's resolve, first response and close times (Freshdesk
`stats`, two more API credits per page of 100 tickets). They are kept with the ticket and read for
the "before" numbers of the [results page](results.md). Once the first full import has finished, the times read
stay: running the import again only adds them to tickets that have none (an import from before they
were read), so the before numbers do not move. Archived tickets come without them.

While it runs, the command prints progress lines to stderr, for example
`progress: importing tickets 120/400, elapsed 4m10s`: one line when each step starts, one line at
most every 30 seconds with the counts, and one line for each rate-limit wait. The summary on
stdout is unchanged. The report states how many pauses, HTTP 429 responses and seconds of waiting
the rate limit cost.

## Resume or retry

Run the same command again. Items that were imported are skipped, an interrupted ticket continues
where it stopped, and failed items are tried again. Nothing is duplicated. A file that is lost or
damaged on disk after the import is detected by the next run and downloaded again.

On Colliedesk Cloud, the first import into a workspace that is still in its trial extends the trial
to 30 days in total from when it started.

On a Colliedesk Cloud workspace on a paid plan (Solo, Small, Founding, Team or Team 25), imported attachments
count toward the storage limit of the plan (10, 30, 20, 100 or 250 GiB). Before it writes anything, the import adds up the size of the attachments and the message images it would bring in
(it reads each image once to know its size) and compares it with the room left. If they do not fit, it stops with a message that gives the bytes
needed, the bytes free and the limit, and nothing is imported: no contact, ticket or file. Switch to a larger plan under
**Billing > Manage billing** (Solo to Small, Small or Founding to Team; on Team or Team 25, contact us
for more storage) and run it again.

The check is the only place the limit applies to an import. An import that passes it is admitted and
runs to the end: customer email that arrives meanwhile, or a file added in Freshdesk after the check,
can take usage past the limit, and the import is not stopped for that. The overshoot is whatever
arrives while the import runs. Tickets created in Freshdesk during the check are imported without
being counted beforehand, so on a busy account it can be more than a few files. That is accepted.
There is no partial import because of the storage limit. A file counts each time it is attached, so the same file on two
messages counts twice.

To do this the import has to know the sizes first. Freshdesk's ticket list does not carry them, so
before it writes anything the import lists the tickets and probes the ticket numbers (the same calls as
the real run, and as `--dry-run`), then reads every ticket and its conversations (conversations come
in pages, so that is at least two calls per ticket). The real run repeats all of it. Expect about
twice the API calls and time of an import without the check, once, on a paid workspace only. A
ticket that cannot be read is tried three times (each try retries the usual way); if it still fails,
the import stops before writing anything and names the ticket. Run the same command again.

`--dry-run` on a paid workspace tells you in advance: the report says whether the import
**would be refused**, with the bytes it needs and the bytes free. `import undo` removes the imported
files and gives the space back.

Only one import or undo runs in a workspace at a time. A second one stops at once with
"already running".

## How completeness is checked

Freshdesk's ticket list leaves out archived, trashed and spam tickets. Colliedesk therefore checks
every ticket number from 1 one by one, and keeps checking past the highest number it knows until
200 numbers in a row do not exist (or at least up to `--last-ticket-id`). It also compares its
counts with the totals Freshdesk reports for tickets and contacts. The report says how each total
was verified. If Freshdesk refuses the archive (some plans) or a total cannot be read, the report
is **UNVERIFIED**: check the archive in Freshdesk before you close the account. When the archive
is refused, ticket numbers below the highest existing ticket that Freshdesk does not return are
printed at the end of the command output and listed in the report under **Ticket ids that could
not be resolved**. Each may be a deleted or an archived ticket: look them up in Freshdesk.

## Images inside messages

Some messages show an image in their body (a pasted screenshot, a signature logo) instead of a
file attached to the message. Freshdesk hosts those images, and they disappear with the account.
The import downloads each image that Freshdesk hosts: from your Freshdesk address (for example
`yourcompany.freshdesk.com`), from Freshdesk's attachment servers and from Freshdesk's public image
storage. It stores the file like an attachment and embeds it in the formatted message, so the original
message keeps showing it after you close Freshdesk. The Markdown body of the message is unchanged.
Only PNG, JPEG, GIF and WebP images are copied.

Images from other sites, such as a newsletter banner, are not copied. They stay links, and the
locked frame does not load them. An image whose address names Freshdesk but sits on another host
(for example a custom support domain) is not copied either. The report lists its ticket under the
warning `inline_images_not_rehosted`: save those images in Freshdesk before you close the account.

Each message embeds at most 5 MiB of images. A further image is still stored as a file on the
message, but the formatted message keeps its Freshdesk link, and the report lists the ticket under the
warning `inline_image_not_embedded`.

An image counts as one item in the report (**Inline images**). Two things can stop an image:

- **Freshdesk no longer has it** (the file was deleted: HTTP 404 or 410). Nothing can bring it
  back, so this does not fail the import. The report lists it under **Images already gone in
  Freshdesk (not recoverable)** with the ticket id and the message, and the message keeps its
  original link, which no longer works. A run does not ask for it again while the ticket is
  unchanged. If the ticket changes in Freshdesk, the next run checks the image once more.
- **Anything else**: a temporary error, an expired link, a file that is not a PNG, JPEG, GIF or
  WebP image (an SVG is refused), a redirect to another host, or an image over 5 MB. The status is
  `FAILED`. The **Failures** table lists the image with its ticket id and the reason, and the
  message keeps its original Freshdesk link. Run the same command again: a temporary problem is
  retried. If it still fails, open the ticket in Freshdesk and save the image yourself before you
  close the account.

## Undo an import

An import into the wrong workspace can be removed:

1. Preview what would be removed:
   ```sh
   docker compose exec server /app/collie import undo --workspace <slug> --dry-run
   ```
2. Remove it:
   ```sh
   docker compose exec server /app/collie import undo --workspace <slug>
   ```

Undo removes the conversations the import created, with their messages, attachments, inline
images and time entries, the saved replies it created that nobody edited since, and the contacts and tags it created
that nothing else uses. A conversation where your
team wrote a message after the import, logged time, changed imported time, set or cleared a conversation field, or changed its group is kept, and so is a saved reply your team edited (the command
lists its Freshdesk id). A conversation field the import created is removed when nothing uses it and nobody changed it.
A group the import created is removed when nothing uses it, nobody changed it and your team added nobody to it; otherwise it is kept and
the undo names it. A group your team already had only loses the people the import added. Contacts and tags that existed before the import
are kept. Changes without a new message (status, assignee or tags changed in Colliedesk) are
removed together with their conversation. Run the import again afterwards if you want the data back.

## Read the report

Each run writes two files: `freshdesk-import-<workspace>-<time>.md` for people and `.json` for
tools.

- **Status**: `OK` means every count matches and the totals were verified. `FAILED` means
  something is missing; the **Failures** table lists each item with its Freshdesk id and ticket id.
  `UNVERIFIED` means nothing failed but completeness could not be proven (see **How the totals were
  verified**). `DRY_RUN` is a preview.
- **Counts**: contacts, tickets, messages, attachments, inline images, time entries and saved replies in
  Freshdesk and in Colliedesk. The saved reply total is checked against the sum Freshdesk reports for its folders.
- **Attachment bytes**: total size reported by Freshdesk and total size stored. Every stored file
  is read again and its SHA-256 compared with the value recorded at download. **Inline image
  bytes** are checked the same way. Freshdesk reports no size for them, so only the stored total is given.
- **Custom ticket fields**: each field, what it became, how many values came over, how many were kept
  as your team changed them, and the fields that could not be mapped with their number of tickets.
- **Groups**: each group, its tickets in Freshdesk and in Colliedesk, the people in it and waiting to join,
  what your team changed and kept, and the groups Freshdesk no longer has.
- **Ticket ids that could not be resolved (archive unavailable)**: ticket numbers Freshdesk does
  not return while the archive is refused. Not counted as absent. Check them in Freshdesk.
- **Deleted in Freshdesk during the import**, **In Freshdesk Trash**, **In Freshdesk Spam**:
  tickets that were not imported, by id.
- **Images already gone in Freshdesk (not recoverable)**: inline images that Freshdesk answers
  404 or 410 for, by ticket id and message. They do not change the status. Nothing can be
  recovered; the report is the record that they were already missing.
- **Old help center links**: how many old Freshdesk help center addresses lead to a public page, how
  many links were pointed at the help center, and each address or link that was not, with the reason
  (see "Old help center links" above).
- **Warnings**: data that was imported with a change you should know about, for example a
  contact without an email or a Freshdesk agent who has no Colliedesk account.

Do not close the Freshdesk account until the last report says `OK`.

## After the import

A report that says `OK` or `UNVERIFIED`, and what the command prints, end with the next step: **Knowledge → Gaps** offers, within a
minute, drafts for the questions your solved conversations of the last 90 days asked most, with their
cost shown before anything is written. Nothing is drafted or published until someone starts it
([Drafts after an import](knowledge-base.md#drafts-after-an-import)).

**Reports → [In your history](results.md#in-your-history)** then shows the questions that come back,
what articles and AI drafts could take off your team, and the steps left before you can cancel
Freshdesk: publish the answers, invite your team, move the help center to your domain, forward your
support email and cancel.

## Limits

- Images inside a message are copied only when Freshdesk hosts them, only as PNG, JPEG, GIF or WebP,
  up to 5 MB each and 5 MB embedded per message. Images from other sites stay links.
- Freshdesk has no documented API for time entries of archived tickets. The report lists those
  tickets; check them in Freshdesk.
- Contacts without an email get an address of the form `freshdesk-contact-<id>@import.invalid`.
- A catch-up import with `--since` updates status, priority, subject and assignee from Freshdesk
  and adds new replies and tags. It does not remove tags.
- The sync is one way, from Freshdesk to Colliedesk, every 5 minutes (not configurable), for one
  Freshdesk account at a time per workspace. To keep an import that ended in sync, start a new import of
  the same account with the sync on: its first pass checks the whole account again, and nothing already
  here is copied twice.
- The import stops before a download when less than 256 MB would stay free on the attachments
  volume.
- Freshdesk automations (dispatch'r, observer and supervisor rules) are not imported. Recreate the
  ones that route new tickets, and the supervisor rules that act on tickets that waited, in **Settings →
  Rules** ([Rules](rules.md)); the report lists this under what is not imported.

If a ticket's Freshdesk responder matches a deactivated Colliedesk agent, the conversation is imported unassigned and the report lists it under the warning `assignee_deactivated`. Reactivate the agent and re-run to assign it.

## For developers and AI agents

Everything **Import in the app** does, a person's API session or an AI agent's token can do with the
same permissions. The Admin role holds them all:

- `imports:read` to see imports and reports.
- `imports:manage_credentials` to send the Freshdesk API key.
- `imports:run` to start or cancel.
- `imports:undo` to undo.

The server import works as in the app: the tickets updated in the last 90 days first, newest first,
then the whole account, and the same reconcile report at the end.

1. `POST /api/v1/imports` with `{"source": "freshdesk", "domain": "<account>.freshdesk.com",
   "api_key": "..."}` (MCP: `colliedesk_import_preview`) reads the account and writes nothing. Poll
   `GET /api/v1/imports/{id}` until `state` is `previewed`: `preview` has the counts and says whether
   the key can read the archive (if not, the report can be UNVERIFIED at best).
2. `POST /api/v1/imports/{id}/start` (`colliedesk_import_start`) within an hour imports it.
   `progress` shows the step, the counts and an estimate; `cancel` stops it.
3. `GET /api/v1/imports/{id}/report` (`colliedesk_import_report`) is the report; add
   `?format=markdown` to download it. `POST /api/v1/imports/{id}/undo` removes what the import
   brought in (`colliedesk_import_undo`), at once.

- A token without `imports:manage_credentials` cannot send the key. A token created before roles
  cannot undo.
- After a restart without `MAILBOX_TOKEN_KEYS`, the import waits in `waiting_key` until the key is
  sent again with `PUT /api/v1/imports/{id}/key`.
- An import that stops because the Freshdesk trial ended reports `freshdesk_plan_no_api`.
- To keep the workspace in sync, send `"options": {"keep_in_sync": true}` with the preview (the API's
  default is false: one import). `sync` on the import then says where it stands (`state`, last and next
  sync, `behind`, the last error). `PUT /api/v1/imports/{id}/sync` with `{"paused": true}` or `false`
  pauses or resumes it, `POST /api/v1/imports/{id}/sync` runs a pass now (MCP: `colliedesk_import_sync`),
  and `POST /api/v1/imports/{id}/switch` is **I have switched** (`colliedesk_import_switch`; with
  `{"accept_incomplete": true}` after a switch that found something missing, it ends with that report).
  `cancel` stops the sync. A reply on a synced conversation answers 409 `synced_from_freshdesk`, and
  `GET /api/v1/conversations/{id}` has `synced_from: "freshdesk"` until the switch.
- The snippet for old help center links is also returned by
  `GET /api/v1/help-center/freshdesk-redirect?plan=pro`, or the MCP tool
  `colliedesk_help_center_freshdesk_redirect_get`.
