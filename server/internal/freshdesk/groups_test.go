package freshdesk_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

const groupsPath = "/api/v2/groups"

// The groups of testdata/groups.json: Billing (7001, alice and bob), Technical (7002, alice) and
// Sales (7003, bob). Bob has no account here. Ticket 3 is archived, as is 7, which has no group.
func ticketGroups() map[string]any {
	return map[string]any{"1": 7001, "2": 7002, "3": 7001, "6": 7002, "7": nil}
}

var importedGroups = map[string]string{"1": "Billing/import", "2": "Technical/import", "3": "Billing/import", "6": "Technical/import", "7": "/"}

// useGroups gives the fake account its groups and the group of each ticket.
func (e *importEnv) useGroups(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile("testdata/groups.json")
	if err != nil {
		t.Fatal(err)
	}
	var groups []map[string]any
	if err := json.Unmarshal(data, &groups); err != nil {
		t.Fatal(err)
	}
	e.fake.mu.Lock()
	defer e.fake.mu.Unlock()
	e.fake.groups, e.fake.ticketGroups = groups, ticketGroups()
}

// editGroups changes the account's groups at Freshdesk.
func (e *importEnv) editGroups(edit func(groups []map[string]any) []map[string]any) {
	e.fake.mu.Lock()
	defer e.fake.mu.Unlock()
	e.fake.groups = edit(e.fake.groups)
}

func (e *importEnv) setGroupMembers(id int, agents ...any) {
	e.editGroups(func(groups []map[string]any) []map[string]any {
		for _, group := range groups {
			if group["id"] == float64(id) {
				group["agent_ids"] = agents
			}
		}
		return groups
	})
}

// moveAtFreshdesk puts a ticket in another group at Freshdesk and marks it changed at updated.
func (e *importEnv) moveAtFreshdesk(ticket string, group any, updated string) {
	e.fake.mu.Lock()
	e.fake.ticketGroups[ticket] = group
	e.fake.mu.Unlock()
	e.fake.change(func(c *fakeChanges) { c.tickets[ticket] = map[string]any{"updated_at": updated} })
}

// ticketGroupsHere is "<group name>/<group_source>" of each ticket's conversation.
func (e *importEnv) ticketGroupsHere(t *testing.T) map[string]string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT c.origin->>'external_id', COALESCE(g.name,'')||'/'||COALESCE(c.group_source,'')
		FROM conversations c LEFT JOIN agent_groups g ON g.workspace_id=c.workspace_id AND g.id=c.group_id
		WHERE c.workspace_id=$1 AND c.origin ? 'external_id'`, e.workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	return pairs(t, rows)
}

func wantGroups(t *testing.T, env *importEnv, want map[string]string) {
	t.Helper()
	if got := env.ticketGroupsHere(t); !maps.Equal(got, want) {
		t.Fatalf("groups of the tickets = %v\nwant %v", got, want)
	}
}

// members are each group's people, and "waiting:<email>" for those without an account, by group name.
func (e *importEnv) members(t *testing.T) map[string]string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT g.name, COALESCE((SELECT string_agg(entry, ',' ORDER BY entry) FROM (
			SELECT a.email AS entry FROM agent_group_members m JOIN agents a ON a.workspace_id=m.workspace_id AND a.id=m.agent_id
			WHERE m.workspace_id=g.workspace_id AND m.group_id=g.id AND m.removed_at IS NULL
			UNION SELECT 'waiting:'||w.email FROM agent_group_waiting w WHERE w.workspace_id=g.workspace_id AND w.group_id=g.id AND w.agent_id IS NULL AND w.dismissed_at IS NULL
		) people),'')
		FROM agent_groups g WHERE g.workspace_id=$1`, e.workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	return pairs(t, rows)
}

type pairRows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close()
}

