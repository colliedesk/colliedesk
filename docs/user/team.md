# Manage your team

**Settings → Members → People** lists everyone who can sign in to the workspace: name, email, roles, whether
they are **Active** or **Deactivated**, and when they were last active. Seeing the list needs
`team:read`. Renaming people, changing their roles, deactivating and reactivating them needs
`team:manage_roles` (the Admin role has it); without it the list is read-only. Each row you may change has a
**⋯** button: its menu holds **Change roles**, **Rename**, **Deactivate** (**Reactivate** on a deactivated
row). Enter or Space opens the menu, the arrow keys, Home and End move through it, and Esc closes it and puts
the focus back on the button; Esc does not leave Settings while the menu is open. To add someone, see
[Invite your team](invites.md). What each role holds is in
[Roles and permissions](roles-and-permissions.md). The **Groups** tab next to **People** holds your
[groups](groups.md). Deactivating a person keeps their place in their groups.

## Set your first and last name

Your team sees your **first name** where work is assigned: the **Assignee** list of a conversation, the
**Assignee** filter and its chip, and **Assign to** on several conversations. Two teammates with the same first
name show there by display name, and so does a first name that reads as another teammate's display name. When
the display names match too, the email address shows. Without a first name the display name shows, and without
either the email address. Everywhere else (the team list, notes,
the timeline, reports) a person shows by display name.

- Colliedesk asks for your first and last name when you [create a workspace](sign-in.md#create-a-workspace-hosted-cloud)
  or [join with an invite](invites.md#what-the-invited-person-sees). The first name is needed there, the last name
  is optional.
- If you have no name yet, Colliedesk asks **What is your name?** once after you sign in. **Save and continue** and
  **Not now** both open the page you were going to, and neither device nor browser asks again.
- Change them later in **Settings → Account → Profile**.
- An admin corrects someone else's (`team:manage_roles`): open **⋯** in their row, choose **Rename**, change
  **First name** or **Last name**, then select **Save** on the bar. A display name that still reads as the first and
  last name follows while you type; one written another way stays.

Colliedesk never works out a first name from a display name you already have. Each name has the limits of a display
name, below.

## Set a display name

A display name is your full name. The team sees it instead of the email address in the team list, on notes and
in the account menu. The `{{agent.name}}` variable of a saved reply uses it too.

It starts as your first and last name together, and you can change it, for a name written family name first for
example. Once it is set, a new first or last name leaves it as it is.

- **Your own name:** in **Settings → Account → Profile**, type it in **Display name**, then select **Save** on
  the bar.
- **Someone else's name** (`team:manage_roles`): open **⋯** in their row, choose **Rename**, type the name in
  **Display name**, then select **Save** on the bar. Use it to correct a typo or to name someone who has not
  signed in yet. Only the names you change are saved.

Spaces at the start and end are removed. A name has at most 80 characters and no line breaks. To
remove a name, clear the field and save. A cleared display name becomes the first and last name again; without a
first name the email address is shown. The email address stays visible next to the name in the team list.

## Set a public name

A public name is the name customers see on the help center articles a person wrote, once an admin turns on
**Show the author on articles** ([help center settings](knowledge-base.md#help-center-settings)). Empty, the
display name is shown; when that is empty too, or is an email address, no name is shown. It is never an email
address.

- **Your own:** in **Settings → Account → Profile**, type it in **Public name** (under **Display name**), then
  select **Save** on the bar. The field shows the name in use as its placeholder.
- **Someone else's** (`team:manage_roles`): open **⋯** in their row and choose **Rename**: the form holds
  **Public name** with the other names; select **Save** on the bar to save them. Use it for someone who has left:
  their articles keep the name after they are deactivated.

A public name has at most 80 characters, no line breaks and no `@` (Colliedesk refuses an email address). To
remove it, clear the field and save. An AI agent sets it with `public_name` in `colliedesk_my_settings_set`
(its own person) or `colliedesk_team_member_update` (`team:manage_roles`).

## Change someone's roles

A person can hold several roles and gets every permission of each. Open **⋯** in their row, choose
**Change roles**, tick the roles they should hold, then select **Apply**. Nothing changes until you select
**Apply**, and then it applies to their next action at once, on every device. Everyone needs at
least one role.

- You can give or take only a role whose permissions you all hold; the others show "you can't give
  it". You cannot change someone who holds permissions you do not (their row says "Holds
  permissions you don't hold"); an Admin can always do it.
- Taking a role away also revokes their unused invites that would give it back, and stops every
  agent token of theirs that follows that role; the form names those tokens first
  (**Remove and stop 1 token**). Giving the role back starts the tokens again.
- A workspace always keeps at least one active person with the Admin role. Taking Admin from the
  last one, or deactivating them, is refused ("A workspace needs at least one active member with the Admin role"); give
  Admin to someone else first. In **Change roles** their Admin box is locked: point at, focus or tap the lock beside it
  to read why.

See [Roles and permissions](roles-and-permissions.md#safety-rules) for the rules about who may change
whose roles.

## Deactivate someone

A deactivated person cannot sign in and does not use a seat. Use **Deactivate** instead of deleting. Nothing is lost: their name stays on old conversations and
messages, and the export still lists them with `deactivated_at`.

1. Open **⋯** in their row and choose **Deactivate**. The question shows how many open and pending conversations
   are assigned to them.
2. Choose where those conversations go: **Move them to Unassigned** (default) or **Assign them to
   another agent**.
3. Select **Yes, deactivate**.

What happens, in one step:

- They cannot sign in any more (invite link, pairing link or cloud sign-in), and every device they
  were signed in on stops working at once.
- Their open and pending conversations move as you chose. Resolved and closed conversations keep
  their assignee.
- On the hosted cloud, the seat is free again right away, so you can invite someone else.
- They no longer appear in assignee lists, and nobody can assign a conversation to them.
- Invites they made and nobody used yet are revoked. [Invite your team](invites.md) again if those people
  still need to join. Their invite page names nobody and asks them to get a new invite from an admin.

If you deactivate yourself, you are signed out. You can only do that while another active person holds the Admin role.

## Reactivate someone

Open **⋯** in a deactivated row and choose **Reactivate**. On the hosted cloud this uses a seat again; if all seats
are taken you get the plan-limit message, and you free a seat first (deactivate someone or revoke an
invite). Reactivating does not give back their conversations or devices. Send them a new invite link,
or create a pairing link, so they can sign in. An invite to the email of a deactivated agent is
refused with "reactivate them in the team list".

## For developers and AI agents

- An AI agent sets the names of the person its token acts as with the MCP tool `colliedesk_my_settings_set` and
  `first_name`, `last_name` or `display_name` (`profile:update`). `ask_name` `false` is **Not now** for them.
- `colliedesk_team_member_update` with `first_name`, `last_name` or `display_name` (`team:manage_roles`) renames
  anyone in the workspace who does not hold more than the token's person.
- `colliedesk_agents_list` gives each person's first and last name. Tools that take a team member by name also
  take a first name; when two people share it, the answer lists their emails and nothing changes.
- The API takes `first_name` and `last_name` in `PATCH /api/v1/agents/me/display-name`, `PATCH /api/v1/agents/{id}`,
  `POST /api/v1/auth/redeem` (an invite) and the cloud sign-up. Both are optional there.
- `colliedesk_team_member_update` with `roles`, `add_roles` or `remove_roles` (`team:manage_roles`) sets a
  person's roles, by name or id, under the same rules as **Change roles**.
- Taking Admin from the last active admin, or deactivating them, is refused with `last_admin`.
