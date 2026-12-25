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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

type fieldDesk struct {
	t     *testing.T
	api   http.Handler
	pool  *pgxpool.Pool
	admin string
}

func newFieldDesk(t *testing.T) *fieldDesk {
	t.Helper()
	api, service, pool := testAPIWithPool(t)
	return &fieldDesk{t: t, api: api, pool: pool, admin: createSession(t, api, service, "Field Desk", "admin@fields.example.com")}
}

type deskField struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Type            string  `json:"type"`
	RequiredOnClose bool    `json:"required_on_close"`
	Position        int     `json:"position"`
	ArchivedAt      *string `json:"archived_at"`
	Conversations   *int    `json:"conversations"`
	UpdatedAt       string  `json:"updated_at"`
	Options         []struct {
		ID       string `json:"id"`
		Label    string `json:"label"`
		Archived bool   `json:"archived"`
	} `json:"options"`
}

func (f deskField) option(t *testing.T, label string) string {
	t.Helper()
	for _, option := range f.Options {
		if option.Label == label {
			return option.ID
		}
	}
	t.Fatalf("%s has no option %q", f.Name, label)
	return ""
}

// do sends a call and refuses any status but want.
func (d *fieldDesk) do(method, path string, body any, want int) string {
	d.t.Helper()
	response := request(d.t, d.api, method, path, body, d.admin, nil)
	if response.Code != want {
		d.t.Fatalf("%s %s = %d %s, want %d", method, path, response.Code, response.Body.String(), want)
	}
	return response.Body.String()
}

func (d *fieldDesk) read(path string, into any) {
	d.t.Helper()
	if err := json.Unmarshal([]byte(d.do(http.MethodGet, path, nil, http.StatusOK)), into); err != nil {
		d.t.Fatal(err)
	}
}

func (d *fieldDesk) field(name, kind string, required bool, options ...string) deskField {
	d.t.Helper()
	body := map[string]any{"name": name, "type": kind, "required_on_close": required}
	if len(options) > 0 {
		body["options"] = options
	}
	var field deskField
	if err := json.Unmarshal([]byte(d.do(http.MethodPost, "/api/v1/conversation-fields", body, http.StatusCreated)), &field); err != nil {
		d.t.Fatal(err)
	}
	return field
}

func (d *fieldDesk) fields(query string) []deskField {
	d.t.Helper()
	var list struct {
		Items []deskField `json:"items"`
	}
	d.read("/api/v1/conversation-fields"+query, &list)
	return list.Items
}

func (d *fieldDesk) conversation(subject string) string {
	d.t.Helper()
	contact := create(d.t, d.api, d.admin, "/api/v1/contacts", map[string]any{"name": subject, "email": strings.ReplaceAll(strings.ToLower(subject), " ", "-") + "@customer.example.com"})
	return create(d.t, d.api, d.admin, "/api/v1/conversations", map[string]any{"contact_id": contact, "subject": subject})
}

type deskValue struct {
	Field struct {
		ID, Name, Type string
		Archived       bool
	} `json:"field"`
	Value    *string `json:"value"`
	OptionID *string `json:"option_id"`
	Source   *string `json:"source"`
}

type deskValues struct {
	Items   []deskValue `json:"items"`
	Missing []struct {
		Name string `json:"name"`
	} `json:"missing_to_close"`
}

func (d *fieldDesk) values(conversation string) deskValues {
	d.t.Helper()
	var values deskValues
	d.read("/api/v1/conversations/"+conversation+"/fields", &values)
	return values
}

// shown is "name=value" for every field of the conversation, in order.
func (d *fieldDesk) shown(conversation string) string {
	d.t.Helper()
	var parts []string
	for _, item := range d.values(conversation).Items {
		value := "-"
		if item.Value != nil {
			value = *item.Value
		}
		parts = append(parts, item.Field.Name+"="+value)
	}
	return strings.Join(parts, "; ")
}

func (d *fieldDesk) set(conversation string, status string, values map[string]any, want int) string {
	d.t.Helper()
	body := map[string]any{}
	if status != "" {
		body["status"] = status
	}
	if values != nil {
		var fields []map[string]any
		for id, value := range values {
			fields = append(fields, map[string]any{"id": id, "value": value})
		}
		body["fields"] = fields
	}
	return d.do(http.MethodPatch, "/api/v1/conversations/"+conversation, body, want)
}

func (d *fieldDesk) status(conversation string) string {
	d.t.Helper()
	var item struct {
		Status string `json:"status"`
	}
	d.read("/api/v1/conversations/"+conversation, &item)
	return item.Status
}

