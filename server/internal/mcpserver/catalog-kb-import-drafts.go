package mcpserver

import (
	"net/http"
	"net/url"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// kbImportDraftsOutput is an import's offer of drafts. A topic's title is the customers' words, so it
// sits under untrusted_customer_content.
const kbImportDraftsOutput = `{"type":["object","null"],"description":"The newest import's offer of drafts for its most frequent questions; null when there is none to show. ` +
	`Start it with colliedesk_kb_import_drafts_start after reading estimate.","properties":{"id":{"type":"string"},"source_name":{"type":"string"},` +
	`"import_finished_at":{"type":"string"},"status":{"type":"string","enum":["waiting","too_few","ready","running","done","stopped"]},` +
	`"stop_reason":{"type":["string","null"]},"stopped_by":{"type":["object","null"],"properties":{"agent_id":{"type":["string","null"]},"name":{"type":"string"}}},"chosen":{"type":"integer"},"ended":{"type":"integer"},"hidden":{"type":"boolean"},"conversations_read":{"type":"integer"},"min_conversations":{"type":"integer"},` +
	`"topics":{"type":"array","items":{"type":"object","properties":{"rank":{"type":"integer"},"gap_id":{"type":"string"},` +
	`"conversations":{"type":"integer"},"askers":{"type":"integer"},"status":{"type":"string","enum":["pending","queued","drafted","skipped_covered","skipped_closed","failed"]},` +
	`"article":{"type":["object","null"],"properties":{"id":{"type":"string"},"title":{"type":"string"},"status":{"type":"string"}}},"error_code":{"type":["string","null"]},` +
	`"untrusted_customer_content":{"type":"object","properties":{"title":{"type":"string"}}}}}},` +
	`"estimate":{"type":"object","description":"cost_micro_usd prices every pending or failed topic; for fewer, send per_draft_micro_usd times their number. Null prices: the workspace's own provider bills it.",` +
	`"properties":{"drafts":{"type":"integer"},"cost_micro_usd":{"type":["integer","null"]},"per_draft_micro_usd":{"type":["integer","null"]},` +
	`"billed_to":{"type":"string"},"allowance_left_micro_usd":{"type":["integer","null"]},"fits":{"type":["integer","null"],"description":"How many drafts the included AI left pays for."}}},` +
	`"ai":{"type":"object","properties":{"on":{"type":"boolean"}}},"collection_id":{"type":["string","null"]},"started_at":{"type":["string","null"]},"finished_at":{"type":["string","null"]}}}`

const kbImportDraftsIDProperty = `"import_drafts_id":{"type":"string",` + uuid + `,"description":"import_drafts.id from colliedesk_kb_gaps_list."}`

func kbImportDraftsStartSpec() Spec {
	return Spec{
		Name:  "colliedesk_kb_import_drafts_start",
		Title: "Draft articles for an import's most frequent questions",
		Description: `After a Freshdesk or Help Scout import, draft one article per chosen topic of its offer (import_drafts of colliedesk_kb_gaps_list): the topics its solved conversations of 90 days asked most that no published article covers. ` +
			`The reply-draft AI model writes each from the matching resolved conversations, one after another; each stays a draft naming those conversations, nothing is published. ` +
			`Send cost_micro_usd as the estimate gave it: estimate.cost_micro_usd for every topic, per_draft_micro_usd times their number with gap_ids, null when it has no price. ` +
			`Refused with the new estimate when it changed, with how many fit when the included AI cannot pay for all, and when reply drafts are off. Stop it with colliedesk_kb_import_drafts_update.` + "\n\n" + untrustedNotice,
		REST: []string{"POST /api/v1/kb/gaps/import-drafts/{id}/start"},
		Input: `{"type":"object","additionalProperties":false,"required":["import_drafts_id","cost_micro_usd"],"properties":{` + kbImportDraftsIDProperty + `,` +
			`"gap_ids":{"type":"array","minItems":1,"maxItems":10,"uniqueItems":true,"items":{"type":"string",` + uuid + `},"description":"Topics to draft (import_drafts.topics gap_id); default every pending or failed one."},` +
			`"collection_id":{"type":"string",` + uuid + `,"description":"Where the drafts go (colliedesk_kb_collections_list); default the offer's, else the first."},` +
			`"cost_micro_usd":{"type":["integer","null"],"minimum":0}}}`,
		Output: kbImportDraftsOutput,
		run:    kbImportDraftsStart,
	}
}

func kbImportDraftsUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_kb_import_drafts_update",
		Title: "Stop an import's drafts, or fold or show its offer",
		Description: `Stop the drafts of an import's offer (status stopped): topics not drafted yet go back to pending, drafted articles stay; colliedesk_kb_import_drafts_start drafts the rest. ` +
			`hidden true folds the offer to one line on Knowledge gaps, false shows it again.` + "\n\n" + untrustedNotice,
		REST: []string{"PATCH /api/v1/kb/gaps/import-drafts/{id}"},
		Input: `{"type":"object","additionalProperties":false,"required":["import_drafts_id"],"properties":{` + kbImportDraftsIDProperty + `,` +
			`"status":{"type":"string","enum":["stopped"]},"hidden":{"type":"boolean"}}}`,
		Output: kbImportDraftsOutput,
		run:    kbImportDraftsUpdate,
	}
}

