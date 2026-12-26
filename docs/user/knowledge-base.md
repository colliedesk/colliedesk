# Knowledge base

The knowledge base holds your team's help articles, written in a visual editor or in Markdown and
grouped in collections.
Every agent can write, edit, publish and delete articles. A published article appears on the public
help center while an admin has it turned on; a draft is seen only by agents. Every change is kept as
a version you can restore, and a deleted article or collection waits in a trash for 30 days. AI
agents can do the same (see [For developers and AI agents](#for-developers-and-ai-agents)).

Open it from **Knowledge base** in the sidebar (on a phone, in the bar at the top). Moving from
Freshdesk? `collie import freshdesk` brings your Freshdesk knowledge base over with its collections,
dates and images; see [Import from Freshdesk](import-freshdesk.md#knowledge-base).

## Collections

A collection groups articles, like a Freshdesk category, folder and subfolder: collections go six
levels deep. Every article has a home collection, so a new knowledge base starts by asking for
one, for example "Getting started". If your role may create articles (Admin and Agent), the **New
collection** form is already open: **Cancel** closes it, and **New collection** opens it again. An article can also be listed in more collections; see
[Several collections](#several-collections).

- **Add**: select **New collection**, type a **Name** (and a description if you like), choose where it
  goes under **Inside** (asked once there is a collection to put it in), then **Create collection**. To add one inside the collection you are looking
  at, select **Add a collection inside**. A collection on the sixth level cannot hold another one.
  With [several help centers](#several-help-centers), a top-level collection also asks **Shown on**:
  the help centers whose home page lists it. A new one starts on the primary help center.
- **Choose**: select a collection on the left to list only the articles directly in it; **All
  articles** lists every one. The number next to a collection counts the articles directly in it, drafts included, not those of the collections inside it.
- **Edit**: select the collection, then **Edit**. You can rename it, change its description, move it
  under another collection (or to the top), change the help centers it is **Shown on** (a top-level
  collection only; at least one; a [Freshdesk import](import-freshdesk.md) run again may take a
  collection it imported off the primary help center, but never one whose **Shown on** you changed), and change its **Address name**, the part of its help
  center address. Changing the address name changes the help center addresses of the collection and
  of the collections inside it; old addresses are not redirected, so the page warns you before you
  save.
- **Delete**: only an empty collection can be deleted. Move or delete its articles and collections
  first; otherwise Colliedesk says why and deletes nothing. A deleted collection goes to the trash.

### Order

Collections and the articles in a collection are listed by name (or title) until you order them by
hand. The order you set is the one the help center, the collection's article list and the reply
box's **Articles** list use.

- **An article**: select its collection, with no search and **All** as the status. Each row has
  **Move up** and **Move down** (the arrows at the end of the row). Drafts have a place too; readers
  see only the published articles, in the same order.
- **A collection**: select it, then **Move up** or **Move down** next to **Delete**. It moves among
  the collections beside it (in the same collection, or at the top).

With several help centers, each one's home page can list its top-level collections in an order of
its own: set it on that help center's **Settings** page, under **Home order** (see
[Several help centers](#several-help-centers)), or through the API or an AI agent. The primary's home
follows the order above. A collection newly shown on another help center goes last there once its
home was ordered by hand; until then it falls in by name.

The buttons are reached with `Tab` like any other, and a screen reader hears where the row went
("Moved Billing to place 2 of 5."). Once a collection is ordered by hand, an article that is new,
moved into it, brought in by an import or taken out of the trash goes last. In the same way a
collection that is new, imported or taken out of the trash goes after the others once they are
ordered; until then it falls in by name. If someone added, moved or deleted an article there a moment
before, Colliedesk takes their change into account and moves yours again; if that fails too, the page
says so and nothing changes. If someone else moved or deleted the very row you moved, the page says
so and shows the list as it is now. The order is not part of an article's history, so restoring a
version does not move an article.

### Article order

A collection can sort its articles by itself instead. Select it, then **Edit**, and pick an
**Article order**:

- **By hand**: the order you set with **Move up** and **Move down** (the default).
- **Title, A to Z**: by title, ignoring upper and lower case. A help center page in another language
  sorts by the translated titles.
- **Newest first**: by when the article was first published; a draft that was never published by when
  it was written.
- **Recently updated first**: the article changed most recently comes first.

The help center, the collection's article list, the reply box's **Articles** list follow it. Articles with the same title or date keep their article number order. While a collection sorts by
itself, its articles have no **Move up** and **Move down** buttons, and the list says how it is
sorted. Your order by hand is kept: pick **By hand** again and it comes back as it was.

### Several collections

One answer often belongs under two topics, for example "Get a VAT invoice" under both **Billing** and
**Bookings**. Keep one article and list it in both, instead of two copies that drift apart.

1. Open the article. In **Placement**, **Collections** shows its home collection, marked **Home**.
2. Choose a collection in **Also list in…**. It appears as a row under the home.
3. Select **Save**.

The help center now lists the article in each of these collections. Every link opens the same
address, `/a/<number>-<address name>`. Adding or removing a collection never changes that address.

- **The home** gives the article's breadcrumb on the help center and its place when you order a
  collection by hand. In the other collections the article comes after that collection's own
  articles, by title. Choosing another home moves the article; if it was listed there already, it
  is no longer an extra row.
- **Remove** a collection with **×** on its row, then **Save**. Only that listing goes; the article,
  its address and its other collections stay.
- **Search, sitemap.xml, llms.txt and AI answers** return the article once, at its address.
- **The articles list** of a collection in Colliedesk shows the articles whose home it is. The
  number next to a collection counts those too.
- **Delete a collection** that an article is only listed in: the article stays in its home and
  leaves that list. Restore the collection from the trash and the article is listed there again.
  A collection that is still the home of an article cannot be deleted, as before.
- **Import**: the Freshdesk import brings each article into one collection, as Freshdesk has it.

## Find an article

Type in **Search articles**. The search finds whole words and the start of words in titles and text,
and any part of a title, so `pass` finds "password". It does not find a part in the middle of a word
in the text (`word` does not find "password"), and in text written without spaces between words
(Chinese, Japanese, Thai) it finds only the start of the text or a title. **All**, **Published** and
**Drafts** filter by status. The search, the status and the collection are in the address, so a
link opens the same list. On a phone the collections are a list at the top of the articles.

Each row says whether readers can see the article: a published article is public only while the help
center is on. While it is off, a banner at the top says so, with **Turn on in Settings**, and each
published article says "not public"; a draft says "agents only". With the help center on, the arrow at
the end of a published article's row opens its public page.

### Filters, columns and export

**Filters** above the list narrows it further, and the number on the button says how many filters are on:

- **Tags**: the tags of the articles, each with how many articles have it. With more than one ticked,
  **Articles with** chooses **Any of these tags** or **All of these tags**.
- **Author**: one or more team members.
- **Created** and **Updated**: a day from and a day to, in the workspace's timezone; either end can stay empty.
- **Translation**: **Missing a translation** or **Outdated translation**, in one **Language** or any.
- **Include sub-collections**, inside a collection: also list the articles of the collections under it.

**Clear filters** turns them all off. The filters are in the address too, and a
[saved view](#saved-views) keeps them under a name.

**Columns** chooses what each row shows besides the title: **Status**, **Collection**, **Author**,
**Tags**, **Languages**, **Created**, **Updated** and **Votes** (the readers who answered "Was this
article helpful?" with yes and with no). Your choice is kept for you, on every device you sign in on;
**Reset columns** brings back the default (Status, Author and Updated).

**Export CSV** downloads every article the filters keep, in the list's order, up to 50,000 rows:
`title`, `address`, `collection`, `status`, `author`, `tags`, `languages`, `created_at` and
`updated_at` (in your timezone, with its offset), `helpful_votes` and `not_helpful_votes`. `status` is
`published`, `unpublished_changes`, `draft`, or the [review](#review-before-publishing) state of a draft.

### Saved views

**Views** above the article list keeps a set of filters under a name, as the
[inbox's saved views](inbox.md#saved-views) do. Set the filters, type a name under **Save these
filters**, choose **Only me** or **Everyone in the workspace**, and select **Save view**. Selecting a
view opens its filters again. A view's **⋯** menu replaces its filters, renames it, shares it or keeps it
for you, and deletes it; a deleted view waits 30 days under **Recently deleted**. Knowledge base views
and inbox views are kept apart: each list shows only its own, and a name may be used once in each.

### Change many articles at once

Tick the box at the start of each article you want to change. A bar above the list says how many are
selected. **Select all matching articles** selects every article the search and filters keep, on every
page, up to 500; it shows once a search or filter is set, so one click never changes the whole knowledge
base. Then choose what to do:

- **Move to collection**: the article's main collection; its other collections stay.
- **Visibility**, **Credit to** (the author), **Add tag** (one the articles have, or type a new one) and
  **Remove tag**.
- **Send for review** to one teammate, **Approve** an open review, **Publish**, **Unpublish** and
  **Move to trash**.

The bar offers only what your role may do. Each article is still checked on its own, as if you changed
it alone: an article that needs an approved review is not published, and a person without the publish
permission cannot show an article to more people. A move, a new tag or a removed tag on a published
article goes to its [unpublished changes](#unpublished-changes), as an edit would. Each changed
article gets its own entry in its [history](#history).

The message after the change counts the articles changed, the ones that already were as asked, and the
ones refused, with the reason for each. **Undo** in that message puts the articles back, for 10 minutes
and once. An article someone changed after the bulk action is left as it is and named in the message,
so Undo never overwrites newer work. When putting the articles back needs a permission you do not hold
(publish, to put a published article back on the help center or show it to more people again), Undo
changes nothing and says so, and a teammate who holds it can still undo within the 10 minutes. An approval, and a publish that replaced an article's published
text, cannot be undone this way: its history keeps the earlier version.

## Write an article

1. Select **New article** (inside a collection, it starts there).
2. Type a **Title** and the **Text**. The text opens in the **Visual** editor: it looks as the article
   reads on the help center, and the toolbar formats it. Markdown shortcuts work as you type: `#` and a
   space for a heading, `**bold**`, `_italic_`, `-` or `1.` and a space for a list, `>` for a quote.
   - The toolbar sets the block (**Text**, **Heading 1** to **Heading 4**) and adds bold, italic,
     **Underline**, **Highlight**, **Text colour**, **Align and indent**, a link, **Link to article**
     ([another article](#link-another-article-from-the-editor)), numbered and bulleted lists, a quote and
     a table; **Insert image, video or callout** adds an [image](#images), a [video](#videos) or a
     [callout](#callouts); **⋯** (More formatting) holds strikethrough, code, a checklist, a
     [code block](#code-blocks), a divider and redo. The [formatting](#formatting) below says what each
     one keeps.
   - In a table, **Table tools** replaces the table button: header row, add a row or column, merge and
     split cells, a cell background, and delete a row, a column or the table.
   - On a phone, and in an editor narrower than 720 pixels, the toolbar keeps **Insert**, bold, italic,
     link and, in a table, **Table tools**; the rest, headings, colour, alignment and **Link to article**
     included, is under **⋯**. With the keyboard, Tab reaches the toolbar and the arrow keys move along it.
   - Shortcuts: `Ctrl+B` bold, `Ctrl+I` italic, `Ctrl+U` underline, `Ctrl+E` code, `Ctrl+K` link,
     `Ctrl+Z` undo (`Cmd` on a Mac). In a list, Tab indents the item and Shift+Tab moves it back; in a
     table, Tab goes to the next cell.
   - A block the visual editor cannot show as it reads (a video, other HTML, a footnote, a table that is
     not a plain grid) stays as a **Markdown block**, a dashed box with its text as written. It is saved
     unchanged; switch to **Markdown** to edit it.
3. Choose the **Collection** (under **Placement** on the right; on a phone, under **Details**).
4. Select **Save draft** to keep it for agents only, or **Save and publish**.

Every action on an article is in the bar at the top: **Save**, **Publish** for a draft, and **⋯** with
**View on help center**, **Copy link**, **Version history**, **Publish** or **Unpublish**, and
**Delete article…**. The column on the right only shows the article's **Status** (with **Turn on
help center** while it is off), [who can see it](#visibility), the images that still need alt text, and
its **Placement** (collection and address name). On a phone the bar is at the bottom of the screen: the
status, **Details** (status, who can see it, alt text, collections, address), **⋯** and **Save**.

### Visual or Markdown

**Visual** and **Markdown** above the text switch the editor. Your choice is kept for you on every
device, and new articles open in it; until you choose, it is **Visual**. An AI agent sets it for the
person whose token it uses with `colliedesk_my_kb_settings_set`. Switching keeps the text: what one
editor saves, the other opens unchanged. The switch waits while an image uploads.

**Markdown** shows the text as it is stored: `**bold**`, `_italic_`, `#` headings, `-` and `1.` lists,
`- [ ]` checklists, `[links](https://example.com)`, tables, `> quotes`, code and the
[formatting tags](#formatting). The Markdown is colored as you type, and what you type is exactly
what is stored, except that a formatting tag is saved in one spelling. The same toolbar writes the
Markdown and the tags for you (**Table tools** is in the visual editor only, as a merged cell is HTML).
`Ctrl+F` finds and replaces. Enter starts a plain new line (type `- ` or `> ` again to go on with a list
or quote), and Tab moves on to the next control instead of indenting, so the keyboard never gets stuck
in the text; indent with spaces.

**Write** shows the editor, **Preview** shows how the article reads, and, in **Markdown** in a wide
window, **Side by side** shows both. A wide window opens a Markdown article side by side, unless it is
longer than 20,000 characters: then it opens in **Write**, which stays fast at any length. Raw HTML
other than the formatting tags never runs: the preview and the help center show only
[YouTube and Vimeo players](#videos) and leave the rest out.

`Ctrl+S` (`Cmd+S` on a Mac) saves. The text holds at most 100,000 characters and a title 300. A longer
text is never cut: the counter turns red and saving waits until you shorten it, or split it into
two articles.

### Autosave

An article that is already saved once saves itself while you write: 3 seconds after you stop typing,
and at once when you switch to another window or tab, or close it. The status next to **Save** says
**Saving…**, then **Saved 12:04** (in your time zone).

- Autosave never changes the help center. On a draft article it updates the draft. On a published
  article it adds to its [unpublished changes](#unpublished-changes).
- Autosave adds no version to the [history](#history). **Save** (`Ctrl+S`) adds one, as before.
- Autosave never publishes and never counts as an approval. While the text is in review, an autosave
  replaces the review as **Save** does (see [Review before publishing](#review-before-publishing)).
- Without a connection the status says **Offline, kept on this device**. The text is kept in this
  browser, for you and this article only, and saved when the connection comes back.
- If the browser still holds text newer than the saved article when you open it, the editor asks
  **Restore unsaved text from 12:03?**. Select **Restore** to put it back, or **Discard**.
- A new article saves for the first time with **Save draft** or **Save and publish**.
- A [translation](#translations) that exists autosaves its title and text the same way. A
  published one keeps them in its unpublished changes. A new translation saves for the first time
  with **Save translation**. The address and search fields save with **Save** only. A translation
  keeps no copy on this device: without a connection its text stays in the open page until you save.

If a teammate (or an AI agent) saved the article after you opened it, your save or autosave is
refused and nothing is overwritten. The editor shows both texts line by line: struck through is only
in theirs, highlighted is only in yours. Choose **Save mine over theirs** (theirs stays in the
history) or **Discard mine and show theirs**. A translation does the same.

### Full screen

Select **Full screen** in the toolbar to write with the whole window. The toolbar stays. Press `Esc`
or select **Leave full screen** to go back. `Esc` first closes an open menu or dialog.

### Formatting

Beyond Markdown, an article keeps underline, highlight, five text colours, alignment, indent, and tables
with merged or coloured cells. The toolbar sets them in both editors. In the Markdown they are a few HTML
tags, the only HTML the help center shows besides [videos](#videos):

| Formatting | In the Markdown |
|---|---|
| Underline | `<u>words</u>` |
| Highlight | `<mark>words</mark>` |
| Text colour | `<span data-color="danger">words</span>`: `accent`, `success` (green), `warning` (amber), `danger` (red) or `muted` (grey) |
| Aligned or indented paragraph | the paragraph between `<p data-align="center">` and `</p>`, each on a line of its own with a blank line before and after the paragraph; `data-align` is `center` or `right`, `data-indent` is `1` to `4` |
| Aligned or indented heading | the same with `<h2 …>` and `</h2>` around a `## Heading` (any level 1 to 6) |
| Image size, position, border, caption or link | the image line between `<figure …>` and `</figure>`, each on a line of its own with blank lines between; `data-width` is `small`, `medium`, `full` or a width in pixels (`1` to `4096`), `data-align` is `left`, `center`, `right` or `inline`, a bare `data-border` adds a frame, and a caption goes between `<figcaption>` and `</figcaption>` under the image. See [Image size and position](#image-size-and-position) |
| Merged or coloured cells | an HTML `<table>` with `<tr>`, `<th>` and `<td>`; a cell may have `colspan` and `rowspan` (up to 20), `data-align` and `data-bg` (a colour name), and holds Markdown between blank lines |

```html
<p data-align="center" data-indent="1">

Read this **first**.

</p>

<table>
<tr>
<th colspan="2" data-bg="accent">

Plans

</th>
</tr>
</table>
```

- The colours come from the help center's style sheet, so they follow its light and dark look, its
  brand colour and its [custom CSS](#custom-css). A `style` attribute, a class or any other attribute or
  value is never kept.
- A table that Markdown can hold (a header row over cells of one line each, every column aligned one
  way) stays a Markdown table. The visual editor writes an HTML table only when a cell needs it: a merged
  or coloured cell, a cell aligned apart from its column, a table with no header row, or a cell of more
  than one paragraph. It goes back to Markdown once no cell needs it.
- Alignment and indent belong to a paragraph or heading at the top level of the article. In a table of
  the visual editor, **Align and indent** aligns the selected cells instead; in a list, a quote or a
  callout it is off.
- Saving writes each tag in one spelling: lowercase, double quotes, these attributes only, in the order
  `colspan`, `rowspan`, `data-align`, `data-indent`, `data-color`, `data-bg` (on a figure: `data-width`,
  `data-align`, `data-border`). For example
  `<SPAN DATA-COLOR='danger'>` is saved as `<span data-color="danger">`. The rest of the text keeps every
  byte. The editors already write that spelling, so what you see is what is saved.

### Paste from Word, Google Docs or a web page

Copied text from Word, Google Docs, Notion or a web page goes in as Markdown. Headings, bold, italic,
lists, links, tables and code stay. Fonts, sizes, colors and underline are left out. Players,
frames and scripts are left out too.

- The copy's images go to the [media library](#media-library) first, like a pasted file. An image at
  a web address is downloaded by Colliedesk and stored. While they upload, a box at the cursor says
  so; **Cancel** there drops the paste.
- An image that cannot be stored is left out, and the editor says why. The rest of the paste goes in.
- In **Markdown**, a bar after the paste offers **Keep formatting · Paste as plain text**. One click
  writes the paste the other way. The bar goes when you type on. In **Visual**, `Ctrl+Z` takes the paste
  back, and `Ctrl+Shift+V` pastes plain text.
- In a code block, and from a code editor such as VS Code, a paste stays plain text.

### Callouts

A callout sets a short passage apart: a note, a tip, something important, a warning or a caution.
**Insert image, video or callout** adds one (**Note callout**, **Tip callout**, **Important callout**,
**Warning callout**, **Caution callout**), with its words selected so you can type over them. It is
written in GitHub's alert syntax, a quote whose first line is only the type:

```markdown
> [!WARNING]
> Deleting a workspace cannot be undone.
```

The types are `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` and `[!CAUTION]`, in capitals or not.
The preview and the help center show each type with its own icon, colour and label; the label is in the
page's language, and screen readers read it before the words. Any other first line, or a type
followed by more words on the same line, stays a plain quote. A callout counts only at the top level
of the text, not inside a list or another quote.

### Code blocks

**⋯ → Code block** asks for the code's language (`go`, `python`, `shell`, `json` and so on) and writes it
after the opening fence:

````markdown
```go
fmt.Println("hello")
```
````

The help center colours a code block that names a language it knows, in the light and in the dark
theme. The colours are worked out on the server and are part of the page's style, so the page still
runs no script. A block with no language or a language it does not know stays plain text. An article
colours its code blocks in order up to 10,000 characters of code in all: a block that would go past
that stays plain, and so do the blocks after very slow code. The editor's preview shows code blocks plain. On the help center, one click selects
all the code in a block, ready to copy.

### On this page

An article with 3 or more Heading 2 and Heading 3 headings lists them under **On this page**, each
linking to its heading (the first 50, in a very long article). In a wide window the list is beside the text, always open; on a phone it is above the text,
closed, as **On this page (N)** with its number of headings, so the reader sees the first paragraph
first and taps to open the list. It is part of the page, so it needs no script. To turn it off for an article, clear **Show On this page**
under **On this page** on the article page (on a phone, under **Details**). The switch is the
article's, so it applies to every language, and it is in the [export](export.md). On a published
article, changing it is one of the [unpublished changes](#unpublished-changes): the help center keeps
the list as it is until you publish them. Restoring an older version leaves it as it is.

### Link another article from the editor

To point from one article to another, select **Link to article** in the toolbar (under **⋯** in a narrow
editor) and choose the article. It is the same list as **Articles** in the reply box: the published
articles in the help center's [order](#order), with a search, `Enter` or a click to pick and `Esc` to close.
The article you are editing is not in it, nor is an article that is not for [everyone](#visibility),
since it has no public page. The list is empty while the help center is off.

- With text selected, the selection becomes the link text: `to reset it` becomes
  `[to reset it](/a/7-reset-your-password)`.
- With nothing selected, the article's title is the link text, where the cursor is. Signs such as `*`
  or `_` in a title show as written.

The address is relative to the help center (`/a/7-reset-your-password`, with no host). The help center
adds its own address in front when it shows the page, so the link works on the workspace address, under
a path, and on a [custom domain](#custom-domain) alike. `Ctrl+Z` takes the link back out.

### Images

Paste an image into the text, drag it in, or select **Insert image, video or callout → Upload from this
device**. Colliedesk uploads it and writes an image line, `![name](…)`, on a line of its own after the
paragraph, list or table you are in;
while it uploads, a box says so and nothing is added to the text. A video pasted, dropped or chosen
the same way goes up in parts, the box shows how much has gone, and it goes in as a
`<video controls preload="metadata" src="…"></video>` line; leaving the page cancels a
video still uploading. **Insert image, video or callout → From the media library** opens the library in a
dialog: search it, pick one or more images and videos (they go in in the order you picked them, each a
block of its own), and check each one's alt text (a video's title). An image without alt text in the
library asks for it, and **Insert** waits until it has one; what you type is saved to the library
too, so the next article gets it. In the grid, Tab stops once, the arrow keys move, Space picks and
Enter inserts. On a phone the library fills the screen and asks for the alt text on a second step
(**Next: alt text**). A file that is not an image or a video, or one over its limit, is refused with the
reason before anything is sent. PNG, JPEG, GIF and WebP up to 5 MB
each are accepted, at most 8,192 pixels on a side and 40 megapixels. Images count toward your plan's
storage. The same image uploaded twice is stored once. Saving waits until every image and video has
finished uploading.

Location, camera details, dates and comments that a phone or editor leaves in an image are removed
before it is stored, without changing the picture: a photo keeps the way it should be turned. Images
an import brings in keep their bytes as the other helpdesk served them.

Every uploaded image goes into the workspace's media library, with a name, alt text and a small
preview. An image no article ever saved is deleted 30 days after it was uploaded, unless it is kept;
naming it or writing its alt text keeps it.

**Alt text.** Screen readers read an image's alt text out; an image without it says nothing to them.
The column on the right of the editor lists the images of the article that have none, each with
**Add alt text**, which writes it in the text (and in the library when the library has none).
**Publish** asks first when an image still has no alt text: add it, or **Publish anyway**.

### Image size and position

In the visual editor, select an image to show its bar:

- **Width**: **Original size**, **Small** (a third of the text width), **Medium** (three fifths),
  **Full width**, or **Pixels…** for a width from 1 to 4,096 pixels. An image is never shown wider than
  the text; on a phone, Small and Medium fill the width.
- **Alignment**: **Left, text wraps** and **Right, text wraps** put the image at that side with the
  text beside it, **Centre** puts it in the middle, and **In the line** keeps it in the line of text.
  On a phone a wrapped image stands on its own.
- **Border** draws a frame around the image and its caption.
- **Caption** puts the cursor in a line of text under the image; an empty caption is left out.
- **Link** makes the image a link, or changes or removes it.
- **Annotate** draws on a copy of the image: see [Annotate an image](#annotate-an-image).

In the Markdown, a sized, aligned, framed, captioned or linked image is a `<figure>`:

```html
<figure data-width="480" data-align="center" data-border>

[![Settings page](…)](https://example.com/settings)

<figcaption>

The settings page

</figcaption>

</figure>
```

The help center shows these with classes of its own style sheet, in its light and dark look; a `style`
attribute, a class or an unknown width or alignment is never kept. An image you never sized, aligned,
framed, captioned or linked stays a plain `![name](…)` line.

### Annotate an image

Select an image from the media library and **Annotate** on its bar. A dialog shows the image at its own
size with four tools:

- **Arrow**: drag from the tail to the point.
- **Box**: drag from one corner to the other.
- **Text**: type the words, then click where they go.
- **Blur**: drag over what must not be seen, such as an email address. The area is pixelated in the
  saved image itself, not covered by a layer that could be taken off.

**Undo last** takes back the last mark. **Save copy** saves the drawn image as a new library item
named after the original, "Settings page (annotated).png" for example, and puts it in the place of the
original in this article only (and its translations). A draft article gets it as a new version. A
published article keeps showing the original on the help center: the copy goes into its unpublished
changes (and those of its published translations), and readers see it once you publish them. A JPEG
stays a JPEG; any other image is saved as a PNG, and an animated GIF keeps only its first frame. The
copy counts toward your storage like any upload.

The original is not changed. It stays in the library, and the copy's panel lists it under **Earlier
version** with **Undo**, which puts the original back in the article. Other articles that show the
original keep it.

Save or undo your changes before you annotate: the copy goes in the saved text. A new article must be
saved first. Only an image from the media library can be annotated. When the article no longer shows the
image (someone saved it without the image meanwhile), the dialog says so and keeps what you drew; the
copy goes to the library's trash.

### Media library

**Knowledge → Media** shows every image, video and [file](#attach-files) of the workspace, newest first, with a search by
name or alt text, a choice of images, videos or files, of what is in use, not used or missing alt text
(on a phone, under **Filter**), and a sort: newest first, name, or largest first (what frees the most
storage). A link with `sort=oldest` still lists oldest first. A card shows only what
needs your attention: **No alt** on an image without alt text, **Not used**, and a pin on a kept item.
An image the help center shows says **Used by the help center (logo)** (or favicon) and is in use.
**Upload** takes several files at once, or drop them anywhere on the page; an upload made here is
kept. The uploads gather in a tray in the corner of the library, one line with how many went in, are
already in the library or failed, and a bar of the three; open it for each file's progress. A video
shows its speed and the time left, and can be paused, resumed (also after a lost connection: it goes
on from the bytes the server already has) or cancelled. A file that failed opens the tray by itself
and says why (a wrong type, a file over the limit, a video the server refuses), with **Dismiss**, and
**Try again** when another try can work. The same file uploaded twice says **Already in the
library**. Leaving the page cancels the videos it was still sending. A video uploaded from this
browser gets a poster drawn from its first second; change it under **File** in its panel.

A workspace has at most three video uploads in progress. **Uploads in progress**, in the tray, lists
those this page is not sending (from another tab, or a page that closed), with who started each and when its
parts expire (24 hours after the start): **Resume…** goes on when you choose the same file again, and
**Cancel** frees its place; only the person who started an upload, or an admin, cancels it. A
video resumed here is cancelled too if you leave the page before it finishes, whoever started it.

Choose an item to see it in the panel on the right (on a phone, a sheet over the grid). Under its
preview, **Embed** copies what to put in an article, **Download**, **Replace…** and the trash. Three
tabs hold the rest: **Details** (rename it, write its alt text or a video's title for screen readers,
keep it), **Used in** (the articles that show it, with links) and **File** (type, size, dimensions,
length). **Save** and **Discard** stay at the foot of the panel. A video's **Poster**, under **File**,
is the frame the player shows when you press **Use this frame** (pause it where you want), or an image
you upload.

A line above the library says how many items no live article shows, how much space they take and
how many of them are kept; **Review not used** opens **Not used**. Its count is what its list holds,
kept items included, and it says which go to the trash on their own (an item nobody kept and no
article, deleted article or older version names, 30 days after its last upload) and why the others
stay (kept: uploaded on the Media page, or marked "Keep even when no article uses it"). **All**,
**Not kept** and **Kept** filter the list. Tick items (Shift picks a range) and **Move N to trash**,
or with nothing ticked **Move all N to trash**: on **All** that takes the kept items too, on **Not
kept** only the others. A confirmation names how many, how large, which of them are kept and which
a deleted article still shows; restoring an item brings it back as it was, kept or not, and Undo
puts the whole batch back. **Trash** lists what is there, each item with the day the purge deletes
it; the help center's logo or favicon has no such day, since it stays until the brand names another
image. Restore items, or, as an admin, **Delete forever** after a second confirmation; the answer
says how many were deleted and how many stayed because the help center shows them.

Items no article uses can go to the library's **trash**: one at a time, a chosen set, or all unused
items at once (kept ones only when you say so). An image a published or draft article still shows
cannot go to the trash; change the article first. Saving an article that names an item in the trash
takes it out again, and one Undo brings back everything a "move to trash" moved. Items stay 30 days
in the trash and still count toward your storage until then; an admin can **delete them forever**
earlier to free the space, which cannot be undone (articles in the trash and older versions that
showed one then say "Media no longer exists").

**Replacing** an item puts another image (or video, for a video) in its place in every article that
shows it, as a new version of each article; published ones change on the help center at once. Undo
the replacement to put the first one back. An [annotated copy](#annotate-an-image) replaces its
original in one article only, in the unpublished changes of a published one; the copy's panel shows
the original under **Earlier version**, with **Undo**. A replaced item stays as that earlier version: it may go to the trash, but it cannot be
deleted forever, and the 30-day purge skips it, until the replacement is undone. An article saved with an image that no longer exists is
saved all the same, and the answer names the missing image.

Only uploaded images are shown. An image linked from another site (`![x](https://…)`) is not shown in
the visual editor, the preview or on the help center; the editor and the preview say so in its place,
and the article keeps it. Download it and paste it in instead.

### Videos

An article can show a YouTube or Vimeo video. Select **Insert image, video or callout → YouTube or Vimeo
link**, paste the video's link (a watch page, a `youtu.be` short link, a Vimeo page, or a player
address), and press Enter: the player goes in a block of its own after the one the cursor is in. A
YouTube link's start time (`?t=1m5s`) is kept. A link the help center cannot show is refused, with
the reason; Escape closes the box.

You can also write the embed HTML yourself, in a paragraph of its own with a blank line before and
after it, for example the code from YouTube's **Share → Embed**:

```html
<iframe src="https://www.youtube.com/embed/jNQXAC9IVRw?start=65" title="Me at the zoo" allowfullscreen></iframe>
```

- The address must be `https://www.youtube.com/embed/<id>`, `https://www.youtube-nocookie.com/embed/<id>`
  or `https://player.vimeo.com/video/<id>`. YouTube videos play from `youtube-nocookie.com`, YouTube's
  privacy-enhanced mode. Of the address only the video id, YouTube's `start=`
  (seconds) and Vimeo's `h=` (the key of an unlisted video) are kept. A YouTube playlist or live
  stream (`embed/videoseries`, `embed/live_stream`) is not shown: embed one video of it.
- `title`, `width`, `height`, `allow` and `allowfullscreen` are kept; a player without `allow` gets
  `encrypted-media; picture-in-picture`. The video fills the width of the
  page at 16:9 whatever size you give, and loads only when a reader scrolls to it.
- A video of your media library shows with the `<video>` line the editor writes for it (see
  [Images](#images)).
  `muted`, `loop`, `playsinline`, `title`, `width`, `height` and `preload` (`metadata` or `none`) are
  kept; it always has controls and never starts by itself (`autoplay` is left out). Its poster and
  size come from the library, so a `poster` you write is left out.
- Any other HTML is not shown, text included: an iframe from another site, a `<video>` of another
  site, an `<audio>` file, a script, a `style`, a form. Words on the same lines as the HTML count as part of it and go
  too, so start your text after a blank line. Inside a paragraph only the tags are left out and the
  words between them stay, except the content of a `<script>`, `<style>` or similar element. **Preview** names what it left out on a line above the article; the saved text
  keeps the HTML as you wrote it, except the [formatting tags](#formatting), which are saved in one spelling.
- A video file of your own goes into the media library (below), not as `<video>` HTML of another site.

**Video files.** The media library also holds videos you upload: MP4 (H.264 or AV1 video with AAC
sound, including a QuickTime `.mov` screen recording) or WebM (VP8, VP9 or AV1 with Opus or Vorbis),
up to 200 MiB (about ten minutes of a 1080p screen recording; a self-hosted server may set another
limit). Nothing is converted, so the video must be one every browser plays: a video recorded in H.265
(HEVC), the default of iPhones, is refused with how to export it as H.264 (on an iPhone: **Settings →
Camera → Formats → Most Compatible**). A video goes up in parts, so a lost connection resumes where it
stopped; it counts toward your plan's storage. Location, titles, recording dates and tracks of data a
camera or phone writes (GPS, subtitles) are removed from the file without changing a frame; the
name of the app that wrote a WebM stays. A video can be at most 8,192 pixels on a side. A video can have a
poster, the still picture shown before it plays. The help center plays a video a published article
shows from its own address, with seeking, and shows its poster; a video in the trash, or that no
published article shows, is not public. Browsers and proxies may keep a copy of a video once
it was public, as with images: unpublishing or moving it to the trash stops new readers, not copies
already made, so keep a video that must stay private out of published articles. Upload videos in the [media
library](#media-library) or from the editor (above). **Preview** shows a video with its poster, as
the help center does, and leaves out (and names) one the library does not have.

### Attach files

An article can offer files to download under its text: a warranty form, a price list, a manual. The
**Attachments** strip under the editor takes them: drop files on it, paste them, or **Choose files**.
Each goes up with a bar of its progress and shows its type and size. Move a file up or down to set
the order readers see, or remove it from the list; the file stays in the [media library](#media-library).
On a published article the list is part of its [unpublished changes](#unpublished-changes) until
**Publish changes**; a translation has a list of its own, which changes at once. Where
[approval is required](#review-before-publishing), the list is part of what a reviewer approves.

- Accepted: PDF; Word, Excel and PowerPoint (`doc`, `docx`, `xls`, `xlsx`, `ppt`, `pptx`);
  OpenDocument (`odt`, `ods`, `odp`); CSV, TXT and RTF; ZIP, 7z and `tar.gz`. The type is judged from
  the file's first bytes and its name, so a program renamed `.pdf` is refused. Programs, scripts,
  HTML and SVG are refused, and the message lists the accepted types.
- 25 MiB per file and 100 MiB for the files of one article (or translation), at most 50 files.
  A file over a limit, or of a refused type, says why in the strip before anything is sent.
- Files count toward your plan's storage, and the same file uploaded twice is stored once.
- The text of a PDF, TXT or CSV file (its first 200 KiB) is read for search: the help center's search
  and AI answers find an article by a word that is only in its file. Other types are found by name.

On the help center the files are listed under the article as **Downloads**, each with its name, type
and size. A file downloads from `/files/<id>/<name>` on the help center's address, always as a
download (never opened in the browser), and only while a published article or translation lists it;
otherwise the address says "This page does not exist". The article's Markdown copy and `llms.txt`
list the files too.

To change a file everywhere it is listed, open it in the media library and **Replace…** it with the
new version from your computer. It keeps its address, so every link to it (in an article, an email,
a bookmark) downloads the new version; Undo puts the earlier one back. A file a published article
lists needs the permission to publish to be replaced, and a file an article lists cannot go to the
trash: remove it from the article first.

### Publish, unpublish, edit

An article shows **Draft** or **Published**. **Publish** puts a draft on the help center and
**Unpublish** (in **⋯**) takes it back off; both are versions, so neither is final. **Save** keeps an
article's status: on a published article it saves [unpublished changes](#unpublished-changes), and the
help center keeps the published text. **⋯ → Delete article…** asks first, then moves the article to the
[trash](#trash).

Each article has a number that never changes. Its help center address ends in
`/a/<number>-<address name>`, and the article page shows it under **Address name**. You can change the
address name; links with the old one still lead to the article because the number does not change.

### Search title and meta description

Under **Search engines** on the article page, **Search title** (up to 120 characters) is the title
Google and other search engines show, and **Meta description** (up to 320) the text under it. Left
empty, the article's title (followed by the help center's title) and the first 160 characters of its
text are used. Line breaks and repeated spaces become one space. Both are part of the article's
history and of the [export](export.md). On a published article they are part of its
[unpublished changes](#unpublished-changes) until you publish them. A
[Freshdesk import](import-freshdesk.md#knowledge-base) fills both from the article's Freshdesk search
settings; one longer than these limits is left empty and stays in the export (`source_meta`).

A save against a newer copy is refused and shows both texts to choose from (see [Autosave](#autosave)).

Leaving the page with unsaved changes asks first.

### Tags

**Tags** on the article page label an article for the team: up to 20 per article, each 1 to 40
characters. A tag is kept in lower case without spaces around it, so `Billing` and ` billing ` are the
same tag. Tags belong to the article, so its [translations](#translations) share them, and they are not
the tags of conversations. A tag change is part of the article's history, its
[review](#review-before-publishing) and the [export](export.md). On a published article it waits in the
[unpublished changes](#unpublished-changes) until you publish them.

The help center search and the help chat find an article by a tag word as they do by a title word.
Readers see the tags on the article page only when **Show tags on article pages** is on in the
[help center settings](#help-center-settings).

### Author

**Author** on the article page names the team member the article is credited to: the person who
created it, until someone changes it. Changing it needs `kb_articles:update`, applies at once (also on
a published article) and adds an **Author changed** version to the [history](#history) with the author
before and after. The author must be an active member of the team. A member who left still shows as the
author, with **(left)** after the name.

### Unpublished changes

Editing a published article never changes its help center page by surprise. **Save** keeps your
changes apart from the published article, and the article shows **Published · Unpublished changes**.
The help center, its search, `llms.txt`, the sitemap, the `.md` copy and the help chat keep the
published text until someone publishes the changes. An image that only the unpublished changes show
stays off the help center until then.

1. Edit the article and select **Save**. The bar **Unpublished changes** says who saved them.
2. Select **Preview** to read the text as it will look.
3. Select **Compare with published** to see each changed line: what is removed and what is added.
4. Select **Publish changes** to put them on the help center. It needs `kb_articles:publish`.
5. Or select **Discard draft**. The published article and its history stay as they are.

An article has one set of unpublished changes; every save adds to it, and each save is a version in
the [history](#history). In the article list, published articles with unpublished changes say so, and
the status filter **Unpublished changes** keeps only those.

- **Unpublish** an article with unpublished changes: the changes become the text of the draft article.
- **Delete** it: the unpublished changes go to the trash with it and come back when you restore it.
- A [media replacement](#media-library) also replaces the item in unpublished changes, and its undo puts
  it back there.
- A published [translation](#translations) has unpublished changes of its own, in the same bar on its
  page: see [Change a published translation](#change-a-published-translation).

### Save a mail as a draft article

A good answer often starts as a mail: a customer's question with the reply that solved it, or a note
from a teammate. Forward that mail to the workspace's knowledge base address, or add the address in Bcc,
and it becomes a draft article.

1. Find the address on **Settings → Channels → Email**, below the forwarding address:
   **Knowledge base address**, `kb@<workspace>.colliedesk.com` on Colliedesk Cloud.
2. Forward the mail to it from the address you sign in to Colliedesk with.
3. Open the knowledge base. The draft is in your first collection, the one listed first.
4. Edit the draft, then publish it as any other article.

What the draft holds:

- **Title:** the subject without `Fwd:`, `Fw:` and `Re:`. A mail without a subject is called
  **Forwarded mail**.
- **Text:** the mail's text as Markdown, with its headings, lists, links and tables. Images inside the
  text are left out. A note you write above a forward stays. The block a forward starts with
  ("Forwarded message", From, Date, Subject, To) is left out when Gmail, Outlook or Apple Mail wrote
  it; the subject is already the title, and the To and Cc lines are not kept. In a forward of a
  forward, only the outermost block goes: the ones inside are part of the thread you forwarded. A
  reply keeps its quoted mail as is (a subject starting with `Re:` or the same in another language,
  such as `AW:` or `SV:`). A block written another way, such as by another mail program, in a language
  whose date label Colliedesk does not know, or retyped by hand, stays in the text, so no date is lost.
- **Source:** the original sender and date of a forward. **Sources** beside the draft shows them, with
  the date as the mail program wrote it (it often has no time zone). A team member who may not read
  conversations sees the date without the sender. Neither is ever shown on the help center.
- **Files:** each attachment of a type an article accepts ([Attach files](#attach-files)) is listed under
  the article and added to the [media library](#media-library). Other attachments are left out.
- **Author:** you. The draft is never published until someone publishes it.

The same mail sent twice (the same `Message-ID`) makes one draft.

Only mail that is proven to come from a teammate counts. Anyone can type any address in a mail's
**From** line, so that line alone proves nothing. The receiving mail server checks the signature of
the sender's mail provider (DMARC, or DKIM for the From domain), and Colliedesk reads only that
server's result. A mail that carries its own "pass" result, written by the sender, does not count.
Gmail and Outlook.com addresses pass. A company domain passes when its mail provider signs with DKIM
for that domain, or when the domain publishes a DMARC record that its mail passes.

The mail is dropped, and no draft is made, when:

- the receiving server did not prove the From domain;
- From is not an active member of the workspace;
- that member's roles do not hold `kb_articles:create` (Admin and Agent hold it);
- the knowledge base has no collection (add one first);
- the text is longer than an article holds;
- the workspace is at its plan's limit of articles or storage, or locked;
- the sender's mail already made 20 drafts in the last hour, or the whole workspace's mail made 100. A
  looping auto-reply or a script stops there. The server sets these numbers, and an operator can raise
  them ([configuring email](../self-host/email.md#knowledge-base-address)).

Nothing is sent back to the sender. The server's log records each dropped mail with the reason and the
sender's domain, never the address. Mail dropped over the hourly limit is also listed on
**Settings → Channels → Email**, below the knowledge base address: who sent it, which limit it passed,
how many mails and when, for the last 7 days. The mails themselves stay in the sender's mailbox: forward
them again an hour later.

On your own server the address exists only with a hosted mail domain and a trusted receiving server:
see [configuring email](../self-host/email.md#knowledge-base-address). Without them, write the draft in
the app.
A workspace whose forwarding address is already `kb@…` keeps that mailbox, and it has no knowledge base
address.

## Review before publishing

A team can ask that a teammate approves each new or changed article before it goes on the help center.
Open **Knowledge base → Settings** and turn on **Require approval before publishing**. Only a role
that may publish articles (`kb_articles:publish`) changes it. Each collection can override it:
**Edit** a collection and set **Approval before publishing** to **As the help center**, **Required**
or **Not required**. An article in several collections needs approval when any of them requires it.

Where approval is required, **Publish** and **Publish changes** stay off until a teammate approves the
exact text, and the article says why: **Publishing needs a teammate's approval: send it for review.**

1. Save the article (or its [unpublished changes](#unpublished-changes)).
2. Select **Send for review**. Choose one or more **Reviewers** (up to 10) and add a **Note to the
   reviewers** if you like. Only teammates who may publish are offered, never you.
3. Each reviewer gets an email within a minute and finds the article under **Reviews**. The article
   says **Waiting for approval from** them.
4. A reviewer approves it, or asks for changes with one line you read on the article.
5. Once approved, the article says **Approved by** the reviewer: select **Publish** (or **Publish
   changes**).

You get an email when your review is decided. Steps for the author: save, send for review, publish (3);
for the reviewer: open **Reviews**, open the article, approve (3).

### Reviews

**Reviews** at the top of the knowledge base shows how many texts wait for your decision. It has three
views:

- **Waiting for you**: the texts you were asked to review. Tick several and select **Approve N**.
- **In review**: every text waiting for a decision, with who sent it and who was asked.
- **Approved**: approved texts not published yet. Tick several and select **Publish N**.

Open one to see **Live now** (the published text, or **Not published yet**) beside **Proposed**, and
**Changes**, each removed and added line, then **Files**, the files it lists with the ones added and
removed. **Approve** approves it; **Request changes** sends it back
with **What to change**. A text an AI agent wrote shows **Written by an AI agent through** its token.

### Who may approve

- A reviewer holds `kb_articles:publish` and is chosen when the text is sent.
- Nobody approves their own text: not the person who sent it, nor anyone who wrote part of it or changed
  its files since it was last published.
- A text an AI agent sent through a token is never approved by that token or by another token of the
  person who made it. A token acts for its maker, so it approves only for a reviewer, and the history
  names the token.
- An approval holds for the exact text: title, address name, text, collections, search title, meta
  description and the [files](#attach-files) it lists, in their order (a translation: its own files). Any later
  edit, a change of the file list too, needs a new approval: the article says **Your edits need a new approval:
  save them and send them for review.**
- An edit while a text is in review replaces the review (**Replaced by an edit**) with a new one for the
  same reviewers, except a reviewer who made the edit. Reviewers are emailed again (**Review again**).
  An [autosave](#autosave) is an edit too: it replaces the review, and an approval of the earlier text
  stops counting.

**Withdraw** takes a review back: the sender, or anyone who may publish, can withdraw it. Only one review
of an article (or of one translation) is open at a time.

Every way to publish checks the approval: **Publish**, **Publish changes**, **Publish N**, a new
article created published, a translation set to published, and every API or MCP call. A refused call
answers 409 `approval_required` and says what to send. Three changes keep working as before:
restoring a published article from the trash brings back the text that was live; a
[media replacement](#media-library) changes the published articles that show the item (it needs
`kb_articles:publish`); and an [import](import-freshdesk.md#knowledge-base) brings articles with the
status they had in Freshdesk.

### Review a translation

A [translation](#translations) needs approval where its article does, and is reviewed on its own. To
change a published translation: edit it and **Save** (the help center keeps the published text), send it
for review, and select **Publish changes** once approved. A save after the approval needs a new one.

### Reviews in the history

The article's [history](#history) lists each request, approval, request for changes and withdrawal,
with who made it and through which token. The publish that follows is a version of its own. The
[export](export.md) includes every review and who was asked.

## Templates

A template is the text a new article starts with, for example the headings of a how-to. Select
**Templates** at the top of the knowledge base to see them. A new workspace has three: **How-to**,
**Troubleshooting** and **FAQ**. Edit or delete them like your own; a starter you delete never comes back.

To start an article from a template:

1. Select **New article**. While the workspace has templates, it opens a menu: **Blank**, then the
   templates, and **Manage templates**. In a collection with a
   [default template](#default-template-of-a-collection), that one comes first, marked
   **Default for this collection**.
2. Select a template. The editor opens with its text and an empty **Title**.
3. Type the title and save.

The article gets a copy of the text. Editing or deleting the template later never changes an article
made from it.

**Insert template**, next to **Write**, **Side by side** and **Preview**, adds a template's text where
the cursor is, in an article you are already writing. It is not offered in **Preview**.

### Manage templates

- **New template** asks for a **Name** (unique, ignoring case), **When to use it** (the line the
  **New article** menu shows) and the **Text (Markdown)**.
- **Edit** changes them. Every save is a version: **History** lists each one with who made it and
  through which AI agent token, and **Restore version N** makes an older one current again, as a new
  version.
- **Delete** moves a template to **Template trash** for 30 days; **Restore** there brings it back with
  its history. A template in the trash cannot start an article: an article opened from it meanwhile
  starts blank and says so.

### Default template of a collection

**Edit** a collection and choose its **Default template**: every new article in that collection starts
from it, and **Blank** in the menu still starts one empty. Deleting the template sets the collection
back to **None (blank)**. The **Default template** field shows only while the workspace has templates.

### What stays private

Templates never appear on the help center, in its search or to its visitors. An image or video that
only a template names stays private until an article that uses it is published; the
[media library](#media-library) counts it as in use, so it is not listed as unused. The
[export](export.md) includes every template with its history.

A workspace holds at most 200 templates, counting the ones in the trash. A name holds 200 characters,
**When to use it** 300 and the text 100,000.

Moving from Freshdesk: Freshdesk does not offer its article templates through its API, so
`collie import freshdesk` brings none. Add the ones you need under **Templates**.

## History

**⋯ → Version history** on an article lists every version, newest first: who made it (and through which AI
agent token, or an agent request approved before requests were removed), when, and what changed (title, address name, text, status,
collection), and each [review](#review-before-publishing) request and decision. **Restore version N** makes that version's title, address name and text current again,
as a new version; the status and collection stay as they are, so a restore never publishes or moves
an article by surprise. On a published article the restored version becomes its
[unpublished changes](#unpublished-changes); the help center keeps the published text until you publish
them. Save or undo your own changes first.

## Votes from readers

**Readers' votes** on an article (on the right; on a phone, under the text) shows what readers of the
public page answered to **Was this article helpful?**:

- The count the page shows, such as "13 out of 17 found this helpful". Votes imported from
  Freshdesk count toward it, and the box says how many of them there are.
- Each reader's vote, newest change first: **Yes** or **No**, the day, and what they said was missing.
  Readers are anonymous. The first five are shown;
  **Show all** lists the rest.
- **Earlier counts**: the count before each reset, with who reset it.

One reader has one vote per article: voting again changes it. One visitor address adds at most 10
new readers to an article a day; past that the page still thanks the reader but the vote is not
counted. For this check each vote keeps a keyed hash of the address, never the address itself. Emails and numbers of 6 digits or more
in what a reader writes are replaced with "[email removed]" and "[number removed]" before anything is
stored, and the line is cut to 500 characters.

**Reset votes** (with the right to edit articles, `kb_articles:update`) starts the count again from 0,
for instance after you rewrite the article. It asks first. The current votes and their lines stop
counting and leave the list; nothing is deleted. **Earlier counts** keeps the count the page showed,
and the [export](export.md) keeps every vote and reset. After a reset the Freshdesk votes no longer
count. A reset cannot be undone.

### Conversations from votes

A "No" can become a conversation, so the team can write back to the reader. It is off by default.
Turn it on in **Knowledge → Settings → Help center** with **Open a conversation from a "No" vote**.
It applies to every help center of the workspace. Changing it needs the right to change the help
center (`help_center:update`) and to change channels (`channels:update`), since it lets readers
open conversations. A role without `channels:update` sees whether it is on.

While it is on, the box under **What was missing?** also asks for an email address. It is optional.
When a reader answers **No**, writes what was missing and leaves an address:

- A conversation opens with the subject "Article feedback: " and the article's title, tagged
  `article-feedback`, from that address. Its first message names the article, its public address and
  the reader's line, with emails and long numbers already removed. With several help centers, it is
  marked with the help center the reader voted on.
- The article's author, while still on the team, is asked on it with a note and gets it in
  **Mentions**.
- The sender shows as **Unverified sender (help center)**: anyone can type any address, so check
  the request before you share account details.
- Sending the same vote again opens no second conversation. The vote keeps a link to its
  conversation, and the [export](export.md) carries it.

At most 5 conversations open from one visitor address and 50 in the workspace every 10 minutes.
Past that the vote still counts, and no conversation opens. A "No" without an address only counts,
as before.

An AI agent turns it on or off with `colliedesk_help_center_update` and `feedback_conversations`,
without `help_center_id`.

## Views and replies

**Last 30 days** (on the right of the editor; on a phone, under the text) shows how many readers opened
the article on the help center, how many sent replies used it (replies that linked it, and AI drafts
that quoted it and were sent) and how many requests customers opened from it (a help chat about it
handed to your team, or an email from its **Still need help?** link; see
[Reports](results.md#help-center)). Each reply and request opens its conversation; the newest 50 of
each are listed. The same reader counts once per 30 minutes, and bots, link previews and your team's
previews never count. [Reports](results.md#help-center) shows every article side by side. An article in
the trash keeps its numbers.

Your team's previews: anyone signed in to Colliedesk in that browser is not counted on your help
center's Colliedesk address. On a custom domain, or on your workspace's own address, the browser does
not send that sign-in, so a link in Colliedesk that opens the help center (from the editor, the help
center settings, a conversation) marks the browser on that address with a cookie, `cd_team`,
kept 30 days; its visits are not counted. The mark works only when the link is opened from Colliedesk:
the same address copied and sent to a customer is counted as usual. A teammate who opens your custom
domain directly the first time, or whose browser hides where a link came from, is counted until they
open it once from Colliedesk.

## Searches

**Knowledge → Searches** (with the right to read articles, `kb_articles:read`) shows what readers
searched for on your public help centers in the last 7 days, in three lists of up to 20:

- **Searches that found no article**: each is an article to write. **Write an article** opens a new
  one (with the right to create articles). "1 contacted you" counts the searches whose reader then
  pressed the contact link under **Can’t find it?** (the first press of a search, within 24 hours of
  it; shown only when some did). The API and `colliedesk_kb_search_report` give it as `contacted` on
  every list.
- **Searches whose results nobody opened**: the articles were found but their titles did not match
  what the reader wanted.
- **Top searches**: the words searched most, with how many results they found and how many times a
  reader opened one.

A search shows here as soon as a reader makes it: pressing Search or Enter counts once, and so does opening
an article from the list that appears as the reader types (the search box's **search as you type**);
typing and then leaving counts nothing. **Search articles** in the [help chat](help-chat.md#where-customers-chat)
(on your site's widget and the chat page) counts the same way: Enter, or opening an article from its results.
The words a customer types in a request form to get [articles before sending](help-center-requests.md#articles-before-you-send)
are never kept. Words that differ only in case or accents count as
one. Emails and numbers of 6 digits or more are replaced with "[email removed]" and "[number removed]"
before a search is kept, and nothing about the reader (address, cookie, email) is stored. Bots, link
previews and your team's own searches never count. A workspace keeps at most 120 searches a
minute across its help centers; a search past that is still answered, only not counted. Each
search keeps the help center it was made on; the lists show every help center together.

Searches are kept for 180 days, then deleted; a server operator can change this with
`kb_searches.retention_days` ([environment variables](../self-host/environment-variables.md)). The
[export](export.md) includes them. An AI agent reads the same report with the MCP tool
`colliedesk_kb_search_report`.

## Gaps

**Knowledge → Gaps** (with the right to read articles, `kb_articles:read`) lists what readers asked
for and did not find, grouped by their words. The gaps with the most distinct askers in the last 30
days come first. Each row shows the words, how many people asked in 30 days and in all, the kinds of
signal and when someone last asked. A gap that conversations asked for also says from how many
conversations; open it to see each one, linked. A gap gathers:

- **Searched, no result**: a help center search that listed nothing.
- **Voted No**: a "No" vote on an article, with its "What was missing?" line when the reader wrote one.
- **Chat handed to a person**: a help chat handed to a person on your team.
- **Chat not answered**: a help chat answer that used no article, or that the reader rated not helpful.
- **Recurring topic**: a conversation resolved or closed whose subject no published article title
  matches, by when it was last asked or answered (an imported conversation keeps its own dates). It
  is looked for once a day among the last 30 days, only in a workspace with at least 20 of them, and
  right after an import among its last 90 days ([Drafts after an import](#drafts-after-an-import)).
  "Re:", "Fwd:" and the like at the start of a subject are left out, so a reply joins its question.
  It uses no AI.
- **Requested from a conversation**: someone on your team asked for an article from a conversation
  ([Request an article](inbox.md#request-an-article)), with its note when they wrote one.
- **AI could not answer**: an automatic AI draft found information missing and a person answered the
  customer in their own words. The gap's words are what AI found missing; the signal keeps the first
  140 characters of the person's reply, so the article can say the same.
- **Customer said AI did not help**: a customer pressed "No, I need a person" under a reply AI sent by
  itself ([AI sends by itself](ai.md#ai-sends-by-itself)); the signal names the article AI cited.

An article written from one of these two gives the next customer a draft from it at once, but AI sends
from it by itself only once 10 drafts from it were sent as written, like any article.

A signal shows within a minute. Words that differ only in case or accents join the same gap, and so
do close wordings ("how to export invoices" and "export invoices"). The gap's title is its most
common wording. Emails and numbers of 6 digits or more are replaced with "[email removed]" and
"[number removed]" before a signal is kept. Who asked is never shown, to you or to an AI agent.

Choose **Status** (Open, Fixed, Dismissed) and **Kind** to filter the list. Open a row to read what
each reader searched, wrote or asked, newest first. With the right to edit articles
(`kb_articles:update`):

- **Link to an article** marks the gap fixed by a published article (the help center must be on).
  A fixed gap that people still ask about more than 7 days after the fix opens again by itself.
- **Dismiss** takes the gap off the open list. It keeps counting, and you can open it again.
- **Open again** puts a fixed or dismissed gap back on the open list.

**Undo** in the message after a change opens the gap again. Publishing an article whose title
matches an open gap marks that gap fixed by it at once; the row says it was fixed automatically.

### Draft an article from a gap

With the right to create articles (`kb_articles:create`), an open gap has **Draft an article**. It
uses the model of [Reply drafts](ai.md#reply-drafts). The AI reads what readers asked and up to 8 resolved conversations of
your workspace that match it best, then writes a title and a body. The new article opens in the
editor as a **draft** in your first collection; it is never published until someone publishes it
the usual way (`kb_articles:publish`, and the review your workspace asks for). Where the
conversations do not say something, the draft writes `[check: …]` instead of guessing.

The AI only sees masked text: emails and numbers of 6 digits or more are removed first, as for an
inbox draft. A draft counts against your workspace's AI like an inbox draft, and is refused with the
same message when Reply drafts are off or this month's AI is used up; the button works again
once that is fixed.

The editor of such a draft shows **Sources**: the conversations it was written from, each linked.
A team member who may not read conversations sees that it was drafted from them, without the links.
The gap stays open until you link it to the article or publish an article with a matching title.

### Drafts after an import

A full import from [Freshdesk](import-freshdesk.md) or [Help Scout](import-helpscout.md) brings years
of solved conversations and few articles. Within a minute of it, the top of **Knowledge → Gaps** offers
drafts for the questions the import asked most:

- Colliedesk reads the import's conversations resolved or closed in the 90 days before it finished
  and groups them by subject, without AI. It needs at least 20; with fewer it says so and offers
  nothing.
- It lists up to 10 topics asked in 2 conversations or more, the topics asked by the most people
  first, with how many conversations and people asked each. A topic a published article's title
  already matches is not listed.
- Each topic has a checkbox, all checked at first. Uncheck the vague ones ("Help"). The cost shows
  before anything starts: on Colliedesk's AI, what the checked drafts cost at most and what is left of
  this month's AI, and how many fit when not all do; on your own provider, the tokens each draft uses
  at most, billed by that provider.
- **Draft** writes one article per checked topic, one after another, with the model of
  [Reply drafts](ai.md#reply-drafts), the same way as
  [Draft an article from a gap](#draft-an-article-from-a-gap). Each article is a **draft** in the
  collection you chose (your first one by default) and names the conversations it was written from
  under **Sources**. Nothing is published until someone publishes it the usual way.
- A topic whose article someone publishes meanwhile, or whose gap someone dismisses or links to an
  article, is skipped without using AI, and says which. A topic's draft waits
  until its conversations are ready for AI, which takes a few minutes after a large import.
- **Stop** stops the drafts not written yet; the ones written stay. **Draft** again writes the rest.
  If this month's AI runs out during the run, it stops by itself and says so.
- **Not now** folds the offer to one line; **Show** opens it again. It goes away 30 days after it
  ended, or once none of its topics is open any more.

Running the same import again offers only topics it never offered or drafted before. Undoing the
import removes the offer; the drafts it wrote stay, since they are your team's now. With Reply drafts
off, the offer shows its topics and links to Settings → Built-in AI instead of **Draft**.

### Start a draft from a gap

An open gap that conversations asked for also has **Start a draft** (`kb_articles:create`). It opens
an empty draft titled as the gap, in your first collection, and no AI writes it. **Sources** beside
the draft lists up to 8 conversations that asked for it, newest first, each linked, so you can write
the answer with the questions in view. A team member who may not read conversations sees that it was
requested, without the links.

### Make an article from a reply

A reply your team sent can become an article: open the menu on the reply (**Reply actions**) and
choose **Make an article** (`kb_articles:create` and `conversations:read`). The reply becomes the body of
a draft in your first collection, titled with the conversation's subject, and the editor opens it.
**Sources** beside the draft shows the customer's question the reply answered and links the
conversation. Before it is saved, email addresses, numbers of 6 digits or more and the names of the
customer, their company and your team are hidden (for example "[email removed]" and "[customer]").
Nothing is published until someone publishes it the usual way.

A deleted help chat takes its signals with it. Gaps are not in the [export](export.md) yet; the
searches, votes and chats they come from are. An AI agent works the same list with the MCP tools
`colliedesk_kb_gaps_list`, `colliedesk_kb_gap_get` and `colliedesk_kb_gap_update`, drafts an
article with `colliedesk_kb_gap_draft`, starts an empty one with `colliedesk_kb_gap_article_start`, and
makes one from a sent reply with `colliedesk_kb_article_from_reply`. After an import it reads the offer
and its cost as `import_drafts` of `colliedesk_kb_gaps_list`, starts it with
`colliedesk_kb_import_drafts_start` and stops or folds it with `colliedesk_kb_import_drafts_update`.

## Out of date articles

When a teammate sends a reply that says something an article says differently, the article may no
longer be true. Colliedesk checks every reply your team sends and marks such an article
**May be out of date**: in the list of articles, next to its title, and in the editor (on the right;
on a phone, under the text).

It needs [Triage suggestions](ai.md#triage-suggestions) on. It uses the same small model, and only
on channels where triage is not Off. How it works:

1. A reply is sent. Imported replies, notices and the replies intake sends on its own are not checked.
2. Colliedesk looks for the one published article the reply is about, the way AI drafts find
   articles. Most replies match none closely, and then no model is asked.
3. For a close match the model reads that article and the reply, nothing the customer wrote, and
   answers one question: does the reply contradict the article? A yes comes with one sentence that
   quotes both sides.

The editor's box lists the replies that disagree, open first: the start of each reply, who sent it
and when, the model's sentence and its conversation. A teammate who may not read conversations
(`conversations:read`) sees the reply without the link. Fix the article if the reply is right.

**Clear the flag** (with the right to edit articles, `kb_articles:update`) marks the article up to
date again. The box goes at once, and so does the mark in the list of articles; no reload is needed.
If a reply that contradicts the article came in meanwhile, the box stays with the count of the
replies still open. The cleared replies stay on record, with who cleared them and when, for an AI
agent (`colliedesk_kb_article_conflicts_list`). A clear cannot be undone; a new reply that contradicts the
article marks it again.

At most 50 replies of a workspace are checked a day (UTC); past that, the day's other replies are
not checked. Each check counts in **Settings → AI & agents → Usage** as triage, like a suggestion.
A check does not count toward the automatic runs of [Limits](ai.md#limits). With no provider for
triage, or with the month's included AI used up, nothing is checked and nothing fails. The
[export](export.md) keeps every flag, open and cleared, with who cleared it.

An AI agent reads the replies with `colliedesk_kb_article_conflicts_list` and clears the flag with
`colliedesk_kb_article_conflicts_clear`. `colliedesk_kb_article_get` and the article lists carry
`open_conflicts`: above 0, the article may be out of date.

## Keep an article away from AI

AI features (reply drafts and triage suggestions, once an admin turns them on) find the published
articles that fit a conversation by themselves, in their own language and in each published
[translation](#translations), and quote them; nobody has to sort the knowledge base for AI. A draft
(of an article or of a translation), anything in the trash and an internal note of a conversation
are never read.

To keep one published article away from AI, open it and select **Exclude from AI** under **Used by
AI** (on the right; on a phone, under the text). From then on drafts and suggestions skip it in every language; people and the help center
still see it. The article says since when and by whom, and its history has the change. **Let AI use
it again** undoes it. Neither changes the text, so an edit someone has open still saves.
To keep an article for your team but out of help chat and the help center, make it
[Agents only](#visibility) instead.

## Visibility

**Who can see this** sets who reads an article. It is in the column on the right of the editor (on a
phone, under **Details**), and in a collection's **Edit** form.

| Choice | Who sees it |
|---|---|
| **Everyone** (the default) | The help center, help chat and your team. |
| **Signed-in customers** | Customers who [signed in to My requests](help-center-requests.md#articles-for-signed-in-customers) on the help center: its pages, lists and search, for them only. Help chat and auto-answers never use it. Not for secrets: use **Agents only** for those. |
| **Help chat only** | Help chat may quote it, without a link, as "Our help notes". The help center never shows it. |
| **Agents only** | Only your team: reply suggestions and AI drafts. |

A collection narrows every article in it and in the collections inside it. An article is as restricted
as the most restrictive of itself and every collection it is in, their parents included. When a
collection keeps an article more restricted than its own choice, the editor says so, for example
"Agents only because of Internal". Moving an article into such a collection, or a collection under one,
restricts it at once. **Signed-in customers** and **Help chat only** keep an article from different
people, so together they make it **Agents only**; the editor says which collection does it, for example
"Agents only: Signed-in customers here and Help chat only on Returns", or both collections when two
together do it ("Agents only: Signed-in customers on Members and Help chat only on Returns";
`visibility_from` and `visibility_from_also` in the API).

**Signed-in customers** needs **Customer requests** on the help center: it is how customers sign in.
While no help center the article is on takes requests, nobody can read it, and the editor, the list and
the API (`visibility_warning`) say so with the help center to turn it on in.

A help center page that is not for everyone answers as if it did not exist (404). The help center's
search, `sitemap.xml` and `llms.txt` leave it out, and so does an address it had before. A page for
signed-in customers is the same 404 to everyone else; while the help center takes requests every 404 of an
article or a collection offers to sign in, so it tells nobody what is there. `sitemap.xml`, `llms.txt`, the
`.md` copies and the data for search engines never list it, even for a customer who signed in. An AI draft may
use a restricted article, but never puts its address in the reply.

Raising who can see a published article (for example from **Agents only** to **Everyone**, or between
**Signed-in customers** and **Help chat only**, either way) needs the right
to publish (`kb_articles:publish`), whichever way it happens: the article's own choice, its collection's
choice, moving the article, or moving the collection. Where publishing needs [approval](#review-before-publishing),
each such article also needs an approved review of its current text. Otherwise nothing changes, and
Colliedesk names the articles: "2 articles would be shown to more people without an approved review: …". Making
an article more restricted needs only the right to edit (`kb_articles:update`).

The knowledge base list marks each article that is not for everyone (**Signed-in customers**, **Help chat only**, **Agents
only**), and **Who can see** above the list keeps only the articles with that choice.

## Translations

A translation is the same article in another language, not a new article: it has the article's
number, collection and place, and its own title, text, address name, search title and description,
status (draft or published) and [history](#history). Customers see a translation only while it is
published, its article is published, and its language is shown.

### Languages

**Knowledge base → Languages** lists the help center's languages. The primary language is the one
the articles are written in (set it with the help center's **Language** in
[Help center settings](#help-center-settings)). Add another language with its code (`fr`, `de`,
`pt-BR`); it starts **hidden**, so you can translate first and show it when it is ready. Tick
**Shown to customers** to show it, untick it to hide it again; nothing is deleted either way. The
arrows set the order of the language menu. A language that still holds translations or collection
names, in the trash too, cannot be removed: hide it, or delete what is written in it first.

Each language says how many articles are published, drafts, **not translated** and **outdated** in
it. Select a count to list those articles; each opens its translation.

### Translate an article

Open an article: **Translations** in its sidebar lists every language with the translation's status,
**Outdated** when the article changed since, or **Not translated**. Select a language to open the
translation beside the original (side by side on a wide screen, one above the other on a phone).
A new translation starts empty; **Start from the original text** copies the article's text to
translate over it. **Save translation** keeps it as a draft; **Publish** puts it on the help center
once the language is shown. Steps: open the article, select the language, write, Publish (4).

### Change a published translation

Saving a published translation keeps the changes apart, as on an
[article](#unpublished-changes): its help center page, search, `llms.txt`, the sitemap, the `.md` copy
and the help chat keep the published text, and an image or file that only the changes show stays
private. The bar **Unpublished changes** on the translation's page has **Publish changes**,
**Compare with published** and **Discard draft**. Steps: open the translation, edit, Save, Publish
changes (4). A restored version also goes into the changes; **Unpublish** makes them the text of the
draft translation; deleting and restoring the translation keeps them. The translation's
files are part of the changes until you publish them.

### Outdated translations

When the article's own title or text changes (an edit, a version restored, a newer import), its
translations are marked **Outdated**; changing the article's collection, status or images does not.
Open the translation, bring it up to date, tick **Mark as up to date with the original** and save,
or select the same button without changing the text. **Mark as outdated** sets it back. Both are
versions of the translation, so its history says who did it.

### Collection names

On a collection, **Names in other languages** sets its name and description in each language. A
language without one shows the primary name. **Remove** takes it away; a name an import brought in
comes back with the next run of that import.

### History and trash

**Version history** and **Delete translation** are on the translation's page. A deleted translation
goes to the [trash](#trash) for 30 days with its history; the article stays. While it is there the
article cannot get a new translation in that language: restore it instead.

### Imported translations

A [Freshdesk import](import-freshdesk.md#knowledge-base) brings every translation with its status,
search title and description, the categories' and folders' names in each language, and the
languages: shown when the Freshdesk portal showed them, hidden otherwise. An import never changes a
language you already set, nor a translation someone edited in Colliedesk.

## Trash

Select **Trash** at the top of the articles to see deleted articles and collections. Each shows who deleted it and how many days
are left; after 30 days it is deleted for good, with its history. **Restore** brings it back as it
was: a published article is published again. Restore a collection before the articles that were in
it. Deleted translations are listed there too. Articles in the trash count toward the 2,000 articles a workspace can hold.

## Help center settings

Open **Knowledge base → Settings**. It needs only
`help_center:read` (Agent and Admin hold it), not the articles' permission: a role without
`kb_articles:read` still finds the **Settings** tab beside **Media**, and Knowledge base in the sidebar opens it when the
role reads neither articles nor media. Everyone who opens it sees whether the help center is on. An admin can turn
it on or off with **Publish the help center** and set its **Title** (empty uses the workspace name).
Turning it off takes every page offline at once; turning it on again publishes the articles marked
published. **Show tags on article pages** shows each article's published [tags](#tags) on its page; search
finds articles by tag either way.

**Show the author on articles** shows who wrote each article in a line under its date ("By Jane Doe") and in
the page's structured data (JSON-LD `author`). It is off until an admin turns it on, and each help center has
its own. The name shown is the author's **public name** ([Team](team.md#set-a-public-name)), else their
display name; it is never an email address. An author with neither (or whose display name is an email
address) is not shown, and neither is an article with no author. A translated page shows the author of the
article. The setting saves when you select it; Agents without `help_center:update` read whether it is on.

### Brand

An admin sets the help center's brand in **Knowledge base → Settings → Brand**. Every page
shows it on the next visit (see [what visitors see](#what-visitors-see)). Agents who are not admins
see the saved brand and its preview, without the controls. When the preview cannot be shown, it says
why: the server did not send it (press **Retry**), it does not match this page, for example after an
update (press **Retry**, then reload the page), or a setting is not accepted (an admin sees why at the
field). A brand has:

- **Logo** and **favicon**: images of the [media library](#media-library), outside its trash, with
  the logo's text for screen readers (empty uses the title). An image the help center uses is kept
  while it uses it: the library shows **Used by the help center**, it never counts as **Not used**
  and is never deleted on its own. It can still go to the trash; it is then not shown, restoring it
  brings it back, and a brand read and saved again whole keeps it. **Delete forever** leaves it in
  the trash (the answer is `in_use`) until the brand names another image. Once the brand names
  another image, the old one is no longer kept: **Remove unused** can take it, and the purge deletes
  it 30 days after its last upload unless you keep it.
- **Header**: the **Home label** and **Solutions label**, the words of the two links in the header (see
  [tab labels](#home-and-solutions-labels)).
- **Website link** (an `http` or `https` address) and **contact**: an `https` address or `mailto:`
  followed by one plain email address (`mailto:help@example.com`; no name, no `?subject=` or `?bcc=`,
  no `%` encoding), and a phone number (digits, spaces and `+ - ( )`).
- **Show a contact link** (on by default; the API's `contact_off` is its opposite). With no contact
  link written, the pages link `mailto:` and the support address of your default
  [email channel](email-channel.md) (on, not removed; the hosted forwarding address is never used). With
  several email channels, the default one wins. With no email channel there is no link. Turned off, no
  page shows a contact link (the footer, **Still need help?**, a search that found nothing), whatever the
  link says; the phone number still shows. The API and the MCP tool give the address in use as
  `contact_default`. A body or tool call that leaves `contact_off` out keeps it as saved.
- **Header links** (up to 5, after Home and Solutions) and **footer links** (up to 10, after the
  contact link and phone number), in the order you set: each has a label of 1 to 40 characters,
  shown as written in every language, and an `https` address. They open in the same tab.
- **Social accounts**: one `https` address for each of X, LinkedIn, Facebook, YouTube, GitHub and
  Instagram, on that network's own site (`x.com` or `twitter.com`, `linkedin.com`, `facebook.com` or
  `fb.com`, `youtube.com` or `youtu.be`, `github.com`, `instagram.com`, or a subdomain such as
  `www.`). Each shows as an icon in the footer, in that order, named for screen readers. The icons
  are drawn in the page itself: nothing loads from the networks.
- **Topics**: **Show the number of articles beside each topic** (off by default; `show_article_counts`).
  See [article counts](#article-counts).
- **Colors**: primary, header, header text, background, text, links and footer, each `#rrggbb`. Any
  color set makes the help center light only.
- **Fonts** for text and headings: **Sans** (`system-sans`, the default text font), a font already on
  the reader's device, or **Serif** (`classic-serif`, the default heading font), Noto Serif, which the
  help center itself serves (two files of about 35 KB, two more of 8 KB on a page with Cyrillic, kept by the
  browser). A heading then has one typeface on every device, in Vietnamese and Russian too. In a language
  Noto Serif lacks letters for, such as Japanese, Chinese, Korean or Arabic, headings use the reader's own fonts. Five other fonts cannot be chosen in the app yet (see
  [For developers and AI agents](#for-developers-and-ai-agents)). A brand saved with one of them keeps
  it, and the form shows it until you choose another.
- **Custom CSS** (`custom_css`), for details the fields above do not cover, such as
  `.masthead{border-bottom:2px solid #0b5cad}`. See [custom CSS](#custom-css).

Every color pair must be readable (WCAG AA): 4.5:1 for text, links, header text, footer text and
the button text on the primary color (white or black, whichever reads better), and 3:1 for the
primary color against the background. A brand that fails is not saved; the answer names each color
with its ratio and the nearest color that passes, for example "Text on the background is 2.85:1; it
needs 4.5:1. #767676 passes."

In Settings:

- **Logo** and **Browser tab icon**: **Upload** adds an image to the media library and uses it;
  **Choose from library** picks one already there; **Remove** goes back to none.
- **Colors**: type `#rrggbb` or use the color picker. An empty color uses the default, which shows
  greyed in the field. Under each color is its contrast; one that would be refused says why and
  which color passes. **Reset** clears one color; **Reset to default look** clears the whole brand
  in the form (nothing changes until you save).
- **Home label** and **Solutions label**: each shows the help center's own word as a hint; leave it
  empty to keep that word.
- **Your website**, **Contact link** and **Phone number**: while one is not yet a complete address
  or number, the preview leaves it out and its field says what shape it needs.
- **Contact link**: empty, its hint names the support address the pages use instead ("Empty uses
  help@acme.com."), or says there is none and links **Open email channels**. Untick **Show a contact
  link** to hide it on every page; the field stays editable and its hint says it is hidden. **Reset to
  default look** ticks it again.
- **Header links** and **Footer links**: **Add header link** or **Add footer link** adds a row with a
  **Label** and an **Address**; the arrows move a row up or down and the bin removes it (nothing
  changes until you save). A row still missing its label or `https://` address stays out of the
  preview and says so; a row left empty is not saved. At the limit, the add button says so.
- **Social accounts**: write the full address, such as `https://x.com/acme`. An address on another
  site says which site it must be on, and stays out of the preview. Empty means no icon.
- **Topics**: tick **Show the number of articles beside each topic** (its hint says sections show
  theirs too and home cards end with "View all 12"). The preview's home page shows the numbers before
  you save; **Reset to default look** unticks it. An agent who is not an admin reads **Article
  counts**: On or Off.
- **Advanced** holds **Custom CSS**. It is folded until the brand has some.
- **Save brand** saves it. A refused save shows each message under its field and moves the focus to
  the first one; editing a field clears its message.

**Preview** shows the home page or an article with the brand being edited, at desktop or phone
width, about 300 ms after you stop typing, before anything is saved. It is the real page built from
your collections and published articles (never drafts), also while the help center is off; with
nothing published, the article page shows a sample text, and a video in the article shows as a box
that says it plays on the live help center. Links in the preview do not open, and the preview runs
no script; custom CSS cannot change that. Each person may ask for 600 previews a minute.

#### Home and Solutions labels

The header of every page links **Home** and **Solutions**. To use your own words, such as the ones
your Freshdesk portal's tabs had, write them in **Header** under Brand: 1 to 40 characters, no line
breaks. A label shows on the pages in the help center's primary language: in the header, in the
breadcrumb, as the title of the Solutions page and in the page's structured data. Pages in the other
languages keep their translation, so a reader never sees a word in the wrong language. Empty, or
**Reset to default look**, brings the translated word back. An
[import from Freshdesk](import-freshdesk.md#header-and-footer-of-the-old-help-center) copies the old
portal's tab labels when they differ from these words.

#### Article counts

Tick **Show the number of articles beside each topic** under **Topics** in Brand, then save, and:

- each home page card shows its number of published articles beside its name, counting its sections
  too, and each section chip on the card shows its own;
- every home page card ends with **View all N**, also when it already lists all of them;
- the Solutions page shows each topic's and section's own number beside its name (a topic that holds
  only sections shows none).

Only published articles that readers can see are counted: drafts, articles only the team sees and
articles of another help center never are. An article listed in two topics counts in both. A page in
another language counts the articles published in that language, and the words ("View all 7",
"7 articles" for a screen reader) are in the page's language. The collection pages do not change.
Each help center has its own setting. Turned off (the default), the pages are exactly as without it.

An AI agent sets it with `show_article_counts` (see
[For developers and AI agents](#for-developers-and-ai-agents)). An [import from Freshdesk](import-freshdesk.md#article-counts) turns it on when the old
portal showed its folders' counts, unless someone already set it.

#### Custom CSS

Custom CSS is added after the brand's colors and fonts on every public page and in the preview, so
its rules win over them. Nothing may load from elsewhere: `url()`, `@import` and `@font-face` are
refused (so are image functions such as `image-set()`), and a refused save names the line and column. The
color contrast checks of the brand do not cover custom CSS, so look at the preview before you save. It is
saved and served exactly as written, at most 32,768 bytes of UTF-8 (a
letter outside ASCII takes 2 to 4 bytes; the field counts them as you type). An empty field (or only
spaces) removes it. Pages keep the same security policy: the CSS comes from the help
center's own address, in the brand's style sheet, never inline in a page. Saving the theme needs
both `help_center:update` and `kb_articles:publish`, for a person and an agent token alike; without
either it is refused and the public pages stay unchanged.

Each topic name on the home page and on the Solutions page carries its number of published articles
in `data-count`; so does the link under each home page card. On the home page it counts the topic's
sections too; on the Solutions page, which lists each section apart, it counts the topic's own
articles. [Article counts](#article-counts) shows it beside the name without any CSS; to style it
your own way instead, leave that off and write, for example:

```css
.card-tab a::after, .solutions-name a::after { content: attr(data-count); margin-left: 8px; color: #767676; }
```

**The contrast checks do not cover custom CSS.** A color or a hidden element it sets can make a page
hard to read. Check the preview before you save, and clear the field to go back.

The help center loads nothing from other sites, so CSS that could load anything, run a script in an
old browser or reach past its own rules is refused. Nothing is saved, and the message says the line
and column, for example "line 3, column 14: url() is not allowed". Settings opens **Advanced** and puts
the cursor there. While the text is refused, the preview keeps the last custom CSS it could show, and
the field says why. These are refused:

- `url()`, and the image functions `image()`, `image-set()`, `cross-fade()`, `element()`, `src()` and
  `paint()`, with or without a vendor prefix such as `-webkit-`.
- `expression()`, and the properties `behavior` and `-moz-binding` (a class such as `.behavior` is fine).
- Every at-rule except `@media`, `@supports`, `@keyframes`, `@layer` and `@container`. So `@import`,
  `@font-face`, `@namespace`, `@charset` and `@property` are refused.
- A backslash outside quotes (an escape such as `u\72l(` spells `url(`).
- `</` and `<!--` anywhere, a bracket that does not close or closes nothing, a string or comment that
  never ends, a NUL or other control character (a tab is fine), and a byte order mark.
- `url(`, `@import`, `image-set(`, `image(`, `cross-fade(`, `element(`, `src(`, `paint(`,
  `expression(`, `javascript:` or `vbscript:` anywhere, also inside quotes or comments, once escapes
  are read.

Images and fonts of your own are not possible this way. Use the logo, the favicon and the fonts above.

## Public help center

The help center is a public website made from your published articles. Customers read it without
signing in, on Colliedesk Cloud and on your own server alike. It is off until an admin turns it on
in **Knowledge base → Settings** (see [Help center settings](#help-center-settings)).

It can also take requests: **Customer requests** on the help center's card adds **Submit a request** and
**My requests** to every page ([Help center requests](help-center-requests.md)).

### Its address

**Knowledge base → Settings** shows the address. While the help center is on it is a link; while it is
off it is plain text followed by *Turn the help center on to open its public page.*, because an off
help center answers like an address that does not exist. To see the pages before publishing, use the
preview under **Brand**.

- **Colliedesk Cloud:** `/help` on your workspace's own address, `https://<workspace address name>.colliedesk.com/help`.
  The rest of that address is your team's desk ([your workspace's address](workspace.md#the-workspace-address)).
  The help center's older addresses without `/help` move there (301).
- **Your own server:** `<server address>/help/<workspace address name>`, for example
  `https://desk.example.com/help/acme`. The server can give each workspace its own host name instead;
  see [workspace host names](../self-host/running-behind-proxy.md#workspace-host-names).
- **Your own domain**, such as `https://help.example.com`, once you set a [custom domain](#custom-domain).
  The other two addresses then move there (301), with the rest of the address kept.

An article's address is the help center address followed by `/a/<number>-<address name>`, for example
`/a/12-reset-your-password`. A link with an old or mistyped address name still leads to the article:
the number finds it, and the page moves to the current address. A collection's address is the path
of address names, `/c/billing/cards`; changing one is not redirected. Addresses of a Freshdesk help center you imported
(`/support/solutions/articles/<id>-...`) lead to the imported pages on every one of these addresses;
see [Old help center links](import-freshdesk.md#old-help-center-links). **Changing the workspace
address name** (Settings → Channels → Email) changes every help center address, and old links stop working.

### Several help centers

A workspace can have up to 20 help centers, each with its own name, address, title, language and
collections, for example one per product. The first one is the **primary** help center: the
settings on **Knowledge base → Settings** below the list are its settings, and it cannot be deleted.

**Knowledge base → Settings → Help centers** lists them, the primary first, each with its address and
whether it is on. Everyone who opens Settings sees the list; an admin changes it.

- **Add**: select **New help center**, type a **Name** (what your team calls it) and a **Handle**,
  then **Create help center**. The handle is 1 to 40 lowercase letters, digits or hyphens, unique in
  the workspace. A handle the help center's own pages use, such as `search` or `articles`, is refused.
  The new help center is served below the primary's address, at `<primary address>/<handle>`, for
  example `https://desk.example.com/help/acme/hardware`. At 20, the page says so and has no
  **New help center**: delete one to add another.
- **Fill it**: a new help center starts off and shows no collection. Edit a top-level collection and
  check it under **Shown on**; the collections inside it come along. Then select **Turn on** on its
  row. Turning one on or off needs `kb_articles:publish` as well, and a refusal says so on the row.
- **Give it a chat or a form**: a help chat or a web form serves one help center, the primary unless you
  choose another under **Help center** in its settings (**Settings → Channels**). A help chat answers only
  from the articles of the help center it serves, and cites only those. Every conversation the channel
  opens is marked with that help center: the inbox shows "via Hardware" above the thread, the search
  `help_center:hardware` lists them (see [Inbox overview](inbox.md)), and **Results** can read that help
  center alone (see [Results](results.md#help-center)). A conversation keeps its help center when the
  channel later serves another one.
- **Delete**: select **Delete** on its row, then **Delete help center**. Its pages go offline at once
  and its custom domain is released, so another help center can use that host name. Its collections
  and articles stay, and keep showing on the other help centers they are shown on. A deleted help
  center cannot be restored: make a new one and show the collections on it again. Deleting one that
  serves on a custom domain needs `kb_articles:publish` as well. The primary cannot be deleted.
  While a help chat or a web form that is not removed still serves it, nothing is deleted: the row
  names each such channel with a link to its settings. Choose another help center there, then delete.

- **Settings**: select **Settings** on its row. The page has the same sections as the primary's, and
  each one reads and saves this help center only: **Publish the help center** and **Title**, **Show
  tags on article pages**, [custom domain](#custom-domain),
  [Search Console](#search-console-and-bing-webmaster-tools), [analytics](#analytics),
  [languages](#in-other-languages) and [brand](#brand). **All help centers** goes back to the list.
  Approval before publishing and the Freshdesk redirect belong to the primary, so they are not on it.
  A host name serves one help center on the whole server: a name another help center of the
  workspace uses is refused, and it is free again once that help center removes it or is deleted.
  This help center's custom domain goes live the same way as the primary's: on **Check now**, or on
  the first visit after DNS is set.

**Home order**, on the **Settings** page of a help center other than the primary, lists the
top-level collections shown on it in the order its home page shows them, including those its public
page does not list (marked **Agents only** or **Help chat only**). **Move up** and **Move down**
move one; the help center's home follows on its next load, and the other help centers keep their
order. Moving needs `kb_articles:publish`; without it the list is read-only and says so. A
collection you then show on it goes last. With no collection shown on it yet, the section says how
to add one (**Shown on**, above).

### In other languages

Each language you show (see [Languages](#languages)) has the same pages below its code:
`<help center address>/fr/`, `/fr/a/12-<French address name>`, `/fr/c/billing` and `/fr/search`. The
primary language keeps the addresses it always had; `/<primary code>/...` leads to them. A language's
pages show only the articles published in it (with their collections' names in that language), and
its search searches only its translations. An article not published in that language yet leads to
the article in the primary language.

- **Language menu.** The header of every page lists every language you show, in your order. Each
  opens this page in that language, or that language's home where the page is not translated yet.
  A language with nothing published yet has a home that says so and links the primary language;
  search engines are told only about the pages that exist.
- **Browser language.** A visitor who opens the help center's home page with a browser set to a
  language you show (or a close one: `fr-CA` for `fr`) moves to that language's home. Other pages,
  links and search engines are never moved; choosing the primary language in the menu keeps it.
- **Words of the help center** (Search, Home, Updated, Previous…) are in the page's language for
  English, French, German, Spanish, Italian, Portuguese (also of Brazil), Dutch, Japanese, Simplified
  Chinese, Korean, Vietnamese, Polish, Swedish and Russian, and in English for any other; so is the
  "Ask AI" link to the help chat. The chat window's own words are still in English. Editing them is
  not possible yet.
- **Old Freshdesk links in a language** (`/fr/support/solutions/articles/<id>`) lead to the
  translation once it is published in that language, and to the article otherwise.
- The [AI chat](ai-chat.md) on a page of a language answers from that language's published
  translations and links their pages.

### Custom domain

The help center can answer on an address of your own domain, such as `help.example.com`. Open
**Knowledge base → Settings → Custom domain**. Everyone with `help_center:read` sees the domain and its state; an admin sets,
checks and removes it.

1. Type the host name in **Host name** and press **Set domain**. The card then shows the DNS records
   to add, each with a **Copy name** and a **Copy value** button. The state is *waiting for its DNS
   records*.
2. At your DNS provider, add the records the card shows:

   | Record | Name | Value | What it does |
   |---|---|---|---|
   | `CNAME` | `help.example.com` | the target the card shows, such as `hc-5f0c2a9e41b7d36c8a0e2f19.colliedesk.com` on Colliedesk Cloud | Sends visitors to the help center and proves the domain is yours |
   | `TXT` | `_help-center-verify.help.example.com` | the 32-character token the card shows | Proves the domain is yours |

   The `CNAME` target and the token belong to this domain setting: they are made when you set the
   name, never change while it is set, and are not used again after you remove it. Changing the
   workspace address name does not change them. Point the `CNAME` at the target the card shows, not at
   your help center's own address (`acme.colliedesk.com`): that one does not prove the domain is yours.

   On Colliedesk Cloud the `CNAME` alone is enough. Add the `TXT` record as well when your DNS
   provider cannot point this name with a `CNAME`, or flattens it into `A` records (for example a
   proxied record on Cloudflare). On a server without help center host names, the first record points
   at the server's own address and only sends visitors there; the `TXT` record is then required.
3. Press **Check now**. When DNS shows a record and the address opens with the help center, the state
   becomes *the help center is served on help.example.com*. When the address opens with something else,
   the state says what visitors see there instead (see below). Otherwise the card says what it found
   under **Last check**. The result of the check is brought into view, right under the state; if the
   check itself fails (for example after 10 checks in an hour), the reason shows under the button.
   DNS changes can take a few minutes. You can also just wait: the first visitor after the change
   makes the server check again, and the domain goes live at that moment.

The certificate (`https://`) is issued automatically the first time someone opens the address.

**Does the address really open?** When a check finds the records and the help center serves on the
domain, the server then opens the address once, as a visitor would. That first visit also gets the
certificate issued, so your first real visitor does not wait. The state and the line under it show
the result. When the address does not open with the help center, the state no longer says *served on*:
it says what a visitor sees there, for example *https://help.example.com answers, but not with this help
center.*, and the line under it repeats that and says what to do:

- *… is verified. The help center serves there once you turn it on.* The help center is off.
- *HTTPS works: https://help.example.com opens this help center.* Everything is in place.
- *… has no valid certificate yet …*: the certificate is not issued yet. Press **Check now** again in a
  minute. If it still fails on a server you run yourself, its reverse proxy cannot get a certificate
  for the name.
- *… answers, but not with this help center …*: another server answers on the name, for example an
  old DNS record or a proxy such as a CDN in front of it. Point the name at Colliedesk only.
- *… did not answer in time* or *… could not be reached*: check that the name points at Colliedesk
  and press **Check now** again.

The daily check opens the address too and updates the line. A server without TLS opens it over
`http://`, and the line does not mention HTTPS. During the trial the address is not opened, since the
help center does not serve there yet.

#### Moving from Freshdesk

**Verify by TXT first, then change the CNAME.** The card says this under **Moving from Freshdesk?**;
its ⓘ gives the short version and links here. Add only the `TXT` record and
press **Check now**. The domain is then verified while your visitors still reach Freshdesk. Until you
change the `CNAME`, the state says *… answers, but not with this help center*: that is expected, since
the address still opens Freshdesk. Change the `CNAME` afterwards, to the target the card shows, and
press **Check now** again: the state becomes *served on*. The domain is already verified, so the first
visit after the switch gets its certificate at once and does not wait for a DNS check. If you change the
`CNAME` first, the first visitor makes the server check DNS and ask for the certificate, which takes
longer. The old `*.freshdesk.com` addresses are covered in
[Import from Freshdesk](import-freshdesk.md#old-freshdesk-com-addresses).

#### Plans, limits and removal

**Colliedesk Cloud:** a custom domain comes with every paid plan, one per workspace. During the trial
you can set and verify it, to prepare the move, but the help center serves on it only once the
workspace is paid: trial pages are hidden from search engines, and serving them on your domain would
cost it its place in search results. Until then the card says *verified*, the help center stays on
its own address, and no certificate is issued for the domain. Within a minute of paying, the domain
serves the help center and the other addresses move there. A workspace whose trial ended unpaid
serves on no address. A server you run yourself has no plans: every workspace serves on its domain.

While the domain is active, the help center answers only help center pages on it: the app, the API
and MCP stay on the Colliedesk address. Every address Colliedesk gives out uses the domain: the link
in Settings, the address of each article in the reply box and in the API, and the page's canonical
link. The server checks the records again every day. If they are gone, the card warns under **Last
check** and says by when they must be back: the help center keeps serving on the domain for 7 days
without them. After 7 days the domain goes back to *waiting for its DNS records*, the card says why,
and the help center's other addresses serve it again. Put the records back and press **Check now**
to serve on the domain again.

- **Another workspace's help center serves on this host name:** you can still set it. It waits until
  your records prove it and the other workspace's no longer do; **Check now** then moves the domain to
  your help center at once. While the other workspace's records still prove it (for example its `TXT`
  record is still there), **Check now** says the name is taken. In the same way, if another workspace
  proves your domain while your records are gone, the domain moves there, and your card says so.
- **Check now** can run 10 times an hour per workspace (people and AI agents together); the server
  asks DNS each time, and opens the address only after DNS proves the domain is yours.
- **Refused names:** an IP address, a single word such as `help`, more than 253 characters, the
  Colliedesk address itself, and names below it. A name with accents, such as `hilfe.bücher.de`, is
  stored in its ASCII form (`hilfe.xn--bcher-kva.de`), which is the form DNS uses.
- **Remove domain** asks first. The help center then stops answering on the domain with the next
  page, and its other addresses serve it again. Setting the same name again needs a new check, with a
  new `CNAME` target and `TXT` token.
- **Who sees the token:** every agent, and every AI agent token including `read`. The token is not a
  password: once you add the `TXT` record, anyone can read it in public DNS. It only proves the domain
  for this domain setting, and it never leaves Colliedesk in an export.

### What visitors see

- Only published articles outside the trash that are for [everyone](#visibility). Drafts, the trash,
  articles for help chat or agents only, and collections with nothing of these in or below them never
  appear: not in a page, a count, a search or an address.
- The header of every page links **Home** and **Solutions**, like the tabs of a Freshdesk portal, and
  marks the one the reader is in: Home on the home page, Solutions on the Solutions page and on every
  collection and article. The words are in the page's language, or the
  [labels](#home-and-solutions-labels) set in Brand on the primary language's pages. **Solutions** (`/c/`) lists every
  collection, the ones inside another set in under it, each with its first 50 articles and a link to
  the rest. On a phone both links stay in the header row; with labels of your own, they get a row of
  their own under the title and search.
- The home page lists the top-level collections, each with its first articles and the collections
  inside it. A collection page lists those collections, each with its first articles, and its own
  articles in their [order](#order), 50 a page. An article page lists the other articles of its
  collection beside the text, and its headings under [On this page](#on-this-page).
- **Related articles** below an article's text lists up to five other articles: first those whose
  title and text share the most uncommon words with it, from any collection, then the rest of its
  collection in its [order](#order). An article with no close article and alone in its collection has
  no list. In a [language](#languages), it lists only articles published in that language. The list
  is plain links and follows every change to the knowledge base at once.
- **Search** works like the search in the editor: whole words and the start of words in titles and
  text, and any part of a title. It shows the best 25 matches, with the words that matched marked
  (highlighted) in each title and first line.
- **Search as you type.** After two characters and a short pause, the search box on every page that has
  one (the big one on the home and search pages, the small one in the header) lists up to 8 articles
  under it: the title, the collection and the first line of each. They are the first 8 of what
  pressing Search shows for the same words, in the same language, never an article the results page
  would not show. **Down** and **Up** move through the list, **Enter** opens the chosen article, **Esc**
  closes the list; **Enter** with nothing chosen opens the results page, as before. A screen reader
  hears "8 results are available". Without scripts (or when the browser blocks them) the search box
  works as it always did. The list asks for at most 120 lists a minute from one address; past that it
  closes and the form still works.
- A search that finds nothing shows **Can’t find it?** with **Contact us** (in the page's language),
  your **Contact link** from the [brand](#brand). A `mailto:` link opens an email whose subject holds the
  words searched for ("Can’t find: refund order"); another link opens as it is. With no contact link
  written, it is your support address (see [brand](#brand)); with none, or with **Show a contact link**
  off, there is no block. The footer of every page, a missing one included, has the contact link too.
  A kept search's link goes through the help center (`/search/contact`, not indexed) so the press counts
  on [Searches](#searches), then on to the same address.
- Search also finds words in the text of an article's [files](#attach-files) (PDF, TXT, CSV).
- Files listed under an article are offered for download below its text, while a published article lists them.
- Images you added to an article are shown while a published article uses them. An image from
  another site is shown as a link to it: the help center loads nothing from other sites.
- Raw HTML in the text is not shown, except [YouTube and Vimeo videos](#videos) and the
  [formatting tags](#formatting), and links work only
  for `http`, `https`, `mailto` and `tel`. A video's site sees the reader's address when the video
  loads, as with any embedded video.
- Every article ends with **Was this article helpful?** and **Yes** / **No**, with the count so far
  ("12 out of 15 found this helpful", votes imported from Freshdesk included). After **No** the reader
  can say **What was missing?** in one line. Both are plain forms that work without script. The words
  are in the article's language (English for a language without them). See [Readers' votes](#votes-from-readers).
- After the vote, **Still need help?** lists the ways to reach you that you set up, as plain links:
  **Ask AI** while the [AI chat](ai-chat.md) is on, your **Contact link** and your **Phone number**
  from the [brand](#brand). An article with none of them has no block. **Ask AI** opens the chat page
  about the article (`/chat?article=12`): it shows "Asking about" with the article's title, which the
  reader can remove, and **Talk to a person** from there starts the message with the article's title
  and address. A `mailto:` contact link opens an email whose subject is "Question about: <title>" and
  whose text starts with the article's address (a link that already has its own `?subject=` is left as
  you wrote it). A request that starts from either one is counted for the article in
  [Reports](results.md#help-center) (**Led to requests**). Another contact link opens as it is. An article that is not published or is
  [kept away from AI](#keep-an-article-away-from-ai) is never named in the chat.
- **Print** under an article's title opens its print page, at the article's address followed by
  `/print` (`/a/12-reset-your-password/print`): the title, the date and the text, without the header,
  the side list, the footer, the vote or the chat, so the reader prints it or saves it as a PDF with
  the browser's own print command. **Back to the article** returns to it; neither link is printed.
  Search engines do not index the print page and the sitemap leaves it out.

Every page carries structured data for search engines (schema.org JSON-LD, which runs nothing): a
breadcrumb trail, and on an article page an `Article` with its title, description and dates. An article
written as a list of questions also carries a `FAQPage`: it has at least two headings of its highest
level, every one of them ends with `?`, and each is followed by its answer before the next one. Text
before the first question is an introduction and is left out.

Pages have no cookies and no tracking, and every page works without scripts. Pages with a search box
load one small script of the help center's own, which lists articles as a visitor types (see
[what visitors see](#what-visitors-see)); no other script runs, and the browser is allowed that one by its address
only. A reader who votes gets one cookie of the help center's own (`cd_reader`, kept a year, never read
by script), so a second vote changes the first; with the [help chat](help-chat.md) on, article pages
and the chat page also load the chat's one script from the help center itself, and the chat keeps one
cookie once a customer asks. A
teammate who opens the help center from Colliedesk gets one more, `cd_team`, so their own
visits are not counted (see [Views and replies](#views-and-replies)).
The server counts the [views](#views-and-replies) of each article without a script or a cookie, and
stores only the number per article, language and day.
Pages follow the visitor's light or dark setting, and
fit a phone. The page labels (Search, Home and so on) are in English; the help center's language
marks your articles' language for browsers and search engines.

With a [brand](#brand):

- The header shows the **logo** in place of the title, at most 40 pixels tall, with the logo's text
  for screen readers. The **favicon** is the browser tab's icon and the icon of a page saved to a phone's home screen;
  without one both are blank. A logo or favicon in the media
  library's trash is not shown; restoring it brings it back.
- The **website link** is in the header, named by its host (`acme.example`).
- The footer shows the **contact**: the email address of a `mailto:` contact, **Contact us** for an
  `https` one, and the **phone number** as a link that calls it.
- The **colors** and **fonts** replace the default ones. Any color set makes the pages light only,
  whatever the visitor's setting. Links, the hover color and the keyboard focus outline in the
  header and footer switch to the header text (or footer text) color where the link or primary
  color would not read on them.
- **Sans** text comes from the visitor's device, so it looks a little different on each system. **Serif**
  headings are the help center's own font (see [Fonts](#brand)); the page loads no font from another site.
- **Custom CSS** applies after the colors and fonts. Custom CSS alone keeps the visitor's light or
  dark setting.

### Search engines and AI assistants

Each help center is its own site for search engines, on the address it serves (its host, its custom
domain, or `/help/<slug>` on a server without a help center domain). Everything below names only that
address, never the app's address or another workspace's:

- Every page has a canonical link, `og:url` and an `hreflang` link for the help center's language
  (and `x-default`); a page that exists in other languages links each of them (`hreflang`), and
  `x-default` is the primary language's. Every other address of a page, such as a trailing slash, `?page=1`, a tracking
  query (`?utm_source=…`), an old article slug or the slug host after a custom domain is active,
  answers **301** to the canonical address, so search engines never see the same page twice.
- `robots.txt` (on a host of its own) allows crawlers and names the sitemap.
- `sitemap.xml` lists the home page, every collection that shows something and every published
  article with the date it last changed; with other languages shown, also each of their pages, every
  page with its versions in the other languages.
- `llms.txt` lists the published articles by collection, for AI assistants, each with a link to its
  Markdown and its files.
- Every article's address followed by `.md` (`/a/12-reset-your-password.md`) is the article as
  Markdown, with its images and its files on the help center's address.

During a Colliedesk Cloud **trial**, `robots.txt` asks every crawler to stay away, and `sitemap.xml`
and `llms.txt` list nothing. A paid plan lifts this at once.

#### Search Console and Bing Webmaster Tools

You can verify the help center's address in Google Search Console and Bing Webmaster Tools yourself.
Both tools offer a verification by HTML tag. Copy only the `content` value of the tag:

- Google: the tag is `<meta name="google-site-verification" content="…">`.
- Bing: the tag is `<meta name="msvalidate.01" content="…">`.

Open **Knowledge base → Settings → Search Console**, paste each value into its field and press **Save**.
The help center then puts the tag in the head of every page of this workspace, on its own address
(its host or its custom domain). The app and every other workspace's help center never carry it.
Then press **Verify** in Search Console or Bing.

- Paste the value, not the whole tag. A value that is not 16 to 100 letters, digits, `-` or `_`
  is refused and nothing is saved.
- To remove a token, clear its field and save. A token you do not touch stays as it is.
- Saving changes the public help center, so it needs `help_center:update` and
  `kb_articles:publish`, for a person and an AI agent token alike; without either it is refused.
- The tokens are in the [export](export.md) (`help-center.ndjson`), so a move away keeps them.

### Analytics

The help center can send its page views to your own Google Analytics 4 property or Plausible site.
The Colliedesk server sends them itself, after it served the page. The pages get no script, no
cookie and no change to their Content-Security-Policy (the analytics adds nothing; the search box's own script is
the one described under [what visitors see](#what-visitors-see)), and a reader never waits for the service.

What is sent, for each page a reader opens (the home page, a collection, an article, a search):

- **GA4** gets a `page_view` with the page address, its title, the referrer, the language and, on a
  search page, the search words (`search_term`). Its visitor id is a hash of your workspace, the
  reader's address and browser under a key that lives only in the server's memory and changes every
  UTC day, so the same reader has another id in another workspace and on the next day. GA4 counts all
  of one reader's page views of a UTC day as one session. GA4 never gets the reader's address or
  browser.
- **Plausible** gets a `pageview` with the page address and the referrer, and the reader's address
  and browser in the request headers. Plausible turns them into its own daily visitor id and does not
  keep them.

Bots, crawlers, link previews, prefetches, `HEAD` requests, the theme preview, a team member signed
in on the same address and one who opened a custom domain from Colliedesk send nothing. These are the visits that the article
[views](#views-and-replies) leave out too.

Whether your readers must consent first is for your team to judge. Colliedesk does not ask them.

To turn it on:

1. Open **Knowledge base → Settings → Analytics** and choose **Google Analytics 4** or **Plausible**.
2. For GA4, paste the **Measurement ID** of the web stream (`G-` and 4 to 16 letters or digits, in GA4
   Admin → Data streams) and an **API secret** (Admin → Data streams → the stream → Measurement
   Protocol API secrets → Create; copy its secret value).
3. For Plausible, type the **Site domain** exactly as Plausible names the site (`help.example.com`).
   Leave **Plausible address** empty for `https://plausible.io`, or type the `https` address of your
   own Plausible server.
4. Select **Send page views** and press **Save analytics**.
5. Press **Send a test event**. It sends one page view of `/colliedesk-analytics-test` from your
   browser now and shows what the service answered. GA4 checks the event first and names a wrong
   measurement ID, but it never checks the API secret: look for the page view in GA4 Reports →
   Realtime. Plausible says only whether its bot filter dropped the event.

The status line says **Last page view accepted 12:04** or the last error with its time, such as GA4
refusing the request. A failed send is tried again after 10 and 30 seconds; each try waits at most
5 seconds for the service. After 5 failed sends in a row, the server sends nothing for your help
center for 5 minutes, and the status shows the last error; saving the settings ends the pause.
Saving the settings clears the status. If the server can no longer open the saved API secret (its key
was removed), the status and the test say so: enter the secret again and save.

- The API secret is write-only: nobody reads it back, not the app, the API, MCP or the export. It is
  stored sealed (a self-hosted server needs `MAILBOX_TOKEN_KEYS`, see
  [environment variables](../self-host/environment-variables.md); without that key a secret is
  refused and nothing is saved). Leave the field empty to keep the saved secret.
- To stop sending, clear **Send page views** and save. **Remove secret** deletes the saved API secret
  and stops sending to GA4 (through the API or `colliedesk_help_center_analytics_set`, save
  `"ga4_api_secret": ""`). Once the save answers, page views waiting to be sent or tried again with the
  old settings are dropped; only a send already on its way can still arrive.
- A Plausible on a private, loopback or link-local address, or on plain `http`, is refused and
  nothing is saved; a public name that resolves to a private address is refused when the server sends.
- Reading the settings needs `help_center:read`; saving and sending a test need `help_center:update`,
  for a person and an AI agent token alike.
- The settings (without the secret) are in the [export](export.md) (`help-center.ndjson`, `analytics`).

### Limits

- One visitor address can load 600 pages, run 30 searches and vote 20 times a minute; past that the
  page asks to wait a minute.
- During a Colliedesk Cloud **trial**, pages ask search engines not to index them. A paid plan lifts
  this.
- A **locked** workspace (trial over, nothing paid) has no help center: its addresses answer
  like those of a help center that is off (next point). Paying brings it back at once.
- An address that is no open help center (unknown, off, locked or mistyped) gets one `404` page, the
  same for every cause, so it tells a stranger nothing the address does not: "This help center is not
  published, or the page does not exist", and that an admin can check it in **Knowledge base →
  Settings**.
- Browsers may keep a page but check with the server before showing it again, so an article you
  unpublish disappears on the next visit.

## Link an article in a reply

Point a customer to an article from the reply box of a conversation:

1. Select **Articles** under the message box (or move to it with `Tab` and press `Enter`).
2. Before you type, the published articles are listed in the help center's [order](#order),
   collection by collection. Type to search them. The search is the one of the knowledge base page: whole
   words and the start of words in titles and text, and any part of a title. Accents count, so
   `mat` does not find `mật`.
3. Press the arrow keys to move, then `Enter` (or click) to insert. `Esc` closes the list and puts
   you back in the box.

The article goes in where the cursor is, as its title on one line and its
[address](#its-address) on the next, each on a line of its own. Mail goes out as plain text, so
the customer sees exactly these two lines, and their mail app makes the address a link. You can
edit both before you send. `Ctrl+Z` (`Cmd+Z`) takes the link back out.

An article that is not for [everyone](#visibility) has no public page to link. The list marks it
**Help chat only** or **Agents only**, and choosing it inserts its published text instead of a link.

The link is the article's address on the help center the conversation came in through (the inbox shows
it as "via Hardware"), or on your primary help center when it came in through none, such as an email.
When that help center does not show the article, or is off, the list says so and choosing the article
inserts its text. An article for **Signed-in customers** goes in as a link the customer opens after
signing in, while that help center shows it and takes [Customer requests](help-center-requests.md);
otherwise it goes in as its text. If that help center was deleted, the link uses the primary.

The list shows only published articles. For a conversation of your primary help center it does so only
while that help center is on: while it is off none of its articles has a public page, so the list says so instead. An admin gets **Open help center
settings**, which opens Knowledge base → Settings in a new tab, so your draft stays; an agent asks an admin. The list
asks again each time it opens, so an article published or a help center turned on a moment ago
shows up.

An address you sent keeps working when the article's address name changes, but not when the
**workspace address name** changes (see [Its address](#its-address)), when the article is
unpublished or deleted, or while the help center is off.

## Limits

- 2,000 articles per workspace, counting the trash, and 1,000 collections.
- 200 [templates](#templates) per workspace, counting the trash; 100,000 characters per template text.
- 100,000 characters per article text, 300 per title; never cut.
- Images: PNG, JPEG, GIF and WebP, 5 MB each, at most 8,192 pixels on a side and 40 megapixels.
- 10,000 images and videos in the media library per workspace, counting its trash; videos up to
  200 MiB and 8,192 pixels on a side, three uploads in progress at a time.
- Files: 25 MiB each and 100 MiB per article or translation, at most 50 under one; the text read for
  search stops at 200 KiB.
- Collections go six levels deep.
- Search does not find a part in the middle of a word, nor words in text written without spaces.
- 40 languages besides the primary one; one translation per article and language.

## For developers and AI agents

An AI agent connected through [MCP](mcp.md), or the API with an agent token, can do what a person does
in the knowledge base. Each action needs its permission and happens at once; the version names the
token. Without the permission the call is refused and names what is missing
([Roles and permissions](roles-and-permissions.md)).

| To | Needs |
|---|---|
| Read, search, history, trash, templates | `kb_articles:read`, `kb_media:read`, `help_center:read` |
| Write a draft, save or discard unpublished changes, restore a version | `kb_articles:create`, `kb_articles:update` |
| Order collections and articles, name a collection in another language | `kb_articles:update` and `kb_articles:publish` |
| Add, edit, delete and restore templates | `kb_articles:update` |
| Delete and restore from the trash | `kb_articles:delete` (and `kb_articles:publish` for a collection) |
| Anything that changes the public help center (publish, publish changes, unpublish or trash a published article, a published collection) | `kb_articles:publish` as well |
| Send a text for review, withdraw your own review | `kb_articles:update` |
| Approve, request changes, withdraw anyone's review, set whether publishing needs approval | `kb_articles:publish` |
| Upload, name, replace, trash images, videos and files | `kb_media:create`, `kb_media:update`, `kb_media:delete` |
| Set the files listed under an article or translation | `kb_articles:update` (and `kb_articles:publish` for a published translation) |
| Turn the help center on or off, add or order its languages | `help_center:update` |
| Show or hide a language | `help_center:update` and `kb_articles:publish` |
| Set its theme, search console tokens and custom domain | `help_center:update` and `kb_articles:publish` |
| List the help centers | `help_center:read` |
| Add a help center, rename it, change its handle, title or language, delete it | `help_center:update` (and `kb_articles:publish` to turn one on or off, or to delete one on a custom domain) |
| Choose the help centers a collection is shown on | `kb_articles:publish` as well |

Articles and collections:

- Mail to the knowledge base address (`kb_address` from `colliedesk_email_channel_get` or
  `GET /api/v1/channels/email`) becomes a draft article; see
  [Save a mail as a draft article](#save-a-mail-as-a-draft-article). An agent can also write the draft
  itself with `colliedesk_kb_article_create`.
- Search and read articles with `colliedesk_kb_articles_search` and `colliedesk_kb_article_get`. Agents
  also write, publish, delete and restore articles, manage collections, and upload and read images.
- Order: `colliedesk_kb_order_set` or `PUT /api/v1/kb/order` puts collections and articles in
  [order](#order). With `parent_id` null and a `help_center_id`, it sets the order of that help
  center's home page, listing the top-level collections shown on it; the other help centers keep
  theirs. `colliedesk_kb_collections_list` or `GET /api/v1/kb/collections` with that
  `help_center_id` reads them in that home order: send those ids, reordered, as `collection_ids`.
- [Several help centers](#several-help-centers): `colliedesk_help_centers_list`
  (`GET /api/v1/help-centers`) lists them with their ids, names, handles and addresses, and `limit`.
  `colliedesk_help_center_create` (`POST /api/v1/help-centers`) adds one.
  `PATCH /api/v1/help-centers/{id}`, or `colliedesk_help_center_update` with its `help_center_id`,
  renames one, changes its handle, or turns it on or off. `DELETE /api/v1/help-centers/{id}`
  (`colliedesk_help_center_delete`) deletes one. The help center
  tools and routes (`colliedesk_help_center_get`, `colliedesk_help_center_update`, theme, domain,
  languages, search console, analytics) take an optional `help_center_id`; without it they act on the
  primary. An id of another workspace, or of a deleted help center, answers 404.
  `help_center_ids` on `colliedesk_kb_collection_create` and `colliedesk_kb_collection_update`
  (`POST` and `PATCH /api/v1/kb/collections`) chooses where a top-level collection is shown; a
  collection inside another answers with its top-level collection's.
- Article order: `article_order` (`manual`, `title`, `newest` or `updated`) on
  `colliedesk_kb_collection_update` or `PATCH /api/v1/kb/collections/{id}` sets a collection's
  [article order](#article-order).
- Many articles at once: `colliedesk_kb_articles_bulk` or `POST /api/v1/kb/articles/bulk` applies one
  [bulk action](#change-many-articles-at-once) to up to 500 articles, by `ids` or by the list's
  `filter`, and answers each article with `done`, `unchanged` or `refused` and the reason. Its
  `operation.id` goes to `colliedesk_kb_articles_bulk_undo` or
  `POST /api/v1/kb/bulk-operations/{id}/undo` within 10 minutes. `colliedesk_kb_articles_publish` stays
  for publishing by ids, and `colliedesk_kb_article_trash` deletes or restores one article.
- Several collections: `collection_ids` (the home first) on `colliedesk_kb_article_create` and
  `colliedesk_kb_article_update` lists an article in several collections. Every article answer carries
  `collection_ids`.
- Search title and meta description: `seo_title` and `seo_description` on `POST` and
  `PATCH /api/v1/kb/articles`, and on `colliedesk_kb_article_create` and `colliedesk_kb_article_update`.
- [Who can see it](#visibility): `visibility` (`everyone`, `signed_in`, `help_chat` or `agents`) on
  `colliedesk_kb_article_create`, `colliedesk_kb_article_update`, `colliedesk_kb_collection_create` and
  `colliedesk_kb_collection_update`, and on `POST` and `PATCH` of `/api/v1/kb/articles` and
  `/api/v1/kb/collections`. Every answer carries `visibility` and `effective_visibility` (the most
  restrictive of the article and its collections) and `visibility_warning` (why nobody can read it yet,
or null). `visibility=` on `colliedesk_kb_articles_search` and
  `GET /api/v1/kb/articles` keeps the articles with that effective visibility. A raise that would publish
  unreviewed text is refused with `approval_required` and the article ids.
- Keep an article away from AI: `colliedesk_kb_article_ai_exclusion` with `action` `exclude` or
  `include`, with `kb_articles:update`.
- Unpublished changes: `colliedesk_kb_article_update` (or `PATCH /api/v1/kb/articles/{id}`) on a
  published article saves them, with `kb_articles:update`. `colliedesk_kb_article_get` answers the
  published article with its `draft`; `has_draft` marks it in every list, and `has_draft=true` on
  `GET /api/v1/kb/articles` keeps only those. `GET /api/v1/kb/articles/{id}?version=draft` answers the
  unpublished changes as one article. `colliedesk_kb_article_draft_publish`
  (`POST /api/v1/kb/articles/{id}/draft/publish`, with `kb_articles:publish`) puts them live and
  `colliedesk_kb_article_draft_discard` (`DELETE /api/v1/kb/articles/{id}/draft`) drops them. Both take
  the article's `updated_at` as you read it: saving the unpublished changes moves it, so changes saved
  after you read them are never published or dropped unseen.
- Autosave: `PATCH /api/v1/kb/articles/{id}` with `autosave: true` takes only `title` and `body_md` and
  adds no version. On a draft article it changes the article; on a published one it adds to the
  unpublished changes. Every `PATCH` sends the `updated_at` it started from; a newer copy on the server
  refuses it with 409 `changed_elsewhere`. An agent saves with `colliedesk_kb_article_update` as before,
  which adds a version. `PATCH /api/v1/kb/articles/{id}/translations/{locale}` takes `autosave: true`
  the same way.
- Formatting: `body_md` may hold the [formatting tags](#formatting). Saving writes each one in its one
  spelling, so the `body_md` an answer carries can differ from what was sent in those tags only.
- [Editor](#visual-or-markdown): `editor` on `colliedesk_my_kb_settings_set` (`PUT /api/v1/agents/me/kb-editor`,
  with `profile:update`) sets `visual` or `markdown` for the person the token belongs to and answers the
  editor set; `kb_editor` in `GET /api/v1/auth/me` reads it. Its `columns` set the article list's columns.
- [Readers' votes](#votes-from-readers): `colliedesk_kb_article_votes_get` or
  `GET /api/v1/kb/articles/{id}/votes` reads the count, each vote with its line, and the earlier counts
  (`kb_articles:read`). `colliedesk_kb_article_votes_reset` or `POST /api/v1/kb/articles/{id}/votes/reset`
  resets them (`kb_articles:update`); a repeat of the same press, or a reset with nothing counted, stores
  no second reset. The reset names the token that made it.
- [Views and replies](#views-and-replies): `colliedesk_kb_article_stats` or
  `GET /api/v1/kb/articles/{id}/stats` (`kb_articles:read`) answers the views per day and the replies
  that used the article, with their conversation's number and subject. Without `from` and `to` it is the
  last 30 days; with them, the days from `from` up to (not including) `to`, at most 366.
  `colliedesk_kb_article_get` carries `views_30d` and `uses_30d`.
- Link an article in a reply: an agent links an article the same way a person does, the title and the
  address on two lines. The address is `link.url` of a search with `status` published and
  `link_help_center_id`, the help center of the conversation (`primary` when it has none); also in the API.
  When it is empty, `link.reason` says why, and the reply takes the article's text. `url`, on every
  article an agent reads or finds, is the address on the primary help center.

[Review before publishing](#review-before-publishing):

- `colliedesk_kb_article_send_for_review` (`POST /api/v1/kb/articles/{id}/reviews`, or
  `/translations/{locale}/reviews` for a translation) sends the text to `reviewer_ids` with a `note`; it can
  save the title, text and search fields with the article's `updated_at` in the same call. Reviewers come
  from `colliedesk_agents_list` (`GET /api/v1/agents`): those who may publish.
- `colliedesk_kb_reviews_list` (`GET /api/v1/kb/reviews`, `state=open&reviewer=me` for what waits for
  you; or per article and translation) and `colliedesk_kb_review_get` (`GET /api/v1/kb/reviews/{id}`, with
  the live text and the line diff) read them with `kb_articles:read`.
- `colliedesk_kb_review_decide` with `action` `approve` (`POST /api/v1/kb/reviews/{id}/approve`, or
  `POST /api/v1/kb/reviews/approve` for several) or `request_changes`
  (`POST /api/v1/kb/reviews/{id}/request-changes`, a `note` is required) needs `kb_articles:publish`. `colliedesk_kb_review_withdraw`
  (`POST /api/v1/kb/reviews/{id}/withdraw`) needs `kb_articles:update`.
- `colliedesk_kb_articles_publish` (`POST /api/v1/kb/articles/publish`) publishes up to 50 articles and
  answers each one on its own. `colliedesk_kb_articles_search` takes `state` `in_review` or `approved`.
- `require_approval` on `colliedesk_help_center_update` (`PUT /api/v1/help-center`, true or false) and on
  `colliedesk_kb_collection_update` (`inherit`, `on` or `off`) needs `kb_articles:publish`.
- A review id of another workspace is 404.

[Templates](#templates):

- `colliedesk_kb_templates_list` (`GET /api/v1/kb/templates`; `trash` true, or
  `GET /api/v1/kb/templates/trash`, for the trash) and `colliedesk_kb_template_get` read them with
  `kb_articles:read`. `colliedesk_kb_template_save` (adds one without `template_id`, changes one with it),
  `colliedesk_kb_template_trash` (`action` `delete` or `restore`), `colliedesk_kb_template_history` and
  `colliedesk_kb_template_version_restore` (`POST`, `PATCH` and `DELETE /api/v1/kb/templates/{id}`,
  `/{id}/restore`, `/{id}/versions`, `/{id}/versions/{version}/restore`) need `kb_articles:update`.
- `template_id` on `colliedesk_kb_article_create` (or `POST /api/v1/kb/articles`) starts an article
  from a template instead of `body` (`body_md` in the API); with neither, it starts from its collection's default template.
  A template in the trash is refused with 409 `template_in_trash`.
- `default_template_id` on `colliedesk_kb_collection_create` and `colliedesk_kb_collection_update` (and
  their routes) sets a collection's default template; null clears it.
- Writing an article from a template takes two calls: list the templates, create the article.

Images and videos:

- An image in the text is `![name](/api/v1/kb/images/…)`. A video of the media library is
  `<video controls preload="metadata" src="/api/v1/kb/media/<id>"></video>`.
- An image at a public web address: `colliedesk_kb_image_import` (`POST /api/v1/kb/images/import`, with
  `kb_media:create`) downloads it into the media library and answers its link. Private, loopback and
  internal addresses are refused with 403 `address_refused`.
- Media library: `colliedesk_kb_media_list` and `colliedesk_kb_media_get` show which images no article
  uses and which have no alt text. `colliedesk_kb_media_update` names, describes or keeps them.
  `colliedesk_kb_media_trash` (`action` `delete` or `restore`) moves them to the trash or back, `trash`
  true on `colliedesk_kb_media_list` lists the trash, and
  `colliedesk_kb_media_replace` replaces one in every article, with the `kb_media:*` permissions above.
  Deleting forever (`colliedesk_kb_media_purge`) needs `kb_media:purge`.
- Files: `colliedesk_kb_file_upload` stores a file of up to 5 MiB; a larger one (up to 25 MiB) goes up
  in parts with `colliedesk_kb_video_upload_start` and `kind` `file` (`POST /api/v1/kb/media-uploads`
  with `kind=file`). `colliedesk_kb_article_attachments_set` (`PUT /api/v1/kb/articles/{id}/attachments`,
  or `…/translations/{locale}/attachments` with `locale`) sets the list in order; `[]` empties it.
  `colliedesk_kb_media_list` with `kind` `file` lists files with the articles that list them, and
  `colliedesk_kb_media_replace` replaces one in place with a file no article lists yet.
- Videos: an agent uploads a video in parts (`colliedesk_kb_video_upload_start`, `_part`, `_complete`)
  and sets its poster (`colliedesk_kb_video_poster_set`) with `kb_media:create` and `kb_media:update`.

Translations:

- An agent translates with the same permissions as articles. `colliedesk_help_center_languages_get`
  names the languages and what is missing or outdated in each. `colliedesk_kb_translations_list` lists
  those articles. `colliedesk_kb_translation_get` reads a translation and its original in one call.
- `colliedesk_kb_translation_create` and `colliedesk_kb_translation_update` write one (`outdated` false
  marks it up to date in the same call). `_delete`, `_undelete`, `_history`, `_version_restore` and
  `colliedesk_kb_collection_translation_set` / `_delete` do the rest.
- `colliedesk_help_center_languages_set` adds, orders, shows and hides languages (`help_center:update`,
  and `kb_articles:publish` to show or hide one).
- Translating one missing article takes three calls: list, read the article, create.
- A published translation: `colliedesk_kb_translation_update` saves unpublished changes;
  `colliedesk_kb_translation_get` answers them in `draft` (`has_draft` marks them in every list).
  `colliedesk_kb_article_draft_publish` and `colliedesk_kb_article_draft_discard` with `locale`
  (`POST /api/v1/kb/articles/{id}/translations/{locale}/draft/publish`, with `kb_articles:publish`, and
  `DELETE /api/v1/kb/articles/{id}/translations/{locale}/draft`) publish or drop them, with the
  translation's `updated_at` as you read it. Changing a published translation takes two calls: update,
  publish.

Help center:

- Its address: `GET /api/v1/help-center` and `colliedesk_help_center_get` give it in `url`.
- Brand: `PUT /api/v1/help-center/theme` or `colliedesk_help_center_theme_update` saves it;
  `colliedesk_help_center_theme_get` reads it. A field left out of a save goes back to its default, so
  send the whole brand; `home_label` and `solutions_label` are the exception: left out, each keeps what
  is saved, and `null` or `""` goes back to the translated word, which `tab_defaults` gives. Every save
  changes `content_version`.
- Article counts: `show_article_counts` on the theme (`?help_center_id=` for another help center).
  Left out of a save, it keeps what is saved; `true` turns it on, `null` or `false` off. A save of the
  value already in effect changes nothing, so sending back `false` for a help center that never set it
  still lets a Freshdesk import turn it on.
- Fonts: besides `system-sans` and `classic-serif`, the API takes `humanist-sans`, `geometric-sans`,
  `transitional-serif`, `rounded-sans` and `mono`.
- Contrast check: `POST /api/v1/help-center/theme/check` (`colliedesk_help_center_theme_check`) runs the
  brand's checks without saving.
- Preview: `POST /api/v1/help-center/theme/preview` gives the preview page as one HTML document.
  `colliedesk_help_center_theme_check` with `preview` (`home` or `article`) gives it to an AI agent.
- Custom CSS: a brand save must send `custom_css` (null or `""` for none). A save without it is refused
  with 422 and changes nothing, so a client that does not know the field cannot remove your CSS by
  accident.
- Search Console: `GET` and `PUT /api/v1/help-center/search-console`; AI agents use
  `colliedesk_help_center_search_console_get` and `colliedesk_help_center_search_console_update`.
- [Analytics](#analytics): `GET` and `PUT /api/v1/help-center/analytics` and
  `POST /api/v1/help-center/analytics/test`; AI agents use `colliedesk_help_center_analytics_get`,
  `_set` and `_test`. A save replaces every field; `ga4_api_secret` left out or `null` keeps the saved secret and
  `""` removes it. The answer never carries the secret, only `ga4_api_secret_set`.
- Custom domain: `colliedesk_help_center_domain_get` reads it. A token with `help_center:update` and
  `kb_articles:publish` also sets, checks and removes it (`colliedesk_help_center_domain_set`, `_check`,
  `_remove`); without either it is refused.