func pairs(t *testing.T, rows pairRows) map[string]string {
	t.Helper()
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			t.Fatal(err)
		}
		out[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantMembers(t *testing.T, env *importEnv, want map[string]string) {
	t.Helper()
	if got := env.members(t); !maps.Equal(got, want) {
		t.Fatalf("members = %v\nwant %v", got, want)
	}
}

var importedMembers = map[string]string{
	"Billing":   "alice@acme.example,waiting:bob@old.example",
	"Technical": "alice@acme.example",
	"Sales":     "waiting:bob@old.example",
}

func (e *importEnv) group(t *testing.T, name string) domain.Group {
	t.Helper()
	groups, err := e.store().ListGroups(context.Background(), e.workspaceID, store.GroupQuery{People: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		if group.Name == name {
			return group
		}
	}
	t.Fatalf("no group %q in %+v", name, groups)
	return domain.Group{}
}

func (e *importEnv) admin(t *testing.T) string {
	t.Helper()
	var id string
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1 AND email='alice@acme.example'`, e.workspaceID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// addAgent makes a team member, as joining does.
func (e *importEnv) addAgent(t *testing.T, email string) string {
	t.Helper()
	var id string
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO agents(workspace_id,email,role) VALUES($1,$2,'agent') RETURNING id::text`,
		e.workspaceID, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *importEnv) teamGroup(t *testing.T, name string, agents ...string) domain.Group {
	t.Helper()
	group, err := e.store().CreateGroup(context.Background(), e.workspaceID, e.admin(t), store.GroupInput{Name: name, AgentIDs: agents, Source: domain.GroupSourcePerson})
	if err != nil {
		t.Fatal(err)
	}
	return group
}

func (e *importEnv) changeGroup(t *testing.T, name string, change store.GroupChange) {
	t.Helper()
	group := e.group(t, name)
	change.Seen, change.Source = &group.UpdatedAt, domain.GroupSourcePerson
	if _, err := e.store().UpdateGroup(context.Background(), e.workspaceID, e.admin(t), group.ID, change); err != nil {
		t.Fatal(err)
	}
}

// moveByPerson puts a ticket's conversation in a group as an agent; "" takes it out of its group.
func (e *importEnv) moveByPerson(t *testing.T, ticket, name string) {
	t.Helper()
	var group *string
	if name != "" {
		id := e.group(t, name).ID
		group = &id
	}
	if _, err := e.store().UpdateConversation(context.Background(), e.workspaceID, e.conversation(t, ticket),
		store.ConversationUpdate{ActorID: e.admin(t), Group: &group}); err != nil {
		t.Fatal(err)
	}
}

func (e *importEnv) originGroup(t *testing.T, ticket string) string {
	t.Helper()
	var value string
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(origin->'group'->>'id','')||':'||COALESCE(origin->'group'->>'name','')
		FROM conversations WHERE workspace_id=$1 AND origin->>'external_id'=$2`, e.workspaceID, ticket).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func reportGroup(t *testing.T, report *freshdesk.Report, name string) freshdesk.TicketGroupReport {
	t.Helper()
	for _, group := range report.TicketGroups.Groups {
		if group.Name == name {
			return group
		}
	}
	t.Fatalf("group %s is not in the report: %+v", name, report.TicketGroups)
	return freshdesk.TicketGroupReport{}
}

func counts(group freshdesk.TicketGroupReport) [7]int {
	return [7]int{group.TicketsSource, group.TicketsImported, group.KeptChangedHere, group.MembersSource, group.MembersIn, group.MembersWaiting, group.MembersRemovedHere}
}

const groupStamps = `SELECT string_agg(updated_at::text,',' ORDER BY id) FROM conversations WHERE workspace_id=$1`

func (e *importEnv) stamps(t *testing.T) string {
	t.Helper()
	var stamps string
	if err := e.pool.QueryRow(context.Background(), groupStamps, e.workspaceID).Scan(&stamps); err != nil {
		t.Fatal(err)
	}
	return stamps
}

func TestImportBringsGroupsMembersAndEachTicketsGroup(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	report := env.mustRun(t)
	requireOK(t, report)

	wantGroups(t, env, importedGroups)
	wantMembers(t, env, importedMembers)
	billing := env.group(t, "Billing")
	if billing.Description != "Invoices and refunds" || billing.ImportedFrom == nil || *billing.ImportedFrom != "freshdesk" {
		t.Fatalf("Billing = %+v", billing)
	}
	if got := env.originGroup(t, "1"); got != "7001:Billing" {
		t.Fatalf("origin group of ticket 1 = %q", got)
	}
	if got := env.originGroup(t, "7"); got != ":" {
		t.Fatalf("origin group of ticket 7 = %q", got)
	}
	got := reportGroup(t, report, "Billing")
	if !got.Created || got.GroupID == nil || *got.GroupID != billing.ID || got.ExternalID != "7001" || counts(got) != [7]int{2, 2, 0, 2, 1, 1, 0} {
		t.Fatalf("Billing in the report = %+v", got)
	}
	if got := reportGroup(t, report, "Sales"); counts(got) != [7]int{0, 0, 0, 1, 0, 1, 0} {
		t.Fatalf("Sales in the report = %+v", got)
	}
	if len(report.TicketGroups.Groups) != 3 || len(report.TicketGroups.MissingAtSource) != 0 {
		t.Fatalf("ticket groups = %+v", report.TicketGroups)
	}
	if markdown := report.Markdown(); !strings.Contains(markdown, "## Groups") || !strings.Contains(markdown, "Billing") {
		t.Fatalf("markdown = %s", markdown)
	}
	// Placing tickets in groups leaves Freshdesk's timestamps.
	var moved int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE workspace_id=$1 AND updated_at>'2025-06-01'`, env.workspaceID).Scan(&moved); err != nil || moved != 0 {
		t.Fatalf("conversations stamped by the import's clock: %d, %v", moved, err)
	}
}

func TestAGroupListWithMembersIsNotReadTwice(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	requireOK(t, env.mustRun(t))
	if got := env.fake.count(groupsPath + "/7001"); got != 1 {
		t.Fatalf("a list without agent_ids: group read %d times", got)
	}

	listed := newImportEnv(t)
	listed.useGroups(t)
	listed.fake.groupListHasAgents = true
	requireOK(t, listed.mustRun(t))
	if got := listed.fake.count(groupsPath + "/7001"); got != 0 {
		t.Fatalf("a list with agent_ids: group read %d times", got)
	}
	wantMembers(t, listed, importedMembers)
}

func TestSomeoneInvitedLaterJoinsTheirGroups(t *testing.T) {
	joined := map[string]string{
		"Billing": "alice@acme.example,bob@old.example", "Technical": "alice@acme.example", "Sales": "bob@old.example",
	}
	t.Run("on joining", func(t *testing.T) {
		env := newImportEnv(t)
		env.useGroups(t)
		env.mustRun(t)
		env.addAgent(t, "Bob@old.example")
		if err := env.store().PlaceGroupMembersByEmail(context.Background(), env.workspaceID, "Bob@old.example"); err != nil {
			t.Fatal(err)
		}
		want := maps.Clone(joined)
		want["Billing"], want["Sales"] = "alice@acme.example,Bob@old.example", "Bob@old.example"
		wantMembers(t, env, want)
		report := env.mustRun(t)
		requireOK(t, report)
		wantMembers(t, env, want)
		if got := reportGroup(t, report, "Billing"); counts(got) != [7]int{2, 2, 0, 2, 2, 0, 0} {
			t.Fatalf("Billing = %+v", got)
		}
	})
	// The way a person joins: a bulk invite (#444) and its link.
	t.Run("through a bulk invite", func(t *testing.T) {
		env := newImportEnv(t)
		env.useGroups(t)
		env.mustRun(t)
		api := httpapi.New(env.pool, httpapi.Config{Origin: testOrigin, Attachments: env.storage})
		invite := httptest.NewRequest(http.MethodPost, "/api/v1/auth/invites/bulk", strings.NewReader(`{"emails":["Bob <Bob@old.example>"],"delivery":"link"}`))
		invite.Header.Set("Authorization", "Bearer "+redeem(t, api, env.pairingURL))
		invite.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		api.ServeHTTP(response, invite)
		var batch struct {
			Items []struct {
				URL string `json:"url"`
			} `json:"items"`
		}
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &batch) != nil || len(batch.Items) != 1 {
			t.Fatalf("bulk invite = %d %s", response.Code, response.Body.String())
		}
		redeem(t, api, batch.Items[0].URL)
		wantMembers(t, env, map[string]string{"Billing": "alice@acme.example,bob@old.example", "Technical": "alice@acme.example", "Sales": "bob@old.example"})
	})
	t.Run("on a rerun", func(t *testing.T) {
		env := newImportEnv(t)
		env.useGroups(t)
		env.mustRun(t)
		env.addAgent(t, "bob@old.example")
		requireOK(t, env.mustRun(t))
		wantMembers(t, env, joined)
	})
}

