package ai

import "testing"

// Any address other than the contact's refuses a call, however it is written around.
func TestNamesAnotherEmail(t *testing.T) {
	const own = "jane@customer.example"
	for text, want := range map[string]bool{
		"": false, "A-1001": false, "@jane on the forum": false, "2 seats @ 10": false,
		own: false, "JANE@Customer.Example": false, "for " + own + ".": false, own + "*": false, own + "!": false,
		"<" + own + ">": false, `"` + own + `"`: false, "'" + own + "'": false, "email:" + own: false, own + "," + own: false,
		"victim@else.example": true, `"victim"@customer.example`: true, "victim(x)@customer.example": true,
		"victim @customer.example": true, "victim@ customer.example": true, "victim%40customer.example": true,
		"victimjane@customer.example": true, "o'jane@customer.example": true, "a&jane@customer.example": true,
		"victim.jane@customer.example": true, own + ".evil.example": true, own + "-x.example": true,
		own + " and victim@else.example": true, "jürgen@exämple.example": true, "victim@" + own: true,
	} {
		if got := namesAnotherEmail(map[string]any{"q": []any{text}}, own); got != want {
			t.Errorf("namesAnotherEmail(%q) = %v", text, got)
		}
	}
	if namesAnotherEmail("o'brien@customer.example", "o'brien@customer.example") || !namesAnotherEmail("brien@customer.example", "o'brien@customer.example") {
		t.Error("an address with a quote in it")
	}
}

// A draft may repeat the contact's proven address; an address that only ends or starts with it is
// still one the conversation does not hold.
func TestDraftWarningsKnowTheContactsWholeAddressOnly(t *testing.T) {
	const jane = "jane@customer.example"
	for _, c := range []struct {
		own, written string
		warned       bool
	}{
		{jane, jane, false}, {jane, "JANE@Customer.Example.", false}, {jane, "<" + jane + ">", false},
		{"o'brien@customer.example", "o'brien@customer.example", false}, {"a&b@customer.example", "a&b@customer.example", false},
		{jane, "o'" + jane, true}, {jane, "a&" + jane, true}, {jane, "é" + jane, true}, {jane, "x" + jane, true},
		{jane, jane + ".рф", true}, {jane, jane + ".evil.com", true},
		{jane, jane + " or billing@vendor.example", true}, {"", jane, true},
	} {
		got := false
		for _, warning := range draftWarnings("We wrote to "+c.written+" today.", draftContext{provenEmail: c.own}) {
			got = got || warning.Kind == "email"
		}
		if got != c.warned {
			t.Errorf("contact %q, draft %q: warned = %v", c.own, c.written, got)
		}
	}
}
