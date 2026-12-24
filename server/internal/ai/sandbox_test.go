package ai_test

import (
	"context"
	"errors"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
)

// asSandbox turns workspace B into the sandbox of workspace A.
func (e *env) asSandbox(t *testing.T) workspace {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE workspaces SET sandbox_of=$2 WHERE id=$1`, e.b.id, e.a.id); err != nil {
		t.Fatal(err)
	}
	return e.b
}

// On Cloud the included AI is one allowance per team: its sandbox gets none. A key of its own works.
func TestOnCloudASandboxHasNoIncludedAI(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, func(config *ai.Config) { config.Server, config.PlanLimits = chatServer(), true })
	sandbox := e.asSandbox(t)

	if _, err := e.service.SetSlot(ctx, sandbox.id, e.actor(sandbox), ai.SlotDraft, ai.SlotInput{Source: ai.SourceServer, Enabled: true}); !errors.Is(err, ai.ErrSandboxServerAI) {
		t.Fatalf("choosing the included AI: %v", err)
	}
	// A row that names it all the same (copied or restored) runs nothing.
	if _, err := e.pool.Exec(ctx, `INSERT INTO ai_slots(workspace_id,slot,uses_server,model,effort,enabled,default_level,auto_parts,consented_by,consented_at,updated_by,updated_at)
		VALUES($1,'draft',true,'claude-haiku-5-5','low',true,'off','{}',$2,now(),$2,now())`, sandbox.id, sandbox.agentID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service.Resolve(ctx, sandbox.id, ai.SlotDraft); !errors.Is(err, ai.ErrFeatureOff) {
		t.Fatalf("resolve: %v", err)
	}
	// And no call reaches the server's provider by any other way.
	call := ai.Call{WorkspaceID: sandbox.id, Feature: ai.FeatureDraft, BilledTo: ai.BilledToServer, Kind: aiprovider.KindAnthropic, Label: "Colliedesk AI"}
	for _, feature := range []string{ai.FeatureDraft, ai.FeatureChat} {
		call.Feature = feature
		if _, err := e.service.Metered(ctx, call, e.fake, aiprovider.Request{Model: "claude-haiku-5-5", MaxOutput: 10}); !errors.Is(err, ai.ErrSandboxServerAI) {
			t.Fatalf("%s: %v", feature, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM ai_usage WHERE workspace_id=$1`, sandbox.id); n != 0 {
		t.Fatalf("usage rows = %d", n)
	}

	own := e.add(t, sandbox, "Own key")
	slot, err := e.service.SetSlot(ctx, sandbox.id, e.actor(sandbox), ai.SlotDraft, ai.SlotInput{Source: ai.SourceProvider, ProviderID: own.ID, Model: "claude-haiku-5-5", Enabled: true})
	if err != nil || !slot.Active {
		t.Fatalf("own key: %+v %v", slot, err)
	}
	if _, err := e.service.Resolve(ctx, sandbox.id, ai.SlotDraft); err != nil {
		t.Fatalf("resolve with own key: %v", err)
	}
	// A backtest that names the included AI, to draft or to grade, is refused before it starts.
	server := ai.BacktestModelInput{Source: ai.SourceServer, Model: "claude-haiku-5-5"}
	for name, input := range map[string]ai.BacktestInput{
		"drafts": {Drafts: []ai.BacktestModelInput{server}},
		"judge":  {Judge: &server},
	} {
		if _, err := e.service.EstimateBacktest(ctx, sandbox.id, input); !errors.Is(err, ai.ErrSandboxServerAI) {
			t.Errorf("backtest %s with the included AI: %v", name, err)
		}
	}
}

// Self-hosted, the server's provider is the operator's own: a sandbox uses it like any workspace.
func TestSelfHostedASandboxUsesTheServersAI(t *testing.T) {
	e := newEnv(t, func(config *ai.Config) { config.Server = chatServer() })
	sandbox := e.asSandbox(t)

	slot, err := e.service.SetSlot(context.Background(), sandbox.id, e.actor(sandbox), ai.SlotDraft, ai.SlotInput{Source: ai.SourceServer, Enabled: true})

	if err != nil || !slot.Active {
		t.Fatalf("server AI: %+v %v", slot, err)
	}
}
