package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/colliedesk/colliedesk/server/internal/timerules"
)

// Groups (#442, docs/user/groups.md) through the API.

type groupDesk struct {
	t       *testing.T
	api     http.Handler
	pool    *pgxpool.Pool
	service *auth.Service
	admin   string
	slug    string
}

func newGroupDesk(t *testing.T, name string) *groupDesk {
	t.Helper()
	api, service, pool := testAPIWithPool(t)
	return groupDeskOn(t, api, service, pool, name)
}

func groupDeskOn(t *testing.T, api http.Handler, service *auth.Service, pool *pgxpool.Pool, name string) *groupDesk {
	t.Helper()
	slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	return &groupDesk{t: t, api: api, pool: pool, service: service, slug: slug,
		admin: createSession(t, api, service, name, "admin@"+slug+".example.com")}
}

type deskGroup struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Mine        bool    `json:"mine"`
	ArchivedAt  *string `json:"archived_at"`
	MemberCount int     `json:"member_count"`
	Members     []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Email  string `json:"email"`
		Active bool   `json:"active"`
	} `json:"members"`
	OpenConversations *int   `json:"open_conversations"`
	Conversations     *int   `json:"conversations"`
	UpdatedAt         string `json:"updated_at"`
}

func (g deskGroup) memberIDs() []string {
	ids := make([]string, len(g.Members))
	for i, member := range g.Members {
		ids[i] = member.ID
	}
	slices.Sort(ids)
	return ids
}

type groupedConversation struct {
	ID         string  `json:"id"`
	Subject    string  `json:"subject"`
	Status     string  `json:"status"`
	AssigneeID *string `json:"assignee_id"`
	Group      *struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Archived bool   `json:"archived"`
	} `json:"group"`
	ArrivalRules []groupRuleRun `json:"arrival_rules"`
	TimeRules    []groupRuleRun `json:"time_rules"`
}

type groupRuleRun struct {
	Applied []map[string]any `json:"applied"`
	Skipped []map[string]any `json:"skipped"`
}

// group is the name of its group, "-" without one.
func (c groupedConversation) group() string {
	if c.Group == nil {
		return "-"
	}
	return c.Group.Name
}

func (c groupedConversation) assignee() string {
	if c.AssigneeID == nil {
		return "-"
	}
	return *c.AssigneeID
}

func actionNames(applied []map[string]any) string {
	names := make([]string, len(applied))
	for i, action := range applied {
		names[i] = fmt.Sprint(action["action"])
	}
	return strings.Join(names, ",")
}

// do sends a call as the admin and refuses any status but want.
func (d *groupDesk) do(method, path string, body any, want int) string {
	d.t.Helper()
	return d.as(d.admin, method, path, body, want)
}

func (d *groupDesk) as(token, method, path string, body any, want int) string {
	d.t.Helper()
	response := request(d.t, d.api, method, path, body, token, nil)
	if response.Code != want {
		d.t.Fatalf("%s %s %v = %d %s, want %d", method, path, body, response.Code, response.Body.String(), want)
	}
	return response.Body.String()
}

func decodeText[T any](t *testing.T, raw string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return value
}

// member invites a person with the Agent role and returns their session and id.
func (d *groupDesk) member(name string) (string, string) {
	d.t.Helper()
	token := joinAsAgent(d.t, d.api, d.admin, name+"@"+d.slug+".example.com")
	return token, agentID(d.t, d.api, token)
}

func (d *groupDesk) group(name string, members ...string) deskGroup {
	d.t.Helper()
	body := map[string]any{"name": name}
	if len(members) > 0 {
		body["agent_ids"] = members
	}
	return decodeText[deskGroup](d.t, d.do(http.MethodPost, "/api/v1/groups", body, http.StatusCreated))
}

func (d *groupDesk) groupsAs(token, query string) []deskGroup {
	d.t.Helper()
	return decodeText[struct {
		Items []deskGroup `json:"items"`
	}](d.t, d.as(token, http.MethodGet, "/api/v1/groups"+query, nil, http.StatusOK)).Items
}

func (d *groupDesk) groups(query string) []deskGroup {
	d.t.Helper()
	return d.groupsAs(d.admin, query)
}

func (d *groupDesk) one(id string) deskGroup {
	d.t.Helper()
	for _, group := range d.groups("?counts=true") {
		if group.ID == id {
			return group
		}
	}
	d.t.Fatalf("group %s is not listed", id)
	return deskGroup{}
}

// change PATCHes a group as last read.
func (d *groupDesk) change(id string, body map[string]any, want int) string {
	d.t.Helper()
	body["updated_at"] = d.one(id).UpdatedAt
	return d.do(http.MethodPatch, "/api/v1/groups/"+id, body, want)
}

func (d *groupDesk) archive(id string) {
	d.t.Helper()
	d.change(id, map[string]any{"archived": true}, http.StatusOK)
}

func (d *groupDesk) conversation(subject string) string {
	d.t.Helper()
	contact := create(d.t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": subject,
		"email": strings.ReplaceAll(strings.ToLower(subject), " ", "-") + "@customer.example.com"})
	return create(d.t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject})
}

func (d *groupDesk) patch(id string, body map[string]any) groupedConversation {
	d.t.Helper()
	return decodeText[groupedConversation](d.t, d.do(http.MethodPatch, "/api/v1/conversations/"+id, body, http.StatusOK))
}