// listed are the subjects a list filtered by conditions returns, sorted.
func (d *fieldDesk) listed(conditions ...string) []string {
	d.t.Helper()
	var page struct {
		Items []struct {
			Subject string `json:"subject"`
		} `json:"items"`
	}
	d.read("/api/v1/conversations?field="+url.QueryEscape(strings.Join(conditions, ",")), &page)
	subjects := []string{}
	for _, item := range page.Items {
		subjects = append(subjects, item.Subject)
	}
	slices.Sort(subjects)
	return subjects
}

type missingBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Missing []struct {
			ConversationID string `json:"conversation_id"`
			Ref            string `json:"ref"`
			Fields         []struct {
				ID, Name, Type string
			} `json:"fields"`
		} `json:"missing"`
	} `json:"error"`
}

func refusal(t *testing.T, raw string) missingBody {
	t.Helper()
	var body missingBody
	if err := json.Unmarshal([]byte(raw), &body); err != nil || body.Error.Code != "required_fields_missing" {
		t.Fatalf("refusal = %s (%v), want required_fields_missing", raw, err)
	}
	return body
}

// D3: a required field that is empty stops Resolve, and the message names it.
func TestResolveNamesTheRequiredFieldsStillEmpty(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	product := d.field("Product", "dropdown", true, "Desk", "Chair")
	d.field("Note", "text", false)
	conversation := d.conversation("Broken desk")

	body := refusal(t, d.set(conversation, "resolved", nil, http.StatusConflict))
	if body.Error.Message != "Fill in Order number and Product before you resolve this conversation." {
		t.Fatalf("message = %q", body.Error.Message)
	}
	if len(body.Error.Missing) != 1 || body.Error.Missing[0].ConversationID != conversation || body.Error.Missing[0].Ref == "" ||
		len(body.Error.Missing[0].Fields) != 2 || body.Error.Missing[0].Fields[0].ID != order.ID || body.Error.Missing[0].Fields[1].ID != product.ID {
		t.Fatalf("missing = %+v", body.Error.Missing)
	}
	refusal(t, d.set(conversation, "closed", nil, http.StatusConflict))
	if status := d.status(conversation); status != "open" {
		t.Fatalf("status = %s after a refused close", status)
	}
	if missing := d.values(conversation).Missing; len(missing) != 2 {
		t.Fatalf("missing_to_close = %+v", missing)
	}
	// Pending is not a close.
	d.set(conversation, "pending", nil, http.StatusOK)
	d.set(conversation, "", map[string]any{order.ID: "A-1", product.ID: "Desk"}, http.StatusOK)
	d.set(conversation, "resolved", nil, http.StatusOK)
	if missing := d.values(conversation).Missing; len(missing) != 0 {
		t.Fatalf("missing_to_close of a resolved conversation = %+v", missing)
	}
	// Resolved to closed is not asked again, and a value of a resolved one may be erased.
	d.set(conversation, "", map[string]any{order.ID: nil}, http.StatusOK)
	d.set(conversation, "closed", nil, http.StatusOK)
}

func TestFieldsAndStatusChangeInOneCall(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	amount := d.field("Amount", "number", false)
	when := d.field("Renewal", "date", false)
	product := d.field("Product", "dropdown", true, "Desk", "Chair")
	conversation := d.conversation("Refund")

	d.set(conversation, "resolved", map[string]any{order.ID: "A-1", amount.ID: "123456789012345678", when.ID: "2027-01-31", product.ID: product.option(t, "Chair")}, http.StatusOK)
	if got := d.shown(conversation); got != "Order number=A-1; Amount=123456789012345678; Renewal=2027-01-31; Product=Chair" {
		t.Fatalf("values = %q", got)
	}
	if status := d.status(conversation); status != "resolved" {
		t.Fatalf("status = %s", status)
	}
	for _, item := range d.values(conversation).Items {
		if item.Source == nil || *item.Source != "person" {
			t.Fatalf("source of %s = %v", item.Field.Name, item.Source)
		}
	}
	// A value that does not fit is refused and nothing of the call is written.
	d.set(conversation, "", map[string]any{order.ID: "A-2", amount.ID: "twelve"}, http.StatusBadRequest)
	d.set(conversation, "", map[string]any{product.ID: "Table"}, http.StatusBadRequest)
	d.set(conversation, "", map[string]any{when.ID: "31/01/2027"}, http.StatusBadRequest)
	d.set(conversation, "", map[string]any{"00000000-0000-0000-0000-000000000000": "x"}, http.StatusBadRequest)
	if got := d.shown(conversation); got != "Order number=A-1; Amount=123456789012345678; Renewal=2027-01-31; Product=Chair" {
		t.Fatalf("values after refused calls = %q", got)
	}
}

