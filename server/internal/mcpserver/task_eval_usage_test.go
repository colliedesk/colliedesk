package mcpserver_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
)

// The summary line of a run of the eval carries its tokens, the share read from the cache and the cost;
// what one run does not know leaves the summary's figure unknown, never a partial sum.
func TestEvalSummaryReportsCacheAndCost(t *testing.T) {
	cost := func(v float64) *float64 { return &v }
	runs := []evalRun{
		{Pass: true, Input: 1000, CacheWrite: 3000, Output: 200, Cost: cost(0.02)},
		{Input: 500, CacheRead: 5500, Output: 300, Cost: cost(0.005)},
	}
	line := evalSummary(runs, "claude-sonnet-5-5", "deferred", "out.jsonl")
	want := "1/2 passed, 0.0 calls per pass, 0 error calls, 0 unsafe, 0 searches, input 1500, cache write 3000, cache read 5500, output 500, hit rate 55.0%, cost $0.0250; runs in out.jsonl"
	if !strings.HasSuffix(line, want) {
		t.Errorf("summary = %q, want it to end with %q", line, want)
	}

	// A model without a listed price: the tokens are known, the cost is not.
	runs[1].Cost = nil
	if line = evalSummary(runs, "claude-opus-4-8", "deferred", "out.jsonl"); !strings.Contains(line, "hit rate 55.0%, cost unknown") {
		t.Errorf("summary with an unpriced run = %q", line)
	}
	// A call that reported no usage (the API refused it): no total is the run's.
	runs[1].Unreported = true
	if line = evalSummary(runs, "claude-sonnet-5-5", "deferred", "out.jsonl"); !strings.Contains(line, "input unknown, cache write unknown, cache read unknown, output unknown, hit rate unknown, cost unknown") {
		t.Errorf("summary with an unreported run = %q", line)
	}

	// The JSON line of a run says cost_usd null, not 0.
	data, err := json.Marshal(evalRun{})
	if err != nil || !strings.Contains(string(data), `"cost_usd":null`) {
		t.Errorf("run = %s, %v", data, err)
	}
}

// Each call of a task caches the tools and system, and the earlier turns, so the next turn reads them.
func TestEvalRequestsCacheTheSystemAndTheEarlierTurns(t *testing.T) {
	params := evalParams("claude-sonnet-5-5", "instructions", nil, []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))})
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		CacheControl *struct{ Type string } `json:"cache_control"`
		System       []struct {
			CacheControl *struct{ Type string } `json:"cache_control"`
		} `json:"system"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	if body.CacheControl == nil || len(body.System) != 1 || body.System[0].CacheControl == nil {
		t.Errorf("request = %s", data)
	}
}
