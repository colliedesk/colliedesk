package arrivalrules_test

import (
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/arrivalrules"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

func cond(field, value string) domain.ArrivalRuleCondition {
	return domain.ArrivalRuleCondition{Field: field, Value: value}
}

func TestConditionsMatchIgnoringCase(t *testing.T) {
	message := arrivalrules.Prepare(arrivalrules.Message{From: " Kim@Mail.Acme.COM ", Recipients: []string{"Support@Desk.example", "sales@desk.example"},
		Subject: "Refund for ORDER 42", Body: "Hello,\nthe Kettle broke.  Thanks"})
	for _, c := range []struct {
		condition domain.ArrivalRuleCondition
		want      bool
	}{
		{cond("from", "kim@mail.acme.com"), true},
		{cond("from", "kim@acme.com"), false},
		{cond("from_domain", "acme.com"), true},
		{cond("from_domain", "@MAIL.acme.com"), true},
		{cond("from_domain", "cme.com"), false},
		{cond("to", "support@desk.example"), true},
		{cond("to", "SALES@desk.example"), true},
		{cond("to", "billing@desk.example"), false},
		{cond("subject", "order 42"), true},
		{cond("subject", "invoice"), false},
		{cond("body", "kettle broke.  thanks"), true},
		{cond("body", " kettle"), true},
		{cond("body", "kettle  broke"), false},
		{cond("unknown", "x"), false},
	} {
		if got := arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: []domain.ArrivalRuleCondition{c.condition}}, message); got != c.want {
			t.Errorf("%s %q = %v, want %v", c.condition.Field, c.condition.Value, got, c.want)
		}
	}
	empty := arrivalrules.Prepare(arrivalrules.Message{Subject: "x"})
	for _, field := range []string{"from", "from_domain", "to"} {
		if arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: []domain.ArrivalRuleCondition{cond(field, "a@b.c")}}, empty) {
			t.Errorf("%s matched a message without an address", field)
		}
	}
}

func TestAllAnyAndFirstMatch(t *testing.T) {
	message := arrivalrules.Prepare(arrivalrules.Message{From: "a@acme.com", Subject: "refund", Body: "kettle"})
	hit, miss := cond("subject", "refund"), cond("subject", "invoice")
	rules := []arrivalrules.Rule{
		{Match: "all", Conditions: []domain.ArrivalRuleCondition{hit, miss}},
		{Match: "any", Conditions: []domain.ArrivalRuleCondition{miss, cond("body", "kettle")}},
		{Match: "all", Conditions: []domain.ArrivalRuleCondition{hit}},
	}
	if got := arrivalrules.First(rules, message); got != 1 {
		t.Fatalf("first = %d, want 1", got)
	}
	if got := arrivalrules.First(rules[:1], message); got != -1 {
		t.Fatalf("first of a rule that fails = %d", got)
	}
	if arrivalrules.Matches(arrivalrules.Rule{Match: "any", Conditions: []domain.ArrivalRuleCondition{miss}}, message) {
		t.Fatal("any with no match matched")
	}
}

func TestTheBodyIsReadUpTo64KB(t *testing.T) {
	long := strings.Repeat("a", arrivalrules.MaxBody-1) + "é" + "needle"
	message := arrivalrules.Prepare(arrivalrules.Message{Body: long})
	if arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: []domain.ArrivalRuleCondition{cond("body", "needle")}}, message) {
		t.Fatal("a body condition read past 64 KB")
	}
	if !arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: []domain.ArrivalRuleCondition{cond("body", "aaa")}}, message) {
		t.Fatal("the start of a long body was not read")
	}
}

func TestConditionsAreCheckedFieldByField(t *testing.T) {
	problems := map[string]string{}
	out := arrivalrules.CheckConditions([]domain.ArrivalRuleCondition{cond("from", " A@B.com "), cond("from_domain", "@acme.com"), cond("to", "nobody"),
		cond("from_domain", "localhost"), cond("subject", " "), cond("sender", "x"), cond("body", strings.Repeat("x", 201)), cond("body", " keep spaces ")}, domain.RuleTriggerArrival, problems)
	if out[0].Value != "A@B.com" || out[1].Value != "acme.com" || out[7].Value != " keep spaces " {
		t.Fatalf("trimmed = %+v", out)
	}
	for _, key := range []string{"conditions.2.value", "conditions.3.value", "conditions.4.value", "conditions.5.field", "conditions.6.value"} {
		if problems[key] == "" {
			t.Errorf("no problem for %s: %v", key, problems)
		}
	}
	if len(problems) != 5 {
		t.Errorf("problems = %v", problems)
	}
	none := map[string]string{}
	if arrivalrules.CheckConditions(nil, domain.RuleTriggerArrival, none); none["conditions"] == "" {
		t.Error("no conditions passed")
	}
	if _, problem := arrivalrules.CheckName(strings.Repeat("é", 81)); problem == "" {
		t.Error("an 81-character name passed")
	}
	if name, problem := arrivalrules.CheckName("  Billing "); name != "Billing" || problem != "" {
		t.Errorf("name = %q %q", name, problem)
	}
	if arrivalrules.CheckMatch("most") == "" || arrivalrules.CheckMatch("any") != "" {
		t.Error("match check")
	}
}

