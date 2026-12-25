package mcpserver

import "github.com/colliedesk/colliedesk/server/internal/httpapi"

// The tools below change customers (contacts) and start conversations by email.

const contactMergeSchema = `{"type":"object","required":["merge_id","contact_id","merged_contact","conversations_moved","merged_at"],"properties":{` +
	`"merge_id":{"type":"string"},"contact_id":{"type":"string","description":"The contact that was kept."},` +
	`"merged_contact":` + contactRowSchema + `,"conversations_moved":{"type":"integer"},"merged_at":{"type":"string"},` +
	`"undone_at":{"type":["string","null"]}}}`

func contactUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_contact_update",
		Title: "Rename a customer or set their company",
		Description: `Change the name or the company (organization) of a customer (contact); give one or both. The team sees the new name, and later emails address the customer by it; ` +
			`the email address stays. organization groups logged time in colliedesk_time_entries_export; "" clears it. Change it again to undo.` +
			"\n\n" + untrustedNotice,

		REST: []string{"PATCH /api/v1/contacts/{id}"},
		Input: `{"type":"object","additionalProperties":false,"required":["contact_id"],"properties":{` +
			`"contact_id":{"type":"string",` + uuid + `},"name":{"type":"string","minLength":1,"maxLength":200},` +
			`"organization":{"type":"string","maxLength":200,"description":"The customer's company; an empty string clears it."}}}`,
		Output: `{"type":"object","required":["contact"],"properties":{"contact":` + contactRowSchema + `}}`,
		run:    contactUpdate,
	}
}

func contactMergeSpec() Spec {
	return Spec{
		Name:  "colliedesk_contact_merge",
		Title: "Merge a duplicate customer, or undo a merge",
		Description: `Merge a duplicate customer into the one to keep (contact_id): every conversation of the duplicate moves to it, mail from the duplicate's address joins it, ` +
			`and replies on the moved conversations go to the kept customer's email. Nothing is deleted. ` + confirmFirst +
			`A customer merged already, or one others are merged into, cannot be merged; the error says which. ` +
			`With merge_id instead of duplicate_contact_id it undoes that merge: the conversations it moved go back to the duplicate, which is a customer of its own again; ` +
			`conversations that arrived after the merge stay with the kept customer. Find merge_id in colliedesk_contact_get (merges).` +
			"\n\n" + untrustedNotice,

		REST: []string{"POST /api/v1/contacts/{id}/merges", "DELETE /api/v1/contacts/{id}/merges/{mergeId}"},
		Input: `{"type":"object","additionalProperties":false,"required":["contact_id"],"properties":{` +
			`"contact_id":{"type":"string",` + uuid + `,"description":"The customer to keep, or that was kept."},` +
			`"duplicate_contact_id":{"type":"string",` + uuid + `,"description":"The duplicate to merge into it."},` +
			`"merge_id":{"type":"string",` + uuid + `,"description":"The merge to undo, instead of duplicate_contact_id."}}}`,
		Output: `{"type":"object","required":["merge"],"properties":{"merge":` + contactMergeSchema + `}}`,
		run:    contactMerge,
	}
}

func conversationStartSpec() Spec {
	return Spec{
		Name:       "colliedesk_conversation_start",
		BodyEffect: httpapi.Final,
		Title:      "Start a conversation by email",
		Description: `Open a new conversation with a customer and email them its first message (and cc) in one step. ` +
			`It cannot be undone: an email that left cannot be called back. ` + confirmFirst +
			`If the email is refused (no email channel, the channel is off, trial rules, cc rules) nothing is stored. The customer's answer joins the same conversation. ` +
			`A workspace with several email channels starts from channel_id, or from its default one. ` +
			`During the trial a new conversation reaches someone who never wrote in, so it is refused until the sending domain is verified or a plan is chosen. ` +
			`Each call opens one more conversation and sends one more email, so never repeat a call that succeeded; after a dropped connection, look for it with colliedesk_contact_get first. ` +
			`Give contact_id for a customer found with colliedesk_contacts_find, or new_contact to add the customer in the same step (an address that is already a customer is refused and the error names that customer). ` +
			`To open a conversation without emailing, use colliedesk_conversation_create. ` +
			`files attaches up to 10 files to the first message, ` + inlineFilesLimitWords + ` in total per call (base64). `,
		REST: []string{"POST /api/v1/conversations", "GET /api/v1/conversations/{id}/messages"},
		Input: `{"type":"object","additionalProperties":false,"required":["subject","body"],"properties":{` +
			`"contact_id":{"type":"string",` + uuid + `,"description":"The customer; give this or new_contact."},` +
			`"new_contact":{"type":"object","additionalProperties":false,"required":["name","email"],"description":"A customer to add with the conversation; give this or contact_id.",` +
			`"properties":{"name":{"type":"string","minLength":1,"maxLength":200},"email":{"type":"string","minLength":3,"maxLength":254}}},` +
			`"subject":{"type":"string","minLength":1,"maxLength":500},` +
			`"body":{"type":"string","minLength":1,"maxLength":20000,"description":"The first message (Markdown)."},` +
			`"cc":{"type":"array","maxItems":10,"items":{"type":"string","maxLength":254},"description":"Plain email addresses to copy, at most 10."},` +
			`"channel_id":{"type":"string",` + uuid + `,"description":"The email channel it starts from (colliedesk_channels_list), which its replies keep leaving from. Leave out for the default one."},` + filesProperty + `}}`,
		Output: `{"type":"object","required":["conversation"],"properties":{"conversation":` + stateSchema + `,` +
			`"message":{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"simulated":{"type":"boolean","description":"True in a sandbox: the reply is recorded as sent and reached nobody."},"delivery":{"type":"string","description":"queued, sent or failed."},"attachments":` + attachmentsSchema + `}}}}`,
		run: conversationStart,
	}
}