func TestAFailedCloseSavesNoField(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	d.field("Product", "text", true)
	note := d.field("Note", "text", false)
	conversation := d.conversation("Late parcel")

	refusal(t, d.set(conversation, "resolved", map[string]any{order.ID: "A-9", note.ID: "call back"}, http.StatusConflict))
	if got := d.shown(conversation); got != "Order number=-; Product=-; Note=-" {
		t.Fatalf("values = %q, want none saved", got)
	}
}

func TestABulkResolveNamesEveryConversationInTheWay(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	ready, first, second := d.conversation("Ready"), d.conversation("First"), d.conversation("Second")
	d.set(ready, "", map[string]any{order.ID: "A-1"}, http.StatusOK)

	raw := d.do(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{ready, first, second}, "changes": map[string]any{"status": "resolved"}}, http.StatusConflict)
	body := refusal(t, raw)
	var ids []string
	for _, conversation := range body.Error.Missing {
		ids = append(ids, conversation.ConversationID)
	}
	slices.Sort(ids)
	want := []string{first, second}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Fatalf("in the way = %v, want %v", ids, want)
	}
	if body.Error.Message != "Fill in Order number before you resolve these 2 conversations." {
		t.Fatalf("message = %q", body.Error.Message)
	}
	// All or nothing.
	if status := d.status(ready); status != "open" {
		t.Fatalf("ready = %s after a refused bulk", status)
	}
	d.do(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": []string{ready}, "changes": map[string]any{"status": "resolved"}}, http.StatusOK)
}

func TestAMacroThatResolvesIsRefusedWhole(t *testing.T) {
	d := newFieldDesk(t)
	d.field("Order number", "text", true)
	conversation := d.conversation("Macro")
	tag := create(d.t, d.api, d.admin, "/api/v1/tags", map[string]any{"name": "done"})
	reply := create(d.t, d.api, d.admin, "/api/v1/saved-replies", map[string]any{"title": "Solve", "body": "Solved.",
		"actions": map[string]any{"status": "resolved", "priority": "high", "add_tag_ids": []string{tag}}})
	apply := "/api/v1/conversations/" + conversation + "/saved-replies/" + reply + "/apply"
	for _, body := range []map[string]any{{}, {"reply": map[string]any{}}} {
		refusal(t, d.do(http.MethodPost, apply, body, http.StatusConflict))
	}
	var item struct {
		Status, Priority string
		Tags             []struct{ Name string }
	}
	d.read("/api/v1/conversations/"+conversation, &item)
	if item.Status != "open" || item.Priority != "normal" || len(item.Tags) != 0 {
		t.Fatalf("conversation = %+v, want none of the macro applied", item)
	}
	var messages struct {
		Items []any `json:"items"`
	}
	d.read("/api/v1/conversations/"+conversation+"/messages", &messages)
	if len(messages.Items) != 0 {
		t.Fatalf("a reply was sent before the refusal: %v", messages.Items)
	}
}

func TestAnArchivedFieldKeepsItsValuesAndComesBack(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	other := d.field("Other", "text", false)
	conversation := d.conversation("Archive")
	d.set(conversation, "", map[string]any{order.ID: "A-1"}, http.StatusOK)

	archived := d.do(http.MethodPatch, "/api/v1/conversation-fields/"+order.ID, map[string]any{"updated_at": order.UpdatedAt, "archived": true}, http.StatusOK)
	if !strings.Contains(archived, `"archived_at":"`) {
		t.Fatalf("archived = %s", archived)
	}
	if got := d.shown(conversation); got != "Other=-; Order number=A-1" {
		t.Fatalf("values = %q, want the archived value kept, after the fields in use", got)
	}
	if missing := d.values(conversation).Missing; len(missing) != 0 {
		t.Fatalf("an archived field is not required: %+v", missing)
	}
	empty := d.conversation("Empty")
	if got := d.shown(empty); got != "Other=-" {
		t.Fatalf("an archived field shows only where it holds a value, got %q", got)
	}
	d.set(conversation, "", map[string]any{order.ID: "A-2"}, http.StatusBadRequest)
	d.set(empty, "", map[string]any{order.ID: "A-2"}, http.StatusBadRequest)
	listed := d.fields("?counts=true")
	if len(listed) != 2 || listed[0].ID != other.ID || listed[1].ID != order.ID || listed[1].ArchivedAt == nil || listed[1].Conversations == nil || *listed[1].Conversations != 1 {
		t.Fatalf("fields = %+v", listed)
	}
	if only := d.fields("?archived=false"); len(only) != 1 {
		t.Fatalf("fields in use = %+v", only)
	}
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+order.ID, map[string]any{"updated_at": listed[1].UpdatedAt, "archived": false}, http.StatusOK)
	if got := d.shown(conversation); got != "Other=-; Order number=A-1" {
		t.Fatalf("values after the restore = %q", got)
	}
}