func TestARerunFillsGroupsOfTicketsImportedBefore(t *testing.T) {
	for _, variant := range []struct {
		name          string
		fields, strip bool
	}{
		{name: "an account without custom fields"},
		{name: "imported after fields were", fields: true},
		{name: "imported before fields and groups", fields: true, strip: true},
	} {
		t.Run(variant.name, func(t *testing.T) {
			env := newImportEnv(t)
			if variant.fields {
				env.useFields(t)
			}
			env.mustRun(t)
			// What an import made before groups were imported left behind: no record of any group.
			forget := `meta-'group'`
			if variant.strip {
				forget = `meta-'group'-'fields'`
			}
			if _, err := env.pool.Exec(context.Background(), `UPDATE import_items SET meta=`+forget+` WHERE workspace_id=$1 AND entity='ticket'`, env.workspaceID); err != nil {
				t.Fatal(err)
			}
			before := env.stamps(t)
			env.useGroups(t)
			listed, archived := env.fake.count("/api/v2/tickets/1"), env.fake.count("/api/v2/tickets/archived/3")
			report := env.mustRun(t)
			requireOK(t, report)

			wantGroups(t, env, importedGroups)
			if got := env.originGroup(t, "3"); got != "7001:Billing" {
				t.Fatalf("origin group of ticket 3 = %q", got)
			}
			if got := env.fake.count("/api/v2/tickets/1"); got != listed {
				t.Fatalf("a listed ticket was read again (%d times more)", got-listed)
			}
			if got := env.fake.count("/api/v2/tickets/archived/3"); got != archived+1 {
				t.Fatalf("archived ticket 3 read %d times more, want once", got-archived)
			}
			if after := env.stamps(t); after != before {
				t.Fatalf("updated_at moved: %s != %s", after, before)
			}
			if got := reportGroup(t, report, "Billing"); counts(got) != [7]int{2, 2, 0, 2, 1, 1, 0} {
				t.Fatalf("Billing = %+v", got)
			}
			requireOK(t, env.mustRun(t))
			if got := env.fake.count("/api/v2/tickets/archived/3"); got != archived+1 {
				t.Fatalf("archived ticket 3 was read again on the third run")
			}
		})
	}
}

