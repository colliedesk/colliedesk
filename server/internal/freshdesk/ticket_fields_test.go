package freshdesk_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

const fieldsPath = "/api/v2/ticket_fields"

// syncLater is a change after one at syncAfter.
const syncLater = "2025-06-02T09:00:00Z"

// fieldValues are the values each ticket of the fixtures has at Freshdesk. Ticket 3 is archived, as
// is 7; ticket 4 was deleted and 5 is in Trash.
func fieldValues() map[string]map[string]any {
	return map[string]map[string]any{
		"1": {"cf_order_number": "A-1001", "cf_plan": "Pro", "cf_region": "EU"},
		"2": {"cf_order_number": nil, "cf_plan": "Free", "cf_region": "US"},
		"3": {"cf_order_number": "A-0003", "cf_plan": "Enterprise", "cf_region": nil},
		"6": {"cf_order_number": nil, "cf_plan": "Free", "cf_region": nil},
		"7": {"cf_order_number": "A-0007", "cf_plan": nil, "cf_region": nil},
	}
}

var importedValues = map[string]string{
	"1/Order number": "A-1001", "1/Plan": "Pro", "1/Region": "EU",
	"2/Plan": "Free", "2/Region": "US",
	"3/Order number": "A-0003", "3/Plan": "Enterprise",
	"6/Plan":         "Free",
	"7/Order number": "A-0007",
}

// useFields gives the fake account the custom fields of testdata/ticket_fields.json and more, with
// their values on the tickets.
func (e *importEnv) useFields(t *testing.T, more ...map[string]any) {
	t.Helper()
	data, err := os.ReadFile("testdata/ticket_fields.json")
	if err != nil {
		t.Fatal(err)
	}
	var fields []map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	e.fake.mu.Lock()
	defer e.fake.mu.Unlock()
	e.fake.ticketFields = append(fields, more...)
	e.fake.customFields = fieldValues()
}

// setValue changes what a ticket holds at Freshdesk.
func (e *importEnv) setValue(ticket, name string, value any) {
	e.fake.mu.Lock()
	defer e.fake.mu.Unlock()
	if e.fake.customFields == nil {
		e.fake.customFields = map[string]map[string]any{}
	}
	next := maps.Clone(e.fake.customFields[ticket])
	if next == nil {
		next = map[string]any{}
	}
	next[name] = value
	e.fake.customFields[ticket] = next
}

func customField(name, label, kind string) map[string]any {
	return map[string]any{"name": name, "label": label, "type": kind, "default": false, "required_for_closure": false}
}

// values are the workspace's field values by "<ticket>/<field name>"; a cleared one reads "(cleared)".
func (e *importEnv) values(t *testing.T) map[string]string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT c.origin->>'external_id', f.name,
			COALESCE(v.value_text, v.value_number::text, to_char(v.value_date,'YYYY-MM-DD'), o.label, '(cleared)')
		FROM conversation_field_values v
		JOIN conversations c ON c.workspace_id=v.workspace_id AND c.id=v.conversation_id
		JOIN conversation_fields f ON f.workspace_id=v.workspace_id AND f.id=v.field_id
		LEFT JOIN conversation_field_options o ON o.workspace_id=v.workspace_id AND o.id=v.option_id
		WHERE v.workspace_id=$1`, e.workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var ticket, name, value string
		if err := rows.Scan(&ticket, &name, &value); err != nil {
			t.Fatal(err)
		}
		out[ticket+"/"+name] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantValues(t *testing.T, env *importEnv, want map[string]string) {
	t.Helper()
	if got := env.values(t); !maps.Equal(got, want) {
		t.Fatalf("field values = %v\nwant %v", got, want)
	}
}

func (e *importEnv) store() *store.Store {
	return store.New(e.pool).WithChannels(registry.New(registry.Config{}))
}

// field is the workspace's field of that name, archived or not.
func (e *importEnv) field(t *testing.T, name string) domain.ConversationField {
	t.Helper()
	fields, err := e.store().ListConversationFields(context.Background(), e.workspaceID, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range fields {
		if field.Name == name {
			return field
		}
	}
	t.Fatalf("no field %q in %+v", name, fields)
	return domain.ConversationField{}
}

func (e *importEnv) fieldNames(t *testing.T) []string {
	t.Helper()
	fields, err := e.store().ListConversationFields(context.Background(), e.workspaceID, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, field := range fields {
		names = append(names, field.Name)
	}
	slices.Sort(names)
	return names
}

// options are a field's option labels in order; an archived one ends in " (archived)".
func options(field domain.ConversationField) string {
	labels := []string{}
	for _, option := range field.Options {
		if option.Archived {
			labels = append(labels, option.Label+" (archived)")
		} else {
			labels = append(labels, option.Label)
		}
	}
	return strings.Join(labels, ",")
}

// kept are the values kept on a ticket's conversation as imported text, by Freshdesk field name.
func (e *importEnv) kept(t *testing.T, ticket string) map[string]string {
	t.Helper()
	var raw []byte
	if err := e.pool.QueryRow(context.Background(), `SELECT COALESCE(origin->'custom_fields','[]') FROM conversations
		WHERE workspace_id=$1 AND origin->>'external_id'=$2`, e.workspaceID, ticket).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var items []struct {
		Name  string          `json:"name"`
		Label string          `json:"label"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, item := range items {
		if item.Label == "" {
			t.Fatalf("kept value without a label: %s", raw)
		}
		out[item.Name] = string(item.Value)
	}
	return out
}

func reportField(t *testing.T, report *freshdesk.Report, name string) freshdesk.TicketFieldReport {
	t.Helper()
	for _, field := range report.TicketFields.Fields {
		if field.Name == name {
			return field
		}
	}
	t.Fatalf("field %s is not in the report: %+v", name, report.TicketFields)
	return freshdesk.TicketFieldReport{}
}

