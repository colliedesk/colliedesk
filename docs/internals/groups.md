# Groups: decisions and traps

Migration `20270101100000-groups`, `store/groups.go`, `store/conversation-group.go`,
`store/group-waiting.go`, `freshdesk/ticket-groups.go`. User guide: `docs/user/groups.md`.

## Sort, not access

A group is a queue, not a permission: no query hides a conversation by group. Do not add one without a
decision on roles; every list, search, export and MCP tool assumes it.

## Locks

`LockGroups` (an advisory lock per workspace) serializes changes of names and limits. A conversation move
takes `FOR SHARE` on the group row, then the conversations; archiving takes `FOR NO KEY UPDATE` on the
group and deleting `FOR UPDATE`, so a conversation cannot slip into a group being archived or removed. The
order is agent, group, conversations by id, tags (`TestArchivingAGroupWaitsForAConversationBeingMovedIn`);
undoing an import locks its groups before any conversation for the same reason
(`TestUndoWaitsForAGroupMoveInsteadOfDeadlocking`). A rule is the exception: its group step runs last,
when it already holds the conversation. Its `FOR SHARE` conflicts only with archive, delete and undo;
archive and delete lock no conversation, and an undo that deadlocks with a rule can be run again.

## Moving unassigns (one function)

`moveToGroup` is the only way the app, the API, MCP, bulk and rules change a group, so the rule below holds
in all of them: an open or pending conversation whose assignee is not a member of the new group (a
deactivated member still counts) is unassigned. It keeps them when the group has no active member, for No
group, when the same change names an assignee, and when resolved or closed: reports read the current
assignee, so history keeps who handled it. A rule's group step runs after its other steps, so a status it
sets counts; an active assignee it names is kept, a deactivated one is not assigned and keeps no one. The
run lists the group first.

## Who set it

`conversations.group_source` is `import`, `person`, `token`, `rule` or `split`, and stays set when a person
clears the group (`group_id` null). An import writes a group only where the source is null or `import` (and
makes a group deleted here again only for such a conversation), and
undo keeps a conversation whose source is `person` or `token`. Every new writer of `group_id` must set the
source (`TestEveryGroupWriteKeepsWhoSetIt`).

## People without an account

An import records every Freshdesk member of a group in `agent_group_waiting` (name, email, Freshdesk id),
whether they have an account or not. `PlaceGroupMembers` turns a row into a membership: through the admin's
link on the import page, otherwise by email. It runs from the import, from joining the workspace (by email
only, in its own transaction, so a failing import link cannot block it) and from linking a person.

- `agent_group_members.source='import'` memberships follow a relink or unlink; those a person added stay.
- A removed member keeps a row with `removed_at`: a later import does not add them back.
- Someone still waiting for an account whom Freshdesk no longer lists in the group stops waiting.
- Placing a member does not change the group's `updated_at`.

## Archive and delete

Delete is only for a group no conversation, saved view or rule names, the deleted ones included: views and
rules in the trash come back. Everything else is archived. A rule naming an archived group skips that step
and warns (`group_archived`), like a deactivated assignee.