func TestARerunKeepsAGroupChangedOrClearedHere(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.moveByPerson(t, "1", "Technical")
	env.moveByPerson(t, "2", "")
	env.moveAtFreshdesk("1", 7003, syncAfter)
	env.moveAtFreshdesk("2", 7001, syncLater)
	env.moveAtFreshdesk("6", 7001, "2025-06-03T09:00:00Z")
	report := env.mustRun(t)
	requireOK(t, report)

	wantGroups(t, env, map[string]string{"1": "Technical/person", "2": "/person", "3": "Billing/import", "6": "Billing/import", "7": "/"})
	if got := env.originGroup(t, "1"); got != "7003:Sales" {
		t.Fatalf("origin group of ticket 1 = %q", got)
	}
	if got := reportGroup(t, report, "Sales"); counts(got) != [7]int{1, 1, 1, 1, 0, 1, 0} {
		t.Fatalf("Sales = %+v", got)
	}
	if got := reportGroup(t, report, "Billing"); got.TicketsSource != 3 || got.TicketsImported != 3 || got.KeptChangedHere != 1 {
		t.Fatalf("Billing = %+v", got)
	}
}

func TestARerunDoesNotAddBackSomeoneRemovedHere(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.changeGroup(t, "Billing", store.GroupChange{Remove: []string{env.admin(t)}})
	env.changeGroup(t, "Sales", store.GroupChange{DismissWaiting: []string{"102"}})
	report := env.mustRun(t)
	requireOK(t, report)
	if got := reportGroup(t, report, "Billing"); counts(got) != [7]int{2, 2, 0, 2, 0, 1, 1} {
		t.Fatalf("Billing = %+v", got)
	}
	if got := reportGroup(t, report, "Sales"); counts(got) != [7]int{0, 0, 0, 1, 0, 0, 1} {
		t.Fatalf("Sales = %+v", got)
	}
	env.addAgent(t, "bob@old.example")
	requireOK(t, env.mustRun(t))
	wantMembers(t, env, map[string]string{"Billing": "bob@old.example", "Technical": "alice@acme.example", "Sales": ""})
}

