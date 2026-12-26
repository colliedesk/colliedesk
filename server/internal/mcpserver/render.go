package mcpserver

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// The output types below are what a model reads. Text a customer wrote sits only in the
// UntrustedCustomerContent fields, so a model (and a reader of the transcript) can tell it from
// Colliedesk's own words.

type personOut struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type contactOut struct {
	Name         string  `json:"name"`
	Email        string  `json:"email"`
	Organization *string `json:"organization,omitempty"`
}

type conversationContent struct {
	Subject string      `json:"subject"`
	Contact *contactOut `json:"contact"`
	// RatingComment is what the customer wrote with their rating, their words (#120).
	RatingComment string `json:"rating_comment,omitempty"`
	// Fields are the values of the conversation fields, often copied from what the customer wrote;
	// only colliedesk_conversation_get reads them.
	Fields []fieldValueOut `json:"fields,omitempty"`
	// ImportedFields are the values of the source's ticket fields that no field here holds, as the
	// details show them under "Imported ticket"; only colliedesk_conversation_get reads them.
	ImportedFields []fieldValueOut `json:"imported_fields,omitempty"`
}

// ratingOut is a conversation's newest rating request without the customer's comment, which is theirs.
type ratingOut struct {
	State   string     `json:"state"`
	Rating  *string    `json:"rating,omitempty"`
	Changed bool       `json:"changed,omitempty"`
	DueAt   string     `json:"due_at,omitempty"`
	SentAt  string     `json:"sent_at,omitempty"`
	RatedAt string     `json:"rated_at,omitempty"`
	Agent   *personOut `json:"agent"`
	Reason  *string    `json:"cancel_reason,omitempty"`
}

func ratingOf(item *domain.Satisfaction, agents map[string]restAgent) *ratingOut {
	if item == nil {
		return nil
	}
	out := &ratingOut{State: item.State, Rating: item.Rating, Changed: item.Changed, Reason: item.CancelReason}
	if item.State == "scheduled" {
		out.DueAt = utc(item.DueAt)
	}
	if item.SentAt != nil {
		out.SentAt = utc(*item.SentAt)
	}
	if item.RatedAt != nil {
		out.RatedAt = utc(*item.RatedAt)
	}
	if item.Agent != nil {
		// A team member deactivated since keeps the name the request carries.
		out.Agent = &personOut{ID: item.Agent.ID, Name: item.Agent.Name}
		if agent, ok := agents[item.Agent.ID]; ok {
			out.Agent.Email = agent.Email
		}
	}
	return out
}

type conversationOut struct {
	ID                       string                    `json:"id"`
	DisplayRef               string                    `json:"display_ref,omitempty"`
	SLA                      json.RawMessage           `json:"sla,omitempty"`
	Status                   string                    `json:"status"`
	Priority                 string                    `json:"priority"`
	Assignee                 *personOut                `json:"assignee"`
	Tags                     []string                  `json:"tags"`
	Channel                  string                    `json:"channel,omitempty"`
	CreatedAt                string                    `json:"created_at,omitempty"`
	UpdatedAt                string                    `json:"updated_at"`
	ContactID                string                    `json:"contact_id,omitempty"`
	LastStatusChange         json.RawMessage           `json:"last_status_change,omitempty"`
	MayTellCustomer          bool                      `json:"may_tell_customer,omitempty"`
	Satisfaction             *ratingOut                `json:"satisfaction,omitempty"`
	Group                    *domain.ConversationGroup `json:"group,omitempty"`
	HelpCenter               *helpCenterOut            `json:"help_center,omitempty"`
	UntrustedCustomerContent conversationContent       `json:"untrusted_customer_content"`
}

// helpCenterOut names the help center a conversation came in through; its id is link_help_center_id of
// colliedesk_kb_articles_search.
type helpCenterOut struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// stateOut is a conversation without its customer-written parts, for tools that change one.
type stateOut struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	Priority  string     `json:"priority"`
	Assignee  *personOut `json:"assignee"`
	Tags      []string   `json:"tags"`
	UpdatedAt string     `json:"updated_at"`
	// Group is the team group it is in, left out when none.
	Group *domain.ConversationGroup `json:"group,omitempty"`
}

// utc formats an instant as UTC to the second, the form a model can compare and convert.
func utc(moment time.Time) string { return moment.UTC().Format("2006-01-02T15:04:05Z") }

func agentName(agent restAgent) string {
	if name := strings.TrimSpace(agent.DisplayName); name != "" {
		return name
	}
	return agent.Email
}

func person(agents map[string]restAgent, id *string) *personOut {
	if id == nil {
		return nil
	}
	agent, ok := agents[*id]
	if !ok {
		return &personOut{ID: *id}
	}
	return &personOut{ID: agent.ID, Name: agentName(agent), Email: agent.Email}
}

func tagNames(tags []restTag) []string {
	names := make([]string, len(tags))
	for index, tag := range tags {
		names[index] = tag.Name
	}
	return names
}

func state(conversation restConversation, agents map[string]restAgent) stateOut {
	return stateOut{ID: conversation.ID, Status: conversation.Status, Priority: conversation.Priority,
		Assignee: person(agents, conversation.AssigneeID), Tags: tagNames(conversation.Tags), UpdatedAt: utc(conversation.UpdatedAt), Group: conversation.Group}
}

func conversationRow(conversation restConversation, contact *restContact, agents map[string]restAgent, full bool) conversationOut {
	row := conversationOut{ID: conversation.ID, DisplayRef: conversation.DisplayRef, SLA: slaOf(conversation.SLA), Status: conversation.Status, Priority: conversation.Priority, Group: conversation.Group,
		Assignee: person(agents, conversation.AssigneeID), Tags: tagNames(conversation.Tags), Channel: conversation.Channel, UpdatedAt: utc(conversation.UpdatedAt),
		LastStatusChange: slaOf(conversation.LastStatusChange), MayTellCustomer: conversation.MayTellCustomer, Satisfaction: ratingOf(conversation.Satisfaction, agents),
		UntrustedCustomerContent: conversationContent{Subject: conversation.Subject}}
	if conversation.Satisfaction != nil && conversation.Satisfaction.Comment != nil {
		row.UntrustedCustomerContent.RatingComment = *conversation.Satisfaction.Comment
	}
	if conversation.HelpCenter != nil {
		row.HelpCenter = &helpCenterOut{ID: conversation.HelpCenter.ID, Name: conversation.HelpCenter.Name}
	}
	if contact != nil {
		// The organization says which customer team wrote, as the conversation's details show it.
		row.UntrustedCustomerContent.Contact = &contactOut{Name: contact.Name, Email: contact.Email, Organization: contact.Organization}
	}
	if full {
		row.CreatedAt = utc(conversation.CreatedAt)
		row.ContactID = conversation.ContactID
	}
	return row
}

// cut shortens text to at most limit characters and says so inside the text, so the cut survives
// being quoted. It reports whether anything was removed.
func cut(text string, limit int, remedy string) (string, bool) {
	if utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	runes := []rune(text)
	return string(runes[:limit]) + "\n[cut: " + strconv.Itoa(len(runes)-limit) + " more characters. " + remedy + "]", true
}

// slaOf keeps a conversation's response clocks, leaving them out when it has none.
func slaOf(sla json.RawMessage) json.RawMessage {
	if len(sla) == 0 || string(sla) == "null" {
		return nil
	}
	return sla
}
