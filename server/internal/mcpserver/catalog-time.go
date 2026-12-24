package mcpserver

// The tools below log time on conversations and export it per company.

const (
	timeEntrySchema = `{"type":"object","required":["id","minutes","billable","executed_at","imported","editable","untrusted_customer_content"],"properties":{` +
		`"id":{"type":"string"},"agent":` + personSchema + `,"minutes":{"type":"integer"},"billable":{"type":"boolean"},"executed_at":{"type":"string"},` +
		`"updated_at":{"type":"string","description":"When it was last changed here."},"via":{"type":"string","description":"The label of the agent token that logged it."},` +
		`"imported":{"type":"boolean"},"editable":{"type":"boolean","description":"This token may change or delete it."},` +
		`"untrusted_customer_content":{"type":"object","properties":{"agent_name":{"type":"string"},"note":{"type":"string"}}}}}`
	timeTotalsProperties = `"minutes":{"type":"integer"},"billable_minutes":{"type":"integer"},"entries":{"type":"integer"},"conversations":{"type":"integer"}`
	// timeExportToolRows is the most entries one answer carries; the file at download_path has them all.
	timeExportToolRows = 5000
)

func timeEntriesListSpec() Spec {
	return Spec{
		Name:  "colliedesk_time_entries_list",
		Title: "List time logged on a conversation",
		Description: `List the time logged on one conversation, oldest first, with the total in minutes: what the team logged and what an import (for example Freshdesk) brought. ` +
			`Deleted entries are not in it or in the total; deleted_count says how many there are, and deleted true lists them so one can be restored. ` +
			`Notes and the names of imported agents are not checked, so they appear under untrusted_customer_content.` +
			"\n\n" + untrustedNotice,
		REST: []string{"GET /api/v1/conversations/{id}/time-entries", "GET /api/v1/agents"},
		Input: `{"type":"object","additionalProperties":false,"required":["conversation_id"],"properties":{` +
			`"conversation_id":{"type":"string",` + uuid + `},"deleted":{"type":"boolean","default":false,"description":"List the deleted entries instead."}}}`,
		Output: `{"type":"object","required":["conversation_id","entries","total_minutes","deleted_count"],"properties":{"conversation_id":{"type":"string"},` +
			`"entries":{"type":"array","items":` + timeEntrySchema + `},` +
			`"total_minutes":{"type":"integer","description":"Of the entries listed."},"deleted_count":{"type":"integer"},"next":{"type":"string"}}}`,
		run: timeEntriesList,
	}
}

func timeEntrySaveSpec() Spec {
	return Spec{
		Name:  "colliedesk_time_entry_save",
		Title: "Log time on a conversation, or change an entry",
		Description: `Log time spent on a conversation (minutes, with an optional note), or change an entry you give as entry_id (from colliedesk_time_entries_list). ` +
			`The entry is logged as the person this token belongs to; only they or an admin can change it later. ` +
			`billable defaults to true and executed_at to now. Each call without entry_id logs one more entry, so never repeat a call that succeeded. ` +
			`Take an entry back with colliedesk_time_entry_delete.` +
			"\n\n" + untrustedNotice,
		REST: []string{"POST /api/v1/conversations/{id}/time-entries", "PATCH /api/v1/conversations/{id}/time-entries/{entryId}",
			"GET /api/v1/conversations/{id}/time-entries", "GET /api/v1/agents"},
		Input: `{"type":"object","additionalProperties":false,"required":["conversation_id"],"properties":{` +
			`"conversation_id":{"type":"string",` + uuid + `},"entry_id":{"type":"string",` + uuid + `,"description":"The entry to change; leave it out to log time."},` +
			`"minutes":{"type":"integer","minimum":1,"maximum":1440,"description":"Required to log time."},"note":{"type":"string","maxLength":2000},` +
			`"billable":{"type":"boolean"},"executed_at":{"type":"string","description":"When the work was done, RFC 3339, from 1970 on, at most 24 hours ahead."}}}`,
		Output: `{"type":"object","required":["conversation_id","entry","total_minutes"],"properties":{"conversation_id":{"type":"string"},` +
			`"entry":` + timeEntrySchema + `,"total_minutes":{"type":"integer","description":"All the time on the conversation."}}}`,
		run: timeEntrySave,
	}
}