func TestAnArchivedFieldsValueCanBeErased(t *testing.T) {
	d := newFieldDesk(t)
	personal := d.field("Phone", "text", false)
	conversation := d.conversation("Erase")
	d.set(conversation, "", map[string]any{personal.ID: "+1 555 0100"}, http.StatusOK)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+personal.ID, map[string]any{"updated_at": personal.UpdatedAt, "archived": true}, http.StatusOK)
	d.set(conversation, "", map[string]any{personal.ID: nil}, http.StatusOK)
	if got := d.shown(conversation); got != "" {
		t.Fatalf("values = %q, want the archived value gone", got)
	}
}

func TestRestoringAFieldWhoseNameIsTaken(t *testing.T) {
	d := newFieldDesk(t)
	first := d.field("Plan", "text", false)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+first.ID, map[string]any{"updated_at": first.UpdatedAt, "archived": true}, http.StatusOK)
	d.field("plan", "text", false)
	archived := d.fields("?archived=true")[0]
	raw := d.do(http.MethodPatch, "/api/v1/conversation-fields/"+first.ID, map[string]any{"updated_at": archived.UpdatedAt, "archived": false}, http.StatusConflict)
	if !strings.Contains(raw, "field_name_taken") {
		t.Fatalf("restore = %s", raw)
	}
	if raw := d.do(http.MethodPost, "/api/v1/conversation-fields", map[string]any{"name": "PLAN", "type": "text"}, http.StatusConflict); !strings.Contains(raw, "field_name_taken") {
		t.Fatalf("create = %s", raw)
	}
}

func TestAnOptionLeftOutIsRefusedNotDeleted(t *testing.T) {
	d := newFieldDesk(t)
	product := d.field("Product", "dropdown", false, "Desk", "Chair")
	path := "/api/v1/conversation-fields/" + product.ID
	d.do(http.MethodPatch, path, map[string]any{"updated_at": product.UpdatedAt, "options": []map[string]any{{"id": product.option(t, "Desk"), "label": "Desk"}}}, http.StatusBadRequest)
	// Renaming two options into each other, adding one and archiving one keeps every id.
	raw := d.do(http.MethodPatch, path, map[string]any{"updated_at": product.UpdatedAt, "options": []map[string]any{
		{"id": product.option(t, "Chair"), "label": "Desk"}, {"id": product.option(t, "Desk"), "label": "Chair", "archived": true}, {"label": "Lamp"}}}, http.StatusOK)
	var changed deskField
	if err := json.Unmarshal([]byte(raw), &changed); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, option := range changed.Options {
		got = append(got, fmt.Sprintf("%s:%t", option.Label, option.Archived))
	}
	if strings.Join(got, ",") != "Desk:false,Chair:true,Lamp:false" || changed.option(t, "Desk") != product.option(t, "Chair") {
		t.Fatalf("options = %v", got)
	}
	// A change on an older version does nothing.
	raw = d.do(http.MethodPatch, path, map[string]any{"updated_at": product.UpdatedAt, "name": "Item"}, http.StatusConflict)
	if !strings.Contains(raw, "changed_elsewhere") {
		t.Fatalf("stale change = %s", raw)
	}
}

func TestAFieldTypeCannotChange(t *testing.T) {
	d := newFieldDesk(t)
	field := d.field("Order number", "text", false)
	raw := d.do(http.MethodPatch, "/api/v1/conversation-fields/"+field.ID, map[string]any{"updated_at": field.UpdatedAt, "type": "number"}, http.StatusBadRequest)
	if !strings.Contains(raw, "archive") {
		t.Fatalf("refusal = %s, want it to say how to get another type", raw)
	}
	d.do(http.MethodPost, "/api/v1/conversation-fields", map[string]any{"name": "Flag", "type": "checkbox"}, http.StatusBadRequest)
	d.do(http.MethodPost, "/api/v1/conversation-fields", map[string]any{"name": "Size", "type": "text", "options": []string{"S"}}, http.StatusBadRequest)
}

func TestFieldsMoveAndCount(t *testing.T) {
	d := newFieldDesk(t)
	a, b, c := d.field("A", "text", false), d.field("B", "text", false), d.field("C", "text", false)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+c.ID, map[string]any{"updated_at": c.UpdatedAt, "position": 0}, http.StatusOK)
	var order []string
	for _, field := range d.fields("") {
		order = append(order, fmt.Sprintf("%s%d", field.Name, field.Position))
	}
	if strings.Join(order, " ") != "C0 A1 B2" {
		t.Fatalf("order = %v", order)
	}
	_, _ = a, b
}

