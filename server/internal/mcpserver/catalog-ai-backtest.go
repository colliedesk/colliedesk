package mcpserver

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// AI backtests (docs/user/ai-backtest.md): reply drafts written again for resolved conversations as of
// their first agent reply, graded by a second model against what the agent sent. Starting one sends the
// sample to providers and spends, so it asks the person first.

const (
	backtestNotFound   = "No backtest with that id in this workspace. List them with colliedesk_ai_backtest_get."
	backtestIDProperty = `"backtest_id":{"type":"string",` + uuid + `,"description":"From colliedesk_ai_backtest_get."}`
	backtestScores     = `{"type":"string","enum":["close","partly","off"]}`
	backtestCauses     = `{"type":"string","enum":["needed_image","needed_lookup","needed_fix_status","missing_knowledge","other"]}`
	backtestRunOutput  = `{"type":"object","description":"The run: state, draft, judge (provider_label, model), counts (sampled, drafted, scored, failed, pending, ` +
		`removed, sorted, no_procedure, pick_failed), totals, by_tag, by_type, by_cause, by_procedure and procedures (by name), sorting (what came in), ` +
		`cost_micro_usd, stopped_by, error_code; in the report group (models compared) and before (the run replayed again)."}`
)

func aiBacktestStartSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_backtest_start",
		Title: "Start an AI backtest",
		Description: `Measure how close AI reply drafts would have come on this workspace's resolved conversations: each is replayed as of its first agent reply ` +
			`(nothing written later, and with knowledge as_of_reply no article edited later, is read), and a second model grades the draft against what the agent sent ` +
			`(close, partly, off, with a cause). First call with confirm false: it answers the estimate (conversations, the providers that would receive them, calls, ` +
			`cost, minutes) and starts nothing. Tell the person what it sends where and costs, and only when they agree call again with the same input, confirm true ` +
			`and the estimate's estimate_micro_usd. drafts (2 or 3 models) compares them on the same conversations, one after another, under one confirm; ` +
			`sample_of runs again on an earlier backtest's conversations (to see whether an article edit helped). ` +
			`purpose procedures tries procedures before they go live: AI picks one per conversation, writes without any lookup and is graded (procedures names them, ` +
			`all when left out; no drafts or sample_of; at least 20 answered conversations). ` +
			`purpose auto_answer_gate is "Run the replay": the check that lets AI send replies by itself (400 conversations with the drafts model, leaving out ` +
			`those an earlier check that did not pass replayed; graded by the drafts' own judge; send no sample_size, knowledge, judge, drafts or sample_of); read it with colliedesk_ai_auto_answer_replay_get. ` +
			`One run at a time (the refusal names the run to stop); a changed estimate comes back to confirm again. ` +
			`Read progress and the report with colliedesk_ai_backtest_get.`,
		REST:      []string{"GET /api/v1/ai/backtests/estimate", "POST /api/v1/ai/backtests", "GET /api/v1/ai/procedures"},
		IfAllowed: []string{"GET /api/v1/ai/procedures"},
		Input: `{"type":"object","additionalProperties":false,"required":["confirm"],"properties":{` +
			`"sample_size":{"type":"integer","minimum":1,"maximum":1000,"description":"At most this many conversations, newest reply first (200)."},` +
			`"knowledge":{"type":"string","enum":["as_of_reply","current"],"description":"as_of_reply (default): articles as they stood then; current: today's."},` +
			`"judge":{"type":"object","additionalProperties":false,"required":["source","model"],"description":"Grade on another model than the drafts'.","properties":{` +
			`"source":{"type":"string","enum":["server","provider"]},"provider_id":{"type":"string",` + uuid + `},"model":{"type":"string","minLength":1,"maxLength":200}}},` +
			`"drafts":{"type":"array","minItems":1,"maxItems":3,"description":"Models to draft with (default the reply drafts feature's).","items":{"type":"object",` +
			`"additionalProperties":false,"required":["source","model"],"properties":{"source":{"type":"string","enum":["server","provider"]},` +
			`"provider_id":{"type":"string",` + uuid + `},"model":{"type":"string","minLength":1,"maxLength":200}}}},` +
			`"sample_of":{"type":"string",` + uuid + `,"description":"An ended backtest's id: replay its conversations again."},` +
			`"purpose":{"type":"string","enum":["backtest","auto_answer_gate","procedures"],"description":"auto_answer_gate: the check for AI sending by itself; procedures: a trial of procedures."},` +
			`"procedures":{"type":"array","maxItems":50,"items":{"type":"string","maxLength":80},"description":"With purpose procedures: names or ids of those to try."},` +
			`"confirm":{"type":"boolean","description":"false: only the estimate. true: start, after the person agreed."},` +
			`"estimate_micro_usd":{"type":["integer","null"],"description":"With confirm true: the estimate's estimate_micro_usd."}}}`,
		Output: `{"type":"object","properties":{"estimate":{"type":"object"},"estimate_changed":{"type":"boolean"},"backtest":` + backtestRunOutput + `}}`,
		run:    aiBacktestStart,
	}
}

func aiBacktestGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_backtest_get",
		Title: "Read an AI backtest",
		Description: `Read a backtest's report: its state and counts (scored of sampled), the models that wrote and graded the drafts, the share close, partly and off, ` +
			`the same per tag, the causes of what was not close, and its cost. Without backtest_id it answers the newest run's report and the list of runs (newest first), ` +
			`and first_run: why no backtest started by itself after the import. A running backtest takes about half a minute a conversation; read it again later. ` +
			`The rows and their text: colliedesk_ai_backtest_rows_list.`,
		REST:  []string{"GET /api/v1/ai/backtests", "GET /api/v1/ai/backtests/{id}"},
		Input: `{"type":"object","additionalProperties":false,"properties":{` + backtestIDProperty + `}}`,
		Output: `{"type":"object","properties":{"backtest":{"anyOf":[` + backtestRunOutput + `,{"type":"null"}]},"runs":{"type":"array","items":{"type":"object"}},` +
			`"first_run":{"type":["object","null"]}}}`,
		run: aiBacktestGet,
	}
}

func aiBacktestRowsListSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_backtest_rows_list",
		Title: "List an AI backtest's conversations",
		Description: `List a backtest's replayed conversations (number, subject, tags, score, cause, word match), narrowed by score, cause or tag (a tag's id from ` +
			`by_tag, or none), procedure (its name; in a trial also none or failed) or handed_off, or auto_answer (sendable, handed or wrong: the four numbers of colliedesk_ai_auto_answer_replay_get). With conversation_id it answers that one side by side: what the customer wrote before the reply, the AI's draft, what the agent sent, ` +
			`the sources the draft cited and the judge's reason (this needs messages:read). part sorted lists the conversations its sorting pass sorted instead ` +
			`(automated mail or the need, the team's type and the model's), narrowed by automated, need or match. before is a page's next_before.`,
		REST:      []string{"GET /api/v1/ai/backtests/{id}/rows", "GET /api/v1/ai/backtests/{id}/rows/{conversationId}", "GET /api/v1/ai/backtests/{id}/sorted", "GET /api/v1/ai/backtests/{id}", "GET /api/v1/ai/procedures"},
		IfAllowed: []string{"GET /api/v1/ai/backtests/{id}", "GET /api/v1/ai/procedures"},
		Input: `{"type":"object","additionalProperties":false,"required":["backtest_id"],"properties":{` + backtestIDProperty + `,` +
			`"part":{"type":"string","enum":["replies","sorted"],"description":"replies (default) or sorted."},` +
			`"conversation_id":{"type":"string",` + uuid + `},"score":` + backtestScores + `,"cause":` + backtestCauses + `,` +
			`"tag":{"type":"string","maxLength":36},"procedure":{"type":"string","maxLength":80},"handed_off":{"type":"boolean"},"auto_answer":{"type":"string","enum":["sendable","handed","wrong"]},"automated":{"type":"boolean"},"need":{"type":"string","enum":["code_change","lookup","knowledge","operation"]},` +
			`"match":{"type":"string","enum":["matched","missed","unlabelled"]},"before":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":100}}}`,
		Output: `{"type":"object","description":"A page (items, total, next_before) or, with conversation_id, one row with draft_text, real_reply_text, ` +
			`customer_messages, sources and reason."}`,
		run: aiBacktestRowsList,
	}
}

