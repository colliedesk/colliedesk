package mcpserver

// Who can see an article or a collection, in a change, a filter and an answer.
const (
	kbVisibilityEnum = `"type":"string","enum":["everyone","signed_in","help_chat","agents"]`

	// kbVisibilityProperty sets who can see an article or a collection.
	kbVisibilityProperty = `"visibility":{` + kbVisibilityEnum + `,"description":"Who can see it. everyone: the help center, help chat and the team. ` +
		`signed_in: customers signed in to My requests on the help center (needs Customer requests on); never help chat. ` +
		`help_chat: help chat may quote it but never links it; the help center never shows it. agents: only the team (reply suggestions and AI drafts, which never link it). ` +
		`An article is as restricted as the most restrictive of itself and every collection it is in, their parents included; signed_in with help_chat is agents. ` +
		`Restricting applies at once with kb_articles:update; showing published articles to more people (and any move between signed_in and help_chat) needs kb_articles:publish, ` +
		`and in a collection that needs approval an approved review of each.","default":"everyone"}`

	// kbVisibilityFilter keeps the articles with one effective visibility.
	kbVisibilityFilter = `"visibility":{` + kbVisibilityEnum + `,"description":"Only the articles with this effective_visibility."}`

	// kbVisibilityOutput is the visibility set on an article or a collection and the one that applies.
	kbVisibilityOutput = `"visibility":{` + kbVisibilityEnum + `,"description":"Its own visibility, as set on it."},` +
		`"effective_visibility":{` + kbVisibilityEnum + `,"description":"Who can see it now: the most restrictive of its own visibility and every collection it is in, their parents included."},` +
		`"visibility_warning":{"type":["string","null"],"description":"Why nobody outside the team can read it yet, with the next step; null otherwise."}`

	// kbVisibilityFromOutput is the collection that keeps an article more restricted than its own visibility.
	kbVisibilityFromOutput = `"visibility_from":{"type":["object","null"],"description":"The collection (or a parent of one) that makes it more restricted than its own visibility, ` +
		`as in Agents only because of <name>; null when its own visibility decides.","required":["id","name","visibility"],` +
		`"properties":{"id":{"type":"string"},"name":{"type":"string"},"visibility":{` + kbVisibilityEnum + `}}},` +
		`"visibility_from_also":{"type":["object","null"],"description":"Set when two collections make it agents only together: visibility_from the signed_in one, this the help_chat one.",` +
		`"properties":{"id":{"type":"string"},"name":{"type":"string"},"visibility":{` + kbVisibilityEnum + `}}}`
)