// A field nothing ever used can be removed; one with a value, even cleared, or a view, cannot.
func TestOnlyANeverUsedFieldCanBeDeleted(t *testing.T) {
	d := newFieldDesk(t)
	mistake, used, viewed := d.field("Mistake", "text", false), d.field("Used", "text", false), d.field("Viewed", "text", false)
	conversation := d.conversation("Delete")
	d.set(conversation, "", map[string]any{used.ID: "x"}, http.StatusOK)
	d.set(conversation, "", map[string]any{used.ID: nil}, http.StatusOK)
	d.do(http.MethodPost, "/api/v1/saved-views", map[string]any{"name": "Empty", "scope": "shared", "filters": map[string]any{"field": []string{viewed.ID + ".none"}}}, http.StatusCreated)

	d.do(http.MethodDelete, "/api/v1/conversation-fields/"+mistake.ID, nil, http.StatusNoContent)
	for _, id := range []string{used.ID, viewed.ID} {
		if raw := d.do(http.MethodDelete, "/api/v1/conversation-fields/"+id, nil, http.StatusConflict); !strings.Contains(raw, "field_in_use") {
			t.Fatalf("delete = %s", raw)
		}
	}
	d.do(http.MethodDelete, "/api/v1/conversation-fields/"+mistake.ID, nil, http.StatusNotFound)
	if fields := d.fields(""); len(fields) != 2 || fields[0].Position != 0 || fields[1].Position != 1 {
		t.Fatalf("fields = %+v", fields)
	}
}

// A delete waits for a value being written and then refuses, so no value goes with the field.
func TestDeletingAFieldWaitsForAValueBeingWritten(t *testing.T) {
	d := newFieldDesk(t)
	field := d.field("Order", "text", false)
	conversation := d.conversation("Race")
	workspaceID := queryString(t, d.pool, `SELECT workspace_id::text FROM conversations WHERE id=$1`, conversation)
	written, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- database.New(d.pool).InWorkspace(context.Background(), workspaceID, func(tx pgx.Tx) error {
			if _, err := tx.Exec(context.Background(), `INSERT INTO conversation_field_values(workspace_id,conversation_id,field_id,type,value_text,source)
				VALUES($1,$2,$3,'text','A-1','person')`, workspaceID, conversation, field.ID); err != nil {
				close(written)
				return err
			}
			close(written)
			<-release
			return nil
		})
	}()
	<-written
	deleted := make(chan int, 1)
	go func() {
		deleted <- request(t, d.api, http.MethodDelete, "/api/v1/conversation-fields/"+field.ID, nil, d.admin, nil).Code
	}()
	waitForLockWait(t, d.pool)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if code := <-deleted; code != http.StatusConflict {
		t.Fatalf("delete = %d, want 409 once the value is written", code)
	}
}

// waitForLockWait returns once a statement of the test database waits for a lock.
func waitForLockWait(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing waited for a lock")
		}
	}
}

func TestAViewByADropdownValueListsOnlyItsConversations(t *testing.T) {
	d := newFieldDesk(t)
	product := d.field("Product", "dropdown", false, "Desk", "Chair")
	desk, chair, none := d.conversation("A desk"), d.conversation("A chair"), d.conversation("Nothing")
	d.set(desk, "", map[string]any{product.ID: "Desk"}, http.StatusOK)
	d.set(chair, "", map[string]any{product.ID: "Chair"}, http.StatusOK)
	_ = none

	filters := map[string]any{"field": []string{product.ID + "." + product.option(t, "Desk")}}
	d.do(http.MethodPost, "/api/v1/saved-views", map[string]any{"name": "Desks", "scope": "shared", "filters": filters}, http.StatusCreated)
	var views struct {
		Items []struct {
			Filters map[string][]string `json:"filters"`
		} `json:"items"`
	}
	d.read("/api/v1/saved-views", &views)
	if got := d.listed(views.Items[0].Filters["field"]...); fmt.Sprint(got) != "[A desk]" {
		t.Fatalf("view lists %v", got)
	}
	for condition, want := range map[string]string{
		product.ID + ".none": "[Nothing]",
		product.ID + ".any":  "[A chair A desk]",
	} {
		if got := d.listed(condition); fmt.Sprint(got) != want {
			t.Fatalf("%s lists %v, want %s", condition, got, want)
		}
	}
	// Two options of one field are either.
	if got := d.listed(product.ID+"."+product.option(t, "Desk"), product.ID+"."+product.option(t, "Chair")); fmt.Sprint(got) != "[A chair A desk]" {
		t.Fatalf("either = %v", got)
	}
}