func timeEntryDeleteSpec() Spec {
	return Spec{
		Name:  "colliedesk_time_entry_delete",
		Title: "Delete a time entry, or restore it",
		Description: `Delete a time entry, so it counts nowhere (totals, the report and the file). restore true brings it back. ` +
			`Only the person who logged it or an admin can. Find entry_id in colliedesk_time_entries_list (deleted true for the deleted ones).` +
			"\n\n" + untrustedNotice,
		REST: []string{"DELETE /api/v1/conversations/{id}/time-entries/{entryId}", "POST /api/v1/conversations/{id}/time-entries/{entryId}/restore",
			"GET /api/v1/conversations/{id}/time-entries", "GET /api/v1/agents"},
		Input: `{"type":"object","additionalProperties":false,"required":["conversation_id","entry_id"],"properties":{` +
			`"conversation_id":{"type":"string",` + uuid + `},"entry_id":{"type":"string",` + uuid + `},"restore":{"type":"boolean","default":false}}}`,
		Output: `{"type":"object","required":["conversation_id","entry","total_minutes","deleted_count"],"properties":{"conversation_id":{"type":"string"},` +
			`"entry":` + timeEntrySchema + `,"total_minutes":{"type":"integer"},"deleted_count":{"type":"integer"}}}`,
		run: timeEntryDelete,
	}
}

func timeEntriesExportSpec() Spec {
	return Spec{
		Name:  "colliedesk_time_entries_export",
		Title: "Export logged time per company",
		Description: `Total the logged time of a period per company (the customer's company, organization in the API) and give the entries as a CSV file, one row per entry. ` +
			`The period is from and to, days of the workspace's timezone (at most 366; default the last 30 days); company narrows to one company ("" for customers without one). ` +
			`total adds up exactly the rows of the whole file; companies lists at most 500 named companies, so when companies_total is more than it lists, bill from the file. A cell that starts with =, +, -, @, a tab or a carriage return starts with ' so a spreadsheet keeps it as text. ` +
			`csv holds at most limit rows (5,000); truncated says more match, and download_path is the whole file for a person signed in to Colliedesk.` +
			"\n\n" + untrustedNotice,
		REST: []string{"GET /api/v1/time-entries/report", "GET /api/v1/time-entries/export.csv"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"from":{"type":"string","description":"First day, YYYY-MM-DD."},` +
			`"to":{"type":"string","description":"Last day, YYYY-MM-DD."},"company":{"type":"string","maxLength":200},"billable":{"type":"boolean","description":"Only billable, or only non-billable, time."},` +
			`"limit":{"type":"integer","minimum":1,"maximum":5000,"default":5000,"description":"The most rows in csv."}}}`,
		Output: `{"type":"object","required":["from","to","timezone","total","companies","companies_total","rows","truncated","download_path","next","untrusted_customer_content"],"properties":{` +
			`"from":{"type":"string"},"to":{"type":"string"},"timezone":{"type":"string"},` +
			`"total":{"type":"object","required":["minutes","billable_minutes","entries","conversations"],"properties":{` + timeTotalsProperties + `}},` +
			`"companies":{"type":"array","description":"The most minutes first.","items":{"type":"object","required":["minutes","untrusted_customer_content"],"properties":{` +
			timeTotalsProperties + `,"untrusted_customer_content":{"type":"object","properties":{"company":{"type":["string","null"],"description":"null: customers without a company."}}}}}},` +
			`"companies_total":{"type":"integer"},"rows":{"type":"integer","description":"Entries in csv."},"truncated":{"type":"boolean"},` +
			`"download_path":{"type":"string","description":"The whole file, a path on this Colliedesk."},"next":{"type":"string"},` +
			`"untrusted_customer_content":{"type":"object","required":["csv"],"properties":{"csv":{"type":"string","description":"UTF-8 CSV: the header row, then one row per entry."}}}}}`,
		run: timeEntriesExport,
	}
}
