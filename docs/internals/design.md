# Web app design

Decisions behind the look of `web/`. The brand is **paper, ink and the Collie orange** (ink and paper: owner
decision 19/10/2026, replacing Blue Merle; the orange: 24/10/2026; the orange as the app's brand colour:
15/11/2026, because the ink-only app read as washed out): neutral grey surfaces, ink for text, the orange
(`#c2410c`, the coat of a sable collie) for the logo, the primary action, links and the active mark, and colour
elsewhere only where it carries meaning (status, focus, private notes). Light is the default theme and
dark is an opt-in. The app and the colliedesk.com site share one set of tokens.

## Brand guideline

Chosen from 20 researched directions after measuring nine helpdesk home pages (research and evidence:
https://design.hclabs.co, owner only). The site direction is "price ledger"; the app follows the same rules.

1. **Paper and ink.** Surfaces, lines and text are neutral grey with no hue; the primary action is the Collie
   orange (`#c2410c` light, `#fb8a4a` dark, owner 15/11/2026). `web/scripts/check-contrast.test.mjs` fails when a
   grey or a text token carries a hue, or when the primary action is not the orange.
2. **One orange, and colour means something.** The orange is Colliedesk's own: the logo tile, the primary
   button, links, and the mark of the active place (the rail and settings icon, the open conversation's edge,
   the chosen status's check, an active Filter); on colliedesk.com the price (the promise). It is never a chip, badge or warning.
   One orange button in an area (a form, a card, a dialog, a page's head), so the eye finds the first thing to do.
   On colliedesk.com the orange is on the primary key, the price, the logo and the current docs page. The docs note
   and the theme toggle's on state are neutral; focus stays amber (owner 17/11/2026).
   Stylesheets reach it only through `--accent*`: `web/scripts/brand-rules.test.mjs` fails when any app file other
   than the tokens and the mark names the hex.
   Status (open blue, pending amber, resolved green, urgent red), Urgent priority (red arrow and word), focus
   (amber) and private notes (amber) keep their colours; nothing else is coloured. High is an arrow and grey
   text, never the warning orange (it sat 8° of hue from the brand and made a High ticket look like the logo).
   **Nothing is filled at rest** (owner 30/10/2026): priority, tags and status are marks and words; a fill means
   hover, selection, a menu or a private note. One exception: the trial strip is ink (`--surface-inverse` with
   `--text-inverse`, paper in dark), because as a neutral card it was lost among the others (owner 14/11/2026);
   its warning mark is `--warn` mixed 60 % with `--text-inverse` in `components.css`
   (6.5:1 light, 5.0:1 dark), not a token: `tokens.css` is also the operator console's, whose CSS budget is full. A second exception:
   the sandbox strip is ink with a diagonal hatch, and the window wears a 2 px ink frame, so nobody takes a
   sandbox for the real workspace; hatching means sandbox and nothing else. Amber means focus,
   private notes and the pending status, and nothing else: a warning uses `--warn` / `--warn-soft` (or a
   neutral card with a `--warn` icon), never the note colours; a plain notice is a neutral card. `web/scripts/brand-rules.test.mjs` checks it. In dark mode the
   logo tile keeps `#c2410c` (the mark never changes), while the price text on the site lightens to
   `#fb8a4a` so it reads on near-black (8.3:1).
3. **Serif for titles only.** IBM Plex Serif 500 (`--font-display`) sets page titles (Inbox, Settings,
   Requests, Billing, the sign-in heading and promise) and the site's h1/h2. Empty-state and section headings
   in the app are sans (`brand-rules.test.mjs` fails on a serif h2 or h3). Every control, label and
   body line stays IBM Plex Sans. Weight 600 is for the conversation title, sender names and the active tab;
   row subjects and labels are 500, values and body 400. A button is 500, or 600 where it has to stand out (the orange key, a deletion). One Plex skeleton for serif, sans and mono (owner 22/10/2026): it
   replaced Instrument Serif, whose narrow high-contrast cut spoke in a different voice from the
   Plex Sans wordmark.
4. **Rings, not borders.** Cards, the composer and our replies sit on a 1px shadow ring (`--shadow-1`,
   `--shadow-2`), so the eye reads layers by surface and ring, not by outlines. Never a border on top of a ring
   (`brand-rules.test.mjs` checks `.panel`). In dark the ring is the hairline token, so cards keep their edge.
   The inbox is one work surface: list, thread and details share one white sheet split by hairlines, on the grey
   chrome of the rail and the 40 px identity band. On colliedesk.com a pressable is a key: a face with a 1.5 px rim
   on a solid base. Static cards there keep their rings.
5. **Links are underlined** inside running text (`a:not([class])`); colour alone never marks a link. In the app they
   take the brand's text colour (`--accent-text`); on colliedesk.com they are ink; a customer's
   help center follows its own theme.
6. **One product, one look.** Product pictures on colliedesk.com are screenshots of this app; when the app
   changes, the site's screenshots are retaken.
7. **What you press is a key, the way out is words** (owner 17/11/2026 for the site, 30/12/2026 for the app). A
   button is a face with one edge on a solid base: it rises under the mouse and sinks when pressed, so it reads as
   a button without a colour. **Cancel**, **Dismiss**, **Discard** and **Spam** are plain words. A base means
   "you can press this" and nothing else wears one: not a card, a badge or a picture. The details are under Rules.

colliedesk.com is pressable as a whole, not only its buttons (owner 17/11/2026, learned from posthog.com). It sorts
every element into a key, a row, an inline link or paper. A key is a face on a solid base that lifts on hover and
sinks on press. A key whose state is on stays at press depth (a held key). Fields are slots. Depth is a solid offset;
blur is only for floating layers. Hover is instant and the press takes 100 ms. The values are in the site's README
(Design), in colliedesk/colliedesk.com.

The app takes the key for its buttons, at the site's small size (2 px at rest, 3 under the mouse, 1 pressed), because
a work screen holds many more of them. Its rows, fields and cards stay flat, and a tab keeps its own mark. The
operator console and the customer's help center do not use keys.

## Direction

- Modelled on Plain (primary) and Front (views), studied from public Mobbin screens; mechanisms
  only, no copied visuals. See "Learning from other projects" in AGENTS.md.
- White working panels on a neutral grey app background (`--surface-0`), separated by an 8 px gap
  and hairline borders, not by heavy outlines. No cream or beige, no decorative gradients, glass,
  blur or emoji. Desktop views use the full width; no narrow centred column.
- Sentence case everywhere. Plex Sans for every control and label; Plex Mono only for code, IDs,
  URLs and keycaps.
- List header (Paper "15 Inbox", I12-a..d): the place the list is in as its title (a saved view, a channel, or
  All channels) with Search and **Filter**; under it the status picker (dot, word, count; a menu of every
  status with its count) and the order in use in words; then a chip per filter. Search turns the title into
  a field that says where it searches. Filter with picks on is an accent icon with the count beside it.
- Bulk actions: a checkbox at the left of each row and a **Select all on this page** row. Once a row
  is ticked, that row becomes the action bar (`role="group"`, named "Bulk actions"), as in Gmail and
  Gorgias: count on the left, then icon controls with a tooltip and an accessible name: **Resolve**
  (the most common bulk change, one press), **Set status**, **Assign to**, **Tags**, **Clear selection**.
  With a chat conversation in the selection, a **Tell customers** checkbox stands between the count and
  the icons (DOM order = reading order), ticked for each new selection; unticked, Resolve and Set status
  are named "… quietly" and send `notify: false`. The list column has no room for all three, so the icons
  then take a second line, right-aligned. A closed menu's choices and a hidden tip take no room (`display:
  none`), so neither the bar nor the thread header is wider than its box.
  The title and filters stay visible. **Tags** is one menu, as in Linear: a check mark when every selected
  row has the tag, a dash when some do (`aria-pressed` true/mixed); a checked tag comes off, any other goes
  on. Each choice is a button in a `<details>` menu, never a `<select>`: a select fires on every arrow key
  in some browsers and one stray key would rewrite fifty conversations. Escape closes an open menu, a
  second Escape clears the selection. Success clears the selection and writes `role="status"`; failure
  writes `role="alert"` and keeps the selection. Focus follows the change: after success or Clear it goes
  to **Select all on this page** (the list pane when no rows remain); after a failure it stays on the menu used.
- Rows: subject (500) and time, then one meta line (status dot and word, priority arrow, `#tags`); the status
  (dot and word) is left out under a chosen status that already names it, and Normal priority is not shown. With a mouse,
  rows start on the column edge and the checkbox appears over the row's padding on hover or focus; its column
  opens once a row is ticked. **Select all on this page** stays, since focus returns to it after a bulk change.
  Touch keeps the column. The time is
  the time alone for today and the date otherwise; without hover (no tooltip) an earlier row shows date and
  time, a row from today still only its time. The full stamp is the tooltip and the accessible name.
- List keys, as in Gmail and Help Scout: **J** / **K** anywhere outside a text field, **Down** / **Up** while
  a row has the focus; each opens the next or previous conversation and moves the focus to its row (the
  inset amber ring). Modifier keys and dialogs keep their own meaning (`use-list-keys.ts`).
- Thread: every message on white with a 1px ring (`--surface-1`, `--shadow-1`); a private note adds a light
  amber fill and an amber ring, so the customer's words stay the loudest. "Sent" is grey text; a failure is red.
  Composer: a raised card with Reply / Private note tabs (keys **R** and **N**) and
  **Ctrl/Cmd + Enter** to send. A reply also offers **Send and resolve** (secondary button beside the
  primary **Send reply**; **Ctrl/Cmd + Shift + Enter**), as Freshdesk's "Send and set as" and Help Scout's
  status-on-send do: the status changes only after the reply was accepted. A note has none. The keycap hint sits
  in the composer head; below 75 rem the hint hides. The footer leads with **Send reply** and **Send and resolve**
  on the first row, Cc at its right end; the tools (Attach, Saved replies, Articles, Draft with AI, or **Turn on AI
  drafts** for an admin while drafts are off) say their names at every width, in a group named Writing tools, on the
  row under the send buttons until the box reaches 45 rem (a container query on `.composer-card`), then on the same
  row. The one-line box of a phone shows Send, Note and AI as words. Chosen files sit on a line above the send row.
  Send and resolve and Send reply never split across lines, as in Plain, Intercom and Front
  (`web/e2e/reply-toolbar.spec.ts`).
- Resolve toast (#269): Send and resolve, and the header's Resolve with nothing unsent in the box, open the next
  conversation of the list in place (the address is replaced, its row takes the focus); the toast names what was
  resolved, with **Undo** (**Z**). A resolve that stays (a draft not sent, the details' Status menu) offers **Next
  conversation** (**J**); the last one of a list says so. The toast sits at the foot of the list beside the list,
  and in the flow above the reply box on a phone, never over Send or the newest message. It is said from two live
  regions always in the page (`resolve-toast.tsx`, `web/e2e/send-and-next.spec.ts`).
- Knowledge base pages show their title (IBM Plex Serif, like the inbox title) at the start of the
  Articles | Media row.
- Thread header: **Resolve** (or **Reopen** once resolved or closed), a secondary button with an icon, so
  resolving never needs the details drawer.
  When the change would tell the customer in their chat (`status_notices` of the conversation), the
  visible words say so (**Resolve and tell**, named "… the customer on {channel}") and the button becomes a
  split one: an arrow menu (`ActionMenu`) with the quiet way only, hung from `.timeline-actions` so it
  never leaves a 390 px screen. No arrow when nothing would be told: only real choices are offered.
- Details · Status is an `ActionMenu` on every conversation, never a select: arrow keys on a closed select
  fire `change` per step in some browsers, each a change of the conversation (and on a chat a message to
  the customer). Where a status may tell, **Tell the customer** comes first, ticked each time it opens.
  Every Priority value has a mark before its word, on the field and in its menu: red ↑ Urgent, grey ↑ High,
  a quiet dash for Normal, ↓ Low. The mark column has no gap (Linear marks every priority); list rows still hide Normal.
- Reports: the blocks with numbers come first, at up to 1200 px. A block without a number yet (no import to compare with,
  no time logged, no rating asked for unless a setting blocks the requests, no AI draft, no backtest) is a row of one card at the end: its name, what is
  missing, its next step as a plain key. It moves to its own card with its first number (`results-page.tsx`,
  `web/e2e/results-first-numbers.spec.ts`). A share page keeps its order and 960 px: a visitor has no next step. The
  weeks of Help center carry a grey bar beside the count, never colour.
- Sign-in: a dark brand side (mascot, wordmark, one line of promise, one line of links: what general
  availability guarantees and, on Colliedesk Cloud, the status page) beside the form; on narrow screens the brand side becomes a header. The page has one h1:
  Clerk's own first-step header is hidden through its appearance config, and its card fills the panel.
- The mascot is the white collie head on the orange tile (see Logo).
- Settings (Paper "20 Settings", #528) is one page per item of its menu, each at `/settings/<page>`: Account;
  Workspace: General, Members, Channels, Response targets, AI & agents, Saved replies (Autofix while in
  preview); Data and billing: Data, Plan and billing. A page is its serif title, one line saying what it
  holds, then its sections (`SettingsFrame`, `settings-frame.tsx`). The menu lists pages, never a section of
  another page, and a page shows only when the person can see one of its sections. `/settings` opens Account;
  on a phone it is the menu itself, and each page shows **‹ Settings** (named "All settings") above its title,
  as the inbox list and a conversation take turns; a channel page's own "Back to channels" is then its one
  back link. An old `/settings#…-heading` link opens the page that holds that section (`settings-anchors.ts`).
  The help center's settings are the knowledge base's Settings tab and keep the app's sidebar.
  On a wide screen Settings takes the sidebar: **Back to app** (and Esc) at its head, the menu under it, the
  account row at its foot, and none of the app's places (`app-shell.tsx`, `back-to-app.tsx`). Traps: each
  page still draws its own menu from what its roles show, into the sidebar's slot (`SettingsMenuSlot` in
  `settings-nav.tsx`), so a page tested alone keeps its menu inline; the sidebar is the "Signed in as" region
  (the workspace name sits above the account row at its foot, as the head has no workspace row) and the top
  bar repeats nothing until the sidebar is folded or a tablet; Back to app goes to the last address outside
  `/settings` kept in `sessionStorage` with the workspace and person it was kept for (a sign-out clears it, and
  another person's is ignored), the inbox when none; Esc leaves only with focus on the page body or in the
  settings menu, looked at in the capture phase with nothing open that owns Esc (dialog, menu, account menu,
  role picker, confirm panel), because React closes those before a bubbling listener runs; folded, the sidebar
  keeps only the Back to app arrow. A test or a page that
  needs the app's places from Settings goes through Back to app first.
- A row's actions are one "⋯" button with a `role="menu"` list (`features/settings/row-menu.tsx`): the list's presence in the
  page is what keeps Esc from leaving Settings. Inside a `.data-list` row the list's own rules would clip the menu
  (`.data-list span` hides overflow) and make every `div` a grid cell, so `row-menu.css` overrides both; a new row
  that holds a menu keeps it as a direct child of the row or inside an element whose overflow is visible.
- The Saved toast of a switch pressed inside an open side sheet is drawn inside the sheet (its `[data-sheet-toast]` slot, above the
  footer, by a portal from `SettingsEditsProvider`): a sheet traps Tab and covers the page, so a toast outside it could not be
  reached with the keyboard and, on a phone, would lie over the sheet's Done button. Turning chat intake on goes through `ai-intake-consent.tsx`: the agreement is the act of turning the
  feature on (the history says who did it). The server holds a consent record only for pictures and the customer's profile
  (`ai_source_consents`), so that step never says a consent was stored.
- Setup flow (`/setup`, owner decision 30/10/2026: Linear's onboarding, adapted): one step per screen, full
  screen on `--surface-1` without the rail, one centred column of 36 rem. It is the one exception to "no narrow
  centred column", because a single focused task is all the screen holds. A sticky header keeps the mark, the
  identity ("Signed in as") and **Exit setup**; then segments with "Step N of M", the step's serif title and
  lead, the step's own Settings form, and **Back**, **I'll do this later** and **Continue** (the only orange
  action of the flow itself) in a "Setup flow" navigation. The forms it embeds keep their own buttons.

## Themes

- Light is the default for everyone, whatever the OS preference. Dark is a per-browser choice in
  **Settings → Appearance**, saved in this origin's `localStorage` (`colliedesk.theme`) and applied
  as `data-theme="dark"` on `<html>`. A one-line inline script in the `<head>` of `web/index.html` sets it
  while the head is parsed, before first paint, so a dark choice never paints light first; `web/src/lib/theme.ts` holds the same
  rule for the app (`src/lib/theme-boot.test.ts` keeps the two in step).
- The choice belongs to one origin. A self-hosted or Cloud app and colliedesk.com each keep their
  own setting; choosing dark on one does not change the other.
- `tokens.css` holds one light block (`:root, :root[data-theme="light"]`) and one dark block
  (`:root[data-theme="dark"]`) with the same token names. Shape, space, type and motion tokens are
  shared.

## Tokens

All tokens are CSS variables in `web/src/styles/tokens.css`. Components use the token names; never
copy a hex value into a component. (`cloud-sign-in.tsx` reads the tokens at run time to colour
the Clerk form.) Do not create a second palette.

| Group | Tokens | Rule |
|---|---|---|
| Surfaces | `--surface-0` page and rail, `--surface-1` list, panels, cards, `--surface-2` hover, `--surface-3` active rail item and tag, `--surface-inverse` tooltip and the trial strip | Separate layers by surface step first. Add shadow only to floating layers. |
| Lines | `--line` hairline dividers and panel edges, `--line-control` the edge of a white key, `--line-strong` input borders | Inputs keep `--line-strong` (3:1). Buttons are identified by their label, but their outline is about 2.3:1 so they do not look faded (owner feedback 16/10/2026: buttons looked washed out at 1.5:1). |
| Text | `--text-1` primary, `--text-2` secondary, `--text-3` meta and labels, `--text-inverse` on the tooltip and the trial strip | `--text-3` is the lowest text tone. |
| Brand | `--accent` primary fill, `--accent-hover`, `--on-accent` text on accent, `--accent-text` links, `--accent-soft` selected row and reply bubble, `--accent-strong` graphics only, `--logo-tile` (orange `#c2410c`, the one brand hue, also `--accent`), `--brand-panel`, `--on-brand-panel(-2)` | One primary action in an area. Light: white on the orange `#c2410c`. Dark: near-black on `#fb8a4a`. `--accent-text` is the darker orange `#9a3412` in light; inline links are underlined. |
| Keys | `--key-edge`, `--key-edge-primary` in `web/src/styles/keys.css` | The solid base under a button: grey, or the darker orange under the orange key. Only `keys.css` paints it. |
| Focus and note | `--focus`, `--focus-ring`, `--note-bg`, `--note-line`, `--note-text` | Amber means focus, private notes and the pending status (`--pending`), and nothing else. Warnings use `--warn`. |
| Status | `--danger`, `--warn`, `--ok`, `--open`, `--pending` and `*-soft` backgrounds | A dot or icon plus a word. Never colour alone. `--warn` marks a warning (unverified sender, help center off, SLA under 2 h), never a priority: High is an arrow and `--text-2` words, with no fill. |
| Avatars | `--avatar-lightness`, `--avatar-chroma`, `--avatar-text-lightness`, `--avatar-text-chroma` with a per-person `--avatar-hue` | See Rules: the hue tells people apart, low chroma, never on status. |
| Shape | `--radius` 6 px controls, `--radius-lg` 10 px panels, cards, composer, `--radius-sm` 4 px chips and keycaps, `--radius-full` avatars and tag chips | |
| Space | `--space-1` to `--space-24` on a 4 px grid, `--touch` 44 px | Touch targets are at least `--touch`. |
| Type | `--font-sans`, `--font-mono`, `--fs-ui` 13 px, `--fs-small` 12 px, `--fs-label` 12 px | See Type. |
| Elevation | `--shadow-1` cards, `--shadow-2` popovers and the composer, `--shadow-3` modals | |
| Motion | `--ease`, `--dur-fast` 120 ms, `--dur` 180 ms | Both become 0 under `prefers-reduced-motion`. |

Main values, light: app background `#fafafa`, panel `#ffffff`, text `#171717`, primary action `#c2410c`,
link `#9a3412`, focus (amber) `#b86e00`. Dark: page `#0a0a0a`, panel `#141414`, text `#fafafa`, primary action `#fb8a4a`,
link `#fb8a4a`, focus `#f0b44c`. `brand-rules.test.mjs` fails when one of them is not the token's value. Every text pair is at least 4.5:1; focus rings and input borders at least 3:1.
`web/scripts/check-contrast.mjs` checks every pair in both themes and runs in `pnpm test`.

## Type

- IBM Plex Sans (400, 500, 600, 700) for text, buttons, tabs, labels and time stamps, always in
  sentence case. IBM Plex Serif 500 (`--font-display`, letter-spacing −0.02em) only for page titles and the sign-in promise. IBM Plex Mono (400, 500) only for code, IDs, URLs and keycaps. No uppercase labels: no stylesheet
  sets `text-transform: uppercase` or small caps (`web/scripts/sentence-case.test.mjs`; it has no exceptions).
- Fonts are self-hosted: `web/src/styles/fonts/` (woff2 subsets latin, latin-ext, vietnamese) and
  `fonts.css`, licence SIL OFL 1.1 (`fonts/OFL-*.txt`). Never load a font from Google Fonts or a
  CDN, and never use Be Vietnam Pro.
- Body is `--fs-ui` 13 px, as dense as the inputs; meta and secondary lines are 12 px (`--fs-small`, `--fs-label`).

## Logo

Owner decision 24/10/2026: the favicon's orange tile with a solid white collie head is the logo
everywhere (app, site wordmark, favicon, apple-touch icon). It replaced the grey headset collie on an
ink tile (22/10/2026), which blurred to a grey blob at 16 px and blended in with the black icons of
Zendesk, Intercom and Gorgias; a saturated tile with one high-contrast shape is what makes hunter.io and
PostHog easy to find in a row of tabs. A question-mark crook and about 20 redrawn collies (profile,
front, emblem) were tried and dropped.
Source of every asset: `plans/261015-0932-colliedesk-brand-directions/logo-options/build-assets.py`
in the HC Labs workspace (it writes the favicon, `.ico`, apple-touch icon and both wordmark files).

- **Mark** (`web/src/ui/logo.tsx`, `LogoMark`): the collie head in profile (wedge muzzle, tipped ear)
  as one solid white shape on its rounded orange tile (`--logo-tile`, `#c2410c`, the site's price
  colour; white on it is 5:1). The eye and nose are cut out in the tile colour. The tile is part of
  the mark and is the logo's only colour. 16 px or larger.
- **Favicon** (`web/public/favicon.svg`, `.ico` with 16 and 32 px): the same mark, the head enlarged
  6 % so it fills the tile at 16 px. `apple-touch-icon.png` (180 px) is the same on a full-bleed tile
  (iOS rounds the corners). Icon links in `web/index.html` carry `?v=` = the first 10 hex of the file's
  sha256 (`src/favicon-version.test.ts`), because browsers keep a favicon per URL.
- **Emails.** The sign-in code and new-device emails come from Clerk (`notifications@` / `noreply@colliedesk.com`)
  and carry the mark (Clerk dashboard, Customization, Branding: the 180 px `apple-touch-icon.png`, primary colour
  ink `#171717`). Notices the server sends itself (import ended, workspace deletion, billing alerts) are plain
  text with no styling. Replies a team sends its own customers are white-label: no Colliedesk mark or colour.
- **Help center** (`server/internal/helpcenter/static/site.css`): the customer's public site, white-label ink
  and paper (neutral greys, ink links and buttons, no orange) until the team sets its own theme. `web/scripts/brand-rules.test.mjs` fails when
  one of its palette tokens carries a hue.
- **Wordmark** (`LogoWordmark` reads `web/public/wordmark-on-dark.svg`, kept out of the JS bundle; the
  site uses `public/logo-wordmark.svg`): outlined IBM Plex Sans,
  "collie" 700 and "desk" 400. The second "l" is tipped forward like a collie ear. Use the outlined
  version, never retype it in a font. In running text write "Colliedesk".
- Do not recolour, outline, rotate, glow or put a gradient on the mark. Do not put the bare white head
  (without its tile) on a photo, a light background or `--accent`.
- Trademark: not yet searched for this mark; search before any registration or print run.

## Rules

- Controls are 28 px with a mouse and 44 px on touch (`--control` is 28 px on `:root` and switches on `pointer: coarse`;
  rail links, status tabs and list rows also grow to 44 px below 44 rem). Every button, field and tab takes
  `--control`, never its own height (owner 15/11/2026: 7 heights from 19 to 40 px had crept in); every app page
  title is `--fs-heading` (26 px). Controls are as dense as the inputs beside them (owner 15/11/2026: "so với ô input
  mọi thứ đang to quá"): no stylesheet sets a 32 px control height outside a touch rule. `brand-rules.test.mjs` checks both.
- A reference is an id: mono, `--text-3` in the list (`--text-2` in the header), never a fill (`.conv-ref`).
- A response target is a clock mark and words: `--warn` due soon, `--danger` overdue, never a fill (`.sla-mark`).
- Buttons are keys, as on colliedesk.com (owner 30/12/2026: "phím nổi như colliedesk"; the old white button had
  two grey edges and a blur, and every button weighed the same). A key is a face with **one** edge on a solid 2 px
  base. It rises 1 px under the mouse, sinks when pressed (100 ms, none with reduced motion), rests low while it is on (menu
  open, choice made) and has no base while disabled. All of it is in `web/src/styles/keys.css`; no other file
  paints a base or gives a button a second edge.
  - Three faces only: primary (`--accent`, the orange), secondary (white), danger (white with red words; solid red
    only for a deletion). No outline or words in orange on a key: that was a fourth shape.
  - One orange key in an area (a form, a card, a dialog, a page's head).
  - The way out is words without a face: `.ghost` for **Cancel**, **Dismiss** and **Discard**, and **Spam**. A
    **Discard** that itself throws saved work away (an unpublished draft) is a danger key. A button
    without a face (an icon, a tab, a menu row, a link) sets `--key: initial`, which takes away the base and the movement.
  - `web/scripts/brand-rules.test.mjs` fails on a way out with a face, a faceless button that does not say so, a second edge or a base
    painted elsewhere; `web/e2e/button-shapes.spec.ts` measures every button on the main pages, wide and on a phone.
  - The operator console keeps the flat button with one edge.
- Focus is an amber outline, 2 px wide with a 2 px gap (`:focus-visible`). The gap is required:
  amber on `--accent` is low contrast in both themes, so the ring never touches a primary button. In the scrolling
  list the ring is inset (`outline-offset: -2px`) so the next row does not clip it.
- A row of tabs that can be wider than its place (the knowledge base tabs, `.seg-tabs`) scrolls sideways with its scrollbar hidden and fades
  only at the edge that has more (`useScrollEdges`); `scroll-padding-inline` keeps the current tab clear of the fade.
- Form controls share the neutral surface and ink tokens. Every select draws the same chevron from
  `--select-chevron`, a per-theme token whose stroke equals `--text-3` (checked by
  `web/scripts/form-controls.test.mjs`); it stays visible when disabled. The workspace app has one
  checkbox (`styles/checkbox.css`, Paper "Checkbox — states"): the real input with `appearance: none`, a
  16 px box with a 1.5 px `--line-strong` border (3:1, since the border is the only cue of an empty box),
  `--accent` with a per-theme tick or dash (`--check-mark`, `--check-mixed`) when checked or mixed. Menus
  show it as it is and never draw a second box. Switches (`.switch`, `role="switch"`) keep their track.
  The operator console imports `base-plain.css` only and keeps the native checkbox with
  `accent-color: var(--accent)`, inside its CSS budget; radios keep the native dot everywhere.
  Forced-colour mode restores the native checkbox and radio and the native select arrow.
- Settings saves show feedback inline, never a toast: the button is disabled and reads "Saving…" while the request runs (a second submit is refused), then a "Saved" line (`role="status"`) or the error (`role="alert"`) appears beside that form. "Saved" clears when the form is edited. `features/settings/save-feedback.tsx` holds the pattern.
- A control offers only real choices. A select appears only with two or more of them (a placeholder is not
  one; with a single value there is nothing to ask, so the value is shown or used as it is), and no control
  lists "Default (X)" beside X: the default is X, listed once. A filter set in the address stays on screen so
  it can be cleared. `web/e2e/choice-hygiene.spec.ts` checks the main pages on a wide and a phone screen.
- Status is a dot plus its word. Priority is an arrow and a word: Urgent red, High grey; Normal and Low are
  not marked in a row. Menus and Properties lead each option with the same marks (Low a down arrow).
- Menus: one recipe for Filter, Views, bulk menus and every select picker: radius 10, 4 px inside, 30 px rows,
  a leading mark, a trailing check, groups split by space, `--shadow-2`. Native selects keep their element and
  take the recipe through `appearance: base-select`, written once for every `select` in `components.css` and opened
  below the field when it fits. Only with a fine pointer: touch screens keep the phone's own picker, and so do
  browsers without `base-select`, list boxes and forced-colour mode. The operator console keeps the native picker (its
  CSS budget). A styled select is as wide as its chosen option, so a long list whose options vary (timezone) sets a
  fixed width. `web/scripts/form-controls.test.mjs` fails when the recipe is scoped to a class again.
- Properties: label (84 px, `--text-3`) and value on one edge after a 16 px mark; no select chrome until hover.
- A disabled primary keeps its shape at 30 % opacity.
- Private notes are amber (`--note-*`), on the timeline and in the composer while writing one.
- Navigation is an icon rail. Each icon has a screen-reader label and a visible tooltip
  (`data-tip`, shown on hover and keyboard focus, dismissed with Escape). Other icon-only buttons follow the same pattern.
  Text that explains a row (more than a name) is a HelpTip instead, which also opens by tap (see Quiet by default).
- The list groups rows under Today and Earlier by the day in the agent's timezone. The list shows
  only what the API returns. A conversation numbered in a series of its own (a channel's, such as
  `CHD-2026-0142`) shows its code first in the row's meta and in the header with a copy button; the default
  series' `#12` stays off both, so an inbox of email and web forms reads as before, and its code still finds
  it (`?ref=`, search). A response target shows on a row only when it is due soon or late, after the
  priority, as a clock mark and an absolute time ("Due 1:15 PM", "Overdue"; never a countdown, nothing on a
  row ticks); its accessible name and tooltip say which clock and that it counts business hours. A row with
  a mark counts its tags ("2 tags") so the meta stays one line; the code and the mark are never cut. The
  header says the clock in full ("Reply overdue"); the details list both clocks under Targets.
- Below 75 rem the details pane becomes a drawer opened by **Show details**; below 44 rem the
  rail becomes a top bar and the list and the conversation take turns (`data-view` on `.inbox-shell`):
  the list scrolls with the page, and a conversation opened by its address fills the screen under the
  bars like on a wide screen, with **Back to Inbox** above its title. Back steps back in the history
  when the list is behind it, and the list returns to where it was scrolled (`list-return.ts`).
  `web/e2e/phone-thread.spec.ts` checks this with touch at 390 and 768 px.
- Customer email stays plain text (see `plain-text-body.tsx`); the original HTML opens in a
  sandboxed frame that keeps a white page so the customer's own styling stays readable. Avatars are
  initials, never images, so the timeline loads nothing remote.
- Avatar colour tells people apart on the timeline: `ui/avatar.tsx` picks one of a few hues from the name,
  and the tile and initials take their lightness and chroma from the `--avatar-*` tokens (low chroma, initials
  at least 4.5:1 on every hue, checked by `web/scripts/brand-rules.test.mjs`). An avatar hue never carries status.
- Every empty list says which kind of empty it is and gives the next step: a new workspace gets
  **Get started** links, a filtered list with no match gets **Clear filters**, a failed load gets
  **Try again**.

## Quiet by default

A screen reads as controls, not as a manual (#527). Screens explained themselves in
always-visible paragraphs; people scanned past the controls.

- A row shows its label and at most one short line: 60 characters or less, one line at desktop width.
- These stay visible, whatever their length: an error, a state the person must act on, the consequence right before
  an irreversible action, and a value to copy. An error is `.error-copy` or `role="alert"` and a warning
  `.warning-note`; any other such line says so on its element with `data-quiet="state"`, `data-quiet="consequence"`
  or `data-quiet="value"`. Never mark a line to get it past the gate: an explanation is not a state.
- How, why and definitions go into a **HelpTip** (`web/src/ui/help-tip.tsx`): an ⓘ button after the label, named
  "About {label}". Its text opens on hover, on keyboard focus and on tap or click, stays open on a press on its own
  text, and closes with Escape, a press outside or when focus leaves. Escape closes the tip only: it is caught in the
  capture phase, so an editor or dialog around the tip does not cancel, and focus inside the tip goes back to its
  button. The text is the button's accessible description (`aria-describedby`). A text-only tip is `role="tooltip"`
  and its button has no `aria-expanded`. It may hold one link, such as **Learn more**; a tooltip may not hold a link,
  so that tip is a disclosure instead (the button has `aria-expanded` and `aria-controls`), and it stays open while
  the pointer or focus is inside it. It looks like the icon tooltips (`--surface-inverse`, `--text-inverse`), is
  positioned by Floating UI 8 px inside the screen at any width and hides while its button is scrolled out of sight
  (`web/e2e/help-tip.spec.ts` checks both at 390 px), and fades in only without `prefers-reduced-motion`. The 16 px icon has a 32 px target with a mouse and 44 px by touch, from padding with an
  equal negative margin, so the row keeps its height.
- A procedure (several steps) becomes a **Learn more** link to its page in the docs, not a paragraph.
- A locked control says why in the tip of its lock: **LockedReason** (the same component with a lock, named
  "Why {label} is locked"). Pass the tip's `id` to the control's `aria-describedby`, so the control is described too.
  The last admin's Admin role in Settings → Team is the first one.
- Gate: `web/scripts/quiet-copy.test.mjs` reads every always-visible helper line of the web app and fails on one longer
  than 60 characters. A helper is an element with the class `help`, `field-note`, `lead`, `section-lead`, `kb-hint`,
  `af-help`, `muted-copy` or any class ending in `-lead`, `-help` or `-hint`; a `p` in `.section-heading` (a section's
  description); and a component's `hint`, `help`, `lead`, `description`, `note`, `detail` or `summary` prop.
  `.error-copy`, `role="alert"`, `.warning-note`, `.sr-only` and a `data-quiet` line are left out. Each branch of a
  conditional `className` or `role` counts on its own, so `failed ? 'error-copy' : 'help'` is a helper. It reads the TSX
  rather than a rendered page, because many helpers show in one state only (a wizard step, a locked role), and follows
  each line to its message entry (a parameter hides an outer name; its default counts); a value known only at run time
  counts as no characters. The lines that were there when the gate came in are listed in
  `web/scripts/quiet-copy-ceiling.txt` with their length, and the test pins how many lines it holds. That list only
  shrinks: the gate fails on a new line, on a listed line longer than its recorded length, on one that got shorter
  until its length is lowered, and on one that got short or went away until it is deleted.

## Review checklists

When a screen changes, check it against the matching lists on [checklist.design](https://www.checklist.design).
They are a gap finder, not a spec: where a list conflicts with a rule above, the rule wins.

| Surface | Checklists |
|---|---|
| Conversation list and filters | Empty State, Filtering items, Search Results, Data Table |
| Timeline and composer | Comments, Submitting a form, Showing input error |
| Settings and email channel | Settings, Integrations, Saving changes |
| Conversation numbers, a channel's References | Settings, Saving changes |
| Response targets | Settings, Saving changes |
| Sign-in, invites, sessions | Login, User Management |
| Every screen | Accessibility, Loading, Toast, Drawer |

## Identity bar

The workspace name and the signed-in address are always visible in a bar above every page
(`identity-bar`, landmark "Signed in as"). It guards against acting in the wrong workspace after a
link switched it. Never move it into a tooltip or hide it at any width. Below 44 rem, where the page
scrolls, it is sticky under the top bar. `web/e2e/identity-visible.spec.ts` checks opacity, position in
the viewport and that nothing covers it, also after scrolling a phone screen, because Playwright counts
text with opacity 0 or scrolled away as visible.

## Contrast

WCAG 2.x ratios of the token pairs the app uses, generated by `node web/scripts/check-contrast.mjs`
(the same check runs in `pnpm test`). Text needs 4.5:1; focus rings, input borders and status dots
need 3:1. The focus ring keeps a 2 px gap from `--accent` in both themes.

### light

| Foreground | Background | Ratio | Min | Use |
|---|---|---|---|---|
| `--text-1` #171717 | `--surface-0` #fafafa | 17.18 | 4.5 | text |
| `--text-1` #171717 | `--surface-1` #ffffff | 17.93 | 4.5 | text |
| `--text-1` #171717 | `--surface-2` #f4f4f4 | 16.30 | 4.5 | text |
| `--text-1` #171717 | `--surface-3` #ebebeb | 15.04 | 4.5 | text |
| `--text-2` #4d4d4d | `--surface-0` #fafafa | 8.10 | 4.5 | text |
| `--text-2` #4d4d4d | `--surface-1` #ffffff | 8.45 | 4.5 | text |
| `--text-2` #4d4d4d | `--surface-2` #f4f4f4 | 7.69 | 4.5 | text |
| `--text-2` #4d4d4d | `--surface-3` #ebebeb | 7.09 | 4.5 | text |
| `--text-3` #636363 | `--surface-0` #fafafa | 5.76 | 4.5 | text |
| `--text-3` #636363 | `--surface-1` #ffffff | 6.01 | 4.5 | text |
| `--text-3` #636363 | `--surface-2` #f4f4f4 | 5.46 | 4.5 | text |
| `--text-3` #636363 | `--surface-3` #ebebeb | 5.04 | 4.5 | text |
| `--accent-text` #9a3412 | `--surface-0` #fafafa | 7.00 | 4.5 | text |
| `--accent-text` #9a3412 | `--surface-1` #ffffff | 7.31 | 4.5 | text |
| `--accent-text` #9a3412 | `--surface-2` #f4f4f4 | 6.64 | 4.5 | text |
| `--accent-text` #9a3412 | `--surface-3` #ebebeb | 6.13 | 4.5 | text |
| `--danger` #c0261b | `--surface-0` #fafafa | 5.69 | 4.5 | text |
| `--danger` #c0261b | `--surface-1` #ffffff | 5.94 | 4.5 | text |
| `--danger` #c0261b | `--surface-2` #f4f4f4 | 5.40 | 4.5 | text |
| `--danger` #c0261b | `--surface-3` #ebebeb | 4.98 | 4.5 | text |
| `--warn` #a3460a | `--surface-0` #fafafa | 5.85 | 4.5 | text |
| `--warn` #a3460a | `--surface-1` #ffffff | 6.11 | 4.5 | text |
| `--warn` #a3460a | `--surface-2` #f4f4f4 | 5.55 | 4.5 | text |
| `--warn` #a3460a | `--surface-3` #ebebeb | 5.12 | 4.5 | text |
| `--ok` #11703d | `--surface-0` #fafafa | 5.90 | 4.5 | text |
| `--ok` #11703d | `--surface-1` #ffffff | 6.16 | 4.5 | text |
| `--ok` #11703d | `--surface-2` #f4f4f4 | 5.60 | 4.5 | text |
| `--ok` #11703d | `--surface-3` #ebebeb | 5.17 | 4.5 | text |
| `--accent-text` #9a3412 | `--accent-soft` #efefef | 6.35 | 4.5 | link on selected row |
| `--text-1` #171717 | `--accent-soft` #efefef | 15.59 | 4.5 | selected row |
| `--text-3` #636363 | `--accent-soft` #efefef | 5.22 | 4.5 | meta on selected row |
| `--on-accent` #ffffff | `--accent` #c2410c | 5.18 | 4.5 | primary button |
| `--on-accent` #ffffff | `--accent-hover` #9a3412 | 7.31 | 4.5 | primary button hover |
| `--text-inverse` #ffffff | `--surface-inverse` #171717 | 17.93 | 4.5 | tooltip, trial strip |
| `--note-text` #7f5200 | `--note-bg` #fff6e0 | 6.27 | 4.5 | private note label |
| `--text-1` #171717 | `--note-bg` #fff6e0 | 16.66 | 4.5 | private note body |
| `--danger` #c0261b | `--danger-soft` #fdeceb | 5.20 | 4.5 | urgent chip |
| `--surface-1` #ffffff | `--text-2` #4d4d4d | 8.45 | 4.5 | high priority chip |
| `--text-1` #171717 | `--danger-soft` #fdeceb | 15.69 | 4.5 | error card body |
| `--warn` #a3460a | `--warn-soft` #fdf0e5 | 5.46 | 4.5 | high chip |
| `--ok` #11703d | `--ok-soft` #e6f5ec | 5.47 | 4.5 | sent badge, reconcile footer |
| `--text-2` #4d4d4d | `--ok-soft` #e6f5ec | 7.50 | 4.5 | reconcile footer body |
| `--accent-text` #9a3412 | `--ok-soft` #e6f5ec | 6.48 | 4.5 | reconcile footer link |
| `--on-brand-panel` #fafafa | `--brand-panel` #0a0a0a | 18.97 | 4.5 | sign-in brand side |
| `--on-brand-panel-2` #a3a3a3 | `--brand-panel` #0a0a0a | 7.85 | 4.5 | sign-in brand side, secondary |
| `--ok` #11703d | `--brand-panel` #0a0a0a | 3.21 | 3 | operator console band dot |
| `--warn` #a3460a | `--brand-panel` #0a0a0a | 3.24 | 3 | operator console band dot |
| `--danger` #c0261b | `--brand-panel` #0a0a0a | 3.33 | 3 | operator console band dot |
| `--text-1` #171717 | `--warn-soft` #fdf0e5 | 16.03 | 4.5 | operator console trial strip |
| `--text-1` #171717 | `--danger-soft` #fdeceb | 15.69 | 4.5 | operator console refused strip |
| `--pending` #a3730f | `--surface-1` #ffffff | 4.19 | 3 | pending dot |
| `--open` #2d62b3 | `--surface-1` #ffffff | 5.98 | 3 | open dot |
| `--focus` #b86e00 | `--surface-0` #fafafa | 3.82 | 3 | focus ring |
| `--focus` #b86e00 | `--surface-1` #ffffff | 3.99 | 3 | focus ring |
| `--focus` #b86e00 | `--surface-2` #f4f4f4 | 3.62 | 3 | focus ring |
| `--focus` #b86e00 | `--surface-3` #ebebeb | 3.34 | 3 | focus ring |
| `--line-strong` #858585 | `--surface-0` #fafafa | 3.54 | 3 | input border |
| `--line-strong` #858585 | `--surface-1` #ffffff | 3.69 | 3 | input border |
| `--line-strong` #858585 | `--surface-2` #f4f4f4 | 3.35 | 3 | input border |
| `--accent` #c2410c | `--surface-1` #ffffff | 5.18 | 3 | selected bar, active tab |

### dark

| Foreground | Background | Ratio | Min | Use |
|---|---|---|---|---|
| `--text-1` #fafafa | `--surface-0` #0a0a0a | 18.97 | 4.5 | text |
| `--text-1` #fafafa | `--surface-1` #141414 | 17.65 | 4.5 | text |
| `--text-1` #fafafa | `--surface-2` #1c1c1c | 16.33 | 4.5 | text |
| `--text-1` #fafafa | `--surface-3` #262626 | 14.50 | 4.5 | text |
| `--text-2` #d4d4d4 | `--surface-0` #0a0a0a | 13.36 | 4.5 | text |
| `--text-2` #d4d4d4 | `--surface-1` #141414 | 12.43 | 4.5 | text |
| `--text-2` #d4d4d4 | `--surface-2` #1c1c1c | 11.50 | 4.5 | text |
| `--text-2` #d4d4d4 | `--surface-3` #262626 | 10.21 | 4.5 | text |
| `--text-3` #a3a3a3 | `--surface-0` #0a0a0a | 7.85 | 4.5 | text |
| `--text-3` #a3a3a3 | `--surface-1` #141414 | 7.30 | 4.5 | text |
| `--text-3` #a3a3a3 | `--surface-2` #1c1c1c | 6.76 | 4.5 | text |
| `--text-3` #a3a3a3 | `--surface-3` #262626 | 6.00 | 4.5 | text |
| `--accent-text` #fb8a4a | `--surface-0` #0a0a0a | 8.33 | 4.5 | text |
| `--accent-text` #fb8a4a | `--surface-1` #141414 | 7.75 | 4.5 | text |
| `--accent-text` #fb8a4a | `--surface-2` #1c1c1c | 7.17 | 4.5 | text |
| `--accent-text` #fb8a4a | `--surface-3` #262626 | 6.37 | 4.5 | text |
| `--danger` #f2837a | `--surface-0` #0a0a0a | 7.83 | 4.5 | text |
| `--danger` #f2837a | `--surface-1` #141414 | 7.28 | 4.5 | text |
| `--danger` #f2837a | `--surface-2` #1c1c1c | 6.74 | 4.5 | text |
| `--danger` #f2837a | `--surface-3` #262626 | 5.98 | 4.5 | text |
| `--warn` #f19a55 | `--surface-0` #0a0a0a | 8.95 | 4.5 | text |
| `--warn` #f19a55 | `--surface-1` #141414 | 8.33 | 4.5 | text |
| `--warn` #f19a55 | `--surface-2` #1c1c1c | 7.70 | 4.5 | text |
| `--warn` #f19a55 | `--surface-3` #262626 | 6.84 | 4.5 | text |
| `--ok` #6fcf97 | `--surface-0` #0a0a0a | 10.42 | 4.5 | text |
| `--ok` #6fcf97 | `--surface-1` #141414 | 9.69 | 4.5 | text |
| `--ok` #6fcf97 | `--surface-2` #1c1c1c | 8.97 | 4.5 | text |
| `--ok` #6fcf97 | `--surface-3` #262626 | 7.96 | 4.5 | text |
| `--accent-text` #fb8a4a | `--accent-soft` #222222 | 6.69 | 4.5 | link on selected row |
| `--text-1` #fafafa | `--accent-soft` #222222 | 15.24 | 4.5 | selected row |
| `--text-3` #a3a3a3 | `--accent-soft` #222222 | 6.31 | 4.5 | meta on selected row |
| `--on-accent` #0a0a0a | `--accent` #fb8a4a | 8.33 | 4.5 | primary button |
| `--on-accent` #0a0a0a | `--accent-hover` #fdba8c | 11.86 | 4.5 | primary button hover |
| `--text-inverse` #0a0a0a | `--surface-inverse` #fafafa | 18.97 | 4.5 | tooltip, trial strip |
| `--note-text` #f2cd8a | `--note-bg` #2a2213 | 10.38 | 4.5 | private note label |
| `--text-1` #fafafa | `--note-bg` #2a2213 | 15.05 | 4.5 | private note body |
| `--danger` #f2837a | `--danger-soft` #3a1c1b | 6.10 | 4.5 | urgent chip |
| `--surface-1` #141414 | `--text-2` #d4d4d4 | 12.43 | 4.5 | high priority chip |
| `--text-1` #fafafa | `--danger-soft` #3a1c1b | 14.77 | 4.5 | error card body |
| `--warn` #f19a55 | `--warn-soft` #3a2615 | 6.47 | 4.5 | high chip |
| `--ok` #6fcf97 | `--ok-soft` #13291e | 8.10 | 4.5 | sent badge, reconcile footer |
| `--text-2` #d4d4d4 | `--ok-soft` #13291e | 10.39 | 4.5 | reconcile footer body |
| `--accent-text` #fb8a4a | `--ok-soft` #13291e | 6.48 | 4.5 | reconcile footer link |
| `--on-brand-panel` #fafafa | `--brand-panel` #141414 | 17.65 | 4.5 | sign-in brand side |
| `--on-brand-panel-2` #a3a3a3 | `--brand-panel` #141414 | 7.30 | 4.5 | sign-in brand side, secondary |
| `--ok` #6fcf97 | `--brand-panel` #141414 | 9.69 | 3 | operator console band dot |
| `--warn` #f19a55 | `--brand-panel` #141414 | 8.33 | 3 | operator console band dot |
| `--danger` #f2837a | `--brand-panel` #141414 | 7.28 | 3 | operator console band dot |
| `--text-1` #fafafa | `--warn-soft` #3a2615 | 13.71 | 4.5 | operator console trial strip |
| `--text-1` #fafafa | `--danger-soft` #3a1c1b | 14.77 | 4.5 | operator console refused strip |
| `--pending` #c9a35a | `--surface-1` #141414 | 7.78 | 3 | pending dot |
| `--open` #79a8ff | `--surface-1` #141414 | 7.77 | 3 | open dot |
| `--focus` #f0b44c | `--surface-0` #0a0a0a | 10.69 | 3 | focus ring |
| `--focus` #f0b44c | `--surface-1` #141414 | 9.95 | 3 | focus ring |
| `--focus` #f0b44c | `--surface-2` #1c1c1c | 9.20 | 3 | focus ring |
| `--focus` #f0b44c | `--surface-3` #262626 | 8.17 | 3 | focus ring |
| `--line-strong` #787878 | `--surface-0` #0a0a0a | 4.48 | 3 | input border |
| `--line-strong` #787878 | `--surface-1` #141414 | 4.17 | 3 | input border |
| `--line-strong` #787878 | `--surface-2` #1c1c1c | 3.86 | 3 | input border |
| `--accent` #fb8a4a | `--surface-1` #141414 | 7.75 | 3 | selected bar, active tab |
