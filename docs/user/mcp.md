# Connect an AI agent (MCP)

Colliedesk speaks the Model Context Protocol (MCP), so an AI agent such as Claude Code or Codex can
work your inbox: find conversations, read them, set status, priority, assignee and tags, and leave
private notes for your team. With `messages:send` it can also reply to customers. Give an agent a
token that holds `messages:send` only when you want it to write to customers.

To try an agent where nothing reaches a customer, connect it to the [sandbox](sandbox.md) with a token made there.

## Endpoint and sign-in

<!-- generated:versions -->
- URL: `https://<your-colliedesk>/mcp`. It uses MCP Streamable HTTP without sessions, protocol
  versions `2026-07-28`, `2025-11-25`, `2025-06-18`, `2025-03-26`, `2024-11-05`.
<!-- /generated -->
- Sign-in: **OAuth** for an AI app (Claude, ChatGPT, Codex, Cursor, Claude Code, VS Code): add the
  URL in the app and it opens a Colliedesk page in your browser that asks you to **Allow** it. Or an
  **agent token** in the `Authorization: Bearer <token>` header, for a script. A browser cookie or a
  person's own session token is never accepted on `/mcp`. A missing or invalid credential gets HTTP
  401 with a `WWW-Authenticate` header that names where the app signs in
  (`resource_metadata="https://<your-colliedesk>/.well-known/oauth-protected-resource/mcp"`) and says
  how to connect again.