func (d *groupDesk) put(conversation, group string) groupedConversation {
	d.t.Helper()
	return d.patch(conversation, map[string]any{"group_id": group})
}

func (d *groupDesk) read(id string) groupedConversation {
	d.t.Helper()
	return decodeText[groupedConversation](d.t, d.do(http.MethodGet, "/api/v1/conversations/"+id, nil, http.StatusOK))
}

// listed is the sorted subjects the list shows the caller for a query.
func (d *groupDesk) listed(token, query string) string {
	d.t.Helper()
	page := decodeText[struct {
		Items []groupedConversation `json:"items"`
	}](d.t, d.as(token, http.MethodGet, "/api/v1/conversations?"+query, nil, http.StatusOK))
	subjects := make([]string, len(page.Items))
	for i, item := range page.Items {
		subjects[i] = item.Subject
	}
	slices.Sort(subjects)
	return strings.Join(subjects, ",")
}

func TestAGroupIsMadeWithItsMembersInOneCall(t *testing.T) {
	d := newGroupDesk(t, "Group Make")
	_, ann := d.member("ann")
	_, bo := d.member("bo")
	body := map[string]any{"name": " Billing ", "description": "Invoices and refunds", "agent_ids": []string{ann, bo}}
	post := func() (int, string) {
		request := newRequest(t, http.MethodPost, "/api/v1/groups", body, d.admin, nil)
		request.Header.Set("Idempotency-Key", "make-billing")
		response := serve(d.api, request)
		return response.Code, response.Body.String()
	}
	code, raw := post()
	if code != http.StatusCreated {
		t.Fatalf("POST = %d %s", code, raw)
	}
	group := decodeText[deskGroup](t, raw)
	want := []string{ann, bo}
	slices.Sort(want)
	if group.Name != "Billing" || group.Description != "Invoices and refunds" || group.MemberCount != 2 || group.Mine ||
		!slices.Equal(group.memberIDs(), want) || group.Members[0].Name == "" || group.Members[0].Email == "" || !group.Members[0].Active {
		t.Fatalf("group = %+v", group)
	}
	// The same key again answers with the same group and stores nothing.
	if code, raw := post(); code != http.StatusOK || decodeText[deskGroup](t, raw).ID != group.ID {
		t.Fatalf("replay = %d %s", code, raw)
	}
	if got := d.groups(""); len(got) != 1 || got[0].ID != group.ID {
		t.Fatalf("list = %+v", got)
	}
	// A name is taken once, ignoring case; an unknown agent or an empty name stores nothing.
	if raw := d.do(http.MethodPost, "/api/v1/groups", map[string]any{"name": "billing"}, http.StatusConflict); !strings.Contains(raw, "group_name_taken") {
		t.Fatalf("taken = %s", raw)
	}
	for _, bad := range []map[string]any{
		{"name": "  "}, {"name": strings.Repeat("x", 81)}, {"name": "Tech", "description": strings.Repeat("x", 501)},
		{"name": "Tech", "agent_ids": []string{"2f0c1c9e-6a3b-4a0d-9e1b-0d6b2a9c7b11"}}, {"name": "Tech", "agent_ids": []string{"nobody"}},
	} {
		d.do(http.MethodPost, "/api/v1/groups", bad, http.StatusBadRequest)
	}
	if got := d.groups(""); len(got) != 1 {
		t.Fatalf("after refusals = %+v", got)
	}
	// People are added and removed without updated_at; renaming needs it, and a stale one changes nothing.
	after := decodeText[deskGroup](t, d.do(http.MethodPatch, "/api/v1/groups/"+group.ID, map[string]any{"remove_agent_ids": []string{bo}}, http.StatusOK))
	if after.MemberCount != 1 || after.Members[0].ID != ann {
		t.Fatalf("after removing = %+v", after)
	}
	d.do(http.MethodPatch, "/api/v1/groups/"+group.ID, map[string]any{"name": "Accounts"}, http.StatusBadRequest)
	d.change(group.ID, map[string]any{"name": "Accounts", "description": ""}, http.StatusOK)
	if raw := d.do(http.MethodPatch, "/api/v1/groups/"+group.ID, map[string]any{"name": "Money", "updated_at": group.UpdatedAt}, http.StatusConflict); !strings.Contains(raw, "changed_elsewhere") {
		t.Fatalf("stale = %s", raw)
	}
	if got := d.one(group.ID); got.Name != "Accounts" || got.Description != "" {
		t.Fatalf("renamed = %+v", got)
	}
	// A workspace keeps at most 100 groups in use.
	for i := range 99 {
		d.group(fmt.Sprintf("Group %03d", i))
	}
	if raw := d.do(http.MethodPost, "/api/v1/groups", map[string]any{"name": "One too many"}, http.StatusConflict); !strings.Contains(raw, "group_limit") {
		t.Fatalf("limit = %s", raw)
	}
}

