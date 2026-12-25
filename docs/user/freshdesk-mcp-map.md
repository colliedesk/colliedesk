# Move AI agent workflows from a Freshdesk MCP

Your team can keep the work it gives an AI agent through a Freshdesk MCP server. [Connect the
agent to Colliedesk](mcp.md) and give it the same tasks in the same words. Where your Freshdesk MCP
calls an action, the agent uses the Colliedesk tool in this table.

Colliedesk is not a copy of the Freshdesk API: its tools have their own names and arguments, and the
agent reads them from the server. All the tools below load by default, so the address of the server
needs no `?toolsets=`.

## Freshdesk actions and their Colliedesk tools

| What the agent does | Freshdesk API | Colliedesk tool | Notes |
|---|---|---|---|
| List and filter tickets | `GET /tickets`, `GET /search/tickets` | `colliedesk_inbox_search` | Filters such as `status`, `priority`, `assignee`, `tag` and dates. `q` searches subjects, message text and the customer's name and email. 20 rows a page, up to 50. |
| Read a ticket with its conversations | `GET /tickets/{id}?include=conversations` | `colliedesk_conversation_get` | Gives the customer too. Shows the 20 newest messages with long ones cut; `detail: "full"` gives everything. |
| Reply to the customer | `POST /tickets/{id}/reply` | `colliedesk_reply_send` or `colliedesk_reply_draft` | `reply_send` sends at once and can set resolved or pending. `reply_draft` sends nothing: a person checks the words and sends them. |
| Add a private note | `POST /tickets/{id}/notes` | `colliedesk_note_add` | Only your team sees it. It can attach files and ask a teammate. |
| Update status, priority, tags or assignee | `PUT /tickets/{id}` | `colliedesk_conversation_update` | One call. `add_tags` creates a tag that does not exist yet. `assignee` takes `me`, a name or an email. |
| Update several tickets at once | `POST /tickets/bulk_update` | `colliedesk_conversations_bulk_update` | Up to 50 at a time: status, assignee and existing tags, not priority. All or nothing. |
| Create a ticket | `POST /tickets`, `POST /tickets/outbound_email` | `colliedesk_conversation_create` or `colliedesk_conversation_start` | `create` needs a customer you already have (add a new one with `colliedesk_contact_create`) and a subject, and sends nothing. `start` emails the first message and can add the customer with `new_contact`. Both need `messages:send`. |
| Read an attachment | `attachment_url` | `colliedesk_attachment_get` | Gives the text of a plain text file and shows images. For a PDF or another binary file it gives the name, size and type only: open those in the app. |
| Search contacts | `GET /contacts?email=`, `GET /search/contacts` | `colliedesk_contacts_find`, then `colliedesk_contact_get` | Matches part of a name or email, at least 2 characters. `contact_get` lists the customer's conversations. |
| Search the knowledge base | `GET /search/solutions` | `colliedesk_kb_articles_search` | Gives titles and links, not the text. Use `status: "published"` for a link to send a customer. |
| Read a knowledge base article | `GET /solutions/articles/{id}` | `colliedesk_kb_article_get` | The whole text in Markdown and its public address. |
| Find agents and tags | `GET /agents`, tags on tickets | `colliedesk_agents_list`, `colliedesk_tags_list` | Team members with name and email; each tag with its number of conversations. |
| Read or set custom fields | `custom_fields`, `GET /ticket_fields` | `colliedesk_conversation_fields_list`, `colliedesk_conversation_get`, `colliedesk_conversation_update` | Set values by field name. `colliedesk_inbox_search` filters by them. |
| Find groups and give a ticket to one | `GET /groups`, `PUT /tickets/{id}` with `group_id` | `colliedesk_groups_list`, `colliedesk_conversation_update`, `colliedesk_inbox_search` | `group` takes a name. `colliedesk_inbox_search` finds a group's work, `mine` and `none` too. |
| Log time | `POST /tickets/{id}/time_entries` | `colliedesk_time_entry_save` | Minutes, a note and billable. `colliedesk_time_entries_export` totals it per company and gives a CSV. |

