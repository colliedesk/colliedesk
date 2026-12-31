package mcpserver_test

import (
	"net/http"
	"strings"
	"testing"
)

// An AI agent reads and sets first and last names wherever it can the display name, for the person it acts
// as and, as an admin, for a teammate of the same workspace only.
func TestFirstAndLastNameTools(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("First Name Desk", "admin@first-name.example.com")
	other := e.newWorkspace("Other First Desk", "admin@other-first.example.com")
	joinTeam(t, e, w, "long.pham@first-name.example.com")
	joinTeam(t, e, w, "long.tran@first-name.example.com")
	joinTeam(t, e, other, "agent@other-first.example.com")

	draft := e.connect(w.draft, "")
	mine := e.ok(draft, "colliedesk_my_settings_set", map[string]any{"first_name": " Ada ", "last_name": "Admin"})
	e.requireMatchesOutputSchema(draft, "colliedesk_my_settings_set", mine)
	if mine["your_first_name"] != "Ada" || mine["your_last_name"] != "Admin" || mine["your_display_name"] != "Ada Admin" {
		t.Fatalf("set my first and last name = %v, want Ada, Admin and the display name they start", mine)
	}
	if message := e.fails(draft, "colliedesk_my_settings_set", map[string]any{"first_name": "Line\nbreak"}); !strings.Contains(message, "first_name") || !strings.Contains(message, "80 characters") {
		t.Errorf("a control character: %q", message)
	}
	refusedWithoutPermission(t, e, w.read, "colliedesk_my_settings_set", map[string]any{"first_name": "Asked"})

	admin := e.connect(w.adminTier, "")
	for email, last := range map[string]string{"long.pham@first-name.example.com": "Pham", "long.tran@first-name.example.com": "Tran"} {
		named := e.ok(admin, "colliedesk_team_member_update", map[string]any{"member": email, "first_name": "Long", "last_name": last})
		e.requireMatchesOutputSchema(admin, "colliedesk_team_member_update", named)
		if at(t, named, "member", "first_name") != "Long" || at(t, named, "member", "last_name") != last || at(t, named, "member", "display_name") != "Long "+last {
			t.Fatalf("name a teammate = %v", named)
		}
	}
	listed := e.ok(draft, "colliedesk_agents_list", nil)
	e.requireMatchesOutputSchema(draft, "colliedesk_agents_list", listed)
	if at(t, listed, "agents", 0, "first_name") != "Ada" || at(t, listed, "agents", 0, "last_name") != "Admin" {
		t.Fatalf("the team list leaves out the first and last name: %v", listed)
	}
	if message := e.fails(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@other-first.example.com", "first_name": "Taken"}); !strings.Contains(message, "No ") {
		t.Errorf("naming a member of another workspace: %q", message)
	}
	_, theirs := e.rest(http.MethodGet, "/api/v1/agents", nil, other.admin)
	if strings.Contains(stringify(theirs), "Taken") {
		t.Fatalf("another workspace's member was named: %v", theirs)
	}
}

// A call that is refused for a name or for a timezone changes neither: the caller fixes it and sends it again.
func TestARefusedNameOrTimezoneStoresNothing(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Whole Call Desk", "admin@whole-call.example.com")
	session := e.connect(w.draft, "")
	e.ok(session, "colliedesk_my_settings_set", map[string]any{"timezone": "Europe/Berlin", "first_name": "Ada"})
	for _, refused := range []map[string]any{
		{"timezone": "Asia/Tokyo", "first_name": "Line\nbreak"},
		{"timezone": "Asia/Tokyo", "display_name": "Line\nbreak"},
		{"timezone": "Mars/Olympus", "first_name": "Eve"},
		{"timezone": "Local", "first_name": "Eve"},
	} {
		e.fails(session, "colliedesk_my_settings_set", refused)
		if got := e.ok(session, "colliedesk_workspace_settings_get", nil); got["your_timezone"] != "Europe/Berlin" {
			t.Errorf("%v was refused, but the timezone is now %v", refused, got["your_timezone"])
		}
		if got := e.ok(session, "colliedesk_agents_list", nil); at(t, got, "agents", 0, "first_name") != "Ada" {
			t.Errorf("%v was refused, but the first name is now %v", refused, at(t, got, "agents", 0, "first_name"))
		}
	}
}