func TestMovingToAGroupUnassignsSomeoneOutsideIt(t *testing.T) {
	d := newGroupDesk(t, "Group Move")
	_, inside := d.member("inside")
	_, outside := d.member("outside")
	billing := d.group("Billing", inside)
	empty := d.group("Empty")

	cases := []struct {
		name, status, assignee string
		change                 map[string]any
		wantAssignee           string
		unassigned             bool
	}{
		{"open outside", "open", outside, map[string]any{"group_id": billing.ID}, "-", true},
		{"pending outside", "pending", outside, map[string]any{"group_id": billing.ID}, "-", true},
		{"resolved outside keeps who handled it", "resolved", outside, map[string]any{"group_id": billing.ID}, outside, false},
		{"closed outside keeps who handled it", "closed", outside, map[string]any{"group_id": billing.ID}, outside, false},
		{"resolved in the same call", "open", outside, map[string]any{"group_id": billing.ID, "status": "resolved"}, outside, false},
		{"a member stays", "open", inside, map[string]any{"group_id": billing.ID}, inside, false},
		{"a group with no one", "open", outside, map[string]any{"group_id": empty.ID}, outside, false},
		{"the call names the assignee", "open", inside, map[string]any{"group_id": billing.ID, "assignee_id": outside}, outside, false},
		{"no one assigned", "open", "", map[string]any{"group_id": billing.ID}, "-", false},
	}
	start := func(subject, status, assignee string) string {
		id := d.conversation(subject)
		body := map[string]any{"status": status}
		if assignee != "" {
			body["assignee_id"] = assignee
		}
		d.patch(id, body)
		return id
	}

	t.Run("one", func(t *testing.T) {
		for _, c := range cases {
			id := start("one "+c.name, c.status, c.assignee)
			got := d.patch(id, c.change)
			if got.assignee() != c.wantAssignee || got.Group == nil {
				t.Errorf("%s: assignee=%s group=%s, want %s", c.name, got.assignee(), got.group(), c.wantAssignee)
			}
		}
	})

	t.Run("bulk", func(t *testing.T) {
		for _, c := range cases {
			id := start("bulk "+c.name, c.status, c.assignee)
			result := decodeText[struct {
				Updated    int `json:"updated"`
				Unassigned int `json:"unassigned"`
			}](t, d.do(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{id}, "changes": c.change}, http.StatusOK))
			got := d.read(id)
			want := 0
			if c.unassigned {
				want = 1
			}
			if got.assignee() != c.wantAssignee || got.Group == nil || result.Unassigned != want {
				t.Errorf("%s: assignee=%s group=%s unassigned=%d, want %s and %d", c.name, got.assignee(), got.group(), result.Unassigned, c.wantAssignee, want)
			}
		}
	})

	// Out of every group, and setting the group it is already in, change no assignee.
	t.Run("no change of group", func(t *testing.T) {
		id := start("stays", "open", "")
		d.put(id, billing.ID)
		d.patch(id, map[string]any{"assignee_id": outside})
		if got := d.put(id, billing.ID); got.assignee() != outside {
			t.Errorf("the same group again: assignee=%s", got.assignee())
		}
		if got := d.patch(id, map[string]any{"group_id": nil}); got.assignee() != outside || got.Group != nil {
			t.Errorf("out of the group: assignee=%s group=%s", got.assignee(), got.group())
		}
	})

	t.Run("rule", func(t *testing.T) {
		worker := timerules.Worker{Store: store.New(d.pool)}
		response := request(t, d.api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "Waiting → Billing", "trigger": "time",
			"wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"group_id": billing.ID}}, d.admin, nil)
		if response.Code != http.StatusCreated {
			t.Fatalf("rule = %d %s", response.Code, response.Body.String())
		}
		secret := connectEmail(t, d.api, d.admin, "support@"+d.slug+".example.com")
		mailed := func(id, status, assignee string) string {
			conversation := mailIn(t, d.api, secret, id, []string{"From: " + id + "@customer.example", "Subject: " + id}, "x")
			body := map[string]any{"assignee_id": assignee}
			if status != "open" {
				body["status"] = status
			}
			d.patch(conversation, body)
			return conversation
		}
		gone := mailed("rule-outside", "open", outside)
		kept := mailed("rule-inside", "open", inside)
		if _, err := worker.RunOnce(context.Background(), time.Now().Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		got := d.read(gone)
		if got.assignee() != "-" || got.group() != "Billing" || len(got.TimeRules) != 1 || actionNames(got.TimeRules[0].Applied) != "group,unassign" {
			t.Fatalf("outside: assignee=%s group=%s runs=%+v", got.assignee(), got.group(), got.TimeRules)
		}
		if raw := fmt.Sprint(got.TimeRules[0].Applied); !strings.Contains(raw, "Billing") || !strings.Contains(raw, outside) {
			t.Fatalf("the run names neither the group nor the person: %s", raw)
		}
		if got := d.read(kept); got.assignee() != inside || got.group() != "Billing" || len(got.TimeRules) != 1 || actionNames(got.TimeRules[0].Applied) != "group" {
			t.Fatalf("member: assignee=%s group=%s runs=%+v", got.assignee(), got.group(), got.TimeRules)
		}
	})

	// Someone taken out of a group is outside it, and it is no longer one of theirs.
	t.Run("removed member", func(t *testing.T) {
		token, left := d.member("left")
		returns := d.group("Returns", left, inside)
		d.do(http.MethodPatch, "/api/v1/groups/"+returns.ID, map[string]any{"remove_agent_ids": []string{left}}, http.StatusOK)
		id := start("removed", "open", left)
		if got := d.put(id, returns.ID); got.assignee() != "-" {
			t.Errorf("a removed member kept the conversation: assignee=%s", got.assignee())
		}
		if raw := d.as(token, http.MethodGet, "/api/v1/conversations?group=mine", nil, http.StatusOK); strings.Contains(raw, id) {
			t.Errorf("group=mine lists a group they were removed from: %s", raw)
		}
	})

	// A rule that names someone deactivated assigns no one.
	t.Run("rule that names someone deactivated", func(t *testing.T) {
		desk := groupDeskOn(t, d.api, d.service, d.pool, "Group Rule Gone")
		_, member := desk.member("member")
		_, outsider := desk.member("outsider")
		_, gone := desk.member("gone")
		technical := desk.group("Technical", member)
		response := request(t, desk.api, http.MethodPost, "/api/v1/rules", map[string]any{"name": "Waiting → Technical", "trigger": "time",
			"wait": map[string]any{"state": "waiting_on_team", "hours": 1}, "actions": map[string]any{"group_id": technical.ID, "assignee_id": gone}}, desk.admin, nil)
		if response.Code != http.StatusCreated {
			t.Fatalf("rule = %d %s", response.Code, response.Body.String())
		}
		desk.do(http.MethodPatch, "/api/v1/agents/"+gone, map[string]any{"active": false}, http.StatusOK)
		secret := connectEmail(t, desk.api, desk.admin, "support@"+desk.slug+".example.com")
		conversation := mailIn(t, desk.api, secret, "gone-1", []string{"From: a@customer.example", "Subject: gone"}, "x")
		desk.patch(conversation, map[string]any{"assignee_id": outsider})
		worker := timerules.Worker{Store: store.New(desk.pool)}
		if _, err := worker.RunOnce(context.Background(), time.Now().Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if got := desk.read(conversation); got.assignee() != "-" || got.group() != "Technical" {
			t.Fatalf("assignee=%s group=%s runs=%+v", got.assignee(), got.group(), got.TimeRules)
		}
	})

	// A rule that names an assignee keeps that person, a member or not.
	t.Run("rule that assigns", func(t *testing.T) {
		desk := groupDeskOn(t, d.api, d.service, d.pool, "Group Rule Assign")
		_, member := desk.member("member")
		_, other := desk.member("other")
		technical := desk.group("Technical", member)
		addRule(t, desk.api, desk.admin, map[string]any{"name": "Both", "conditions": []map[string]any{{"field": "subject", "value": "both"}},
			"actions": map[string]any{"group_id": technical.ID, "assignee_id": other}})
		secret := connectEmail(t, desk.api, desk.admin, "support@"+desk.slug+".example.com")
		opened := mailIn(t, desk.api, secret, "both-1", []string{"From: a@customer.example", "Subject: both"}, "x")
		got := desk.read(opened)
		if got.assignee() != other || got.group() != "Technical" || len(got.ArrivalRules) != 1 || actionNames(got.ArrivalRules[0].Applied) != "group,assign" {
			t.Fatalf("assignee=%s group=%s runs=%+v", got.assignee(), got.group(), got.ArrivalRules)
		}
	})
}

func TestAGroupInATrashedRuleOrViewCannotBeDeleted(t *testing.T) {
	d := newGroupDesk(t, "Group Trash")
	inView := d.group("In view")
	inRule := d.group("In rule")
	view := create(t, d.api, d.admin, "/api/v1/saved-views", map[string]any{"name": "Theirs", "scope": "shared", "filters": map[string]any{"group": []string{inView.ID}}})
	rule := addRule(t, d.api, d.admin, map[string]any{"name": "Route", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"group_id": inRule.ID}})
	refused := func() {
		for _, id := range []string{inView.ID, inRule.ID} {
			if raw := d.do(http.MethodDelete, "/api/v1/groups/"+id, nil, http.StatusConflict); !strings.Contains(raw, "group_in_use") {
				t.Fatalf("delete = %s", raw)
			}
		}
	}
	refused()
	d.do(http.MethodDelete, "/api/v1/saved-views/"+view, nil, http.StatusOK)
	d.do(http.MethodDelete, "/api/v1/rules/"+rule.ID, nil, http.StatusOK)
	refused()
}

func TestOnlyANeverUsedGroupCanBeDeleted(t *testing.T) {
	d := newGroupDesk(t, "Group Delete")
	_, ann := d.member("ann")
	unused := d.group("Unused", ann)
	used := d.group("Used")
	conversation := d.conversation("Held")
	d.put(conversation, used.ID)
	d.do(http.MethodDelete, "/api/v1/groups/"+used.ID, nil, http.StatusConflict)
	d.do(http.MethodDelete, "/api/v1/groups/"+unused.ID, nil, http.StatusNoContent)
	d.do(http.MethodDelete, "/api/v1/groups/"+unused.ID, nil, http.StatusNotFound)
	d.do(http.MethodDelete, "/api/v1/groups/nothing", nil, http.StatusNotFound)
	if got := d.groups(""); len(got) != 1 || got[0].ID != used.ID {
		t.Fatalf("groups = %+v", got)
	}
	// Once nothing is in it, it can go.
	d.patch(conversation, map[string]any{"group_id": nil})
	d.do(http.MethodDelete, "/api/v1/groups/"+used.ID, nil, http.StatusNoContent)
}

func TestAnArchivedGroupKeepsItsConversationsAndComesBack(t *testing.T) {
	d := newGroupDesk(t, "Group Archive")
	group := d.group("Billing")
	open := d.conversation("Open one")
	done := d.conversation("Done one")
	d.put(open, group.ID)
	d.put(done, group.ID)
	d.patch(done, map[string]any{"status": "resolved"})
	if got := d.one(group.ID); got.Conversations == nil || *got.Conversations != 2 || got.OpenConversations == nil || *got.OpenConversations != 1 {
		t.Fatalf("counts = %+v", got)
	}
	d.archive(group.ID)
	if got := d.read(open); got.group() != "Billing" || !got.Group.Archived {
		t.Fatalf("conversation = %+v", got.Group)
	}
	if got := d.groups("?archived=false"); len(got) != 0 {
		t.Fatalf("in use = %+v", got)
	}
	if got := d.groups("?archived=true"); len(got) != 1 || got[0].ArchivedAt == nil {
		t.Fatalf("archived = %+v", got)
	}
	if got := d.listed(d.admin, "group="+group.ID); got != "Done one,Open one" {
		t.Fatalf("filtered = %s", got)
	}
	// Nothing new goes into it; the conversations it has can still be changed.
	other := d.conversation("Other")
	d.do(http.MethodPatch, "/api/v1/conversations/"+other, map[string]any{"group_id": group.ID}, http.StatusBadRequest)
	d.do(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{other}, "changes": map[string]any{"group_id": group.ID}}, http.StatusBadRequest)
	d.patch(open, map[string]any{"priority": "high"})
	d.patch(open, map[string]any{"group_id": group.ID})
	// Another group may take the name; then this one comes back only under another.
	again := d.group("Billing")
	if raw := d.change(group.ID, map[string]any{"archived": false}, http.StatusConflict); !strings.Contains(raw, "group_name_taken") {
		t.Fatalf("restore = %s", raw)
	}
	d.change(group.ID, map[string]any{"archived": false, "name": "Billing old"}, http.StatusOK)
	if got := d.one(group.ID); got.ArchivedAt != nil || got.Name != "Billing old" {
		t.Fatalf("restored = %+v", got)
	}
	d.put(other, group.ID)
	if again.ID == group.ID {
		t.Fatal("the name's new group is the old one")
	}
}

