package autoanswer

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// Every one of the help center's 15 languages has every line, with the team's name or the subject where the
// sentence names it, and buttons short enough to stay one line on a tablet (#281 Q14).
func TestEveryLanguageSaysAIWroteItAndHasEveryLine(t *testing.T) {
	want := []string{"en", "fr", "de", "es", "it", "pt", "pt-br", "nl", "ja", "zh-cn", "ko", "vi", "pl", "sv", "ru"}
	if len(texts) != len(want) {
		t.Fatalf("%d languages, want %d", len(texts), len(want))
	}
	for _, key := range want {
		text, ok := texts[key]
		if !ok {
			t.Fatalf("no words in %s", key)
		}
		value := reflect.ValueOf(text)
		for i := 0; i < value.NumField(); i++ {
			field, words := value.Type().Field(i).Name, value.Field(i).String()
			if strings.TrimSpace(words) == "" {
				t.Errorf("%s: %s is empty", key, field)
			}
			named := field == "Written" || field == "About" || field == "Passed" || field == "Already"
			if named != (strings.Count(words, "%s") == 1) || strings.Count(words, "%") != strings.Count(words, "%s") {
				t.Errorf("%s: %s %q names the team or subject wrongly", key, field, words)
			}
		}
		for _, button := range []string{text.Yes, text.No, text.StillNeed} {
			if utf8.RuneCountInString(button) > 32 {
				t.Errorf("%s: button %q is over 32 characters", key, button)
			}
		}
	}
	if KeyFor("fr-CA") != "fr" || KeyFor("pt-BR") != "pt-br" || KeyFor("xx") != "en" || KeyFor("") != "en" {
		t.Fatal("KeyFor")
	}
	if FromAcceptLanguage("de-DE,de;q=0.9,en;q=0.8") != "de" || FromAcceptLanguage("xx, en-GB;q=0.5") != "en" || FromAcceptLanguage("") != "en" {
		t.Fatal("FromAcceptLanguage")
	}
}