func aiBacktestCancelSpec() Spec {
	return Spec{
		Name:        "colliedesk_ai_backtest_cancel",
		Title:       "Stop an AI backtest",
		Description: `Stop a running backtest: no further call is made and what it scored stays in the report. Start another with colliedesk_ai_backtest_start.`,
		Idempotent:  true,
		REST:        []string{"PATCH /api/v1/ai/backtests/{id}"},
		Input:       `{"type":"object","additionalProperties":false,"required":["backtest_id"],"properties":{` + backtestIDProperty + `}}`,
		Output:      `{"type":"object","required":["backtest"],"properties":{"backtest":` + backtestRunOutput + `}}`,
		run:         aiBacktestCancel,
	}
}

func aiBacktestDeleteSpec() Spec {
	return Spec{
		Name:  "colliedesk_ai_backtest_delete",
		Title: "Delete an AI backtest",
		Description: `Delete a backtest for good with its rows and the drafts' texts (a running one is stopped first); conversations and articles stay, ` +
			`and its calls stay in the AI usage. Ask the person first: it cannot be undone.`,
		REST:   []string{"DELETE /api/v1/ai/backtests/{id}"},
		Input:  `{"type":"object","additionalProperties":false,"required":["backtest_id"],"properties":{` + backtestIDProperty + `}}`,
		Output: `{"type":"object","required":["deleted"],"properties":{"deleted":{"type":"boolean"}}}`,
		run:    aiBacktestDelete,
	}
}

func aiBacktestStart(c *call, arguments map[string]any) (any, error) {
	notFound := ""
	if of, _ := arguments["sample_of"].(string); of != "" {
		notFound = "No backtest with that sample_of id in this workspace: give the id of one of its ended backtests (colliedesk_ai_backtest_get lists them), " +
			"or leave sample_of out to replay the latest conversations."
		c.notFound = notFound
	}
	query := url.Values{}
	if size, ok := arguments["sample_size"].(float64); ok {
		query.Set("sample_size", strconv.Itoa(int(size)))
	}
	if knowledge, _ := arguments["knowledge"].(string); knowledge != "" {
		query.Set("knowledge", knowledge)
	}
	if judge, ok := arguments["judge"].(map[string]any); ok {
		for key, value := range judge {
			if text, ok := value.(string); ok {
				query.Set("judge_"+key, text)
			}
		}
	}
	if drafts, ok := arguments["drafts"].([]any); ok {
		for _, item := range drafts {
			draft, _ := item.(map[string]any)
			source, _ := draft["source"].(string)
			provider, _ := draft["provider_id"].(string)
			model, _ := draft["model"].(string)
			query.Add("draft", source+":"+provider+":"+model)
		}
	}
	if of, _ := arguments["sample_of"].(string); of != "" {
		query.Set("sample_of", of)
	}
	if purpose, _ := arguments["purpose"].(string); purpose != "" {
		query.Set("purpose", purpose)
	}
	// Procedures go by name or id.
	var procedures []string
	if given, ok := arguments["procedures"].([]any); ok {
		for _, item := range given {
			name, _ := item.(string)
			id, err := c.procedureNamed(name, false)
			if err != nil {
				return nil, err
			}
			procedures = append(procedures, id)
			query.Add("procedures", id)
		}
	}
	if confirm, _ := arguments["confirm"].(bool); !confirm {
		var estimate json.RawMessage
		if err := c.get("/api/v1/ai/backtests/estimate", query, &estimate); err != nil {
			return nil, err
		}
		return map[string]any{"estimate": estimate}, nil
	}
	if _, sent := arguments["estimate_micro_usd"]; !sent {
		return nil, &toolError{"Send estimate_micro_usd with confirm true: the estimate_micro_usd of the estimate the person agreed to (null when it had none). " +
			"Read it with confirm false."}
	}
	body := map[string]any{"confirm": true, "estimate_micro_usd": arguments["estimate_micro_usd"]}
	for _, key := range []string{"sample_size", "knowledge", "judge", "drafts", "sample_of", "purpose"} {
		if value, ok := arguments[key]; ok {
			body[key] = value
		}
	}
	if len(procedures) > 0 {
		body["procedures"] = procedures
	}
	var run json.RawMessage
	// Read raw: a refusal holds what the tool answers (the new estimate).
	err := c.rest.do(c.ctx, c.token, http.MethodPost, "/api/v1/ai/backtests", nil, body, &run)
	var failure *restError
	switch {
	case err == nil:
		c.wrote = true
	case errors.As(err, &failure) && failure.Code == "backtest_estimate_changed":
		// The new estimate comes with the refusal: show it to the person, and confirm it if they agree.
		var answer struct {
			Estimate json.RawMessage `json:"estimate"`
		}
		_ = json.Unmarshal(failure.Body, &answer)
		return map[string]any{"estimate": answer.Estimate, "estimate_changed": true,
			"message": "Nothing started: the estimate changed since it was read. Show this estimate to the person; if they agree, call again with confirm true " +
				"and its estimate_micro_usd."}, nil
	case errors.As(err, &failure) && failure.Code == "backtest_running":
		return nil, &toolError{runningText(c)}
	default:
		return nil, c.refuse(err, notFound)
	}
	return map[string]any{"backtest": run}, nil
}

