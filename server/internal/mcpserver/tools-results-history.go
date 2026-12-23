package mcpserver

import "net/http"

func resultsHistoryGet(c *call, _ map[string]any) (any, error) {
	var page map[string]any
	if err := c.get(resultsHistoryPath, nil, &page); err != nil {
		return nil, err
	}
	return historyAnswer(page), nil
}

func resultsHistoryUpdate(c *call, arguments map[string]any) (any, error) {
	var page map[string]any
	if err := c.send(http.MethodPatch, resultsHistoryPath, arguments, &page); err != nil {
		return nil, err
	}
	return historyAnswer(page), nil
}

// historyAnswer moves each question's title, which is a customer's words, under
// untrusted_customer_content, and says the next step.
func historyAnswer(page map[string]any) map[string]any {
	questions, _ := page["questions"].([]any)
	for _, item := range questions {
		question, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if title, ok := question["title"].(string); ok {
			question["untrusted_customer_content"] = map[string]any{"title": title}
		}
		delete(question, "title")
	}
	var next string
	switch page["state"] {
	case "none":
		next = "Nothing is imported yet: import the old help desk first (colliedesk_docs_search \"import freshdesk\")."
	case "failed":
		next = "The import's report says FAILED, so nothing is added up: import again."
	case "computing":
		next = "Part of the history is still being counted: ask again in a few minutes."
	default:
		next = "Open a number's tickets with colliedesk_inbox_search and its result."
		if minutes, _ := page["minutes"].(map[string]any); minutes["value"] == nil {
			next = "Ask the person you work for how many minutes a reply takes, then set it with colliedesk_results_history_update to see hours."
		}
	}
	return map[string]any{"history": page, "next": next}
}