func TestARerunKeepsTheTeamsGroupNames(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	money, archive := "Money", true
	env.changeGroup(t, "Billing", store.GroupChange{Name: &money})
	env.changeGroup(t, "Technical", store.GroupChange{Archived: &archive})
	env.editGroups(func(groups []map[string]any) []map[string]any {
		groups[0]["name"] = "Finance"
		return groups
	})
	env.setGroupMembers(7003, 101, 102)
	env.moveAtFreshdesk("2", 7001, syncAfter)
	report := env.mustRun(t)
	requireOK(t, report)

	wantGroups(t, env, map[string]string{"1": "Money/import", "2": "Money/import", "3": "Money/import", "6": "Technical/import", "7": "/"})
	wantMembers(t, env, map[string]string{"Money": "alice@acme.example,waiting:bob@old.example", "Technical": "alice@acme.example", "Sales": "alice@acme.example,waiting:bob@old.example"})
	if env.group(t, "Technical").ArchivedAt == nil {
		t.Fatal("Technical was restored")
	}
	if got := reportGroup(t, report, "Money"); got.ExternalID != "7001" || !strings.Contains(got.Note, "Finance") {
		t.Fatalf("Money = %+v", got)
	}
}

func TestATeamGroupWithTheSameNameIsShared(t *testing.T) {
	env := newImportEnv(t)
	carol := env.addAgent(t, "carol@acme.example")
	team := env.teamGroup(t, "billing", carol)
	env.useGroups(t)
	report := env.mustRun(t)
	requireOK(t, report)

	wantMembers(t, env, map[string]string{"billing": "alice@acme.example,carol@acme.example,waiting:bob@old.example", "Technical": "alice@acme.example", "Sales": "waiting:bob@old.example"})
	got := reportGroup(t, report, "billing")
	if got.Created || got.GroupID == nil || *got.GroupID != team.ID || got.TicketsImported != 2 {
		t.Fatalf("billing = %+v", got)
	}
	if env.group(t, "billing").ImportedFrom != nil {
		t.Fatal("the team's group reads as imported")
	}
	// The web app words this from created; the note does not repeat it, and the report file says it.
	if got.Note != "" || !strings.Contains(report.Markdown(), "Uses your group of this name.") {
		t.Fatalf("note = %q, markdown = %s", got.Note, report.Markdown())
	}
}

func TestATicketOfADeletedGroupIsReportedAndKept(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.fake.ticketGroups["1"] = 7999
	report := env.mustRun(t)
	requireOK(t, report)

	if got := env.ticketGroupsHere(t)["1"]; got != "/" {
		t.Fatalf("ticket 1 = %q", got)
	}
	if got := env.originGroup(t, "1"); got != "7999:" {
		t.Fatalf("origin group = %q", got)
	}
	want := []freshdesk.MissingTicketGroup{{ExternalID: "7999", Tickets: 1}}
	if !slices.Equal(report.TicketGroups.MissingAtSource, want) {
		t.Fatalf("missing at source = %+v", report.TicketGroups.MissingAtSource)
	}
	if !strings.Contains(report.Markdown(), "7999") {
		t.Fatal("the report does not name the group")
	}
}

func TestRefusedGroupsLeaveTheReportUnverified(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.fake.failPathStatus = map[string]int{groupsPath: http.StatusForbidden}
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusUnverified || !hasWarning(report, "ticket_groups_unavailable") || report.UnverifiedCause() != "" {
		t.Fatalf("status = %s, cause = %q, warnings = %+v", report.Status, report.UnverifiedCause(), report.Warnings)
	}
	if got := env.members(t); len(got) != 0 {
		t.Fatalf("groups = %v", got)
	}
	if got := env.originGroup(t, "1"); got != "7001:" {
		t.Fatalf("origin group = %q", got)
	}
	if len(report.TicketGroups.MissingAtSource) != 0 {
		t.Fatalf("missing at source = %+v", report.TicketGroups.MissingAtSource)
	}

	// Once the key may read the groups, a rerun places the tickets without reading them again.
	env.fake.failPathStatus = nil
	read := env.fake.count("/api/v2/tickets/archived/3")
	again := env.mustRun(t)
	requireOK(t, again)
	wantGroups(t, env, importedGroups)
	if got := env.originGroup(t, "1"); got != "7001:Billing" {
		t.Fatalf("origin group = %q", got)
	}
	if got := env.fake.count("/api/v2/tickets/archived/3"); got != read {
		t.Fatalf("archived ticket 3 was read %d times more", got-read)
	}

	// Refused again, the groups the ledger knows are still used.
	env.fake.failPathStatus = map[string]int{groupsPath: http.StatusForbidden}
	env.moveAtFreshdesk("6", 7001, syncAfter)
	third := env.mustRun(t)
	if third.Status != freshdesk.StatusUnverified {
		t.Fatalf("status = %s, missing = %v", third.Status, third.Missing)
	}
	if got := env.ticketGroupsHere(t)["6"]; got != "Billing/import" {
		t.Fatalf("ticket 6 = %q", got)
	}
}

