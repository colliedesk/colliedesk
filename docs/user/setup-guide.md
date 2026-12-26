# Setup guide

A new team gets a **setup plan**: the steps it takes to receive and answer customer email, built from what the
team said about itself. The plan is at `/setup`; **Quick start**, the ring icon beside your workspace name at the
top of the sidebar, carries the same steps on every page.

## About your team

Right after a new team signs up on Colliedesk Cloud, `/setup/about/agents` asks two questions on one screen:

| Question | Answers |
|---|---|
| How many people answer support? | A number from 1 to 1000; **1**, **2–3**, **4–6**, **7–10** and **11+** fill in the first number of their range, which you can change |
| What do you use for support today? | Freshdesk, Help Scout, Zendesk, Only an email inbox, Something else |

One answer is enough. **See your plan** saves what you answered; **Skip** goes straight to the plan. **Edit
answers** on the plan opens the screen again with every answer you gave, also those below; empty the number or pick
**No answer** to clear one. A self-hosted workspace has the same screen at `/setup/about/agents`; nothing opens it on its own there.

Tickets a month, the month your current plan renews and what hurts most are asked, all optional, when you ask us
to [move your data](#move-my-data-for-me).

## Your setup plan

`/setup` is the plan: the first screen after About your team, and where **Open your setup plan** in Quick start
and in Settings → Account → Preferences leads. It shows:

- Your answers said back in one line, for example "5 agents, moving from Freshdesk, renewal in December.", with
  **Edit answers**. With no answer yet it says "Tell us about your team to tailor this plan." with **Answer 2
  questions**; the steps are there anyway.
- **Send your first reply now**, with **Send yourself a test message**, once the workspace has a mailbox set up
  (a Colliedesk Cloud workspace has one from the start) that is on and has no problem, until your first reply went out or **Answer your first
  email** is dismissed. It opens a conversation from your own address to answer.
- How far the plan is ("2 of 6 done · 1 dismissed") and a bar with one segment per step.
- The steps in order, each with where it stands: to do, running (a dashed ring: an import running or a move
  asked for, an invite sent, an address waiting for its first email), **Done**, **Needs attention** or
  **Dismissed**. The step to do next has **Start**; the others show the minutes they take. Each name opens the
  step's screen of the [setup flow](#setup-flow). On a server without forwarding addresses the email step
  shows no minutes, because someone has to [set up a forwarder](email-channel.md#on-your-own-server-the-inbound-url) first.
- **Move my data for me** while your history is still to move (below).
- **Try more**: **Turn on AI drafts**, **Set reply targets** and **Connect your AI agent**, which never hold the
  plan back.
- **Open the inbox**. Once every step is done or dismissed, the plan says "Your plan is complete." and
  **Open the inbox** is the main button.

The steps follow your answers:

| Step | In the plan | Done when | Opens |
|---|---|---|---|
| **Receive customer email** | Always | The email channel works, and a customer's email arrived through your support address or a [forwarding check](email-channel.md#2-forward-its-mail-to-colliedesk) came back through it. Until then the step reads "Waiting for the first email". Your own test message, Gmail's forwarding confirmation and mail that arrived under an earlier support address do not count. | `/setup/email` |
| **Import from Freshdesk** (**Import from Help Scout**, **Move your Zendesk data**, **Move your data**; **Import your history** before you named a help desk) | Unless you answer "Only an email inbox" | An import finished and was not undone. While one runs it reads "Importing"; once you asked us to move your data, "Requested on Dec 2. We will email you." | `/setup/import` |
| **Invite your team** (**Invite your teammate**, **Invite your 4 teammates**) | Unless you answer 1 person | As many teammates joined as you said you have besides you ("1 of 4 joined"); without an answer, one. | `/setup/invite` |
| **Add a saved reply** | Always | The team has a shared saved reply, an imported one too. | `/setup/saved_replies` |
| **Add reason tags** | Always | The workspace has three tags, imported ones too. | `/setup/tags` |
| **Answer your first email** | Always | A reply was delivered to a customer. A note does not count, and neither does a reply marked "Delivery failed". The reply to your own test message counts. | `/setup/first_reply` |
| **Turn on AI drafts** | Try more | Reply drafts are on (Default for channels: Suggest). Without built-in AI on the server and no provider of your own it is left out. | `/setup/ai_drafts` |
| **Set reply targets** | Try more | Response targets are on. | `/setup/reply_targets` |
| **Connect your AI agent** | Try more | An AI app is connected with OAuth, or an agent token is live. | `/setup/agent` |

**Dismiss** in a step's menu (**⋯**) sets it aside for the whole team: it reads **Dismissed**, counts as done, and
the flow passes over it. **Bring back** in the same menu returns it with its real state. A done step has no menu.

### Move my data for me

On Colliedesk Cloud the plan offers **Move my data for me** while the import is still to do. It opens a form on
the page: the help desk (your answer, else Freshdesk), its address for Freshdesk or its name for another one,
times that suit you and, if you like, your tickets a month, the month your current plan renews and what hurts
most. **Send to Colliedesk** saves those answers and emails the request to Colliedesk support with them;
we email you within one working day. The plan then says when you asked, and so does the import step. For Help
Scout, Zendesk or another help desk, the import step is this form, already open (on a server of your own, Help
Scout's step links to the CLI importer instead). It needs `billing:manage`; anyone else reads "Ask an admin to
request the move." See [Plan and billing](billing.md).

## Quick start

Quick start is on every page while a plan step is left. Its name says how many ("Quick start, 4 steps left"),
and an amber dot on it says a plan step is among them. Each step is read again every time, so a step that comes
undone (an import that is undone, or the only teammate deactivated) brings it back.

Press it to open the checklist under it; press it again, press **Esc** or click elsewhere to close it.
Nothing floats over the conversation list: the checklist opens only when you ask.

- The head: **Get *your workspace* ready**, how many steps are done (for example "2 of 9"), a bar with one
  segment per step, the done ones in green, and **Open your setup plan**.
- **Set up**: the plan's steps, in its order. **Try more**: the three offers.
- A done step is ticked and struck through; a dismissed one reads **Dismissed**. The next step to do is
  highlighted. A step still to do shows the minutes it takes and a **⋯** menu with **Dismiss** (**Bring back** for
  a dismissed one).
- **Skip these** beside **Try more** leaves those steps out of the list and the count; **Show these** brings them
  back. Your browser keeps this choice.
- Once the plan is complete, the icon goes. In the folded sidebar it sits under the logo; on a phone, in the top
  row beside the logo.

The step that fits your sign-up goal is marked as the recommended one. A team that signed up to let AI agents
draft or send replies starts with **Connect your AI agent**: it is first, recommended and highlighted until an AI
agent is connected.

## Setup flow

The setup flow shows one step per screen, full screen, and you do the step on that screen. **Start** on the plan
opens the next step; each step's name on the plan opens it too, a dismissed one as well.

Each screen shows:

- At the top: your workspace name and the address you are signed in with, and **Exit setup** (the
  cross on the right), which opens the inbox.
- Where you are ("Step 3 of 9 · Team") and the step's title. The step your sign-up goal recommends is marked
  **Recommended**.
- The step itself, the same form as in Settings:
  - **Receive customer email**: your support address and how its mail reaches Colliedesk. After you
    save the address, the setup continues on this screen. Mail always arrives by forwarding. To send
    replies from your own mailbox, **Connect Gmail** or **Connect Microsoft 365** signs in with
    Google or Microsoft (permission to send only) and brings you back to this step, which says
    whether it worked. When it did not, it says why; a Microsoft 365 account that needs its admin's
    approval gets the approval link to send them.
  - **Import from Freshdesk**: the [import](import-freshdesk.md), without leaving the flow.
  - **Turn on AI drafts** ("Let AI draft your replies"): an example of a conversation in Today with
    its draft ready (only a picture: its buttons do nothing), how drafts work, what is sent to the AI
    provider and what it costs. The numbers are the server's estimate, as in Settings → AI & agents:
    about how many automatic drafts half of your plan's included AI covers this month, and at most how many
    a day. What is sent and what it costs name the provider the drafts will actually use. **Turn on AI
    drafts** makes the same call as Settings → AI & agents: Reply drafts with **Default for channels** set
    to **Suggest**, keeping the provider, model and effort the feature already has; when it has none, the
    server's built-in AI if it offers drafts, else your own provider. A feature left on built-in AI that the
    server no longer offers for drafts turns on with your own provider, and the step names that provider. It records your consent, as Settings →
    AI & agents does (History). Triage suggestions are not turned on here. **Turn off** sets **Default for
    channels** back to **Off**, as Settings does; drafts on request stay as they were. When the AI settings
    cannot be read, the step says why, with **Try again**. With no import and no published help center article, a note says drafts have little to read
    yet; turning on still works. On a server without built-in AI, **Add a provider** opens Settings →
    AI & agents in a new tab, and you can skip the step. When the server cannot store API keys either, the
    step says so and who can fix it, and its button goes to the next step.
  - **Set reply targets** ("Choose when a reply is due"): three presets side by side, each with the
    reply and resolve target of every priority. A day is one business day of the hours the preset applies
    with: 9 hours for 09:00 to 18:00, 12 hours for 08:00 to 20:00. When days differ, it is the length most
    open days have (the longest on a tie). The table below is in 09:00 to 18:00 days.

    | Preset | Urgent | High | Normal | Low |
    |---|---|---|---|---|
    | **Within the hour** | 15 min / 2 h | 30 min / 4 h | 1 h / 1 day | 4 h / 2 days |
    | **Same day** | 1 h / 4 h | 2 h / 1 day | 8 h / 3 days | 1 day / 5 days |
    | **Next business day** | 4 h / 1 day | 1 day / 2 days | 1 day / 3 days | 2 days / 5 days |

    The preset that fits is chosen for you. It comes from the median first reply of the conversations you
    imported that were opened in the last 30 days: up to 1 hour is **Within the hour**, up to 8 hours
    **Same day**, longer **Next business day**, tagged "Fits your history". With no such history, or while
    the import still runs, **Same day** is tagged "Suggested". The main button names the preset, for
    example **Use Same day**. It saves the targets, turns them on with business hours Monday to Friday,
    09:00 to 18:00 in the workspace's timezone (your own hours, as Settings → Response targets has them when
    the button is pressed: a preset never replaces them), sets **Due soon** to 30 minutes, and opens the next step. The example rows of
    Today and the worked example count in those same hours. The line under the presets says which hours: "Will set these business hours: …" when none are saved,
    "Uses your saved business hours: …" when Settings already has some (they are not in effect until measuring is on). Settings → Response targets names the same hours while targets are off. The choice follows the suggestion, for
    example when an import ends, until you pick a preset yourself. When someone else saved the targets in
    between, the save is refused, the step reads them again, and the next press saves. Targets start with
    the next new conversation.
    Change any of it later in Settings → [Response targets](response-targets.md).
  - **Connect your AI agent**: the ways to let Claude, ChatGPT, Cursor or another AI app work the inbox
    as you, the ones without a key first. On Colliedesk Cloud, **Add to Claude** opens Colliedesk in
    Claude's connectors directory in a new tab: choose **Connect** there, then **Allow** on the Colliedesk
    page that opens. For any other app, and on a server of your own, the step shows this server's MCP
    address with **Copy**: add it in the app as a custom connector (a remote MCP server) and leave any
    token field empty; the app opens a Colliedesk page where you sign in and choose **Allow**. **Use an
    agent token instead** opens the same card as Settings → AI & agents → External AI agents, with a
    token and the steps for each app, for an app that cannot sign in with OAuth. **Add to Claude** and the
    address appear once the step has read the server's settings. Once an AI agent
    is connected to the workspace (by you or a teammate), the step says so and links to your
    **Connected AI apps** (Settings → Account) and, if you can see them, the agent tokens (Settings → AI &
    agents), where you disconnect or revoke yours. A token you create here counts at once; otherwise the
    step reads the connection again every 5 seconds, so it follows what you allow in the other tab.
  - **Invite your team**: invite several teammates by email at once, as in **Settings → Members → Invites**
    ([Invite your team](invites.md)). Links you make yourself stay on screen until you leave the step.
  - **Add a saved reply**: three examples (**Thanks, we're on it**, **Ask for details**, **How refunds work**) fill
    the title and text, which you can change; **Save reply** saves it for the whole team at once. The team's
    saved replies are listed, imported ones marked **Imported**, with a link to Settings → Saved replies.
  - **Add reason tags**: five suggested tags (`billing`, `bug`, `how-to`, `account`, `feature request`) made with
    one press each, and a box for any other. A second press on a tag made here takes it back; a tag you had before
    is marked and left alone. The step counts toward three ("2 of 3 tags") and lists your tags, with a link to
    Settings → Tags.
  - **Answer your first email**: **Send yourself a test message** opens a conversation from your own
    address. Answer it, and the reply is emailed to you. Without a support address yet, **Set up email
    first** is the main button: the email setup offers the test message as soon as the address is saved.
    **Open the inbox** is there too: conversations come in with your email or your import, and you answer
    one from the inbox.
- A main button that names the step it opens (for example **Next: Import from Freshdesk**, and
  **Finish setup** on the last step), **I'll do this later** and **Back**. On the AI drafts and reply
  targets steps the main button does the step (**Turn on AI drafts**, **Use Same day**). The email setup has a
  **Continue** of its own: it moves between the parts of that setup only.

The main button works once your own part of the step is done, as the server reports it: the address saved
and able to receive ("Waiting for the first email"), an import read or running, an AI agent connected, an
invite sent, a reply sent. Skipping the forwarding in the email setup, or answering a test message first, also
opens the next step, unless the mailbox broke (a lost Gmail sign-in, paused sending). Until then, a line under the step says what is missing. What others do next (the first customer
email, a teammate joining) does not hold you back. The screen checks again every 5 seconds.

**I'll do this later** goes to the next step without waiting; a dismissed step is passed over. After the last
step, a summary lists every step with where it stands (Done, its waiting state, or To do), and each dismissed
one with **Bring back**. Each step that is not done links back to its screen. **Open the inbox** ends the flow.

On a phone the flow is the same single column, and every button is large enough to tap. On the AI drafts
and reply targets steps the buttons stay pinned at the bottom of the screen, and the presets stack.

## Who sees it

- **Admins** see every step of the plan and the three offers.
- **Everyone else** sees only the steps their roles can take, in Quick start and in the setup flow:
  email and the import need `channels:update`, AI drafts `ai_settings:update` and `ai_settings:read`
  (to read the AI settings), reply targets `workspace:update`, inviting `team:invite` and `team:read` (to list the invites and the roles), as in
  Settings. **Revoke** on a pending invite needs `team:revoke`.
  Answering the first email and connecting an AI agent are everyone's steps: an app connected with OAuth
  acts as you, with what your roles allow. **Use an agent token instead** shows only to someone who may
  create tokens (`team:create_tokens`) or revoke them (`team:revoke`), or who holds a token already.
- To hide Quick start for you only, open **Settings → Account → Preferences** and turn off **Show the setup guide**; turn
  it on to bring it back (with **Try more**, if this browser skipped it). Other team members keep their own choice.
  **Open your setup plan**, under it, opens the plan whether the guide shows or not.
- On Colliedesk Cloud, the person who signed up gets a few emails from Chinh during the trial. **Emails from Chinh
  about your trial** in the same Preferences turns them off (all but the notice two days before the trial ends),
  and on again; the link at the end of those emails opens it. After the trial ended it is on the locked screen
  too.

Quick start refreshes when the inbox changes; it does not poll on its own.

## Brand-new inbox

An empty inbox says so in the list and, in the centre pane, offers the step Quick start highlights as its one
main button: each opens its own step of the setup flow (`/setup/import`, `/setup/email`), never the top of Settings.
Once a mailbox exists it also offers **Send yourself a test message**: it puts a first conversation in the inbox
so you can answer it. Quick start's amber dot points at what to set up first. See [Inbox](inbox.md).

The web app reports two [usage events](telemetry.md) about the setup guide: `onboarding_step_started` and
`onboarding_step_completed`, each with the step name only.

## For developers and AI agents

- `GET /api/v1/workspace/setup` returns the setup plan: `plan` (the plan's step keys in order), `summary` (the
  answers said back, or `null`), `answers`, `migration_request` (the latest Move my data for me, or `null`), and
  every step with its `status` (`not_started`, `running`, `done`, `needs_attention`, `dismissed`), its `progress`
  (`{done, total}` for the invite and the tags) and its names and states (`email`: `none`,
  `waiting`, `working`, `needs_attention`; `import`: `none`, `running`, `done`; `ai_drafts`: `none`,
  `on`, `nothing_to_read`, `unavailable`; `reply_targets`: `none`, `on`; `agent`: `none`, `connected`;
  `invite`: `alone`, `invited`, `joined`; `saved_replies` and `tags`: `none`, `added`; `first_reply`: `none`,
  `sent`), `complete` (every step of the plan done or dismissed: AI drafts, reply targets and an AI agent never
  hold it back), the `recommended` step (`agent` for
  the AI agents sign-up goal), the reply targets presets (`reply_target_presets`, in business minutes), the hours they apply
  with (`reply_target_hours`: `kept` when they are the workspace's own, `day_minutes`, `hours`) and the
  one that fits (`reply_target_suggestion`). The suggestion is `null` when reply targets are on or the
  caller may not change them (`workspace:update`): the median is read only when someone can use it.
  The MCP tool is `colliedesk_setup_progress_get`.
- An AI agent does the AI drafts and reply targets steps with these tools: `colliedesk_ai_slot_set` (slot
  `draft`, enabled, `default_level` `suggest`, with source `server` when the server's built-in AI offers
  drafts, else source `provider` with the `provider_id` of one of the workspace's providers; a slot that
  already has a source keeps it) and `colliedesk_response_targets_set` with a preset's targets, enabled,
  `warn_before_minutes` 30 and the hours of `reply_target_hours`.
- `PATCH /api/v1/workspace/onboarding` records the About your team answers (`agent_count`, `current_tool`,
  `tickets_per_month`, `renewal_month` as `YYYY-MM`, `pain`); `null` clears one and `{}` records that the
  questions were skipped. It needs `workspace:update`. The MCP tool is `colliedesk_onboarding_answers_set`.
- `PUT` and `DELETE /api/v1/workspace/setup/steps/{step}/dismissal` dismiss a step and bring it back; both answer
  the setup progress and need `workspace:update`. The MCP tool is `colliedesk_setup_step_dismiss`.
- `PUT /api/v1/agents/me/trial-emails` with `{"subscribed": false}` turns the trial emails off for the caller
  (`trial_emails` in `GET /api/v1/auth/me`). The MCP tool is `colliedesk_my_settings_set` with `trial_emails`.
- `PUT /api/v1/agents/me/setup-guide` with `{"hidden": true}` or `{"hidden": false}` hides or shows
  the guide for the caller. The MCP tool is `colliedesk_setup_guide_set`. `GET /api/v1/auth/me`
  returns `setup_guide_hidden`.
