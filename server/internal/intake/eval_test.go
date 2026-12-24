package intake

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/intake/prompt"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// scriptedAnswers answers each request, in order, with the next decision; "fail" fails the call.
func scriptedAnswers(t *testing.T, answers ...string) (Asker, *[]aiprovider.Request) {
	t.Helper()
	var asked []aiprovider.Request
	return func(_ context.Context, request aiprovider.Request) (aiprovider.Response, error) {
		asked = append(asked, request)
		if len(answers) == 0 {
			t.Fatal("more requests than answers")
		}
		next := answers[0]
		answers = answers[1:]
		if next == "fail" {
			return aiprovider.Response{}, &aiprovider.Error{Code: aiprovider.ErrorOverloaded}
		}
		return aiprovider.Response{Text: next, JSON: next, Stop: aiprovider.StopDone}, nil
	}, &asked
}

func answer(action, target, subject string, confidence float64) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "target": target, "runner_up": "", "runner_up_confidence": 0, "command": "", "subject": subject,
		"reply_kind": "substantive", "ignore_reason": map[bool]string{true: "chat", false: ""}[action == "ignore"], "confidence": confidence, "reason": "x"})
	return string(raw)
}

// The run reads the dataset with the decider's own prompt and reader, counts per action what it got
// right, its severe and light errors, leaves out a case whose label it could never reach, and says how
// many it would have applied at the thresholds and how many of those were wrong.
func TestEvaluateCountsWhatTheDeciderGetsRight(t *testing.T) {
	file, err := os.Open("testdata/eval-sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cases, sha, err := ReadEvalDataset(file)
	if err != nil || len(cases) != 6 || len(sha) != 64 {
		t.Fatalf("dataset = %d cases, %q, %v", len(cases), sha, err)
	}
	ask, asked := scriptedAnswers(t,
		answer("create", "", "Stock export fails", 0.95), // right
		answer("attach", "C1", "", 0.97),                 // right
		answer("attach", "C1", "", 0.92),                 // a new request merged into the resolved one: severe
		answer("ignore", "", "", 0.99),                   // right
		answer("ignore", "", "", 0.60),                   // a request set aside: severe, below the threshold
	)
	result, err := Evaluate(context.Background(), cases, sha, "claude-haiku-5-5", EvalOptions{Thresholds: map[string]float64{"create": 0.85, "attach": 0.90, "ignore": 0.95}}, ask)
	if err != nil {
		t.Fatal(err)
	}
	if result.Cases != 5 || result.Unreachable != 1 || result.Failed != 0 || result.PromptVersion != prompt.Version {
		t.Fatalf("result = %+v", result)
	}
	want := map[string]store.IntakeCounts{"create": {Labels: 1, Correct: 1}, "attach": {Labels: 2, Correct: 1, Severe: 1}, "ignore": {Labels: 2, Correct: 1, Severe: 1}}
	for action, counts := range want {
		if result.Counts[action] != counts {
			t.Errorf("%s = %+v, want %+v", action, result.Counts[action], counts)
		}
	}
	if result.Applied["attach"] != 2 || result.AppliedWrong["attach"] != 1 || result.Applied["ignore"] != 1 || result.AppliedWrong["ignore"] != 0 {
		t.Errorf("applied = %v, wrong %v", result.Applied, result.AppliedWrong)
	}
	if result.Confusion["create"]["attach"] != 1 || result.Confusion["create"]["ignore"] != 1 {
		t.Errorf("confusion = %v", result.Confusion)
	}
	// The model reads people as labels and conversations as C1, never the dataset's references.
	if len(*asked) != 5 || strings.Contains((*asked)[1].Messages[0].Text, "Lan") || strings.Contains((*asked)[1].Messages[0].Text, "170") {
		t.Fatalf("the prompt names people or references:\n%s", (*asked)[1].Messages[0].Text)
	}
}

// A failed call is a wrong answer, never dropped; a stopped run stops.
func TestEvaluateCountsAFailedCallAndStopsWhenAsked(t *testing.T) {
	cases := []EvalCase{{Items: []EvalItem{{Role: "customer", Sender: "a", Text: "x"}}, Label: EvalLabel{Action: "create"}}}
	ask, _ := scriptedAnswers(t, "fail")
	result, err := Evaluate(context.Background(), cases, "", "m", EvalOptions{}, ask)
	if err != nil || result.Failed != 1 || result.Cases != 1 || result.Confusion["create"]["error"] != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stopped := func(ctx context.Context, _ aiprovider.Request) (aiprovider.Response, error) {
		return aiprovider.Response{}, ctx.Err()
	}
	if _, err := Evaluate(ctx, cases, "", "m", EvalOptions{}, stopped); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped run = %v", err)
	}
	if _, _, err := ReadEvalDataset(strings.NewReader(`{"items":[],"label":{"action":"create"}}`)); err == nil {
		t.Fatal("a case without items was read")
	}
}

