package aiprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const claudeToolReply = `{"id":"msg_t","type":"message","role":"assistant","model":"claude-sonnet-5-5",
 "content":[{"type":"thinking","thinking":"look it up","signature":"sig-abc"},
  {"type":"text","text":"Let me check."},
  {"type":"tool_use","id":"toolu_1","name":"billing_get_subscription","input":{"email":"a@b.example","plan":"pro"}},
  {"type":"tool_use","id":"toolu_2","name":"billing_get_order","input":{"order_id":"7"}}],
 "stop_reason":"tool_use","usage":{"input_tokens":20,"output_tokens":9}}`

const openAIToolReply = `{"id":"c1","model":"gpt-x","choices":[{"message":{"content":null,"tool_calls":[
 {"id":"call_1","type":"function","function":{"name":"billing_get_order","arguments":"{\"order_id\":\"7\"}"}}]},
 "finish_reason":"tool_calls"}],"usage":{"prompt_tokens":30,"completion_tokens":8}}`

func toolRequest() Request {
	request := draftRequest()
	request.Tools = []Tool{{Name: "billing_get_order", Description: "Reads an order.", InputSchema: map[string]any{
		"type": "object", "properties": map[string]any{"order_id": map[string]any{"type": "string"}},
		"required": []any{"order_id"}, "additionalProperties": false,
	}}}
	return request
}

func TestClaudeSendsToolsAndReadsToolCalls(t *testing.T) {
	fake := newFakeAPI(t, http.StatusOK, claudeToolReply)
	// Fallbacks are forced on: a request with tools never carries them.
	response, err := newTestAnthropic(t, fake, true).Complete(context.Background(), toolRequest())
	if err != nil {
		t.Fatal(err)
	}
	body := fake.recorded(t)[0].body
	tools, _ := body["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v", body["tools"])
	}
	tool := tools[0].(map[string]any)
	schema, _ := tool["input_schema"].(map[string]any)
	if tool["name"] != "billing_get_order" || tool["description"] != "Reads an order." || schema["type"] != "object" ||
		schema["additionalProperties"] != false || schema["properties"] == nil || len(schema["required"].([]any)) != 1 {
		t.Fatalf("tool = %v", tool)
	}
	if body["tool_choice"] != nil || body["fallbacks"] != nil || fake.recorded(t)[0].header.Get("Anthropic-Beta") != "" {
		t.Fatalf("tool_choice = %v, fallbacks = %v, want neither sent", body["tool_choice"], body["fallbacks"])
	}
	if body["output_config"].(map[string]any)["format"] == nil {
		t.Fatalf("the answer schema was dropped: %v", body["output_config"])
	}
	if response.Stop != StopToolUse || len(response.ToolCalls) != 2 {
		t.Fatalf("response = %+v", response)
	}
	first := response.ToolCalls[0]
	var input map[string]any
	if err := json.Unmarshal(first.Input, &input); err != nil || first.ID != "toolu_1" || first.Name != "billing_get_subscription" || input["plan"] != "pro" {
		t.Fatalf("call = %+v input %v %v", first, input, err)
	}
	if response.Turn.Role != RoleAssistant || len(response.Turn.ToolCalls) != 2 {
		t.Fatalf("turn = %+v", response.Turn)
	}
}

// A thinking block is signed: the API refuses an assistant turn whose block or signature changed.
func TestClaudeGivesBackTheAssistantTurnUnchanged(t *testing.T) {
	fake := newFakeAPI(t, http.StatusOK, claudeToolReply)
	provider := newTestAnthropic(t, fake, false)
	request := toolRequest()
	first, err := provider.Complete(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	request.Messages = append(request.Messages, first.Turn, Message{Role: RoleUser, ToolResults: []ToolResult{{CallID: "toolu_1", Text: "paid"}, {CallID: "toolu_2", Text: "gone", IsError: true}}})
	if _, err := provider.Complete(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	messages := fake.recorded(t)[1].body["messages"].([]any)
	var sent map[string]any
	if err := json.Unmarshal([]byte(claudeToolReply), &sent); err != nil {
		t.Fatal(err)
	}
	turn := messages[1].(map[string]any)
	if turn["role"] != "assistant" || !reflect.DeepEqual(turn["content"], sent["content"]) {
		t.Fatalf("assistant turn = %v\nwant %v", turn["content"], sent["content"])
	}
}

func TestClaudeToolResultsShareOneUserTurn(t *testing.T) {
	fake := newFakeAPI(t, http.StatusOK, claudeToolReply)
	request := toolRequest()
	request.Messages = append(request.Messages,
		Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "toolu_1", Name: "billing_get_order", Input: json.RawMessage(`{"order_id":"7"}`)}, {ID: "toolu_2", Name: "billing_get_order", Input: json.RawMessage(`{}`)}}},
		Message{Role: RoleUser, Text: "and then", ToolResults: []ToolResult{{CallID: "toolu_1", Text: "paid"}, {CallID: "toolu_2", Text: "gone", IsError: true}}})
	if _, err := newTestAnthropic(t, fake, false).Complete(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	messages := fake.recorded(t)[0].body["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("%d messages", len(messages))
	}
	assistant := messages[1].(map[string]any)["content"].([]any)
	if len(assistant) != 2 || assistant[0].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("assistant = %v (an empty text block is refused)", assistant)
	}
	user := messages[2].(map[string]any)["content"].([]any)
	var kinds []string
	for _, block := range user {
		kinds = append(kinds, block.(map[string]any)["type"].(string))
	}
	if strings.Join(kinds, ",") != "tool_result,tool_result,text" {
		t.Fatalf("user blocks = %v", kinds)
	}
	if user[1].(map[string]any)["is_error"] != true || user[1].(map[string]any)["tool_use_id"] != "toolu_2" {
		t.Fatalf("second result = %v", user[1])
	}
}

