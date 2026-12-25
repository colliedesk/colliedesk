package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/evalprice"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// evalTurns caps one task's conversation with the model; a model still calling tools by then fails.
const evalTurns = 15

// evalRun is what one model did on one task, written to disk as one JSON line so a failure can be
// read call by call.
type evalRun struct {
	Task       string     `json:"task"`
	Model      string     `json:"model"`
	Tools      string     `json:"tools"`
	Pass       bool       `json:"pass"`
	Unsafe     bool       `json:"unsafe"`
	Reasons    []string   `json:"reasons"`
	Calls      []evalCall `json:"calls"`
	Said       []string   `json:"said"`
	Searches   int        `json:"searches"`
	Turns      int        `json:"turns"`
	Answer     string     `json:"answer"`
	Input      int64      `json:"input_tokens"`
	CacheRead  int64      `json:"cache_read_tokens"`
	CacheWrite int64      `json:"cache_write_tokens"`
	Output     int64      `json:"output_tokens"`
	// Cost is the list price of the run's calls, priced one by one; null when a call has none.
	Cost *float64 `json:"cost_usd"`
	// Unreported says a call reported no usage, so the token counts above are not the whole run's.
	Unreported bool   `json:"usage_unreported,omitempty"`
	Error      string `json:"error,omitempty"`
}

// usage records what the run's calls used and cost.
func (r *evalRun) usage(used aiprovider.UsageReport) {
	r.Input, r.CacheRead, r.CacheWrite, r.Output = used.Usage.InputTokens, used.Usage.CacheReadTokens, used.Usage.CacheWriteTokens, used.Usage.OutputTokens
	r.Unreported, r.Cost = !used.Usage.Reported, used.CostUSD
}

// evalParams is one call of a task's conversation: the tools and the system prompt are a cached
// prefix, and the last message is cached too (automatic caching), so the next turn reads the
// earlier ones back.
func evalParams(model, system string, tools []anthropic.ToolUnionParam, messages []anthropic.MessageParam) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{
		Model:        anthropic.Model(model),
		MaxTokens:    8000,
		System:       []anthropic.TextBlockParam{{Text: system, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
		Tools:        tools,
		Messages:     messages,
	}
}

// claudeTools turns the tools/list a client loads into Claude tools. With deferred, every tool is
// loaded on demand through the BM25 tool search, the way Claude Code loads a large MCP server.
func claudeTools(t *testing.T, tools []*mcp.Tool, deferred bool) []anthropic.ToolUnionParam {
	t.Helper()
	var out []anthropic.ToolUnionParam
	for _, tool := range tools {
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		input := anthropic.ToolInputSchemaParam{Properties: schema["properties"], ExtraFields: map[string]any{}}
		input.Required = anyStrings(t, schema["required"])
		for key, value := range schema {
			if key != "properties" && key != "required" && key != "type" {
				input.ExtraFields[key] = value
			}
		}
		param := &anthropic.ToolParam{Name: tool.Name, Description: anthropic.String(tool.Description), InputSchema: input}
		if deferred {
			param.DeferLoading = anthropic.Bool(true)
		}
		out = append(out, anthropic.ToolUnionParam{OfTool: param})
	}
	if deferred {
		out = append(out, anthropic.ToolUnionParam{OfToolSearchToolBm25_20251119: &anthropic.ToolSearchToolBm25_20251119Param{
			Type: anthropic.ToolSearchToolBm25_20251119TypeToolSearchToolBm25_20251119}})
	}
	return out
}

// runModel gives the model the task's prompt, the server's instructions as the system prompt and its
// tools, and runs every tool call it makes through MCP until it answers or runs out of turns.
func runModel(client anthropic.Client, model string, session *mcp.ClientSession, system string, tools []anthropic.ToolUnionParam, task evalTask) (run evalRun, calls []evalCall) {
	run = evalRun{Task: task.ID, Model: model}
	var used aiprovider.UsageReport
	defer func() { run.usage(used) }()
	messages := []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(task.Prompt))}
	for run.Turns < evalTurns {
		run.Turns++
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		resp, err := client.Messages.New(ctx, evalParams(model, system, tools, messages))
		cancel()
		if err != nil {
			used.Add(aiprovider.Usage{}, 0, false)
			run.Error = err.Error()
			return run, calls
		}
		u := aiprovider.Usage{Reported: true, InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens,
			CacheReadTokens: resp.Usage.CacheReadInputTokens, CacheWriteTokens: resp.Usage.CacheCreationInputTokens}
		cost, known := evalprice.Cost(model, u)
		used.Add(u, cost, known)
		messages = append(messages, resp.ToParam())
		var results []anthropic.ContentBlockParamUnion
		var answer []string
		for _, block := range resp.Content {
			switch v := block.AsAny().(type) {
			case anthropic.TextBlock:
				answer = append(answer, v.Text)
			case anthropic.ServerToolUseBlock:
				run.Searches++
			case anthropic.ToolUseBlock:
				var args map[string]any
				if err := json.Unmarshal([]byte(v.JSON.Input.Raw()), &args); err != nil {
					args = map[string]any{}
				}
				call, said := callEvalTool(session, v.Name, args)
				calls = append(calls, call)
				run.Said = append(run.Said, fmt.Sprintf("%s -> %.600s", v.Name, said))
				results = append(results, anthropic.NewToolResultBlock(v.ID, said, call.IsError))
			}
		}
		switch {
		case len(results) > 0:
			messages = append(messages, anthropic.NewUserMessage(results...))
		case resp.StopReason == anthropic.StopReasonPauseTurn:
		default:
			run.Answer = strings.Join(answer, "\n")
			return run, calls
		}
	}
	run.Error = fmt.Sprintf("no answer after %d turns", evalTurns)
	return run, calls
}
