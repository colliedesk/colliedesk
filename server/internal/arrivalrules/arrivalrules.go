// Package arrivalrules decides which arrival rule matches a customer's message that opens a new
// conversation (#103, docs/user/rules.md): the first enabled rule, in order, whose conditions match.
// It reads nothing and writes nothing; the store loads the rules and applies the one that matched.
package arrivalrules

import (
	"strings"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// MaxBody is how much of the message's text a body condition reads.
const MaxBody = 64 << 10

// Message is what conditions read of the message that opens a conversation.
type Message struct {
	// From is the sender's address; empty when the channel has none.
	From string
	// Recipients are the addresses it was sent to: the channel's support address, To and Cc. Only
	// email has them.
	Recipients []string
	Subject    string
	Body       string
}

// Prepared is a message read once for every rule: lowercased, its body cut to MaxBody, and how often
// each byte occurs in the body.
type Prepared struct {
	from, domain, subject, body string
	recipients                  []string
	bodyBytes                   [256]int32
}

// Prepare lowercases what conditions compare, once for every rule.
func Prepare(m Message) Prepared {
	body := m.Body
	if len(body) > MaxBody {
		// A rune cut in two at the end is dropped.
		body = strings.ToValidUTF8(body[:MaxBody], "")
	}
	p := Prepared{from: strings.ToLower(strings.TrimSpace(m.From)), subject: strings.ToLower(m.Subject), body: strings.ToLower(body)}
	if at := strings.LastIndexByte(p.from, '@'); at >= 0 {
		p.domain = p.from[at+1:]
	}
	for i := 0; i < len(p.body); i++ {
		p.bodyBytes[p.body[i]]++
	}
	for _, address := range m.Recipients {
		if address = strings.ToLower(strings.TrimSpace(address)); address != "" {
			p.recipients = append(p.recipients, address)
		}
	}
	return p
}

// Rule is what matching needs of a rule.
type Rule struct {
	Match      string
	Conditions []domain.ArrivalRuleCondition
}

// Matches says whether the rule's conditions match: all of them, or any with match "any". The cheap
// conditions are read first, so a rule that fails on its sender never scans the body.
func Matches(rule Rule, p Prepared) bool {
	any := rule.Match == "any"
	for _, pass := range []bool{false, true} {
		for _, condition := range rule.Conditions {
			if (condition.Field == domain.RuleFieldBody) != pass {
				continue
			}
			if matched := matches(condition, p); matched == any {
				return any
			}
		}
	}
	return !any
}

func matches(condition domain.ArrivalRuleCondition, p Prepared) bool {
	lower := strings.ToLower(condition.Value)
	value := strings.TrimSpace(lower)
	switch condition.Field {
	case domain.RuleFieldFrom:
		return p.from != "" && p.from == value
	case domain.RuleFieldFromDomain:
		value = strings.TrimPrefix(value, "@")
		return p.domain != "" && (p.domain == value || strings.HasSuffix(p.domain, "."+value))
	case domain.RuleFieldTo:
		for _, address := range p.recipients {
			if address == value {
				return true
			}
		}
		return false
	case domain.RuleFieldSubject:
		return strings.Contains(p.subject, value)
	case domain.RuleFieldBody:
		return p.bodyContains(lower)
	}
	return false
}

// bodyContains finds needle in the body from the needle's rarest byte in this body: a byte the body
// lacks answers at once, and a rare one is found with few checks. A search that keeps failing its
// checks hands the rest to strings.Contains, so a body made to defeat the rare byte still costs linear
// time. A hundred rules each reading a 64 KB body stay in the budget of docs/internals/performance.md.
func (p *Prepared) bodyContains(needle string) bool {
	if needle == "" {
		return true
	}
	rare := 0
	for i := 1; i < len(needle); i++ {
		if p.bodyBytes[needle[i]] < p.bodyBytes[needle[rare]] {
			rare = i
		}
	}
	if p.bodyBytes[needle[rare]] == 0 {
		return false
	}
	b, from, fails := needle[rare], rare, 0
	for from < len(p.body) {
		at := strings.IndexByte(p.body[from:], b)
		if at < 0 {
			return false
		}
		start := from + at - rare
		if start+len(needle) > len(p.body) {
			return false
		}
		if p.body[start:start+len(needle)] == needle {
			return true
		}
		if fails++; fails > 16+(start>>6) {
			return strings.Contains(p.body[start:], needle)
		}
		from += at + 1
	}
	return false
}

// First returns the index of the first rule that matches, or -1.
func First(rules []Rule, p Prepared) int {
	for i, rule := range rules {
		if Matches(rule, p) {
			return i
		}
	}
	return -1
}

var fields = map[string]bool{domain.RuleFieldFrom: true, domain.RuleFieldFromDomain: true, domain.RuleFieldTo: true,
	domain.RuleFieldSubject: true, domain.RuleFieldBody: true}

// CheckName returns the trimmed name, or the message that says how to fix it.
func CheckName(name string) (string, string) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > domain.MaxArrivalRuleName {
		return "", "Give the rule a name of 1 to 80 characters."
	}
	return name, ""
}

