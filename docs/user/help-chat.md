# Help chat

The help chat puts an AI on your help center that answers your customers from your **published help
articles**, and lets them hand the chat to your team, who can answer them live in the same chat
([Answer live](#answer-live)). Everything that decides what customers see is on one page, **Settings →
Help chat**, with a test chat beside it and one switch, **Customers can chat**, that turns it on
([Set it up](#set-it-up)). It uses:

1. A **Help chat** channel: what the chat says first, the questions it offers, what you add to the AI's
   instructions, the sites that may embed it, and whether the team answers live. The switch adds it
   when you have none.
2. The **AI chat** feature of **Settings → AI & agents**: which provider and model answer. See
   [AI chat](ai-chat.md) for what the AI does, its limits and the transcripts. With the AI off and
   **Answer live** on, the chat still runs, person first: it opens on **Talk to a person**.
3. Your **help center**, where the chat page lives.

While the channel is off, or both the AI and **Answer live** are off, or the help center is off, the chat
answers `404`, the same as a help center that is off, and no page shows a chat button. The same happens
when the server's operator removes its AI provider or the chat's model: the help center keeps working
without the chat. **Settings → Help chat** then says why customers see no chat (for example *AI chat is
off, so customers see no chat*), and turning **Customers can chat** on again fixes it. The channel in
**Settings → Channels** says it needs attention, with **Turn on in Help chat**.

## Where customers chat

- **The chat page** of your help center: `<your help center>/chat` (for example
  `https://acme.colliedesk.com/chat`, or `https://desk.example.com/help/acme/chat` on a self-hosted
  server without a help center domain).
- **The chat box of an article**: an **Ask AI** button on every article page opens the chat beside
  the article, asking about it.
- **Another help center** of the workspace has its own chat page, `<its address>/chat` (for example
  `https://desk.example.com/help/acme/hardware/chat`), shown when a help chat serves that help center.
  It answers only from that help center's articles. Choose the help center under **Where** in
  **Settings → Help chat** (see [Help center of a channel](channels.md#help-center-of-a-channel)).
- **Your own site**, with the code from **Where** in **Settings → Help chat**:

  ```html
  <script src="https://acme.colliedesk.com/chat/widget.js" data-channel="<channel id>" async></script>
  ```

  The button shows only on the sites you list under **Sites that may embed the chat** (exact origins
  such as `https://shop.example.com`, at most 20). It adds no cookie to your site and sends nothing
  before a visitor presses it. The button takes your help center's brand color (ink without one).
  **Open full chat** in the panel moves the chat to your help center's chat page in a new tab; the
  link it opens works once, for 2 minutes.

In the widget on your site and on the chat page, **Search articles** at the top finds articles without
asking the AI: the same 3 first articles your help center's search shows for the same words, only those
anyone may read on the help center (never one kept for help chat). An article opens inside the widget,
with **Back to chat** and **Open in help center**; **All results on the help center** opens the search
page in a new tab. Typing searches nothing into your [searches](knowledge-base.md#searches); pressing
Enter, or opening an article from the results, counts the search once, as the help center's search does.

Without JavaScript the chat page says so and links to the article search; the articles never need it.

## Languages

The chat's own words (its buttons, the box's hint, its notices and the **Talk to a person** form) are
in the language of the page around it, in the languages the help center's own words come in (English,
French, German, Spanish, Italian, Portuguese, Brazilian Portuguese, Dutch, Japanese, simplified
Chinese, Korean, Vietnamese, Polish, Swedish and Russian; any other in English):

- **An article's chat box** and the **Ask AI** link: the language of the page. On the pages of a
  [language you show](knowledge-base.md#in-other-languages) (`/fr/…`), the chat is in that language;
  on your primary language's pages, in your primary language.
- **The chat page**: your primary language, or the shown language of its `?lang=` (the **Ask AI**
  link of a `/fr/` page adds `?lang=fr`).
- **Your own site**: your primary language. To show the button and the chat in a language you show,
  add `data-lang` to the code:

  ```html
  <script src="https://acme.colliedesk.com/chat/widget.js" data-channel="<channel id>" data-lang="fr" async></script>
  ```

  A `data-lang` that is not a language you show (or one you hid) falls back to your primary language.

Your greeting and suggested questions show as you wrote them. The AI answers in the language of the
question, whatever the page's language ([AI chat](ai-chat.md)).

## Set it up

Open **Settings → Help chat** (admins turn it on; anyone of the team can read it and use the test chat).

1. **Test the chat.** The **Test chat** beside the settings answers as customers would be answered, from
   your published articles, with the articles it used, **Did this answer your question?** and **Talk to
   a person**: before anything is on. In a test nothing is sent and no rating is kept. **What the AI
   did** shows each answer's steps: how many articles it read, whether it hid contact details, which AI
   answered, the articles it cited and how long it took. When your help center shows several
   languages, **Testing as** asks in one of them. Test answers are not counted as customer answers, but
   their cost counts toward this month's AI chat budget; on your own AI provider, the provider bills
   them.
2. **Turn on Customers can chat.** That one switch turns on the help chat (and adds it if you have
   none), turns on **AI chat** if it is off, and publishes your help center if it is off: the line
   under the switch says so first (*Turning this on also publishes your help center: 12 articles go
   online.*). **Help chat is live** then offers **Undo**, which turns back off what the switch turned on.
   Turning the switch off pauses the chat: only the help chat goes off; AI chat and the help center stay
   as they are.
3. **Optional: change what it says.** A new help chat starts with a greeting and two suggested questions
   written from your articles (the titles of the two read most in the last 30 days, else the newest).
   **Greeting and questions**, under the test chat, changes them (a greeting of at most 300 characters,
   up to 4 questions of at most 120). A help chat that has no questions shows the ones written from your
   articles with **Use these**.

What keeps the chat from going live is said above the switch, with the one thing that fixes it: *Publish
an article first* (**Write an article**), or no AI to answer (**Choose a provider**, or on a server without
AI, ask whoever runs it, or **Answer live without AI**). The content row then says **More content
required**.

**Setup** lists what decides what customers see, each with its value:

- **Who sees it**: anyone who opens your help center (changed in Knowledge base).
- **Where**: the chat page on your help center and the sites that may embed it, with the code to copy
  (see [Where customers chat](#where-customers-chat)).
- **Introduces itself**: the greeting and questions.
- **Uses**: how many published articles it answers from (changed in Knowledge base).
- **Follows**: extra instructions for the AI (at most 2,000 characters; the AI still answers only from
  published articles, instructions cannot add facts).
- **Hands over**: what **Talk to a person** does, and [Answer live](#answer-live).
- **AI**: which AI answers (changed in AI & agents).

A change to the greeting, the questions, the instructions or the sites waits for **Save** in the bar at
the foot of the page; **Discard** puts them back. The test chat answers with what is saved.

**This chat** holds the help chat's name, whether it is the default, what AI does on the conversations
it opens, its history, and **Remove help chat**. A workspace may have several help chats, for example
one per site: **Add another help chat** adds one, and **Chat** at the top picks which one the page shows;
the default one is the help center's chat page. **Settings → Channels** lists them with the other
channels, and opening one there opens this page.

## Talk to a person

Every chat offers **Talk to a person**. The customer types an email address (and a name and a note if
they like); a conversation opens in your inbox on the **Help chat** channel, with the tag `help-chat`.
Its first message is the customer's own words: their note, else their first question, else "Asked for
a person". The AI chat comes with it, folded: the question, the articles the AI cited, and **Show AI
chat** for the whole exchange as plain text. On a channel that answers live the email may be left
out. The address was typed, never
checked: the message is marked **Unverified sender (Help chat)**, and the conversation links to its
chat transcript (**Open chat transcript** next to the label). A second hand-off of the same chat joins
the same conversation. The customer sees a reference they can quote: the first 8 characters of the
conversation's id, the start of its address in Colliedesk (`/conversations/<id>`), not a search term; the chat goes on after a hand-off.

A chat opened from an article's **Still need help?** ([knowledge base](knowledge-base.md)) is about
that article until the customer removes it: the AI chat folded under the message names it, so you
know which page they read.

Without **Answer live** you reply by email. On a Colliedesk Cloud **trial**, an email reply to a help chat
conversation is refused (error `trial_outbound_restricted`), as for the web form, and the conversation says so above
the reply box before you write; the customer is told
that you have their message, not that you will reply by email. One address may hand off 5 chats in 10
minutes, and the channel opens at most 50 conversations in 10 minutes.

## Answer live

With **Answer live** on, a customer who chooses **Talk to a person** chats with whoever of your team has
Colliedesk open, in the same chat, without leaving the page.

1. Open **Settings → Help chat**, open **Hands over**, and turn **Answer live** on. (An AI agent does the
   same with `colliedesk_channels_save` and `live: true`.)
2. Connect an email channel that can send, if you have none: replies continue by email once the visitor
   leaves, and the channel says **needs attention** (`live_no_email`) without one.

What happens then:

- **Who is around.** Anyone of the team with the inbox open counts, and so does an AI agent's token that
  waits with `colliedesk_live_chats`. When nobody is, or 20 chats already wait, the chat says that
  replies come by email.
- **What the visitor sees.** A line that the team is joining, the usual time of a first reply (from the
  last 30 days, once there are 5 live chats; "As soon as we can" before), the name of whoever answers,
  and when they are typing. A card asks where to reach them if they leave; the email is optional.
- **What you see.** The conversation is marked **Live** in the inbox list (with how long it waits), a
  notification tells of a new waiting chat when notifications are on, and the conversation's header says
  whether the visitor is here, typing, or left. Reply in the reply box as always. The first reply in the
  chat assigns the conversation to you when nobody has it.
- **Where a reply goes.** While the visitor's chat is open, a reply goes into it (**In chat · not seen yet**, then **Seen
  in chat**). It goes by email instead (**Sent by email**) when the visitor left (their chat has not asked for
  40 seconds), when it carries files or copies (Cc), or when the open chat does not show it within 2
  minutes; each such reply is one email. A visitor who left without an email cannot be reached: the reply
  says **Not delivered · no email**, and once they give an email in the chat you can **Retry** it.
- **An email the visitor gives later** joins their contact. When another contact already has that
  address, the help chat merges the chat's contact into it; the merge shows **by Help chat** on the contact,
  and anyone can undo it there. The address is never checked, as with every hand-off.
- **The AI steps back.** While a live chat goes on the AI does not answer in it, and AI never sends a
  reply by itself on its conversation; drafts for the team still come.
- **End chat.** The visitor's **End chat** ends the live chat; replies after it go by email. A chat whose
  visitor has been gone for 30 minutes ends by itself.
- **Trial.** On a Colliedesk Cloud trial, replies into the open chat work (they reach only the browser
  that wrote); the email that continues the chat keeps the trial's rule and is refused, so once the visitor
  leaves, the conversation says why above the reply box.
- **Limits.** A visitor writes at most 2,000 characters a line and 120 lines in 10 minutes per chat, and
  20 lines a minute per address.

## Limits you should know

- Changing the help center's custom domain moves its address: a chat in progress does not continue
  at the new address.

## For developers and AI agents

An AI agent does what its token's [permissions](roles-and-permissions.md) allow, at once. The MCP tools
are listed in [MCP](mcp.md).

- `GET /api/v1/help-chat` (`colliedesk_help_chat_get`, needs `channels:read`) reads what Settings →
  Help chat shows for the default help chat, or `channel_id`'s: `live` (customers can chat now), the
  channel and every help chat (`channels`), the help center it answers on (`enabled`, `url`,
  `languages`), how many published articles it answers from (`articles`), which AI answers (`ai`), the
  greeting and suggested questions a new help chat starts with (`defaults`), and what keeps it from
  going live (`blockers`, each with its `fix`).
- `PUT /api/v1/help-chat/live` (`colliedesk_help_chat_live_set`) with `{"live": true}` makes the help
  chat live in one call: it adds a help chat when there is none (with the `defaults`), turns it on, and
  turns on AI chat and the help center when they are off. It needs `channels:update`, plus
  `ai_settings:update` when it turns AI chat on and `help_center:update` when it turns the help center
  on; what is missing is one `403 permission_missing` that names every permission it lacks, and nothing
  changes. A blocker is `409`
  `no_articles` or `no_ai_model`, and nothing changes either. The answer says what the call changed
  (`changed`, with `channel_id`, the help chat it turned on). `{"live": false}` pauses: only the channel
  goes off. To undo a go-live, send `{"live": false, "restore": <its changed>}`, the whole object: the
  help chat it names, AI chat and the help center go back off, each only when that call turned it on. Calling it again on a live chat changes nothing.
- `POST /api/v1/ai/chat/preview` (`colliedesk_ai_chat_preview`, needs `ai_assist:create`) is the test
  chat: it answers before the chat is live too (AI chat off: with the AI turning it on would use),
  in a language of the help center with `locale`, and says which AI answered (`answered_by`). It is
  not counted as a customer's answer, but its spend counts toward the chat's monthly limits; on your
  own provider, the provider bills it.