// A name that is refused must not leave a role given or taken by the same call.
func TestARefusedMemberNameChangesNoRole(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Whole Member Desk", "admin@whole-member.example.com")
	joinTeam(t, e, w, "agent@whole-member.example.com")
	admin := e.connect(w.adminTier, "")
	e.ok(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@whole-member.example.com", "first_name": "Ada", "last_name": "Tran"})
	member := func() string {
		found := e.ok(admin, "colliedesk_agents_list", nil)
		for _, person := range found["agents"].([]any) {
			if person := person.(map[string]any); person["email"] == "agent@whole-member.example.com" {
				if got := person["name"]; got != "Ada Tran" {
					t.Fatalf("listed name = %v, want Ada Tran", got)
				}
				return stringify(map[string]any{"roles": person["roles"], "first": person["first_name"], "last": person["last_name"]})
			}
		}
		t.Fatal("the member is not listed")
		return ""
	}
	before := member()
	joinTeam(t, e, w, "gone@whole-member.example.com")
	e.ok(admin, "colliedesk_team_member_update", map[string]any{"member": "gone@whole-member.example.com", "active": false})
	for _, target := range []string{"nobody@whole-member.example.com", "gone@whole-member.example.com", "agent@whole-member.example.com"} {
		message := e.fails(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@whole-member.example.com", "add_roles": []string{"Admin"}, "active": false, "reassign_to": target})
		if after := member(); after != before {
			t.Errorf("reassign_to %s was refused (%s), but the member is now %s, want %s", target, message, after, before)
		}
	}
	for field, value := range map[string]string{"first_name": "Line\nbreak", "last_name": "Line\nbreak", "display_name": "Line\nbreak", "public_name": "a@b.example"} {
		message := e.fails(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@whole-member.example.com", "add_roles": []string{"Admin"}, field: value})
		if after := member(); after != before {
			t.Fatalf("%s was refused (%s), but the member is now %s, want %s", field, message, after, before)
		}
	}
}

func TestARefusedTimezoneDoesNotRenameTheWorkspace(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Kept Desk", "admin@kept-desk.example.com")
	admin := e.connect(w.adminTier, "")
	for _, zone := range []string{"Mars/Olympus", "Local", ""} {
		e.fails(admin, "colliedesk_workspace_settings_update", map[string]any{"name": "Renamed Desk", "timezone": zone})
		if got := e.ok(admin, "colliedesk_workspace_settings_get", nil); at(t, got, "workspace", "name") != "Kept Desk" {
			t.Fatalf("timezone %q was refused, but the workspace is now %v", zone, got["workspace"])
		}
	}
}

// The web app shows a teammate by first name, so a person tells their agent that name. Two teammates who
// share it are never guessed between.
func TestATeammateIsFoundByFirstName(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Find First Desk", "admin@find-first.example.com")
	for _, email := range []string{"mai@find-first.example.com", "long.pham@find-first.example.com", "long.tran@find-first.example.com"} {
		joinTeam(t, e, w, email)
	}
	admin := e.connect(w.adminTier, "")
	for email, first := range map[string]string{"mai@find-first.example.com": "Mai", "long.pham@find-first.example.com": "Long", "long.tran@find-first.example.com": "Long"} {
		e.ok(admin, "colliedesk_team_member_update", map[string]any{"member": email, "first_name": first, "last_name": "T " + email[:8]})
	}
	_, contact := e.rest(http.MethodPost, "/api/v1/contacts", map[string]any{"name": "Cu", "email": "cu@find-first-customer.example.com"}, w.admin)
	status, conversation := e.rest(http.MethodPost, "/api/v1/conversations", map[string]any{"contact_id": contact["id"], "subject": "Who takes it"}, w.admin)
	if status != http.StatusCreated {
		t.Fatalf("create conversation status=%d body=%v", status, conversation)
	}
	assigned := e.ok(admin, "colliedesk_conversation_update", map[string]any{"conversation_id": conversation["id"], "assignee": "mai"})
	if at(t, assigned, "conversation", "assignee", "email") != "mai@find-first.example.com" {
		t.Fatalf("assign to mai = %v", assigned)
	}
	message := e.fails(admin, "colliedesk_conversation_update", map[string]any{"conversation_id": conversation["id"], "assignee": "Long"})
	if !strings.Contains(message, "long.pham@find-first.example.com") || !strings.Contains(message, "long.tran@find-first.example.com") {
		t.Errorf("a first name two teammates share: %q, want both emails", message)
	}
	message = e.fails(admin, "colliedesk_team_member_update", map[string]any{"member": "long", "last_name": "Guessed"})
	if !strings.Contains(message, "long.pham@find-first.example.com") || !strings.Contains(message, "long.tran@find-first.example.com") {
		t.Errorf("updating a member by a shared first name: %q, want both emails", message)
	}
}
