# Conversation fields

Decisions and traps behind the custom fields of conversations (#443). What a team sees is in
[the user guide](../user/conversation-fields.md).

Code: `domain/conversation-fields.go` (types, limits, value checks), `store/conversation-fields.go`
(definitions), `store/conversation-field-values.go` (values, the refusal to close),
`store/conversation-field-filter.go` (the `field` filter), `httpapi/conversation-field-handlers.go`,
`freshdesk/ticket-fields.go` (import).

## Data

Three tables under row-level security: `conversation_fields`, `conversation_field_options`,
`conversation_field_values`, one row per conversation and field.

- **Nothing a person typed is dropped.** A field or option that was used is archived. Delete is only for
  a field with no value row at all and no saved view filtering by it. The down migration refuses while
  any field or value is left.
- **A row with every value column empty means "cleared here".** It keeps `source`, so an import does not
  fill it again. Every read, count, filter and check treats it as empty (`fieldNotEmpty`).
- **A field's type never changes.** The value row carries the type and a foreign key ties it to the
  field's, and a check ties each value column to its type.
- **Numbers are `numeric` and travel as strings.** An order number of 18 digits must not round in JSON
  or JavaScript.
- Writes that count, name or order fields take an advisory lock per workspace
  (`LockConversationFields`): two admins cannot pass a limit or take one name at once.

## Needed to resolve

`refuseMissingFields` runs for a change to `resolved` or `closed` of an `open` or `pending`
conversation, in the same transaction, after the fields of the same call are written and with the
conversation row locked: two closes at once cannot both pass on a value the other erases.

It is called by the single update and the bulk update. A new place that writes `conversations.status`
fails `TestEveryStatusWriteSaysWhatItDoesWithRequiredFields` until it says whether it asks or why it
goes through. Writes go through where no person or agent decides the status: rules, automatic closing,
imports, merges and their undo, Not spam, undoing a saved reply, and a Zalo group only the team wrote
in (`FieldsMayBeMissing`). Turning the setting on reopens nothing, and `resolved` to `closed` does not
ask again.

Send and resolve, and a saved reply that sets a status, check **before** anything is sent. A field that
turns needed while a reply is being sent leaves the reply sent and the status as it was.

## Lists

`GET /conversations` returns no field values. The `field` filter is one `EXISTS` per field on the values'
primary key; conditions on one field are ORed, fields are ANDed. A condition on a field or option the
workspace does not have is a 400, so a saved view never opens as an empty list without saying why.
Budgets: `TestInboxListLatencyBudget`, `TestConversationFieldsLatencyBudget`.

## Import

See [Freshdesk import](freshdesk-import.md#custom-ticket-fields). The Help Scout and bundle imports do
not read or write fields.