func TestMissingGroupsFailTheReport(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	ctx := context.Background()
	// Ticket 1 loses its group, and every write that would put it back is lost.
	for _, statement := range []string{
		`CREATE FUNCTION lose_group() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN NEW.group_id := NULL; RETURN NEW; END$$`,
		`CREATE TRIGGER lose_group BEFORE UPDATE ON conversations FOR EACH ROW WHEN (NEW.id='` + env.conversation(t, "1") + `') EXECUTE FUNCTION lose_group()`,
		`UPDATE conversations SET group_id=NULL WHERE id='` + env.conversation(t, "1") + `'`,
	} {
		if _, err := env.pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.pool.Exec(ctx, `DELETE FROM agent_group_members WHERE workspace_id=$1 AND group_id=$2`, env.workspaceID, env.group(t, "Technical").ID); err != nil {
		t.Fatal(err)
	}
	report := env.mustRun(t)
	names := func(group string) bool {
		return slices.ContainsFunc(report.Missing, func(line string) bool { return strings.Contains(line, group) })
	}
	if report.Status != freshdesk.StatusFailed || !names("Billing") || !names("Technical") {
		t.Fatalf("status = %s, missing = %v", report.Status, report.Missing)
	}
}

func TestUndoRemovesOnlyGroupsTheImportMadeAndNobodyUses(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	carol := env.addAgent(t, "carol@acme.example")
	env.teamGroup(t, "Sales", carol)
	env.useGroups(t)
	env.setGroupMembers(7003, 101, 102)
	env.editGroups(func(groups []map[string]any) []map[string]any {
		return append(groups,
			map[string]any{"id": float64(7004), "name": "Support", "agent_ids": []any{101}},
			map[string]any{"id": float64(7005), "name": "Returns", "agent_ids": []any{101}})
	})
	env.mustRun(t)
	returned := "Returns desk"
	env.changeGroup(t, "Returns", store.GroupChange{Name: &returned})
	env.changeGroup(t, "Support", store.GroupChange{Add: []string{carol}})
	filters := json.RawMessage(`{"group":["` + env.group(t, "Technical").ID + `"]}`)
	if _, err := env.store().CreateSavedView(ctx, env.workspaceID, env.admin(t), "inbox", "Technical", "shared", filters); err != nil {
		t.Fatal(err)
	}

	preview, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support", DryRun: true})
	if err != nil || strings.Join(preview.KeptGroups, ",") != "Returns desk,Support,Technical" {
		t.Fatalf("dry run = %+v, %v", preview.KeptGroups, err)
	}
	result, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.KeptGroups, ",") != "Returns desk,Support,Technical" || !strings.Contains(result.Markdown(), "Returns desk") {
		t.Fatalf("kept groups = %v\n%s", result.KeptGroups, result.Markdown())
	}
	// Billing went; the team's Sales keeps the person the team put there and loses the import's.
	wantMembers(t, env, map[string]string{"Sales": "carol@acme.example", "Returns desk": "alice@acme.example",
		"Support": "alice@acme.example,carol@acme.example", "Technical": "alice@acme.example"})
	var waiting int
	if err := env.pool.QueryRow(ctx, `SELECT count(*) FROM agent_group_waiting WHERE workspace_id=$1`, env.workspaceID).Scan(&waiting); err != nil || waiting != 0 {
		t.Fatalf("waiting rows = %d, %v", waiting, err)
	}

	again := env.mustRun(t)
	requireOK(t, again)
	wantGroups(t, env, map[string]string{"1": "Billing/import", "2": "Technical/import", "3": "Billing/import", "6": "Technical/import", "7": "/"})
}

func TestUndoKeepsAConversationWhoseGroupAPersonChanged(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.moveByPerson(t, "2", "Billing")
	env.moveByPerson(t, "6", "")
	// A rule or a split moving a conversation does not keep it.
	if _, err := env.pool.Exec(ctx, `UPDATE conversations SET group_source='rule' WHERE workspace_id=$1 AND id=$2`, env.workspaceID, env.conversation(t, "1")); err != nil {
		t.Fatal(err)
	}

	preview, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support", DryRun: true})
	if err != nil || strings.Join(preview.KeptConversationTickets, ",") != "2,6" {
		t.Fatalf("dry run = %+v, %v", preview, err)
	}
	result, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.KeptConversationTickets, ",") != "2,6" || env.count(t, "conversations") != 2 {
		t.Fatalf("undo = %+v", result)
	}
	if strings.Join(result.KeptGroups, ",") != "Billing" {
		t.Fatalf("kept groups = %v", result.KeptGroups)
	}
	wantGroups(t, env, map[string]string{"2": "Billing/person", "6": "/person"})
}

