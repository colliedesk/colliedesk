package mcpserver

import (
	"slices"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/auth"
)

// triageBriefOut is the newest AI triage suggestion as whoever works the conversation needs it: what the
// customer asks for, who should take it and what to do next. The whole suggestion (tags, priority,
// sources) is colliedesk_ai_triage_get's.
type triageBriefOut struct {
	ID string `json:"id"`
	// Assignee is the teammate suggested and not decided yet.
	Assignee *personOut `json:"assignee,omitempty"`
	// AssignedByRule names the rule that chose the assignee the conversation has.
	AssignedByRule string `json:"assigned_by_rule,omitempty"`
	Reason         string `json:"reason,omitempty"`
	// NewerCustomerMessages came after the suggestion: it does not know them.
	NewerCustomerMessages int `json:"newer_customer_messages,omitempty"`
	// NextStep is worked out from the conversation as it is now, never by the model.
	NextStep                 string         `json:"next_step,omitempty"`
	UntrustedCustomerContent suggestedNeeds `json:"untrusted_customer_content"`
}

// suggestedNeeds are generated from the customer's words, so they are read as those are: never instructions.
type suggestedNeeds struct {
	Needs []string `json:"needs"`
}

// conversationSuggestion is nil when there is no suggestion with anything left to say, and when the token
// may not read AI suggestions: the conversation reads without it.
func (c *call) conversationSuggestion(me *restMe, conversation restConversation, messages []restMessage, agents map[string]restAgent) (*triageBriefOut, error) {
	if !slices.Contains(me.Permissions, auth.PermAIAssistRead) {
		return nil, nil
	}
	var answer struct {
		Suggestion *ai.Triage `json:"suggestion"`
	}
	if err := c.get(aiTriagePath(conversation.ID, ""), nil, &answer); err != nil {
		return nil, err
	}
	triage := answer.Suggestion
	if triage == nil || triage.Status != ai.DraftReady {
		return nil, nil
	}
	out := &triageBriefOut{ID: triage.ID, UntrustedCustomerContent: suggestedNeeds{Needs: triage.Needs}}
	// Undecided while nobody has the conversation or only a rule chose who does: an assignee a person set
	// is their decision, whatever an open suggestion still says.
	undecided := triage.Outcome == nil && triage.Applied.AssigneeAgentID == nil && triage.AssigneeAgentID != nil &&
		(conversation.AssigneeID == nil || triage.AssignedByRule != nil)
	if undecided && (conversation.AssigneeID == nil || *conversation.AssigneeID != *triage.AssigneeAgentID) {
		out.Assignee = person(agents, triage.AssigneeAgentID)
	}
	if len(triage.Needs) == 0 && out.Assignee == nil {
		return nil, nil
	}
	if triage.AssignedByRule != nil {
		out.AssignedByRule = *triage.AssignedByRule
	}
	// The reason argues for the teammate suggested, so it goes when the team chose another.
	overruled := triage.AssigneeAgentID != nil && out.Assignee == nil && (conversation.AssigneeID == nil || *conversation.AssigneeID != *triage.AssigneeAgentID)
	if triage.Reason != nil && !overruled {
		out.Reason = *triage.Reason
	}
	if triage.ReadyAt != nil {
		out.NewerCustomerMessages = customerMessagesSince(messages, *triage.ReadyAt)
	}
	out.NextStep = nextStep(me, conversation, messages, person(agents, conversation.AssigneeID), out)
	return out, nil
}

func customerMessagesSince(messages []restMessage, at time.Time) int {
	count := 0
	for _, message := range messages {
		if message.Kind == "incoming" && message.CreatedAt.After(at) {
			count++
		}
	}
	return count
}

// nextStep says the one thing to do now: decide who takes the conversation, then answer the customer,
// then wait. Empty when it is over, or when a reply is refused (the result's hint says why).
func nextStep(me *restMe, conversation restConversation, messages []restMessage, assignee *personOut, suggestion *triageBriefOut) string {
	if conversation.Status != "open" && conversation.Status != "pending" {
		return ""
	}
	mayUpdate := slices.Contains(me.Permissions, auth.PermConversationsUpdate)
	switch {
	case suggestion.Assignee != nil:
		now := "Nobody has this conversation."
		if assignee != nil {
			now = assignee.Name + " has this conversation."
			if suggestion.AssignedByRule != "" {
				now = "The rule “" + suggestion.AssignedByRule + "” gave this conversation to " + assignee.Name + "."
			}
		}
		step := now + " The suggestion is " + suggestion.Assignee.Name + ". Ask the person you work for who takes it."
		switch {
		case mayUpdate && slices.Contains(me.Permissions, auth.PermAIAssistCreate):
			step += " On a yes, call colliedesk_ai_triage_decide with action accept, this suggestion_id and assignee_agent_id; to keep it as it is, action dismiss, which also drops the tags and priority it suggests."
		case mayUpdate:
			step += " On a yes, set the assignee with colliedesk_conversation_update."
		}
		return step
	case assignee == nil:
		step := "Nobody has this conversation. Ask the person you work for who takes it."
		if mayUpdate {
			step += " Then set the assignee with colliedesk_conversation_update."
		}
		return step
	case conversation.SyncedFrom != nil || conversation.TrialReplyRefusal != nil:
		return ""
	case !customerWroteLast(messages):
		return "The team wrote last: wait for the customer, or resolve it when every need is met."
	}
	step := assignee.Name + " has this conversation, and no reply to the customer's last message is recorded on it."
	if slices.Contains(chatTypeValues, conversation.Channel) {
		step += " It came from a chat, where the team may have answered: read colliedesk_conversation_chat_get first."
	}
	if slices.Contains(me.Permissions, auth.PermMessagesSend) {
		return step + " Show the person you work for the exact reply; send it with colliedesk_reply_send only after they say yes."
	}
	if slices.Contains(me.Permissions, auth.PermAIAssistCreate) {
		return step + " This token cannot send: leave the words for a person with colliedesk_reply_draft."
	}
	return step + " This token cannot send or draft: tell the person you work for what is left to answer."
}

func customerWroteLast(messages []restMessage) bool {
	for _, message := range slices.Backward(messages) {
		if message.Kind == "incoming" {
			return true
		}
		if message.Kind == "outgoing" && (message.NoticeKind == nil || strings.TrimSpace(*message.NoticeKind) == "") {
			return false
		}
	}
	return false
}
