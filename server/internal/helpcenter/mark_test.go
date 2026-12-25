package helpcenter

import (
	"encoding/json"
	"strings"
	"testing"
)

func joined(segments []Segment) (text, marked string) {
	for _, s := range segments {
		text += s.T
		if s.M {
			marked += "[" + s.T + "]"
		}
	}
	return text, marked
}

// markWords marks what the search matches, no more: a word that starts with a typed word, and for a
// title the typed text anywhere inside it (title ILIKE '%q%'); the pieces joined are the text.
func TestMarkWordsEscapesAndMarksPrefixes(t *testing.T) {
	cases := []struct {
		name, text, query string
		title             bool
		marked            string
	}{
		{"prefix in a title", "Getting started", "gett", true, "[Gett]"},
		{"inside a title word", "Getting started", "ett", true, "[ett]"},
		{"prefix is not inside an excerpt word", "Getting started", "ett", false, ""},
		{"case", "GETTING Started", "gEtt", false, "[GETT]"},
		{"every word", "Getting started with getting", "get sta", false, "[Get][sta][get]"},
		{"whole phrase in a title", "Getting started", "ing sta", true, "[ing sta]"},
		{"accent is not folded like SQL does not fold it", "Café menu", "cafe", false, ""},
		{"accent same", "Café menu", "caf", false, "[Caf]"},
		{"cjk in title", "登录系统说明", "登录", true, "[登录]"},
		{"cjk word start in excerpt", "登录系统说明", "登录", false, "[登录]"},
		{"hostile text is plain text", `<script>alert("x")</script> & "><img onerror=1>`, "script", true, "[script][script]"},
		{"empty query", "Getting started", "", true, ""},
		{"punctuation only", "Getting started", "!!", true, ""},
		{"regexp and like characters are plain", "100% sure (a|b)", "100%", true, "[100%]"},
	}
	for _, c := range cases {
		segments := markWords(c.text, c.query, c.title)
		text, marked := joined(segments)
		if text != c.text {
			t.Errorf("%s: pieces join to %q, want %q", c.name, text, c.text)
		}
		if marked != c.marked {
			t.Errorf("%s: marked %q, want %q", c.name, marked, c.marked)
		}
	}
}

func TestMarkWordsIsBounded(t *testing.T) {
	segments := markWords(strings.Repeat("a ", 500), "a", false)
	if len(segments) > maxSegments {
		t.Fatalf("%d segments, want at most %d", len(segments), maxSegments)
	}
	if text, _ := joined(segments); text != strings.Repeat("a ", 500) {
		t.Fatalf("a bounded text keeps all its text")
	}
}

func TestSegmentsAreJSONOfTextAndMark(t *testing.T) {
	out, _ := json.Marshal(markWords("Get it", "get", true))
	if string(out) != `[{"t":"Get","m":true},{"t":" it","m":false}]` {
		t.Fatalf("%s", out)
	}
}

// SearchPolicy is the page policy with one more script and a connection to the help center's own
// origin, nothing else.
func TestSearchPolicyDiffersFromThePagePolicyOnlyInScriptAndConnect(t *testing.T) {
	got := SearchPolicy("https://h.example/help/a/_/suggest.abc.js")
	want := strings.Replace(contentSecurityPolicy, "script-src 'none'", "script-src https://h.example/help/a/_/suggest.abc.js; connect-src 'self'; require-trusted-types-for 'script'", 1)
	if got != want {
		t.Fatalf("SearchPolicy =\n%s\nwant\n%s", got, want)
	}
	both := SearchPolicy("https://h.example/help/a/chat/chat.js", "https://h.example/help/a/_/suggest.abc.js")
	if !strings.Contains(both, "script-src https://h.example/help/a/chat/chat.js https://h.example/help/a/_/suggest.abc.js;") {
		t.Fatalf("two sources: %s", both)
	}
}
