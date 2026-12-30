# Invite your team

Invite people from **Settings → Members → Invites** (it needs `team:invite`, which the Admin role holds).

1. Type or paste up to 50 addresses in **Email addresses**: separated by commas, semicolons, spaces or new
   lines, with or without names (`Ana Ruiz <ana@example.com>`).
2. Choose their **Roles** (**Agent** is selected). One set of roles applies to everyone; you can give only
   roles whose permissions you all hold.
3. Select **Send invites**. Colliedesk emails each person their own link.

Each address gets its own answer. Addresses that were not invited stay in the box, so you can fix them and
send again:

| Answer | What it means |
|---|---|
| Invited | The invite is made and the email is on its way |
| Already invited | They have a pending invite. No second email: use **Resend** on it |
| Already in the workspace | Change their roles in [Manage your team](team.md), or make them a sign-in link |
| Deactivated | Reactivate them in [Manage your team](team.md) instead |
| Not an email address | Fix the typing |
| No seat left | Revoke an invite, remove a member or upgrade your plan (hosted cloud) |
| Email limit | The daily limit of invite emails is reached: make a link and send it yourself |

Sending the same list again never invites anyone twice.

## Send the links yourself

Choose **Make links instead** to get one link per person to pass on through a channel you trust. Each link
is shown once. On a server that cannot send email (no mail server or no `mail_from.domain`, see
[Email](../self-host/email.md)), this is the only way, and the button says **Make links**.

## Follow up

Each invite shows what Colliedesk knows:

| State | Meaning |
|---|---|
| **Sending** | The email waits to go, or is being tried again |
| **Sent** | The mail server accepted the email. Colliedesk cannot know whether it reached the inbox |
| **Not sent** | The address was refused, a day of tries failed, or the person who invited them can no longer give the role before the email went. **Resend** it or **Copy new link** |
| **Link made** | No email: you pass the link on |
| **Opened** | A person used the invite page. A mail scanner that only loads it does not count |
| **Joined** | They signed in with the invite |
| **Expired** | Nobody used it in time |
| **Revoked** | You ended it |

The row's **⋯** menu has:

- **Resend** emails the same invite again, and **Copy new link** makes another link for you to pass on
  (`team:invite`). The invite stays one, its expiry starts again, and earlier links keep working until one
  of them is used or they expire. You need the permissions its roles give. At most one email a minute per
  invite.
- **Revoke** ends the invite and every link of it, and frees its seat (`team:revoke`). An email that has not
  gone yet is not sent.

An invite the person joined with cannot be revoked: deactivate them to end their access.

Taking a role away from someone also revokes their unused invites that would give it back.

An invite also depends on the person who made it, or who last sent it again:

- Deactivating them revokes their unused invites, and waiting emails of those are not sent.
- Taking a permission away from them stops their invites that give it: the link says it no longer works.
  Someone who holds the permission can **Resend** the invite to make it work again.

## How long a link works

A link works once. For someone with no account in the workspace it lasts **7 days**. A link that signs in an
account that already exists (someone who is already a member) lasts **15 minutes**, because it opens an
account in use.

When the person joins, they get the invite's roles, added to any roles they already hold. See
[Roles and permissions](roles-and-permissions.md) for what each role allows.

Inviting someone who is already in the workspace adds the invite's roles and signs in as them, so only
someone who may change their roles can do it: you need `team:manage_roles` and every permission they hold.
An invite link made before its address joined the workspace no longer signs anyone in. To end a teammate's
access after they joined, deactivate them in [Manage your team](team.md).

## Daily limits on the hosted cloud

On Colliedesk Cloud a workspace can send 50 invite emails a day, and one address gets at most 5 a day. Past
that, **Copy new link** and **Make links instead** still work. A self-hosted server has no daily limit.

## What the invited person sees

Opening the link shows **Join** and the workspace's name, who invited them, the email the invite is
for, its roles and when it expires, before anything is used. The person types their first name (the last name is
optional): the team sees the [first name](team.md#set-your-first-and-last-name) when it assigns work. **Join <workspace>**
saves the name and signs that browser in for 30 days and opens the inbox. Next time, on the hosted cloud, they sign in with a code sent to
that email; on a server without cloud sign-in, they ask for a new link.

When the link no longer works, the page says why and whom to ask:

- **Expired**: the date it expired; ask the person who invited you to send it again.
- **Revoked**: the invite was cancelled, or the person who sent it can no longer give its roles; ask an
  admin to invite you again.
- **Already used**: the person already joined; **Sign in** instead.

If the workspace has no free seat (hosted cloud), the page says so, names who invited you, and says
the link keeps working until it expires: once a seat is free, **Try again** joins. A link that is not
an invite (a pairing link, or a mistyped one) shows the ordinary sign-in link page.

Looking at an invite never uses it up. A device that tries 30 links that do not exist within a
minute must wait a minute before it opens another link.

## Agent limit on the hosted cloud

On the hosted cloud, an active agent and a pending invite each take one seat; a [deactivated](team.md)
agent takes none. The trial and Team 25 have 25 seats; Team and Founding have 10. Creating an invite
when every seat is taken fails with a message that names the limit.
Revoke an invite you no longer need. See [Plan and billing](billing.md). A locked workspace (trial or
subscription ended) cannot create or accept invites until it has a plan.

## For developers and AI agents

- `colliedesk_invite_create` invites up to 50 addresses in one call (`emails`) with the roles by name.
  Colliedesk emails each person when it can (`delivery: "email"`), or the answer holds the links
  (`delivery: "link"`), shown this once. The token needs `team:invite`. Nothing waits for approval.
- `colliedesk_invite_resend` sends a pending or expired invite again, by email address or invite id.
- `colliedesk_invites_list` lists invites with their state (`team:read`). `colliedesk_invite_revoke`
  revokes one (`team:revoke`).
- Over REST: `POST /api/v1/auth/invites/bulk`, `POST /api/v1/auth/invites/{id}/resend`,
  `GET /api/v1/auth/invites`, `DELETE /api/v1/auth/invites/{id}`. `POST /api/v1/auth/invites` still
  makes one invite and answers its link; it sends no email.
- A token created before roles cannot create invites; create a new token for it.
- An agent token cannot invite, or send again an invite for, someone who is already in the workspace. It
  changes their roles in [Manage your team](team.md) instead.
- A call for an invite whose roles hold a permission you lack is refused with `role_exceeds_yours`.
- `GET /api/v1/auth/invite-preview?token=…` returns what the invite page shows, and
  `PUT /api/v1/auth/invite-opened` records that a person opened it. Neither needs a session or uses the
  invite up. A client address that tries 30 tokens no link has within a minute must wait a minute before
  it opens or previews another link.
