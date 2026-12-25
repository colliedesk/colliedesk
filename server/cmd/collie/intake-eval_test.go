package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/intake/prompt"
	"github.com/colliedesk/colliedesk/server/internal/tokenseal"
	"github.com/jackc/pgx/v5/pgxpool"
)

// intakeEvalDesk is a workspace with a chat channel whose intake runs on a fake provider, and the
// command wired to it.
type intakeEvalDesk struct {
	pool                              *pgxpool.Pool
	fake                              *aiprovider.Fake
	workspaceID, channel, databaseURL string
}

// newIntakeEvalDesk sets the desk up; server is the operator's provider settings, nil when none.
func newIntakeEvalDesk(t *testing.T, server *ai.ServerProvider) intakeEvalDesk {
	t.Helper()
	databaseURL := databasetest.URL(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	workspace, _, err := auth.New(pool, "https://desk.example.com").CreateWorkspace(ctx, "Eval Desk", "admin@eval.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var channel string
	if _, err := pool.Exec(ctx, `INSERT INTO channel_types(type,connectable) VALUES('evalchat',true) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO channels(workspace_id,type,name) VALUES($1,'evalchat','Store chat') RETURNING id::text`, workspace.ID).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	fake := &aiprovider.Fake{FakeKind: aiprovider.KindAnthropic}
	keys, _ := tokenseal.ParseKeys("k1:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")
	service := ai.NewService(database.New(pool), ai.Config{Server: server, Keys: keys, Build: func(ai.Spec) (aiprovider.Provider, error) { return fake, nil }})
	original := intakeAI
	intakeAI = func(*database.DB) (*ai.Service, error) { return service, nil }
	t.Cleanup(func() { intakeAI = original })
	var agent string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM agents WHERE workspace_id=$1`, workspace.ID).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	actor := ai.Actor{AgentID: agent}
	provider, err := service.AddProvider(ctx, workspace.ID, actor, ai.ProviderInput{Kind: string(aiprovider.KindAnthropic), Label: "Team key", APIKey: "sk-eval-0001", Models: []string{"claude-haiku-5-5"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetSlot(ctx, workspace.ID, actor, ai.SlotIntake, ai.SlotInput{Source: ai.SourceProvider, ProviderID: provider.ID, Model: "claude-haiku-5-5", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	return intakeEvalDesk{pool: pool, fake: fake, workspaceID: workspace.ID, channel: channel, databaseURL: databaseURL}
}

// An operator scores a chat scope on a labelled dataset with the workspace's intake provider: every
// call is metered as intake's and asked by a person, the counts come out as JSON, and --record keeps them
// for the model and prompt version it ran.
func TestIntakeEvalScoresADatasetAndRecordsIt(t *testing.T) {
	desk := newIntakeEvalDesk(t, nil)
	ctx, pool, fake, databaseURL, channel := context.Background(), desk.pool, desk.fake, desk.databaseURL, desk.channel
	workspaceID := desk.workspaceID
	// The answers come after the provider was added and checked.
	for _, raw := range []string{
		`{"action":"create","target":"","runner_up":"","runner_up_confidence":0,"command":"","subject":"Stock export fails","reply_kind":"substantive","ignore_reason":"","confidence":0.95,"reason":"new"}`,
		`{"action":"attach","target":"C1","runner_up":"","runner_up_confidence":0,"command":"","subject":"","reply_kind":"substantive","ignore_reason":"","confidence":0.97,"reason":"same"}`,
	} {
		fake.Script(aiprovider.FakeReply{Response: aiprovider.Response{Text: raw, JSON: raw, Stop: aiprovider.StopDone, Model: "claude-haiku-5-5",
			Usage: aiprovider.Usage{Reported: true, InputTokens: 900, OutputTokens: 40}}})
	}
	dataset := filepath.Join(t.TempDir(), "cases.jsonl")
	if err := os.WriteFile(dataset, []byte(`{"place":"group","items":[{"role":"customer","sender":"Lan","text":"the stock export fails"}],"label":{"action":"create"}}
{"place":"group","items":[{"role":"customer","sender":"Lan","text":"still failing"}],"candidates":[{"ref":"170","reporter":"Lan","subject":"Stock export","status":"open"}],"label":{"action":"attach","target_ref":"170"}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, hint bytes.Buffer
	stderr = &hint
	t.Cleanup(func() { stderr = os.Stderr })
	err := run(ctx, []string{"intake-eval", "--workspace", workspaceID, "--channel", channel, "--scope", "group", "--dataset", dataset, "--record"}, &out, databaseURL, "https://desk.example.com")
	if err != nil {
		t.Fatalf("intake-eval: %v (%s)", err, hint.String())
	}
	var result struct {
		Cases  int `json:"cases"`
		Counts map[string]struct {
			Labels, Correct int
		} `json:"counts"`
		PromptVersion string `json:"prompt_version"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Cases != 2 || result.Counts["create"].Correct != 1 || result.Counts["attach"].Correct != 1 ||
		result.PromptVersion != prompt.Version {
		t.Fatalf("result = %s, %v", out.String(), err)
	}
	if !strings.Contains(hint.String(), "Evaluating 2 cases on claude-haiku-5-5") {
		t.Fatalf("hint = %s", hint.String())
	}
	var usage, automatic int
	if err := pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE automatic) FROM ai_usage WHERE workspace_id=$1 AND feature='intake'`, workspaceID).Scan(&usage, &automatic); err != nil {
		t.Fatal(err)
	}
	if usage != 2 || automatic != 0 {
		t.Fatalf("usage rows = %d, automatic %d", usage, automatic)
	}
	var recorded string
	if err := pool.QueryRow(ctx, `SELECT model||' '||prompt_version||' '||(counts->'attach'->>'correct') FROM intake_eval_runs WHERE workspace_id=$1`, workspaceID).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != "claude-haiku-5-5 "+prompt.Version+" 1" {
		t.Fatalf("recorded = %s", recorded)
	}
}

// evalCommand runs intake-eval over a dataset of the given cases, each answered by a create with this
// usage, and returns standard output, the notes on standard error and the error.
func (d intakeEvalDesk) evalCommand(t *testing.T, cases, answers int, extra ...string) (string, string, error) {
	t.Helper()
	usage := aiprovider.Usage{Reported: true, InputTokens: 900, OutputTokens: 40}
	raw := `{"action":"create","target":"","runner_up":"","runner_up_confidence":0,"command":"","subject":"Stock export fails","reply_kind":"substantive","ignore_reason":"","confidence":0.95,"reason":"new"}`
	for range answers {
		d.fake.Script(aiprovider.FakeReply{Response: aiprovider.Response{Text: raw, JSON: raw, Stop: aiprovider.StopDone, Model: "claude-haiku-5-5",
			Usage: usage, Hops: []aiprovider.Hop{{Model: "claude-haiku-5-5", Usage: usage}}}})
	}
	dataset := filepath.Join(t.TempDir(), "cases.jsonl")
	line := `{"place":"group","items":[{"role":"customer","sender":"Lan","text":"the stock export fails"}],"label":{"action":"create"}}` + "\n"
	if err := os.WriteFile(dataset, []byte(strings.Repeat(line, cases)), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, hint bytes.Buffer
	stderr = &hint
	t.Cleanup(func() { stderr = os.Stderr })
	args := append([]string{"intake-eval", "--workspace", d.workspaceID, "--channel", d.channel, "--scope", "group", "--dataset", dataset}, extra...)
	err := run(context.Background(), args, &out, d.databaseURL, "https://desk.example.com")
	return out.String(), hint.String(), err
}

// The cost comes from the prices the operator declared; without one it is null, never 0.
func TestIntakeEvalPrintsCostOnlyWithAPrice(t *testing.T) {
	for _, each := range []struct {
		name    string
		server  *ai.ServerProvider
		cost    string
		printed string
	}{
		{"a declared price", &ai.ServerProvider{Prices: map[string]ai.Price{"claude-haiku-5-5": {Input: 0.1, Output: 0.5}}}, `"cost_usd": 0.00022`, "cost $0.0002"},
		{"no price for the model", &ai.ServerProvider{Prices: map[string]ai.Price{"other": {Input: 1, Output: 1}}}, `"cost_usd": null`, "cost unknown"},
		{"no server provider", nil, `"cost_usd": null`, "cost unknown"},
	} {
		t.Run(each.name, func(t *testing.T) {
			out, hint, err := newIntakeEvalDesk(t, each.server).evalCommand(t, 2, 2)
			if err != nil {
				t.Fatalf("%v (%s)", err, hint)
			}
			for _, want := range []string{each.cost, `"input_tokens": 1800`, `"cache_hit_rate": 0,`, `"runs": 1`} {
				if !strings.Contains(out, want) {
					t.Errorf("output has no %s:\n%s", want, out)
				}
			}
			if !strings.Contains(hint, "Usage: calls 2, input 1800") || !strings.Contains(hint, each.printed) {
				t.Errorf("notes = %s", hint)
			}
		})
	}
}

// An OpenAI-compatible server that reports no cached tokens has an unknown cache, not an empty one.
func TestIntakeEvalLeavesAnOpenAICompatibleCacheUnknown(t *testing.T) {
	desk := newIntakeEvalDesk(t, nil)
	desk.fake.FakeKind = aiprovider.KindOpenAICompatible
	out, hint, err := desk.evalCommand(t, 1, 1)
	if err != nil {
		t.Fatalf("%v (%s)", err, hint)
	}
	for _, want := range []string{`"input_tokens": 900`, `"cache_write_tokens": null`, `"cache_read_tokens": null`, `"cache_hit_rate": null`} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %s:\n%s", want, out)
		}
	}
	if !strings.Contains(hint, "cache write unknown, cache read unknown") {
		t.Errorf("notes = %s", hint)
	}
}

// Repeating cases is for the cache report: recording it would count one case N times in the readiness.
func TestIntakeEvalRefusesToRecordRepeatedRuns(t *testing.T) {
	desk := newIntakeEvalDesk(t, nil)
	for _, args := range [][]string{{"--runs", "2", "--record"}, {"--runs", "0"}, {"--runs", "11"}} {
		if _, _, err := desk.evalCommand(t, 1, 0, args...); err == nil || !strings.Contains(err.Error(), "--runs") {
			t.Errorf("%v = %v", args, err)
		}
	}
	var calls, recorded int
	if err := desk.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM ai_usage WHERE workspace_id=$1 AND feature='intake'),
		(SELECT count(*) FROM intake_eval_runs WHERE workspace_id=$1)`, desk.workspaceID).Scan(&calls, &recorded); err != nil {
		t.Fatal(err)
	}
	if calls != 0 || recorded != 0 {
		t.Errorf("refused runs made %d calls and recorded %d", calls, recorded)
	}

	out, hint, err := desk.evalCommand(t, 1, 3, "--runs", "3")
	if err != nil {
		t.Fatalf("--runs 3: %v (%s)", err, hint)
	}
	if !strings.Contains(out, `"runs": 3`) || !strings.Contains(out, `"calls": 3`) || !strings.Contains(hint, "Evaluating 1 cases, 3 times each, on claude-haiku-5-5 (up to 6 calls") {
		t.Errorf("out = %s\nnotes = %s", out, hint)
	}
}