// CheckMatch says how to fix a match other than all or any.
func CheckMatch(match string) string {
	if match != "all" && match != "any" {
		return "match is all (every condition) or any (one is enough)."
	}
	return ""
}

// CheckConditions returns the conditions trimmed, with one message per bad field, keyed as
// conditions.<index>.field or conditions.<index>.value (from 0). An arrival rule takes 1 to 10; a rule
// after a wait (trigger time) 0 to 9 and no to; an empty trigger (a change that has not read the rule
// yet) checks only what both kinds allow and leaves the rest to the store.
func CheckConditions(conditions []domain.ArrivalRuleCondition, trigger string, problems map[string]string) []domain.ArrivalRuleCondition {
	switch {
	case trigger == domain.RuleTriggerArrival && (len(conditions) == 0 || len(conditions) > domain.MaxArrivalRuleConditions):
		problems["conditions"] = "A rule needs 1 to 10 conditions."
		return nil
	case trigger == domain.RuleTriggerTime && len(conditions) > domain.MaxTimeRuleConditions:
		problems["conditions"] = "A rule after a wait takes 0 to 9 conditions."
		return nil
	case len(conditions) > domain.MaxArrivalRuleConditions:
		problems["conditions"] = "A rule takes at most 10 conditions."
		return nil
	}
	out := make([]domain.ArrivalRuleCondition, len(conditions))
	for i, condition := range conditions {
		key := "conditions." + itoa(i)
		if !fields[condition.Field] {
			problems[key+".field"] = "field is from, from_domain, to, subject or body."
		} else if condition.Field == domain.RuleFieldTo && trigger == domain.RuleTriggerTime {
			problems[key+".field"] = ToOnTimeRule
		}
		value := condition.Value
		if condition.Field != domain.RuleFieldBody {
			value = strings.TrimSpace(value)
		}
		if condition.Field == domain.RuleFieldFromDomain {
			value = strings.TrimPrefix(value, "@")
		}
		if strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > domain.MaxArrivalRuleValue {
			problems[key+".value"] = "Give each condition a value of 1 to 200 characters."
		} else if (condition.Field == domain.RuleFieldFrom || condition.Field == domain.RuleFieldTo) && !strings.Contains(value, "@") {
			problems[key+".value"] = "An address looks like name@example.com; to match a whole domain use from_domain."
		} else if condition.Field == domain.RuleFieldFromDomain && (strings.Contains(value, "@") || !strings.Contains(value, ".")) {
			problems[key+".value"] = "A domain looks like example.com."
		}
		out[i] = domain.ArrivalRuleCondition{Field: condition.Field, Value: value}
	}
	return out
}

// ToOnTimeRule says why a rule after a wait cannot read the addresses a message was sent to.
const ToOnTimeRule = "Sent to reads the mail as it arrives; a rule after a wait cannot use it."

// CheckTimeShape says what a trigger, a wait and a match cannot be together, keyed by field.
func CheckTimeShape(trigger string, wait *domain.RuleWait, match string, problems map[string]string) {
	switch trigger {
	case domain.RuleTriggerArrival:
		if wait != nil {
			problems["wait"] = "Only a rule after a wait (trigger time) has a wait; leave it out, or add a rule with trigger time."
		}
	case domain.RuleTriggerTime:
		if wait == nil {
			problems["wait"] = "A rule after a wait needs wait {state, hours}: state waiting_on_team, pending or open_unassigned, hours 1 to 8760."
		} else {
			CheckWait(*wait, problems)
		}
		if match == "any" {
			problems["match"] = "A rule after a wait matches every condition; send match all or leave it out."
		}
	default:
		problems["trigger"] = "trigger is arrival (as a conversation opens) or time (after it waited)."
	}
}

// CheckWait says how to fix a wait's state or hours.
func CheckWait(wait domain.RuleWait, problems map[string]string) {
	switch wait.State {
	case domain.RuleWaitWaitingOnTeam, domain.RuleWaitPending, domain.RuleWaitOpenUnassigned:
	default:
		problems["wait.state"] = "state is waiting_on_team, pending or open_unassigned."
	}
	if wait.Hours < 1 || wait.Hours > domain.MaxRuleWaitHours {
		problems["wait.hours"] = "hours is a whole number from 1 to 8760 (a year)."
	}
}

// StoredConditions are the conditions a rule after a wait keeps: the waited condition first, so an
// older image never matches it (migration 20261206011114-time-rules), then the ones the API shows.
func StoredConditions(wait domain.RuleWait, conditions []domain.ArrivalRuleCondition) []domain.ArrivalRuleCondition {
	out := make([]domain.ArrivalRuleCondition, 0, len(conditions)+1)
	out = append(out, domain.ArrivalRuleCondition{Field: domain.RuleFieldWaited, Value: wait.State + ":" + itoa(wait.Hours)})
	return append(out, conditions...)
}

// ShownConditions are the stored conditions without the waited one.
func ShownConditions(conditions []domain.ArrivalRuleCondition) []domain.ArrivalRuleCondition {
	if len(conditions) > 0 && conditions[0].Field == domain.RuleFieldWaited {
		return conditions[1:]
	}
	return conditions
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