func requireOK(t *testing.T, report *freshdesk.Report) {
	t.Helper()
	if report.Status != freshdesk.StatusOK {
		t.Fatalf("status = %s, missing = %v, failures = %+v, warnings = %+v", report.Status, report.Missing, report.Failures, report.Warnings)
	}
}

// conversation is the id of a ticket's conversation.
func (e *importEnv) conversation(t *testing.T, ticket string) string {
	t.Helper()
	return e.target(t, "ticket", ticket)
}

// setByPerson sets (or, with a nil value, clears) a field on a ticket's conversation as an agent.
func (e *importEnv) setByPerson(t *testing.T, ticket, field string, value *string) {
	t.Helper()
	var agent string
	if err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1 ORDER BY created_at LIMIT 1`, e.workspaceID).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	definition := e.field(t, field)
	_, err := e.store().UpdateConversation(context.Background(), e.workspaceID, e.conversation(t, ticket),
		store.ConversationUpdate{ActorID: agent, Fields: []store.FieldValueChange{{FieldID: definition.ID, Value: value}}})
	if err != nil {
		t.Fatal(err)
	}
}

// touch makes a ticket changed since the last run, so the next one reads and writes it again.
func (e *importEnv) touch() {
	e.fake.mu.Lock()
	e.fake.ticket1Updated, e.fake.extraReplyOnTicket6 = true, true
	e.fake.mu.Unlock()
}

func TestImportBringsEveryTicketFieldValue(t *testing.T) {
	env := newImportEnv(t)
	other, _, err := env.auth.CreateWorkspace(context.Background(), "Other Team", "olga@other.example")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := env.store().CreateConversationField(context.Background(), other.ID, "", store.ConversationFieldInput{Name: "Plan", Type: domain.FieldDropdown, Options: []string{"Theirs"}})
	if err != nil {
		t.Fatal(err)
	}
	env.useFields(t)
	report := env.mustRun(t)
	requireOK(t, report)

	wantValues(t, env, importedValues)
	if got := env.fieldNames(t); strings.Join(got, ",") != "Order number,Plan,Region" {
		t.Fatalf("fields = %v", got)
	}
	plan := env.field(t, "Plan")
	if plan.Type != domain.FieldDropdown || !plan.RequiredOnClose || options(plan) != "Free,Pro,Enterprise" || plan.ImportedFrom == nil || *plan.ImportedFrom != "freshdesk" {
		t.Fatalf("Plan = %+v", plan)
	}
	if order := env.field(t, "Order number"); order.Type != domain.FieldText || order.RequiredOnClose {
		t.Fatalf("Order number = %+v", order)
	}
	var sources string
	if err := env.pool.QueryRow(context.Background(), `SELECT string_agg(DISTINCT source,',') FROM conversation_field_values WHERE workspace_id=$1`, env.workspaceID).Scan(&sources); err != nil || sources != "import" {
		t.Fatalf("sources = %q, %v", sources, err)
	}
	// Ticket 7 is closed at Freshdesk without the required Plan: its status comes over as it is.
	var status string
	if err := env.pool.QueryRow(context.Background(), `SELECT status FROM conversations WHERE workspace_id=$1 AND origin->>'external_id'='7'`, env.workspaceID).Scan(&status); err != nil || status != "closed" {
		t.Fatalf("ticket 7 status = %q, %v", status, err)
	}
	for name, count := range map[string]int{"cf_order_number": 3, "cf_plan": 4, "cf_region": 2} {
		field := reportField(t, report, name)
		if field.Source != count || field.Imported != count || !field.Created || field.FieldID == nil || field.KeptChangedHere != 0 {
			t.Errorf("report of %s = %+v, want %d", name, field, count)
		}
	}
	if len(report.TicketFields.Fields) != 3 || len(report.TicketFields.NotMapped) != 0 {
		t.Fatalf("report = %+v", report.TicketFields)
	}
	if markdown := report.Markdown(); !strings.Contains(markdown, "## Custom ticket fields") || !strings.Contains(markdown, "Required to resolve or close") {
		t.Fatalf("markdown lacks the fields:\n%s", markdown)
	}
	// The other workspace's field of the same name is untouched.
	mine, err := env.store().ListConversationFields(context.Background(), other.ID, nil, true)
	if err != nil || len(mine) != 1 || mine[0].ID != theirs.ID || options(mine[0]) != "Theirs" || *mine[0].Conversations != 0 {
		t.Fatalf("other workspace fields = %+v, %v", mine, err)
	}
}

func TestDependentFieldsKeepEveryLevel(t *testing.T) {
	env := newImportEnv(t)
	country := customField("cf_country", "Country", "nested_field")
	country["required_for_closure"] = true
	country["choices"] = map[string]any{"India": map[string]any{"Tamil Nadu": []any{"Chennai", "Madurai"}}, "France": map[string]any{"Brittany": []any{}}}
	country["nested_ticket_fields"] = []any{
		map[string]any{"name": "cf_state", "label": "State", "level": 2},
		map[string]any{"name": "cf_city", "label": "City", "level": 3},
	}
	env.useFields(t, country)
	env.setValue("1", "cf_country", "India")
	env.setValue("1", "cf_state", "Tamil Nadu")
	env.setValue("1", "cf_city", "Chennai")
	env.setValue("2", "cf_country", "France")
	env.setValue("2", "cf_state", "Brittany")
	env.setValue("2", "cf_city", nil)
	report := env.mustRun(t)
	requireOK(t, report)

	got := env.values(t)
	for key, want := range map[string]string{"1/Country": "India", "1/State": "Tamil Nadu", "1/City": "Chennai", "2/Country": "France", "2/State": "Brittany"} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
	if options(env.field(t, "Country")) != "France,India" || options(env.field(t, "State")) != "Brittany,Tamil Nadu" || options(env.field(t, "City")) != "Chennai,Madurai" {
		t.Fatalf("options: %q / %q / %q", options(env.field(t, "Country")), options(env.field(t, "State")), options(env.field(t, "City")))
	}
	// Brittany has no city to pick, so City cannot be required.
	if !env.field(t, "Country").RequiredOnClose || !env.field(t, "State").RequiredOnClose || env.field(t, "City").RequiredOnClose {
		t.Fatal("required: want Country and State, not City")
	}
	for _, name := range []string{"cf_country", "cf_state", "cf_city"} {
		if field := reportField(t, report, name); !strings.Contains(field.Note, "dependency") || field.Group != "Country" {
			t.Errorf("note of %s = %q", name, field.Note)
		}
	}
}

func TestACheckboxBecomesYesOrNo(t *testing.T) {
	env := newImportEnv(t)
	vip := customField("cf_vip", "VIP", "custom_checkbox")
	vip["required_for_closure"] = true
	env.useFields(t, vip)
	env.setValue("1", "cf_vip", true)
	env.setValue("2", "cf_vip", false)
	env.setValue("6", "cf_vip", nil)
	report := env.mustRun(t)
	requireOK(t, report)

	got := env.values(t)
	if got["1/VIP"] != "Yes" || got["2/VIP"] != "No" || got["6/VIP"] != "" {
		t.Fatalf("values = %v", got)
	}
	if field := env.field(t, "VIP"); field.Type != domain.FieldDropdown || options(field) != "Yes,No" || !field.RequiredOnClose {
		t.Fatalf("VIP = %+v", field)
	}
	if field := reportField(t, report, "cf_vip"); field.Source != 2 || field.Imported != 2 || !strings.Contains(field.Note, "\"No\"") {
		t.Fatalf("report = %+v", field)
	}
}

func TestALongNumberIsNotRounded(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_reference", "Reference", "custom_number"), customField("cf_amount", "Amount", "custom_decimal"),
		customField("cf_due", "Due", "custom_date"))
	env.setValue("1", "cf_reference", json.Number("123456789012345678"))
	env.setValue("1", "cf_amount", json.Number("12.50"))
	env.setValue("1", "cf_due", "2026-02-28")
	env.setValue("3", "cf_reference", json.Number("-7"))
	report := env.mustRun(t)
	requireOK(t, report)

	got := env.values(t)
	for key, want := range map[string]string{"1/Reference": "123456789012345678", "1/Amount": "12.50", "1/Due": "2026-02-28", "3/Reference": "-7"} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
	if env.field(t, "Reference").Type != domain.FieldNumber || env.field(t, "Amount").Type != domain.FieldNumber || env.field(t, "Due").Type != domain.FieldDate {
		t.Fatal("wrong field types")
	}
}

func TestAChoiceDeletedAtFreshdeskKeepsItsValue(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.setValue("1", "cf_plan", "Legacy")
	env.setValue("2", "cf_plan", "pro")
	report := env.mustRun(t)
	requireOK(t, report)

	got := env.values(t)
	if got["1/Plan"] != "Legacy" || got["2/Plan"] != "pro" {
		t.Fatalf("values = %v", got)
	}
	// Matched letter for letter: "pro" is not "Pro".
	if labels := options(env.field(t, "Plan")); labels != "Free,Pro,Enterprise,Legacy (archived),pro (archived)" {
		t.Fatalf("options = %q", labels)
	}
}

func TestAnUnknownFieldTypeIsReportedAndKept(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_asset", "Asset", "custom_lookup"), customField("cf_website", "Website", "custom_url"))
	env.setValue("1", "cf_asset", map[string]any{"id": json.Number("5"), "name": "Laptop"})
	env.setValue("2", "cf_asset", []any{"a", "b"})
	env.setValue("1", "cf_website", "https://globex.example")
	report := env.mustRun(t)
	requireOK(t, report)

	if got := env.values(t)["1/Website"]; got != "https://globex.example" {
		t.Fatalf("Website = %q", got)
	}
	if got := env.fieldNames(t); strings.Join(got, ",") != "Order number,Plan,Region,Website" {
		t.Fatalf("fields = %v", got)
	}
	if got := env.kept(t, "1"); len(got) != 1 || got["cf_asset"] != `{"id": 5, "name": "Laptop"}` {
		t.Fatalf("kept on ticket 1 = %v", got)
	}
	if got := env.kept(t, "2"); got["cf_asset"] != `["a", "b"]` {
		t.Fatalf("kept on ticket 2 = %v", got)
	}
	if field := reportField(t, report, "cf_website"); !strings.Contains(field.Note, "as text") {
		t.Fatalf("note = %q", field.Note)
	}
	if missed := report.TicketFields.NotMapped; len(missed) != 1 || missed[0].Name != "cf_asset" || missed[0].Label != "Asset" || missed[0].Tickets != 2 || missed[0].Reason != "not a single value" {
		t.Fatalf("not mapped = %+v", missed)
	}
	if !strings.Contains(report.Markdown(), "Asset") {
		t.Fatal("markdown does not name the field that was not mapped")
	}
}

func TestAValueThatDoesNotFitItsTypeIsKeptAndReported(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_story", "Story", "custom_paragraph"), customField("cf_count", "Count", "custom_number"),
		customField("cf_due", "Due", "custom_date"))
	long := strings.Repeat("é", 12000)
	env.setValue("1", "cf_story", long)
	env.setValue("1", "cf_count", "a dozen")
	env.setValue("1", "cf_due", "next week")
	env.setValue("2", "cf_story", "short")
	report := env.mustRun(t)
	requireOK(t, report)

	got := env.values(t)
	if got["1/Story"] != "" || got["1/Count"] != "" || got["1/Due"] != "" || got["2/Story"] != "short" {
		t.Fatalf("values = %v", got)
	}
	kept := env.kept(t, "1")
	var story string
	if err := json.Unmarshal([]byte(kept["cf_story"]), &story); err != nil || story != long || kept["cf_count"] != `"a dozen"` || kept["cf_due"] != `"next week"` {
		t.Fatalf("kept = %d fields, story %d bytes, count %s, due %s, %v", len(kept), len(story), kept["cf_count"], kept["cf_due"], err)
	}
	if field := reportField(t, report, "cf_story"); field.Source != 1 || field.Imported != 1 {
		t.Fatalf("Story = %+v", field)
	}
	missed := map[string]string{}
	for _, item := range report.TicketFields.NotMapped {
		missed[item.Name] = fmt.Sprintf("%d %s", item.Tickets, item.Reason)
	}
	if !maps.Equal(missed, map[string]string{"cf_story": "1 longer than a field holds", "cf_count": "1 not a number", "cf_due": "1 not a date"}) {
		t.Fatalf("not mapped = %v", missed)
	}
}

func TestARerunFillsFieldsOfTicketsImportedBefore(t *testing.T) {
	env := newImportEnv(t)
	env.mustRun(t)
	// What an import made before fields were imported left behind: no record of any field.
	if _, err := env.pool.Exec(context.Background(), `UPDATE import_items SET meta=meta-'fields' WHERE workspace_id=$1 AND entity='ticket'`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	var before string
	const stamps = `SELECT string_agg(updated_at::text,',' ORDER BY id) FROM conversations WHERE workspace_id=$1`
	if err := env.pool.QueryRow(context.Background(), stamps, env.workspaceID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	env.useFields(t)
	listed, archived := env.fake.count("/api/v2/tickets/1"), env.fake.count("/api/v2/tickets/archived/3")
	report := env.mustRun(t)
	requireOK(t, report)

	wantValues(t, env, importedValues)
	if got := env.fake.count("/api/v2/tickets/1"); got != listed {
		t.Fatalf("a listed ticket was read again (%d times more)", got-listed)
	}
	if got := env.fake.count("/api/v2/tickets/archived/3"); got != archived+1 {
		t.Fatalf("archived ticket 3 read %d times more, want once", got-archived)
	}
	var after string
	if err := env.pool.QueryRow(context.Background(), stamps, env.workspaceID).Scan(&after); err != nil || after != before {
		t.Fatalf("updated_at moved: %v", err)
	}
	if field := reportField(t, report, "cf_plan"); field.Source != 4 || field.Imported != 4 {
		t.Fatalf("Plan = %+v", field)
	}
	again := env.mustRun(t)
	requireOK(t, again)
	if got := env.fake.count("/api/v2/tickets/archived/3"); got != archived+1 {
		t.Fatalf("archived ticket 3 was read again on the third run")
	}
	if field := reportField(t, again, "cf_plan"); field.Source != 4 || field.Imported != 4 {
		t.Fatalf("Plan on the third run = %+v", field)
	}
}

func TestARerunKeepsAValueChangedHere(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	mine := "Enterprise"
	env.setByPerson(t, "1", "Plan", &mine)
	env.setValue("1", "cf_plan", "Free")
	env.setValue("1", "cf_region", "US")
	env.setValue("1", "cf_order_number", nil)
	env.touch()
	report := env.mustRun(t)
	requireOK(t, report)

	got := env.values(t)
	if got["1/Plan"] != "Enterprise" || got["1/Region"] != "US" || got["1/Order number"] != "" {
		t.Fatalf("values = %v", got)
	}
	if field := reportField(t, report, "cf_plan"); field.KeptChangedHere != 1 || field.Source != field.Imported {
		t.Fatalf("Plan = %+v", field)
	}
	if field := reportField(t, report, "cf_region"); field.KeptChangedHere != 0 {
		t.Fatalf("Region = %+v", field)
	}
}

func TestARerunKeepsAValueClearedHere(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	env.setByPerson(t, "1", "Order number", nil)
	env.touch()
	report := env.mustRun(t)
	requireOK(t, report)

	if got := env.values(t)["1/Order number"]; got != "(cleared)" {
		t.Fatalf("Order number = %q", got)
	}
	if field := reportField(t, report, "cf_order_number"); field.KeptChangedHere != 1 || field.Source != 3 || field.Imported != 3 {
		t.Fatalf("report = %+v", field)
	}
}

func TestSyncBringsAChangedFieldValue(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	since := importThenWatermark(t, env)
	asked := env.fake.count(fieldsPath)
	env.setValue("6", "cf_plan", "Pro")
	env.fake.change(func(c *fakeChanges) { c.tickets["6"] = map[string]any{"updated_at": syncAfter} })
	env.syncPass(t, since, nil)
	if got := env.values(t)["6/Plan"]; got != "Pro" {
		t.Fatalf("Plan = %q", got)
	}
	if got := env.fake.count(fieldsPath); got != asked {
		t.Fatalf("a sync of known fields listed them %d times", got-asked)
	}

	// A choice added at Freshdesk since: the pass asks for the list once and adds it as an option in use.
	env.fake.mu.Lock()
	for _, field := range env.fake.ticketFields {
		if field["name"] == "cf_plan" {
			field["choices"] = []any{"Free", "Pro", "Enterprise", "Business"}
		}
	}
	env.fake.mu.Unlock()
	env.setValue("6", "cf_plan", "Business")
	env.fake.change(func(c *fakeChanges) { c.tickets["6"] = map[string]any{"updated_at": syncLater} })
	env.syncPass(t, since, nil)
	if got := env.values(t)["6/Plan"]; got != "Business" {
		t.Fatalf("Plan = %q", got)
	}
	if labels := options(env.field(t, "Plan")); labels != "Free,Pro,Enterprise,Business" {
		t.Fatalf("options = %q", labels)
	}
}

func TestSyncKeepsWhatCouldNotBeMapped(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_asset", "Asset", "custom_lookup"))
	env.setValue("1", "cf_asset", []any{"a"})
	since := importThenWatermark(t, env)

	// A read without custom_fields keeps what was kept, and every value.
	env.fake.change(func(c *fakeChanges) {
		c.tickets["1"] = map[string]any{"updated_at": syncAfter, "custom_fields": nil}
	})
	env.syncPass(t, since, nil)
	if got := env.kept(t, "1"); got["cf_asset"] != `["a"]` {
		t.Fatalf("kept after a read without custom_fields = %v", got)
	}
	wantValues(t, env, importedValues)

	env.fake.change(func(c *fakeChanges) {
		c.tickets["1"] = map[string]any{"updated_at": syncLater, "custom_fields": map[string]any{"cf_asset": []any{"b"}, "cf_plan": "Pro", "cf_region": "EU", "cf_order_number": "A-1001"}}
	})
	env.syncPass(t, since, nil)
	if got := env.kept(t, "1"); got["cf_asset"] != `["b"]` {
		t.Fatalf("kept after a change = %v", got)
	}
}

func TestRefusedTicketFieldsLeaveTheReportUnverified(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.fake.failPathStatus = map[string]int{fieldsPath: http.StatusForbidden}
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusUnverified || !hasWarning(report, "ticket_fields_unavailable") || report.UnverifiedCause() != "" {
		t.Fatalf("status = %s, cause = %q, warnings = %+v", report.Status, report.UnverifiedCause(), report.Warnings)
	}
	wantValues(t, env, map[string]string{})
	if got := env.fieldNames(t); len(got) != 0 {
		t.Fatalf("fields = %v", got)
	}
	if got := env.kept(t, "1"); got["cf_plan"] != `"Pro"` || got["cf_order_number"] != `"A-1001"` {
		t.Fatalf("kept = %v", got)
	}

	// Once the key may read the fields, a rerun moves the values into them.
	env.fake.failPathStatus = nil
	again := env.mustRun(t)
	requireOK(t, again)
	wantValues(t, env, importedValues)
}

func TestARefusedFieldListOnARerunUsesTheLedger(t *testing.T) {
	env := newImportEnv(t)
	vip := customField("cf_vip", "VIP", "custom_checkbox")
	env.useFields(t, vip)
	env.mustRun(t)
	env.fake.failPathStatus = map[string]int{fieldsPath: http.StatusForbidden}
	env.setValue("1", "cf_plan", "Free")
	env.setValue("1", "cf_vip", true)
	env.touch()
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusUnverified {
		t.Fatalf("status = %s, missing = %v", report.Status, report.Missing)
	}
	got := env.values(t)
	if got["1/Plan"] != "Free" || got["1/VIP"] != "Yes" {
		t.Fatalf("values = %v", got)
	}
	if kept := env.kept(t, "1"); len(kept) != 0 {
		t.Fatalf("kept = %v", kept)
	}
}

func TestMissingFieldValuesFailTheReport(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	if _, err := env.pool.Exec(context.Background(), `DELETE FROM conversation_field_values WHERE workspace_id=$1 AND field_id=$2 AND conversation_id=$3`,
		env.workspaceID, env.field(t, "Plan").ID, env.conversation(t, "1")); err != nil {
		t.Fatal(err)
	}
	report := env.mustRun(t)
	if report.Status != freshdesk.StatusFailed || !slices.ContainsFunc(report.Missing, func(line string) bool { return strings.Contains(line, "Plan") }) {
		t.Fatalf("status = %s, missing = %v", report.Status, report.Missing)
	}
	if field := reportField(t, report, "cf_plan"); field.Source != 4 || field.Imported != 3 {
		t.Fatalf("Plan = %+v", field)
	}
}

func TestUndoRemovesOnlyFieldsTheImportMadeAndNobodyUses(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	team, err := env.store().CreateConversationField(ctx, env.workspaceID, "", store.ConversationFieldInput{Name: "Team notes", Type: domain.FieldText})
	if err != nil {
		t.Fatal(err)
	}
	env.useFields(t, customField("cf_notes", "Team notes", "custom_text"), customField("cf_unused", "Unused", "custom_text"))
	env.mustRun(t)
	plan := env.field(t, "Plan")
	renamed := "Subscription"
	if _, err := env.store().UpdateConversationField(ctx, env.workspaceID, "", plan.ID, store.ConversationFieldChange{Seen: plan.UpdatedAt, Name: &renamed}); err != nil {
		t.Fatal(err)
	}
	var agent string
	if err := env.pool.QueryRow(ctx, `SELECT id::text FROM agents WHERE workspace_id=$1`, env.workspaceID).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	filters := fmt.Sprintf(`{"field":[%q]}`, env.field(t, "Region").ID+".none")
	if _, err := env.store().CreateSavedView(ctx, env.workspaceID, agent, "inbox", "No region", "shared", json.RawMessage(filters)); err != nil {
		t.Fatal(err)
	}

	result, err := freshdesk.Undo(ctx, env.pool, env.storage, freshdesk.UndoOptions{WorkspaceSlug: "acme-support"})
	if err != nil {
		t.Fatal(err)
	}
	if got := env.fieldNames(t); strings.Join(got, ",") != "Region,Subscription,Team notes" {
		t.Fatalf("fields after undo = %v", got)
	}
	// Order number and Unused went; the renamed and the filtered one are named; the team's own field
	// was never the import's to remove.
	if strings.Join(result.KeptFields, ",") != "Region,Subscription" {
		t.Fatalf("kept fields = %v", result.KeptFields)
	}
	if env.field(t, "Team notes").ID != team.ID {
		t.Fatal("the team's field was replaced")
	}
	if !strings.Contains(result.Markdown(), "Subscription") {
		t.Fatalf("markdown = %s", result.Markdown())
	}

	// A second import uses the fields that stayed, renamed one included, and makes the others again.
	again := env.mustRun(t)
	requireOK(t, again)
	if got := env.fieldNames(t); strings.Join(got, ",") != "Order number,Region,Subscription,Team notes,Unused" {
		t.Fatalf("fields after importing again = %v", got)
	}
}

func TestUndoKeepsAConversationWhoseFieldThePersonChanged(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	mine := "Pro"
	env.setByPerson(t, "2", "Plan", &mine)
	env.setByPerson(t, "6", "Plan", nil)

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
	wantValues(t, env, map[string]string{"2/Plan": "Pro", "2/Region": "US", "6/Plan": "(cleared)"})
	if got := env.fieldNames(t); strings.Join(got, ",") != "Plan,Region" {
		t.Fatalf("fields after undo = %v", got)
	}
}

func TestARerunLeavesTheTeamsFieldSettingsAlone(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	plan, region := env.field(t, "Plan"), env.field(t, "Region")
	name, off, archive := "Subscription", false, true
	plan, err := env.store().UpdateConversationField(ctx, env.workspaceID, "", plan.ID, store.ConversationFieldChange{Seen: plan.UpdatedAt, Name: &name, RequiredOnClose: &off})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.store().UpdateConversationField(ctx, env.workspaceID, "", region.ID, store.ConversationFieldChange{Seen: region.UpdatedAt, Archived: &archive}); err != nil {
		t.Fatal(err)
	}
	env.fake.mu.Lock()
	for _, field := range env.fake.ticketFields {
		if field["name"] == "cf_plan" {
			field["choices"], field["required_for_closure"] = []any{"Free", "Pro", "Enterprise", "Business"}, true
		}
	}
	env.fake.mu.Unlock()
	env.setValue("1", "cf_region", "US")
	env.touch()
	report := env.mustRun(t)
	requireOK(t, report)

	after := env.field(t, "Subscription")
	if after.RequiredOnClose || options(after) != "Free,Pro,Enterprise,Business" || !after.UpdatedAt.Equal(plan.UpdatedAt) {
		t.Fatalf("Subscription = %+v", after)
	}
	if env.field(t, "Region").ArchivedAt == nil || env.values(t)["1/Region"] != "US" {
		t.Fatalf("Region: archived=%v value=%q", env.field(t, "Region").ArchivedAt, env.values(t)["1/Region"])
	}
	if got := env.fieldNames(t); len(got) != 3 {
		t.Fatalf("fields = %v", got)
	}
}

func TestADeletedImportedFieldComesBackOnlyWithAValue(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	env.useFields(t, customField("cf_unused", "Unused", "custom_text"))
	env.mustRun(t)
	if err := env.store().DeleteConversationField(ctx, env.workspaceID, env.field(t, "Unused").ID); err != nil {
		t.Fatal(err)
	}
	requireOK(t, env.mustRun(t))
	if got := env.fieldNames(t); strings.Join(got, ",") != "Order number,Plan,Region" {
		t.Fatalf("fields = %v", got)
	}
	env.setValue("1", "cf_unused", "now used")
	env.touch()
	requireOK(t, env.mustRun(t))
	if got := env.values(t)["1/Unused"]; got != "now used" {
		t.Fatalf("Unused = %q", got)
	}
}

func TestAFieldWithTheNameOfATeamFieldIsReusedOrRenamed(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	order, err := env.store().CreateConversationField(ctx, env.workspaceID, "", store.ConversationFieldInput{Name: "order NUMBER", Type: domain.FieldText})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.store().CreateConversationField(ctx, env.workspaceID, "", store.ConversationFieldInput{Name: "Plan", Type: domain.FieldText}); err != nil {
		t.Fatal(err)
	}
	// Two Freshdesk fields with one label stay two fields, so no value writes over another.
	env.useFields(t, customField("cf_region_2", "Region", "custom_text"))
	env.setValue("1", "cf_region_2", "north")
	report := env.mustRun(t)
	requireOK(t, report)

	if got := env.fieldNames(t); strings.Join(got, ",") != "Plan,Plan (Freshdesk),Region,Region (Freshdesk),order NUMBER" {
		t.Fatalf("fields = %v", got)
	}
	got := env.values(t)
	if got["1/order NUMBER"] != "A-1001" || got["1/Plan (Freshdesk)"] != "Pro" || got["1/Region"] != "EU" || got["1/Region (Freshdesk)"] != "north" {
		t.Fatalf("values = %v", got)
	}
	reused := env.field(t, "order NUMBER")
	if reused.ID != order.ID || reused.RequiredOnClose || !reused.UpdatedAt.Equal(order.UpdatedAt) {
		t.Fatalf("reused = %+v", reused)
	}
	if field := reportField(t, report, "cf_order_number"); field.Created {
		t.Fatalf("report = %+v", field)
	}
}

func TestAFieldOverTheLimitStaysOnTheTicket(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	for i := range domain.MaxFieldsInUse - 1 {
		if _, err := env.store().CreateConversationField(ctx, env.workspaceID, "", store.ConversationFieldInput{Name: fmt.Sprintf("Team %d", i), Type: domain.FieldText}); err != nil {
			t.Fatal(err)
		}
	}
	env.useFields(t)
	report := env.mustRun(t)
	requireOK(t, report)

	// Room for one: the first field of Freshdesk's list.
	if got := env.values(t); got["1/Order number"] != "A-1001" || got["1/Plan"] != "" {
		t.Fatalf("values = %v", got)
	}
	if got := env.kept(t, "1"); got["cf_plan"] != `"Pro"` || got["cf_region"] != `"EU"` {
		t.Fatalf("kept = %v", got)
	}
	missed := map[string]int{}
	for _, item := range report.TicketFields.NotMapped {
		missed[item.Name] = item.Tickets
	}
	if !maps.Equal(missed, map[string]int{"cf_plan": 4, "cf_region": 2}) {
		t.Fatalf("not mapped = %v", missed)
	}
}

func TestPreviewListsTheTicketFields(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_vip", "VIP", "custom_checkbox"), customField("cf_asset", "Asset", "custom_lookup"))
	preview, err := freshdesk.Preview(context.Background(), env.options())
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, field := range preview.TicketFields {
		becomes := "-"
		if field.Becomes != nil {
			becomes = *field.Becomes
		}
		got = append(got, fmt.Sprintf("%s:%s:%s:%t", field.Label, field.Type, becomes, field.RequiredOnClose))
	}
	want := "Order number:custom_text:text:false;Plan:custom_dropdown:dropdown:true;Region:custom_dropdown:dropdown:false;VIP:custom_checkbox:dropdown:false;Asset:custom_lookup:text:false"
	if preview.TicketFieldsAccess != freshdesk.AccessReadable || strings.Join(got, ";") != want {
		t.Fatalf("access = %s, fields = %s", preview.TicketFieldsAccess, strings.Join(got, ";"))
	}
	env.fake.failPathStatus = map[string]int{fieldsPath: http.StatusForbidden}
	refused, err := freshdesk.Preview(context.Background(), env.options())
	if err != nil || refused.TicketFieldsAccess != freshdesk.AccessRefused || len(refused.TicketFields) != 0 {
		t.Fatalf("refused = %+v, %v", refused, err)
	}
}

// A choice the team renamed stays the option that choice goes to, two names swapped included: a later
// run neither brings the old name back nor moves a ticket to another option.
func TestARerunKeepsARenamedChoice(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	rename := func(to map[string]string) {
		t.Helper()
		plan := env.field(t, "Plan")
		change := store.ConversationFieldChange{Seen: plan.UpdatedAt}
		for _, option := range plan.Options {
			label := option.Label
			if next, ok := to[label]; ok {
				label = next
			}
			change.Options = append(change.Options, store.FieldOptionChange{ID: option.ID, Label: label})
		}
		if _, err := env.store().UpdateConversationField(ctx, env.workspaceID, "", plan.ID, change); err != nil {
			t.Fatal(err)
		}
	}
	rename(map[string]string{"Pro": "Professional", "Free": "Spare"})
	rename(map[string]string{"Enterprise": "Free"})
	rename(map[string]string{"Spare": "Enterprise"})
	swapped := env.values(t)
	if swapped["1/Plan"] != "Professional" || swapped["2/Plan"] != "Enterprise" || swapped["3/Plan"] != "Free" {
		t.Fatalf("values after renaming = %v", swapped)
	}

	env.mustRun(t)
	env.touch()
	requireOK(t, env.mustRun(t))
	wantValues(t, env, swapped)
	if got := options(env.field(t, "Plan")); got != "Enterprise,Professional,Free" {
		t.Fatalf("options = %s", got)
	}
}

// A value kept because the workspace had no room goes into its field on the next run once there is
// room, also on an archived ticket that did not change, as the warning says.
func TestARerunFillsValuesThatHadNoRoom(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	for i := range domain.MaxFieldsInUse {
		if _, err := env.store().CreateConversationField(ctx, env.workspaceID, "", store.ConversationFieldInput{Name: fmt.Sprintf("Team %03d", i), Type: domain.FieldText}); err != nil {
			t.Fatal(err)
		}
	}
	env.useFields(t)
	env.mustRun(t)
	if got := env.values(t); len(got) != 0 {
		t.Fatalf("values with no room = %v", got)
	}
	fields, err := env.store().ListConversationFields(ctx, env.workspaceID, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	for _, field := range fields[:3] {
		if _, err := env.store().UpdateConversationField(ctx, env.workspaceID, "", field.ID, store.ConversationFieldChange{Seen: field.UpdatedAt, Archived: &yes}); err != nil {
			t.Fatal(err)
		}
	}

	report := env.mustRun(t)
	requireOK(t, report)
	wantValues(t, env, importedValues)
	if got := env.kept(t, "7"); len(got) != 0 {
		t.Fatalf("kept on the archived ticket = %v", got)
	}
	if field := reportField(t, report, "cf_order_number"); field.Source != 3 || field.Imported != 3 {
		t.Fatalf("Order number = %+v", field)
	}
	if len(report.TicketFields.NotMapped) != 0 {
		t.Fatalf("not mapped = %+v", report.TicketFields.NotMapped)
	}
}

// A new value at Freshdesk that its field cannot hold does not leave the old imported one there as if it
// were current; a value a person set stays.
func TestAValueThatNoLongerFitsClearsTheImportedOne(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	mine := "Enterprise"
	env.setByPerson(t, "6", "Plan", &mine)
	long := strings.Repeat("x", domain.MaxFieldText+1)
	env.setValue("1", "cf_order_number", long)
	env.setValue("6", "cf_plan", strings.Repeat("y", domain.MaxFieldOptionLabel+1))
	env.touch()
	requireOK(t, env.mustRun(t))

	got := env.values(t)
	if value, held := got["1/Order number"]; held {
		t.Fatalf("the old value is still there: %.20s", value)
	}
	if got["6/Plan"] != "Enterprise" {
		t.Fatalf("the person's value = %q", got["6/Plan"])
	}
	if kept := env.kept(t, "1")["cf_order_number"]; kept != `"`+long+`"` {
		t.Fatalf("kept %d bytes", len(kept))
	}
}

// PostgreSQL stores no NUL character: it is dropped from a value, on a ticket read for the first time and
// on one filled later, instead of failing the ticket or the whole run.
func TestACharacterNoDatabaseHoldsDoesNotStopTheImport(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_note", "Note", "custom_unknown"))
	env.setValue("1", "cf_order_number", "A\x00-1001")
	env.setValue("1", "cf_note", []string{"a\x00b"})
	requireOK(t, env.mustRun(t))
	if got := env.values(t)["1/Order number"]; got != "A-1001" {
		t.Fatalf("Order number = %q", got)
	}
	if got := env.kept(t, "1")["cf_note"]; got != `["ab"]` {
		t.Fatalf("kept = %s", got)
	}

	if _, err := env.pool.Exec(context.Background(), `UPDATE import_items SET meta=meta-'fields' WHERE workspace_id=$1 AND entity='ticket'`, env.workspaceID); err != nil {
		t.Fatal(err)
	}
	env.setValue("2", "cf_note", []string{"c\x00d"})
	requireOK(t, env.mustRun(t))
	if got := env.kept(t, "2")["cf_note"]; got != `["cd"]` {
		t.Fatalf("kept on the filled ticket = %s", got)
	}
}

func TestALongFieldNameSaysItWasShortened(t *testing.T) {
	env := newImportEnv(t)
	label := strings.Repeat("Long label ", 9)
	env.useFields(t, customField("cf_long", label, "custom_text"))
	env.setValue("1", "cf_long", "v")
	report := env.mustRun(t)
	requireOK(t, report)
	if note := reportField(t, report, "cf_long").Note; note != "The name was shortened to 80 characters." {
		t.Fatalf("note = %q", note)
	}
}

// An idle sync pass stays at its two or so requests: a value kept as text on a ticket that did not
// change waits for a full run, which lists the fields anyway.
func TestAnIdleSyncPassAsksForNoTicketFields(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_asset", "Asset", "custom_lookup"))
	env.setValue("6", "cf_asset", []any{"a"})
	since := importThenWatermark(t, env)
	asked := env.fake.count(fieldsPath)
	for range 2 {
		env.syncPass(t, since, nil)
	}
	if got := env.fake.count(fieldsPath) - asked; got != 0 {
		t.Fatalf("idle passes listed the ticket fields %d times", got)
	}
}

// Two Freshdesk fields with one label and one type are two fields: neither value writes over the other.
func TestTwoFieldsWithOneLabelAndTypeStayTwo(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t, customField("cf_serial_a", "Serial", "custom_text"), customField("cf_serial_b", "Serial", "custom_text"))
	env.setValue("1", "cf_serial_a", "A-side")
	env.setValue("1", "cf_serial_b", "B-side")
	for range 2 {
		requireOK(t, env.mustRun(t))
		got := env.values(t)
		if got["1/Serial"] != "A-side" || got["1/Serial (Freshdesk)"] != "B-side" {
			t.Fatalf("values = %v", got)
		}
		env.touch()
	}
}

// The report counts what a person changed or cleared here whether or not this run wrote the ticket: a
// sync pass met the change at Freshdesk, the full run at the switch only skips the ticket.
func TestAReportCountsValuesChangedHereOnUntouchedTickets(t *testing.T) {
	env := newImportEnv(t)
	env.useFields(t)
	env.mustRun(t)
	mine := "Enterprise"
	env.setByPerson(t, "1", "Plan", &mine)
	env.setByPerson(t, "1", "Order number", nil)

	report := env.mustRun(t)
	requireOK(t, report)
	for name, want := range map[string]int{"cf_plan": 1, "cf_order_number": 1, "cf_region": 0} {
		if field := reportField(t, report, name); field.KeptChangedHere != want || field.Source != field.Imported {
			t.Fatalf("%s = %+v, want %d kept", name, field, want)
		}
	}
}

// The app imports in two runs: the recent one makes the fields, the full one writes the report, which
// still says how each field got its name.
func TestTheFullRunAfterTheRecentOneStillSaysHowFieldsWereNamed(t *testing.T) {
	ctx := context.Background()
	env := newImportEnv(t)
	for name, kind := range map[string]string{"Plan": domain.FieldText, "order NUMBER": domain.FieldText} {
		if _, err := env.store().CreateConversationField(ctx, env.workspaceID, "", store.ConversationFieldInput{Name: name, Type: kind}); err != nil {
			t.Fatal(err)
		}
	}
	env.useFields(t, customField("cf_long", strings.Repeat("Long label ", 9), "custom_text"))
	env.setValue("1", "cf_long", "v")
	if _, err := env.run(t, ctx, func(o *freshdesk.Options) { o.Mode, o.Since = freshdesk.ModeRecent, &recentSince }); err != nil {
		t.Fatal(err)
	}

	report := env.mustRun(t)
	requireOK(t, report)
	for name, want := range map[string]string{
		"cf_plan":         `Named "Plan (Freshdesk)": the name was taken by another field.`,
		"cf_order_number": `Uses your field "order NUMBER".`,
		"cf_long":         "The name was shortened to 80 characters.",
	} {
		if note := reportField(t, report, name).Note; note != want {
			t.Errorf("%s note = %q, want %q", name, note, want)
		}
	}

	// Once the team names a field its own way, there is nothing left to say about the name it was given.
	for _, name := range []string{"cf_plan", "cf_long"} {
		if _, err := env.pool.Exec(ctx, `UPDATE conversation_fields SET name=$3 WHERE workspace_id=$1 AND id=$2`,
			env.workspaceID, *reportField(t, report, name).FieldID, "Ours "+name); err != nil {
			t.Fatal(err)
		}
	}
	report = env.mustRun(t)
	for _, name := range []string{"cf_plan", "cf_long"} {
		if note := reportField(t, report, name).Note; note != "" {
			t.Errorf("%s note after the team renamed it = %q", name, note)
		}
	}
}
