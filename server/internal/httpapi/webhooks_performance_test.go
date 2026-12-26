package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

// What the webhook triggers cost a bulk status change of 50 conversations (the most one call can
// change): without a webhook next to nothing over a database without the triggers (what main has),
// and with 10 webhooks still inside the bulk budget. The runs interleave so that a slow moment of the
// host falls on every side alike (docs/internals/performance.md).
func TestWebhooksAddLittleToAChange(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	f := seedBulkFixture(t, api, service, 50)
	workspace := workspaceID(t, api, f.token)
	tap := eventTap{t: t, pool: pool, workspace: workspace}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	status := "resolved"
	run := func() time.Duration {
		t.Helper()
		if status == "resolved" {
			status = "open"
		} else {
			status = "resolved"
		}
		started := time.Now()
		code, body := f.patch(t, f.ids, map[string]any{"status": status})
		elapsed := time.Since(started)
		if code != http.StatusOK {
			t.Fatalf("status=%d body=%s", code, body)
		}
		return elapsed
	}
	// main has no webhook triggers at all; the triggers disabled are the same database without them.
	setup := map[string]func(){
		"main":       func() { exec(`ALTER TABLE conversations DISABLE TRIGGER webhook_conversation_changed`) },
		"0 webhooks": func() {},
		"1 webhook":  func() { tap.add("one", allWebhookEvents) },
		"10 webhooks": func() {
			for i := range 10 {
				tap.add(fmt.Sprintf("h%d", i), allWebhookEvents)
			}
		},
	}
	sides := []string{"main", "0 webhooks", "1 webhook", "10 webhooks"}
	samples := map[string][]time.Duration{}
	const rounds = 30
	run()
	for range rounds {
		for _, side := range sides {
			setup[side]()
			// Not timed: changing the table's triggers or rows replans the update's triggers.
			run()
			samples[side] = append(samples[side], run())
			exec(`ALTER TABLE conversations ENABLE TRIGGER webhook_conversation_changed`)
			exec(`DELETE FROM webhooks WHERE workspace_id=$1`, workspace)
		}
	}
	quantile := func(side string, q int) time.Duration {
		sorted := slices.Sorted(slices.Values(samples[side]))
		return sorted[(len(sorted)-1)*q/100]
	}
	for _, side := range sides {
		t.Logf("bulk status change of 50, %-11s p50 %6.1fms p95 %6.1fms best %6.1fms", side,
			ms(quantile(side, 50)), ms(quantile(side, 95)), ms(quantile(side, 0)))
	}
	// The best run of each side is what the change itself costs: on a shared machine the slower runs
	// differ by more than the 2 ms looked for, whichever side they are on.
	if extra := quantile("0 webhooks", 0) - quantile("main", 0); extra > 2*time.Millisecond {
		t.Errorf("without a webhook the fastest bulk change costs %s more, want at most 2ms", extra)
	}
	if got := quantile("10 webhooks", 0); got > bulkLatencyBudget {
		t.Errorf("with 10 webhooks the best of %d runs took %s, want at most %s", rounds, got, bulkLatencyBudget)
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
