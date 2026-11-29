package satisfaction

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
)

// Every one of the help center's 15 languages has every line, the subject or the team's name where the
// sentence names it, and buttons short enough to stay one line on a phone.
func TestEveryLanguageAsksForARatingWithEveryLine(t *testing.T) {
	want := autoanswer.Languages()
	slices.Sort(want)
	var have []string
	for key := range texts {
		have = append(have, key)
	}
	slices.Sort(have)
	if !slices.Equal(have, want) {
		t.Fatalf("languages %v, want the help center's %v", have, want)
	}
	for _, key := range want {
		value := reflect.ValueOf(texts[key])
		for i := 0; i < value.NumField(); i++ {
			field, words := value.Type().Field(i).Name, value.Field(i).String()
			if strings.TrimSpace(words) == "" {
				t.Errorf("%s: %s is empty", key, field)
			}
			named := field == "Resolved" || field == "About" || field == "CanRead" || field == "TeamTitle"
			counted := field == "TooLong"
			if named != (strings.Count(words, "%s") == 1) || counted != (strings.Count(words, "%d") == 1) ||
				strings.Count(words, "%") != strings.Count(words, "%s")+strings.Count(words, "%d") {
				t.Errorf("%s: %s %q names the subject, team or length wrongly", key, field, words)
			}
		}
		text := texts[key]
		for _, button := range []string{text.Good, text.Bad, text.SendComment, text.SaveComment, text.EditComment, text.ChangeGood, text.ChangeBad, text.KeepGood, text.KeepBad} {
			if utf8.RuneCountInString(button) > 32 {
				t.Errorf("%s: button %q is over 32 characters", key, button)
			}
		}
	}
	if TextFor("fr-CA").Good != texts["fr"].Good || TextFor("xx").Good != "Good" {
		t.Fatal("TextFor")
	}
}
