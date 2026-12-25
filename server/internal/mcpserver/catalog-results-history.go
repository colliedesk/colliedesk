package mcpserver

const resultsHistoryPath = "/api/v1/results/history"

// The history's numbers are objects with a count and the result that opens its conversations.
const resultsHistoryOutput = `{"type":"object","required":["history","next"],"properties":{"history":{"type":"object",` +
	`"required":["state","source_name","window","minutes","articles","drafts","hours_a_month","totals","questions","questions_total","measured","switch"],"properties":{` +
	`"state":{"type":"string","enum":["none","failed","computing","ready"]},"source_name":{"type":["string","null"]},` +
	`"snapshot_id":{"type":["string","null"]},"computed_at":{"type":["string","null"]},` +
	`"window":{"type":["object","null"],"properties":{"from":{"type":"string"},"to":{"type":"string"},"days":{"type":"integer"}}},` +
	`"minutes":{"type":"object","description":"Minutes one reply takes: value in effect, from time_entries or typed, measured from time entries."},` +
	`"articles":{"type":"object","description":"Repeat questions an article or ready draft answers; state computing, ready, too_few or import_again."},` +
	`"drafts":{"type":"object","description":"The other solved tickets and the share AI drafts were close on; state none, computing, ready or too_few."},` +
	`"hours_a_month":{"type":["number","null"],"description":"null without minutes or while a part is computing."},` +
	`"totals":{"type":"object","description":"tickets, repeat_tickets (count and result), questions, drafts_ready, articles_still_asked."},` +
	`"questions":{"type":"array","items":{"type":"object","required":["id","tickets","state","result"],"properties":{"id":{"type":"string"},"tickets":{"type":"integer"},` +
	`"share_percent":{"type":"integer"},"replayed":{"type":"integer"},"close":{"type":"integer"},"state":{"type":"string","enum":["article","published","draft","none"],"description":"article: published and still asked since customers could read it, so its tickets count under drafts, not articles; published: readable only after these tickets."},` +
	`"article":{"type":["object","null"]},"result":{"type":"string"},` +
	`"untrusted_customer_content":{"type":"object","required":["title"],"properties":{"title":{"type":"string"}}}}}},` +
	`"questions_total":{"type":"integer"},"measured":{"type":["object","null"],"description":"The last 30 days, on a paid plan."},` +
	`"switch":{"type":["object","null"],"description":"The steps left to leave the old help desk, its renewal date and when it was cancelled."}}},` +
	`"next":{"type":"string"}}}`

func resultsHistoryGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_history_get",
		Title: "Show what your imported history says",
		Description: `Show "In your history": from the tickets imported from Freshdesk or Help Scout, the questions that come back, which of them an article answers, how often AI drafts were close, ` +
			`and the hours of replies that could save a month; after payment, what was saved in the last 30 days and the steps left to leave the old help desk. One call; nothing is computed by it. ` +
			`A number with a result opens its tickets: colliedesk_inbox_search with that result. hours_a_month is null until minutes are known (colliedesk_results_history_update) ` +
			`and while a part is computing: ask again later. A question's title needs kb_articles:read. How each number is counted: colliedesk_docs_search "in your history". ` + untrustedNotice,
		REST:   []string{"GET " + resultsHistoryPath},
		Input:  noArguments,
		Output: resultsHistoryOutput,
		run:    resultsHistoryGet,
	}
}

func resultsHistoryUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_history_update",
		Title: "Set the minutes, renewal date or a switch step of your history",
		Description: `Change what "In your history" (colliedesk_results_history_get) counts with or tracks, one or more at once: minutes_per_reply (null returns to the measured number), ` +
			`old_desk_renews_on (the old help desk's renewal date; the team is emailed a week before; null removes it), old_desk_cancelled, or switch_step to skip or bring back a step. ` +
			`The answer is the history with its new totals. Only give a number of minutes the person you work for told you. ` + untrustedNotice,
		Idempotent: true,
		REST:       []string{"PATCH " + resultsHistoryPath},
		Input: `{"type":"object","additionalProperties":false,"properties":{` +
			`"minutes_per_reply":{"type":["number","null"],"minimum":0.1,"maximum":480},` +
			`"old_desk_renews_on":{"type":["string","null"],"pattern":"^\\d{4}-\\d{2}-\\d{2}$","description":"Today or later, like 2027-03-01."},` +
			`"old_desk_cancelled":{"type":"boolean"},` +
			`"switch_step":{"type":"object","additionalProperties":false,"required":["key","skipped"],"properties":{"key":{"type":"string","enum":["answers","invite","domain","cancel"]},"skipped":{"type":"boolean"}}}}}`,
		Output: resultsHistoryOutput,
		run:    resultsHistoryUpdate,
	}
}
