# Help chat

The help chat puts an AI on your help center that answers your customers from your **published help
articles**, and lets them hand the chat to your team, who can answer them live in the same chat
([Answer live](#answer-live)). It needs:

1. A **Help chat** channel in **Settings → Channels** (admins): what the chat says first, the questions
   it offers, what you add to the AI's instructions, the sites that may embed it, and whether the team
   answers live.
2. The **AI chat** feature in **Settings → AI & agents** (admins): which provider and model answer. See
   [AI chat](ai-chat.md) for what the AI does, its limits and the transcripts. With the AI off and
   **Answer live** on, the chat still runs, person first: it opens on **Talk to a person**.

While the channel is off, or both the AI and **Answer live** are off, the chat answers `404`, the same
as a help center that is off, and no page shows a chat button. The same happens when the server's operator removes its AI provider or the chat's
model: the help center keeps working without the chat, and the channel in **Settings → Channels**
says it needs attention because the help center shows no chat.

## Where customers chat

- **The chat page** of your help center: `<your help center>/chat` (for example
  `https://acme.colliedesk.com/chat`, or `https://desk.example.com/help/acme/chat` on a self-hosted
  server without a help center domain).
- **The chat box of an article**: an **Ask AI** button on every article page opens the chat beside
  the article, asking about it.
- **Another help center** of the workspace has its own chat page, `<its address>/chat` (for example
  `https://desk.example.com/help/acme/hardware/chat`), shown when a help chat serves that help center.
  It answers only from that help center's articles. Choose the help center in the help chat's settings
  (see [Help center of a channel](channels.md#help-center-of-a-channel)).
- **Your own site**, with the code from the channel's **Your site** tab:

  ```html
  <script src="https://acme.colliedesk.com/chat/widget.js" data-channel="<channel id>" async></script>
  ```

  The button shows only on the sites you list under **Sites that may embed the chat** (exact origins
  such as `https://shop.example.com`, at most 20). It adds no cookie to your site and sends nothing
  before a visitor presses it. The button takes your help center's brand color (ink without one).
  **Open full chat** in the panel moves the chat to your help center's chat page in a new tab; the
  link it opens works once, for 2 minutes.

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

1. **Settings → Channels → Add channel → Add help chat.**
2. **Setup**: a greeting (at most 300 characters), up to 4 suggested questions (each at most 120), and
   extra instructions for the AI (at most 2,000; the AI still answers only from published articles,
   instructions cannot add facts).
3. **Your site**: the sites that may embed the chat, one per line, and the code to copy.

On a help chat that exists, a change to the greeting, the questions, the instructions or the sites waits for
**Save** in the bar at the foot of the page; **Discard** puts them back.

A workspace may have several help chats, for example one per site; the default one is the help
center's chat page. Turn a help chat off with its switch; its settings stay.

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
conversation is refused (error `trial_outbound_restricted`), as for the web form; the customer is told
that you have their message, not that you will reply by email. One address may hand off 5 chats in 10
minutes, and the channel opens at most 50 conversations in 10 minutes.

## Answer live

With **Answer live** on, a customer who chooses **Talk to a person** chats with whoever of your team has
Colliedesk open, in the same chat, without leaving the page.

1. Open **Settings → Channels**, open the help chat, and turn **Answer live** on. (An AI agent does the
   same with `colliedesk_channels_update` and `live: true`.)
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
  that wrote); the email that continues the chat keeps the trial's rule and is refused.
- **Limits.** A visitor writes at most 2,000 characters a line and 120 lines in 10 minutes per chat, and
  20 lines a minute per address.

## Limits you should know

- Changing the help center's custom domain moves its address: a chat in progress does not continue
  at the new address.
