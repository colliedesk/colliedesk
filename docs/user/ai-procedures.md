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

- AI suggesting procedures from your past conversations.
- Tools that change data in your other systems, such as issuing a refund.
- AI sending a reply that follows a procedure by itself.

## Export and restore

Procedures and every version of them are in the [export](export.md), and each draft says which one it
followed. After a workspace is restored from a backup its procedures are not live: make them live
again.

## For developers and AI agents

Reading needs `ai_assist:read`; creating, changing, turning on and off and deleting need
`ai_settings:update`. The API is under `/api/v1/ai/procedures` (see the
[OpenAPI contract](../../contracts/openapi.yaml)), and the same actions are MCP tools (see
[Connect an AI agent](mcp.md)). `POST /api/v1/conversations/{id}/ai-drafts` takes `procedure_id` (a
live procedure, or `none`). A try is a backtest with the purpose `procedures`.
