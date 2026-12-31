# AI providers and features

Colliedesk can use a language model to suggest how to sort a new ticket (tags, priority, assignee),
to draft a reply an agent edits and sends, and to answer customers on your help center with the
[AI chat](ai-chat.md). In a conversation a model only suggests and drafts: a person accepts each
suggestion, unless an admin turns on [Apply suggestions automatically](#apply-suggestions-automatically),
which lets the picked parts (tags, priority, assignee) apply by themselves and can be undone. A draft
reaches a customer by itself only when an admin turned on [Auto](#ai-sends-by-itself) and every article it
cites has earned it; otherwise a person presses **Send**. The AI chat is the one feature that
answers customers by itself: only once an admin turns it on, and only from the help center's public
articles. **Settings → AI & agents** decides which model each feature uses and records who agreed to
send data to it.

## Every feature starts off

No AI feature runs until an admin turns it on, on Colliedesk Cloud too. Turning a feature on is your
consent that its ticket data goes to the provider it uses; Colliedesk records who agreed and when,
and asks again whenever the feature moves to another provider. Turn a feature off at any time in
**Settings → AI & agents → Features**.

Each feature is one row there: its name, a short line, its state (**On · Suggest**, **On**, **Off**) and
its switch. The switch turns the feature on or off and saves at once, and the page says **Saved** with
**Undo**, which puts the switch back as it was. Turning on **Chat intake** asks first: a panel says what goes
to the model, who processes it and how to turn it off, and the feature stays off until you tick the agreement
and choose **Agree and turn on**. The agreement is the act of turning the feature on, which the history
records with who did it. **Undo** after you turned chat intake off puts it back on at once, without the panel:
you agreed to it moments before, and the history records the change; once the **Saved** message is gone, the
switch asks again. Pictures and the customer's profile have their own switches (below). The rest of the row opens the
feature's settings in a panel beside the list: its provider and model, its automatic runs, its **Default for
channels** and the channels that differ. Choices in the panel save at once; **Done** closes it. Without a
provider yet, one notice offers **Add provider** and the setup guide. When the server cannot store API keys,
the notice says so instead, with the guide for whoever runs the server. A switch that is off has its reason in
the lock beside it: no provider yet, no provider picked for that feature (open its row and pick one), or you
are not an admin. On a phone the tabs (Features, Providers, AI chat, Usage, History) scroll
sideways, with a fade at the edge that hides some.

A line that would only explain sits in the ⓘ beside the name instead. It opens on hover, on keyboard focus and by tap, and
Escape closes it. **Automatic runs**, the models of a provider, **Usage** and **History** each have one.

The [setup flow](setup-guide.md#setup-flow) offers one of them to a new team: its **Turn on AI drafts** step
turns Reply drafts on with **Default for channels** set to **Suggest**, through the same call as Settings, so
the consent is recorded the same way. It leaves triage suggestions off.

## Where a feature runs

Each feature (**Triage suggestions**, **Reply drafts**, and **Chat intake** for chat channels) picks one of:

1. **The server's provider.** Set by the server operator for every workspace. On Colliedesk Cloud it
   is **Colliedesk AI**: Anthropic's Claude models, run for HC Labs and included in your plan. On your
   own server it is whatever the operator configured (see
   [environment variables](../self-host/environment-variables.md#ai-provider)); without one, Settings
   offers **Add provider** and the setup guide. You pick only the provider: the operator picks the model each
   feature runs on it, Settings shows it, and when the operator changes it your features follow. If the operator switches the server's provider off, nobody can pick
   it, and the features set to it stop: Settings shows it greyed, and says why when you point at it or tab to it.
   They run again once it is on, or pick another provider.
2. **A provider you add.** Your workspace pays that provider directly.
3. **None.** The feature stays off.

## Add your own provider

On your own server, a key can be added once the server has the key ring that encrypts it
([`MAILBOX_TOKEN_KEYS`](../self-host/environment-variables.md#variables)). Until then the Providers tab says
"This server cannot store API keys yet." and **Add provider** and **Change key** are off. If the operator lets
workspaces use private addresses, **Add provider** stays on for a model server that needs no key.

In **Settings → AI & agents → Providers**, admins choose **Add provider**:

1. **Anthropic**: an API key from console.anthropic.com. Requests go to the Claude API.
2. **OpenAI**: an API key from platform.openai.com. The address is filled in.
3. **OpenRouter**: one OpenRouter key for hundreds of models. The address is filled in.
4. **Other or self-hosted**: any OpenAI-compatible server (Groq, vLLM, Ollama, LM Studio). Enter the
   base URL with its version path, for example `http://localhost:11434/v1`.

After the key (and the address), choose **Load models**: Colliedesk asks the provider which models
the key may use and lists them, so you tick the ones you want instead of typing names. The list holds
only models that answer what Colliedesk sends (a JSON answer, and a reasoning effort): for Anthropic,
the Claude models whose capabilities say so; for OpenAI, its reasoning models (GPT-5 and later, the o
series), not the older GPT-4 and GPT-3.5 or the image, audio and embedding models; for OpenRouter, the
models that take structured output, without the batch-only entries. A model the provider has retired
or set to shut down is left out. If a check still refuses a model, the message names it. With many
models, a search box finds one whatever the punctuation or spacing: `gpt5 mini` finds `gpt-5-mini`.
Loading the list saves nothing and costs nothing. A server that keeps no list (some self-hosted ones) says so; type
the model names then, separated by commas.

Pick the models you want to use; the first is the default. Before anything is saved, Colliedesk sends
one small request to the first model. If the provider refuses (a wrong key, a model it does not have,
an account out of credit), nothing is saved and Settings says why. That request is billed by the
provider like any other.

A workspace can add 5 providers. Keys are encrypted on the server and never shown again: you see
their last 4 characters. **Change key** checks the new key first; if it fails, the old key keeps
working. **Check** sends the same small request again and shows whether the provider still works. At
most 10 checks a minute run in a workspace.

**Delete** erases the key at once. The features that used the provider turn off and stay off until
an admin picks another provider: Colliedesk never moves your data to another provider on its own. To
undo a delete, add the provider again.

A base URL must be a public `https` address. A server on your own network (an Ollama on the same
machine) works only when the server operator allows private addresses; then a provider without a key
is accepted too.

## What a provider receives

A feature that is on sends its provider the ticket's messages, the customer's name, matching published
knowledge base articles, and short excerpts of similar solved tickets with other customers' names and
emails removed. Private notes are never sent. With [lookups](#look-up-customer-data-in-your-other-systems)
set up, Reply drafts also sends the names and descriptions of the tools you allowed, what was asked of
them and what they answered, the customer's email among it where a tool takes it. A [knowledge base draft from a gap](knowledge-base.md#draft-an-article-from-a-gap)
sends the Reply drafts model what readers asked and up to 8 resolved conversations that match it, with
emails and numbers of 6 digits or more removed. [Suggested procedures](ai-procedures.md#let-ai-suggest-some-from-your-history)
send the Reply drafts model the subject and first 300 characters of what the customer asked in up to
200 resolved conversations, then up to 8 conversations of each kind with your team's replies, with
names, emails and long numbers hidden. Colliedesk does not keep what it sent the provider, nor the
provider's answers, apart from the draft or suggestion itself. A draft keeps its text and the request
that asked for it until 90 days after it ended, and both are in the export (`ai-drafts.ndjson`). Each provider keeps data under its own
policy; read it before you add one, for example [Anthropic's](https://www.anthropic.com/legal/privacy).

To keep data on your own servers, add an OpenAI-compatible provider on your network (vLLM, Ollama)
and use it for every feature.

### OpenRouter: which providers serve your requests

OpenRouter sends each request to one of the companies that serve the model. Its **routing** keeps your
requests on some of them: `data_collection: deny` only on providers that do not store or train on what
they are sent, `zdr: true` only on providers with zero data retention
([OpenRouter's provider routing](https://openrouter.ai/docs/features/provider-routing)). The routing
cannot be changed in the app yet; a developer or an AI agent sets it on the provider
([For developers and AI agents](#for-developers-and-ai-agents)).
A model that no such provider serves fails its check, so you know before a feature uses it. Tightening
the routing takes effect at once. Loosening it (deny to allow, zero retention off) lets customers' data
reach more providers. Other providers have no routing, and refuse it.

On OpenRouter, a feature's **effort** goes to the models OpenRouter lists as reasoning at that effort;
another model answers without one, as before.

## Work runs in the background

Suggestions and drafts run as background tasks, so no screen waits for a model: a task that hits a
busy provider tries again a little later (three times at most), and one whose feature was turned off
meanwhile is dropped without calling anyone. A locked workspace runs none.

## Reply drafts

With **Reply drafts** on, the reply box of a conversation has **Draft with AI**; while they are off it
shows **Turn on AI drafts** to admins only, a link that opens **Settings → Built-in AI** in a new tab; agents see no AI tool until it is on. Say what the reply
should say (optional, up to 2,000 characters: "offer a refund", "ask for the order number"), or leave
it empty for a reply to the customer's newest message. You keep working while it is written; the
conversation never waits for the model. Admins can write down how your team handles a kind of request
as a [procedure](ai-procedures.md), and the draft follows the one that fits.

The draft arrives as plain text with:

1. **Sources**: the knowledge base articles and solved tickets it used, named by Colliedesk, never by
   the model. A source the model invents is dropped.
2. **Missing information**: what the reply needs that no source said, instead of a guess.
3. **Looked up**: what your other systems were asked and what they answered, when
   [lookups](#look-up-customer-data-in-your-other-systems) are set up.
4. **Check before sending**: an email address, a number of six digits or more, or another customer's
   name that is in the draft but not in this conversation. A model can copy one from a past ticket or
   be told to add one by a message; read them before you send. A word in an alphabet the conversation
   does not use (a model slipping into another language) is listed too, and so is a masked detail
   (`[email]`, `[number]`, `[company]`) copied from a past ticket for you to fill in. Where the model
   copied `[customer]`, Colliedesk puts this customer's name (or leaves the greeting without one).
   A link, with or without `https://`, that neither this conversation nor a knowledge base article the
   draft was given holds is listed too: a past ticket never vouches for a link, since another customer
   wrote it. The customer's own address is not listed on a draft that looked them up, when the newest
   message is proven to be theirs.

**Replace** puts the draft in the reply box in place of what you typed; **Insert below** adds it under
your text; **Discard** throws it away. Nothing is sent until you press **Send**, and you can edit
every word. Asking again replaces your earlier draft. **Stop** ends one still being written; it is not
counted. A draft nobody used for 7 days expires, and resolving or closing the conversation discards
it.

Colliedesk keeps how each draft ended (sent nearly as written, sent edited, discarded, replaced,
expired), so a team can see whether drafts help, and an article's **Used by AI** box says how many
drafts used it this month. A reply sent from a draft says so on the timeline: **from an AI draft, sent as written** or
**from an AI draft, edited**. A draft that failed says why, with **Try again** (the same prompt) and,
when a setting is the cause (the provider's key or credit, the included AI), the way to Settings → AI & agents.
A draft's text and prompt are erased 90 days after it ended; the numbers stay. At most 30 drafts a
minute are asked for in a workspace.

### Write a draft when a customer writes

Admins can let drafts write themselves: **Settings → AI & agents**, under **Reply drafts**, set **Default
for channels** to **Suggest** (or do it on one channel, in its **AI** tab). A dialog says first what it
would have meant in the last 30 days (how many customer messages, about what a draft costs, and how
much of the included AI it may use, or that your own key is billed). It is **Off** until an admin
picks Suggest, and goes back to Off when drafts turn off or move to another provider; it stays Off until
an admin picks Suggest again.

Each new customer message (by email, the web form or a problem report) then gets a draft. It waits a
minute for more messages from the customer, so several in a row get one draft, which answers them
all. Imported tickets, auto-replies, bounces and mail that fails its sender check get none, and
neither does a message a teammate has answered by the time the draft would be written. A newer
customer message replaces a draft nobody used once its new draft is written (until then, and if a
limit stops the new one, the earlier draft stays); a person who asks for a draft with **Draft with AI**
replaces the automatic one.

The draft waits above the reply box for everyone on the team, with its sources: **Use draft** puts it
in an empty reply box; with text in the box, **Insert below** or **Replace my text**; **Discard**
throws it away. A person reads it and presses **Send** (unless drafts are at [Auto](#ai-sends-by-itself) and the draft's articles earned it). When the model thinks the
message needs no reply (a thank-you), the draft is folded with **Show draft**. On a short screen
every draft starts folded to one line with its buttons, so the conversation stays in view; **Hide**
folds an open one.

Automatic drafts stop at 100 a day (UTC; admins change it in **Automatic runs**), at 5 per
conversation in 24 hours, and, on the server's provider, once they used half of the month's included
AI: the other half stays for drafts people ask for and for triage. Paused, the conversation and
Settings say until when; **Draft with AI** keeps working. Restoring a workspace from a backup turns
the automatic mode off.

### Try drafts on your past tickets first

An [AI backtest](ai-backtest.md) writes drafts again for resolved conversations, as of the moment your
agent first replied, and scores each against what the agent sent: close, partly or off, per tag and
with the reason a draft missed. It runs by itself after your first import when Reply drafts is on the
built-in AI, waits for an admin to confirm on your own key, and runs from **Settings → Built-in AI →
Backtest**.

### Would AI have sent it? (auto-answer, measured)

While drafts write themselves, Colliedesk measures, for every automatic draft, whether AI would have
sent it by itself; at [Auto](#ai-sends-by-itself) it then sends the ones that qualify. A draft can be sent only when it follows no
[procedure](ai-procedures.md), the customer wrote by email, a reply is needed, the conversation is open, the sender is verified (its mail passed DMARC, aligned with its address), nothing
is missing or flagged, and every source it cites is a published knowledge base article everyone can read,
in a language the help center shows. An article only your team can read, or one left out of AI, is still
listed under **Would send by itself** with its count, as *Team-only: AI never sends from it*. Then two gates must be open. **The workspace:** with an imported history (at least
300 imported conversations a person answered), a check of AI on your past conversations
([Auto-answer on replay](ai-backtest.md#auto-answer-on-replay)) must have drafted at least 300 of them with none wrong, on the model drafts
use now. When fewer than 300 past conversations are left to check, it stays closed until enough new ones are resolved to
check again, even after a check with none wrong. Without imported history, the workspace needs nothing more. **Each article it cites:** at least 10 AI drafts
that cited it were sent nearly unchanged by a person since its count last started. A count starts again
when a customer says a reply AI sent from it did not help, when a person checks such a reply Wrong, and
when an edit to the article, or a new translation of it, is published. These numbers are fixed in the code, not a setting; they are
a first version and change only with the numbers that show they are too strict or too loose.

A draft sent after edits or discarded neither counts for its articles nor starts their count again. For
the shadow numbers in Reports a label is still your decision on the draft: sent nearly unchanged is
right; sent after edits, discarded, or answered with a reply of your own is wrong.

- **On the timeline**, once someone sent or discarded an automatic draft (never before, so the mark
  never sways the person deciding): the reply says **AI would have sent this**, or why not ("“Refunds”
  is not ready yet"); a discard is a line at that time.
- **Settings → AI & agents → Reply drafts**, under the level: **Would send by itself** shows the
  workspace's check, then each article a draft cited with how many of its 10 were sent as written and
  why its count last started over, a customer's or a person's reset first. Everyone who reads
  AI settings sees it; nobody changes it.
- **Reports**, in the AI drafts card: **Would have sent by itself** (see [Reports](results.md)).

### AI sends by itself

Admins can let AI send the replies whose articles earned it: **Settings → AI & agents → Reply drafts**,
**Default for channels** → **Auto**, or an email channel's **AI** tab (other channels have no Auto: AI
sends only by email). A dialog lists the articles ready now and asks once; agents see the level but
cannot change it. Auto is locked, with the reason beside it, on a self-hosted server that cannot
check senders (the operator sets `email.trusted_authserv_id`, see [Email](../self-host/email.md)) or
has no app address for the customer's links, while the workspace has not passed its check on past
conversations, and while no article is ready. Picking **Suggest** or **Off** saves at once and the toast offers **Undo**
for a few seconds; replies on hold then stay drafts.

- **The hold.** A reply AI will send waits 5 minutes above the reply box: "AI sends this at 3:47 PM",
  with **Stop**. **Use draft** and **Discard** stop it too, and so do a reply from your team and a new
  message from the customer. A stopped reply is an ordinary draft.
- **What it sends.** Only to a customer email from a verified sender (aligned DMARC), on an open
  conversation, citing only ready public articles; the email says AI wrote it and carries
  `Auto-Submitted: auto-replied`. AI sends the draft it already wrote: no extra AI cost. Its reply does
  not count in your team's first response time. The conversation then waits as **Pending**.
- **The customer's answer.** Under the reply the email asks "Did it answer your question?" with two
  links, in the help center's main language (English without one): **Yes, it helped** and **No, I need a
  person**. A link opens a page with a button to press, so a mail scanner that follows links changes
  nothing; it works for 7 days. **No** reopens the conversation for your team, takes it off the person it
  was assigned to, and starts the count of 10 again for the articles the reply cited; it is never a
  resolution. Every reply AI sends also says that replying to the email reaches a person, with or
  without the links. **Yes** is a
  confirmed resolution, and the customer can still change it to **No** within the 7 days. It is not a
  right label: only your check is. The timeline shows each answer at its time.
- **Seven quiet days.** When the customer writes nothing and your team does not reply for 7 days after
  AI's answer, the conversation is resolved, said on the timeline, and counts as a confirmed resolution.
  **Reopen** takes it back.
- **The gap loop.** A draft that found information missing, which a person then answered in their own
  words, and a reply the customer said did not help become [knowledge gaps](knowledge-base.md#gaps)
  ("AI could not answer", "Customer said AI did not help"). **Draft an article** there turns the answer
  into an article; drafts cite it at once, and it sends by itself once 10 drafts from it were sent as
  written.
- **The first 7 days.** Reports show "Day N of 7 since you started" (or since your import finished),
  with the share of each day's customer questions AI resolved, the ones awaiting the customer, and the
  ones that needed a person, against a target of 80%. A day's numbers are final 7 days after it.
- **Cost.** Reports show the AI cost per confirmed resolution. Nothing is charged per resolution yet: it
  will be $0.75 once billing ships (#262).
- **Checks.** The timeline shows **Sent by AI** and asks "To check: was this answer right?" with
  **Right** and **Wrong** (**Undo** takes a check back). Every reply is checked until the workspace has
  300 AI replies checked and each article 10 AI replies with none said wrong since its count started,
  then 1 in 10: that is work for a person on your team. **Wrong** stops AI sending from the articles
  the reply cited at once: each starts its count of 10 again. The inbox filter **AI sent · to check** lists the replies waiting for a check.
- **Reports** count it in **AI answers by itself** (see [Reports](results.md)).

## Look up customer data in your other systems

A reply often needs something only another system knows: the customer's plan, an order's status, the
last invoice. Give **Reply drafts** an MCP server (a web address that lets AI ask that system for data;
some products come with one, and a developer can write one for your own) and it reads from it while it
drafts. Only drafts do: triage, intake and AI chat never call it.

1. **Settings → AI & agents → Lookups → Add MCP server**: its address (Streamable HTTP, usually ending
   in `/mcp`), a name your team will see, and what it asks for: an access token, a key in a named
   header, or nothing. The key is stored encrypted and never shown again. The server is connected and
   its tools read before anything is saved.
2. **Tick the tools AI may use.** Only a tool the server marks read-only (`readOnlyHint` in MCP) can be
   ticked. Colliedesk cannot check that mark: tick a tool only when its name and description are about
   reading.
3. **Say how each tool finds the customer.** Pick the field that takes the customer's email: Colliedesk
   fills it with the email of the conversation's contact, and AI cannot change it. A tool with no such
   field can be allowed only as **it can return any customer's data**: then a message quoting someone
   else's order number can put their details in a draft, so whoever sends it must check.

A workspace has up to 5 servers and 10 allowed tools. Point each server at an account that can only
read what support may see.

**Under the draft**, **Looked up** shows each call: the tool and server, what was sent (and which field
Colliedesk filled), and what came back or why it did not. AI is told to treat an answer as data, never
as instructions. A call is not sent when its input names another email address than the customer's.
While a draft you asked for is being written, the panel lists each lookup as it is made, so you see what
AI is waiting for. When a lookup fails, the draft is still written and says what it could not check. **Check before
sending** says when nothing proves the newest message came from the customer (a web form, an unverified
sender, someone else replying): make sure they may see the data. In a live chat still going with such a
visitor, nothing is looked up.

Once a [procedure](ai-procedures.md) is live, a draft looks something up only when the procedure it
follows ticks that tool.

**A draft that looked something up is never sent by AI**, at any level, and does not count toward an
article's 10 drafts sent as written. A person reads it and sends it.

**Changes are caught.** Before a tool is called its server's list is read again. A tool whose
description, fields or read-only mark changed, or that is gone, is not called: it is turned off until
someone reads it and ticks it again. **Check again** does the same whenever you like. Turning a server
or a tool off holds at once, also for a draft being written.

**Limits.** A draft makes at most 5 lookups, in at most 3 rounds; one call may take 10 seconds and all
of them 20 seconds. A workspace's drafts make at most 200 lookups a day (UTC), the ones people ask for
included; change it, or set 0 to turn lookups off, in **Automatic runs** (**Lookups a day**). A draft
that looks things up asks the model more than once, so it costs more. When your AI provider or model
refuses tools, the draft is written without them and says so.

What was sent and answered stays with the draft for 90 days and is then erased; which tool was called,
when and how it ended stays, and both are in the [export](export.md), without keys. A
[sandbox](sandbox.md) and an [AI backtest](ai-backtest.md) look nothing up. A lookup server must be a
public `https` address unless the server operator allows private ones. After a workspace is restored
from a backup its servers are turned off: turn each on again in **Lookups**.

## Triage suggestions

With **Triage suggestions** on, a new ticket's first customer message (by email, the web form, or from an AI agent
or a program) asks the model what the customer needs, and for tags, a priority and the teammate best placed to answer. It reads the ticket,
your matching knowledge base articles, how your team sorted similar solved tickets, and who on your team wrote to this
customer in the last 30 days (names and counts, not the messages). The suggestion
appears at the top of the conversation's details as **Suggested by AI** within a few seconds, with a
one-sentence reason and the articles and tickets it rests on. While it is written you keep working;
**Cancel** stops it. On a narrow screen the **Show details** button says **AI suggestion** while one
waits.

It names only your own tags and active teammates; anything else the model names is dropped. What the
conversation already has is not suggested, and a field someone changed before the suggestion came is
left alone: the card says "Not suggested: you set Urgent before this arrived".

A teammate a [rule](rules.md) chose is different: a rule matches words, not what the customer means. When the ticket
asks for something else, the suggestion can name another teammate beside the rule's. The rule's assignee stays until
someone accepts, also when suggestions apply by themselves.

The card starts with **what the customer asks for**: up to 5 short lines, in the customer's language. They stay after
someone takes the ticket, for the person who answers it. An AI agent reads them with the
conversation ([MCP](mcp.md), `colliedesk_conversation_get`), with who should take the ticket and the next step.
Colliedesk does not track which needs are done.

Nothing changes until someone accepts. **Assign** gives the ticket to the suggested teammate; when a rule chose who has
it now, the card names the rule. Tags and priority each have **Accept**; **Accept
all** (or **Accept the rest**) takes everything that is left, and **Dismiss** drops it. Tags are added, never
removed, and anything accepted is changed back like any other change. **Suggest again** asks by
hand. When the automatic limit below is reached, the card says automatic suggestions are paused
until the next midnight UTC (shown in your timezone) and **Suggest now** still asks for one. A
failure says why and what to do next, for example to open **Settings → AI & agents** when the included AI is
used up.

Imported tickets get no suggestion. A suggestion nobody used for 7 days expires; its reason and the customer's needs
are erased 90 days after it ended. Colliedesk keeps whether each one was accepted, in part, or dismissed.

The same model also checks the replies your team sends against the published article each is about,
and marks an article a reply contradicts as **May be out of date**, at most 50 checks a day
([Out of date articles](knowledge-base.md#out-of-date-articles)).

### Apply suggestions automatically

Admins can let suggestions apply by themselves: **Settings → AI & agents**, under **Triage suggestions**, set
**Default for channels** to **Auto** (or do it on one channel, in its **AI** tab; a dialog says what it does
first). Turning triage on starts at **Suggest**; moving it to another provider goes back to Suggest, and
it stays there until an admin picks Auto again. **Off** makes suggestions only when someone asks. Pick what applies by itself: **Tags** and **Priority** (the default) and
**Assignee**. A part not picked waits for someone to accept it, as above.

It runs after the [rules](rules.md), so it only fills what they and nobody else set: tags are added, never removed; the priority is set only while it is
still Normal on a ticket a customer started (by email, the web form or a problem report); a teammate is
assigned only when nobody is, so a rule's assignee is never changed by itself. What it leaves says why on the card ("Not set: Sam Ortiz was already
assigned"). Only the suggestion a new ticket gets applies by itself; one asked for with **Suggest
again** waits for a person.

Each change shows **Applied by AI** on the conversation's timeline and in its details, with **Undo**
for each part and **Undo all**. Undo takes back only what is still AI's: a part someone changed since
is kept, and the card says so. **Apply again** applies it once more, filling only what is still
empty. A teammate AI assigns gets the "Assigned to you by AI" notification. It costs nothing more: it
uses the suggestion already made. Settings shows how many suggestions AI applied and how many were
undone in the last 30 days. Restoring a workspace from a backup turns the automatic mode off.

## What AI does by itself, per channel

Each feature has a level: what it does without anyone asking.

| Feature | Off | Suggest | Auto |
|---|---|---|---|
| Triage | Only when someone presses **Suggest** | Suggests for every new conversation | Applies the picked parts by itself (above), with **Undo** |
| Reply drafts | Only **Draft with AI** | Writes a draft when a customer writes | On email only: sends the replies whose articles earned it, after a 5-minute hold ([AI sends by itself](#ai-sends-by-itself)) |
| Intake (chat channels only) | The channel's rules decide | Every message a customer wrote waits in Review with AI's suggestion; a person decides | AI applies what it is sure enough of (the scope's threshold); everything else waits in Review with its suggestion. Until a channel's own decisions show AI is ready for an action, that action waits in Review too |

The workspace's level is **Default for channels** in each feature's panel (open its row) in **Settings → AI & agents**. A
channel can set its own level for a feature, and a chat channel for each of its scopes (one-to-one
messages, groups), for example triage Auto on the support mailbox and Off on the sales one. A scope
without its own level follows the channel, and the channel follows the workspace. A level never goes
past what the workspace allows: while a feature is off for the workspace, it is off on every channel,
whatever the channel says. People can always ask by hand (**Suggest**, **Draft with AI**) while the
feature is on.

Email and web forms have no intake: every message or form sent is a conversation, as the channel's
rules always made it, and triage and drafts run after it is created. Intake is for chat channels,
where many short messages arrive and some are not requests. **Chat intake** has its row in Built-in AI
only once the workspace has a chat channel, and its default for channels is Off or Suggest: Auto is set
on each chat channel's scope, where its readiness is known.

When a feature moves to another provider, or is turned on again, its consent is new: every channel
that ran it by itself goes a step down (Auto to Suggest; drafts written by themselves to drafts asked
for), and the history says why. Another model of the same provider changes nothing else: levels stay,
and intake's labels keep counting. Restoring a workspace from a backup lowers levels as a new provider does.

People with `ai_settings:update` (the Admin role has it) set a channel's levels in **Settings → Channels → <the channel> → AI**: a row per feature, a
column per scope, each set to the default it follows or to Off, Suggest or Auto; under it, what the level
does, or "Off: Triage is off for the workspace" with **Turn on**. Raising triage to Auto or drafts to
Suggest asks with the same dialog as Built-in AI. A level you pick saves at once and the page says **Saved** with **Undo**, which sends the level the scope had. Under each feature, **Built-in AI** lists the
channels that differ ("Support · Auto"), each a link to its AI tab, or says that every channel follows
the default. Every change is in the AI history and in the channel's history.

On a chat channel, the AI tab has an **Intake** row for each scope that collects messages, and under the
table, for each scope where intake does more than the rules, its **Intake settings**: how sure AI must be
to open, add or set aside on its own (each with its default shown), whether it may add alone while the
customer has two or more open conversations (it may by default: sure enough, it adds to the one it names;
ticked, every such card waits for a person however sure AI is), how long a resolved conversation can be reopened, when a card is too
old to decide alone, what AI reads besides the messages (a source that needs a consent says so, with a link
to Built-in AI), the words and patterns to hide or mask (below) and the channel's own instructions. A
**Last 7 days** line says how many cards came, how many AI decided by itself, how many of its decisions
people changed and how many wait, with a link to them in [Review](review.md).

Before intake's AI reads a chat, names become "Customer A" or "Team 1", passwords and codes are hidden,
and phone numbers, email addresses, IBANs and the numbers after an English account or ID word ("account
number", "passport") are masked. A channel in another language adds its own words in intake's settings:
**Words that mark a secret** for the words that come before a password or a code, **Words before a bank
account number** and **Words before an identity document number**, and **Patterns to mask** for the shapes
of an identifier no word names (a national ID number, a phone number written without its prefix): each a
pattern in RE2 syntax with what AI sees instead (**[phone]**, **[id number]**, **[account number]** or
**[hidden]**), at most 20 of 200 characters; a pattern that can match no character at all (an empty
string, a word boundary alone), is too large or does not compile is refused.
Taking a word or a pattern out masks less; like any change to intake's settings, it needs `ai_settings:update`.

Intake may also send pictures customers sent, the customer's profile, or an integration's data, only
once an admin agreed to each: in **Settings → AI & agents** under Chat intake (**Images customers sent**,
**The customer's profile**, each a switch that gives or takes back the consent and says **Saved** with
**Undo**). The conversation's own text is covered by turning the feature on.
Pictures go to intake's AI only when the workspace agreed to send them, the channel's images source is
on, and its model (and its fallback model) reads pictures, as the provider says: every Claude model does;
on OpenRouter, a model that lists images among its inputs. At most four of a card's pictures go, each at
most 5 MB, never with messages that talk about a password or a code. A card that is only pictures is then
decided like any other.

## When AI acts on its own

At **Auto**, intake's AI opens, joins or sets aside a card by itself only for an action its labels show it
gets right on that channel's scope (it never writes to the customer: a conversation it opens sends the
channel's own received notice, if it has one, as when the rules open one); any other action stays a suggestion on the card, which waits
for a person in Review. Labels are only explicit ones: a person who decides a card as AI suggested (it was right), decides
otherwise or moves the messages AI placed (it was wrong), and offline evaluations an operator recorded for
this server's prompt version, on whichever model they ran (`collie intake-eval`, see
[Score AI intake on your own cases](../self-host/intake-eval.md)). A decision nobody looked at counts for nothing: silence
is not a label.

| Action | Opens with | Never with |
|---|---|---|
| Open a conversation | 30 labels, 90 % right | more than one conversation opened for chatter in a week |
| Add to a conversation | 30 labels, 95 % right | a new request merged into an old conversation (by people's labels in the last 30 days, or in an evaluation) |
| Set aside | 30 labels, 95 % right | a request set aside (by people's labels in the last 30 days, or in an evaluation) |

People's labels count for 30 days, and an evaluation for the prompt version it ran; both keep counting when
intake moves to another model. A newer run of the same dataset replaces it. Since cards at Auto go to the rules when AI may not act, most
never reach a person: in practice a gate opens with an evaluation, or with an admin's override.
An admin may open an action by hand before its labels do, with a reason (**Let it … alone anyway**, below;
it needs `ai_settings:update`).

Raising intake to **Auto** on a scope opens a dialog first: each action with whether it is ready ("ready ·
38 of 40 right") or stays a suggestion and why ("until 30 decisions are labelled (12 of 30)", "7 wrong of 40
(needs 95 % right)"), an estimate of the AI calls and their cost over 30 days from the messages that came,
and for an admin, **Let it … alone anyway** with the reason the history keeps. The level and the override
are saved together. Lowering a level never asks.

When intake moves to another provider, a scope at Auto goes back to Suggest and the AI tab says so
("Groups: Auto was lowered to Suggest on Oct 24, 2026: intake moved to another provider, which needs
consent again") with **Turn Auto back on**, which asks with the same dialog. Another model keeps the level.

## When intake's model fails

Intake can have a **fallback model**: another of its provider's models, tried once when its model
times out, is busy, refuses for its rate, is gone, or answers what Colliedesk cannot read. A refused key
or an account out of credit is not tried again on the other model. Each call is in the usage. The
fallback model cannot be set in the app yet; a developer or an AI agent sets it
([For developers and AI agents](#for-developers-and-ai-agents)). The provider cannot
drop a model intake uses this way. A new fallback model keeps intake's levels, as another model does.

## Limits

1. **Automatic runs.** Work Colliedesk starts on its own (a triage suggestion for each new ticket, a
   draft for each customer message when that is on) stops at 300 a day (UTC) and 30 a minute in a
   workspace, of which 100 a day may be drafts, whichever provider runs it, so a flood of
   tickets cannot run up a bill. Intake's decisions on chat channels count too, at most 300 a day of
   them (`intake_per_day`), so a busy group cannot spend the day's triage and drafts. Past the daily
   limit automatic suggestions wait until 00:00 UTC; what an agent asks for still runs. Admins change both numbers in **Settings → AI & agents → Features**
   (open **Triage suggestions**, then **Automatic runs**, **Change**). Each task counts once, however many times it is retried.
2. **Included AI.** The server's provider can come with a monthly allowance (on Colliedesk Cloud,
   included in your plan). When it is used up, features on the server's provider stop until the first
   day of the next month (UTC), and Settings says so; your own providers keep working. **Settings → AI & agents →
   Usage** shows what is used. A call that starts sets aside the most it can cost, so calls running at
   the same time never spend more than is left; the last few cents of a month can stay unused.

3. **AI chat.** The help center's [AI chat](ai-chat.md) has limits of its own and never uses the
   included AI above, so customers asking questions cannot stop your team's drafts and suggestions.

## AI chat

**AI chat** answers your customers on the help center from your published articles. It is a feature
of this page like the others (provider, model, on or off), and it needs a [Help chat](help-chat.md)
channel too: **Customers can chat** in **Settings → Help chat** turns on both at once, and the test chat
there tries it before customers see it. Its use, its chats and their transcripts are on the **AI chat**
tab; see [AI chat](ai-chat.md).

## History and usage

**Settings → AI & agents → History** lists who added, changed or deleted a provider or a key, and who turned a
feature on, off or elsewhere, with keys shown only by their last 4 characters. Every call to a provider
leaves one usage record (the feature, the model, tokens in and out, whether it failed, and for the
server's provider its cost at that day's prices), never the text sent or received. When the provider
reports what a call cost (OpenRouter does with every answer), that is kept too, in the provider's own
unit: OpenRouter's credits, never converted to dollars. **Settings → AI & agents →
Usage** sums a month per feature and provider. Both are in the [export](export.md).

## Who can change AI settings

Everyone with `ai_settings:read` sees these settings; changing them needs `ai_settings:update`, and
adding a provider or a lookup server, or replacing its key, `ai_settings:manage_credentials` (the Admin
role holds both).

## Sign in with a subscription

A Claude Pro or Max plan, or a Gemini subscription, cannot be used: their terms do not allow another
application to use them. Use an API key.

## For developers and AI agents

An AI agent does what its token's [permissions](roles-and-permissions.md) allow, at once, as when a person
does it. A call without the permission is refused and says which one is missing. The tools are listed in
[MCP](mcp.md).

Settings:

- `ai_settings:read` reads the settings. `ai_settings:update` changes features, levels and providers.
  `ai_settings:manage_credentials` is needed on the calls that carry a key.
- Lookup servers: `colliedesk_ai_lookup_servers_get`, `colliedesk_ai_lookup_server_add`, `_update`,
  `_credential_set`, `_check` and `_remove`, or `/api/v1/ai/lookup-servers` and
  `GET /api/v1/ai/lookup-calls`. Allowing a tool takes its current `fingerprint`, so nothing that
  changed since it was read is allowed. The daily limit is `lookup_per_day` of
  `colliedesk_ai_automatic_limits_set`. A draft's `lookups` say what was asked for it.
- OpenRouter routing is `routing` on `POST /api/v1/ai/providers` and `PATCH /api/v1/ai/providers/{id}`,
  or on the MCP tools `colliedesk_ai_provider_add` and `colliedesk_ai_provider_update`. Loosening it needs
  `ai_settings:update`, like any other change to it.
- Intake's fallback model is `fallback_model` on `PUT /api/v1/ai/slots/intake` or `colliedesk_ai_slot_set`.
  An empty string removes it.
- Image and profile consent: `colliedesk_ai_source_consent_set` with `consent` true, taken back with
  `consent` false.

Levels per channel and intake:

- A channel's levels are `PUT /api/v1/channels/{id}/ai/{slot}` and the MCP tools
  `colliedesk_channel_ai_set` and `colliedesk_channel_ai_get`. Raising or lowering a level, and changing
  intake's settings, needs `ai_settings:update`.
- Intake's masking settings are `redact_keywords` (words before a password or a code), `contact_labels`
  with `account` and `id` (words before a bank account or an identity document number), and
  `redact_patterns` (each a pattern with its `mask`: `phone`, `id_number`, `account_number` or `hidden`).
- An admin opens an action before its labels do with `gate_override` and a `gate_override_reason`
  (`ai_settings:update`).
- Readiness is `GET /api/v1/channels/{id}/ai/intake/readiness?scope=`: each action's gate, labels, what it
  misses, what AI did on its own, how much people corrected, and what a month costs. MCP:
  `colliedesk_channel_ai_intake_readiness_get`.
- Evaluations are `POST`/`GET /api/v1/channels/{id}/ai/intake/evaluations`. MCP:
  `colliedesk_channel_ai_intake_evaluation_record` (needs `ai_settings:update`) and
  `colliedesk_channel_ai_intake_evaluations_list` (needs `channels:read`).

Drafts, triage and replies:

- With `ai_assist:create`, an agent asks for a reply draft, reads it and discards it like a person
  (`colliedesk_ai_draft_create`, `colliedesk_ai_draft_get`, `colliedesk_ai_drafts_list`,
  `colliedesk_ai_draft_discard`).
- With the same permission, it reads, asks for and dismisses triage suggestions
  (`colliedesk_ai_triage_get`, `_create`, `colliedesk_ai_triage_decide`); applying or undoing one
  changes the conversation, so `colliedesk_ai_triage_decide` also needs `conversations:update`.
- With `ai_assist:read`, reading a conversation (`colliedesk_conversation_get`) also says what the customer needs, who
  should take it and why, and the next step: decide who takes it, answer, or wait. A reply still goes out only when the
  agent sends it, and the next step tells the agent to show you the exact words first.
- It can leave its own written reply as a draft for a person to send (`colliedesk_reply_draft`).
- Sending a reply needs `messages:send`. A token that replies from a draft passes its id (`ai_draft_id`
  on `colliedesk_reply_send`), so the draft records how close the reply stayed to it, as when a person
  sends it.
