package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The export keeps every field (archived ones and options included) and every value of every
// conversation, a cleared one too, and nothing of another workspace.
func TestTheExportHoldsEveryFieldValue(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Field Export", "admin@field-export.example.com")
	d := &fieldDesk{t: t, api: api, pool: pool, admin: admin}
	order := d.field("Order number", "number", true)
	plan := d.field("Plan", "dropdown", false, "Free", "Pro")
	old := d.field("Old", "text", false)
	first, second := d.conversation("First ticket"), d.conversation("Second ticket")
	d.set(first, "", map[string]any{order.ID: "123456789012345678", plan.ID: "Pro", old.ID: "kept"}, http.StatusOK)
	d.set(second, "", map[string]any{plan.ID: "Free"}, http.StatusOK)
	d.set(second, "", map[string]any{plan.ID: nil}, http.StatusOK)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+old.ID, map[string]any{"archived": true, "updated_at": old.UpdatedAt}, http.StatusOK)

	otherAdmin := createSession(t, api, service, "Field Export Other", "admin@field-export-other.example.com")
	other := &fieldDesk{t: t, api: api, pool: pool, admin: otherAdmin}
	theirs := other.field("Theirs", "text", false)

	response := request(t, api, http.MethodGet, "/api/v1/export", nil, admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", response.Code, response.Body.String())
	}
	entries := unzip(t, response.Body.Bytes())
	fields := ndjsonLines(t, entries["conversation-fields.ndjson"])
	byID := map[string]map[string]any{}
	for _, field := range fields {
		byID[field["id"].(string)] = field
	}
	if len(fields) != 3 || byID[theirs.ID] != nil {
		t.Fatalf("conversation-fields.ndjson = %v", fields)
	}
	if byID[order.ID]["required_on_close"] != true || byID[order.ID]["type"] != "number" || byID[old.ID]["archived_at"] == nil {
		t.Fatalf("fields = %v", fields)
	}
	options := byID[plan.ID]["options"].([]any)
	if len(options) != 2 || options[0].(map[string]any)["label"] != "Free" || options[1].(map[string]any)["label"] != "Pro" {
		t.Fatalf("options = %v", options)
	}
	var manifest struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(entries["manifest.json"], &manifest); err != nil || manifest.Counts["conversation_fields"] != 3 {
		t.Fatalf("manifest counts = %v, %v", manifest.Counts, err)
	}

	values := map[string]map[string]any{}
	for _, conversation := range ndjsonLines(t, entries["conversations.ndjson"]) {
		held := map[string]any{}
		for _, item := range conversation["fields"].([]any) {
			value := item.(map[string]any)
			if value["source"] != "person" || value["updated_at"] == nil || value["updated_by_agent_id"] == nil {
				t.Fatalf("value = %v", value)
			}
			held[value["name"].(string)] = value["value"]
		}
		values[conversation["id"].(string)] = held
	}
	if got := values[first]; len(got) != 3 || got["Order number"] != "123456789012345678" || got["Plan"] != "Pro" || got["Old"] != "kept" {
		t.Fatalf("first = %v", got)
	}
	// Cleared here: the row says so.
	if got := values[second]; len(got) != 1 || got["Plan"] != nil {
		t.Fatalf("second = %v", got)
	}
}
