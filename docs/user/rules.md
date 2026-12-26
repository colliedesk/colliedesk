# Rules: route new conversations, and act on ones that waited

A rule assigns a conversation, adds tags, and sets its priority and status. There are two kinds, each in
its own group in **Settings → Rules**:

- **On arrival**: the rule looks at a customer's message as it opens a new conversation and, when it
  matches, acts on it. For example: mail from `acme.com` goes to Ana with the `billing` tag and high
  priority. A reply on a conversation that already exists, and every conversation already in the inbox,
  stay as they are.
- **After a wait**: the rule acts on a conversation that has waited too long. For example: a
  conversation waiting on the team for more than 24 hours goes to the team lead as Urgent. See
  [Rules after a wait](#rules-after-a-wait).

## Add a rule

Open **Settings → Rules** and select **New rule** (or **New rule on arrival** in an empty group).

1. Under **Runs**, keep **On arrival**. For a rule after a wait, see
   [Add a rule after a wait](#add-a-rule-after-a-wait).
2. **Name** the rule, for example `Billing → Ana`. Names are unique in the workspace, ignoring case.
3. Under **When a customer opens a conversation**, add 1 to 10 conditions and choose **Match**:
   every condition (all), or one is enough (any).
4. Under **Then**, choose what the rule does: **Assign to** a team member, **Add tags** (up to 10),
   set the **Priority**, set the **Status**. Choose at least one.
5. Select **Add rule**. A new rule goes at the end of its group.

A rule keeps its kind: to run it the other way, add a new rule.

### Conditions

Every condition ignores upper and lower case.

| Condition | Matches when |
| --- | --- |
| **From address is** | The sender's address is exactly this one, such as `ana@example.com`. |
| **From domain is** | The sender's domain is this one or a domain under it: `example.com` matches `ana@example.com` and `ana@eu.example.com`, not `ana@badexample.com`. |
| **Sent to** | The mail went to this address: the email channel's own address, or any To or Cc address. Web forms, help chat, Zalo and problem reports have none, so a Sent to condition never matches them. |
| **Subject contains** | The subject contains these words. |
| **Message contains** | The text of the customer's first message contains these words (the first 64 KB of it). Messages collected into one conversation are read together. |

**From address is** and **From domain is** read the address the customer gave when the conversation
opened. A [help chat](help-chat.md) customer who asks for a person live usually gives an email after the
chat opens: by then the rules have run, so match those chats by **Message contains** instead.

Each value is 1 to 200 characters.

## Order: the first match wins

Rules on arrival are checked from the top. The first rule that is on and matches applies, and no other
rule runs on that conversation. Move a rule with the up and down arrows on its row, or **Move to top**
in its menu. Each group has its own order: a rule moves within its group.

A rule that is off is skipped. Turn it on again when you need it.

## What a rule does

- **Put in group**: the conversation goes to that [group](groups.md). An open or pending conversation whose
  assignee is not in the group becomes unassigned, unless the rule also assigns it to someone active, or
  resolves or closes it.
  A rule whose group was archived still does the rest, and says on the conversation and in the list that it
  skipped the group.
- **Assign to**: the person sees the conversation under **assigned to you**, as when AI assigns one.
  A rule whose person was deactivated still does the rest, and says on the conversation and in the
  list that it skipped the assignment.
- **Add tags**: added to any tags the channel or a command already set. A tag deleted from the
  workspace leaves the rule; a rule with nothing left to do says so.
- **Priority** and **Status**: a rule on arrival runs after the channel's defaults, a chat command and
  the choice a person made in the [review queue](review.md), so what the rule sets wins. A status set by a
  rule never messages the customer and asks for no rating. When a rule sets Spam, Resolved or Closed,
  the customer gets no "we received your message" notice either. A rule that resolves or closes does not wait for a
  [needed conversation field](conversation-fields.md#needed-to-resolve).

The conversation's timeline names the rule that applied, and the status change says **by rule** with
its name. AI triage on **Auto** runs after the rules on arrival and only fills what they left empty
([AI](ai.md)).

Rules on arrival do not run on mail from a sender marked as spam: those conversations open in Spam as
before.

## Tell another system

A rule does not call other systems. To tell one when a conversation changes, including a change a rule
made, add a [webhook](webhooks.md).

## Where rules run

Rules on arrival run on every new conversation a customer opens: email (also mail held while the channel was off and
opened later), the [web form](web-form.md), [help chat](help-chat.md), [Zalo](zalo.md), a card the
review queue opens as a new request, and a [problem report](problem-reports.md) to the support desk.
Rules run once, when the conversation opens: an email or a detail the customer gives later runs none
again.
They never run on a conversation a team member starts, on article feedback, on an
[import](import-freshdesk.md), or when a person moves messages.

Rules after a wait act on any Open or Pending conversation in their state, however it started, the ones
your team starts and imported ones included. An imported conversation's wait starts when it is imported.

## When a rule fails

A rule on arrival that cannot be applied never stops the message: the message is saved, the conversation opens,
and the next rule that matches is tried. The rule shows the failure in the list, and the server log
has the details.

## Rules after a wait

A rule after a wait acts on an open or pending conversation that has been in one state for more than a
number of hours. It does what a rule on arrival does: assign, add tags, set priority and status.

### Add a rule after a wait

Open **Settings → Rules** and select **New rule after a wait** in the **After a wait** group (or **New
rule**, then **After a wait** under **Runs**).

1. **Name** the rule.
2. Under **When**, choose what the conversation is and for how long: **A conversation is** Waiting on
   the team, Pending, or Open and unassigned, **for more than** 1 to 8760 hours (a year).
3. Optionally, under **Only when every condition matches**, add up to 9 conditions. Every one must
   match.
4. Under **Then**, choose what the rule does, as for a rule on arrival.
5. Select **Add rule**. The list says when it can first act.

### The three states

| State | A conversation is in it when |
| --- | --- |
| **Waiting on the team** | It is Open and the customer wrote last. |
| **Pending** | Its status is Pending. |
| **Open and unassigned** | It is Open and assigned to no one. The hours count from when it was last unassigned. |

Resolved, Closed and Spam conversations are never touched. A customer who writes into a Pending,
Resolved or Closed conversation opens it again, so it is then waiting on the team (a short thank-you on
a Resolved conversation keeps it Resolved).

### Once per wait

A wait starts when the conversation changes status, or when the customer or your team writes in it.
Private notes do not count, and neither does assigning it. Each rule acts at most once per wait on a
conversation; the next reply, customer message or status change starts a new wait, and the rule can act
again after its hours. A rule that sets a status starts a new wait itself.

Unlike rules on arrival, every rule after a wait that is due acts, in the order of the group. Use this to
escalate in steps: after 4 hours set High, after 24 hours assign the team lead and set Urgent. Two rules
can also hand a conversation back and forth (one sets Pending after a wait, another sets Open after a
wait in Pending); each change waits at least the rule's hours.

### Clock hours, counted from when the rule is on

Hours are clock hours, nights and weekends included. The server checks every minute, so a rule acts
within about a minute of being due.

A rule just added, turned on again or restored from the trash counts from that moment. A rule that is
off counts nothing: restored while off, it starts counting when it is turned on. A conversation
that has already waited 3 days when you turn on a 24-hour rule is acted on 24 hours after you turn it
on. This gives you time to see the rule in the list and change or turn it off before it touches older
conversations; it does not stop them from being due together after that.

### Conditions after a wait

The conditions are the ones of a rule on arrival, except **Sent to**: the address a mail was sent to
is read only as it arrives. Every condition must match. They are read once, when the rule is due:
**From address is** and **From domain is** read the contact's address, **Subject contains** the
conversation's subject, and **Message contains** the customer's first message (its first 64 KB). A
conversation that does not match is not checked again for that wait, unless the rule is changed.

### On the timeline

The conversation's timeline says which rule acted, on which wait, and what it changed, for example
"Rule Escalate after 24 h waiting on the team: assigned Ana, set priority Urgent". A rule that failed
is skipped for that wait and not tried again; the other rules still run.

## Rules and response targets

[Response targets](response-targets.md) warn: they mark a conversation that is late, counted in
business hours. Rules after a wait act: they change the conversation, counted in clock hours. Use both:
a 4-hour first response target shows who is late during the day, and a rule after 24 hours waiting on
the team makes sure nothing waits over a weekend unassigned.

## The list

Each rule shows its conditions, what it does, how many conversations it matched (on arrival) or acted
on (after a wait) in the last 30 days and when it last did, and any warning. A rule after a wait that
cannot act yet says from when it acts at the earliest.

## Delete and restore

**Move to trash** stops the rule at once. Select **Undo**, or open **Trash** within 30 days and
restore it: it goes back to the place it had in the order. A rule after a wait counts its hours from
the restore, or, if it was off, from when it is turned on. After 30 days it is deleted for good; the
conversations it already routed keep what it set and still name it.

## Limits

- 100 rules per workspace, both kinds together; 10 conditions per rule on arrival and 9 per rule after
  a wait; 10 tags per rule.
- Everyone on the team sees the rules. Changing them needs **Update** on the role's **Channels** row
  (the Admin role); see [Roles and permissions](roles-and-permissions.md).

## Export

The [export](export.md) has every rule in `arrival-rules.ndjson`, the trash included, and every rule
that ran on a conversation in `conversation-rule-runs.ndjson`.

## For developers and AI agents

An agent lists rules with `colliedesk_rules_list` (with `trash` for deleted ones), adds or changes one
with `colliedesk_rule_save`, and deletes or restores one with `colliedesk_rule_trash`
([MCP](mcp.md)). A rule after a wait has `trigger` `time` and a `wait` of `state` and `hours`; its kind
cannot be changed. `colliedesk_conversation_get` names the rules that ran on a conversation under
`arrival_rules` (on arrival) and `time_rules` (after a wait, each with its wait). The API is `GET` and `POST /api/v1/rules`, `PATCH` and `DELETE /api/v1/rules/{id}`,
`POST /api/v1/rules/{id}/restore` and `GET /api/v1/rules/trash`.
