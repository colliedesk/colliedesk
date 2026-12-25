# Groups

Groups give Billing, Technical or any other part of your team its own queue. A conversation is in one
group at most. Groups sort work and never hide it: everyone who can read conversations still sees every
group.

## Make a group

In **Settings → Members → Groups**, select **New group**, give it a name, tick the people in it, and
select **Create group**. **What it handles** is optional; AI agents read it when they pick a group.

Only people who can change workspace settings (admins) add or change groups. The list is on the
**Members** page, which needs `team:read`. The API and AI agents list the groups for everyone who can
read conversations, and say who is in each only with `team:read`. A workspace has at most 100 groups in
use, 300 with the archived ones.

## Put conversations in a group

- One conversation: pick **Group** in its details.
- Several: select them in the inbox and use **Put in group**.
- New ones by themselves: add **Put in group** to a [rule](rules.md). Without a rule, nothing that
  arrives gets a group.

Splitting a conversation keeps the group on the new one. Merging leaves each conversation in its own.

### Who it is assigned to

In a conversation with a group, **Assignee** lists the people of that group first. **Someone outside
Billing…** opens the whole team, so a colleague can still cover.

When you move an **open** or **pending** conversation to a group its assignee is not in, it becomes
unassigned, so it shows up in the new group's queue. The app says so and offers **Undo**. It keeps its
assignee when:

- they are in the new group,
- the group has no active member,
- you choose **No group**,
- the same change names an assignee (also through the API, a rule or an AI agent),
- the conversation is resolved or closed.

## Find a group's work

The **Groups** section of the sidebar lists your groups; when you are in none, it lists all of them.
Selecting one shows its conversations. **Filter → Group** has every group, **My groups** and
**No group**, and a [saved view](inbox.md#saved-views) keeps the choice.

## Archive or delete

**Archive** takes a group out of the sidebar, the menus and the choices of a rule. Its conversations keep
it (shown as *archived*), filters and saved views that name it still work, and **Restore** brings it back.
A rule that puts conversations in an archived group skips that step and shows a warning.

**Delete** is only for a group that no conversation is in and no saved view or rule names, the deleted
ones included.

Deactivating a person keeps their place in their groups; they are not offered as assignee until they are
active again.

## Import from Freshdesk

The [Freshdesk import](import-freshdesk.md#groups) brings your groups, who is in them and the group of
each ticket. People who have no account here yet are listed as **Waiting to join** and join their groups
when they join the team.

Invite them from the list in **Settings → Members → Groups**: under a group's **Waiting to join** line,
press **Invite Ann as Agent**, or **Invite 3 people as Agent** (up to 50 at a press). Where Colliedesk
cannot send email, the button says **Make a link for Ann as Agent** or **Make 3 links as Agent**: each link
shows only once, so copy it and send it to the person. Someone already invited is marked **(invited)**.
Someone Freshdesk had as inactive at the last import is marked **(deactivated in Freshdesk)**, and the
button leaves them out; invite them yourself in **Settings → Members** if they should join.
The button is there for people who can change groups and invite teammates, such as admins.

## Not yet

- Response targets, reports, saved replies and automatic assignment do not use groups.
- A group has no notifications of its own, and you cannot mention a group in a note.
- Channels have no default group: use a rule.
- The [Help Scout import](import-helpscout.md) does not bring teams.

## For developers and AI agents

The routes are in `contracts/openapi.yaml`; the MCP tools are in [MCP](mcp.md).

- Groups: `GET`, `POST`, `PATCH` and `DELETE /api/v1/groups`. `colliedesk_groups_list` lists them;
  `colliedesk_group_save` creates one with its members in one call, changes, archives, restores and
  deletes. `?counts=true` adds each group's conversations. `PATCH` needs the `updated_at` you read to
  rename or archive, not to add or remove people.
- Put a conversation in a group with `group_id` on `PATCH /api/v1/conversations/{id}` or on many at once
  with `PATCH /api/v1/conversations` (`null` takes it out); the bulk answer's `unassigned` counts who lost
  their assignee. The MCP tools take `group` by name, or `none`.
- A rule's action is `group_id`; `colliedesk_rule_save` takes `group` by name.
- Filtering: the `group` parameter of `GET /api/v1/conversations` takes group ids, `mine` and `none`,
  separated by commas; so does `group` of `colliedesk_inbox_search`, which also takes names.