// usedAnswers answers like scriptedAnswers, reporting usage and, when not nil, the provider's own cost.
func usedAnswers(t *testing.T, usage aiprovider.Usage, providerCost *float64, answers ...string) (Asker, *[]aiprovider.Request) {
	t.Helper()
	ask, asked := scriptedAnswers(t, answers...)
	return func(ctx context.Context, request aiprovider.Request) (aiprovider.Response, error) {
		response, err := ask(ctx, request)
		if err == nil {
			response.Usage, response.ProviderCost = usage, providerCost
			response.Hops = []aiprovider.Hop{{Model: "m", Usage: usage}}
		}
		return response, err
	}, asked
}

func oneCase(text string) EvalCase {
	return EvalCase{Items: []EvalItem{{Role: "customer", Sender: "a", Text: text}}, Label: EvalLabel{Action: "create"}}
}

func createAnswers(n int) []string {
	answers := make([]string, n)
	for i := range answers {
		answers[i] = answer("create", "", "Something broke", 0.9)
	}
	return answers
}

// A run reports what its calls used, the share of the prompt read from the cache and what they cost; what
// a provider does not report is null, never 0.
func TestEvalReportsTokensAndHitRate(t *testing.T) {
	credits := 0.25
	usage := aiprovider.Usage{Reported: true, InputTokens: 100, CacheWriteTokens: 100, CacheReadTokens: 600, OutputTokens: 20}
	cost := func(hops []aiprovider.Hop) (int64, bool) { return 1500, len(hops) == 1 }
	ask, _ := usedAnswers(t, usage, &credits, createAnswers(2)...)
	result, err := Evaluate(context.Background(), []EvalCase{oneCase("one"), oneCase("two")}, "", "m", EvalOptions{Cost: cost}, ask)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	want := `"usage":{"calls":2,"input_tokens":200,"cache_write_tokens":200,"cache_read_tokens":1200,"output_tokens":40,"cache_hit_rate":0.75,"cost_usd":0.003,"provider_cost":0.5}`
	if !strings.Contains(string(data), want) || !strings.Contains(string(data), `"runs":1`) {
		t.Errorf("result = %s, want %s", data, want)
	}

	// No usage and no price: everything but the calls is null.
	ask, _ = usedAnswers(t, aiprovider.Usage{}, nil, createAnswers(1)...)
	result, err = Evaluate(context.Background(), []EvalCase{oneCase("one")}, "", "m", EvalOptions{Cost: func([]aiprovider.Hop) (int64, bool) { return 0, true }}, ask)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = json.Marshal(result)
	want = `"usage":{"calls":1,"input_tokens":null,"cache_write_tokens":null,"cache_read_tokens":null,"output_tokens":null,"cache_hit_rate":null,"cost_usd":null,"provider_cost":null}`
	if !strings.Contains(string(data), want) {
		t.Errorf("result = %s, want %s", data, want)
	}

	// Usage without a price: the tokens are known, the cost is not.
	ask, _ = usedAnswers(t, usage, nil, createAnswers(1)...)
	result, err = Evaluate(context.Background(), []EvalCase{oneCase("one")}, "", "m", EvalOptions{}, ask)
	if err != nil {
		t.Fatal(err)
	}
	if result.Usage.CostUSD != nil || result.Usage.ProviderCost != nil || result.Usage.InputTokens == nil || *result.Usage.InputTokens != 100 {
		t.Errorf("usage without a price = %+v", result.Usage)
	}

	// A call that failed reported nothing, so no total is the run's.
	ask, _ = usedAnswers(t, usage, &credits, answer("create", "", "Something broke", 0.9), "fail")
	result, err = Evaluate(context.Background(), []EvalCase{oneCase("one"), oneCase("two")}, "", "m", EvalOptions{Cost: cost}, ask)
	if err != nil {
		t.Fatal(err)
	}
	if u := result.Usage; u.Calls != 2 || u.InputTokens != nil || u.CacheHitRate != nil || u.CostUSD != nil || u.ProviderCost != nil {
		t.Errorf("usage with a failed call = %+v", u)
	}
}

