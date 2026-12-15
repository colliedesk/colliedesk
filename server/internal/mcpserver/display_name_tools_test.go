package mcpserver_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestDisplayNameToolsSetClearAndStayInTheirWorkspace(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Name Tools Desk", "admin@name-tools.example.com")
	other := e.newWorkspace("Other Name Desk", "admin@other-name.example.com")
	joinTeam(t, e, w, "agent@name-tools.example.com")
	joinTeam(t, e, other, "agent@other-name.example.com")

	draft := e.connect(w.draft, "")
	if mine := e.ok(draft, "colliedesk_my_settings_set", map[string]any{"display_name": "  Ada Admin "}); mine["your_display_name"] != "Ada Admin" {
		t.Fatalf("set my display name = %v", mine)
	}
	if who := e.ok(draft, "colliedesk_whoami", nil); at(t, who, "agent", "name") != "Ada Admin" {
		t.Fatalf("whoami after the rename = %v", who)
	}
	if mine := e.ok(draft, "colliedesk_my_settings_set", map[string]any{"display_name": ""}); mine["your_display_name"] != "" {
		t.Fatalf("clear my display name = %v", mine)
	}
	if who := e.ok(draft, "colliedesk_whoami", nil); at(t, who, "agent", "name") != "admin@name-tools.example.com" {
		t.Fatalf("whoami after clearing shows %v, want the email", who)
	}
	if message := e.fails(draft, "colliedesk_my_settings_set", map[string]any{"display_name": "Line\nbreak"}); !strings.Contains(message, "80 characters") {
		t.Errorf("a control character: %q", message)
	}
	refusedWithoutPermission(t, e, w.read, "colliedesk_my_settings_set", map[string]any{"display_name": "Asked"})

	admin := e.connect(w.adminTier, "")
	renamed := e.ok(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@name-tools.example.com", "display_name": "Sam Support"})
	if at(t, renamed, "member", "display_name") != "Sam Support" || at(t, renamed, "member", "roles", 0) != "Agent" {
		t.Fatalf("admin rename = %v", renamed)
	}
	_, team := e.rest(http.MethodGet, "/api/v1/agents", nil, w.admin)
	if !strings.Contains(stringify(team), "Sam Support") {
		t.Fatalf("team list after the rename = %v", team)
	}
	if message := e.fails(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@other-name.example.com", "display_name": "Taken"}); !strings.Contains(message, "No ") {
		t.Errorf("renaming a member of another workspace: %q", message)
	}
	_, theirs := e.rest(http.MethodGet, "/api/v1/agents", nil, other.admin)
	if strings.Contains(stringify(theirs), "Taken") {
		t.Fatalf("another workspace's member was renamed: %v", theirs)
	}
}

// A public name is set, kept when left out, refused as an email address and cleared with null or "",
// for oneself and, by an admin, for a teammate of the same workspace only. show_author follows the
// help center update tool.
func TestPublicNameAndShowAuthorTools(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Public Name Desk", "admin@public-name.example.com")
	other := e.newWorkspace("Other Public Desk", "admin@other-public.example.com")
	joinTeam(t, e, w, "agent@public-name.example.com")
	joinTeam(t, e, other, "agent@other-public.example.com")

	draft := e.connect(w.draft, "")
	mine := e.ok(draft, "colliedesk_my_settings_set", map[string]any{"public_name": " Ada from Support "})
	e.requireMatchesOutputSchema(draft, "colliedesk_my_settings_set", mine)
	if mine["your_public_name"] != "Ada from Support" {
		t.Fatalf("set my public name = %v", mine)
	}
	if mine := e.ok(draft, "colliedesk_my_settings_set", map[string]any{"display_name": "Ada"}); mine["your_display_name"] != "Ada" {
		t.Fatalf("set my display name = %v", mine)
	}
	_, me := e.rest(http.MethodGet, "/api/v1/agents", nil, w.admin)
	if !strings.Contains(stringify(me), "Ada from Support") {
		t.Fatalf("a display name change cleared the public name: %v", me)
	}
	if message := e.fails(draft, "colliedesk_my_settings_set", map[string]any{"public_name": "ada@public-name.example.com"}); !strings.Contains(message, "not an email address") {
		t.Errorf("an email as public name: %q", message)
	}
	if mine := e.ok(draft, "colliedesk_my_settings_set", map[string]any{"public_name": nil}); mine["your_public_name"] != nil {
		t.Fatalf("clear my public name = %v", mine)
	}

	admin := e.connect(w.adminTier, "")
	renamed := e.ok(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@public-name.example.com", "public_name": "Sam S."})
	e.requireMatchesOutputSchema(admin, "colliedesk_team_member_update", renamed)
	if at(t, renamed, "member", "public_name") != "Sam S." {
		t.Fatalf("admin public name = %v", renamed)
	}
	if message := e.fails(admin, "colliedesk_team_member_update", map[string]any{"member": "agent@other-public.example.com", "public_name": "Taken"}); !strings.Contains(message, "No ") {
		t.Errorf("naming a member of another workspace: %q", message)
	}
	_, theirs := e.rest(http.MethodGet, "/api/v1/agents", nil, other.admin)
	if strings.Contains(stringify(theirs), "Taken") {
		t.Fatalf("another workspace's member was named: %v", theirs)
	}

	shown := e.ok(admin, "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "", "locale": "en", "show_author": true})
	e.requireMatchesOutputSchema(admin, "colliedesk_help_center_update", shown)
	if got := at(t, shown, "help_center", "show_author"); got != true {
		t.Fatalf("help center show_author = %v, want true", got)
	}
	kept := e.ok(admin, "colliedesk_help_center_update", map[string]any{"enabled": true, "title": "Help", "locale": "en"})
	if got := at(t, kept, "help_center", "show_author"); got != true {
		t.Fatalf("an update without show_author changed it to %v", got)
	}
	list := e.ok(admin, "colliedesk_help_centers_list", map[string]any{})
	e.requireMatchesOutputSchema(admin, "colliedesk_help_centers_list", list)
}
