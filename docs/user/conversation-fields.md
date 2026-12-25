# Conversation fields

Fields your team keeps on every conversation, such as an order number, a product or a delivery
date. You fill them in beside the conversation and filter the inbox by them.

## Add a field

In **Settings → Conversation fields**, select **Add field**, give it a name and a type:

| Type | For |
|---|---|
| **Text** | An order number, an address, notes. Up to 10,000 characters |
| **Dropdown** | One choice from your list, up to 1,000 options |
| **Number** | An amount or a quantity. Long numbers keep every digit |
| **Date** | A delivery or renewal date: a day, without a time |

A field keeps its type for good. To use another type, add a new field and archive the old one.
Everyone who can read conversations sees the fields; only people who can change workspace settings
(admins) add or change them. A workspace has at most 100 fields in use, 300 with the archived ones.

## Fill them in

The **Fields** block in a conversation's details lists every field. A change is saved at once. Clearing
a value is allowed, also on a resolved conversation.

## Needed to resolve

Turn on **Needed to resolve** on a field, and a person or an AI agent cannot move an open or pending
conversation to Resolved or Closed while it is empty. Turning it on later reopens nothing, and going
from Resolved to Closed does not ask again.

| How a conversation gets resolved or closed | With an empty needed field |
|---|---|
| **Resolve**, a shortcut or the status menu | Refused, naming the fields |
| **Send and resolve** | Nothing is sent; the fields are named first |
| A [saved reply](saved-replies.md) that changes the status | Refused before anything is sent or changed |
| A bulk change | Nothing changes; the conversations that need a field are listed, and you can resolve the others |
| The API or an AI agent | Refused, naming the fields. One call can fill them and set the status |
| [Rules](rules.md), also rules that act after a wait | Goes through: a rule was written by an admin, often to clear automated mail |
| Closing after a resolved conversation stayed quiet, and AI closing | Goes through |
| A Zalo group only your team wrote in, merging, undoing a merge or a saved reply, **Not spam** | Goes through |
| An [import](import-freshdesk.md) or sync, and sandbox example data | Goes through: the status comes from the other system |

To find resolved conversations that are still missing a value, filter by the field's **Empty**.

## Filter and save views

**Filter** in the inbox lists each field. Tick dropdown options, type the exact words of a text field
(case does not matter), or give a number or date range. **Any value** and **Empty** work for every
field. Several options of one field show conversations with any of them; conditions on different
fields all apply. A [saved view](inbox.md#saved-views) keeps them.

## Archive or delete

**Archive** hides a field and keeps every value. The values stay in the [export](export.md), a
conversation that has one still shows it, and **Restore** brings the field back. A value of an archived
field can be cleared but not changed. Restoring is refused while another field has the same name.

**Delete** is only for a field that no conversation ever had a value of and no saved view filters by.
Options work the same way: an archived option stays on the conversations that have it.

## Import from Freshdesk

The [Freshdesk import](import-freshdesk.md#ticket-fields) creates your custom ticket fields and brings
their values. Values that do not fit a field are kept in the conversation's **Imported ticket** details, which an
AI agent reads with `colliedesk_conversation_get`.

## Not yet

- Rules cannot use fields as conditions, and rules and saved replies cannot set them.
- Fields are not on request forms or in reports, and AI drafts do not read them.
- Contacts and companies have no custom fields.
- The [Help Scout import](import-helpscout.md) does not bring fields.

## For developers and AI agents

The routes are in `contracts/openapi.yaml`; the MCP tools are in [MCP](mcp.md).

- Definitions: `GET`, `POST`, `PATCH` and `DELETE /api/v1/conversation-fields`
  (`colliedesk_conversation_fields_list`, `colliedesk_conversation_field_save`). `?counts=true` adds how
  many conversations hold each field.
- A conversation's values: `GET /api/v1/conversations/{id}/fields`, or `colliedesk_conversation_get`.
  Set them with `fields` on `PATCH /api/v1/conversations/{id}`, or `colliedesk_conversation_update`
  by field name; `null` clears. Send `status` in the same call to fill and resolve at once.
- A refused resolve answers 409 `required_fields_missing`, with `missing` naming the fields still empty.
- Filtering: the `field` parameter of `GET /api/v1/conversations` takes `<field id>.<option id>`,
  `.none`, `.any`, `.is.<text>`, `.min.<value>` and `.max.<value>`, separated by commas.