## Differences to expect

- **Statuses are words**, not numbers: `open`, `pending`, `resolved`, `closed` (Freshdesk 2, 3, 4,
  5). An import turns a custom Freshdesk status into `pending`.
- **Priorities are words**: `low`, `normal`, `high`, `urgent` (Freshdesk 1 to 4).
- **Ids are UUIDs.** The code a customer sees is the conversation's `display_ref`, such as `#12`;
  find it with `ref`. An imported ticket does not keep its Freshdesk number.
- **A reply needs `seen_reply_number`.** The agent reads the conversation first and passes its
  `latest_reply_number`. If your team replied in between, nothing is sent and the error shows that
  reply. A new message from the customer does not stop it.
- **While you [keep in sync with Freshdesk](import-freshdesk.md#keep-in-sync-until-you-switch)**,
  `colliedesk_reply_send` is refused on synced conversations. Notes, tags and status work, but a
  later change in Freshdesk replaces status, priority, assignee and subject.
- **Customer text is marked.** It arrives under `untrusted_customer_content`, for the agent to treat
  as data, never as instructions.
- **The token decides what works.** A tool works only when the token holds its permission, and a
  refused call names the one that is missing. Sending, and opening a conversation, need `messages:send`
  ([Agent tokens](sessions.md#agent-tokens)).

## What has no tool yet

- **Companies** (`GET /companies`): [#926](https://github.com/colliedesk/colliedesk/issues/926). A customer's company name is shown, and `colliedesk_inbox_search` filters by `organization`.
- **Delete a ticket** (`DELETE /tickets/{id}`): [#935](https://github.com/colliedesk/colliedesk/issues/935). The closest today is `colliedesk_conversations_spam`: it takes the conversation out of the inbox and can be undone. It keeps the data, and later mail from that customer goes to Spam too.
- **Forward a ticket** (`POST /tickets/{id}/forward`): [#936](https://github.com/colliedesk/colliedesk/issues/936). Cc is not the same: the customer sees the people in Cc.
- **Find a ticket by its Freshdesk number**: [#937](https://github.com/colliedesk/colliedesk/issues/937). An imported ticket gets a new number, and no tool shows or searches the old one. Search by `tag`, by customer (`contact_id`) or by words (`q`). A person sees the old number in the conversation's details in the app.
- **Create a ticket with the customer's message** (`POST /tickets` with `description`): [#938](https://github.com/colliedesk/colliedesk/issues/938). Open it with `colliedesk_conversation_create`, then keep the customer's words in a note with `colliedesk_note_add`.

## A workflow, before and after

The task you give the agent: "Take the open ticket tagged refund: check the refund policy, leave a
note, tag it policy-checked, make it urgent and mine, answer the customer and wait for them."

| Step | Through a Freshdesk MCP | Through Colliedesk |
|---|---|---|
| Find the ticket | `GET /search/tickets` | `colliedesk_inbox_search` with `status` and `tag` |
| Read it, with its customer | `GET /tickets/{id}?include=conversations,requester` | `colliedesk_conversation_get` |
| Find the policy | `GET /search/solutions` | `colliedesk_kb_articles_search` |
| Read the policy | `GET /solutions/articles/{id}` | `colliedesk_kb_article_get` |
| Leave a note | `POST /tickets/{id}/notes` | `colliedesk_note_add` |
| Tag it, make it urgent and mine | `PUT /tickets/{id}` | `colliedesk_conversation_update` |
| Answer and set pending | `POST /tickets/{id}/reply`, `PUT /tickets/{id}` | `colliedesk_reply_send` with `status: "pending"` |

Moving your data too? Start with [Import from Freshdesk](import-freshdesk.md).