func TestSyncBringsAChangedGroup(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	since := importThenWatermark(t, env)
	listed := env.fake.count(groupsPath)
	env.moveAtFreshdesk("6", 7001, syncAfter)
	env.syncPass(t, since, nil)
	if got := env.ticketGroupsHere(t)["6"]; got != "Billing/import" {
		t.Fatalf("ticket 6 = %q", got)
	}
	if got := env.fake.count(groupsPath); got != listed {
		t.Fatalf("a sync of known groups listed them %d times", got-listed)
	}

	// A group made at Freshdesk since is read by its id, once, with its members.
	env.editGroups(func(groups []map[string]any) []map[string]any {
		return append(groups, map[string]any{"id": float64(7004), "name": "Returns", "agent_ids": []any{101}})
	})
	env.moveAtFreshdesk("2", 7004, syncLater)
	env.syncPass(t, since, nil)
	if got := env.ticketGroupsHere(t)["2"]; got != "Returns/import" {
		t.Fatalf("ticket 2 = %q", got)
	}
	if got := env.members(t)["Returns"]; got != "alice@acme.example" {
		t.Fatalf("members of Returns = %q", got)
	}
	if got := env.fake.count(groupsPath + "/7004"); got != 1 {
		t.Fatalf("group 7004 read %d times", got)
	}
}

func TestAnImportDoesNotUnassignForAGroup(t *testing.T) {
	env := newImportEnv(t)
	carol := env.addAgent(t, "carol@acme.example")
	env.teamGroup(t, "Sales", carol)
	env.useGroups(t)
	env.fake.ticketGroups["1"] = 7003
	assignee := func() string {
		t.Helper()
		var id string
		if err := env.pool.QueryRow(context.Background(), `SELECT COALESCE(assignee_id::text,'') FROM conversations WHERE workspace_id=$1 AND id=$2`,
			env.workspaceID, env.conversation(t, "1")).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	requireOK(t, env.mustRun(t))
	if got := env.ticketGroupsHere(t)["1"]; got != "Sales/import" || assignee() != env.admin(t) {
		t.Fatalf("ticket 1 = %q, assignee %q", got, assignee())
	}
	env.touch()
	requireOK(t, env.mustRun(t))
	if assignee() != env.admin(t) {
		t.Fatal("a rerun unassigned the responder")
	}
}

// A ticket the run could not move (the groups were refused) is placed by a later run.
func TestARerunPlacesATicketMovedWhileTheGroupsWereRefused(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.editGroups(func(groups []map[string]any) []map[string]any {
		return append(groups, map[string]any{"id": float64(7004), "name": "Returns", "agent_ids": []any{101}})
	})
	env.moveAtFreshdesk("1", 7004, syncAfter)
	env.fake.failPathStatus = map[string]int{groupsPath: http.StatusForbidden}
	env.mustRun(t)
	if got := env.ticketGroupsHere(t)["1"]; got != "Billing/import" {
		t.Fatalf("ticket 1 while refused = %q", got)
	}
	env.fake.failPathStatus = nil
	report := env.mustRun(t)
	requireOK(t, report)
	if got := env.ticketGroupsHere(t)["1"]; got != "Returns/import" {
		t.Fatalf("ticket 1 = %q", got)
	}
}

// A group the team emptied and deleted is made again only for a ticket whose group nobody chose here.
func TestARunDoesNotRemakeADeletedGroupForATicketMovedElsewhere(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.moveByPerson(t, "1", "Technical")
	env.moveByPerson(t, "3", "Technical")
	if err := env.store().DeleteGroup(context.Background(), env.workspaceID, env.group(t, "Billing").ID); err != nil {
		t.Fatal(err)
	}
	made := func() bool {
		_, ok := env.members(t)["Billing"]
		return ok
	}
	env.moveAtFreshdesk("1", 7001, syncAfter)
	report := env.mustRun(t)
	requireOK(t, report)
	if made() || env.ticketGroupsHere(t)["1"] != "Technical/person" {
		t.Fatalf("Billing came back: %v, ticket 1 = %q", env.members(t), env.ticketGroupsHere(t)["1"])
	}
	if got := reportGroup(t, report, "Billing"); got.GroupID != nil || got.KeptChangedHere != 2 || got.Note == "" {
		t.Fatalf("Billing = %+v", got)
	}
	env.moveAtFreshdesk("6", 7001, syncLater)
	requireOK(t, env.mustRun(t))
	if got := env.ticketGroupsHere(t)["6"]; !made() || got != "Billing/import" {
		t.Fatalf("ticket 6 = %q", got)
	}
}

// Someone Freshdesk took out of a group before they joined here does not join it.
func TestSomeoneWhoLeftAFreshdeskGroupDoesNotJoinIt(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.setGroupMembers(7001, 101)
	requireOK(t, env.mustRun(t))
	env.addAgent(t, "bob@old.example")
	if err := env.store().PlaceGroupMembersByEmail(context.Background(), env.workspaceID, "bob@old.example"); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, env, map[string]string{"Billing": "alice@acme.example", "Technical": "alice@acme.example", "Sales": "bob@old.example"})
}

