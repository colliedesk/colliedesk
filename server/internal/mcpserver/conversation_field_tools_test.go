package mcpserver_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// asJSON is a tool's structured answer as text, to look for words in it.
func asJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// An agent defines fields, finds out what stops a resolve and fills it in, by names alone.
func TestAnAgentWorksConversationFieldsByName(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Field Tools", "admin@field-tools.example.com")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@customer.example.com"}, w.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Broken desk"}, w.admin)
	other := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Other"}, w.admin)
	// An admin's token: defining fields takes workspace:update.
	agent := e.connect(w.adminTier, "")

	ask := func(tool string, arguments map[string]any) string {
		t.Helper()
		return asJSON(t, e.ok(agent, tool, arguments))
	}
	refused := func(tool string, arguments map[string]any, words ...string) {
		t.Helper()
		failure := e.fails(agent, tool, arguments)
		for _, word := range words {
			if !strings.Contains(failure, word) {
				t.Fatalf("%s %v = %q, want it to say %q", tool, arguments, failure, word)
			}
		}
	}

	ask("colliedesk_conversation_field_save", map[string]any{"action": "create", "name": "Order number", "type": "text", "required_on_close": true})
	ask("colliedesk_conversation_field_save", map[string]any{"action": "create", "name": "Product", "type": "dropdown", "required_on_close": true, "options": []string{"Desk", "Chair"}})
	listed := ask("colliedesk_conversation_fields_list", map[string]any{})
	for _, word := range []string{`"Order number"`, `"dropdown"`, `"Chair"`, `"required_on_close":true`} {
		if !strings.Contains(listed, word) {
			t.Fatalf("list = %s, want %s", listed, word)
		}
	}

	// The refused resolve names what is missing and how to fill it in one call.
	refused("colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "status": "resolved"},
		"Order number (text)", "Product (dropdown: Desk, Chair)", "colliedesk_conversation_update", "fields")
	refused("colliedesk_reply_send", map[string]any{"conversation_id": conversation, "body": "Done.", "seen_reply_number": 0, "status": "resolved"},
		"Nothing was sent", "Order number")
	if got := ask("colliedesk_conversation_get", map[string]any{"conversation_id": conversation}); !strings.Contains(got, `"missing_to_close":["Order number","Product"]`) {
		t.Fatalf("get = %s", got)
	}
	refused("colliedesk_conversations_bulk_update", map[string]any{"conversation_ids": []string{conversation, other}, "status": "resolved"}, "Order number")
	refused("colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "fields": map[string]any{"Order no": "1"}}, "Order number", "Product")
	refused("colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "fields": map[string]any{"Product": "Table"}}, "Desk", "Chair")

	ask("colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "status": "resolved", "fields": map[string]any{"order number": "A-12", "Product": "chair"}})
	read := ask("colliedesk_conversation_get", map[string]any{"conversation_id": conversation})
	for _, word := range []string{`"name":"Order number","value":"A-12"`, `"value":"Chair"`, `"status":"resolved"`} {
		if !strings.Contains(read, word) {
			t.Fatalf("get = %s, want %s", read, word)
		}
	}

	// Search by the field's name, in one call.
	if got := ask("colliedesk_inbox_search", map[string]any{"fields": []map[string]any{{"name": "product", "is": "chair"}}}); !strings.Contains(got, `"count":1`) {
		t.Fatalf("search by option = %s", got)
	}
	if got := ask("colliedesk_inbox_search", map[string]any{"fields": []map[string]any{{"name": "Order number", "none": true}}}); !strings.Contains(got, `"count":1`) {
		t.Fatalf("search by empty = %s", got)
	}
	if got := ask("colliedesk_inbox_search", map[string]any{"fields": []map[string]any{{"name": "Order number", "is": "a-12"}}}); !strings.Contains(got, `"count":1`) {
		t.Fatalf("search by text = %s", got)
	}
	refused("colliedesk_inbox_search", map[string]any{"fields": []map[string]any{{"name": "Nope", "any": true}}}, "Order number")

	// Editing by name: add and rename options, then archive, restore and delete.
	edited := ask("colliedesk_conversation_field_save", map[string]any{"action": "edit", "field": "Product", "add_options": []string{"Lamp"},
		"rename_options": map[string]any{"Chair": "Office chair"}, "archive_options": []string{"Desk"}})
	for _, word := range []string{`"Lamp"`, `"Office chair"`} {
		if !strings.Contains(edited, word) {
			t.Fatalf("edited = %s, want %s", edited, word)
		}
	}
	refused("colliedesk_conversation_field_save", map[string]any{"action": "delete", "field": "Product"}, "archive")
	ask("colliedesk_conversation_field_save", map[string]any{"action": "archive", "field": "Product"})
	ask("colliedesk_conversation_field_save", map[string]any{"action": "restore", "field": "Product"})
	ask("colliedesk_conversation_field_save", map[string]any{"action": "create", "name": "Mistake", "type": "date"})
	ask("colliedesk_conversation_field_save", map[string]any{"action": "delete", "field": "Mistake"})

	// Another workspace sees none of it.
	b := e.newWorkspace("Other Tools", "admin@other-tools.example.com")
	foreign := e.connect(b.adminTier, "")
	if got := asJSON(t, e.ok(foreign, "colliedesk_conversation_fields_list", map[string]any{})); strings.Contains(got, "Order number") {
		t.Fatalf("other workspace lists %s", got)
	}
	e.fails(foreign, "colliedesk_conversation_field_save", map[string]any{"action": "archive", "field": "Product"})
	if status, _ := e.rest(http.MethodGet, "/api/v1/conversations/"+conversation+"/fields", nil, b.admin); status != http.StatusNotFound {
		t.Fatalf("other workspace reads values: %d", status)
	}
}

// An agent reads what a person reads under "Imported ticket", and a long value is cut like a long
// message until it asks for all of it.
func TestAnAgentReadsImportedValuesAndLongFieldValuesAreCut(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Imported Values", "admin@imported-values.example.com")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@imported-values.example.com"}, w.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Old ticket"}, w.admin)
	agent := e.connect(w.adminTier, "")
	e.ok(agent, "colliedesk_conversation_field_save", map[string]any{"action": "create", "name": "Notes", "type": "text"})
	e.ok(agent, "colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "fields": map[string]any{"Notes": strings.Repeat("n", 4000) + "END-NOTES"}})
	if _, err := e.pool.Exec(t.Context(), `UPDATE conversations SET origin=jsonb_build_object('system','freshdesk','external_id','1',
		'custom_fields',jsonb_build_array(jsonb_build_object('name','cf_code','label','Legacy code','value','L-9'),
			jsonb_build_object('name','cf_log','label','Log','value',repeat('x',4000)||'END-LOG'),
			jsonb_build_object('name','cf_list','label','List','value',jsonb_build_array('a','b')))) WHERE id=$1`, conversation); err != nil {
		t.Fatal(err)
	}

	concise := asJSON(t, e.ok(agent, "colliedesk_conversation_get", map[string]any{"conversation_id": conversation}))
	for _, word := range []string{`"imported_fields":[{"name":"Legacy code","value":"L-9"}`, `{"name":"List","value":"[\"a\",\"b\"]"}`, "[cut:", "detail=full"} {
		if !strings.Contains(concise, word) {
			t.Fatalf("concise = %.600s, want %s", concise, word)
		}
	}
	if strings.Contains(concise, "END-NOTES") || strings.Contains(concise, "END-LOG") {
		t.Fatalf("a long value was not cut")
	}
	full := asJSON(t, e.ok(agent, "colliedesk_conversation_get", map[string]any{"conversation_id": conversation, "detail": "full"}))
	if !strings.Contains(full, "END-NOTES") || !strings.Contains(full, "END-LOG") || strings.Contains(full, "[cut:") {
		t.Fatalf("full does not hold the whole values")
	}
}

// Each refusal carries what the next call needs.
func TestFieldRefusalsSayHowToFixTheCall(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Field Refusals", "admin@field-refusals.example.com")
	contact := e.created("/api/v1/contacts", map[string]any{"name": "Kim", "email": "kim@field-refusals.example.com"}, w.admin)
	conversation := e.created("/api/v1/conversations", map[string]any{"contact_id": contact, "subject": "Chair"}, w.admin)
	agent := e.connect(w.adminTier, "")
	e.ok(agent, "colliedesk_conversation_field_save", map[string]any{"action": "create", "name": "Product", "type": "dropdown", "required_on_close": true, "options": []string{"Desk", "Chair"}})
	says := func(tool string, arguments map[string]any, words ...string) {
		t.Helper()
		failure := e.fails(agent, tool, arguments)
		for _, word := range words {
			if !strings.Contains(failure, word) {
				t.Errorf("%s %v = %q, want it to say %q", tool, arguments, failure, word)
			}
		}
	}

	says("colliedesk_inbox_search", map[string]any{"fields": []map[string]any{{"name": "Product", "is": "Nope"}}}, `"Nope"`, "Desk, Chair")
	says("colliedesk_reply_send", map[string]any{"conversation_id": conversation, "body": "Done.", "seen_reply_number": 0, "status": "resolved"},
		"Nothing was sent", "Product (dropdown: Desk, Chair)")
	e.ok(agent, "colliedesk_conversation_update", map[string]any{"conversation_id": conversation, "fields": map[string]any{"Product": "Desk"}})
	says("colliedesk_conversation_field_save", map[string]any{"action": "delete", "field": "Product"}, "action archive", "values are kept")
}
