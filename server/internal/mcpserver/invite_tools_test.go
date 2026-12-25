package mcpserver_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

const invitedByLink = "link"

func people(t *testing.T, answer map[string]any) []any {
	t.Helper()
	list, _ := answer["people"].([]any)
	return list
}

func redeemLink(t *testing.T, e *env, link string) int {
	t.Helper()
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	status, _ := e.rest(http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": parsed.Query().Get("token")}, "")
	return status
}

// Five people are invited with one call, each gets their own outcome, and inviting them again makes no
// second invite.
func TestInvitingFivePeopleTakesOneCall(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Five Invites Desk", "admin@five-invites.example.com")
	session := e.connect(w.adminTier, "")
	emails := []any{"one@five.example.com", "Two <two@five.example.com>", "three@five.example.com", "admin@five-invites.example.com", "not-an-address"}

	invited := e.ok(session, "colliedesk_invite_create", map[string]any{"emails": emails})
	e.requireMatchesOutputSchema(session, "colliedesk_invite_create", invited)
	if invited["delivery"] != invitedByLink {
		t.Fatalf("delivery on a server without mail = %v", invited["delivery"])
	}
	var outcomes, links []string
	for index := range people(t, invited) {
		outcomes = append(outcomes, at(t, invited, "people", index, "outcome").(string))
		if link, ok := people(t, invited)[index].(map[string]any)["url"].(string); ok {
			links = append(links, link)
		}
	}
	if got, want := strings.Join(outcomes, " "), "invited invited invited already_member invalid_email"; got != want {
		t.Fatalf("outcomes = %s, want %s", got, want)
	}
	if len(links) != 3 || links[0] == links[1] || at(t, invited, "people", 1, "email") != "two@five.example.com" ||
		!strings.Contains(stringify(invited), "privately") || !strings.Contains(at(t, invited, "people", 3, "next").(string), "colliedesk_team_member_update") {
		t.Fatalf("invited = %v", invited)
	}
	if code := redeemLink(t, e, links[0]); code != http.StatusOK {
		t.Fatalf("the first person's link: %d", code)
	}

	again := e.ok(session, "colliedesk_invite_create", map[string]any{"emails": []any{"three@five.example.com"}})
	if at(t, again, "people", 0, "outcome") != "already_invited" || strings.Contains(stringify(again), "token=") ||
		!strings.Contains(at(t, again, "people", 0, "next").(string), "colliedesk_invite_resend") {
		t.Fatalf("invited again = %v", again)
	}

	listed := e.ok(session, "colliedesk_invites_list", nil)
	e.requireMatchesOutputSchema(session, "colliedesk_invites_list", listed)
	states := map[string]any{}
	for index := range listed["invites"].([]any) {
		states[at(t, listed, "invites", index, "email").(string)] = at(t, listed, "invites", index, "state")
	}
	if len(states) != 3 || states["one@five.example.com"] != "joined" || states["three@five.example.com"] != "link_made" || listed["can_email"] != false {
		t.Fatalf("invites = %v", listed)
	}
}

// An invite is sent again by address or by id; the one-time link comes back once.
func TestAnAgentSendsAnInviteAgain(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Resend Desk", "admin@resend-tools.example.com")
	session := e.connect(w.adminTier, "")
	first := e.ok(session, "colliedesk_invite_create", map[string]any{"email": "new@resend-tools.example.com", "delivery": invitedByLink})
	id := at(t, first, "people", 0, "invite", "id").(string)

	for _, invite := range []string{"New@resend-tools.example.com", id} {
		sent := e.ok(session, "colliedesk_invite_resend", map[string]any{"invite": invite})
		e.requireMatchesOutputSchema(session, "colliedesk_invite_resend", sent)
		if link, _ := sent["url"].(string); !strings.Contains(link, "token=") || at(t, sent, "invite", "id") != id || !strings.Contains(sent["next"].(string), "privately") {
			t.Fatalf("resend of %s = %v", invite, sent)
		}
	}
	if message := e.fails(session, "colliedesk_invite_resend", map[string]any{"invite": id, "delivery": "email"}); !strings.Contains(message, `delivery "link"`) {
		t.Errorf("email on a server without mail: %q", message)
	}
	if message := e.fails(session, "colliedesk_invite_resend", map[string]any{"invite": "nobody@resend-tools.example.com"}); !strings.Contains(message, "colliedesk_invites_list") {
		t.Errorf("unknown address: %q", message)
	}
	e.ok(session, "colliedesk_invite_revoke", map[string]any{"invite_id": id})
	if message := e.fails(session, "colliedesk_invite_resend", map[string]any{"invite": id}); !strings.Contains(message, "revoked") {
		t.Errorf("revoked: %q", message)
	}
	if message := e.fails(session, "colliedesk_invite_create", map[string]any{}); !strings.Contains(message, "emails") {
		t.Errorf("nobody to invite: %q", message)
	}
	if message := e.fails(session, "colliedesk_invite_create", map[string]any{"email": "a@x.example.com", "emails": []any{"b@x.example.com"}}); !strings.Contains(message, "not both") {
		t.Errorf("both arguments: %q", message)
	}

	other := e.newWorkspace("Other Resend Desk", "admin@other-resend-tools.example.com")
	theirs := e.connect(other.adminTier, "")
	mine := e.ok(session, "colliedesk_invite_create", map[string]any{"email": "kept@resend-tools.example.com"})
	for _, invite := range []string{at(t, mine, "people", 0, "invite", "id").(string), "kept@resend-tools.example.com"} {
		if message := e.fails(theirs, "colliedesk_invite_resend", map[string]any{"invite": invite}); !strings.Contains(message, "colliedesk_invites_list") {
			t.Errorf("another workspace's invite %s: %q", invite, message)
		}
	}
	refusedWithoutPermission(t, e, w.send, "colliedesk_invite_resend", map[string]any{"invite": "kept@resend-tools.example.com"})
}

// A refused resend says what is wrong with this invite, not with the workspace, and what works instead.
func TestARefusedResendSaysWhatStillWorks(t *testing.T) {
	e := newEnvWith(t, func(config *httpapi.Config) {
		config.Email.SMTP = email.SMTPConfig{Host: "127.0.0.1", Port: 2525}
		config.Email.MailFromDomain = "mail.example.net"
	})
	w := e.newWorkspace("Again Desk", "admin@again-tools.example.com")
	session := e.connect(w.adminTier, "")

	e.ok(session, "colliedesk_invite_create", map[string]any{"emails": []any{"soon@again-tools.example.com"}})
	message := e.fails(session, "colliedesk_invite_resend", map[string]any{"invite": "soon@again-tools.example.com"})
	if strings.Contains(message, "workspace") || !strings.Contains(message, "less than a minute ago") || !strings.Contains(message, "Try again in") || !strings.Contains(message, `delivery "link"`) {
		t.Errorf("resend too soon: %q", message)
	}

	created := e.ok(session, "colliedesk_invite_create", map[string]any{"email": "in@again-tools.example.com", "delivery": invitedByLink})
	link, _ := at(t, created, "people", 0, "url").(string)
	if code := redeemLink(t, e, link); code != http.StatusOK {
		t.Fatalf("redeem = %d", code)
	}
	message = e.fails(session, "colliedesk_invite_resend", map[string]any{"invite": "IN@again-tools.example.com"})
	if !strings.Contains(message, "already joined") || !strings.Contains(message, "colliedesk_team_member_update") {
		t.Errorf("resend after joining: %q", message)
	}
}
