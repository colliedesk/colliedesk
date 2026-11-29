package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// Auto-answer (#281, docs/user/ai.md "Would send by itself"): what AI would send by itself, and why.

func autoAnswerReadinessGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_auto_answer_readiness_get",
		Title: "Show which articles AI would answer by itself",
		Description: `Show whether AI would answer by itself (owner decision 29/11/2026): whether the workspace passed its check (with 300 imported conversations a person answered, ` +
			`a replay of them must draft 300 questions with none wrong; without them none is needed) and, per knowledge base article by title, ` +
			`how many drafts citing it a person sent nearly as written since its last reset (10 needed), and why it last started over. ` +
			`AI only marks what it would have sent; the numbers are fixed. Use colliedesk_results_get for coverage and precision per day.`,
		REST:  []string{"GET /api/v1/ai/draft/readiness"},
		Input: `{"type":"object","additionalProperties":false,"properties":{}}`,
		Output: `{"type":"object","required":["readiness"],"properties":{"readiness":{"type":"object","required":["measuring","workspace","articles"],"properties":{` +
			`"measuring":{"type":"boolean"},"workspace":{"type":"object","properties":{"source":{"type":"string","enum":["replay","none"]},"has_import":{"type":"boolean"},` +
			`"needed":{"type":"integer"},"replay":{"type":["object","null"]},"gate":{"type":"string","enum":["open","closed"]},"missing":{"type":"array","items":{"type":"string"}}}},` +
			`"articles":{"type":"array","items":{"type":"object","required":["id","title","gate"],"properties":{"id":{"type":"string"},"number":{"type":"integer"},"title":{"type":"string"},` +
			`"sent_as_written":{"type":"integer"},"needed":{"type":"integer"},"since_reason":{"type":["string","null"]},"gate":{"type":"string","enum":["open","closed"]},` +
			`"public":{"type":"boolean","description":"false: team-only, AI never sends from it."}}}}}}}}`,
		run: autoAnswerReadinessGet,
	}
}

func autoAnswerReadinessGet(c *call, _ map[string]any) (any, error) {
	var readiness json.RawMessage
	if err := c.get("/api/v1/ai/draft/readiness", nil, &readiness); err != nil {
		return nil, err
	}
	return map[string]any{"readiness": readiness}, nil
}

func aiDraftAutoSendStopSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_draft_auto_send_stop",
		Title: "Stop a reply AI is about to send",
		Description: `Stop the reply AI would send by itself from an automatic draft when its 5-minute hold ends (auto_send_at on the draft, colliedesk_ai_drafts_list). ` +
			`The draft stays for a person to edit and send. reason used_or_discarded says a person took the draft to edit it. ` +
			`Too late once AI sent it (already_sent: reply again to correct it); not_held for a draft AI was never going to send.`,
		Idempotent: true,
		REST:       []string{"POST /api/v1/conversations/{id}/ai-drafts/{draftId}/auto-send/stop"},
		Input: `{"type":"object","additionalProperties":false,"required":["conversation_id","draft_id"],"properties":{` + aiDraftConversationProperty + `,` + aiDraftIDProperty + `,` +
			`"reason":{"type":"string","enum":["stopped","used_or_discarded"],"default":"stopped"}}}`,
		Output: aiDraftOutput,
		run:    aiDraftAutoSendStop,
	}
}

func autoAnswerCheckSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_auto_answer_check_set",
		Title: "Check a reply AI sent by itself",
		Description: `Say whether a reply AI sent by itself was right or wrong, or clear the check. The check is the reply's label: a wrong one stops AI sending from every article it cited at once. ` +
			`Find what to check with colliedesk_inbox_search (ai_to_check true, status pending): each message AI sent carries auto_answer with its draft_id and the articles it cited, by title. ` +
			`not_auto_sent for a draft AI did not send.`,
		Idempotent: true,
		REST: []string{"PUT /api/v1/conversations/{id}/ai-drafts/{draftId}/check",
			"DELETE /api/v1/conversations/{id}/ai-drafts/{draftId}/check"},
		Input: `{"type":"object","additionalProperties":false,"required":["conversation_id","draft_id","verdict"],"properties":{` + aiDraftConversationProperty + `,` + aiDraftIDProperty + `,` +
			`"verdict":{"type":"string","enum":["right","wrong","clear"],"description":"clear takes the check back."}}}`,
		Output: `{"type":"object","required":["check"],"properties":{"check":{"type":["object","null"],"properties":{"draft_id":{"type":"string"},` +
			`"verdict":{"type":"string","enum":["right","wrong"]},"checked_by_name":{"type":["string","null"]},"checked_at":{"type":"string"}}}}}`,
		run: autoAnswerCheckSet,
	}
}