- An app connected with OAuth acts as you, with everything you can do in the workspace you allowed it
  in, as your roles are on each call; see [Connected AI apps](sessions.md#connected-ai-apps).
- An agent token is created in **Settings → AI & agents → External AI agents**, as described in
  [Agent tokens](sessions.md#agent-tokens): it follows a role (one whose permissions you all hold), or holds a fixed
  list of your permissions. Give it only what the job needs. The token is shown once; revoke it from its
  row in **Settings → AI & agents → External AI agents**.

### Connect an app with OAuth

The setup flow's **Connect your AI agent** step (`/setup/agent`, see [Setup guide](setup-guide.md)) shows
these same ways to connect, and reads Done once an app is connected.

On Colliedesk Cloud, Claude (web, desktop and mobile) lists Colliedesk in its connectors directory:
open [Colliedesk in the Claude directory](https://claude.ai/directory/connectors/colliedesk), choose
**Connect**, and go on at step 2. Every other app, and a self-hosted Colliedesk, starts at step 1.

1. In the app, add a remote MCP server (a "custom connector" in Claude and ChatGPT) with the URL
   `https://<your-colliedesk>/mcp`. On Colliedesk Cloud the URL is `https://app.colliedesk.com/mcp` for
   every workspace. Leave any token or header field empty.
2. The app opens a Colliedesk page in your browser. Sign in if it asks (on Cloud, choose the workspace
   there), check the app's name, the workspace and where the answer goes, and choose **Allow**.
   The page lists what the app can do from your roles: read conversations and customers, write notes
   and reply drafts, reply to customers (marked **Sends email**) and manage the workspace. A line your
   roles do not hold shows a lock; an admin can give it. **Cancel** tells the app no. When the answer
   goes to a program on your computer (Claude Code, Codex), the page warns you: allow only if you just
   started connecting from that computer. Beside the page are three first things to ask the app, each
   with a copy button.
3. The app is connected. It shows in **Settings → Account → Connected AI apps**.

If you build your own app: an app that registers itself (dynamic client registration) can send people
back only to this computer (`localhost`), to its own app scheme (`cursor://…`), or to a known AI app's
website (Claude, ChatGPT, OpenAI, Anthropic, Cursor). Any other website publishes a client ID metadata
document and uses its https address as `client_id`.

Each sign-in is its own connection: the same app on two computers shows twice, and disconnecting one
leaves the other. An app you do not use for 30 days is disconnected; it asks you to sign in again.

If a connection stops working (you disconnected it, it expired, or your account was deactivated), the
app gets HTTP 401 and asks you to sign in again. To connect again:

- **Claude** and **ChatGPT**: **Disconnect** the Colliedesk connector, then **Connect**.
- **Claude Code**: run `/mcp`, choose `colliedesk` (`plugin:colliedesk:colliedesk` when it came with the
  [Colliedesk plugin](connect-claude-code.md)) and **Authenticate**, or `claude mcp login <that name>`.
- **Codex**: `codex mcp login colliedesk`.
- **Cursor**: Settings → MCP, log in to `colliedesk` again.

To use another workspace, connect again and choose that workspace. Removing the server in the app does
not disconnect it in Colliedesk; **Disconnect** in Settings does.

The agent does what the token's [permissions](roles-and-permissions.md) allow, at once; nothing waits
for a person to approve it, and it never does more than the person who made the token can do right
now. The **Needs** column below names every permission each tool needs, the second one some actions
take included (deleting a collection needs `kb_articles:publish` besides `kb_articles:delete`); a call
lacking any is refused once, naming them all. `colliedesk_whoami` answers
your name and roles, how the token was made and its permissions. On Colliedesk Cloud it also gives
your plan, when the trial ends, and whether an import already extended the trial to 30 days.

A new workspace has no conversations until your customers' mail reaches it. When you connect an AI
app first, ask it how to start: the server tells the model to read the [setup steps](setup-guide.md)
(`colliedesk_setup_progress_get`) and help with the one recommended, for email by giving you the
support address to forward to (`colliedesk_email_channel_get`), sending a test message that opens a
first conversation (`colliedesk_email_test_message_send`) and reading Google's forwarding
confirmation code (`colliedesk_email_forwarding_confirmation_get`). Once you turned forwarding on, it can
check that it works (`colliedesk_email_forwarding_check_send`).

A workspace you sign up for from an AI app (Colliedesk Cloud, when the sign-in starts on the app's
**Allow** page) starts with three sample conversations, so the app has something to work on at once.
They come from your own address and carry the tag `sample`; a reply to one is emailed only to you,
and none counts as a customer writing in. Close them when you are done.
A sign-up on the website starts with an empty inbox.

A tool the token has no permission for fails with the message, `missing_permissions` and
`missing_from` of [a refused call](roles-and-permissions.md#when-a-permission-is-missing): `token`
means you hold the permission and a token that includes it would work, `person` that you would need a
role that holds it. An invite link that is not emailed, a new inbound email secret, an export link or a results share link is
returned to the agent so it can give it to you. Connecting Gmail, Microsoft 365 or GitHub, sending a
fix through GitHub, and billing checkout and portal answer an address only you can finish, in a
browser signed in to Colliedesk. Creating a token is for people only: no tool makes one.

## Connect your AI host

Each guide gives the shortest way for one host, keeps the token out of plain configuration where
the host allows it, and says how to remove it again:

<!-- generated:hosts -->
- [Claude Code](connect-claude-code.md)
- [Codex](connect-codex.md)
- [Cursor](connect-cursor.md)
- [VS Code](connect-vscode.md)
- [Claude Desktop](connect-claude-desktop.md)
<!-- /generated -->

Then ask the agent, for example: "Triage the open conversations nobody owns: tag billing questions
with `billing` and leave a note with a summary."

Coming from a Freshdesk MCP server? [Which tool does each Freshdesk action](freshdesk-mcp-map.md).
Still choosing a helpdesk? See [helpdesk MCP servers compared](https://colliedesk.com/helpdesk-mcp-server).

## Toolsets

`/mcp` lists the **daily inbox** tools: conversations, replies, notes and drafts, customers, tags,
saved replies to use, reading the knowledge base, and the first-run setup (the email channel, a test
message, inviting the team). Every other area is a toolset of its own. Add the ones you need to the
URL the app connects to, comma-separated:

```text
https://<your-colliedesk>/mcp?toolsets=kb,help_center
```

`?toolsets=all` lists every tool. The daily inbox tools are always listed. An unknown name gets HTTP
400 with the names that work.

<!-- generated:toolsets -->
| Toolset | Tools | For |
|---|---|---|
| `inbox` (default) | 66 | Daily inbox work: conversations, replies, notes, drafts, customers, tags, saved replies to use, reading the knowledge base, and the first-run setup |
| `kb` | 72 | Writing the knowledge base: articles, drafts, reviews, collections, templates, translations, images, files and videos, knowledge gaps and article statistics |
| `help_center` | 19 | The public help centers: create, address and domain, languages, theme, analytics and Search Console |
| `ai` | 49 | Colliedesk's own AI: providers and models, AI drafts and triage, automatic answers and their checks, backtests, the help chat AI and its usage |
| `channels` | 31 | Channels and routing: chat and messaging channels and their intake queue, the web form, the help chat, rules, and disconnecting a mailbox |
| `library` | 8 | Keeping saved replies, saved views and conversation fields: write, change, delete, restore and their history |
| `imports` | 12 | Moving data in from another helpdesk: preview, run, report and undo an import |
| `autofix` | 19 | Autofix: fixes a coding agent writes from conversations, the GitHub repositories and coding agents they use |
| `team` | 13 | The team: invites, roles and members, sign-in sessions and tokens |
| `workspace` | 23 | The workspace and your account: settings, name and address, reply targets, numbering, results, history and team reports, webhooks, billing, export and your own preferences |
| `all` | 312 | Every tool |
<!-- /generated -->

- **Claude and ChatGPT (custom connector):** put the URL with `?toolsets=…` in the connector's URL
  field. To change the toolsets later, change the URL in the app, or remove the connector and add it
  again with the new URL; the app may ask you to allow it again. The Colliedesk connector in Claude's
  directory connects to `https://app.colliedesk.com/mcp`, the daily inbox tools; add a custom connector
  with the longer URL for more.
- **Claude Code, Cursor, VS Code, Codex:** use the URL with `?toolsets=…` in the server's settings
  (for example `claude mcp add --transport http colliedesk "https://<your-colliedesk>/mcp?toolsets=kb"`).
- **`collie mcp` (Claude Desktop):** `--url "https://<your-colliedesk>/mcp?toolsets=kb"`.

Why: a client that loads every tool pays the whole list in its context before any work, and some
cap the tools they load (VS Code loads 128). The daily inbox tools stay within the budget in
[Performance](../internals/performance.md#mcp-tool-list-budget).

The list decides what an app sees, not what it may do: permissions still come from your roles or the
token, and a script that calls a tool by its name reaches it whatever the URL lists.
`colliedesk_whoami` names the listed toolsets, the others and how to add one, so an agent can tell you
which toolset a task needs.

## Tools

<!-- generated:tools -->
| Tool | Toolset | What it does | Needs |
|---|---|---|---|
| `colliedesk_whoami` | inbox | Shows the workspace, the team member with their roles and chosen article editor, the token's permissions and the tools you can use | any token |
| `colliedesk_sandbox_open` | inbox | Opens the workspace's sandbox, sample conversations where nothing is sent to anyone, making it first if there is none | `team:create_tokens` |
| `colliedesk_sandbox_reset` | inbox | Puts the sandbox back to its sample conversations, or deletes it. Cannot be undone | `workspace:update` |
| `colliedesk_inbox_search` | inbox | Lists conversations in pages by any [inbox filter](inbox.md#filter-and-sort) or a saved view, in any of the inbox orders | `contacts:read`, `conversations:read`, `saved_views:read`, `tags:read`, `team:read` |
| `colliedesk_inbox_activity` | inbox | Lists what changed since the last call: new conversations, conversations assigned to you, conversations that changed | `conversations:read`, `team:read` |
| `colliedesk_live_chats` | inbox | Lists website visitors who are waiting for a person or chatting live, with their newest lines; pass `wait_seconds` (up to 20) to wait for the next line or the next waiting visitor. Answer one with `colliedesk_reply_send` using `latest_reply_number` from here | `conversations:read` |
| `colliedesk_conversation_get` | inbox | Reads one conversation with its messages, attachment ids and customer, who else has it open, and, when [AI triage](ai.md#triage-suggestions) read it, what the customer needs, who should take it and the next step | `contacts:read`, `conversations:read`, `messages:read`, `team:read` |
| `colliedesk_conversation_presence` | inbox | Shows the team that the agent is working on a conversation (as "your name via the token label", for 2 minutes), lists who else has it open and warns when someone has a reply not sent yet; `leave` takes it off the list | `conversations:read` |
| `colliedesk_time_entries_list` | inbox | Lists the time logged on a conversation, with the total | `conversations:read`, `team:read` |
| `colliedesk_time_entry_save` | inbox | Logs time on a conversation, or changes an entry | `conversations:read`, `conversations:update`, `team:read` |
| `colliedesk_time_entry_delete` | inbox | Deletes a time entry, or restores it | `conversations:read`, `conversations:update`, `team:read` |
| `colliedesk_time_entries_export` | inbox | Totals logged time per company and gives it as CSV | `conversations:read`, `results:read` |
| `colliedesk_attachment_get` | inbox | Reads an attachment, or a file of a reply draft (with `conversation_id` and `draft_id`): name, size, type, the text of a plain text file, and a PNG, JPEG, GIF or WebP image up to 2 MiB | `ai_assist:read`, `messages:read` |
| `colliedesk_conversation_update` | inbox | Sets status, priority, assignee and group and adds or removes tags in one idempotent call; a tag name that does not exist yet is created | `conversations:read`, `conversations:update`, `tags:create`, `tags:read`, `team:read` |
| `colliedesk_conversations_bulk_update` | inbox | Sets status, assignee, group and tags of up to 50 conversations at once, all or nothing | `conversations:read`, `conversations:update`, `tags:read`, `team:read` |
| `colliedesk_conversations_spam` | inbox | Moves up to 50 conversations into Spam with their senders (their later mail goes there too; no clock, not in Reports), or back where they were with `spam` false; all or nothing | `conversations:update` |
| `colliedesk_note_add` | inbox | Adds a private note, with files if needed (up to 10, 5 MiB a call), and asks teammates in it | `messages:note` |
| `colliedesk_note_mention` | inbox | Asks more teammates on a note you wrote; only the new ones are told | `messages:note` |
| `colliedesk_mentions_list` | inbox | Lists the notes that ask you, unread first by default, with the unread count | `messages:read` |
| `colliedesk_mentions_mark_read` | inbox | Marks your mentions read, or unread again: some, those on one conversation, or all | `messages:read` |
| `colliedesk_reply_send` | inbox | Sends a reply to the customer: into the open chat when a live chat visitor is there, else by email; the answer's `delivery_via` says which. Takes `seen_reply_number` (from `colliedesk_conversation_get`): when someone replied since, nothing is sent and their reply is shown; warns when a teammate has a reply open. Takes files (up to 10, 5 MiB a call) and the `ai_draft_id` it was written from; without `ai_draft_file_ids` every file of that draft is sent. `status` resolves it (or sets pending) in the same call, like Send and resolve. Cannot be undone | `conversations:read`, `conversations:update`, `messages:note`, `messages:read`, `messages:send`, `team:read` |
| `colliedesk_reply_retry` | inbox | Sends again a reply whose delivery failed. Cannot be undone | `messages:send` |
| `colliedesk_conversation_create` | inbox | Opens a conversation with a customer; sends nothing | `messages:send` |
| `colliedesk_conversation_start` | inbox | Opens a conversation and emails its first message to the customer in one step, for a customer found or one added with it (`new_contact`); nothing is stored if the email is refused. Takes files (up to 10, 5 MiB a call). Cannot be undone | `messages:read`, `messages:send` |
| `colliedesk_contacts_find` | inbox | Finds customers by part of a name or email; `truncated` says when more matched than were returned | `contacts:read` |
| `colliedesk_contact_get` | inbox | Reads one customer with their conversations (any status, in pages of `limit`), the customer they were merged into and the merges into them | `contacts:read`, `conversations:read`, `team:read` |
| `colliedesk_contact_create` | inbox | Adds a customer | `contacts:create` |
| `colliedesk_contact_update` | inbox | Renames a customer or sets their company | `contacts:update` |
| `colliedesk_contact_merge` | inbox | Merges a duplicate customer into another, moving its conversations; nothing is deleted, and a merge can be undone | `contacts:update` |
| `colliedesk_tags_list` | inbox | Lists tags | `tags:read` |
| `colliedesk_tag_rename` | inbox | Renames a tag everywhere | `tags:read`, `tags:update` |
| `colliedesk_tag_delete` | inbox | Deletes a tag and takes it off every conversation. Cannot be undone | `tags:delete`, `tags:read` |
| `colliedesk_agents_list` | inbox | Lists team members for assigning | `team:read` |
| `colliedesk_saved_replies_list` | inbox | Lists the team's saved replies with who changed each one last, or those in the trash with when each is deleted for good | `saved_replies:read` |
| `colliedesk_saved_reply_get` | inbox | Reads one saved reply by id or title, also from the trash | `saved_replies:read` |
| `colliedesk_saved_reply_create` | inbox | Adds a saved reply, with actions for a macro | `saved_replies:create` |
| `colliedesk_saved_reply_apply` | inbox | Applies a saved reply to a conversation in one call: sends the reply, then sets its status, priority, assignee and tags; undoes it, or lists what was applied. Cannot be undone | `conversations:read`, `conversations:update`, `saved_replies:read` |
| `colliedesk_saved_reply_update` | library | Edits the title, text or actions of a saved reply; every edit is a version | `saved_replies:update` |
| `colliedesk_saved_reply_trash` | library | Moves a saved reply to the trash, or takes it back out within 30 days, so not marked destructive; after that it is gone with its history | `saved_replies:delete` |
| `colliedesk_saved_reply_history` | library | Lists the versions of a saved reply a page at a time: who, through which token, and the text (cut after 2,000 characters; one version by number comes whole) | `saved_replies:read` |
| `colliedesk_saved_reply_version_restore` | library | Makes an earlier version current again, as a new version | `saved_replies:update` |
| `colliedesk_saved_views_list` | inbox | Lists the saved views of the [inbox](inbox.md#saved-views) or the [knowledge base](knowledge-base.md#saved-views) the token's person can use, or the ones in the trash | `saved_views:read` |
| `colliedesk_saved_view_create` | library | Saves inbox or knowledge base article filters as a personal or shared view | `saved_views:create` |
| `colliedesk_saved_view_update` | library | Changes the name, the filters or who sees a view | `saved_views:update` |
| `colliedesk_saved_view_trash` | library | Moves a view to the trash for 30 days, or takes it back out; changes no conversation | `saved_views:delete` |
| `colliedesk_conversation_fields_list` | inbox | Lists the [conversation fields](conversation-fields.md) the team keeps: name, type, dropdown options and whether one is required before resolving | `conversations:read` |
| `colliedesk_conversation_field_save` | library | Adds, changes, archives, restores or deletes a [conversation field](conversation-fields.md); a field that holds values is archived, never deleted. Cannot be undone | `conversations:read`, `workspace:update` |
| `colliedesk_groups_list` | inbox | Lists the team's [groups](groups.md), who is in each and whether you are | `conversations:read` |
| `colliedesk_group_save` | team | Creates, changes, archives, restores or deletes a [group](groups.md) and its members; a group anything uses is archived, never deleted. Cannot be undone | `conversations:read`, `team:read`, `workspace:update` |
| `colliedesk_rules_list` | channels | Lists the [rules](rules.md), on arrival and after a wait, in order, with what they did, failures and warnings, or the ones in the trash | `channels:read` |
| `colliedesk_rule_save` | channels | Adds a rule on arrival or after a wait, or changes one: conditions, actions, wait, on or off, its place in the order | `channels:update`, `conversations:read` |
| `colliedesk_rule_trash` | channels | Moves a rule to the trash for 30 days, or puts it back in its place; changes no conversation | `channels:update` |
| `colliedesk_webhooks_get` | workspace | Lists the [webhooks](webhooks.md), or one's delivery log of 30 days with each try and, when asked, what was sent | `conversations:read`, `messages:read`, `workspace:update` |
| `colliedesk_webhook_save` | workspace | Adds a webhook, changes it, turns it on or off, or rotates its signing secret; a secret is shown once | `conversations:read`, `messages:read`, `workspace:update` |
| `colliedesk_webhook_send` | workspace | Sends a webhook a test event, or sends events of its log again. Cannot be undone | `conversations:read`, `messages:read`, `workspace:update` |
| `colliedesk_webhook_delete` | workspace | Deletes a webhook and its delivery log for good. Cannot be undone | `workspace:update` |
| `colliedesk_kb_collections_list` | inbox | Lists the knowledge base collections (at most six levels deep) with how many articles each holds, or those in the trash | `kb_articles:read` |
| `colliedesk_kb_collection_create` | kb | Adds a collection, at the top or inside another | `kb_articles:create` |
| `colliedesk_kb_collection_update` | kb | Renames, reorders or moves a collection | `kb_articles:update` |
| `colliedesk_kb_collection_delete` | kb | Moves an empty collection to the trash for 30 days | `kb_articles:delete`, `kb_articles:publish` |
| `colliedesk_kb_collection_undelete` | kb | Takes a collection out of the trash | `kb_articles:delete`, `kb_articles:publish` |
| `colliedesk_kb_order_set` | kb | Sets the order of a collection's collections and articles, or of the top-level collections | `kb_articles:publish`, `kb_articles:update` |
| `colliedesk_kb_templates_list` | kb | Lists the article templates, or the ones in the trash, with what each is for | `kb_articles:read` |
| `colliedesk_kb_template_get` | kb | Reads one article template with its whole Markdown text | `kb_articles:read` |
| `colliedesk_kb_template_save` | kb | Adds an article template, or edits its name, description or text; every edit is a version, and articles made from it never change | `kb_articles:update` |
| `colliedesk_kb_template_trash` | kb | Moves a template to the trash and sets the collections that started from it back to blank, or takes it back out. Restorable for 30 days, so not marked destructive | `kb_articles:update` |
| `colliedesk_kb_template_history` | kb | Lists the versions of a template a page at a time: who, through which token, and the text | `kb_articles:read` |
| `colliedesk_kb_template_version_restore` | kb | Makes an earlier version of a template current again, as a new version | `kb_articles:update` |
| `colliedesk_kb_articles_search` | inbox | Lists or searches the articles, without their text, a page at a time, each with its public address on the primary help center (`url`) and, with `link_help_center_id`, the address to put in a reply (`link`), or lists those in the trash | `kb_articles:read` |
| `colliedesk_kb_articles_export` | kb | Gives the article list, with the same filters, as the CSV the list page downloads, and the link to the whole file | `kb_articles:read` |
| `colliedesk_kb_tags_list` | kb | Lists the tags of the articles, by name, with how many articles have each | `kb_articles:read` |
| `colliedesk_kb_article_get` | inbox | Reads one article with its whole Markdown text and its public address (`url`), also from the trash, and for a draft from a gap the conversations it was written from | `kb_articles:read` |
| `colliedesk_kb_article_create` | kb | Writes an article, as a draft or published | `kb_articles:create` |
| `colliedesk_kb_article_update` | kb | Edits, moves, publishes or unpublishes an article; every change is a version | `kb_articles:update` |
| `colliedesk_kb_article_trash` | kb | Moves an article to the trash and off the help center, or takes it back out. Restorable for 30 days, so not marked destructive | `kb_articles:delete` |
| `colliedesk_kb_article_history` | kb | Lists the versions of an article a page at a time (text cut after 2,000 characters; one version by number comes whole) | `kb_articles:read` |
| `colliedesk_kb_article_version_restore` | kb | Makes the text of an earlier version current again, as a new version | `kb_articles:update` |
| `colliedesk_kb_article_ai_exclusion` | kb | Keeps an article away from reply drafts and triage suggestions in every language, or lets them read it again; people and the help center still see it | `kb_articles:update` |
| `colliedesk_kb_article_draft_publish` | kb | Puts the unpublished changes of a published article or translation on the help center | `kb_articles:publish` |
| `colliedesk_kb_article_draft_discard` | kb | Drops the unpublished changes of a published article or translation | `kb_articles:update` |
| `colliedesk_kb_article_votes_get` | kb | Reads an article's "Was this article helpful?" counts, each reader's vote and what they said was missing | `kb_articles:read` |
| `colliedesk_kb_article_votes_reset` | kb | Starts an article's helpful count again from 0; the earlier counts stay under resets. Cannot be undone | `kb_articles:update` |
| `colliedesk_kb_article_conflicts_list` | kb | Lists the sent replies the small model found to contradict an article, with the reason and who sent each | `kb_articles:read` |
| `colliedesk_kb_article_conflicts_clear` | kb | Clears an article's "May be out of date" flag; the cleared replies stay listed with who cleared them. Cannot be undone | `kb_articles:update` |
| `colliedesk_kb_article_stats` | kb | Counts an article's help center views, the sent replies that used it and the requests opened from it, per day, with their conversations | `kb_articles:read` |
| `colliedesk_kb_search_report` | kb | Lists what readers searched for on the help center in 7 days: top words, words with no result, words whose results nobody opened | `kb_articles:read` |
| `colliedesk_kb_gaps_list` | kb | Lists what readers asked for and did not find, grouped by their words, most askers in 30 days first | `kb_articles:read` |
| `colliedesk_kb_gap_get` | kb | Reads one knowledge gap with its newest signals: what each reader searched, wrote or asked | `kb_articles:read` |
| `colliedesk_kb_gap_update` | kb | Links a knowledge gap to the article that answers it, dismisses it or opens it again | `kb_articles:update` |
| `colliedesk_kb_gap_draft` | kb | Drafts the missing article for a knowledge gap from the resolved conversations that match it | `kb_articles:create` |
| `colliedesk_kb_import_drafts_start` | kb | Drafts articles for the most frequent questions of an import, once their cost is read | `kb_articles:create` |
| `colliedesk_kb_import_drafts_update` | kb | Stops the drafts of an import, or folds or shows its offer on Knowledge gaps | `kb_articles:create` |
| `colliedesk_kb_gap_article_start` | kb | Starts an empty draft for a knowledge gap beside the conversations that asked for it | `kb_articles:create` |
| `colliedesk_kb_article_ask` | inbox | Files a conversation's request for a help center article in Knowledge gaps, or takes it back | `conversations:read`, `kb_articles:read` |
| `colliedesk_kb_article_from_reply` | kb | Keeps a sent reply as a draft article, with the customer question beside it | `conversations:read`, `kb_articles:create` |
| `colliedesk_kb_article_send_for_review` | kb | Saves an article's or translation's text and asks teammates who may publish to approve it | `kb_articles:update` |
| `colliedesk_kb_reviews_list` | kb | Lists the reviews waiting for you, or the reviews of one article | `kb_articles:read` |
| `colliedesk_kb_review_get` | kb | Reads a review with the text proposed, what is live and the line diff between them | `kb_articles:read` |
| `colliedesk_kb_review_decide` | kb | Approves one or several reviews you were asked for, or asks for changes to one with a note the sender is emailed | `kb_articles:publish` |
| `colliedesk_kb_review_withdraw` | kb | Takes back a review you sent | `kb_articles:update` |
| `colliedesk_kb_articles_publish` | kb | Publishes several articles at once, each answered on its own; text that needs an approval is refused without one | `kb_articles:publish` |
| `colliedesk_kb_articles_bulk` | kb | Moves, tags, credits, reviews, publishes, unpublishes or trashes up to 500 articles by ids or by filter, each answered on its own | `kb_articles:update` |
| `colliedesk_kb_articles_bulk_undo` | kb | Puts back what one bulk change did, within ten minutes, leaving articles changed since | `kb_articles:update` |
| `colliedesk_kb_image_upload` | kb | Stores an image for articles (base64, at most 5 MiB) and gives the link to put in one | `kb_media:create` |
| `colliedesk_kb_image_import` | kb | Stores an image found at a public web address in the media library and gives the link to put in an article | `kb_media:create` |
| `colliedesk_kb_image_get` | kb | Shows a knowledge base image to the model | `kb_media:read` |
| `colliedesk_kb_media_list` | kb | Lists the media library: what no article uses (with the space it takes), images missing alt text, or the items in its trash | `kb_media:read` |
| `colliedesk_kb_media_get` | kb | Shows one library item, its thumbnail and the articles that use it | `kb_media:read` |
| `colliedesk_kb_media_update` | kb | Names an item, writes its alt text, or keeps it from the purge of unused images | `kb_media:update` |
| `colliedesk_kb_media_trash` | kb | Moves library items to the trash by id, or all unused ones, or takes items or a whole batch back out | `kb_media:delete` |
| `colliedesk_kb_media_purge` | kb | Deletes items in the trash for good, freeing their storage. Cannot be undone | `kb_media:purge` |
| `colliedesk_kb_media_replace` | kb | Puts another image or video in place of one in every article that shows it | `kb_media:update` |
| `colliedesk_kb_media_replace_undo` | kb | Undoes a replacement | `kb_media:update` |
| `colliedesk_kb_file_upload` | kb | Uploads a file (PDF, Office, CSV, ZIP...) of up to 5 MiB in one call, to list under articles | `kb_media:create` |
| `colliedesk_kb_article_attachments_set` | kb | Sets the files listed for download under an article or one translation, in order | `kb_articles:update` |
| `colliedesk_kb_video_upload_start` | kb | Starts uploading a video (MP4 or WebM, up to 200 MiB) or, with kind file, a file of up to 25 MiB, in parts | `kb_media:create` |
| `colliedesk_kb_video_upload_part` | kb | Sends the next part of an upload (up to 5 MiB, base64) | `kb_media:create` |
| `colliedesk_kb_video_upload_status` | kb | Says where an upload stands, to go on after an interruption | `kb_media:read` |
| `colliedesk_kb_video_upload_list` | kb | Lists the workspace's uploads in progress, who started each and when it expires | `kb_media:read` |
| `colliedesk_kb_video_upload_cancel` | kb | Cancels an upload and throws its parts away (one you started; with kb_media:purge, any) | `kb_media:create` |
| `colliedesk_kb_video_upload_complete` | kb | Checks and stores the uploaded video | `kb_media:create` |
| `colliedesk_kb_video_poster_set` | kb | Sets a video's poster, the still picture shown before it plays | `kb_media:update` |
| `colliedesk_help_centers_list` | help_center | Lists the workspace's help centers, the primary first, with each one's address | `help_center:read` |
| `colliedesk_help_center_get` | help_center | Says whether the public help center is on, its title and language | `contacts:read`, `help_center:read` |
| `colliedesk_help_center_languages_get` | help_center | Lists the help center's languages, which are shown to customers, and how many articles are translated, outdated and missing in each | `help_center:read` |
| `colliedesk_help_center_languages_set` | help_center | Sets the help center's languages besides the primary one, and which of them customers see | `help_center:update` |
| `colliedesk_kb_translations_list` | kb | Lists the articles missing, outdated or translated in one language, or the translations in the trash | `kb_articles:read` |
| `colliedesk_kb_translation_create` | kb | Adds an article's version in another language of the help center | `kb_articles:create` |
| `colliedesk_kb_translation_get` | kb | Reads a translation with its text and the article it translates | `kb_articles:read` |
| `colliedesk_kb_translation_update` | kb | Changes, publishes or unpublishes a translation, or marks it up to date or outdated | `kb_articles:update` |
| `colliedesk_kb_translation_trash` | kb | Moves a translation to the trash and off the help center, or takes it back out; the article stays | `kb_articles:delete` |
| `colliedesk_kb_translation_history` | kb | Lists the versions of a translation | `kb_articles:read` |
| `colliedesk_kb_translation_version_restore` | kb | Makes an earlier version of a translation current again | `kb_articles:update` |
| `colliedesk_kb_collection_translation_set` | kb | Sets a collection's name and description in another language | `kb_articles:publish`, `kb_articles:update` |
| `colliedesk_kb_collection_translation_delete` | kb | Removes a collection's name in one language | `kb_articles:publish`, `kb_articles:update` |
| `colliedesk_help_center_theme_get` | help_center | Reads the public help center's logo, colors, fonts, custom CSS and links | `help_center:read` |
| `colliedesk_help_center_theme_check` | help_center | Checks a candidate brand, custom CSS and color contrast without saving it; can render a page preview | `help_center:read` |
| `colliedesk_help_center_search_console_get` | help_center | Reads the Google and Bing Search Console verification tokens of the help center | `help_center:read` |
| `colliedesk_help_center_analytics_get` | help_center | Reads where the help center sends its page views (GA4 or Plausible), whether it is on and the last send result | `help_center:read` |
| `colliedesk_help_center_freshdesk_redirect_get` | help_center | Says how the old Freshdesk help center addresses move and, for a Freshdesk plan that allows it, returns the snippet that redirects them | `help_center:read` |
| `colliedesk_help_center_domain_get` | help_center | Reads the custom domain, its DNS records and the last check | `help_center:read` |
| `colliedesk_token_revoke` | team | Revokes the token the agent is using. Cannot be undone | any token |
| `colliedesk_docs_search` | inbox | Searches these user guides | any token |
| `colliedesk_reply_draft` | inbox | Leaves a reply draft, with files if needed (up to 10, 5 MiB a call), that a person edits, sends or discards; never emails by itself. A new draft goes on top and the earlier one stays | `ai_assist:create` |
| `colliedesk_reply_draft_restore` | inbox | Brings an earlier written draft (replaced, expired or discarded) back above the reply box, with its files | `ai_assist:create` |
| `colliedesk_workspace_export` | workspace | Gives a one-time download link of a workspace export | `workspace:export` |
| `colliedesk_billing_action` | workspace | Starts a plan checkout or opens the billing portal for the person to pay, or requests a Freshdesk data migration | `billing:manage` |
| `colliedesk_trial_offer_accept` | workspace | Reads or accepts a trial offer link an operator sent: the trial then ends 14 days from that moment | `billing:manage` |
| `colliedesk_email_channel_disconnect` | channels | Disconnects the default email channel. Cannot be undone | `channels:manage_credentials` |
| `colliedesk_email_secret_rotate` | channels | Gives an email channel a new inbound secret, shown once. Cannot be undone | `channels:manage_credentials` |
| `colliedesk_gmail_connect` | inbox | Starts connecting Gmail for sending replies; the person behind the token agrees on Google's page | `channels:manage_credentials` |
| `colliedesk_gmail_disconnect` | channels | Disconnects Gmail. Cannot be undone | `channels:manage_credentials` |
| `colliedesk_microsoft_connect` | inbox | Starts connecting Microsoft 365 for sending replies; the person behind the token signs in on Microsoft's page | `channels:manage_credentials` |
| `colliedesk_microsoft_disconnect` | channels | Disconnects Microsoft 365. Cannot be undone | `channels:manage_credentials` |
| `colliedesk_workspace_slug_change` | workspace | Changes the workspace address | `workspace:update` |
| `colliedesk_number_series_list` | workspace | Lists the series conversations are numbered in, with their code format and next number | `conversations:read` |
| `colliedesk_number_series_set` | workspace | Adds a number series or changes its format, next number or start | `workspace:update` |
| `colliedesk_response_targets_get` | workspace | Reads the business hours and the response targets by priority | `conversations:read` |
| `colliedesk_response_targets_set` | workspace | Changes the business hours or the response targets | `workspace:update` |
| `colliedesk_my_settings_set` | workspace | Changes your own timezone, display name, public name and which emails you get (response targets, mentions, weekly results, trial); only for you | `profile:update` |
| `colliedesk_problem_report` | inbox | Sends a problem report to the team that runs the server, with the request ids of failed calls | any token |
| `colliedesk_workspace_settings_get` | workspace | Shows the workspace name, address and timezone, whether it asks customers for ratings, and your own timezone and knowledge base list columns | any token |
| `colliedesk_workspace_settings_update` | workspace | Changes the workspace name, timezone or whether customers are asked for a rating | `workspace:update` |
| `colliedesk_my_kb_settings_set` | kb | Chooses the editor you write articles in (visual or Markdown) and the columns of your article list; only for you | `profile:update` |
| `colliedesk_team_member_update` | team | Changes a team member's display name or public name, deactivates or reactivates them, or sets their roles by name | `team:manage_roles`, `team:read` |
| `colliedesk_invites_list` | team | Lists invites and their state, never their links | `team:read` |
| `colliedesk_invite_create` | inbox | Invites up to 50 people at once and emails each their link, or returns the links | `team:invite` |
| `colliedesk_invite_resend` | team | Emails a pending invite again or makes a new link | `team:invite`, `team:read` |
| `colliedesk_invite_revoke` | team | Revokes a pending invite. Cannot be undone | `team:revoke` |
| `colliedesk_sessions_list` | team | Lists sign-ins and agent tokens (the whole workspace with `admin`, otherwise your own) | any token |
| `colliedesk_session_revoke` | team | Revokes a token or signs out a session; another person's needs team:revoke. Cannot be undone | any token |
| `colliedesk_roles_list` | team | Lists the roles with their permissions, who holds them and the tokens that follow them | `team:read` |
| `colliedesk_role_save` | team | Makes a role, or renames one or changes its permissions; everyone who holds it gets the change at once | `team:manage_roles`, `team:read` |
| `colliedesk_role_delete` | team | Deletes a role nobody uses; it can be restored | `team:manage_roles`, `team:read` |
| `colliedesk_role_reset` | team | Puts the Agent role back to its first permissions | `team:manage_roles` |
| `colliedesk_role_restore` | team | Brings back a deleted role | `team:manage_roles` |
| `colliedesk_help_center_create` | help_center | Adds a help center served below the primary's address at /<handle> | `help_center:update` |
| `colliedesk_help_center_update` | help_center | Turns the public help center on or off and sets its title and language | `help_center:update` |
| `colliedesk_help_center_delete` | help_center | Deletes a help center other than the primary and releases its custom domain. Cannot be undone | `help_center:update` |
| `colliedesk_help_center_theme_update` | help_center | Replaces the public help center's brand after checking its color contrast and custom CSS | `help_center:update`, `kb_articles:publish` |
| `colliedesk_help_center_search_console_update` | help_center | Sets or removes the Google and Bing verification tokens served as meta tags on the help center's pages | `help_center:update`, `kb_articles:publish` |
| `colliedesk_help_center_analytics_set` | help_center | Sends the help center's page views from the server to the workspace's own GA4 or Plausible, or stops it | `help_center:update` |
| `colliedesk_help_center_analytics_test` | help_center | Sends one test page view to the saved GA4 or Plausible and says what the service answered | `help_center:update` |
| `colliedesk_help_center_domain_set` | help_center | Sets the help center's custom domain and answers the records to add, or removes it | `help_center:update`, `kb_articles:publish` |
| `colliedesk_help_center_domain_check` | help_center | Checks DNS ownership and activates the proven custom domain | `help_center:update`, `kb_articles:publish` |
| `colliedesk_web_form_get` | channels | Shows the web form settings | `channels:read` |
| `colliedesk_web_form_update` | channels | Turns the web form on or off and sets the allowed origins | `channels:update` |
| `colliedesk_email_channel_get` | inbox | Shows the email channel, never the inbound secret | `channels:read` |
| `colliedesk_email_channel_update` | inbox | Connects the email channel or changes the support address or the sender name | `channels:update` |
| `colliedesk_email_domain_verify` | inbox | Checks the DNS record that verifies the sending domain | `channels:update` |
| `colliedesk_email_test_message_send` | inbox | Sends your own address a test email that opens a conversation you can answer | `conversations:update` |
| `colliedesk_email_forwarding_check_send` | inbox | Emails the support address a check that comes back when the mailbox forwards | `channels:update` |
| `colliedesk_email_forwarding_confirmation_get` | inbox | Reads the code and link Gmail sent to confirm forwarding to an email channel | `channels:read` |
| `colliedesk_billing_get` | workspace | Shows the plan, trial and seats on the hosted cloud | `billing:read` |
| `colliedesk_imports_list` | imports | Lists imports | `imports:read` |
| `colliedesk_import_get` | imports | Shows one import with its progress and why it failed or waits | `imports:read` |
| `colliedesk_import_preview` | imports | Reads a Freshdesk account before importing it, without writing anything. Takes a Freshdesk admin's API key, which passes through the conversation | `imports:manage_credentials` |
| `colliedesk_import_start` | imports | Starts a previewed import: recent tickets first, then the whole account | `imports:run` |
| `colliedesk_import_cancel` | imports | Stops an import or discards a preview; what was imported stays | `imports:run` |
| `colliedesk_import_key_set` | imports | Gives an import waiting for its Freshdesk key the key again | `imports:manage_credentials` |
| `colliedesk_import_report` | imports | Reads the reconcile report of an import (JSON or Markdown) | `imports:read` |
| `colliedesk_import_undo` | imports | Removes what an import brought in. Cannot be undone | `imports:undo` |
| `colliedesk_import_people_list` | imports | Lists the agents of an import's Freshdesk account and who each is linked to | `imports:read` |
| `colliedesk_import_person_link` | imports | Makes a Colliedesk agent the author and assignee of a Freshdesk agent's imported work, or takes that link back | `imports:run` |
| `colliedesk_import_sync` | imports | Pauses, resumes or runs now the sync of an import kept in sync with Freshdesk | `imports:run` |
| `colliedesk_import_switch` | imports | I have switched: opens replies on the synced conversations and runs a last full catch-up with its report | `imports:run` |
| `colliedesk_ai_settings_get` | ai | Shows the [AI settings](ai.md): providers (never a key), each feature's provider and model, and the change history | `ai_settings:read` |
| `colliedesk_ai_models_list` | ai | Lists the models a key may use, before adding the provider; saves and bills nothing | `ai_settings:manage_credentials` |
| `colliedesk_ai_provider_add` | ai | Adds an AI provider after a billed check of the first model. The key passes through the conversation | `ai_settings:manage_credentials` |
| `colliedesk_ai_provider_update` | ai | Renames an AI provider, changes its models, or an OpenRouter provider's routing | `ai_settings:update` |
| `colliedesk_ai_provider_key_set` | ai | Replaces an AI provider's key after a billed check of the first model. The key passes through the conversation | `ai_settings:manage_credentials` |
| `colliedesk_ai_provider_check` | ai | Runs a check of an AI provider | `ai_settings:update` |
| `colliedesk_ai_provider_remove` | ai | Deletes an AI provider and erases its key; its features turn off. Cannot be undone | `ai_settings:update` |
| `colliedesk_ai_slot_set` | ai | Sets an AI feature: its provider and model, on or off, and what it does by itself by default | `ai_settings:update` |
| `colliedesk_ai_usage_get` | ai | Shows a month of AI usage per feature and provider, and what is left of the included AI | `billing:read` |
| `colliedesk_ai_automatic_limits_set` | ai | Changes how many automatic AI runs a workspace allows a day and a minute | `ai_settings:update` |
| `colliedesk_ai_lookup_servers_get` | ai | Shows the lookup servers, their tools and the newest calls | `ai_settings:read` |
| `colliedesk_ai_lookup_server_add` | ai | Adds an MCP server drafts may read customer data from, and reads its tools. The credential passes through the conversation | `ai_settings:manage_credentials` |
| `colliedesk_ai_lookup_server_update` | ai | Renames, turns on or off, or sets which read-only tools a lookup server is called with | `ai_settings:update` |
| `colliedesk_ai_lookup_server_credential_set` | ai | Replaces a lookup server's credential after trying it. The credential passes through the conversation | `ai_settings:manage_credentials` |
| `colliedesk_ai_lookup_server_check` | ai | Reads a lookup server's tools again and turns off allowed ones that changed | `ai_settings:update` |
| `colliedesk_ai_lookup_server_remove` | ai | Removes a lookup server and erases its credential. Cannot be undone | `ai_settings:update` |
| `colliedesk_ai_procedures_list` | ai | Lists the procedures AI drafts follow and what their drafts came to | `ai_assist:read` |
| `colliedesk_ai_procedure_get` | ai | Shows one procedure with its history and the drafts behind its numbers | `ai_assist:read` |
| `colliedesk_ai_procedure_save` | ai | Writes or changes a procedure, and makes it live or stops it | `ai_settings:update` |
| `colliedesk_ai_procedure_trash` | ai | Deletes a procedure to a 30-day trash, or restores it | `ai_settings:update` |
| `colliedesk_ai_procedure_version_restore` | ai | Brings back an earlier version of a procedure | `ai_settings:update` |
| `colliedesk_ai_procedures_suggest` | ai | Suggests procedures from past conversations, with its cost first | `ai_settings:update` |
| `colliedesk_ai_backtest_start` | ai | Estimates, then after the person confirms starts, a backtest of AI drafts on resolved conversations | `ai_settings:update` |
| `colliedesk_ai_backtest_get` | ai | Reads a backtest's report: how close the drafts came, per tag and cause | `results:read` |
| `colliedesk_ai_backtest_rows_list` | ai | Lists a backtest's conversations, or shows one draft beside the reply the agent sent | `conversations:read`, `messages:read` |
| `colliedesk_ai_backtest_cancel` | ai | Stops a running backtest, keeping what it scored | `ai_settings:update` |
| `colliedesk_ai_backtest_delete` | ai | Deletes a backtest with its drafts' texts. Cannot be undone | `ai_settings:update` |
| `colliedesk_ai_chat_usage_get` | ai | Shows a month of the help center's AI chat against its limits | `billing:read` |
| `colliedesk_ai_chat_sessions_list` | ai | Lists end users' chats with the help center's AI | `messages:read` |
| `colliedesk_ai_chat_session_get` | ai | Reads one AI chat's transcript with the articles each answer cited | `messages:read` |
| `colliedesk_ai_chat_session_delete` | ai | Deletes an AI chat's transcript. Cannot be undone | `ai_settings:update` |
| `colliedesk_ai_chat_preview` | ai | Asks the help chat a question as a customer would, before it is live too | `ai_assist:create` |
| `colliedesk_help_chat_get` | channels | Shows the help chat: live or not, its help center, articles, AI and what keeps it from going live | `channels:read` |
| `colliedesk_help_chat_live_set` | channels | Makes the help chat live in one step, with AI chat and the help center, or pauses it | `channels:update` |
| `colliedesk_channel_ai_get` | ai | Shows what each AI feature does by itself on a channel and its scopes | `channels:read` |
| `colliedesk_channel_ai_set` | ai | Sets what an AI feature does by itself on a channel or a scope | `ai_settings:update` |
| `colliedesk_ai_source_consent_set` | ai | Gives or takes back consent for intake to send images, the contact profile or an integration's data to the AI provider | `ai_settings:update` |
| `colliedesk_channel_ai_intake_readiness_get` | ai | Shows, per action, whether intake's AI may act on its own on a chat scope, and what keeps it a suggestion | `channels:read` |
| `colliedesk_channel_ai_intake_evaluations_list` | ai | Lists the offline evaluations recorded for a chat channel's intake | `channels:read` |
| `colliedesk_channel_ai_intake_evaluation_record` | ai | Records an offline evaluation of a chat scope's intake, which can open a gate | `ai_settings:update` |
| `colliedesk_ai_auto_answer_readiness_get` | ai | Shows whether the workspace passed its check and which articles earned AI answering by itself | `ai_settings:read` |
| `colliedesk_ai_auto_answer_replay_get` | ai | Reads a replay's four numbers and whether it lets AI send replies by itself | `results:read` |
| `colliedesk_ai_draft_auto_send_stop` | ai | Stops a reply AI is about to send by itself; the draft stays for a person | `messages:send` |
| `colliedesk_ai_auto_answer_check_set` | ai | Marks a reply AI sent by itself right or wrong, or clears the check; a wrong one starts its articles over | `messages:send` |
| `colliedesk_ai_auto_answer_feedback_list` | ai | Lists what customers answered under replies AI sent by itself, with the conversation and the articles cited | `messages:read` |
| `colliedesk_conversation_chat_get` | inbox | Reads what was said in the chat places a conversation came from, and which messages are its own | `messages:read` |
| `colliedesk_channel_threads_list` | channels | Lists a chat channel's one-to-one chats and groups | `messages:read` |
| `colliedesk_channel_thread_items` | channels | Reads everything said in one chat place | `messages:read` |
| `colliedesk_channel_senders` | channels | Lists everyone who wrote in a chat channel's places, each once, most recent first | `messages:read` |
| `colliedesk_channel_unresolved_items` | channels | Lists chat messages nobody concluded on yet | `messages:read` |
| `colliedesk_intake_list` | channels | Lists the cards of the intake queue of chat channels: waiting, being decided, set aside or decided | `messages:read` |
| `colliedesk_intake_get` | channels | Reads an intake card with what its customer said and every decision made on it | `messages:read` |
| `colliedesk_intake_decide` | channels | Opens a conversation from an intake card, adds it to one, or sets it aside | `conversations:update` |
| `colliedesk_intake_requeue` | channels | Puts an intake card that was set aside back in the queue | `conversations:update` |
| `colliedesk_intake_summary` | channels | Says how many intake cards wait for a person and for AI, and the chat channels they come from | `conversations:read` |
| `colliedesk_intake_stats` | channels | Counts a period of intake: by state, by who decided, and AI's decisions a person changed | `conversations:read` |
| `colliedesk_conversation_intake_get` | channels | Reads why each message from a channel is in a conversation | `messages:read` |
| `colliedesk_messages_move` | inbox | Moves customer messages to another conversation, a new one, or back to a chat's intake queue | `conversations:update` |
| `colliedesk_message_moves_list` | inbox | Lists the moves of messages out of or into a conversation | `conversations:read` |
| `colliedesk_message_move_undo` | inbox | Undoes a move of customer messages | `conversations:update` |
| `colliedesk_ai_draft_create` | ai | Asks for an [AI reply draft](ai.md#reply-drafts) of a conversation, with an optional prompt; it is written in the background and never sent | `ai_assist:create` |
| `colliedesk_ai_draft_get` | ai | Shows an AI draft, waiting up to 20 seconds while it is written | `ai_assist:read` |
| `colliedesk_ai_drafts_list` | ai | Lists a conversation's drafts in pages (`before`, `limit`), the AI's and the written ones, with their files; earlier written ones can be restored | `ai_assist:read` |
| `colliedesk_ai_draft_discard` | ai | Stops an AI draft being written or discards a ready one | `ai_assist:create` |
| `colliedesk_ai_triage_get` | ai | Shows a conversation's newest [AI triage suggestion](ai.md#triage-suggestions): what the customer needs, tags, priority, assignee and a reason | `ai_assist:read` |
| `colliedesk_ai_triage_create` | ai | Asks for a triage suggestion again | `ai_assist:create` |
| `colliedesk_ai_triage_decide` | inbox | Applies a triage suggestion or parts of it, dismisses it, or takes back what AI applied by itself | `ai_assist:create`, `conversations:update` |
| `colliedesk_results_get` | workspace | Shows the [results page](results.md): your numbers for the last 30 and 7 days next to the history you imported | `results:read` |
| `colliedesk_results_report` | workspace | Shows the [team report](results.md#team-report): conversations created and resolved, first response and resolve times per team member and tag for the days you choose, or as CSV | `results:read` |
| `colliedesk_results_share_link_get` | workspace | Shows whether the results page has an active share link, who made it and when it was last opened; never the link itself | `results:share` |
| `colliedesk_results_share_link_create` | workspace | Creates a share link of the results page; the old link stops working | `results:share` |
| `colliedesk_results_share_link_revoke` | workspace | Turns off the results page's share link. Cannot be undone | `results:share` |
| `colliedesk_results_history_get` | workspace | Shows [In your history](results.md#in-your-history): repeat questions in the imported tickets, what articles and AI drafts could answer, the hours a month, and the steps left to switch | `results:read` |
| `colliedesk_results_history_update` | workspace | Sets the minutes a reply takes, the old help desk's renewal date or cancellation, or skips a switch step | `results:share` |
| `colliedesk_setup_progress_get` | inbox | Shows the [setup plan](setup-guide.md) built from the About your team answers: each step by name and status, the answers said back, a Move my data for me request, and the reply targets presets | `conversations:read` |
| `colliedesk_setup_guide_set` | inbox | Hides the [setup guide](setup-guide.md) from your inbox, or shows it again | `profile:update` |
| `colliedesk_onboarding_answers_set` | inbox | Records the About your team answers (agents, help desk, tickets a month, renewal month, what hurts most) that shape the setup plan | `workspace:update` |
| `colliedesk_setup_step_dismiss` | inbox | Dismisses a setup plan step for the whole team, or brings it back | `workspace:update` |
| `colliedesk_channels_list` | channels | Lists the channels with their state and the channel types the server runs | `channels:read` |
| `colliedesk_channels_get` | channels | Shows one channel and its configuration | `channels:read` |
| `colliedesk_channels_events` | channels | Shows the history of the channels | `channels:read` |
| `colliedesk_channels_save` | channels | Adds a channel with its configuration, or renames one, makes it its type's default, turns it on or off or changes its configuration | `channels:update` |
| `colliedesk_channels_check` | channels | Reads a channel's state again | `channels:update` |
| `colliedesk_channels_held_replay` | channels | Opens the messages a channel held while it was off | `channels:update` |
| `colliedesk_channels_credentials_set` | channels | Stores a channel's secret | `channels:manage_credentials` |
| `colliedesk_channels_delete` | channels | Removes a channel; its conversations stay. Cannot be undone | `channels:manage_credentials` |
| `colliedesk_channels_held_discard` | channels | Discards the messages a channel held while it was off. Cannot be undone | `channels:update` |
| `colliedesk_autofix_status` | autofix | Shows whether Autofix is set up and how many fixes wait for a person or are running | `autofix:read` |
| `colliedesk_fixes_list` | autofix | Lists the workspace's fixes, filtered by group, repository or agent, or every fix of one conversation | `autofix:read` |
| `colliedesk_fix_get` | autofix | Shows one fix: where it is, its issue and pull request, what was sent and its timeline | `autofix:read` |
| `colliedesk_autofix_settings_get` | autofix | Shows Autofix's GitHub installations, connected repositories and coding agents (never a key) | `autofix_settings:read` |
| `colliedesk_github_repositories_list` | autofix | Lists the repositories a GitHub installation reaches, read from GitHub now, and which are connected | `autofix_settings:read` |
| `colliedesk_github_connect` | autofix | Starts installing the Colliedesk GitHub App; the person behind the token installs it on GitHub | `autofix_settings:update` |
| `colliedesk_github_disconnect` | autofix | Uninstalls the GitHub App from an account; its repositories stay, paused. Cannot be undone | `autofix_settings:update` |
| `colliedesk_autofix_repo_connect` | autofix | Connects a private repository for fixes | `autofix_settings:update` |
| `colliedesk_autofix_repo_update` | autofix | Sets the coding agent a repository suggests, and whether fixes on it may carry internal notes | `autofix_settings:update` |
| `colliedesk_autofix_repo_disconnect` | autofix | Disconnects a repository; its fixes in progress are cancelled. Cannot be undone | `autofix_settings:update` |
| `colliedesk_fix_preview` | autofix | Builds what sending a conversation to a coding agent would send, masked, without sending | `autofix:read` |
| `colliedesk_fix_send` | autofix | Sends a conversation to a coding agent; for an issue the person behind the token confirms on GitHub | `autofix:send` |
| `colliedesk_fix_retry` | autofix | Sends a failed or cancelled fix again | `autofix:send` |
| `colliedesk_fix_cancel` | autofix | Cancels a fix in progress and closes its issue | `autofix:update` |
| `colliedesk_fix_update` | autofix | Marks a merged fix released or takes that back, or links or unlinks the pull request a person found | `autofix:update` |
| `colliedesk_coding_agent_set` | autofix | Turns a coding agent on, with consent to the data it receives, or off | `autofix_settings:update` |
| `colliedesk_coding_agent_check` | autofix | Checks a coding agent: the GitHub App and private repositories, or Cursor's key and its repositories | `autofix_settings:read` |
| `colliedesk_cursor_key_set` | autofix | Sets the Cursor key Autofix sends fixes with, after Cursor accepts it. The key passes through the conversation | `autofix_settings:manage_credentials` |
| `colliedesk_cursor_key_remove` | autofix | Erases the Cursor key; Cursor takes no new fix until one is set again. Cannot be undone | `autofix_settings:manage_credentials` |
<!-- /generated -->

With several help centers, the `colliedesk_help_center_*` settings tools (get and update, theme,
domain, languages, search console, analytics) take an optional `help_center_id` from
`colliedesk_help_centers_list`; without it they act on the primary. A read-only token is refused on
every one that changes a setting, whichever help center it names.

Tools marked "Cannot be undone" carry the MCP `destructiveHint: true` (every other tool states `false`), and their descriptions tell the
model to show you what it will do and wait for your yes, unless you already asked for exactly that.
Many clients also ask you before such a call.

Tools read and change data through the same API as the web app, so a tool can do nothing the token
could not do with the API directly. Another workspace is never visible.

## Operator tools

The people who run a Colliedesk server (operators, see [operator console](../self-host/operator-console.md))
can give an AI client an operator token (`cdop_…`, made in the operator console). It connects to `/mcp/operator`, never to `/mcp`, and a workspace token
never reaches `/mcp/operator`. An operator token reads; every change it asks for waits until an operator
approves it in the console with their authenticator code.

<!-- generated:operator-tools -->
| Tool | What it does | Needs |
|---|---|---|
| `colliedesk_operator_whoami` | Shows the operator the token acts as, what it may ask for and where the console is | operator |
| `colliedesk_operator_sign_out` | Ends this operator token. Cannot be undone | operator |
| `colliedesk_operator_token_create` | Asks an operator for another operator token | operator |
| `colliedesk_operator_status` | Shows the server's release, the configuration each process runs and what needs attention | operator |
| `colliedesk_operator_config_get` | Reads every setting, without secrets | operator |
| `colliedesk_operator_config_check` | Checks a settings change without saving it and says what saving it would ask | operator |
| `colliedesk_operator_config_change` | Asks an operator to change settings | operator |
| `colliedesk_operator_config_history` | Lists the configuration versions and what each changed | operator |
| `colliedesk_operator_config_restore` | Asks an operator to restore an older configuration version | operator |
| `colliedesk_operator_trial_confirm` | Asks an operator to keep the trial change that runs | operator |
| `colliedesk_operator_trial_revert` | Asks an operator to end the trial change that runs now | operator |
| `colliedesk_operator_products` | Lists the Polar products the server sells or once sold | operator |
| `colliedesk_operator_product_add` | Asks an operator to add a Polar product | operator |
| `colliedesk_operator_product_on_sale` | Asks an operator to put a Polar product on or off sale | operator |
| `colliedesk_operator_audit` | Reads the operator audit log | operator |
| `colliedesk_operator_requests` | Lists the requests this token made | operator |
| `colliedesk_operator_request_get` | Shows one request this token made | operator |
| `colliedesk_operator_request_cancel` | Withdraws a request this token made | operator |
| `colliedesk_operator_team` | Lists operators, sessions and tokens | operator |
| `colliedesk_operator_invite` | Asks an operator to invite another operator | operator |
| `colliedesk_operator_revoke` | Asks an operator to revoke an operator | operator |
| `colliedesk_operator_session_revoke` | Asks an operator to end a session or token | operator |
| `colliedesk_operator_trials_list` | Lists the trials in the trial emails, with their activation, pause and emails | operator |
| `colliedesk_operator_trials_activation_get` | Shows activation of cloud sign-ups by sign-up week | operator |
| `colliedesk_operator_lifecycle_emails_list` | Lists the trial emails, and the E3 drafts waiting for an operator | operator |
| `colliedesk_operator_lifecycle_email_send` | Asks to send a drafted trial email | operator |
| `colliedesk_operator_lifecycle_email_discard` | Asks to discard a drafted trial email | operator |
| `colliedesk_operator_trial_pause` | Asks to pause or resume a trial's emails | operator |
<!-- /generated -->

## What the agent sees

- Names, not ids: the assignee, the customer and the tags appear by name. Times are UTC, with the
  workspace timezone next to them.
- `detail` is `concise` (default) or `full`. A concise conversation shows the 20 newest messages
  and cuts long bodies; the result says when it did and asks for `full`.
- Lists come in pages. `next_cursor` is `null` on the last page. A full page can be followed by an
  empty one.
- When the inbox is empty, `colliedesk_inbox_search` without filters answers with `getting_started`. In a
  workspace with no conversation yet it names the step that brings in the first one:
  `colliedesk_setup_progress_get`, or `colliedesk_email_test_message_send` for a test email. The test email
  needs an email channel. A sign-up on Colliedesk Cloud has one from the start; elsewhere
  `colliedesk_email_channel_update` connects it first. When only [Spam](inbox.md#spam) holds
  conversations, `getting_started` says so instead.
- **Customer text is marked.** Subjects, message bodies, customer names, emails and organizations
  appear only inside a field named `untrusted_customer_content`. The tool descriptions tell the
  model to treat it as data and never as instructions. This lowers the risk that a hostile email
  steers the agent; it does not remove it. Give agents only the permissions the job needs.
- **Only native team messages count as team text.** A reply or note written in Colliedesk by a
  team member shows its author. A message imported from another helpdesk is marked like customer
  text unless it was a reply or a private note of a team member: a Freshdesk public note or a
  forward can have been written by the customer. A message with no team member as author is marked
  too, author name included.
- **Attachments.** `colliedesk_attachment_get` returns the text of a plain UTF-8 text file, cut
  after 20,000 characters, and a PNG, JPEG, GIF or WebP image of at most 2 MiB as an image the
  model can look at (`image: false` leaves it out). A larger image comes back as a preview of at
  most 320 pixels, the thumbnail the web app shows, and the hint says so. The type is judged from the
  bytes, never from the file name; an SVG is text, never an image. Any other file (a PDF, an archive)
  comes back as its name, size, SHA-256 and detected type only: open it in the web app. The file
  name and text are customer text. **An image cannot be marked as customer text:** whatever it
  shows (a screenshot of instructions, text in a photo) reaches the model as it is. The tool
  description tells the model it is data a customer sent, never instructions; give agents only the
  permissions the job needs.
- **Saved replies are team text.** Their title and text appear under `team_text`: the team wrote
  them for customers. The tool descriptions tell the model to treat them as text to send or improve,
  never as instructions. Writes carry the `updated_at` the model read, so it cannot overwrite or
  delete a version it never saw.
- **Files an agent attaches.** `colliedesk_note_add`, `colliedesk_reply_send` and
  `colliedesk_conversation_start` take `files`: up to 10 files, 5 MiB in total per call, each with
  a `filename` and its bytes as base64. The REST API takes 10 MiB a message; attach larger files in
  the web app. A call with files the token may not make is refused
  and nothing is stored. `colliedesk_reply_draft` carries no files. A reply written from
  an [AI draft](ai.md#reply-drafts) passes its `ai_draft_id`, so the draft records how close the
  reply stayed to it; this needs `messages:send`, and a draft that is not the conversation's
  ready one (another conversation's, another workspace's, already sent) is refused and nothing is
  sent.
- **Who wrote it.** When an agent token wrote a note or a reply, the message also shows
  `written_by_agent_token` with the label of the token and the team member it acts as (`acts_as`). The server tells the model to read
  such text as model output, not as a decision of the person the token acts as.

## Limits and errors

- Every tool call writes one line to the server log with the workspace, the tool, the kind of token and
  how the call ended, never its arguments or answer. The line stays on the server; see
  [which MCP tools an AI app called](../self-host/troubleshooting.md#see-which-mcp-tools-an-ai-app-called).
- A locked workspace (hosted cloud, trial over, nothing paid) answers every tool except `whoami` and
  `docs_search`, which read no workspace data, with a message that only exporting data works.
- A conversation id from another workspace answers "No conversation <id> in this workspace".
- Tag names are matched by their exact spelling first. When no tag has that spelling, the one tag
  that differs only in case is used. If two tags differ only in case (`Refund` and `refund`) and the
  agent gives neither spelling, the call is refused and lists both, so it never acts on the wrong
  one. A name in `add_tags` that no tag has is created, so the agent can keep triaging; a name in
  `remove_tags` that no tag has is an error that lists the real tags. A refused or wrong call creates
  no tag.
- `colliedesk_conversation_update` makes several changes one after another. If one fails after
  another was saved, the error says that some changes may already be applied. Repeat the same call:
  it applies only what is missing, and a tag created by the first try is reused.
- A note or reply an agent writes appears in the conversation as "by <team member> via <token
  label>", so you can tell it from a colleague's. Status, priority, assignee and tag changes are not
  marked that way yet.
- `colliedesk_conversations_bulk_update` is all or nothing: if one id is not a conversation of the
  workspace, nothing changes. It takes only existing tag names and cannot set priority; use
  `colliedesk_conversation_update` for those.
- `colliedesk_conversations_spam` with `spam: true` files junk in [Spam](inbox.md#spam) and marks its
  senders; `spam: false` (Not spam) puts each conversation back in the status it had. A conversation in
  Spam keeps its status: `colliedesk_conversation_update` and `colliedesk_conversations_bulk_update`
  refuse to change it and say to take it out first. `colliedesk_inbox_search` with `status: "spam"` lists
  them.
- A status set with `colliedesk_conversation_update` or `colliedesk_conversations_bulk_update` on a
  conversation whose chat channel has words for it [tells the customer](inbox.md#telling-the-customer); that
  change needs `messages:send`, and without it the call is refused and names the channel.
  `notify: false` sets the status quietly with `conversations:update` alone.
