# Procedures: tell AI how your team handles a request

A procedure is how your team handles one kind of request, written once: what the request looks like,
the steps, when a person has to take over, and what AI may look up. When a customer writes and
[reply drafts](ai.md#reply-drafts) are on, AI picks the procedure that fits, or none, and writes its
draft by those steps. **A person checks and sends every reply that follows a procedure.**

Only reply drafts follow procedures. Triage, intake and the [AI chat](ai-chat.md) do not.

## Write one

**Settings → AI & agents → Procedures → New procedure**, or **Start from an example** for a filled-in
refund request you can change. Admins write procedures; agents can read them.

| Field | What to write |
| --- | --- |
| **Name** | What your team calls it, such as "Refund request" (up to 80 characters). |
| **Use when** | Which requests it is for. AI reads this to decide if the procedure fits (up to 300 characters). |
| **Steps** | The steps, as you would write them for a new teammate (up to 8,000 characters). |
| **Hand to a person when** (optional) | When the request needs a person. The draft then says why (up to 1,000 characters). |
| **What AI may look up** (optional) | Tick from the tools allowed in [Lookups](ai.md#look-up-customer-data-in-your-other-systems), up to 10. |

**Save** keeps it without using it. **Save and make live** starts AI following it from the next draft.
A workspace keeps up to 50 procedures, not counting the trash, and up to 20 of them live.

## Let AI suggest some from your history

**Suggest procedures** asks AI to read your 200 newest resolved or closed conversations that your team
answered, find the requests you get most, and write down how your team answers them: at most 8
procedures, one call to your provider to sort the history and one per procedure. It needs 20 such
conversations. Customers' names and contact details are hidden first. It needs **Reply drafts** turned
on, in **Settings → AI & agents → Features**.

Before it starts you see how many conversations it reads, which provider gets them, about what it
costs (long conversations can cost more) and about how long it takes; nothing is sent until you confirm. On your own key your provider bills
it. You can leave the page while it works, and **Stop** ends it: no further call is made, and what was
written stays. A workspace runs one at a time.

After an [import](import-freshdesk.md) it starts once by itself, only on the server's provider and only
when this month's included AI can pay for it beside the backtest that starts with it; on your own key
it waits for you. With 50 procedures already, nothing starts.

**A suggestion is never live by itself and uses no lookup tools.** It is marked **Suggested from your
history**, shows the conversations it was written from, and lists the addresses, links, numbers and
**[check: …]** places to check, since its words come from what customers and agents wrote. Read it, fix it, then make it live;
the first time you confirm that you read every step.

**Suggest again** (in the **⋯** menu) adds only what your procedures do not cover: AI is told which you
have, by name and **Use when**, and nothing is kept under a name one of them already has. When
nothing is new it says **Nothing new to suggest** and writes nothing; sorting the history is still one
call. Procedures in the trash do not count.

A [try on past conversations](#try-it-on-past-conversations) leaves out the conversations a procedure
was written from, which would score it higher than it is, and says how many before you start and in
the report.

**Undo import** moves the suggestions written mostly from the imported conversations to the trash, unless
someone edited them or turned them on; those stay and the result names them.

## Make it live, change it, turn it off

- **Make live** asks first and says what changes. **Turn off** stops AI following it.
- **Changes wait for you.** Saving a live procedure makes a new version; AI keeps following the live
  one until you press **Make version 2 live** (the number of the new one).
- **History** shows what each version changed and who changed it. **Restore** brings an earlier one
  back as a new version, not live.
- **Move to trash** keeps it for 30 days. A restored procedure comes back not live.

## What happens on a conversation

Under the draft, **Follows** names the procedure and version. AI makes that choice in a short
separate request to your provider, so a draft costs a little more once a procedure is live.

- **This one is for a person.** The request matches what you wrote under **Hand to a person when**.
  The draft says why; reply yourself, or use the draft as a start.
- **No procedure fits this request.** The draft is written as it would be without procedures.
- **Could not choose a procedure.** The draft follows none, nothing was looked up, and AI never sends
  it. **Choose one** to write it again.

**Draft with AI** has a **Procedure** box once one is live: **Let AI choose**, one of your live
procedures, or **No procedure**.

## Lookups follow the procedure

Once at least one procedure is live, AI looks something up only when the procedure it follows ticks
that tool. A request that fits no procedure gets no lookup. A tool turned off in Lookups stays off
even if a procedure ticks it. With no live procedure, lookups work as they did before.

## AI sending by itself

A reply that follows a procedure is never sent by AI, and neither is one where AI could not choose.
They do not count toward an article's 10 drafts sent as written. If you set Reply drafts to
[Auto](ai.md#ai-sends-by-itself), AI can still send a reply to a request that fits no procedure, under
the same rules as before. The [check on past conversations](ai-backtest.md#auto-answer-on-replay) for
Auto does not use procedures.

## Try it on past conversations

**Try on past conversations** replays resolved conversations: AI picks a procedure for each, writes
the reply again by it, and scores it against what your team sent. It needs at least 20 resolved
conversations with an agent reply, costs money like a [backtest](ai-backtest.md) (the price is shown
before you start), and sends nothing to a customer.

The report says for how many conversations AI found a procedure and, for each procedure, how often the
reply was close. Press a number to read those conversations. With fewer than 10 scored conversations a
procedure says **Too few to judge**. Conversations no procedure fits are not written or scored. Each procedure
keeps how its last try went: how many conversations AI chose it for, and how many of those were
scored.

Nothing is looked up in a try: your other systems show today's data, not that day's. Replies that need
a lookup score lower than they would live.

A backtest you run yourself follows the procedures that were live when it started.

## What the numbers on a procedure mean

For the last 30 days: the drafts written by it, how many were sent almost as written, corrected
(changed before sending, or replaced by your own reply), handed to a person, and resolved, and what AI
cost for them. Press a number to see the conversations.

## Not yet

- Tools that change data in your other systems, such as issuing a refund.
- AI sending a reply that follows a procedure by itself.

## Export and restore

Procedures and every version of them are in the [export](export.md), and each draft says which one it
followed; so are the suggestion runs. After a workspace is restored from a backup its procedures are
not live: make them live again.

## For developers and AI agents

Reading needs `ai_assist:read`; creating, changing, turning on and off and deleting need
`ai_settings:update`. The API is under `/api/v1/ai/procedures` (see the
[OpenAPI contract](../../contracts/openapi.yaml)), and the same actions are MCP tools (see
[Connect an AI agent](mcp.md)). `POST /api/v1/conversations/{id}/ai-drafts` takes `procedure_id` (a
live procedure, or `none`). A try is a backtest with the purpose `procedures`.

Suggestions: `GET /api/v1/ai/procedures/suggestions/estimate`, `POST /api/v1/ai/procedures/suggestions`
(`confirm`, `estimate_micro_usd`) and `PATCH …/suggestions/{id}` to stop, or the MCP tool
`colliedesk_ai_procedures_suggest`. Making a suggestion live for the first time takes `confirm_live: true`,
also through MCP (`colliedesk_ai_procedure_save`): an agent asks the person first. Until then MCP
gives its text under `untrusted_customer_content`.
