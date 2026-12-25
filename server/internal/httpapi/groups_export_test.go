package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// The export keeps every group (archived ones too) with its members, those removed and those waiting for
// an account, the group of every conversation and of every rule, and nothing of another workspace.
func TestTheExportHoldsGroupsMembersAndEachConversationsGroup(t *testing.T) {
	d := newGroupDesk(t, "Group Export")
	_, annID := d.member("ann")
	_, boID := d.member("bo")
	billing := d.group("Billing", annID, boID)
	old := d.group("Old")
	d.do(http.MethodPatch, "/api/v1/groups/"+billing.ID, map[string]any{"remove_agent_ids": []string{boID}}, http.StatusOK)
	first, second, third := d.conversation("First"), d.conversation("Second"), d.conversation("Third")
	d.put(first, billing.ID)
	d.put(second, billing.ID)
	d.patch(second, map[string]any{"group_id": nil})
	d.archive(old.ID)
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO agent_group_waiting(workspace_id,group_id,source,external_id,name,email,inactive_at_source)
		SELECT workspace_id,id,'freshdesk:account:1','501','Cy','cy@example.com',true FROM agent_groups WHERE id=$1`, billing.ID); err != nil {
		t.Fatal(err)
	}
	addRule(t, d.api, d.admin, map[string]any{"name": "Billing mail", "conditions": []map[string]any{{"field": "subject", "value": "invoice"}},
		"actions": map[string]any{"group_id": billing.ID}})
	other := groupDeskOn(t, d.api, d.service, d.pool, "Group Export Other")
	theirs := other.group("Theirs")

	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", response.Code, response.Body.String())
	}
	entries := unzip(t, response.Body.Bytes())
	groups := map[string]map[string]any{}
	for _, group := range ndjsonLines(t, entries["groups.ndjson"]) {
		groups[group["id"].(string)] = group
	}
	if len(groups) != 2 || groups[theirs.ID] != nil || groups[old.ID]["archived_at"] == nil {
		t.Fatalf("groups.ndjson = %v", groups)
	}
	members := map[string]map[string]any{}
	for _, item := range groups[billing.ID]["members"].([]any) {
		member := item.(map[string]any)
		members[member["agent_id"].(string)] = member
	}
	if len(members) != 2 || members[annID]["removed_at"] != nil || members[boID]["removed_at"] == nil || members[annID]["source"] != "person" {
		t.Fatalf("members = %v", members)
	}
	waiting := groups[billing.ID]["waiting"].([]any)
	if len(waiting) != 1 || waiting[0].(map[string]any)["email"] != "cy@example.com" || waiting[0].(map[string]any)["external_id"] != "501" || waiting[0].(map[string]any)["inactive_at_source"] != true {
		t.Fatalf("waiting = %v", waiting)
	}
	if list, ok := groups[old.ID]["members"].([]any); !ok || len(list) != 0 {
		t.Fatalf("members of an empty group = %v", groups[old.ID]["members"])
	}
	var manifest struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil || manifest.Counts["groups"] != 2 {
		t.Fatalf("manifest counts = %v, %v", manifest.Counts, err)
	}
	held := map[string][2]any{}
	for _, conversation := range ndjsonLines(t, entries["conversations.ndjson"]) {
		held[conversation["id"].(string)] = [2]any{conversation["group_id"], conversation["group_source"]}
	}
	want := map[string][2]any{first: {billing.ID, "person"}, second: {nil, "person"}, third: {nil, nil}}
	for id, group := range want {
		if held[id] != group {
			t.Fatalf("conversation %s = %v, want %v", id, held[id], group)
		}
	}
	rules := ndjsonLines(t, entries["arrival-rules.ndjson"])
	if len(rules) != 1 || rules[0]["group_id"] != billing.ID {
		t.Fatalf("arrival-rules.ndjson = %v", rules)
	}
}
