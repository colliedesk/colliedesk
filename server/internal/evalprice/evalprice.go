// Package evalprice prices the Claude calls an eval makes, for the report it prints. Only _test.go
// files import it (TestOnlyTestsImportEvalPrices): the product has no price in its code, the operator
// declares them (ai.server.prices).
//
// Anthropic list prices in US dollars per million tokens, checked 2026-12-24:
// https://platform.claude.com/docs/en/about-claude/pricing
// https://platform.claude.com/docs/en/build-with-claude/prompt-caching
// A price left out of the table is unknown, never 0.
package evalprice

import "github.com/colliedesk/colliedesk/server/internal/aiprovider"

// price is what a million tokens cost: input, a five-minute cache write, a cache read, output.
type price struct{ input, write, read, output float64 }

var (
	opus       = price{input: 4, write: 5, read: 0.20, output: 20}
	sonnet     = price{input: 2, write: 2.50, read: 0.10, output: 10}
	haikuShort = price{input: 0.10, write: 0.125, read: 0.01, output: 0.50}
	haikuLong  = price{input: 0.50, write: 0.625, read: 0.05, output: 2.50}

	prices = map[string]price{
		"claude-opus-5-6": opus, "claude-opus-5-5": opus,
		"claude-sonnet-5-6": sonnet, "claude-sonnet-5-5": sonnet,
		"claude-haiku-5-5": haikuShort,
	}
)

// Claude Haiku 5.5 is priced by the prompt's length, cache reads and writes counted: a prompt over
// this many tokens pays haikuLong for the whole call.
const haikuLongPrompt = 100_000

// Cost is what one call of model cost in US dollars; false when the model has no listed price or the
// call reported no usage. Price calls one by one: the threshold is per call, never per run.
func Cost(model string, u aiprovider.Usage) (float64, bool) {
	p, ok := prices[model]
	if !ok || !u.Reported {
		return 0, false
	}
	if model == "claude-haiku-5-5" && u.InputTokens+u.CacheReadTokens+u.CacheWriteTokens > haikuLongPrompt {
		p = haikuLong
	}
	return (float64(u.InputTokens)*p.input + float64(u.CacheWriteTokens)*p.write + float64(u.CacheReadTokens)*p.read + float64(u.OutputTokens)*p.output) / 1e6, true
}

// HopsCost is Cost summed over an answer's hops, each at its own model's price; false when there is
// no hop or one of them has no cost.
func HopsCost(hops []aiprovider.Hop) (float64, bool) {
	total := 0.0
	for _, hop := range hops {
		cost, ok := Cost(hop.Model, hop.Usage)
		if !ok {
			return 0, false
		}
		total += cost
	}
	return total, len(hops) > 0
}
