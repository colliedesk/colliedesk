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

const (
	fieldListBudget          = 100 * time.Millisecond
	conversationFieldsBudget = 20 * time.Millisecond
	fieldBudgetConversations = 10000
)

// TestConversationFieldsLatencyBudget holds custom fields to docs/internals/performance.md: two
// workspaces with 20 fields and 100,000 values between them, five on every conversation. The field
// list with how many conversations hold each stays within 100 ms p95 and one conversation's fields
// within 20 ms, without parallel query and on one connection.
func TestConversationFieldsLatencyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 100,000 field values")
	}
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.MaxConns = 1
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	ctx := context.Background()
	admins := map[string]string{}
	for name, email := range map[string]string{"Field Budget A": "admin@field-budget-a.example.com", "Field Budget B": "admin@field-budget-b.example.com"} {
		admins[name] = createSession(t, api, service, name, email)
		if _, err := pool.Exec(ctx, `WITH contact AS (
				INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Load','load@field-budget.example.com') RETURNING id)
			INSERT INTO conversations(workspace_id,contact_id,subject)
			SELECT $1,contact.id,'Work '||n FROM contact CROSS JOIN generate_series(1,$2::int) n`,
			workspaceID(t, api, admins[name]), fieldBudgetConversations); err != nil {
			t.Fatal(err)
		}
		seedInboxFields(t, pool, name)
	}
	admin := admins["Field Budget A"]

	var list struct {
		Items []deskField `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/conversation-fields?counts=true", nil, admin, nil), &list)
	held := 0
	for _, field := range list.Items {
		held += *field.Conversations
	}
	if len(list.Items) != 20 || held != 5*fieldBudgetConversations {
		t.Fatalf("fixture: %d fields holding %d values, want 20 and only this workspace's %d", len(list.Items), held, 5*fieldBudgetConversations)
	}
	var conversation string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM conversations WHERE workspace_id=$1 ORDER BY id LIMIT 1`, workspaceID(t, api, admin)).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	p95 := func(path string, budget time.Duration) time.Duration {
		return bestOf(3, budget, func() time.Duration {
			samples := make([]time.Duration, 20)
			for index := range samples {
				started := time.Now()
				response := request(t, api, http.MethodGet, path, nil, admin, nil)
				samples[index] = time.Since(started)
				if response.Code != http.StatusOK {
					t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
				}
			}
			slices.Sort(samples)
			return samples[len(samples)*95/100-1]
		})
	}
	listed := p95("/api/v1/conversation-fields?counts=true", fieldListBudget)
	one := p95("/api/v1/conversations/"+conversation+"/fields", conversationFieldsBudget)
	t.Logf("field list p95=%s; one conversation's fields p95=%s", listed, one)
	if listed > fieldListBudget || one > conversationFieldsBudget {
		t.Fatalf("conversation fields over budget: list p95=%s (%s), one conversation p95=%s (%s)", listed, fieldListBudget, one, conversationFieldsBudget)
	}
}
