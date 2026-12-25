package mcpserver

func resultsGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_get",
		Title: "Show the results page",
		Description: `Show the team's numbers in Colliedesk next to the baseline of the history it imported (Freshdesk), for the last 30 and 7 days: ` +
			`first response time (median, p90), time to resolve (resolutions that stayed resolved 7 days), reopened within 7 days, conversations per week, ` +
			`handle time from the import, AI drafts sent nearly unchanged, edited or discarded, hours saved (an upper bound) and customer ratings. ` +
			`Nothing is computed when you call it: computed_at says when the numbers were worked out. A median below 5 values is null. ` +
			`To read the conversations behind a number, call colliedesk_inbox_search with result "<snapshot id>:<window>.<metric>" (for example the current id and "30d.first_response"). ` +
			`help_center is read live: help center article views, requests opened (colliedesk_inbox_search with source native, created_after from, created_before to) and the self-service score, views per request (null without a request), per week and per day, ` +
			`and the most viewed articles with their helpful votes and the sent replies that used them (colliedesk_kb_article_stats for one article per day). ` +
			`help_center_id (colliedesk_help_centers_list) narrows help_center to one help center: the articles it shows and their views, and the requests that came in through it; the other numbers stay the workspace's. ` +
			`How each number is counted: colliedesk_docs_search "results".`,
		REST: []string{"GET /api/v1/results"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"help_center_id":{"type":"string",` + uuid + `,` +
			`"description":"One of colliedesk_help_centers_list; left out, help_center reads the whole workspace."}}}`,
		Output: `{"type":"object","required":["results"],"properties":{"results":{"type":"object","required":["current","baseline","baseline_state","hours_saved","help_center"],"properties":{` +
			`"current":{"type":["object","null"]},"baseline":{"type":["object","null"]},` +
			`"baseline_state":{"type":"string","enum":["none","computing","ready"]},"hours_saved":{"type":"object"},"error":{"type":["object","null"]},"help_center":` + resultsHelpCenterOutput + `}}}}`,
		run: resultsGet,
	}
}

// resultsHelpCenterOutput is the help center section per window (30d, 7d): every day and week is a
// calendar day or week in timezone, and each range is [from, to).
const (
	resultsHelpCenterCounts = `"from":{"type":"string"},"to":{"type":"string"},"views":{"type":"integer"},"requests":{"type":"integer"},"requests_avoided":{"type":"integer"},"score":{"type":["number","null"]}`
	resultsHelpCenterWindow = `{"type":"object","required":["from","to","views","requests","requests_avoided","score","weeks","days","articles","articles_total"],"properties":{` + resultsHelpCenterCounts + `,` +
		`"weeks":{"type":"array","items":{"type":"object","required":["from","to","first_day","last_day","views","requests","requests_avoided","score"],"properties":{` + resultsHelpCenterCounts + `,"first_day":{"type":"string"},"last_day":{"type":"string"}}}},` +
		`"days":{"type":"array","items":{"type":"object","required":["day","views","requests","requests_avoided"],"properties":{"day":{"type":"string"},"views":{"type":"integer"},"requests":{"type":"integer"},"requests_avoided":{"type":"integer"}}}},` +
		`"articles":{"type":"array","description":"At most 50, most viewed first; helpful and votes are what the article's page shows now; requests_opened are conversations opened from it, requests_avoided requests a customer said it answered.","items":{"type":"object","required":["id","number","title","views","helpful","votes","helpful_percent","uses","requests_opened","requests_avoided"],"properties":{` +
		`"id":{"type":"string"},"number":{"type":"integer"},"title":{"type":"string"},"views":{"type":"integer"},"helpful":{"type":"integer"},"votes":{"type":"integer"},"helpful_percent":{"type":["integer","null"]},"uses":{"type":"integer"},"requests_opened":{"type":"integer"},"requests_avoided":{"type":"integer"}}}},` +
		`"articles_total":{"type":"integer","description":"Read one past the first 50 with colliedesk_kb_article_stats."}}}`
	resultsHelpCenterOutput = `{"type":"object","required":["timezone","windows"],"properties":{"timezone":{"type":"string"},` +
		`"windows":{"type":"object","required":["30d","7d"],"properties":{"30d":` + resultsHelpCenterWindow + `,"7d":` + resultsHelpCenterWindow + `}}}}`
)

const shareLinkOutput = `{"type":"object","required":["link"],"properties":{"link":{"type":["object","null"],"properties":{"created_at":{"type":"string"},` +
	`"created_by_name":{"type":["string","null"]},"last_viewed_at":{"type":["string","null"]}}}}}`

func resultsShareLinkGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_share_link_get",
		Title: "Show the results share link",
		Description: `Show whether the results page has an active share link (anyone with it sees the totals without signing in), who made it, when, and when it was last opened. ` +
			`Never the link itself: it is shown once, to the person who makes it.`,
		REST:   []string{"GET /api/v1/results/share-link"},
		Input:  noArguments,
		Output: shareLinkOutput,
		run:    resultsShareLinkGet,
	}
}

func resultsShareLinkCreateSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_share_link_create",
		Title: "Create a share link of the results page",
		Description: `Create a link that shows the results page's totals to anyone who has it, without signing in (no names, customers or messages). ` +
			`The old link stops working. The answer holds the link, shown this once; give it to the person you work for. Revoke it with colliedesk_results_share_link_revoke.`,
		REST:   []string{"POST /api/v1/results/share-link"},
		Input:  noArguments,
		Output: `{"type":"object","required":["link","url","next"],"properties":{"link":{"type":"object"},"url":{"type":"string"},"next":{"type":"string"}}}`,
		run:    resultsShareLinkCreate,
	}
}

func resultsShareLinkRevokeSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_share_link_revoke",
		Title: "Turn off the results share link",
		Description: `Turn off the results page's share link: anyone who opens it then reads that it was turned off. It cannot be undone: ` +
			`colliedesk_results_share_link_create makes a new link at a new address. Safe to repeat.`,
		Idempotent: true,
		REST:       []string{"DELETE /api/v1/results/share-link"},
		Input:      noArguments,
		Output:     shareLinkOutput,
		run:        resultsShareLinkRevoke,
	}
}

const (
	resultsReportPath    = "/api/v1/results/report"
	resultsReportCSVPath = "/api/v1/results/report/export.csv"
	reportDay            = `{"type":"string","format":"date","pattern":"^\\d{4}-\\d{2}-\\d{2}$"`
	reportNumbersOutput  = `"created":{"type":"integer"},"answered":{"type":"integer"},"waiting":{"type":"integer"},"resolved":{"type":"integer"},` +
		`"first_response":{"type":"object","description":"median_seconds, p90_seconds"},"resolution":{"type":"object"}`
)

func resultsReportSpec() Spec {
	return Spec{
		Name:  "colliedesk_results_report",
		Title: "Show the team report",
		Description: `Show, for days in the workspace's timezone (from and to, at most 366; left out: the last 30), conversations created and resolved and the median and p90 first response time and time to resolve, ` +
			`in total, per team member (the assignee now; agent null: Unassigned) and per tag (tag null: No tag; a conversation counts under each of its tags). ` +
			`colliedesk_results_get compares the last 30 or 7 days with the Freshdesk history instead. A median below 5 values is null; resolved_from says when resolutions start being counted. ` +
			`To list the conversations behind a count, call colliedesk_inbox_search with report "<metric>:<from>:<to>[:agent:<id>|:unassigned|:tag:<id>|:untagged]", metric created, answered, waiting or resolved. ` +
			`csv true gives a CSV with every tag. How each number is counted: colliedesk_docs_search "team report".`,
		REST: []string{"GET " + resultsReportPath, "GET " + resultsReportCSVPath},
		Input: `{"type":"object","additionalProperties":false,"properties":{"from":` + reportDay + `,"description":"First day, included."},"to":` + reportDay + `,"description":"Last day, included; today at the latest."},` +
			`"csv":{"type":"boolean","default":false},"tag_limit":{"type":"integer","minimum":1,"maximum":200,"default":200,"description":"The most tag rows (JSON only)."}}}`,
		Output: `{"type":"object","properties":{"report":{"type":"object","required":["from","to","timezone","resolved_from","updated_at","ready","total","by_agent","by_tag","tags_total"],"properties":{` +
			`"from":{"type":"string"},"to":{"type":"string"},"timezone":{"type":"string"},"resolved_from":{"type":"string"},` +
			`"updated_at":{"type":["string","null"],"description":"When the numbers were last refreshed (about every minute)."},"ready":{"type":"boolean","description":"False while the history is first counted."},` +
			`"total":{"type":"object","properties":{` + reportNumbersOutput + `}},` +
			`"by_agent":{"type":"array","items":{"type":"object","description":"agent ({id, name} or null), active, and the numbers of total."}},` +
			`"by_tag":{"type":"array","items":{"type":"object","description":"tag ({id, name} or null) and the numbers of total."}},` +
			`"tags_total":{"type":"integer"}}},` +
			`"csv":{"type":"string","description":"With csv true: the UTF-8 CSV."},"rows":{"type":"integer"},"download_path":{"type":"string"},"next":{"type":"string"}}}`,
		run: resultsReport,
	}
}
