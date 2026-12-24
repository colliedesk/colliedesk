package results

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func reportPool(t *testing.T) (*pgxpool.Pool, *database.DB) {
	t.Helper()
	return reportPoolWith(t, nil)
}

func reportPoolWith(t *testing.T, configure func(*pgxpool.Config)) (*pgxpool.Pool, *database.DB) {
	t.Helper()
	pool := databasetest.PoolWith(t, configure)
	if err := database.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return pool, database.New(pool)
}

func refreshOnce(t *testing.T, db *database.DB, workspace string) bool {
	t.Helper()
	var more bool
	if err := db.InWorkspace(context.Background(), workspace, func(tx pgx.Tx) error {
		var err error
		more, err = RefreshReport(context.Background(), tx, workspace)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return more
}

func readReportTotal(t *testing.T, db *database.DB, workspace string, now time.Time) Report {
	t.Helper()
	var report Report
	if err := db.InWorkspace(context.Background(), workspace, func(tx pgx.Tx) error {
		setting, err := ReadReportSetting(context.Background(), tx, workspace)
		if err != nil {
			return err
		}
		period, err := ParseReportPeriod(now, Location(setting.Timezone), "", "")
		if err != nil {
			return err
		}
		report, err = ReadReport(context.Background(), tx, workspace, setting, period, ReportWhole, 0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return report
}

// recent is days before the real now (ago is before the fixed moment the results tests measure at),
// for what the report reads: its period ends today.
func recent(days float64) time.Time { return time.Now().UTC().Add(-time.Duration(days * float64(Day))) }

func describe(value *int64) string {
	if value == nil {
		return "null"
	}
	return fmt.Sprint(*value)
}

// The report's median and p90, taken in SQL, are the results page's (median, p90 in Go) for every sample
// size around MinSample and both parities, on durations with fractions of a second: whole seconds first,
// then the mean of the two middle values (rounded down) and the nearest-rank 90th percentile.
func TestReportMedianAndP90MatchTheResultsPage(t *testing.T) {
	pool, db := reportPool(t)
	now := time.Now().UTC()
	for _, n := range []int{4, 5, 6, 7, 10, 11} {
		f := newFixture(t, pool, fmt.Sprintf("parity-%d", n))
		var replies, resolves []int64
		for index := range n {
			created := now.Add(-time.Duration(index+5) * time.Hour)
			reply := time.Duration(index*index*37+11)*time.Second + time.Duration(index*123457)*time.Microsecond
			resolve := time.Duration((n-index)*1000+7)*time.Second + 999*time.Millisecond
			id := f.conversation("email", created, nil, in(0), out(reply))
			f.exec(`INSERT INTO conversation_status_changes(workspace_id,conversation_id,from_status,to_status,changed_at) VALUES($1,$2,'open','resolved',$3)`,
				f.workspace, id, created.Add(resolve))
			f.exec(`UPDATE conversations SET status='resolved' WHERE id=$1`, id)
			replies = append(replies, int64(reply/time.Second))
			resolves = append(resolves, int64(resolve/time.Second))
		}
		f.exec(`INSERT INTO results_state(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, f.workspace)
		// The UPDATE above recorded a status change of its own (now); drop it so each resolve is the one given.
		f.exec(`DELETE FROM conversation_status_changes WHERE workspace_id=$1 AND changed_at>$2`, f.workspace, now.Add(-time.Minute))
		refreshOnce(t, db, f.workspace)
		total := readReportTotal(t, db, f.workspace, now).Total
		for name, pair := range map[string][2]*int64{
			"first response median": {total.FirstResponse.MedianSeconds, median(replies)},
			"first response p90":    {total.FirstResponse.P90Seconds, p90(replies)},
			"resolution median":     {total.Resolution.MedianSeconds, median(resolves)},
			"resolution p90":        {total.Resolution.P90Seconds, p90(resolves)},
		} {
			if describe(pair[0]) != describe(pair[1]) {
				t.Errorf("n=%d %s: SQL %s, Go %s", n, name, describe(pair[0]), describe(pair[1]))
			}
		}
		if total.Created != n || total.Answered != n || total.Resolved != n {
			t.Errorf("n=%d total = %+v", n, total)
		}
	}
}

// The first count of a workspace's history goes a batch per transaction and, when stopped, goes on from
// the last conversation it reached, not from the start. It is ready only when the last batch is done,
// and a change made to a conversation counted early in the backfill is in the refresh after it.
func TestReportBackfillGoesOnFromWhereItStopped(t *testing.T) {
	pool, db := reportPool(t)
	reportBatch = 3
	t.Cleanup(func() { reportBatch = ReportBatch })
	f := newFixture(t, pool, "backfill")
	f.exec(`INSERT INTO results_state(workspace_id) VALUES($1)`, f.workspace)
	var ids []string
	for index := range 7 {
		ids = append(ids, f.conversation("email", ago(float64(10-index)), nil, in(0)))
	}
	counted := func() int {
		var count int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM report_conversations WHERE workspace_id=$1`, f.workspace).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	ready := func() bool {
		var until *time.Time
		if err := pool.QueryRow(context.Background(), `SELECT report_until FROM results_state WHERE workspace_id=$1`, f.workspace).Scan(&until); err != nil {
			t.Fatal(err)
		}
		return until != nil
	}
	if more := refreshOnce(t, db, f.workspace); !more || counted() != 3 || ready() {
		t.Fatalf("first batch: more %v, %d counted, ready %v", more, counted(), ready())
	}
	// The oldest conversation, counted already, gets a reply while the backfill goes on.
	f.exec(`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at) VALUES($1,$2,'outgoing','On it',now())`, f.workspace, ids[0])
	f.exec(`UPDATE conversations SET updated_at=now() WHERE id=$1`, ids[0])
	// A worker that stopped here starts again from the state stored, not from the first conversation.
	f.exec(`DELETE FROM report_conversations WHERE workspace_id=$1`, f.workspace)
	if more := refreshOnce(t, db, f.workspace); !more || counted() != 3 || ready() {
		t.Fatalf("second batch: more %v, %d counted (the batch after the first, not the first again), ready %v", more, counted(), ready())
	}
	if more := refreshOnce(t, db, f.workspace); more || counted() != 4 || !ready() {
		t.Fatalf("last batch: more %v, %d counted, ready %v", more, counted(), ready())
	}
	f.exec(`INSERT INTO report_conversations(workspace_id,conversation_id,created_at,first_incoming_at,ai_answered)
		SELECT workspace_id,id,created_at,created_at,false FROM conversations WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, f.workspace, ids[:3])
	refreshOnce(t, db, f.workspace)
	var replied bool
	if err := pool.QueryRow(context.Background(), `SELECT first_reply_at IS NOT NULL FROM report_conversations WHERE conversation_id=$1`, ids[0]).Scan(&replied); err != nil || !replied {
		t.Fatalf("the reply made during the backfill is not counted (%v)", err)
	}
}

// The refresh has its own lease: an hourly compute in progress (its lease taken, its transaction open)
// does not hold it back, and it never writes what the compute reads or writes.
func TestReportRefreshDoesNotWaitForTheHourlyCompute(t *testing.T) {
	// The compute and the refresh are two servers' work: two connections, whatever the pool size given.
	pool, db := reportPoolWith(t, func(config *pgxpool.Config) { config.MaxConns = max(config.MaxConns, 2) })
	f := newFixture(t, pool, "lease")
	f.conversation("email", recent(1), nil, in(0), out(time.Minute))
	worker := NewWorker(db)
	worker.ReportEvery = time.Nanosecond
	if _, err := worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.conversation("email", recent(0.5), nil, in(0))
	var before string
	read := func() string {
		var state string
		if err := pool.QueryRow(context.Background(), `SELECT concat_ws('|',computed_at,inputs,baseline_dirty,claimed_until) FROM results_state WHERE workspace_id=$1`, f.workspace).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	// The compute holds its lease and is half way through: its snapshot written, not committed.
	f.exec(`UPDATE results_state SET claimed_until=now() + interval '10 minutes',computed_at=now() - interval '2 hours' WHERE workspace_id=$1`, f.workspace)
	before = read()
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- db.InWorkspace(context.Background(), f.workspace, func(tx pgx.Tx) error {
			if _, err := ComputeCurrent(context.Background(), tx, f.workspace, time.Now().UTC()); err != nil {
				return err
			}
			close(started)
			<-finish
			return nil
		})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("compute: %v", err)
	}
	defer func() {
		close(finish)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := worker.refreshReports(ctx); err != nil {
		t.Fatalf("refresh while the compute runs: %v", err)
	}
	if report := readReportTotal(t, db, f.workspace, time.Now().UTC()); report.Total.Created != 2 || report.Total.Waiting != 1 {
		t.Fatalf("report while the compute runs = %+v", report)
	}
	if after := read(); after != before {
		t.Fatalf("the refresh changed the compute's state: %s -> %s", before, after)
	}
}

// Two servers refreshing at once neither fail nor count a conversation twice: the lease gives each
// workspace to one of them, and even two refreshes of one workspace at once (a lease run out) agree.
func TestReportRefreshIsSafeWhenTwoServersRunAtOnce(t *testing.T) {
	pool, db := reportPool(t)
	var workspaces []*fixture
	for index := range 6 {
		f := newFixture(t, pool, fmt.Sprintf("twice-%d", index))
		for range 4 {
			f.conversation("email", recent(1), nil, in(0), out(time.Minute))
		}
		workspaces = append(workspaces, f)
	}
	run := func(work func() error) []error {
		var wait sync.WaitGroup
		errs := make([]error, 2)
		for index := range errs {
			wait.Add(1)
			go func() {
				defer wait.Done()
				errs[index] = work()
			}()
		}
		wait.Wait()
		return errs
	}
	for _, err := range run(func() error {
		worker := NewWorker(db)
		worker.ReportEvery, worker.Batch = time.Nanosecond, 2
		_, err := worker.RunOnce(context.Background())
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range workspaces {
		f.conversation("email", recent(0.2), nil, in(0))
	}
	// A lease that ran out: two refreshes of each workspace at the same time.
	for _, f := range workspaces {
		for _, err := range run(func() error {
			return db.InWorkspace(context.Background(), f.workspace, func(tx pgx.Tx) error {
				_, err := RefreshReport(context.Background(), tx, f.workspace)
				return err
			})
		}) {
			if err != nil {
				t.Fatalf("%s: %v", f.workspace, err)
			}
		}
		if report := readReportTotal(t, db, f.workspace, time.Now().UTC()); report.Total.Created != 5 || report.Total.Answered != 4 || !report.Ready {
			t.Errorf("%s = %+v", f.workspace, report.Total)
		}
	}
}

// A period is days in the workspace's timezone, both ends included, today the latest, 366 days at most.
func TestParseReportPeriod(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-03-08 has 23 hours in New York (clocks go forward); 03:00 UTC on 2026-03-10 is still the 9th there.
	now := time.Date(2026, 3, 10, 3, 0, 0, 0, time.UTC)
	period, err := ParseReportPeriod(now, zone, "2026-03-08", "2026-03-08")
	if err != nil || period.Start != time.Date(2026, 3, 8, 5, 0, 0, 0, time.UTC) || period.End != time.Date(2026, 3, 9, 4, 0, 0, 0, time.UTC) {
		t.Errorf("2026-03-08 in New York = %+v %v", period, err)
	}
	if period, err := ParseReportPeriod(now, zone, "", ""); err != nil || period.To != "2026-03-09" || period.From != "2026-02-08" {
		t.Errorf("default = %+v %v", period, err)
	}
	if _, err := ParseReportPeriod(now, zone, "2026-03-10", "2026-03-10"); err == nil {
		t.Error("tomorrow in New York was taken")
	}
	if period, err := ParseReportPeriod(now, zone, "2025-03-09", "2026-03-09"); err != nil || period.From != "2025-03-09" {
		t.Errorf("366 days = %+v %v", period, err)
	}
	if _, err := ParseReportPeriod(now, zone, "2025-03-08", "2026-03-09"); err == nil {
		t.Error("367 days were taken")
	}
	if period, err := ParseReportPeriod(now, zone, "", "2026-01-31"); err != nil || period.From != "2026-01-02" {
		t.Errorf("to only = %+v %v", period, err)
	}
	for _, bad := range [][2]string{{"2026-3-1", ""}, {"2026-02-29", ""}, {"2026-03-05", "2026-03-01"}} {
		if _, err := ParseReportPeriod(now, zone, bad[0], bad[1]); err == nil {
			t.Errorf("%v was taken", bad)
		} else if message, ok := IsPeriodError(err); !ok || message == "" {
			t.Errorf("%v: %v is not a period error", bad, err)
		}
	}
}

// Some zones move their clock at midnight: 00:00 does not exist on one day (Santiago in September,
// clocks jump to 01:00) or happens twice (Havana in November). A day starts at its first instant.
func TestParseReportPeriodWhereTheClockMovesAtMidnight(t *testing.T) {
	now := time.Date(2025, 12, 1, 12, 0, 0, 0, time.UTC)
	utc := func(month time.Month, day, hour int) time.Time {
		return time.Date(2025, month, day, hour, 0, 0, 0, time.UTC)
	}
	for _, c := range []struct {
		zone, from, to string
		start, end     time.Time
	}{
		{"America/Santiago", "2025-09-06", "2025-09-06", utc(9, 6, 4), utc(9, 7, 4)},
		{"America/Santiago", "2025-09-07", "2025-09-07", utc(9, 7, 4), utc(9, 8, 3)},
		{"America/Havana", "2025-11-02", "2025-11-02", utc(11, 2, 4), utc(11, 3, 5)},
	} {
		zone, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		period, err := ParseReportPeriod(now, zone, c.from, c.to)
		if err != nil || period.From != c.from || period.To != c.to || !period.Start.Equal(c.start) || !period.End.Equal(c.end) {
			t.Errorf("%s %s..%s = %+v %v, want %s..%s", c.zone, c.from, c.to, period, err, c.start, c.end)
		}
	}
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	// 01:00 on the 7th, the first hour of that day there.
	if period, err := ParseReportPeriod(utc(9, 7, 4), santiago, "", ""); err != nil || period.To != "2025-09-07" || period.From != "2025-08-09" {
		t.Errorf("today on the day the clock moves = %+v %v", period, err)
	}
}

// lastResolution is the last entry into resolved or closed from another status, while it stays there.
func TestLastResolution(t *testing.T) {
	at := func(hours int) time.Time { return time.Date(2026, 1, 1, hours, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		changes []StatusChange
		want    *time.Time
	}{
		"none":                  {nil, nil},
		"resolved":              {[]StatusChange{{"open", "resolved", at(1)}}, &[]time.Time{at(1)}[0]},
		"closed after resolved": {[]StatusChange{{"open", "resolved", at(1)}, {"resolved", "closed", at(5)}}, &[]time.Time{at(1)}[0]},
		"reopened":              {[]StatusChange{{"open", "resolved", at(1)}, {"resolved", "open", at(2)}}, nil},
		"resolved again":        {[]StatusChange{{"open", "resolved", at(1)}, {"resolved", "open", at(2)}, {"open", "closed", at(3)}}, &[]time.Time{at(3)}[0]},
		"pending":               {[]StatusChange{{"open", "pending", at(1)}}, nil},
	} {
		got := lastResolution(c.changes)
		if (got == nil) != (c.want == nil) || (got != nil && !got.Equal(*c.want)) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}

// The report's selection gives the median and p90 the results page's sort gives, for any values:
// repeated ones, sorted, reversed, every length from below MinSample up.
func TestReportSelectionMatchesTheSortedMedianAndP90(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	for n := range 400 {
		for _, shape := range []string{"random", "repeated", "sorted", "reversed"} {
			values := make([]int64, n)
			for i := range values {
				switch shape {
				case "random":
					values[i] = random.Int64N(100000)
				case "repeated":
					values[i] = random.Int64N(3)
				case "sorted":
					values[i] = int64(i)
				case "reversed":
					values[i] = int64(n - i)
				}
			}
			wantMedian, wantP90 := median(values), p90(values)
			gotMedian, gotP90 := medianAndP90(slices.Clone(values))
			equal := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
			if !equal(gotMedian, wantMedian) || !equal(gotP90, wantP90) {
				t.Fatalf("%s n=%d: got %v %v, want %v %v", shape, n, gotMedian, gotP90, wantMedian, wantP90)
			}
		}
	}
}