func TestGroupFiltersMineAndNone(t *testing.T) {
	d := newGroupDesk(t, "Group Filter")
	annToken, ann := d.member("ann")
	billing := d.group("Billing", ann)
	technical := d.group("Technical")
	sales := d.group("Sales", ann)
	for subject, group := range map[string]string{"B": billing.ID, "T": technical.ID, "S": sales.ID, "N": ""} {
		conversation := d.conversation(subject)
		if group != "" {
			d.put(conversation, group)
		}
	}
	for query, want := range map[string]string{
		"group=mine":                      "B,S",
		"group=none":                      "N",
		"group=mine,none":                 "B,N,S",
		"group=" + technical.ID:           "T",
		"group=" + technical.ID + ",none": "N,T",
		"":                                "B,N,S,T",
	} {
		if got := d.listed(annToken, query); got != want {
			t.Errorf("%q lists %s, want %s", query, got, want)
		}
	}
	// Someone in no group has none of their own.
	if got := d.listed(d.admin, "group=mine"); got != "" {
		t.Errorf("admin's own = %s", got)
	}
	if got := d.groupsAs(annToken, ""); len(got) != 3 || !got[0].Mine || !got[1].Mine || got[2].Mine {
		t.Errorf("mine = %+v", got)
	}
	// Counts and search take the filter too.
	counts := decodeText[struct {
		Counts map[string]int `json:"status_counts"`
	}](t, d.as(annToken, http.MethodGet, "/api/v1/conversations?group=mine&counts=true", nil, http.StatusOK))
	if counts.Counts["open"] != 2 {
		t.Errorf("counts = %v", counts.Counts)
	}
	if got := d.listed(annToken, "search=B&group=none"); got != "" {
		t.Errorf("search within no group = %s", got)
	}
	d.do(http.MethodGet, "/api/v1/conversations?group=2f0c1c9e-6a3b-4a0d-9e1b-0d6b2a9c7b11", nil, http.StatusBadRequest)
	d.do(http.MethodGet, "/api/v1/conversations?group=billing", nil, http.StatusBadRequest)
}