// The body search from the needle's rarest byte finds exactly what strings.Contains finds, also on a
// body made to defeat it, where it hands over to strings.Contains.
func TestTheBodySearchAgreesWithContains(t *testing.T) {
	bodies := []string{
		"", "a", "the kettle broke", strings.Repeat("a", 5000) + "b", strings.Repeat("ab", 3000) + "abc",
		strings.Repeat("order 4521, ", 400) + "refund 99", strings.Repeat("x", arrivalrules.MaxBody+10) + "tail",
	}
	needles := []string{"a", "b", "ab", "aab", "abc", "bca", "kettle", "broke ", " the", strings.Repeat("a", 200), strings.Repeat("a", 199) + "b",
		"order 4521", "refund 99", "refund 98", "tail", "xxxx", "4521, order"}
	for _, body := range bodies {
		message := arrivalrules.Prepare(arrivalrules.Message{Body: body})
		cut := body
		if len(cut) > arrivalrules.MaxBody {
			cut = cut[:arrivalrules.MaxBody]
		}
		for _, needle := range needles {
			got := arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: []domain.ArrivalRuleCondition{cond("body", needle)}}, message)
			if want := strings.Contains(cut, needle); got != want {
				t.Errorf("body of %d bytes, needle %.20q: %v, want %v", len(body), needle, got, want)
			}
		}
	}
}

// A rule after a wait takes 0 to 9 conditions and no to; what it stores starts with a condition an
// older image never matches, so an older image never runs it (migration 20261206011114-time-rules).
func TestARuleAfterAWaitIsCheckedAndStoredSoAnOlderImageNeverRunsIt(t *testing.T) {
	none := map[string]string{}
	if out := arrivalrules.CheckConditions(nil, domain.RuleTriggerTime, none); len(none) != 0 || len(out) != 0 {
		t.Fatalf("no conditions on a rule after a wait: %v %v", out, none)
	}
	problems := map[string]string{}
	arrivalrules.CheckConditions([]domain.ArrivalRuleCondition{cond("subject", "x"), cond("to", "help@acme.example")}, domain.RuleTriggerTime, problems)
	if problems["conditions.1.field"] != arrivalrules.ToOnTimeRule || len(problems) != 1 {
		t.Fatalf("to on a rule after a wait: %v", problems)
	}
	ten := make([]domain.ArrivalRuleCondition, 10)
	for i := range ten {
		ten[i] = cond("subject", "x")
	}
	problems = map[string]string{}
	if arrivalrules.CheckConditions(ten, domain.RuleTriggerTime, problems); problems["conditions"] == "" {
		t.Fatal("ten conditions on a rule after a wait passed")
	}
	problems = map[string]string{}
	arrivalrules.CheckTimeShape(domain.RuleTriggerTime, &domain.RuleWait{State: "late", Hours: 8761}, "any", problems)
	for _, key := range []string{"wait.state", "wait.hours", "match"} {
		if problems[key] == "" {
			t.Errorf("no problem for %s: %v", key, problems)
		}
	}
	problems = map[string]string{}
	arrivalrules.CheckTimeShape(domain.RuleTriggerTime, nil, "all", problems)
	arrivalrules.CheckTimeShape(domain.RuleTriggerArrival, &domain.RuleWait{State: "pending", Hours: 1}, "any", map[string]string{"x": ""})
	if problems["wait"] == "" {
		t.Error("a rule after a wait without a wait passed")
	}

	wait := domain.RuleWait{State: domain.RuleWaitWaitingOnTeam, Hours: 24}
	stored := arrivalrules.StoredConditions(wait, []domain.ArrivalRuleCondition{cond("subject", "refund")})
	if stored[0].Field != domain.RuleFieldWaited || stored[0].Value != "waiting_on_team:24" || len(stored) != 2 {
		t.Fatalf("stored = %+v", stored)
	}
	if shown := arrivalrules.ShownConditions(stored); len(shown) != 1 || shown[0].Value != "refund" {
		t.Fatalf("shown = %+v", shown)
	}
	// What an older image does: every enabled rule is an arrival rule, matched with match all.
	for _, message := range []arrivalrules.Message{{Subject: "refund"}, {Subject: "waiting_on_team:24", Body: "waited", From: "a@b.c"}} {
		if arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: stored}, arrivalrules.Prepare(message)) {
			t.Fatalf("an older image would run a rule after a wait on %+v", message)
		}
		if arrivalrules.Matches(arrivalrules.Rule{Match: "all", Conditions: arrivalrules.StoredConditions(wait, nil)}, arrivalrules.Prepare(message)) {
			t.Fatalf("an older image would run a rule after a wait with no conditions on %+v", message)
		}
	}
}