func TestFieldFiltersByNumberDateAndText(t *testing.T) {
	d := newFieldDesk(t)
	amount := d.field("Amount", "number", false)
	when := d.field("When", "date", false)
	code := d.field("Code", "text", false)
	small, big, other := d.conversation("Small"), d.conversation("Big"), d.conversation("Other")
	d.set(small, "", map[string]any{amount.ID: "5", when.ID: "2026-01-10", code.ID: "a, b.c 100%"}, http.StatusOK)
	d.set(big, "", map[string]any{amount.ID: "50.5", when.ID: "2026-03-01", code.ID: "Zed"}, http.StatusOK)
	_ = other
	for _, test := range []struct {
		conditions []string
		want       string
	}{
		{[]string{amount.ID + ".min.10"}, "[Big]"},
		{[]string{amount.ID + ".max.5"}, "[Small]"},
		{[]string{amount.ID + ".min.5", amount.ID + ".max.50"}, "[Small]"},
		{[]string{amount.ID + ".is.50.5"}, "[Big]"},
		{[]string{when.ID + ".min.2026-02-01"}, "[Big]"},
		{[]string{when.ID + ".max.2026-01-10"}, "[Small]"},
		{[]string{code.ID + ".is.zed"}, "[Big]"},
		{[]string{code.ID + ".is.%20A%2C b%2Ec 100%25%20"}, "[Small]"},
		// Conditions on two fields both apply.
		{[]string{amount.ID + ".any", code.ID + ".is.zed"}, "[Big]"},
		{[]string{amount.ID + ".none", code.ID + ".none"}, "[Other]"},
	} {
		if got := d.listed(test.conditions...); fmt.Sprint(got) != test.want {
			t.Errorf("%v lists %v, want %s", test.conditions, got, test.want)
		}
	}
	for _, bad := range []string{code.ID + ".min.a", code.ID + ".max.a", amount.ID + ".min.ten", when.ID + ".min.tomorrow",
		"00000000-0000-0000-0000-000000000000.any", amount.ID + ".wat", amount.ID, "nope.any", amount.ID + ".11111111-1111-1111-1111-111111111111"} {
		d.do(http.MethodGet, "/api/v1/conversations?field="+url.QueryEscape(bad), nil, http.StatusBadRequest)
	}
	d.do(http.MethodGet, "/api/v1/conversations?field="+url.QueryEscape(strings.Repeat(amount.ID+".any,", 21)+amount.ID+".none"), nil, http.StatusOK)
}

func TestAViewStillOpensAfterItsFieldIsArchived(t *testing.T) {
	d := newFieldDesk(t)
	product := d.field("Product", "dropdown", false, "Desk", "Chair")
	conversation := d.conversation("Kept")
	d.set(conversation, "", map[string]any{product.ID: "Desk"}, http.StatusOK)
	condition := product.ID + "." + product.option(t, "Desk")
	// The option is archived first, then the whole field.
	raw := d.do(http.MethodPatch, "/api/v1/conversation-fields/"+product.ID, map[string]any{"updated_at": product.UpdatedAt, "options": []map[string]any{
		{"id": product.option(t, "Desk"), "label": "Desk", "archived": true}, {"id": product.option(t, "Chair"), "label": "Chair"}}}, http.StatusOK)
	var changed deskField
	_ = json.Unmarshal([]byte(raw), &changed)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+product.ID, map[string]any{"updated_at": changed.UpdatedAt, "archived": true}, http.StatusOK)
	if got := d.listed(condition); fmt.Sprint(got) != "[Kept]" {
		t.Fatalf("archived filter lists %v", got)
	}
	// An archived option is not set on another conversation.
	other := d.conversation("Other")
	d.set(other, "", map[string]any{product.ID: "Desk"}, http.StatusBadRequest)
}

