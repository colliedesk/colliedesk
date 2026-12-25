package channeltest_test

import (
	"context"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channeltest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/intake"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

func urgent() *string { value := "urgent"; return &value }

// A batch collected before it opens is read whole: the rule sees the text of every message and wins
// over the command's priority, which the channel applied first.
func TestAnArrivalRuleReadsACollectedBatchAndWinsOverItsCommand(t *testing.T) {
	d := newLoopDesk(t, channeltest.NewLoopback("loopback", channels.Async))
	if _, err := d.store.CreateArrivalRule(context.Background(), d.workspaceID, d.agentID, store.ArrivalRuleInput{Name: "Greeting", Enabled: true, Match: "all",
		Conditions: []domain.ArrivalRuleCondition{{Field: domain.RuleFieldBody, Value: "HI"}, {Field: domain.RuleFieldFrom, Value: "u1@customer.example"}},
		Actions:    store.ArrivalRuleActionsInput{Priority: urgent()}}); err != nil {
		t.Fatal(err)
	}
	d.send(t, channeltest.LoopbackEvent{ID: "c1", From: "u1", Email: "u1@customer.example", Text: "my invoice is wrong", Collect: true, Intent: "command:bug"},
		channeltest.LoopbackEvent{ID: "c2", From: "u1", Email: "u1@customer.example", Text: "Hi", Collect: true})
	*d.clock = d.clock.Add(11 * time.Second)
	if _, err := d.pipeline.ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := d.one(t, `SELECT c.priority||':'||r.rule_name FROM conversations c JOIN conversation_rule_runs r ON r.workspace_id=c.workspace_id AND r.conversation_id=c.id
		WHERE c.workspace_id=$1`); got != "urgent:Greeting" {
		t.Fatalf("collected batch = %s", got)
	}
}

// A card taken back to the queue and opened as a new request is a customer's message opening a
// conversation: the rules run on it as well.
func TestAnArrivalRuleRunsOnATakenBackCardOpenedAsANewRequest(t *testing.T) {
	d := newLoopDesk(t, intakeLoop())
	ctx := context.Background()
	d.send(t, channeltest.LoopbackEvent{ID: "a-1", From: "a", Group: "g1", Text: "the stock export fails"})
	d.flush(t)
	message := d.one(t, `SELECT id::text FROM messages WHERE workspace_id=$1 AND kind='incoming'`)
	source := d.one(t, `SELECT conversation_id::text FROM messages WHERE workspace_id=$1 AND id=$2::uuid`, message)
	if _, err := d.store.CreateArrivalRule(ctx, d.workspaceID, d.agentID, store.ArrivalRuleInput{Name: "Exports", Enabled: true, Match: "all",
		Conditions: []domain.ArrivalRuleCondition{{Field: domain.RuleFieldBody, Value: "export"}}, Actions: store.ArrivalRuleActionsInput{Priority: urgent()}}); err != nil {
		t.Fatal(err)
	}
	back, err := d.store.MoveMessages(ctx, d.workspaceID, source, store.MoveInput{MessageIDs: []string{message}, To: store.MoveTarget{Queue: true}}, store.Actor{AgentID: d.agentID}, *d.clock)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := d.intake().Decide(ctx, d.workspaceID, *back.Move.GatheringID, intake.Decision{Action: intake.Create}, store.DecidedByAgent, store.ChannelActor{AgentID: d.agentID})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.one(t, `SELECT c.priority||':'||r.rule_name FROM conversations c JOIN conversation_rule_runs r ON r.workspace_id=c.workspace_id AND r.conversation_id=c.id
		WHERE c.workspace_id=$1 AND c.id=$2::uuid`, opened.ConversationID); got != "urgent:Exports" {
		t.Fatalf("new request = %s", got)
	}
	// The conversation it left was not ruled again: a move by a person runs no rule.
	if got := d.one(t, `SELECT count(*)::text FROM conversation_rule_runs WHERE workspace_id=$1 AND conversation_id=$2::uuid`, source); got != "0" {
		t.Fatalf("runs on the source = %s", got)
	}
}

// A card taken back to the queue and added to a conversation that exists is no new conversation: no
// rule runs on it, and the conversation keeps its priority.
func TestNoArrivalRuleRunsWhenATakenBackCardJoinsAConversation(t *testing.T) {
	d := newLoopDesk(t, intakeLoop())
	ctx := context.Background()
	d.send(t, channeltest.LoopbackEvent{ID: "a-1", From: "a", Group: "g1", Text: "the stock export fails"})
	d.flush(t)
	message := d.one(t, `SELECT id::text FROM messages WHERE workspace_id=$1 AND kind='incoming'`)
	source := d.one(t, `SELECT conversation_id::text FROM messages WHERE workspace_id=$1 AND id=$2::uuid`, message)
	if _, err := d.store.CreateArrivalRule(ctx, d.workspaceID, d.agentID, store.ArrivalRuleInput{Name: "Exports", Enabled: true, Match: "all",
		Conditions: []domain.ArrivalRuleCondition{{Field: domain.RuleFieldBody, Value: "export"}}, Actions: store.ArrivalRuleActionsInput{Priority: urgent()}}); err != nil {
		t.Fatal(err)
	}
	back, err := d.store.MoveMessages(ctx, d.workspaceID, source, store.MoveInput{MessageIDs: []string{message}, To: store.MoveTarget{Queue: true}}, store.Actor{AgentID: d.agentID}, *d.clock)
	if err != nil {
		t.Fatal(err)
	}
	// The customer writes again in the same place: a conversation of its own, which the rule does not match.
	d.send(t, channeltest.LoopbackEvent{ID: "a-2", From: "a", Group: "g1", Text: "any news?"})
	d.flush(t)
	target := d.one(t, `SELECT conversation_id::text FROM messages WHERE workspace_id=$1 AND body='any news?'`)
	if _, err := d.intake().Decide(ctx, d.workspaceID, *back.Move.GatheringID, intake.Decision{Action: intake.Attach, ConversationID: target}, store.DecidedByAgent,
		store.ChannelActor{AgentID: d.agentID}); err != nil {
		t.Fatal(err)
	}
	if got := d.one(t, `SELECT priority||'/'||(SELECT count(*) FROM conversation_rule_runs r WHERE r.workspace_id=c.workspace_id)::text FROM conversations c
		WHERE c.workspace_id=$1 AND c.id=$2::uuid`, target); got != "normal/0" {
		t.Fatalf("the conversation the card joined = %s", got)
	}
}
