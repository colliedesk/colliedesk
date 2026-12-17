# Saved replies

A saved reply is text your whole team inserts into the reply box, for example a greeting or the steps
of a refund. Every saved reply is shared by the workspace. Every agent can add, edit and delete them;
there is no admin-only setting. AI agents can work on them too (see
[For developers and AI agents](#for-developers-and-ai-agents)). Every
change is kept as a version you can restore, and a deleted reply waits in a trash for 30 days.

## Insert a saved reply

1. Open a conversation.
2. Select **Insert saved reply** under the message box, or press `/` when no text field has focus.
   Inside the message box, press `Ctrl+/` (`Cmd+/` on a Mac): a plain `/` there is just a slash.
3. Type to search by title. Case and accents do not matter: `chao` finds `Chào`.
4. Press the arrow keys to move, then `Enter` (or click) to insert. `Esc` closes the list and
   changes nothing.

The text goes in at the cursor and replaces nothing. The rest of your draft and the files you chose
stay. You read and edit the text before you send it. It also works in a private note. To take an
inserted reply back out, press `Ctrl+Z` (`Cmd+Z`): the text goes in like typing, so undo works as usual.

If the list is still loading it says so; it never claims there are no saved replies before it knows.
When no saved reply exists, the list has no search box; **Manage saved replies** opens Settings in a new
tab, so your draft and files stay where they are.

### Variables

Two variables are filled in when you insert a reply:

| Variable | Filled with |
|---|---|
| `{{customer.name}}` | The name of the contact of the conversation you are in |
| `{{agent.name}}` | Your own name (the display name on your account). If your account has no display name yet, the part of your email address before the `@` (without a `+tag`) |

Spaces inside the braces are fine: `{{ customer.name }}`. If a name is not known, the variable is
removed together with the space before it, so `Hi {{customer.name}}, thanks` becomes `Hi, thanks`. A
raw `{{customer.name}}` is never left in the box. Any other `{{…}}` stays as written, so you see it
and can fix it before sending. If a reply (not a private note) still contains `{{…}}` when you select
**Send reply**, Colliedesk lists it and asks you to confirm, because the customer would see it as written.

## Manage saved replies

Open **Settings → Saved replies**.

- **Add**: select **New saved reply**, type a **Title** and the **Text**, then select **Save** in the bar at
  the foot of the page (or **Cancel**). A title with no text is not saved.
- **Edit**: select **Edit** next to a reply, change it, then select **Save** in the bar. Select **Cancel** to
  leave it as it was. The change applies for the whole team at once. If a teammate saved the same
  reply after you opened it, your edit is refused (nothing is overwritten) with "changed by someone
  else"; select **Reload** to see their version, then edit again.
- **Delete**: select **Delete**, then confirm. The reply moves to the trash: it disappears from the
  list and from **Insert saved reply** for everyone. If a teammate saved the reply after you opened
  the page, the delete is refused like an edit, so you never delete text you have not seen. Conversations and messages that used it are not
  changed, because inserting only copies text.

Under each reply, a line says who made the latest change and when, for example
`Edited by Ada via Claude triage`. "via" names the [agent token](sessions.md) an AI agent used;
"(approved request)" marks a change a person approved for an agent, from before agent requests were
removed.

### History and restore

1. Select **History** next to a reply. The panel lists the versions, newest first: who changed it,
   through which agent token, the title and text it had, and whether that version changed the title,
   the text or both. A long text is folded; select **Show all** to read it. **Show older versions**
   loads the next 50.
2. Select **Restore version N** on an older version. Its title and text become the current reply.

A reply that existed before history was kept starts with **State before history**: its text at that
moment, with no author, because who last edited it is not known.

Restoring adds a new version; the history is never rewritten, so you can restore again the same way.
If someone else saved the reply after you opened the panel, the restore is refused and nothing changes.
Select **Close history** (or **History** again) to close the panel.

### Trash

1. Select **Trash** under the list. It shows the replies deleted in the last 30 days, who deleted each
   one, and how many days are left. **Show more** loads the next 50.
2. Select **Restore** next to a reply. It comes back as it was, with its history.

After 30 days in the trash a reply is deleted for good together with its history. The server checks
once a day. If another reply took the title in the meantime, the restore is refused: rename one of
them first.

Rules:

- The title is unique among the replies outside the trash. `Refund` and `refund` count as the same title.
- A title holds at most 200 characters and the text at most 20 000.
- A workspace holds at most 500 saved replies, counting the ones in the trash. Deleting does not make
  room until the reply leaves the trash after 30 days; this keeps a create-and-delete loop from
  growing the trash without bound.
- The text is plain text. Saved replies hold no files and no formatting.

## Macros: actions with a saved reply

A saved reply can also change the conversation when you send it: set its status and priority, assign
it, and add or remove tags. Freshdesk calls this a macro; here it is a saved reply with **Actions**.

### Add actions to a saved reply

1. Open **Settings → Saved replies**, then **New saved reply** or **Edit** next to a reply.
2. Under **Actions**, choose any of: **Status** (Open, Pending, Resolved or Closed), **Priority**,
   **Assign to** (a teammate, **Me (whoever sends it)** or **Nobody (unassign)**), **Add tags** and
   **Remove tags** (at most 20 each; a tag cannot be in both).
3. Select **Save** in the bar at the foot of the page.

The list shows the actions under the text, for example `On send: Sets Resolved · Assigns to me ·
Adds billing`. **Remove all actions** turns it back into a plain saved reply. A change of the actions is
a version like any edit, so **History** shows it and **Restore version N** brings the old actions back.

### Use it

1. In a conversation, insert the saved reply as usual (**Saved replies**, or `/`). The text goes into the
   box and a chip `On send: …` shows what will change. Nothing changes yet.
2. Edit the text if you want, then select **Send reply**. The reply is sent first, then the actions run.
   A note never runs them: on the **Private note** tab the chip waits (`On reply: …`).
3. A message at the foot of the list says what changed, for example
   `Applied Refund sent: Resolved · Assigned to you · Added billing.` Select **Undo** (or press `Z`) to
   take the actions back.

To drop the actions and keep the text, select **×** on the chip. To run only the actions, clear the
text: the button becomes **Apply actions** and no reply is sent.

What happens, exactly:

- A status set this way is your own status change: the customer may be told in their chat, and a
  resolve may ask them for a [rating](satisfaction.md) an hour later, as when you resolve by hand.
- A part that is already so, a tag deleted since, or a teammate who can no longer be assigned is
  skipped, and the message names it. The rest still runs.
- **Undo** puts back each part only while it is still what the saved reply set. If a teammate changed
  something in the meantime (for example the priority), the undo keeps their change and says so.
  Undoing again changes nothing. **The reply stays sent**: an email cannot be called back.
- If the reply was sent but the actions could not run, the message says so and offers **Apply again**;
  the reply is not sent twice.
- Your role needs to change conversations (`conversations:update`) to run the actions. Without it, the
  text is inserted and the box says the actions cannot run. A status the customer is told about (a
  notice in their chat, a rating request) also needs the right to write to customers (`messages:send`),
  as when you set it by hand.

Not in this version: applying a saved reply to many conversations at once from the list, and saved
replies only you can see.

## Import and export

- [Import from Freshdesk](import-freshdesk.md) brings your canned responses over as saved replies,
  without actions (Freshdesk scenario automations are not imported).
- [Export all your data](export.md) includes them in `saved-replies.ndjson`, the ones in the trash
  too, with their actions, every version in `saved-reply-versions.ndjson`, and every time one was
  applied to a conversation in `saved-reply-applications.ndjson`.

## For developers and AI agents

- Saved replies and AI agents: an AI agent connected through [MCP](mcp.md) or the API with an agent
  token can read, write and restore saved replies with the permissions its token holds. Each change
  happens at once and the version names the token. Without the permission the call is refused and
  names it.

| To | Needs |
|---|---|
| Read, history, trash | `saved_replies:read` |
| Create | `saved_replies:create` |
| Edit, restore a version | `saved_replies:update` |
| Delete, restore from the trash | `saved_replies:delete` |
| Apply a saved reply's actions to a conversation | `conversations:update` and `saved_replies:read`; with a reply, or a status the customer is told about (a chat notice, a rating request), also `messages:send` |
| Undo an application | `conversations:update`; a status the customer is told about also needs `messages:send` |
| List the applications of a conversation | `conversations:read` |

- Routes: `GET`, `POST`, `PATCH` and `DELETE` on `/api/v1/saved-replies`, `GET /api/v1/saved-replies/trash`,
  `POST /api/v1/saved-replies/{id}/restore` (out of the trash), `GET /api/v1/saved-replies/{id}/versions`
  and `POST /api/v1/saved-replies/{id}/versions/{version}/restore` (see `contracts/openapi.yaml`).
- Macros: `actions` on `POST` and `PATCH /api/v1/saved-replies` (`status`, `priority`, `assignee` as
  `"me"`, `"nobody"` or `{"agent_id"}`, `add_tag_ids`, `remove_tag_ids`; `{}` clears them).
  `POST /api/v1/conversations/{id}/saved-replies/{replyId}/apply` applies them in one call: with
  `reply` (`body`, `cc`; `body` left out sends the saved reply's text filled in) it sends the reply first,
  as `POST .../messages` does, then applies the actions; with `message_id` it records a reply already sent
  (a note or a customer message is refused with 422 `not_a_reply`); with neither it applies the actions
  only. The answer names what changed, what was skipped and why, and `reply_text`, the text filled in.
  `POST /api/v1/saved-reply-applications/{id}/undo` takes it back and lists in `kept` what someone
  changed since. `GET /api/v1/conversations/{id}/saved-reply-applications` lists the newest 20. Both POST
  routes take an `Idempotency-Key`: a retry never sends or applies twice. A reply in the trash is 422
  `saved_reply_trashed`. The MCP tool is `colliedesk_saved_reply_apply` (actions `apply`, `undo`, `list`):
  an AI agent answers with a macro in one call.
- Conflicts: every write sends back the `updated_at` the caller read (`DELETE` as `?updated_at=`). A reply
  saved since answers 409 `changed_elsewhere`.
- Pages: the trash and the versions come in pages (`limit`, at most 200; `cursor` / `before_version`).
- Permissions of a session: reading needs `conversations:read`; writing needs `conversations:write`, which
  every agent has.
- The API returns the text as stored, with the variables unfilled.