func kbImportDraftsStart(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID         string   `json:"import_drafts_id"`
		GapIDs     []string `json:"gap_ids"`
		Collection string   `json:"collection_id"`
		Cost       *int64   `json:"cost_micro_usd"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"cost_micro_usd": args.Cost}
	if len(args.GapIDs) > 0 {
		body["gap_ids"] = args.GapIDs
	}
	if args.Collection != "" {
		body["collection_id"] = args.Collection
	}
	c.notFound = "No offer of drafts " + args.ID + " in this workspace. colliedesk_kb_gaps_list shows the current one as import_drafts."
	var drafts domain.KBImportDrafts
	if err := c.send(http.MethodPost, "/api/v1/kb/gaps/import-drafts/"+url.PathEscape(args.ID)+"/start", body, &drafts); err != nil {
		return nil, err
	}
	return kbImportDraftsView(&drafts), nil
}

func kbImportDraftsUpdate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ID     string `json:"import_drafts_id"`
		Status string `json:"status"`
		Hidden *bool  `json:"hidden"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if args.Status != "" {
		body["status"] = args.Status
	}
	if args.Hidden != nil {
		body["hidden"] = *args.Hidden
	}
	if len(body) == 0 {
		return nil, &toolError{"Give status stopped to stop the drafts, hidden true or false to fold the offer or show it, or both."}
	}
	c.notFound = "No offer of drafts " + args.ID + " in this workspace. colliedesk_kb_gaps_list shows the current one as import_drafts."
	var drafts domain.KBImportDrafts
	if err := c.send(http.MethodPatch, "/api/v1/kb/gaps/import-drafts/"+url.PathEscape(args.ID), body, &drafts); err != nil {
		return nil, err
	}
	return kbImportDraftsView(&drafts), nil
}

// kbImportDraftsView puts each topic's title under untrusted_customer_content; nil stays nil.
func kbImportDraftsView(drafts *domain.KBImportDrafts) any {
	if drafts == nil {
		return nil
	}
	topics := make([]map[string]any, 0, len(drafts.Topics))
	for _, topic := range drafts.Topics {
		topics = append(topics, map[string]any{"rank": topic.Rank, "gap_id": topic.GapID, "conversations": topic.Conversations, "askers": topic.Askers,
			"status": topic.Status, "article": topic.Article, "error_code": topic.ErrorCode, "untrusted_customer_content": map[string]any{"title": topic.Title}})
	}
	return map[string]any{"id": drafts.ID, "source_name": drafts.SourceName, "import_finished_at": drafts.ImportFinishedAt, "status": drafts.Status,
		"stop_reason": drafts.StopReason, "stopped_by": drafts.StoppedBy, "chosen": drafts.Chosen, "ended": drafts.Ended, "hidden": drafts.Hidden, "conversations_read": drafts.ConversationsRead, "min_conversations": drafts.MinConversations,
		"topics": topics, "estimate": drafts.Estimate, "ai": drafts.AI, "collection_id": drafts.CollectionID, "started_at": drafts.StartedAt, "finished_at": drafts.FinishedAt}
}
