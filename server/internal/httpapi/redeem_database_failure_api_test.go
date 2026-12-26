package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

// whileMissing runs during with a table renamed away, so every query on it fails as in a passing database
// failure, then puts the table back.
func whileMissing(t *testing.T, pool *pgxpool.Pool, table string, during func()) {
	t.Helper()
	rename := func(from, to string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), `ALTER TABLE `+from+` RENAME TO `+to); err != nil {
			t.Fatal(err)
		}
	}
	rename(table, table+"_away")
	defer rename(table+"_away", table)
	during()
}

// A database failure says nothing about the link: the answer is a server error, never the refusal after which
// the sign-in page drops the link, and the same link signs in once the database answers again. Each table
// fails another step: finding the link, locking it, checking the person, joining, starting the session.
func TestADatabaseFailureWhileRedeemingIsNotARefusalAndTheLinkStillWorks(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.HelpCenterDomain = "example.net" })
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Passing Failure", "admin@passing-failure.example.com")
	slug := workspaceSlug(t, api, admin)
	links := map[string]struct {
		tables []string
		host   string
		make   func(t *testing.T) string
	}{
		"pairing": {[]string{"pairing_links", "workspaces", "agents", "sessions"}, testOriginHost, func(t *testing.T) string {
			address, err := service.Pair(t.Context(), slug, "admin@passing-failure.example.com")
			if err != nil {
				t.Fatal(err)
			}
			return linkToken(t, address)
		}},
		"invite": {[]string{"pairing_links", "workspaces", "agents", "invite_roles", "agent_roles", "sessions"}, testOriginHost, func(t *testing.T) string {
			_, address := createContractInvite(t, api, admin, "new@passing-failure.example.com", "agent")
			return linkToken(t, address)
		}},
		"hand-off": {[]string{"pairing_links", "workspaces", "agents", "sessions"}, slug + ".example.net", func(t *testing.T) string {
			address, err := service.Pair(t.Context(), slug, "admin@passing-failure.example.com")
			if err != nil {
				t.Fatal(err)
			}
			var session struct {
				Token string `json:"token"`
			}
			decode(t, redeemFrom(t, api, testOriginHost, "192.0.2.20", linkToken(t, address)), &session)
			_, moved := handoff(t, site, session.Token, testOriginHost, "/")
			return handoffToken(t, moved)
		}},
	}
	for kind, link := range links {
		t.Run(kind, func(t *testing.T) {
			token := link.make(t)
			redeem := func() *httptest.ResponseRecorder {
				req := newRequest(t, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": token, "session_type": "cookie"}, "", nil)
				req.Host = link.host
				req.Header.Set("Origin", "https://"+link.host)
				response := serve(site, req)
				validateContractResponse(t, newRequest(t, http.MethodPost, "/api/v1/auth/redeem", map[string]any{"token": token, "session_type": "cookie"}, "", nil), response)
				return response
			}
			for _, table := range link.tables {
				whileMissing(t, pool, table, func() {
					if response := redeem(); response.Code != http.StatusInternalServerError {
						t.Errorf("redeem while %s cannot be read status=%d body=%s, want 500", table, response.Code, response.Body.String())
					}
				})
			}
			if response := redeem(); response.Code != http.StatusOK {
				t.Fatalf("the same link after the failures status=%d body=%s, want 200", response.Code, response.Body.String())
			}
			if response := redeem(); response.Code != http.StatusUnauthorized {
				t.Fatalf("the link used a second time status=%d body=%s, want 401", response.Code, response.Body.String())
			}
		})
	}
}

// The invite page's own calls answer a database failure as a server error too, and the invite stays good.
func TestADatabaseFailureOnTheInvitePageIsAServerError(t *testing.T) {
	api, service, pool := testAPIWithPool(t)
	admin := createSession(t, api, service, "Invite Failure", "admin@invite-failure.example.com")
	_, address := createContractInvite(t, api, admin, "new@invite-failure.example.com", "agent")
	token := linkToken(t, address)
	opened := func() *httptest.ResponseRecorder {
		return request(t, api, http.MethodPut, "/api/v1/auth/invite-opened", map[string]any{"token": token}, "", nil)
	}
	for _, table := range []string{"pairing_links", "workspaces"} {
		whileMissing(t, pool, table, func() {
			wantResponse(t, previewFrom(t, api, testOriginHost, "192.0.2.21", token), http.StatusInternalServerError, "internal_error")
			wantResponse(t, opened(), http.StatusInternalServerError, "internal_error")
		})
	}
	wantResponse(t, previewFrom(t, api, testOriginHost, "192.0.2.21", token), http.StatusOK, "pending")
	wantResponse(t, opened(), http.StatusNoContent, "")
}

// Every reason a link does not sign in answers alike, so a stranger learns nothing about it.
func TestEveryRefusedLinkAnswersAlike(t *testing.T) {
	api, clock, session, service := clockedAPI(t, nil)
	admin := session("Refused Alike", "admin@refused-alike.example.com")
	slug := workspaceSlug(t, api, admin)
	invite := func(name, role string) (string, string) {
		id, address := createContractInvite(t, api, admin, name+"@refused-alike.example.com", role)
		return id, linkToken(t, address)
	}
	pair := func(name string) string {
		address, err := service.Pair(t.Context(), slug, name+"@refused-alike.example.com")
		if err != nil {
			t.Fatal(err)
		}
		return linkToken(t, address)
	}
	redeem := func(token, role string) *httptest.ResponseRecorder {
		body := map[string]any{"token": token}
		if role != "" {
			body["requested_role"] = role
		}
		return request(t, api, http.MethodPost, "/api/v1/auth/redeem", body, "", nil)
	}

	expired := pair("admin")
	clock.set(clock.Now().Add(20 * time.Minute))
	_, used := invite("used", "agent")
	var joined struct {
		Agent struct {
			ID string `json:"id"`
		} `json:"agent"`
	}
	decode(t, redeem(used, ""), &joined)
	revokedID, revoked := invite("revoked", "agent")
	kbCall(t, api, http.MethodDelete, "/api/v1/auth/invites/"+revokedID, nil, admin, http.StatusNoContent, nil)
	agentsPairing := pair("used")
	unknownRole, notAnAdmin := pair("used"), pair("used")

	unknown := redeem("no-such-token", "")
	wantResponse(t, unknown, http.StatusUnauthorized, "invalid_link")
	for name, response := range map[string]*httptest.ResponseRecorder{
		"expired": redeem(expired, ""), "used": redeem(used, ""), "revoked": redeem(revoked, ""),
		"an unknown role asked for": redeem(unknownRole, "owner"), "a role the person lacks": redeem(notAnAdmin, "admin"),
	} {
		if !sameRefusal(t, response, unknown) {
			t.Errorf("%s: status=%d body=%s, want the answer of an unknown link", name, response.Code, response.Body.String())
		}
	}
	kbCall(t, api, http.MethodPatch, "/api/v1/agents/"+joined.Agent.ID, map[string]any{"active": false}, admin, http.StatusOK, nil)
	if response := redeem(agentsPairing, ""); !sameRefusal(t, response, unknown) {
		t.Errorf("a deactivated person's link: status=%d body=%s, want the answer of an unknown link", response.Code, response.Body.String())
	}
}