// A ticket taken out of its group at Freshdesk leaves the group here and on the imported ticket.
func TestATicketTakenOutOfItsGroupAtFreshdeskLeavesIt(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	env.moveAtFreshdesk("1", nil, syncAfter)
	requireOK(t, env.mustRun(t))
	if here, origin := env.ticketGroupsHere(t)["1"], env.originGroup(t, "1"); here != "/import" || origin != ":" {
		t.Fatalf("ticket 1 = %q, origin %q", here, origin)
	}
}

// Undo locks the imported groups before any conversation, as a move does, so the two cannot deadlock.
func TestUndoWaitsForAGroupMoveInsteadOfDeadlocking(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	env.useGroups(t)
	env.mustRun(t)
	conversation, technical := env.conversation(t, "1"), env.group(t, "Technical").ID
	// Holding the contacts stops the undo after it has removed the conversations.
	hold, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx) //nolint:errcheck
	if _, err := hold.Exec(ctx, `SELECT 1 FROM contacts WHERE workspace_id=$1 FOR UPDATE`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	// The hold, the undo (its run lock and its transaction) and the move take four connections, which is all a small
	// pool has: the watcher brings its own.
	watch, err := pgx.ConnectConfig(ctx, env.pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close(ctx) //nolint:errcheck
	blocked := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var got int
			if err := watch.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got >= want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d backends wait for a lock, want %d", got, want)
			}
		}
	}
	undone, moved := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
		undone <- err
	}()
	blocked(1)
	go func() {
		target := &technical
		_, err := env.store().UpdateConversation(ctx, env.workspaceID, conversation, store.ConversationUpdate{Group: &target})
		moved <- err
	}()
	blocked(2)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-undone; err != nil {
		t.Fatalf("undo: %v", err)
	}
	// The move comes after the undo, so it may find nothing left to move, but neither is aborted.
	if err := <-moved; err != nil && strings.Contains(err.Error(), "deadlock") {
		t.Fatalf("move: %v", err)
	}
}

// A dry run counts an archived ticket in its group, before and after the account was imported.
func TestADryRunCountsArchivedTicketsInTheirGroups(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	counted := func() {
		t.Helper()
		report, err := env.run(t, context.Background(), func(options *freshdesk.Options) { options.DryRun = true })
		if err != nil {
			t.Fatal(err)
		}
		if got := reportGroup(t, report, "Billing"); got.TicketsSource != 2 {
			t.Fatalf("Billing = %+v, want tickets 1 and the archived 3", got)
		}
	}
	counted()
	env.mustRun(t)
	counted()
}

// Waiting people say whether Freshdesk had them as inactive at the last run.
func TestWaitingPeopleSayTheyAreInactiveAtFreshdesk(t *testing.T) {
	env := newImportEnv(t)
	env.useGroups(t)
	inactive := func() bool {
		t.Helper()
		waiting := env.group(t, "Billing").Waiting
		if len(waiting) != 1 || waiting[0].Email != "bob@old.example" {
			t.Fatalf("waiting = %+v", waiting)
		}
		return waiting[0].InactiveAtSource
	}
	env.mustRun(t)
	if !inactive() {
		t.Fatal("bob is inactive in the fixtures")
	}
	env.fake.mu.Lock()
	env.fake.activeAgents = map[float64]bool{102: true}
	env.fake.mu.Unlock()
	requireOK(t, env.mustRun(t))
	if inactive() {
		t.Fatal("a rerun did not take him as active again")
	}
}
