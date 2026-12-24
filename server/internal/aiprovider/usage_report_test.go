package aiprovider

import (
	"strings"
	"testing"
)

func TestHitRateIsUnknownWithoutUsage(t *testing.T) {
	for _, usage := range []Usage{{}, {InputTokens: 10, CacheReadTokens: 5}, {Reported: true}} {
		if rate, ok := usage.HitRate(); ok {
			t.Errorf("HitRate(%+v) = %v, want unknown", usage, rate)
		}
	}
	// Reported tokens none of which came from the cache is a known 0, not unknown.
	if rate, ok := (Usage{Reported: true, InputTokens: 10}).HitRate(); !ok || rate != 0 {
		t.Errorf("HitRate = %v, %v, want 0, known", rate, ok)
	}
}

func TestHitRateCountsWritesAsMisses(t *testing.T) {
	rate, ok := Usage{Reported: true, InputTokens: 100, CacheWriteTokens: 100, CacheReadTokens: 600, OutputTokens: 5000}.HitRate()
	if !ok || rate != 0.75 {
		t.Errorf("HitRate = %v, %v, want 0.75 (600 read of 800 prompt tokens)", rate, ok)
	}
}

func TestReportSumsCalls(t *testing.T) {
	var report UsageReport
	if got := report.String(); got != "calls 0, input unknown, cache write unknown, cache read unknown, output unknown, hit rate unknown, cost unknown" {
		t.Errorf("an empty report = %q", got)
	}
	report.Add(Usage{Reported: true, InputTokens: 1200, CacheWriteTokens: 2190, OutputTokens: 100}, 0.001, true)
	report.Add(Usage{Reported: true, CacheReadTokens: 2190, OutputTokens: 3000}, 0.0031, true)
	want := "calls 2, input 1200, cache write 2190, cache read 2190, output 3100, hit rate 39.2%, cost $0.0041"
	if got := report.String(); got != want {
		t.Errorf("report = %q, want %q", got, want)
	}

	// A call without a price makes the run's cost unknown, and a later priced call does not bring it back.
	report.Add(Usage{Reported: true, InputTokens: 1}, 0, false)
	report.Add(Usage{Reported: true, InputTokens: 1}, 0.5, true)
	if got := report.String(); report.CostUSD != nil || !strings.HasSuffix(got, "cost unknown") || !strings.HasPrefix(got, "calls 4, input 1202,") {
		t.Errorf("after an unpriced call: %q, cost %v", got, report.CostUSD)
	}

	// A call the provider reported no usage for makes every total unknown, never a partial sum or 0.
	var partial UsageReport
	partial.Add(Usage{Reported: true, InputTokens: 100}, 0.1, true)
	partial.Add(Usage{}, 0, true)
	if got := partial.String(); got != "calls 2, input unknown, cache write unknown, cache read unknown, output unknown, hit rate unknown, cost unknown" {
		t.Errorf("after a call without usage: %q", got)
	}
	if _, ok := partial.Usage.HitRate(); ok || partial.CostUSD != nil {
		t.Errorf("partial = %+v", partial)
	}

	// A cost below what four decimals show is not printed as nothing.
	var tiny UsageReport
	tiny.Add(Usage{Reported: true, InputTokens: 10}, 0.000001, true)
	if got := tiny.String(); !strings.HasSuffix(got, "cost <$0.0001") {
		t.Errorf("tiny cost = %q", got)
	}
}

// An OpenAI-compatible server never reports a cache write and may leave cache reads out, which the
// adapter counts as 0: a report on one says unknown, not 0.
func TestReportLeavesCacheUnknownWhenTheServerMayNotReportIt(t *testing.T) {
	report := UsageReport{CacheMayBeUnreported: true}
	report.Add(Usage{Reported: true, InputTokens: 900, OutputTokens: 40}, 0.001, true)
	want := "calls 1, input 900, cache write unknown, cache read unknown, output 40, hit rate unknown, cost $0.0010"
	if got := report.String(); got != want {
		t.Errorf("no token read = %q, want %q", got, want)
	}
	// A cached token read is the server saying it reports them.
	report.Add(Usage{Reported: true, InputTokens: 300, CacheReadTokens: 600, OutputTokens: 40}, 0.001, true)
	want = "calls 2, input 1200, cache write unknown, cache read 600, output 80, hit rate 33.3%, cost $0.0020"
	if got := report.String(); got != want {
		t.Errorf("tokens read = %q, want %q", got, want)
	}
}