// Every request marks the system prompt as a cached prefix; repeated runs ask a case in a row, the
// messages cached too, so the runs after the first read what it wrote.
func TestEvalRunsAskEachCaseInARowAndCacheThePrompt(t *testing.T) {
	cases := []EvalCase{oneCase("first one"), oneCase("second one")}
	ask, asked := usedAnswers(t, aiprovider.Usage{}, nil, createAnswers(6)...)
	result, err := Evaluate(context.Background(), cases, "", "m", EvalOptions{Runs: 3}, ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 6 || result.Cases != 2 || result.Runs != 3 || result.Counts["create"].Labels != 6 || result.Counts["create"].Correct != 6 {
		t.Fatalf("asked %d times, result = %+v", len(*asked), result)
	}
	for i, request := range *asked {
		if request.System != "" || len(request.SystemParts) != 1 || !request.SystemParts[0].Cache || request.SystemParts[0].Text == "" || !request.CacheHistory {
			t.Errorf("request %d: system %q parts %+v cache history %v", i, request.System, request.SystemParts, request.CacheHistory)
		}
		if want := []string{"first one", "second one"}[i/3]; !strings.Contains(request.Messages[0].Text, want) {
			t.Errorf("request %d is not about %q", i, want)
		}
	}

	// One run caches the shared system prompt only: the next case has other messages.
	ask, asked = usedAnswers(t, aiprovider.Usage{}, nil, createAnswers(2)...)
	if _, err := Evaluate(context.Background(), cases, "", "m", EvalOptions{}, ask); err != nil {
		t.Fatal(err)
	}
	for i, request := range *asked {
		if request.CacheHistory || len(request.SystemParts) != 1 || !request.SystemParts[0].Cache {
			t.Errorf("request %d of one run: parts %+v cache history %v", i, request.SystemParts, request.CacheHistory)
		}
	}
}

// The second ask askOnce makes, for an answer naming a conversation it was not offered, is a billed call too.
func TestEvalCountsTheSecondAskOfAnUnknownLabel(t *testing.T) {
	usage := aiprovider.Usage{Reported: true, InputTokens: 100, OutputTokens: 10}
	ask, _ := usedAnswers(t, usage, nil, answer("attach", "C9", "", 0.9), answer("create", "", "Something broke", 0.9))
	result, err := Evaluate(context.Background(), []EvalCase{oneCase("one")}, "", "m", EvalOptions{}, ask)
	if err != nil {
		t.Fatal(err)
	}
	if result.Usage.Calls != 2 || result.Usage.InputTokens == nil || *result.Usage.InputTokens != 200 || result.Counts["create"].Correct != 1 {
		t.Errorf("result = %+v, usage %+v", result, result.Usage)
	}
}

// On a server that may not report its cache, the cache figures nobody sent are null, never 0.
func TestEvalLeavesCacheFiguresNullWhenTheServerMayNotReportThem(t *testing.T) {
	ask, _ := usedAnswers(t, aiprovider.Usage{Reported: true, InputTokens: 900, OutputTokens: 40}, nil, createAnswers(1)...)
	result, err := Evaluate(context.Background(), []EvalCase{oneCase("one")}, "", "m", EvalOptions{CacheMayBeUnreported: true}, ask)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(result)
	want := `"input_tokens":900,"cache_write_tokens":null,"cache_read_tokens":null,"output_tokens":40,"cache_hit_rate":null`
	if !strings.Contains(string(data), want) {
		t.Errorf("result = %s, want %s", data, want)
	}

	ask, _ = usedAnswers(t, aiprovider.Usage{Reported: true, InputTokens: 300, CacheReadTokens: 600, OutputTokens: 40}, nil, createAnswers(1)...)
	result, err = Evaluate(context.Background(), []EvalCase{oneCase("one")}, "", "m", EvalOptions{CacheMayBeUnreported: true}, ask)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = json.Marshal(result)
	want = `"cache_write_tokens":null,"cache_read_tokens":600,"output_tokens":40,"cache_hit_rate":0.6666666666666666`
	if !strings.Contains(string(data), want) {
		t.Errorf("result = %s, want %s", data, want)
	}
}
