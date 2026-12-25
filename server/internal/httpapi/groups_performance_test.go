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
	groupListBudget          = 100 * time.Millisecond
	groupBudgetConversations = 100000
)

// The list of 100 groups of 25 people each, with the counts of 100,000 conversations, stays in budget.
func TestGroupsListLatencyBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 100,000 conversations")
	}
	pool := databasetest.PoolWith(t, func(config *pgxpool.Config) {
		config.MaxConns = 1
		config.ConnConfig.RuntimeParams["max_parallel_workers_per_gather"] = "0"
	})
	api, service, _, _ := testAPIOnPool(t, pool, nil)
	ctx := context.Background()
	admins := map[string]string{}
	for name, email := range map[string]string{"Group Budget A": "admin@group-budget-a.example.com", "Group Budget B": "admin@group-budget-b.example.com"} {
		admins[name] = createSession(t, api, service, name, email)
		id := workspaceID(t, api, admins[name])
		for _, step := range []string{
			`INSERT INTO agents(workspace_id,email,display_name,role) SELECT $1,'load'||n||'@group-budget.example.com','Load '||n,'agent' FROM generate_series(1,24) n`,
			`INSERT INTO agent_groups(workspace_id,name) SELECT $1,'Load group '||n FROM generate_series(1,100) n`,
			`INSERT INTO agent_group_members(workspace_id,group_id,agent_id,source)
				SELECT $1,g.id,a.id,'person' FROM agent_groups g CROSS JOIN agents a WHERE g.workspace_id=$1 AND a.workspace_id=$1`,
			`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Load','load@customer.example.com')`,
		} {
			if _, err := pool.Exec(ctx, step, id); err != nil {
				t.Fatal(err)
			}
		}
		// In batches: numbering a conversation updates one row of its workspace, which gets slow in one huge transaction.
		for first := 0; first < groupBudgetConversations; first += 5000 {
			if _, err := pool.Exec(ctx, `WITH held AS (SELECT id,row_number() OVER (ORDER BY id)-1 AS n FROM agent_groups WHERE workspace_id=$1)
				INSERT INTO conversations(workspace_id,contact_id,subject,status,group_id,group_source)
				SELECT $1,contact.id,'Work '||number,CASE number%3 WHEN 0 THEN 'open' WHEN 1 THEN 'pending' ELSE 'resolved' END,held.id,'person'
				FROM contacts contact CROSS JOIN generate_series($2::int+1,$2::int+5000) number JOIN held ON held.n=number%100
				WHERE contact.workspace_id=$1`, id, first); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE conversations, agents, agent_groups, agent_group_members`); err != nil {
		t.Fatal(err)
	}
	admin := admins["Group Budget A"]
	var list struct {
		Items []struct {
			MemberCount   int `json:"member_count"`
			Conversations int `json:"conversations"`
		} `json:"items"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/groups?counts=true", nil, admin, nil), &list)
	held := 0
	for _, group := range list.Items {
		held += group.Conversations
		if group.MemberCount != 25 {
			t.Fatalf("members = %d, want 25", group.MemberCount)
		}
	}
	if len(list.Items) != 100 || held != groupBudgetConversations {
		t.Fatalf("fixture: %d groups holding %d conversations, want 100 and only this workspace's %d", len(list.Items), held, groupBudgetConversations)
	}
	p95 := bestOf(3, groupListBudget, func() time.Duration {
		samples := make([]time.Duration, 20)
		for index := range samples {
			started := time.Now()
			response := request(t, api, http.MethodGet, "/api/v1/groups?counts=true", nil, admin, nil)
			samples[index] = time.Since(started)
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		}
		slices.Sort(samples)
		return samples[len(samples)*95/100-1]
	})
	t.Logf("group list p95=%s", p95)
	if p95 > groupListBudget {
		t.Fatalf("group list p95=%s, over %s", p95, groupListBudget)
	}
}
