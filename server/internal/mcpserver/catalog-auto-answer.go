package mcpserver

import "encoding/json"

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
