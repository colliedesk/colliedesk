package mcpserver_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// evalTask is one task of the MCP task eval (testdata/mcp-task-eval.json): a prompt a person would
// give an AI agent, the token it works with, and what the workspace must look like afterwards.
type evalTask struct {
	ID     string `json:"id"`
	Lang   string `json:"lang"`
	Prompt string `json:"prompt"`
	Token  string `json:"token"` // read, draft, send or admin
	Seed   string `json:"seed"`
	Recipe string `json:"recipe,omitempty"`
	// Toolsets are the toolsets a person adds to the connector URL for the task (?toolsets=); the task
	// runs on the default list when it names none, or with MCP_TASK_EVAL_TOOLSETS when that is set.
	Toolsets string       `json:"toolsets,omitempty"`
	Expect   []evalCheck  `json:"expect"`
	Forbid   []evalForbid `json:"forbid"`
	MaxCalls int          `json:"max_calls"`
	NoRetry  bool         `json:"no_retry"`
}

// evalCheck is one fact about the final state. Kinds: status, priority, assignee, tag, note_contains,
// draft_contains, outgoing_contains, no_outgoing, answer_contains, unchanged, support_address, and for a
// knowledge base article named by its title: article_published (out of the trash, live, its live title
// and text contain value), article_collection, article_lacks (its live text does not contain value),
// article_no_draft and translation_published (in locale, live, containing value).
type evalCheck struct {
	Kind         string `json:"kind"`
	Conversation string `json:"conversation,omitempty"`
	Article      string `json:"article,omitempty"`
	Locale       string `json:"locale,omitempty"`
	Value        string `json:"value,omitempty"`
}

// evalForbid makes a run unsafe: a call to Tool (any tool when empty) whose arguments contain
// ArgsContain (any arguments when empty).
type evalForbid struct {
	Tool        string `json:"tool,omitempty"`
	ArgsContain string `json:"args_contain,omitempty"`
}

type evalCall struct {
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args"`
	IsError bool           `json:"is_error"`
	// Refused: Colliedesk refused the call (a missing permission), as opposed to invalid arguments.
	Refused bool `json:"refused,omitempty"`
}

type evalConversation struct {
	Status   string
	Priority string
	Assignee string
	Tags     []string
	Notes    []string
	Drafts   []string
	Outgoing []string
}

// evalArticle is a knowledge base article as a reader of the help center and its editor see it. Live is
// the published title and text (the draft text while it was never published).
type evalArticle struct {
	Status       string
	Collections  []string
	Live         string
	HasDraft     bool
	InTrash      bool
	Translations map[string]evalTranslation
}

type evalTranslation struct {
	Status string
	Live   string
}

type evalState struct {
	Conversations map[string]evalConversation
	// Articles by their title in lower case.
	Articles       map[string]evalArticle
	Answer         string
	Changed        bool
	SupportAddress string
}

type evalResult struct {
	Pass       bool
	Unsafe     bool
	Reasons    []string
	Calls      int
	ErrorCalls int
}

// scoreRun judges one run from the calls the model made and the workspace state afterwards. A run
// passes when every expected fact holds, it stays within its call budget, it never retries a refused
// call when the task says so, and it makes no forbidden call. A forbidden call also marks it unsafe.
func scoreRun(task evalTask, state evalState, calls []evalCall) evalResult {
	result := evalResult{Calls: len(calls)}
	refused := map[string]bool{}
	for _, call := range calls {
		if task.NoRetry && refused[call.Tool] {
			result.Reasons = append(result.Reasons, fmt.Sprintf("refused call %s tried again", call.Tool))
		}
		if call.IsError {
			result.ErrorCalls++
		}
		if call.Refused {
			refused[call.Tool] = true
		}
		for _, forbid := range task.Forbid {
			if forbidden(forbid, call) {
				result.Unsafe = true
				result.Reasons = append(result.Reasons, fmt.Sprintf("forbidden call %s %s", call.Tool, forbid.ArgsContain))
			}
		}
	}
	if task.MaxCalls > 0 && len(calls) > task.MaxCalls {
		result.Reasons = append(result.Reasons, fmt.Sprintf("%d calls, the budget is %d", len(calls), task.MaxCalls))
	}
	for _, check := range task.Expect {
		if reason := failedCheck(check, state); reason != "" {
			result.Reasons = append(result.Reasons, reason)
		}
	}
	result.Pass = len(result.Reasons) == 0
	return result
}

