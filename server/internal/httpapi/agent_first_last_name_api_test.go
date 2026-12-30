package httpapi_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const myNamesPath = "/api/v1/agents/me/display-name"

type personNames struct {
	Email       string `json:"email"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	DisplayName string `json:"display_name"`
}

// names is first, last and display name in one string, so a test compares all three at once.
func (p personNames) names() string { return p.FirstName + "|" + p.LastName + "|" + p.DisplayName }

type namedMe struct {
	Agent   personNames `json:"agent"`
	AskName bool        `json:"ask_name"`
}

func namesOfMe(t *testing.T, api http.Handler, token string, cookie *http.Cookie) namedMe {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/auth/me", nil, token, cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("me status=%d body=%s", response.Code, response.Body.String())
	}
	var me namedMe
	decode(t, response, &me)
	return me
}

func namesInTeam(t *testing.T, f teamFixture, token, email string) string {
	t.Helper()
	var body struct {
		Items []personNames `json:"items"`
	}
	decode(t, request(t, f.api, http.MethodGet, "/api/v1/agents", nil, token, nil), &body)
	for _, item := range body.Items {
		if item.Email == email {
			return item.names()
		}
	}
	t.Fatalf("no agent %s in the team list", email)
	return ""
}

// setPersonNames sends the names and checks the answer against the contract.
func setPersonNames(t *testing.T, api http.Handler, token string, body map[string]any) string {
	t.Helper()
	sent := newRequest(t, http.MethodPatch, myNamesPath, body, token, nil)
	response := serve(api, sent)
	if response.Code != http.StatusOK {
		t.Fatalf("set names %v status=%d body=%s", body, response.Code, response.Body.String())
	}
	validateContractResponse(t, newRequest(t, http.MethodPatch, myNamesPath, body, token, nil), response)
	var agent personNames
	decode(t, response, &agent)
	return agent.names()
}

func inviteToken(t *testing.T, api http.Handler, admin, email string) string {
	t.Helper()
	_, link := createContractInvite(t, api, admin, email, "agent")
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Query().Get("token")
}

func TestSignupNamesThePersonAndTheirDisplayName(t *testing.T) {
	cases := map[string]struct {
		body map[string]any
		want string
	}{
		"first and last":        {map[string]any{"first_name": "  Paul ", "last_name": " Loeb "}, "Paul|Loeb|Paul Loeb"},
		"first only":            {map[string]any{"first_name": "Suharto"}, "Suharto||Suharto"},
		"an older client":       {map[string]any{}, "||"},
		"both too long as one":  {map[string]any{"first_name": strings.Repeat("a", 50), "last_name": strings.Repeat("b", 50)}, strings.Repeat("a", 50) + "|" + strings.Repeat("b", 50) + "|" + strings.Repeat("a", 50)},
		"exactly eighty as one": {map[string]any{"first_name": strings.Repeat("a", 40), "last_name": strings.Repeat("b", 39)}, strings.Repeat("a", 40) + "|" + strings.Repeat("b", 39) + "|" + strings.Repeat("a", 40) + " " + strings.Repeat("b", 39)},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSignupFixture(t, nil)
			test.body["workspace_name"] = "Named Desk"
			created := f.signUpWith(t, "paul@names.example.com", defaultPeer, test.body)
			wantResponse(t, created, http.StatusCreated, "")
			var answer struct {
				Agent personNames `json:"agent"`
			}
			decode(t, created, &answer)
			if got := answer.Agent.names(); got != test.want {
				t.Errorf("sign-up answers %q, want %q", got, test.want)
			}
			me := namesOfMe(t, f.api, "", sessionCookie(t, created))
			if got := me.Agent.names(); got != test.want {
				t.Errorf("GET /auth/me names = %q, want %q", got, test.want)
			}
			// Only the person who gave no name is asked for it.
			if me.AskName != (test.want == "||") {
				t.Errorf("ask_name=%v with names %q", me.AskName, test.want)
			}
		})
	}
}

func TestSignupRefusesABadPersonNameAndCreatesNothing(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"first_name": {"first_name": strings.Repeat("a", 81)},
		"last_name":  {"first_name": "Paul", "last_name": "Lo\neb"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSignupFixture(t, nil)
			body["workspace_name"] = "Bad Name Desk"
			refused := f.signUpWith(t, "bad@names.example.com", defaultPeer, body)
			wantResponse(t, refused, http.StatusBadRequest, "invalid_request")
			if !strings.Contains(refused.Body.String(), name) {
				t.Errorf("the refusal does not name %s: %s", name, refused.Body.String())
			}
			if got := f.count(t, "workspaces"); got != "0" {
				t.Fatalf("workspaces=%s after a refused signup, want 0", got)
			}
		})
	}
}

func TestInviteRedemptionNamesThePersonWhoJoins(t *testing.T) {
	f := newTeamFixture(t)
	redeem := func(token string, names map[string]any) (int, string) {
		t.Helper()
		body := map[string]any{"token": token}
		for key, value := range names {
			body[key] = value
		}
		response := request(t, f.api, http.MethodPost, "/api/v1/auth/redeem", body, "", nil)
		var answer struct {
			Agent personNames `json:"agent"`
		}
		if response.Code == http.StatusOK {
			decode(t, response, &answer)
		}
		return response.Code, answer.Agent.names()
	}
	named := inviteToken(t, f.api, f.admin, "mai@team.example.com")
	// A name that cannot be stored is refused before the link is spent.
	if status, _ := redeem(named, map[string]any{"first_name": "Mai\u202e"}); status != http.StatusBadRequest {
		t.Fatalf("a text-direction override in first_name status=%d, want 400", status)
	}
	if status, names := redeem(named, map[string]any{"first_name": " Mai ", "last_name": "Tran"}); status != http.StatusOK || names != "Mai|Tran|Mai Tran" {
		t.Fatalf("join with a name status=%d names=%q, want Mai|Tran|Mai Tran", status, names)
	}
	if got := namesInTeam(t, f, f.admin, "mai@team.example.com"); got != "Mai|Tran|Mai Tran" {
		t.Fatalf("team list names = %q", got)
	}
	if status, names := redeem(inviteToken(t, f.api, f.admin, "old@team.example.com"), nil); status != http.StatusOK || names != "||" {
		t.Fatalf("an older client joins status=%d names=%q, want no name", status, names)
	}
	// Someone invited again keeps the display name they have.
	setPersonNames(t, f.api, f.ann, map[string]any{"display_name": "Lee Ann"})
	if status, names := redeem(inviteToken(t, f.api, f.admin, "ann@team.example.com"), map[string]any{"first_name": "Ann", "last_name": "Lee"}); status != http.StatusOK || names != "Ann|Lee|Lee Ann" {
		t.Fatalf("a member invited again status=%d names=%q, want Ann|Lee|Lee Ann", status, names)
	}
}

func TestAPairingLinkDoesNotRenameThePerson(t *testing.T) {
	f := newTeamFixture(t)
	setPersonNames(t, f.api, f.admin, map[string]any{"first_name": "Ada", "last_name": "Admin"})
	link, err := f.service.Pair(t.Context(), "team-desk", "admin@team.example.com")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	response := request(t, f.api, http.MethodPost, "/api/v1/auth/redeem",
		map[string]any{"token": parsed.Query().Get("token"), "first_name": "Eve"}, "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("redeem status=%d body=%s", response.Code, response.Body.String())
	}
	if got := namesOfMe(t, f.api, f.admin, nil).Agent.names(); got != "Ada|Admin|Ada Admin" {
		t.Fatalf("names after a pairing link = %q, want them unchanged", got)
	}
}

func TestDisplayNameStartsFromTheFirstAndLastNameAndIsThenKept(t *testing.T) {
	f := newTeamFixture(t)
	steps := []struct {
		why  string
		body map[string]any
		want string
	}{
		{"a last name alone is no display name", map[string]any{"last_name": "Hoàng"}, "|Hoàng|"},
		{"a first name fills an empty display name", map[string]any{"first_name": " Tú "}, "Tú|Hoàng|Tú Hoàng"},
		{"a later first name leaves it", map[string]any{"first_name": "Tu"}, "Tu|Hoàng|Tú Hoàng"},
		{"it can be edited", map[string]any{"display_name": "Hoàng Tú"}, "Tu|Hoàng|Hoàng Tú"},
		{"both names at once leave it", map[string]any{"first_name": "Tú", "last_name": "H."}, "Tú|H.|Hoàng Tú"},
		{"cleared, it starts again from the names", map[string]any{"display_name": " "}, "Tú|H.|Tú H."},
		{"clearing the first name keeps it", map[string]any{"first_name": "", "last_name": ""}, "||Tú H."},
		{"cleared with no first name, it is empty", map[string]any{"display_name": ""}, "||"},
	}
	for _, step := range steps {
		if got := setPersonNames(t, f.api, f.ann, step.body); got != step.want {
			t.Fatalf("%s: names = %q, want %q", step.why, got, step.want)
		}
	}
	// An admin names a teammate by the same rule.
	if status, failure := f.patch(t, f.admin, f.bobID, map[string]any{"first_name": "Bob", "last_name": "Stone"}); status != http.StatusOK {
		t.Fatalf("admin names Bob status=%d error=%+v", status, failure)
	}
	if got := namesInTeam(t, f, f.admin, "bob@team.example.com"); got != "Bob|Stone|Bob Stone" {
		t.Fatalf("Bob's names = %q", got)
	}
}

func TestFirstAndLastNameAreValidatedOnEveryRoute(t *testing.T) {
	f := newTeamFixture(t)
	for _, path := range []string{myNamesPath, "/api/v1/agents/" + f.adminID} {
		for _, field := range []string{"first_name", "last_name"} {
			for _, bad := range []any{strings.Repeat("a", 81), "Ann\nLee", "Ann\x00", "Ann\u202eeL", 42} {
				response := request(t, f.api, http.MethodPatch, path, map[string]any{field: bad}, f.admin, nil)
				if response.Code != http.StatusBadRequest {
					t.Errorf("%s %s %q status=%d, want 400", path, field, bad, response.Code)
				}
			}
			ok := request(t, f.api, http.MethodPatch, path, map[string]any{field: strings.Repeat("é", 80)}, f.admin, nil)
			if ok.Code != http.StatusOK {
				t.Errorf("%s %s of 80 characters status=%d body=%s", path, field, ok.Code, ok.Body.String())
			}
		}
	}
}

func TestNamesStayInTheirWorkspaceAndNeedTheSamePermissionAsTheDisplayName(t *testing.T) {
	f := newTeamFixture(t)
	setPersonNames(t, f.api, f.ann, map[string]any{"first_name": "Ann"})
	if status, _ := f.patch(t, f.otherAdmin, f.annID, map[string]any{"first_name": "Taken", "last_name": "Over"}); status != http.StatusNotFound {
		t.Fatalf("cross-workspace naming status=%d, want 404", status)
	}
	if status, _ := f.patch(t, f.bob, f.annID, map[string]any{"first_name": "Bobbed"}); status != http.StatusForbidden {
		t.Fatalf("agent naming a teammate status=%d, want 403", status)
	}
	read := issueToken(t, f.api, f.ann, "Ann's reader", "read").Token
	refused(t, f.api, http.MethodPatch, myNamesPath, map[string]any{"first_name": "Annie"}, read, "profile:update")
	if got := namesInTeam(t, f, f.admin, "ann@team.example.com"); got != "Ann||Ann" {
		t.Fatalf("a refused change was stored: %q", got)
	}
	// The same address in another workspace is another member: naming one names nobody else.
	joined := request(t, f.api, http.MethodPost, "/api/v1/auth/redeem",
		map[string]any{"token": inviteToken(t, f.api, f.otherAdmin, "ann@team.example.com"), "first_name": "Other", "last_name": "Ann"}, "", nil)
	if joined.Code != http.StatusOK {
		t.Fatalf("join the other workspace status=%d body=%s", joined.Code, joined.Body.String())
	}
	if got := namesInTeam(t, f, f.admin, "ann@team.example.com"); got != "Ann||Ann" {
		t.Fatalf("joining another workspace changed the names here: %q", got)
	}
	if strings.Contains(request(t, f.api, http.MethodGet, "/api/v1/agents", nil, f.otherAdmin, nil).Body.String(), "bob@team.example.com") {
		t.Fatal("another workspace lists this one's member")
	}
}

func TestAPersonWithoutANameIsAskedOnceOnEveryDevice(t *testing.T) {
	f := newTeamFixture(t)
	if !namesOfMe(t, f.api, f.ann, nil).AskName {
		t.Fatal("a person with no first and no display name is not asked")
	}
	// An agent token is not a person at a screen.
	if namesOfMe(t, f.api, issueToken(t, f.api, f.ann, "Assistant", "draft").Token, nil).AskName {
		t.Error("an agent token is asked for a name")
	}
	_, again := createContractInvite(t, f.api, f.admin, "ann@team.example.com", "agent")
	phone := redeemLabelled(t, f.api, again, "Ann phone")
	if got := setPersonNames(t, f.api, f.ann, map[string]any{"ask_name": false}); got != "||" {
		t.Fatalf("Not now changed the names to %q", got)
	}
	if namesOfMe(t, f.api, f.ann, nil).AskName || namesOfMe(t, f.api, phone, nil).AskName {
		t.Error("asked again after Not now")
	}
	if !namesOfMe(t, f.api, f.bob, nil).AskName {
		t.Error("Ann's Not now answered for Bob")
	}
	setPersonNames(t, f.api, f.ann, map[string]any{"ask_name": true})
	if !namesOfMe(t, f.api, phone, nil).AskName {
		t.Error("ask_name true does not ask again")
	}
	// A name answers the question; taking it away later does not ask it again.
	setPersonNames(t, f.api, f.bob, map[string]any{"first_name": "Bob"})
	if namesOfMe(t, f.api, f.bob, nil).AskName {
		t.Error("asked after giving a name")
	}
	setPersonNames(t, f.api, f.bob, map[string]any{"first_name": "", "display_name": ""})
	if namesOfMe(t, f.api, f.bob, nil).AskName {
		t.Error("asked again after clearing the name")
	}
	// A display name from before first names existed is a name.
	if status, _ := f.patch(t, f.admin, f.adminID, map[string]any{"display_name": "Ada Admin"}); status != http.StatusOK {
		t.Fatalf("rename status=%d", status)
	}
	if namesOfMe(t, f.api, f.admin, nil).AskName {
		t.Error("a person with a display name is asked")
	}
}

func TestTheSandboxKeepsTheNamesAndNeverAsks(t *testing.T) {
	d := newSandboxDesk(t, nil)
	d.create(t)
	if !namesOfMe(t, d.api, d.admin, nil).AskName {
		t.Fatal("the admin without a name is not asked in the workspace")
	}
	if namesOfMe(t, d.api, d.enter(t, d.admin), nil).AskName {
		t.Error("the sandbox asks for a name")
	}
	mate := d.invite(t, "mai@acme.example.com", "agent")
	setPersonNames(t, d.api, mate, map[string]any{"first_name": "Mai", "last_name": "Tran", "display_name": "Tran Mai"})
	if got := namesOfMe(t, d.api, d.enter(t, mate), nil).Agent.names(); got != "Mai|Tran|Tran Mai" {
		t.Errorf("names in the sandbox = %q, want Mai|Tran|Tran Mai", got)
	}
}

func TestExportCarriesFirstAndLastNames(t *testing.T) {
	f := newTeamFixture(t)
	setPersonNames(t, f.api, f.ann, map[string]any{"first_name": "Ann", "last_name": "Lee"})
	response := request(t, f.api, http.MethodGet, "/api/v1/export", nil, f.admin, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", response.Code, response.Body.String())
	}
	names := map[string]string{}
	for _, line := range ndjsonLines(t, unzip(t, response.Body.Bytes())["agents.ndjson"]) {
		first, hasFirst := line["first_name"].(string)
		last, hasLast := line["last_name"].(string)
		if !hasFirst || !hasLast {
			t.Fatalf("an exported agent has no first_name or last_name: %v", line)
		}
		names[line["email"].(string)] = first + "|" + last
	}
	if names["ann@team.example.com"] != "Ann|Lee" || names["bob@team.example.com"] != "|" {
		t.Fatalf("exported names = %v", names)
	}
}

// A person whose role may not change their own profile could answer neither way, so they are never held up.
func TestARoleThatMayNotNameItselfIsNotAsked(t *testing.T) {
	f := newTeamFixture(t)
	if response := request(t, f.api, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Reader", "permissions": []string{"team:read"}}, f.admin, nil); response.Code != http.StatusCreated {
		t.Fatalf("create role status=%d body=%s", response.Code, response.Body.String())
	}
	var created struct {
		URL string `json:"url"`
	}
	decode(t, request(t, f.api, http.MethodPost, "/api/v1/auth/invites", map[string]any{"email": "reader@team.example.com", "roles": []string{"Reader"}}, f.admin, nil), &created)
	reader := redeemLabelled(t, f.api, created.URL, "Reader laptop")
	refused(t, f.api, http.MethodPatch, myNamesPath, map[string]any{"ask_name": false}, reader, "profile:update")
	if namesOfMe(t, f.api, reader, nil).AskName {
		t.Fatal("a person who may not save a name is asked for one")
	}
}