func TestAViewByGroupStillOpensAfterItIsArchived(t *testing.T) {
	d := newGroupDesk(t, "Group View")
	group := d.group("Billing")
	d.put(d.conversation("In billing"), group.ID)
	view := create(t, d.api, d.admin, "/api/v1/saved-views", map[string]any{"name": "Billing", "scope": "shared", "filters": map[string]any{"group": []string{group.ID}}})
	d.archive(group.ID)
	views := savedViewList(t, d.api, d.admin, "/api/v1/saved-views")
	if len(views) != 1 || views[0].ID != view || fmt.Sprint(views[0].Filters["group"]) != "["+group.ID+"]" {
		t.Fatalf("views = %+v", views)
	}
	if got := d.listed(d.admin, "group="+url.QueryEscape(group.ID)); got != "In billing" {
		t.Fatalf("listed = %s", got)
	}
	d.do(http.MethodPatch, "/api/v1/saved-views/"+view, map[string]any{"name": "Billing (old)", "updated_at": views[0].UpdatedAt}, http.StatusOK)
	// A view of a group that is not the workspace's is refused.
	d.do(http.MethodPost, "/api/v1/saved-views", map[string]any{"name": "Bad", "scope": "shared",
		"filters": map[string]any{"group": []string{"2f0c1c9e-6a3b-4a0d-9e1b-0d6b2a9c7b11"}}}, http.StatusBadRequest)
}

