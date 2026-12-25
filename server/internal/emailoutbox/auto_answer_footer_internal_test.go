package emailoutbox

import (
	"context"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/netguard"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// The email of a reply AI sent says AI wrote it from the team's articles, in the help center's language,
// with one link per answer on its own line; without them it still says AI wrote it and how to reach a person.
func TestEveryReplyAISentSaysHowToReachAPersonEvenWithoutAFeedbackLink(t *testing.T) {
	item := store.Delivery{AutoReplied: true, WorkspaceName: "Acme", AutoAnswerLocale: "en", FeedbackURL: "https://app.example.com/f/abc"}
	footer := autoAnswerFooter(item)
	for _, line := range []string{"\n\n--\nThis reply was written by AI from Acme’s help articles.", "\nDid it answer your question?\n",
		"\nYes, it helped:\nhttps://app.example.com/f/abc?v=helped\n", "\nNo, I need a person:\nhttps://app.example.com/f/abc?v=didnt\n", "Or just reply to this email."} {
		if !strings.Contains(footer, line) {
			t.Fatalf("footer misses %q:\n%s", line, footer)
		}
	}
	item.AutoAnswerLocale, item.FeedbackURL = "de", ""
	if footer := autoAnswerFooter(item); !strings.Contains(footer, "Diese Antwort hat eine KI aus den Hilfeartikeln von Acme geschrieben.") || strings.Contains(footer, "/f/") ||
		!strings.Contains(footer, "eine Person antwortet Ihnen") {
		t.Fatalf("German footer without links = %q", footer)
	}
}

// A server with no public address (APP_ORIGIN left at its default http://localhost:8080, or a private
// one) writes no feedback link a customer could not open: the email keeps its line to reach a person.
func TestAServerWithoutAPublicAddressWritesNoFeedbackLink(t *testing.T) {
	for _, origin := range []string{"", "http://localhost:8080", "http://192.168.1.20:8080"} {
		w := &Worker{options: Options{AppOrigin: origin}}
		item := store.Delivery{AutoReplied: true, AutoDraftID: "d1", WorkspaceID: "w1"}
		w.withFeedback(context.Background(), &item)
		if item.FeedbackURL != "" {
			t.Fatalf("%q wrote the link %s", origin, item.FeedbackURL)
		}
	}
	w := &Worker{options: Options{AppOrigin: "http://10.0.0.5:8080", PrivateNetwork: true}}
	if !netguard.LinkableOrigin(w.options.AppOrigin, w.options.PrivateNetwork) {
		t.Fatal("a private network's address is not linkable")
	}
}
