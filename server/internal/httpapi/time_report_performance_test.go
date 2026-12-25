package httpapi_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
)

const timeReportBudget = 150 * time.Millisecond

// TestTimeReportLatencyBudget holds "Time by company" to docs/internals/performance.md: a year of a
// busy team, 50,000 time entries on 10,000 conversations of customers of 300 companies (some with
// none). The report over all 366 days stays within 150 ms p95, without parallel query and on one
// connection; how long the file of the same rows takes is logged.
func TestTimeReportLatencyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 50,000 time entries")
	}
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.MaxConns = 1
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	admin := createSession(t, api, service, "Time Budget", "admin@time-budget.example.com")
	workspace := workspaceID(t, api, admin)
	ctx := context.Background()
	for _, sql := range []string{
		`INSERT INTO contacts(workspace_id,name,email,organization)
			SELECT $1,'Customer '||g,'c'||g||'@time.example', CASE WHEN g%19=0 THEN NULL WHEN g%2=0 THEN 'Company '||(g%300) ELSE 'company '||(g%300) END
			FROM generate_series(1,3000) g`,
		`INSERT INTO conversations(workspace_id,contact_id,subject,channel,created_at,updated_at)
			SELECT $1,c.id,'Work '||g,'email',now() - g*interval '52 minutes',now() - g*interval '52 minutes'
			FROM generate_series(1,10000) g
			JOIN (SELECT id,row_number() OVER (ORDER BY email) - 1 AS n FROM contacts WHERE workspace_id=$1) c ON c.n=g%3000`,
		`INSERT INTO time_entries(workspace_id,conversation_id,agent_id,agent_name,minutes,note,billable,executed_at,created_at)
			SELECT $1,c.id,a.id,'Admin',1+(c.n+k)%90,'Looked into it and answered the customer',(c.n+k)%3<>0,
				now() - ((c.n*5+k)%50000)*interval '10 minutes', now()
			FROM (SELECT id,row_number() OVER (ORDER BY created_at) AS n FROM conversations WHERE workspace_id=$1) c
			CROSS JOIN generate_series(1,5) k CROSS JOIN (SELECT id FROM agents WHERE workspace_id=$1 LIMIT 1) a`,
	} {
		if _, err := pool.Exec(ctx, sql, workspace); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE contacts, conversations, time_entries`); err != nil {
		t.Fatal(err)
	}
	period := "?from=" + time.Now().UTC().AddDate(0, 0, -365).Format(time.DateOnly) + "&to=" + time.Now().UTC().Format(time.DateOnly)
	read := func(path string) (time.Duration, []byte) {
		started := time.Now()
		response := request(t, api, http.MethodGet, path+period, nil, admin, nil)
		elapsed := time.Since(started)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
		return elapsed, response.Body.Bytes()
	}
	_, body := read("/api/v1/time-entries/report")
	report := timeReport(t, api, admin, period[1:])
	if report.Total.Entries != 50000 || report.CompaniesTotal != 301 {
		t.Fatalf("fixture is not realistic: %d entries, %d companies, %d bytes", report.Total.Entries, report.CompaniesTotal, len(body))
	}
	p95 := bestOf(3, timeReportBudget, func() time.Duration {
		samples := make([]time.Duration, 20)
		for index := range samples {
			samples[index], _ = read("/api/v1/time-entries/report")
		}
		slices.Sort(samples)
		return samples[len(samples)*95/100-1]
	})
	exported, file := read("/api/v1/time-entries/export.csv")
	t.Logf("time report p95=%s; the file of 50,000 rows (%d bytes) took %s", p95, len(file), exported)
	if p95 > timeReportBudget {
		t.Fatalf("time report p95 exceeds %s: %s", timeReportBudget, p95)
	}
}
