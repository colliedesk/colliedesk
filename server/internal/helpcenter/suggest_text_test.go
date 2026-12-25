package helpcenter

import (
	"strings"
	"testing"
)

// Every language the help center speaks has the list's three words, and the counts keep their number.
func TestTheSearchListHasEveryWordInEveryLanguageTheHelpCenterHas(t *testing.T) {
	for locale := range uiTexts {
		text, ok := suggestTexts[locale]
		if !ok {
			t.Errorf("no suggestion words for %s", locale)
			continue
		}
		if text.One == "" || text.None == "" || strings.Count(text.N, "%d") != 1 || strings.Contains(text.One, "%") || strings.Contains(text.None, "%") {
			t.Errorf("%s: %+v", locale, text)
		}
	}
	for locale := range suggestTexts {
		if _, ok := uiTexts[locale]; !ok {
			t.Errorf("suggestion words for %s, which the help center does not have", locale)
		}
	}
	if got := suggestTextFor("fr-CA"); got != suggestTexts["fr"] {
		t.Errorf("fr-CA = %+v, want the French words", got)
	}
	if got := suggestTextFor("zh-TW"); got != suggestTexts["en"] {
		t.Errorf("zh-TW = %+v, want English", got)
	}
}

// The script's name holds its hash, so a new script is a new address, and a page's ETag changes with it.
func TestTheSearchScriptIsNamedByItsHashAndIsSmall(t *testing.T) {
	p := parsePages()
	if !strings.HasPrefix(p.scriptName, "suggest.") || !strings.HasSuffix(p.scriptName, ".js") || len(p.scriptName) != len("suggest.")+12+len(".js") {
		t.Fatalf("script name %q", p.scriptName)
	}
	if len(p.script) == 0 || len(p.script) > 4096 {
		t.Fatalf("script is %d bytes, want 1 to 4096", len(p.script))
	}
	var code []string
	for _, line := range strings.Split(string(p.script), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			code = append(code, line)
		}
	}
	for _, banned := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write", "setAttribute('style'", `setAttribute("style"`, ".style.", "cssText", "new Function"} {
		if strings.Contains(strings.Join(code, "\n"), banned) {
			t.Errorf("the script uses %s, which its policy forbids", banned)
		}
	}
}