// runningText names the backtest that runs, and how to wait for it or stop it with the tools.
func runningText(c *call) string {
	var list struct {
		Items []struct {
			ID    string `json:"id"`
			State string `json:"state"`
			Draft struct {
				Model string `json:"model"`
			} `json:"draft"`
		} `json:"items"`
	}
	if err := c.get("/api/v1/ai/backtests", nil, &list); err == nil {
		for _, item := range list.Items {
			if item.State == "queued" || item.State == "running" {
				return "A backtest is already running in this workspace: " + item.ID + " (" + item.Draft.Model + "). Read its progress with " +
					"colliedesk_ai_backtest_get, or stop it with colliedesk_ai_backtest_cancel and backtest_id " + item.ID + ", then start again."
			}
		}
	}
	return "A backtest is already running in this workspace. Find it with colliedesk_ai_backtest_get and stop it with colliedesk_ai_backtest_cancel, or wait for it."
}

func aiBacktestGet(c *call, arguments map[string]any) (any, error) {
	c.notFound = backtestNotFound
	if id, _ := arguments["backtest_id"].(string); id != "" {
		var run json.RawMessage
		if err := c.get("/api/v1/ai/backtests/"+url.PathEscape(id), nil, &run); err != nil {
			return nil, err
		}
		return map[string]any{"backtest": run}, nil
	}
	var list struct {
		Items    []map[string]any `json:"items"`
		FirstRun json.RawMessage  `json:"first_run"`
	}
	if err := c.get("/api/v1/ai/backtests", nil, &list); err != nil {
		return nil, err
	}
	if len(list.Items) == 0 {
		return map[string]any{"backtest": nil, "runs": []any{}, "first_run": list.FirstRun}, nil
	}
	newest, _ := list.Items[0]["id"].(string)
	var run json.RawMessage
	if err := c.get("/api/v1/ai/backtests/"+url.PathEscape(newest), nil, &run); err != nil {
		return nil, err
	}
	return map[string]any{"backtest": run, "runs": list.Items, "first_run": nil}, nil
}

