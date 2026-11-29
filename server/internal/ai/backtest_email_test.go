package ai

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// webMessages is the web app's file of the words that count a run: the report, the Results card and
// the import line say what the email says, from the same counts.
const webMessages = "../../../web/src/features/backtest/backtest-entry-messages.ts"

// TestTheEmailSaysTheSameCountsAsTheReport holds the email's sentences equal to the report's: the same
// reasons for a stop, the same head and tail for each way a run ends (one scored says "that one", none
// scored says no number), and a stopped run's subject counts what was scored, never what was reached.
func TestTheEmailSaysTheSameCountsAsTheReport(t *testing.T) {
	source, err := os.ReadFile(webMessages)
	if err != nil {
		t.Fatal(err)
	}
	web := string(source)
	// Every reason the email gives is the report's, word for word, and the report has no other.
	block := web[strings.Index(web, "export const stopReason"):]
	block = block[:strings.Index(block, "} as Record")]
	pairs := regexp.MustCompile(`(\w+): '([^']*)'`).FindAllStringSubmatch(block, -1)
	webReasons := map[string]string{}
	for _, pair := range pairs {
		webReasons[pair[1]] = pair[2]
	}
	if len(webReasons) != len(backtestStopReasons) {
		t.Fatalf("the report has %d reasons, the email %d", len(webReasons), len(backtestStopReasons))
	}
	for code, words := range backtestStopReasons {
		if webReasons[code] != words {
			t.Fatalf("reason %s: report %q, email %q", code, webReasons[code], words)
		}
	}
	if !strings.Contains(web, "?? 'the provider could not answer'") || backtestStopReason(nil) != "the provider could not answer" {
		t.Fatal("the fallback reason differs")
	}
	// The email names a cause as the report's "Why drafts missed" does.
	report, err := os.ReadFile("../../../web/src/features/backtest/backtest-messages.ts")
	if err != nil {
		t.Fatal(err)
	}
	for cause, words := range backtestCauseWords {
		if !strings.Contains(string(report), cause+": '"+words+"'") {
			t.Fatalf("the report names %s otherwise than the email's %q", cause, words)
		}
	}
	// The report's templates, as the email fills them.
	for _, template := range []string{"'Nothing was scored, so there are no scores yet.'", "`1 scored${could}. The numbers below count that one.`",
		"`${scored} scored${could}. The numbers below count those ${scored}.`", "`Cancelled${by} before it started.`", "'Nothing was replayed or scored.'",
		"`Stopped${by} at ${at}.`", "`Stopped at ${at}: ${stopReason(run.error_code ?? 'failed')}.`", "` by ${run.stopped_by.name}`",
		"`, ${failed} could not be`", "counts.drafted + counts.failed"} {
		if !strings.Contains(web, template) {
			t.Fatalf("the report's words lack %s: the email and the report drifted apart", template)
		}
	}
	started := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	code := func(c string) *string { return &c }
	for _, c := range []struct {
		name       string
		run        BacktestRun
		head, tail string
	}{
		{"stopped by a person, some failed", BacktestRun{State: TaskCancelled, StartedAt: &started, StoppedBy: &BacktestPerson{Name: "Ada"},
			Counts: BacktestCounts{Sampled: 200, Drafted: 40, Scored: 38, Failed: 2}}, "Stopped by Ada at 42 of 200.", "38 scored, 2 could not be. The numbers below count those 38."},
		{"one scored", BacktestRun{State: TaskCancelled, StartedAt: &started, Counts: BacktestCounts{Sampled: 10, Drafted: 1, Scored: 1}},
			"Stopped at 1 of 10.", "1 scored. The numbers below count that one."},
		{"none scored", BacktestRun{State: TaskCancelled, StartedAt: &started, Counts: BacktestCounts{Sampled: 10, Drafted: 1}},
			"Stopped at 1 of 10.", "Nothing was scored, so there are no scores yet."},
		{"cancelled before it started", BacktestRun{State: TaskCancelled, StoppedBy: &BacktestPerson{Name: "Ada"}, Counts: BacktestCounts{Sampled: 10}},
			"Cancelled by Ada before it started.", "Nothing was replayed or scored."},
		{"failed", BacktestRun{State: TaskFailed, StartedAt: &started, ErrorCode: code(CodeAllowanceReached), Counts: BacktestCounts{Sampled: 200, Drafted: 21, Scored: 20, Failed: 1}},
			"Stopped at 22 of 200: this month’s AI allowance is used up.", "20 scored, 1 could not be. The numbers below count those 20."},
	} {
		stop, ok := BacktestStopSentence(c.run)
		if !ok || stop.Head != c.head || stop.Tail != c.tail {
			t.Fatalf("%s: %+v, want %q %q", c.name, stop, c.head, c.tail)
		}
	}
	if _, ok := BacktestStopSentence(BacktestRun{State: BacktestFinished}); ok {
		t.Fatal("a finished run has a stop notice")
	}
	// The email: a stop with nothing scored has no numbers and no "0 of 0"; a finished run its share.
	zone, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	none := BacktestRun{ID: "run-1", State: TaskCancelled, StartedAt: &started, CreatedAt: started, Trigger: "manual", Draft: BacktestModel{Model: "m"},
		Counts: BacktestCounts{Sampled: 10, Drafted: 1}}
	subject, body := BacktestEmailText("Acme", none, "https://acme.example.com", zone)
	if subject != "AI backtest stopped: nothing was scored" || !strings.Contains(body, "Stopped at 1 of 10. Nothing was scored, so there are no scores yet.") ||
		strings.Contains(body, "0 of 0") || strings.Contains(body, "Drafts close") || !strings.Contains(body, "https://acme.example.com/results/backtest/run-1") {
		t.Fatalf("%s\n%s", subject, body)
	}
	finished := BacktestRun{ID: "run-2", State: BacktestFinished, StartedAt: &started, CreatedAt: started, Trigger: "import", Knowledge: BacktestAsOfReply,
		Draft: BacktestModel{Model: "claude-sonnet-5-5"}, Counts: BacktestCounts{Sampled: 3, Drafted: 3, Scored: 3}, Totals: BacktestTally{Close: 2, Off: 1},
		ByCause: []BacktestCause{{Cause: "needed_lookup", Count: 1}}}
	subject, body = BacktestEmailText("Acme", finished, "https://acme.example.com", zone)
	for _, want := range []string{"Drafts close to what your agents sent: 67% (2 of 3)", "Partly: 0% (0)   Off: 33% (1)",
		"Most common miss: Needed a lookup in another system (1)", "3 conversations replayed · claude-sonnet-5-5",
		"Run Nov 28, 2026, 16:00 (Asia/Ho_Chi_Minh), knowledge as it was before each reply.", "because you ran the import."} {
		if !strings.Contains(body, want) {
			t.Fatalf("finished email lacks %q:\n%s", want, body)
		}
	}
	if subject != "AI backtest ready: drafts close on 67% of tickets" {
		t.Fatalf("subject = %q", subject)
	}
	// A small cost reads as the report writes it, never $0.00 (usd in backtest-entry-messages.ts).
	if !strings.Contains(web, "micro > 0 && micro < 500 ? '<$0.001' : micro > 0 && micro < 10_000 ? `$${(micro / 1e6).toFixed(3)}` : `$${(micro / 1e6).toFixed(2)}`") {
		t.Fatal("the report's usd changed: write usdText the same way")
	}
	for micro, want := range map[int64]string{3300: "$0.003", 0: "$0.00", 10_000: "$0.01", 1_234_567: "$1.23", 31: "<$0.001", 499: "<$0.001", 500: "$0.001"} {
		if got := usdText(micro); got != want {
			t.Fatalf("usdText(%d) = %q, want %q", micro, got, want)
		}
	}
	cheap := finished
	cost := int64(6600)
	cheap.CostMicroUSD = &cost
	if _, body := BacktestEmailText("Acme", cheap, "https://acme.example.com", zone); !strings.Contains(body, "· cost $0.007") {
		t.Fatalf("a small cost:\n%s", body)
	}
	// A run that finished with every draft or grade failed has no share: never "0% (0 of 0)".
	nothing := BacktestRun{ID: "run-3", State: BacktestFinished, StartedAt: &started, CreatedAt: started, Trigger: "manual", Draft: BacktestModel{Model: "m"},
		Counts: BacktestCounts{Sampled: 22, Failed: 22}}
	subject, body = BacktestEmailText("Acme", nothing, "https://acme.example.com", zone)
	if subject != "AI backtest: no draft scored" || !strings.Contains(body, "no draft could be scored: 22 conversations could not be.") ||
		strings.Contains(body, "0 of 0") || strings.Contains(body, "0%") {
		t.Fatalf("%s\n%s", subject, body)
	}
}