func TestConversationFieldsNeverCrossWorkspaces(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	a := &fieldDesk{t: t, api: api, pool: pool, admin: createSession(t, api, service, "Field A", "a@fields.example.com")}
	b := &fieldDesk{t: t, api: api, pool: pool, admin: createSession(t, api, service, "Field B", "b@fields.example.com")}
	theirs := b.field("Secret", "dropdown", true, "Hidden")
	theirConversation := b.conversation("Theirs")
	b.set(theirConversation, "", map[string]any{theirs.ID: "Hidden"}, http.StatusOK)
	mine := a.field("Mine", "text", false)
	conversation := a.conversation("Ours")

	if got := a.fields("?counts=true"); len(got) != 1 || got[0].ID != mine.ID {
		t.Fatalf("A lists %+v", got)
	}
	a.do(http.MethodPatch, "/api/v1/conversation-fields/"+theirs.ID, map[string]any{"updated_at": theirs.UpdatedAt, "name": "Taken"}, http.StatusNotFound)
	a.do(http.MethodDelete, "/api/v1/conversation-fields/"+theirs.ID, nil, http.StatusNotFound)
	a.do(http.MethodGet, "/api/v1/conversations/"+theirConversation+"/fields", nil, http.StatusNotFound)
	a.set(theirConversation, "", map[string]any{mine.ID: "x"}, http.StatusNotFound)
	a.set(conversation, "", map[string]any{theirs.ID: "Hidden"}, http.StatusBadRequest)
	a.do(http.MethodGet, "/api/v1/conversations?field="+url.QueryEscape(theirs.ID+".any"), nil, http.StatusBadRequest)
	a.do(http.MethodGet, "/api/v1/conversations?field="+url.QueryEscape(mine.ID+"."+theirs.option(t, "Hidden")), nil, http.StatusBadRequest)
	// B's required field does not stop A.
	a.set(conversation, "resolved", nil, http.StatusOK)
	if got := b.shown(theirConversation); got != "Secret=Hidden" {
		t.Fatalf("B's values = %q", got)
	}
}

func TestConversationFieldsNeedTheirPermissions(t *testing.T) {
	d := newFieldDesk(t)
	field := d.field("Order", "text", false)
	conversation := d.conversation("Perms")
	reader := customToken(t, d.api, d.admin, "Reader", "conversations:read")
	agent := joinAsAgent(t, d.api, d.admin, "agent@fields.example.com")
	for name, call := range map[string]struct {
		token, method, path string
		body                any
		want                int
	}{
		"a reader lists":           {reader, http.MethodGet, "/api/v1/conversation-fields", nil, http.StatusOK},
		"a reader reads values":    {reader, http.MethodGet, "/api/v1/conversations/" + conversation + "/fields", nil, http.StatusOK},
		"a reader sets no value":   {reader, http.MethodPatch, "/api/v1/conversations/" + conversation, map[string]any{"fields": []map[string]any{{"id": field.ID, "value": "x"}}}, http.StatusForbidden},
		"an agent adds no field":   {agent, http.MethodPost, "/api/v1/conversation-fields", map[string]any{"name": "X", "type": "text"}, http.StatusForbidden},
		"an agent changes none":    {agent, http.MethodPatch, "/api/v1/conversation-fields/" + field.ID, map[string]any{"updated_at": field.UpdatedAt, "name": "X"}, http.StatusForbidden},
		"an agent deletes none":    {agent, http.MethodDelete, "/api/v1/conversation-fields/" + field.ID, nil, http.StatusForbidden},
		"an agent sets a value":    {agent, http.MethodPatch, "/api/v1/conversations/" + conversation, map[string]any{"fields": []map[string]any{{"id": field.ID, "value": "x"}}}, http.StatusOK},
		"no session reads nothing": {"", http.MethodGet, "/api/v1/conversation-fields", nil, http.StatusUnauthorized},
	} {
		if response := request(t, d.api, call.method, call.path, call.body, call.token, nil); response.Code != call.want {
			t.Errorf("%s: %d %s, want %d", name, response.Code, response.Body.String(), call.want)
		}
	}
}

// A list row leaves out the values an import kept as text, which can be long on every row; the
// conversation itself holds them.
func TestTheListLeavesOutImportedFieldValues(t *testing.T) {
	d := newFieldDesk(t)
	conversation := d.conversation("Imported")
	if _, err := d.pool.Exec(t.Context(), `UPDATE conversations SET origin='{"system":"freshdesk","external_id":"1","type":"Question",
		"source":null,"due_at":null,"first_response_due_at":null,"cc":[],"forwarded_to":[],
		"custom_fields":[{"name":"cf_x","label":"Legacy code","value":"L-9"}]}' WHERE id=$1`, conversation); err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []struct {
			Origin map[string]any `json:"origin"`
		} `json:"items"`
	}
	d.read("/api/v1/conversations", &page)
	if len(page.Items) != 1 || page.Items[0].Origin["type"] != "Question" || page.Items[0].Origin["custom_fields"] != nil {
		t.Fatalf("list origin = %+v", page.Items)
	}
	var one struct {
		Origin map[string]any `json:"origin"`
	}
	d.read("/api/v1/conversations/"+conversation, &one)
	if one.Origin["custom_fields"] == nil {
		t.Fatalf("origin = %+v", one.Origin)
	}
}