func aiBacktestRowsList(c *call, arguments map[string]any) (any, error) {
	c.notFound = backtestNotFound
	id, _ := arguments["backtest_id"].(string)
	if part, _ := arguments["part"].(string); part == "sorted" {
		return aiBacktestSortedList(c, id, arguments)
	}
	for _, key := range []string{"automated", "need", "match"} {
		if _, ok := arguments[key]; ok {
			return nil, &toolError{key + " narrows the sorted conversations: send part sorted with it, or leave it out to list the replayed ones."}
		}
	}
	query := url.Values{}
	for _, key := range []string{"score", "cause", "tag", "auto_answer"} {
		if value, _ := arguments[key].(string); value != "" {
			query.Set(key, value)
		}
	}
	if procedure, _ := arguments["procedure"].(string); procedure == "none" || procedure == "failed" {
		query.Set("procedure", procedure)
	} else if procedure != "" {
		id, err := c.procedureOfRun(id, procedure)
		if err != nil {
			return nil, err
		}
		query.Set("procedure", id)
	}
	if handed, _ := arguments["handed_off"].(bool); handed {
		query.Set("handed_off", "true")
	}
	path := "/api/v1/ai/backtests/" + url.PathEscape(id) + "/rows"
	if conversation, _ := arguments["conversation_id"].(string); conversation != "" {
		for _, key := range []string{"before", "limit"} {
			if _, ok := arguments[key]; ok {
				return nil, &toolError{key + " pages the list; leave it out with conversation_id, which answers one row and where it sits among the filtered ones."}
			}
		}
		path += "/" + url.PathEscape(conversation)
	} else {
		for _, key := range []string{"before", "limit"} {
			if value, ok := arguments[key].(float64); ok {
				query.Set(key, strconv.Itoa(int(value)))
			}
		}
	}
	var answer json.RawMessage
	if err := c.get(path, query, &answer); err != nil {
		return nil, err
	}
	return answer, nil
}

func aiBacktestSortedList(c *call, id string, arguments map[string]any) (any, error) {
	for _, key := range []string{"conversation_id", "score", "cause", "tag", "auto_answer", "procedure", "handed_off"} {
		if _, ok := arguments[key]; ok {
			return nil, &toolError{key + " is for the replayed conversations (part replies). The sorted ones narrow by automated, need or match; " +
				"open one with colliedesk_conversation_get."}
		}
	}
	query := url.Values{}
	if automated, ok := arguments["automated"].(bool); ok {
		query.Set("automated", strconv.FormatBool(automated))
	}
	for _, key := range []string{"need", "match"} {
		if value, _ := arguments[key].(string); value != "" {
			query.Set(key, value)
		}
	}
	for _, key := range []string{"before", "limit"} {
		if value, ok := arguments[key].(float64); ok {
			query.Set(key, strconv.Itoa(int(value)))
		}
	}
	var answer json.RawMessage
	if err := c.get("/api/v1/ai/backtests/"+url.PathEscape(id)+"/sorted", query, &answer); err != nil {
		return nil, err
	}
	return answer, nil
}

func aiBacktestCancel(c *call, arguments map[string]any) (any, error) {
	c.notFound = backtestNotFound
	id, _ := arguments["backtest_id"].(string)
	var run json.RawMessage
	err := c.rest.do(c.ctx, c.token, http.MethodPatch, "/api/v1/ai/backtests/"+url.PathEscape(id), nil, map[string]any{"state": "cancelled"}, &run)
	var failure *restError
	switch {
	case err == nil:
		c.wrote = true
	case errors.As(err, &failure) && failure.Code == "backtest_ended":
		return nil, &toolError{"This backtest already ended; nothing to stop. Its report is colliedesk_ai_backtest_get; start another with colliedesk_ai_backtest_start."}
	default:
		return nil, c.refuse(err, c.notFound)
	}
	return map[string]any{"backtest": run}, nil
}

func aiBacktestDelete(c *call, arguments map[string]any) (any, error) {
	c.notFound = backtestNotFound
	id, _ := arguments["backtest_id"].(string)
	if err := c.send(http.MethodDelete, "/api/v1/ai/backtests/"+url.PathEscape(id), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}
