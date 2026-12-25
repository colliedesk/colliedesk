package mcpserver_test

import (
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// A task's run records what every call of its conversation used and cost, priced one by one; a call
// the API refused leaves the run's cost unknown. The API here is a stand-in: no tool is called, so no
// MCP session is needed.
func TestEvalRunRecordsTheUsageOfEveryCall(t *testing.T) {
	ask := func(replies ...string) evalRun {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if len(replies) == 0 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`)
				return
			}
			reply := replies[0]
			replies = replies[1:]
			_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"text","text":"done"}],`+reply+`}`)
		}))
		defer server.Close()
		client := anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithBaseURL(server.URL), option.WithAPIKey("test"), option.WithMaxRetries(0))
		run, _ := runModel(client, "claude-sonnet-5-5", nil, "instructions", nil, evalTask{ID: "t", Prompt: "hi"})
		return run
	}

	// A paused turn is asked again, so the run has two calls.
	run := ask(`"stop_reason":"pause_turn","usage":{"input_tokens":1000,"output_tokens":100,"cache_read_input_tokens":0,"cache_creation_input_tokens":2000}`,
		`"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":50,"cache_read_input_tokens":3000,"cache_creation_input_tokens":0}`)
	if run.Error != "" || run.Input != 1010 || run.Output != 150 || run.CacheRead != 3000 || run.CacheWrite != 2000 || run.Unreported {
		t.Errorf("run = %+v", run)
	}
	want := (1010*2 + 2000*2.50 + 3000*0.10 + 150*10) / 1e6
	if run.Cost == nil || math.Abs(*run.Cost-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", run.Cost, want)
	}

	run = ask(`"stop_reason":"pause_turn","usage":{"input_tokens":1000,"output_tokens":100}`)
	if run.Error == "" || !run.Unreported || run.Cost != nil || run.Input != 1000 {
		t.Errorf("a refused second call: run = %+v", run)
	}
}