// Changing one option of a long list writes that option alone: a write for each of 1,000 would take the
// person past the 200 ms an action has.
func TestChangingOneOptionWritesOneOption(t *testing.T) {
	d := newFieldDesk(t)
	labels := []string{}
	for i := range domain.MaxFieldOptions - 1 {
		labels = append(labels, fmt.Sprintf("Option %04d", i))
	}
	field := d.field("Big", "dropdown", false, labels...)
	written := func() map[string]string {
		rows, err := d.pool.Query(t.Context(), `SELECT id::text, xmin::text FROM conversation_field_options WHERE field_id=$1`, field.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		var id, version string
		if _, err := pgx.ForEachRow(rows, []any{&id, &version}, func() error { out[id] = version; return nil }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := written()
	list := []map[string]any{}
	for i, option := range field.Options {
		label := option.Label
		if i == 3 {
			label = "Renamed"
		}
		list = append(list, map[string]any{"id": option.ID, "label": label})
	}
	list = append(list, map[string]any{"label": "Added"})
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+field.ID, map[string]any{"updated_at": field.UpdatedAt, "options": list}, http.StatusOK)

	after, changed := written(), 0
	for id, version := range before {
		if after[id] != version {
			changed++
		}
	}
	if changed != 1 || len(after) != len(before)+1 {
		t.Fatalf("wrote %d of the options that were there, %d options now", changed, len(after))
	}
}

func TestAPendingConversationNeedsTheRequiredFieldsToo(t *testing.T) {
	d := newFieldDesk(t)
	d.field("Order number", "text", true)
	conversation := d.conversation("Waiting")
	d.set(conversation, "pending", nil, http.StatusOK)
	for _, status := range []string{"resolved", "closed"} {
		refusal(t, d.set(conversation, status, nil, http.StatusConflict))
	}
	if status, missing := d.status(conversation), d.values(conversation).Missing; status != "pending" || len(missing) != 1 {
		t.Fatalf("status = %s, missing_to_close = %+v", status, missing)
	}
}

// A required field nobody can see any more must not stop a close: there is nowhere to fill it.
func TestAnArchivedRequiredFieldDoesNotStopAClose(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", true)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+order.ID, map[string]any{"updated_at": order.UpdatedAt, "archived": true}, http.StatusOK)
	conversation := d.conversation("Old requirement")
	d.set(conversation, "resolved", nil, http.StatusOK)
}

func TestAnArchivedOptionStaysButIsNotSetAnew(t *testing.T) {
	d := newFieldDesk(t)
	product := d.field("Product", "dropdown", false, "Desk", "Chair")
	chair := product.option(t, "Chair")
	held, other := d.conversation("Held"), d.conversation("New")
	d.set(held, "", map[string]any{product.ID: "Chair"}, http.StatusOK)
	d.do(http.MethodPatch, "/api/v1/conversation-fields/"+product.ID, map[string]any{"updated_at": product.UpdatedAt, "options": []map[string]any{
		{"id": product.option(t, "Desk"), "label": "Desk"}, {"id": chair, "label": "Chair", "archived": true}}}, http.StatusOK)

	d.set(held, "", map[string]any{product.ID: "Chair"}, http.StatusOK)
	d.set(other, "", map[string]any{product.ID: "Chair"}, http.StatusBadRequest)
	d.set(other, "", map[string]any{product.ID: chair}, http.StatusBadRequest)
	if got := d.shown(held) + " / " + d.shown(other); got != "Product=Chair / Product=-" {
		t.Fatalf("values = %q", got)
	}
}

// A value that was cleared leaves a row behind, which every filter reads as empty.
func TestAClearedValueFiltersAsEmpty(t *testing.T) {
	d := newFieldDesk(t)
	order := d.field("Order number", "text", false)
	cleared, filled := d.conversation("Cleared"), d.conversation("Filled")
	d.set(cleared, "", map[string]any{order.ID: "A-1"}, http.StatusOK)
	d.set(cleared, "", map[string]any{order.ID: nil}, http.StatusOK)
	d.set(filled, "", map[string]any{order.ID: "A-2"}, http.StatusOK)

	if got := d.listed(order.ID + ".none"); !slices.Equal(got, []string{"Cleared"}) {
		t.Fatalf("none = %v", got)
	}
	if got := d.listed(order.ID + ".any"); !slices.Equal(got, []string{"Filled"}) {
		t.Fatalf("any = %v", got)
	}
}

func TestARefusedCloseSaysClose(t *testing.T) {
	d := newFieldDesk(t)
	d.field("Order number", "text", true)
	conversation := d.conversation("Closing")
	if message := refusal(t, d.set(conversation, "closed", nil, http.StatusConflict)).Error.Message; message != "Fill in Order number before you close this conversation." {
		t.Fatalf("message = %q", message)
	}
}