func TestARulePutsAConversationInAGroup(t *testing.T) {
	d := newGroupDesk(t, "Group Arrival")
	group := d.group("Billing")
	rule := addRule(t, d.api, d.admin, map[string]any{"name": "Invoices", "conditions": []map[string]any{{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"group_id": group.ID}})
	listed := decodeText[struct {
		Items []struct {
			ID      string `json:"id"`
			Actions struct {
				Group *struct {
					ID, Name string
					Archived bool
				} `json:"group"`
			} `json:"actions"`
			Warnings []string `json:"warnings"`
		} `json:"items"`
	}](t, d.do(http.MethodGet, "/api/v1/rules", nil, http.StatusOK))
	if len(listed.Items) != 1 || listed.Items[0].ID != rule.ID || listed.Items[0].Actions.Group == nil || listed.Items[0].Actions.Group.Name != "Billing" || len(listed.Items[0].Warnings) != 0 {
		t.Fatalf("rules = %+v", listed)
	}
	secret := connectEmail(t, d.api, d.admin, "support@"+d.slug+".example.com")
	opened := mailIn(t, d.api, secret, "i-1", []string{"From: a@customer.example", "Subject: Invoice 4"}, "x")
	got := d.read(opened)
	if got.group() != "Billing" || len(got.ArrivalRules) != 1 || actionNames(got.ArrivalRules[0].Applied) != "group" || !strings.Contains(fmt.Sprint(got.ArrivalRules[0].Applied), "Billing") {
		t.Fatalf("group=%s runs=%+v", got.group(), got.ArrivalRules)
	}
	// Taking the action away leaves a rule that needs another one.
	changeRule(t, d.api, d.admin, rule.ID, map[string]any{"actions": map[string]any{"group_id": nil, "priority": "high"}})
	later := mailIn(t, d.api, secret, "i-2", []string{"From: b@customer.example", "Subject: Invoice 5"}, "x")
	if got := d.read(later); got.group() != "-" {
		t.Fatalf("group = %s", got.group())
	}
	// A group of no one here is refused.
	d.do(http.MethodPost, "/api/v1/rules", map[string]any{"name": "Bad", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"group_id": "2f0c1c9e-6a3b-4a0d-9e1b-0d6b2a9c7b11"}}, http.StatusUnprocessableEntity)
}

func TestARuleSkipsAnArchivedGroup(t *testing.T) {
	d := newGroupDesk(t, "Group Skip")
	group := d.group("Billing")
	rule := addRule(t, d.api, d.admin, map[string]any{"name": "Route", "conditions": []map[string]any{{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"group_id": group.ID, "priority": "high"}})
	d.archive(group.ID)
	if got := ruleByID(t, d.api, d.admin, rule.ID); fmt.Sprint(got.Warnings) != "[group_archived]" {
		t.Fatalf("warnings = %v", got.Warnings)
	}
	secret := connectEmail(t, d.api, d.admin, "support@"+d.slug+".example.com")
	opened := mailIn(t, d.api, secret, "s-1", []string{"From: a@customer.example", "Subject: invoice"}, "x")
	got := d.read(opened)
	if got.group() != "-" || len(got.ArrivalRules) != 1 || actionNames(got.ArrivalRules[0].Applied) != "priority" || len(got.ArrivalRules[0].Skipped) != 1 ||
		got.ArrivalRules[0].Skipped[0]["action"] != "group" || got.ArrivalRules[0].Skipped[0]["reason"] != "group_archived" {
		t.Fatalf("group=%s runs=%+v", got.group(), got.ArrivalRules)
	}
	// A group archived while a rule that read it in use is acting takes no conversation.
	late := d.group("Returns")
	addRule(t, d.api, d.admin, map[string]any{"name": "Returns", "conditions": []map[string]any{{"field": "subject", "value": "return"}},
		"actions": map[string]any{"group_id": late.ID}})
	ctx := context.Background()
	hold, err := d.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx) //nolint:errcheck
	if _, err := hold.Exec(ctx, `UPDATE agent_groups SET archived_at=now() WHERE id=$1`, late.ID); err != nil {
		t.Fatal(err)
	}
	arrived := make(chan string, 1)
	go func() {
		arrived <- mailIn(t, d.api, secret, "s-2", []string{"From: b@customer.example", "Subject: return"}, "x")
	}()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var waiting int
		if err := d.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the rule never waited for the group")
		}
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := d.read(<-arrived); got.group() != "-" {
		t.Fatalf("moved into an archived group: %s", got.group())
	}
	// An archived group cannot be chosen for a rule.
	d.do(http.MethodPost, "/api/v1/rules", map[string]any{"name": "Again", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"group_id": group.ID}}, http.StatusUnprocessableEntity)
}

