package aiprovider

import "fmt"

// HitRate is the share of the prompt's tokens read from the cache, read / (input + read + write). It
// is unknown (false) when the provider reported no usage or the prompt counts no token.
func (u Usage) HitRate() (float64, bool) {
	prompt := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	if !u.Reported || prompt <= 0 {
		return 0, false
	}
	return float64(u.CacheReadTokens) / float64(prompt), true
}

// UsageReport is what the calls of one run used and cost: an eval's last line. A call that reported no
// usage leaves every total unknown (Usage.Reported false), and one without a price leaves the cost
// unknown (CostUSD nil): a partial sum is never shown as the run's, and unknown is never 0.
type UsageReport struct {
	Calls   int
	Usage   Usage
	CostUSD *float64
	// CacheMayBeUnreported is set for a server that may leave its cache figures out (OpenAI-compatible):
	// the adapter never reads a cache write and counts a missing cache read as 0, so writes are unknown,
	// and reads and the hit rate are unknown until a call reports a cached token.
	CacheMayBeUnreported bool

	unreported, unpriced bool
}

// CacheWrite is the run's cache-write tokens; false when unknown.
func (r UsageReport) CacheWrite() (int64, bool) {
	return r.Usage.CacheWriteTokens, r.Usage.Reported && !r.CacheMayBeUnreported
}

// CacheRead is the run's cache-read tokens; false when unknown.
func (r UsageReport) CacheRead() (int64, bool) {
	return r.Usage.CacheReadTokens, r.Usage.Reported && (!r.CacheMayBeUnreported || r.Usage.CacheReadTokens > 0)
}

// HitRate is the run's share of prompt tokens read from the cache; false when unknown.
func (r UsageReport) HitRate() (float64, bool) {
	if _, ok := r.CacheRead(); !ok {
		return 0, false
	}
	return r.Usage.HitRate()
}

// Add counts one call: what it used and, when known is true, what it cost in US dollars.
func (r *UsageReport) Add(u Usage, cost float64, known bool) {
	r.Calls++
	r.unreported = r.unreported || !u.Reported
	r.unpriced = r.unpriced || !known || !u.Reported
	r.Usage = r.Usage.Add(u)
	r.Usage.Reported = !r.unreported
	if r.unpriced {
		r.CostUSD = nil
		return
	}
	total := cost
	if r.CostUSD != nil {
		total += *r.CostUSD
	}
	r.CostUSD = &total
}

// String is the report's one line.
func (r UsageReport) String() string { return fmt.Sprintf("calls %d, %s", r.Calls, r.Totals()) }

// Totals is the line without the count of calls: tokens, hit rate and cost.
func (r UsageReport) Totals() string {
	count := func(n int64, known bool) string {
		if !known {
			return "unknown"
		}
		return fmt.Sprint(n)
	}
	rate := "unknown"
	if hit, ok := r.HitRate(); ok {
		rate = fmt.Sprintf("%.1f%%", 100*hit)
	}
	write, writeKnown := r.CacheWrite()
	read, readKnown := r.CacheRead()
	return fmt.Sprintf("input %s, cache write %s, cache read %s, output %s, hit rate %s, cost %s", count(r.Usage.InputTokens, r.Usage.Reported),
		count(write, writeKnown), count(read, readKnown), count(r.Usage.OutputTokens, r.Usage.Reported), rate, FormatCost(r.CostUSD))
}

// FormatCost is a cost in US dollars as a report prints it: "unknown" for nil, and never "$0.0000" for
// a cost that is not zero.
func FormatCost(cost *float64) string {
	switch {
	case cost == nil:
		return "unknown"
	case *cost > 0 && *cost < 0.0001:
		return "<$0.0001"
	}
	return fmt.Sprintf("$%.4f", *cost)
}
