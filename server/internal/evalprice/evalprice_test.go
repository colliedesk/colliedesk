package evalprice_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/evalprice"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func usage(input, write, read, output int64) aiprovider.Usage {
	return aiprovider.Usage{Reported: true, InputTokens: input, CacheWriteTokens: write, CacheReadTokens: read, OutputTokens: output}
}

// Each of the four token counts is priced at its own list price, per million.
func TestCostPricesEveryKindOfToken(t *testing.T) {
	want := map[string]float64{
		"claude-opus-5-6":   4 + 5 + 0.20 + 20,
		"claude-opus-5-5":   4 + 5 + 0.20 + 20,
		"claude-sonnet-5-6": 2 + 2.50 + 0.10 + 10,
		"claude-sonnet-5-5": 2 + 2.50 + 0.10 + 10,
	}
	for model, million := range want {
		got, ok := evalprice.Cost(model, usage(1_000_000, 1_000_000, 1_000_000, 1_000_000))
		if !ok || !near(got, million) {
			t.Errorf("%s = %v, %v, want %v", model, got, ok, million)
		}
	}
}

// Haiku 5.5 bills a prompt over 100,000 tokens, cache reads and writes counted, at higher prices,
// output included.
func TestHaikuCostsMoreOverAHundredThousandTokens(t *testing.T) {
	got, ok := evalprice.Cost("claude-haiku-5-5", usage(10_000, 0, 90_000, 1000))
	if want := (10_000*0.10 + 90_000*0.01 + 1000*0.50) / 1e6; !ok || !near(got, want) {
		t.Errorf("a prompt of exactly 100,000 tokens = %v, %v, want %v", got, ok, want)
	}
	got, ok = evalprice.Cost("claude-haiku-5-5", usage(10_000, 1, 90_000, 1000))
	if want := (10_000*0.50 + 1*0.625 + 90_000*0.05 + 1000*2.50) / 1e6; !ok || !near(got, want) {
		t.Errorf("a prompt of 100,001 tokens = %v, %v, want %v", got, ok, want)
	}
}

func TestAnUnknownModelHasNoCost(t *testing.T) {
	if got, ok := evalprice.Cost("claude-opus-4-8", usage(10, 0, 0, 10)); ok || got != 0 {
		t.Errorf("an unlisted model = %v, %v", got, ok)
	}
	if got, ok := evalprice.Cost("claude-haiku-5-5", aiprovider.Usage{}); ok || got != 0 {
		t.Errorf("a call that reported no usage = %v, %v", got, ok)
	}
}

// An answer's hops are each priced at their own model and prompt length; one unknown leaves the sum unknown.
func TestHopsCostAddsEachModelAtItsOwnPrice(t *testing.T) {
	hops := []aiprovider.Hop{
		{Model: "claude-haiku-5-5", Usage: usage(60_000, 0, 0, 0)},
		{Model: "claude-haiku-5-5", Usage: usage(60_000, 0, 0, 0)},
		{Model: "claude-sonnet-5-5", Usage: usage(0, 0, 0, 1000)},
	}
	got, ok := evalprice.HopsCost(hops)
	if want := (120_000*0.10 + 1000*10) / 1e6; !ok || !near(got, want) {
		t.Errorf("hops = %v, %v, want %v (each prompt under the threshold)", got, ok, want)
	}
	if got, ok := evalprice.HopsCost(append(hops, aiprovider.Hop{Model: "other", Usage: usage(1, 0, 0, 0)})); ok || got != 0 {
		t.Errorf("an unknown hop = %v, %v", got, ok)
	}
	if got, ok := evalprice.HopsCost(nil); ok || got != 0 {
		t.Errorf("no hops = %v, %v", got, ok)
	}
}

// These are list prices for the evals only: the product has no price in its code (ai/prices.go).
func TestOnlyTestsImportEvalPrices(t *testing.T) {
	root := filepath.Join("..", "..")
	const self = "github.com/colliedesk/colliedesk/server/internal/evalprice"
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			if strings.Trim(spec.Path.Value, `"`) == self {
				t.Errorf("%s imports evalprice: only _test.go files may", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