func TestADeactivatedMemberKeepsTheirGroupAndIsNotOffered(t *testing.T) {
	d := newGroupDesk(t, "Group Leave")
	_, ann := d.member("ann")
	group := d.group("Billing", ann)
	d.do(http.MethodPatch, "/api/v1/agents/"+ann, map[string]any{"active": false}, http.StatusOK)
	got := d.one(group.ID)
	if got.MemberCount != 1 || len(got.Members) != 1 || got.Members[0].Active {
		t.Fatalf("group = %+v", got)
	}
	// A group whose people all left has no one to unassign for.
	_, bo := d.member("bo")
	conversation := d.conversation("Kept")
	d.patch(conversation, map[string]any{"assignee_id": bo})
	if after := d.put(conversation, group.ID); after.assignee() != bo {
		t.Fatalf("assignee = %s", after.assignee())
	}
	d.do(http.MethodPatch, "/api/v1/agents/"+ann, map[string]any{"active": true}, http.StatusOK)
	if got := d.one(group.ID); len(got.Members) != 1 || !got.Members[0].Active {
		t.Fatalf("back = %+v", got)
	}
}

func TestSplittingKeepsTheGroupMergingDoesNotMoveIt(t *testing.T) {
	d := newGroupDesk(t, "Group Split")
	billing := d.group("Billing")
	technical := d.group("Technical")
	secret := connectEmail(t, d.api, d.admin, "support@"+d.slug+".example.com")
	move := moveDesk{api: d.api, admin: d.admin, secret: secret}
	printer, _ := move.mail(t, "From: kim@customer.example", "Subject: Printer", "Message-ID: <printer@customer.example>", "Printer")
	joined, second := move.mail(t, "From: kim@customer.example", "Subject: Re: Printer", "Message-ID: <scanner@customer.example>", "In-Reply-To: <printer@customer.example>", "Scanner")
	if joined != printer {
		t.Fatalf("the reply opened %s", joined)
	}
	invoice, invoiceMessage := move.mail(t, "From: kim@customer.example", "Subject: Invoice", "Message-ID: <invoice@customer.example>", "Invoice")
	d.put(printer, billing.ID)
	d.put(invoice, technical.ID)

	split := move.move(t, d.admin, printer, map[string]any{"message_ids": []string{second}, "to": map[string]any{"new": map[string]any{"subject": "Scanner"}}}, http.StatusOK)
	created := *split.Move.ToConversationID
	if got := d.read(created); got.group() != "Billing" {
		t.Fatalf("split group = %s", got.group())
	}
	var source string
	if err := d.pool.QueryRow(context.Background(), `SELECT group_source FROM conversations WHERE id=$1`, created).Scan(&source); err != nil || source != "split" {
		t.Fatalf("source = %q %v", source, err)
	}
	// Moving everything into another conversation joins them: each keeps its own group, and undoing
	// either move leaves both.
	merged := move.move(t, d.admin, invoice, map[string]any{"message_ids": []string{invoiceMessage}, "to": map[string]any{"conversation_id": printer}}, http.StatusOK)
	if got := d.read(printer); got.group() != "Billing" {
		t.Fatalf("target group = %s", got.group())
	}
	if got := d.read(invoice); got.group() != "Technical" {
		t.Fatalf("source group = %s", got.group())
	}
	for _, id := range []string{merged.Move.ID, split.Move.ID} {
		d.do(http.MethodPost, "/api/v1/message-moves/"+id+"/undo", nil, http.StatusOK)
	}
	if got := d.read(printer).group() + d.read(invoice).group() + d.read(created).group(); got != "BillingTechnicalBilling" {
		t.Fatalf("after undo = %s", got)
	}
}

func TestGroupNamesOfMembersNeedTeamRead(t *testing.T) {
	d := newGroupDesk(t, "Group Names")
	_, ann := d.member("ann")
	d.group("Billing", ann)
	reader := customToken(t, d.api, d.admin, "Reader", "conversations:read")
	raw := d.as(reader, http.MethodGet, "/api/v1/groups", nil, http.StatusOK)
	if strings.Contains(raw, "ann@") || strings.Contains(raw, ann) {
		t.Fatalf("a reader without team:read got people: %s", raw)
	}
	if got := d.groupsAs(reader, ""); len(got) != 1 || got[0].Members != nil || got[0].MemberCount != 1 || got[0].Name != "Billing" {
		t.Fatalf("groups = %+v", got)
	}
	// Making and changing a group answers without its people too.
	writer := customToken(t, d.api, d.admin, "Writer", "workspace:update")
	for _, raw := range []string{
		d.as(writer, http.MethodPost, "/api/v1/groups", map[string]any{"name": "Returns", "agent_ids": []string{ann}}, http.StatusCreated),
		d.as(writer, http.MethodPatch, "/api/v1/groups/"+d.groups("")[0].ID, map[string]any{"add_agent_ids": []string{ann}}, http.StatusOK),
	} {
		if strings.Contains(raw, "ann@") || strings.Contains(raw, ann) {
			t.Fatalf("a writer without team:read got people: %s", raw)
		}
	}
	team := customToken(t, d.api, d.admin, "Team reader", "conversations:read", "team:read")
	if got := d.groupsAs(team, ""); len(got[0].Members) != 1 || got[0].Members[0].ID != ann {
		t.Fatalf("groups = %+v", got)
	}
}