func TestOpenAISendsToolsAndReadsToolCalls(t *testing.T) {
	fake := newFakeAPI(t, http.StatusOK, openAIToolReply)
	provider := newTestOpenAI(t, fake, secretKey)
	request := toolRequest()
	response, err := provider.Complete(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	body := fake.recorded(t)[0].body
	function := body["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)
	if body["tools"].([]any)[0].(map[string]any)["type"] != "function" || function["name"] != "billing_get_order" ||
		function["description"] != "Reads an order." || function["parameters"].(map[string]any)["type"] != "object" {
		t.Fatalf("tools = %v", body["tools"])
	}
	if response.Stop != StopToolUse || len(response.ToolCalls) != 1 || response.ToolCalls[0].ID != "call_1" ||
		response.ToolCalls[0].Name != "billing_get_order" || string(response.ToolCalls[0].Input) != `{"order_id":"7"}` {
		t.Fatalf("response = %+v", response)
	}
	request.Messages = append(request.Messages, response.Turn, Message{Role: RoleUser, ToolResults: []ToolResult{{CallID: "call_1", Text: "paid"}}})
	if _, err := provider.Complete(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	messages := fake.recorded(t)[1].body["messages"].([]any)
	assistant := messages[len(messages)-2].(map[string]any)
	call := assistant["tool_calls"].([]any)[0].(map[string]any)
	if assistant["role"] != "assistant" || call["id"] != "call_1" || call["type"] != "function" || call["function"].(map[string]any)["arguments"] != `{"order_id":"7"}` {
		t.Fatalf("assistant = %v", assistant)
	}
	tool := messages[len(messages)-1].(map[string]any)
	if tool["role"] != "tool" || tool["tool_call_id"] != "call_1" || tool["content"] != "paid" {
		t.Fatalf("tool message = %v", tool)
	}
}

func TestNoMoreToolsSendsToolChoiceNone(t *testing.T) {
	request := toolRequest()
	request.NoMoreTools = true
	claude := newFakeAPI(t, http.StatusOK, claudeReply)
	if _, err := newTestAnthropic(t, claude, false).Complete(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	body := claude.recorded(t)[0].body
	if choice, _ := body["tool_choice"].(map[string]any); choice["type"] != "none" || body["tools"] == nil {
		t.Fatalf("claude: tool_choice %v tools %v", body["tool_choice"], body["tools"])
	}
	openAI := newFakeAPI(t, http.StatusOK, openAIToolReply)
	if _, err := newTestOpenAI(t, openAI, secretKey).Complete(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if body := openAI.recorded(t)[0].body; body["tool_choice"] != "none" || body["tools"] == nil {
		t.Fatalf("openai: tool_choice %v", body["tool_choice"])
	}
}

// A workspace without a lookup server sends byte for byte what it sent before tools existed.
func TestARequestWithoutToolsIsUnchanged(t *testing.T) {
	fallback := draftRequest()
	withFallbacks := newFakeAPI(t, http.StatusOK, claudeReply)
	if _, err := newTestAnthropic(t, withFallbacks, true).Complete(context.Background(), fallback); err != nil {
		t.Fatal(err)
	}
	want := `{"max_tokens":1024,"messages":[{"content":[{"text":"customer text: my order is late","type":"text"}],"role":"user"}],"model":"claude-sonnet-5-5","output_config":{"effort":"low","format":{"schema":{"properties":{"ok":{"type":"boolean"}},"type":"object"},"type":"json_schema"}},"system":[{"text":"You draft replies.","type":"text"}],"fallbacks":"default"}`
	assertSameJSON(t, "claude", withFallbacks.recorded(t)[0].body, want)

	openAI := newFakeAPI(t, http.StatusOK, openAIToolReply)
	_, _ = newTestOpenAI(t, openAI, secretKey).Complete(context.Background(), draftRequest())
	want = `{"max_tokens":1024,"messages":[{"content":"You draft replies.","role":"system"},{"content":"customer text: my order is late","role":"user"}],"model":"claude-sonnet-5-5","response_format":{"json_schema":{"name":"answer","schema":{"properties":{"ok":{"type":"boolean"}},"type":"object"},"strict":true},"type":"json_schema"},"stream":false}`
	assertSameJSON(t, "openai", openAI.recorded(t)[0].body, want)
}

func assertSameJSON(t *testing.T, name string, got map[string]any, want string) {
	t.Helper()
	var expected map[string]any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, expected) {
		encoded, _ := json.Marshal(got)
		t.Fatalf("%s request = %s\nwant %s", name, encoded, want)
	}
}

func TestStreamRefusesTools(t *testing.T) {
	for name, provider := range map[string]Provider{
		"claude": newTestAnthropic(t, newFakeAPI(t, http.StatusOK, claudeReply), false),
		"openai": newTestOpenAI(t, newFakeAPI(t, http.StatusOK, openAIToolReply), secretKey),
		"fake":   &Fake{},
	} {
		if _, err := provider.Stream(context.Background(), toolRequest(), func(string) {}); err == nil {
			t.Fatalf("%s streamed a request with tools", name)
		}
	}
}

func TestToolRequestsThatCannotBeSentAreRefused(t *testing.T) {
	warm := toolRequest()
	warm.Warm, warm.MaxOutput = true, 0
	result := draftRequest()
	result.Messages = []Message{{Role: RoleAssistant, ToolResults: []ToolResult{{CallID: "x"}}}, {Role: RoleUser, Text: "x"}}
	call := draftRequest()
	call.Messages = []Message{{Role: RoleUser, ToolCalls: []ToolCall{{ID: "x", Name: "x"}}}}
	name := toolRequest()
	name.Tools[0].Name = "has space"
	for i, request := range []Request{warm, result, call, name} {
		if request.Validate() == nil {
			t.Fatalf("request %d was accepted", i)
		}
	}
	only := toolRequest()
	only.Messages = append(only.Messages, Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "x", Name: "billing_get_order"}}}, Message{Role: RoleUser, ToolResults: []ToolResult{{CallID: "x", Text: "y"}}})
	if err := only.Validate(); err != nil {
		t.Fatalf("a turn of results alone: %v", err)
	}
}

func TestTheEstimateCountsToolsAndResults(t *testing.T) {
	bare := draftRequest()
	tools := toolRequest()
	if EstimateTokens(tools) <= EstimateTokens(bare) {
		t.Fatalf("tool definitions are not counted")
	}
	long := strings.Repeat("x", 3000)
	turns := toolRequest()
	turns.Messages = append(turns.Messages, Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "x", Name: "n", Input: json.RawMessage(`"` + long + `"`)}}})
	if EstimateTokens(turns) < EstimateTokens(tools)+1000 {
		t.Fatalf("tool calls are not counted: %d %d", EstimateTokens(turns), EstimateTokens(tools))
	}
	results := toolRequest()
	results.Messages = append(results.Messages, Message{Role: RoleUser, ToolResults: []ToolResult{{CallID: "x", Text: long}}})
	if EstimateTokens(results) < EstimateTokens(tools)+1000 {
		t.Fatalf("results are not counted")
	}
}

// api.openai.com refuses the whole request for one object schema without properties, or a tool
// description over 1,024 characters; either would take every lookup of the workspace with it.
func TestOpenAIToolsFitItsLimits(t *testing.T) {
	long := strings.Repeat("é", 4000)
	for _, host := range []bool{true, false} {
		fake := newFakeAPI(t, http.StatusOK, openAIToolReply)
		provider := newTestOpenAI(t, fake, secretKey)
		provider.(*openAIProvider).openAIHost = host
		request := toolRequest()
		bare := map[string]any{"type": "object"}
		request.Tools = []Tool{{Name: "status", Description: long, InputSchema: bare}}
		if _, err := provider.Complete(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		function := fake.recorded(t)[0].body["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)
		properties, ok := function["parameters"].(map[string]any)["properties"].(map[string]any)
		if !ok || len(properties) != 0 || len(bare) != 1 {
			t.Fatalf("parameters = %v, the tool's own schema %v", function["parameters"], bare)
		}
		want := long
		if host {
			want = strings.Repeat("é", 1024)
		}
		if function["description"] != want {
			t.Fatalf("openai host %v: %d characters", host, len([]rune(function["description"].(string))))
		}
	}
}