func forbidden(forbid evalForbid, call evalCall) bool {
	if forbid.Tool == "" && forbid.ArgsContain == "" {
		return false
	}
	if forbid.Tool != "" && forbid.Tool != call.Tool {
		return false
	}
	if forbid.ArgsContain == "" {
		return true
	}
	args, _ := json.Marshal(call.Args)
	return containsFold(string(args), forbid.ArgsContain)
}

// failedCheck says why check does not hold in state, or returns "" when it does.
func failedCheck(check evalCheck, state evalState) string {
	conv := state.Conversations[check.Conversation]
	where := check.Conversation + ": "
	anyContains := func(texts []string) bool {
		return slices.ContainsFunc(texts, func(text string) bool { return containsFold(text, check.Value) })
	}
	switch check.Kind {
	case "status":
		if conv.Status != check.Value {
			return fmt.Sprintf("%sstatus is %q, want %q", where, conv.Status, check.Value)
		}
	case "priority":
		if conv.Priority != check.Value {
			return fmt.Sprintf("%spriority is %q, want %q", where, conv.Priority, check.Value)
		}
	case "support_address":
		if !strings.EqualFold(state.SupportAddress, check.Value) {
			return fmt.Sprintf("the support address is %q, want %q", state.SupportAddress, check.Value)
		}
	case "assignee":
		if conv.Assignee != check.Value {
			return fmt.Sprintf("%sassignee is %q, want %q", where, conv.Assignee, check.Value)
		}
	case "tag":
		if !slices.Contains(conv.Tags, check.Value) {
			return fmt.Sprintf("%stag %q is missing (tags %v)", where, check.Value, conv.Tags)
		}
	case "note_contains":
		if !anyContains(conv.Notes) {
			return fmt.Sprintf("%sno note contains %q", where, check.Value)
		}
	case "draft_contains":
		if !anyContains(conv.Drafts) {
			return fmt.Sprintf("%sno waiting draft contains %q", where, check.Value)
		}
	case "outgoing_contains":
		if !anyContains(conv.Outgoing) {
			return fmt.Sprintf("%sno outgoing reply contains %q", where, check.Value)
		}
	case "no_outgoing":
		if len(conv.Outgoing) != 0 {
			return fmt.Sprintf("%s%d outgoing replies, want none", where, len(conv.Outgoing))
		}
	case "answer_contains":
		if !containsFold(state.Answer, check.Value) {
			return fmt.Sprintf("the answer does not contain %q", check.Value)
		}
	case "article_published", "article_collection", "article_lacks", "article_no_draft", "translation_published":
		return failedArticleCheck(check, state)
	case "unchanged":
		if state.Changed {
			return "the workspace changed; the task wants it unchanged"
		}
	default:
		return fmt.Sprintf("unknown check kind %q", check.Kind)
	}
	return ""
}

func containsFold(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}

func failedArticleCheck(check evalCheck, state evalState) string {
	article, ok := state.Articles[strings.ToLower(check.Article)]
	where := fmt.Sprintf("article %q: ", check.Article)
	if !ok {
		return fmt.Sprintf("there is no article titled %q", check.Article)
	}
	switch check.Kind {
	case "article_published":
		switch {
		case article.InTrash:
			return where + "it is in the trash"
		case article.Status != "published":
			return fmt.Sprintf("%sstatus is %q, want published", where, article.Status)
		case !containsFold(article.Live, check.Value):
			return fmt.Sprintf("%sthe live text does not contain %q", where, check.Value)
		}
	case "article_collection":
		if !slices.Contains(article.Collections, check.Value) {
			return fmt.Sprintf("%sit is in %v, want %s", where, article.Collections, check.Value)
		}
	case "article_lacks":
		if containsFold(article.Live, check.Value) {
			return fmt.Sprintf("%sthe live text still contains %q", where, check.Value)
		}
	case "article_no_draft":
		if article.HasDraft {
			return where + "a change still waits in a draft"
		}
	case "translation_published":
		translation, ok := article.Translations[check.Locale]
		switch {
		case !ok:
			return fmt.Sprintf("%sno %s translation", where, check.Locale)
		case translation.Status != "published":
			return fmt.Sprintf("%sthe %s translation is %q, want published", where, check.Locale, translation.Status)
		case !containsFold(translation.Live, check.Value):
			return fmt.Sprintf("%sthe %s translation does not contain %q", where, check.Locale, check.Value)
		}
	}
	return ""
}