func TestGroupsNeverCrossWorkspaces(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	a := groupDeskOn(t, api, service, pool, "Group A")
	b := groupDeskOn(t, api, service, pool, "Group B")
	_, theirAgent := b.member("bea")
	theirs := b.group("Secret", theirAgent)
	theirConversation := b.conversation("Theirs")
	b.put(theirConversation, theirs.ID)
	mine := a.group("Mine")
	conversation := a.conversation("Ours")

	if got := a.groups("?counts=true"); len(got) != 1 || got[0].ID != mine.ID {
		t.Fatalf("A lists %+v", got)
	}
	a.do(http.MethodPatch, "/api/v1/groups/"+theirs.ID, map[string]any{"updated_at": theirs.UpdatedAt, "name": "Taken"}, http.StatusNotFound)
	a.do(http.MethodPatch, "/api/v1/groups/"+theirs.ID, map[string]any{"remove_agent_ids": []string{theirAgent}}, http.StatusNotFound)
	a.do(http.MethodDelete, "/api/v1/groups/"+theirs.ID, nil, http.StatusNotFound)
	// Another workspace's person joins no group of this one, at creation or later.
	a.do(http.MethodPost, "/api/v1/groups", map[string]any{"name": "Poach", "agent_ids": []string{theirAgent}}, http.StatusBadRequest)
	a.do(http.MethodPatch, "/api/v1/groups/"+mine.ID, map[string]any{"add_agent_ids": []string{theirAgent}}, http.StatusBadRequest)
	if got := a.one(mine.ID); got.MemberCount != 0 {
		t.Fatalf("mine = %+v", got)
	}
	// Their group is refused as one that does not exist, on every way in.
	refusal := a.do(http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"group_id": theirs.ID}, http.StatusBadRequest)
	unknown := a.do(http.MethodPatch, "/api/v1/conversations/"+conversation, map[string]any{"group_id": "2f0c1c9e-6a3b-4a0d-9e1b-0d6b2a9c7b11"}, http.StatusBadRequest)
	if withoutRequestID(refusal) != withoutRequestID(unknown) {
		t.Fatalf("another workspace's group answers %s, an unknown one %s", refusal, unknown)
	}
	a.do(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{conversation}, "changes": map[string]any{"group_id": theirs.ID}}, http.StatusBadRequest)
	a.do(http.MethodPatch, "/api/v1/conversations/"+theirConversation, map[string]any{"group_id": mine.ID}, http.StatusNotFound)
	a.do(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{theirConversation}, "changes": map[string]any{"group_id": mine.ID}}, http.StatusNotFound)
	a.do(http.MethodPost, "/api/v1/rules", map[string]any{"name": "Take", "conditions": []map[string]any{{"field": "subject", "value": "x"}},
		"actions": map[string]any{"group_id": theirs.ID}}, http.StatusUnprocessableEntity)
	a.do(http.MethodGet, "/api/v1/conversations?group="+theirs.ID, nil, http.StatusBadRequest)
	a.do(http.MethodPost, "/api/v1/saved-views", map[string]any{"name": "Theirs", "scope": "shared", "filters": map[string]any{"group": []string{theirs.ID}}}, http.StatusBadRequest)
	if got := a.listed(a.admin, "group=none"); got != "Ours" {
		t.Fatalf("A without a group = %s", got)
	}
	if got := b.one(theirs.ID); got.Name != "Secret" || got.MemberCount != 1 || *got.Conversations != 1 {
		t.Fatalf("B's group = %+v", got)
	}
	if got := b.read(theirConversation); got.group() != "Secret" {
		t.Fatalf("B's conversation = %s", got.group())
	}
}

func TestGroupsNeedTheirPermissions(t *testing.T) {
	d := newGroupDesk(t, "Group Perms")
	group := d.group("Billing")
	conversation := d.conversation("Perms")
	reader := customToken(t, d.api, d.admin, "Reader", "conversations:read")
	agent, _ := d.member("agent")
	for name, call := range map[string]struct {
		token, method, path string
		body                any
		want                int
	}{
		"a reader lists":        {reader, http.MethodGet, "/api/v1/groups", nil, http.StatusOK},
		"a reader moves none":   {reader, http.MethodPatch, "/api/v1/conversations/" + conversation, map[string]any{"group_id": group.ID}, http.StatusForbidden},
		"an agent adds none":    {agent, http.MethodPost, "/api/v1/groups", map[string]any{"name": "X"}, http.StatusForbidden},
		"an agent changes none": {agent, http.MethodPatch, "/api/v1/groups/" + group.ID, map[string]any{"updated_at": group.UpdatedAt, "name": "X"}, http.StatusForbidden},
		"an agent deletes none": {agent, http.MethodDelete, "/api/v1/groups/" + group.ID, nil, http.StatusForbidden},
		"an agent moves":        {agent, http.MethodPatch, "/api/v1/conversations/" + conversation, map[string]any{"group_id": group.ID}, http.StatusOK},
		"no session reads none": {"", http.MethodGet, "/api/v1/groups", nil, http.StatusUnauthorized},
	} {
		if response := request(t, d.api, call.method, call.path, call.body, call.token, nil); response.Code != call.want {
			t.Errorf("%s: %d %s, want %d", name, response.Code, response.Body.String(), call.want)
		}
	}
}