func aiDraftAutoSendStop(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[aiDraftArguments](arguments)
	if err != nil {
		return nil, err
	}
	reason, _ := arguments["reason"].(string)
	var body any
	if reason != "" {
		body = map[string]any{"reason": reason}
	}
	c.notFound = aiDraftNotFound
	var draft json.RawMessage
	if err := c.send(http.MethodPost, aiDraftsPath(args.ConversationID, "/"+url.PathEscape(args.DraftID)+"/auto-send/stop"), body, &draft); err != nil {
		return nil, err
	}
	return map[string]any{"draft": draft}, nil
}

func autoAnswerCheckSet(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[aiDraftArguments](arguments)
	if err != nil {
		return nil, err
	}
	verdict, _ := arguments["verdict"].(string)
	path := aiDraftsPath(args.ConversationID, "/"+url.PathEscape(args.DraftID)+"/check")
	c.notFound = aiDraftNotFound
	if verdict == "clear" {
		if err := c.send(http.MethodDelete, path, nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"check": nil}, nil
	}
	var check json.RawMessage
	if err := c.send(http.MethodPut, path, map[string]any{"verdict": verdict}, &check); err != nil {
		return nil, err
	}
	return map[string]any{"check": check}, nil
}

func autoAnswerFeedbackListSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_auto_answer_feedback_list",
		Title: "List what customers answered under replies AI sent",
		Description: `List, newest first, what customers pressed under replies AI sent by itself, with the conversation's subject, the customer's name and the articles the reply cited, by title. ` +
			`didnt: the customer asked for a person; the conversation went back to open, unassigned, and the reply counts as wrong. helped: a confirmed resolution, never a check of the reply. ` +
			`verdict narrows it to one answer.`,
		REST: []string{"GET /api/v1/ai/auto-answer/feedback"},
		Input: `{"type":"object","additionalProperties":false,"properties":{"verdict":{"type":"string","enum":["helped","didnt"]},` +
			`"limit":{"type":"integer","minimum":1,"maximum":100,"default":50}}}`,
		Output: `{"type":"object","required":["items"],"properties":{"items":{"type":"array","items":{"type":"object","required":["conversation_id","subject","verdict"],` +
			`"properties":{"conversation_id":{"type":"string"},"subject":{"type":"string"},"contact_name":{"type":"string"},"draft_id":{"type":"string"},` +
			`"verdict":{"type":"string","enum":["helped","didnt"]},"changed_from":{"type":["string","null"]},"voted_at":{"type":"string"},` +
			`"articles":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"title":{"type":"string"}}}}}}}}}`,
		run: autoAnswerFeedbackList,
	}
}

func autoAnswerFeedbackList(c *call, arguments map[string]any) (any, error) {
	query := url.Values{}
	if verdict, _ := arguments["verdict"].(string); verdict != "" {
		query.Set("verdict", verdict)
	}
	if limit, ok := arguments["limit"].(float64); ok {
		query.Set("limit", strconv.Itoa(int(limit)))
	}
	var list struct {
		Items json.RawMessage `json:"items"`
	}
	if err := c.get("/api/v1/ai/auto-answer/feedback", query, &list); err != nil {
		return nil, err
	}
	return map[string]any{"items": list.Items}, nil
}

func autoAnswerReplayGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_auto_answer_replay_get",
		Title: "Read a replay as auto-answer reads it",
		Description: `Read a replay of past conversations (a backtest) as AI sending by itself reads it: of the questions that needed a reply, drafted = handed to a person ` +
			`+ sendable as written + wrong, and whether this run opens the workspace's check (opens: 300 drafted, none wrong; decides: the check reads this run now; ` +
			`not_a_gate: backtest when people started it, not "Run the replay"). needs_actions: over a fifth needed a lookup or an action. List each number's ` +
			`conversations with colliedesk_ai_backtest_rows_list and auto_answer; start a check with colliedesk_ai_backtest_start and purpose auto_answer_gate.`,
		REST:  []string{"GET /api/v1/ai/backtests/{id}/auto-answer"},
		Input: `{"type":"object","additionalProperties":false,"required":["backtest_id"],"properties":{` + backtestIDProperty + `}}`,
		Output: `{"type":"object","required":["replay"],"properties":{"replay":{"type":"object","required":["run_id","model","drafted","sendable","handed","wrong","opens"],"properties":{` +
			`"run_id":{"type":"string"},"model":{"type":"string"},"drafted":{"type":"integer"},"sendable":{"type":"integer"},"handed":{"type":"integer"},` +
			`"wrong":{"type":"integer"},"needs_actions":{"type":"boolean"},"not_a_gate":{"type":"string"},"decides":{"type":"boolean"},"opens":{"type":"boolean"},` +
			`"workspace":{"type":"object"}}}}}`,
		run: autoAnswerReplayGet,
	}
}

func autoAnswerReplayGet(c *call, arguments map[string]any) (any, error) {
	c.notFound = backtestNotFound
	id, _ := arguments["backtest_id"].(string)
	var replay json.RawMessage
	if err := c.get("/api/v1/ai/backtests/"+url.PathEscape(id)+"/auto-answer", nil, &replay); err != nil {
		return nil, err
	}
	return map[string]any{"replay": replay}, nil
}
