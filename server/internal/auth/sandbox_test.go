package auth_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type sandboxWorld struct {
	t       *testing.T
	db      *database.DB
	service *auth.Service
	ctx     context.Context
}

func newSandboxWorld(t *testing.T) sandboxWorld {
	t.Helper()
	db := database.New(databasetest.Pool(t))
	return sandboxWorld{t: t, db: db, service: auth.NewWithDB(db, "https://desk.example.com"), ctx: context.Background()}
}

// workspace creates one and signs its admin in as a browser would.
func (w sandboxWorld) workspace(name, email string) (auth.Principal, string) {
	w.t.Helper()
	_, link, err := w.service.CreateWorkspace(w.ctx, name, email)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.signIn(link, "")
}

// signIn redeems a one-time link into a cookie session; current is the cookie the browser already holds.
func (w sandboxWorld) signIn(link, current string) (auth.Principal, string) {
	w.t.Helper()
	_, token, found := strings.Cut(link, "?token=")
	if !found {
		// A link into or out of a sandbox signs in as it opens.
		_, token, found = strings.Cut(link, "/sign-in#handoff=")
	}
	if !found {
		w.t.Fatalf("no token in link %q", link)
	}
	redeemed, err := w.service.RedeemLink(w.ctx, auth.Redemption{Token: token, Cookie: true, Current: current})
	if err != nil {
		w.t.Fatalf("redeem %s: %v", link, err)
	}
	who, err := w.service.Authenticate(w.ctx, redeemed.Token, true)
	if err != nil {
		w.t.Fatalf("authenticate: %v", err)
	}
	return who, redeemed.Token
}

func (w sandboxWorld) exec(workspaceID, sql string, args ...any) {
	w.t.Helper()
	if err := w.db.InWorkspace(w.ctx, workspaceID, func(tx pgx.Tx) error {
		_, err := tx.Exec(w.ctx, sql, args...)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
}

func (w sandboxWorld) text(workspaceID, sql string, args ...any) string {
	w.t.Helper()
	var value string
	if err := w.db.InWorkspace(w.ctx, workspaceID, func(tx pgx.Tx) error {
		return tx.QueryRow(w.ctx, sql, args...).Scan(&value)
	}); err != nil {
		w.t.Fatal(err)
	}
	return value
}

// member adds a person with the Agent role to who's workspace and signs them in.
func (w sandboxWorld) member(who auth.Principal, email string) (auth.Principal, string) {
	w.t.Helper()
	w.exec(who.Workspace.ID, `INSERT INTO agents(workspace_id,email,role) VALUES($1,$2,'agent')`, who.Workspace.ID, email)
	link, err := w.service.Pair(w.ctx, who.Workspace.Slug, email)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.signIn(link, "")
}

func (w sandboxWorld) sandbox(who auth.Principal) auth.WorkspaceRef {
	w.t.Helper()
	ref, _, err := w.service.CreateSandbox(w.ctx, who)
	if err != nil {
		w.t.Fatal(err)
	}
	return ref
}

// open opens who's sandbox in a browser that holds current.
func (w sandboxWorld) open(who auth.Principal, current string) (auth.Principal, string) {
	w.t.Helper()
	link, err := w.service.OpenSandbox(w.ctx, who)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.signIn(link.URL, current)
}

func holdsAdmin(who auth.Principal) bool {
	return slices.ContainsFunc(who.Agent.Roles, func(role domain.RoleRef) bool {
		return role.System != nil && *role.System == domain.SystemRoleAdmin
	})
}

func TestAWorkspaceHasOneSandboxThatIsNoCustomer(t *testing.T) {
	w := newSandboxWorld(t)
	admin, _ := w.workspace("Acme Support", "admin@acme.test")

	ids := make([]string, 6)
	created := make([]bool, len(ids))
	var wait sync.WaitGroup
	for i := range ids {
		wait.Add(1)
		go func() {
			defer wait.Done()
			ref, isNew, err := w.service.CreateSandbox(w.ctx, admin)
			if err != nil {
				t.Error(err)
			}
			ids[i], created[i] = ref.ID, isNew
		}()
	}
	wait.Wait()
	if len(slices.Compact(ids)) != 1 || ids[0] == "" || ids[0] == admin.Workspace.ID {
		t.Fatalf("sandbox ids = %v, want one workspace of its own", ids)
	}
	made := 0
	for _, isNew := range created {
		if isNew {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("created %d times, want once", made)
	}
	ref, _, _ := w.service.CreateSandbox(w.ctx, admin)
	if ref.Slug != "acme-support-sandbox" || ref.Name != "Acme Support sandbox" {
		t.Fatalf("sandbox = %+v", ref)
	}
	if got := w.text(ref.ID, `SELECT sandbox_of::text FROM workspaces WHERE id=$1`, ref.ID); got != admin.Workspace.ID {
		t.Fatalf("sandbox_of = %s", got)
	}
	if got := w.text(ref.ID, `SELECT count(*)::text FROM workspace_milestones WHERE workspace_id=$1`, ref.ID); got != "0" {
		t.Fatalf("milestones = %s, want none", got)
	}
	if got := w.text(ref.ID, `SELECT plan||'/'||granted_by FROM workspace_comp_plans WHERE workspace_id=$1`, ref.ID); got != "team25/sandbox" {
		t.Fatalf("comp plan = %s", got)
	}
	parent, ok, err := w.service.ParentOfSandbox(w.ctx, ref.ID)
	if err != nil || !ok || parent.ID != admin.Workspace.ID {
		t.Fatalf("parent = %+v %v %v", parent, ok, err)
	}
	if _, ok, err := w.service.SandboxOf(w.ctx, ref.ID); err != nil || ok {
		t.Fatalf("a sandbox has a sandbox: %v %v", ok, err)
	}
	// Creating from inside a sandbox answers that sandbox: there is no sandbox of a sandbox.
	inside, _ := w.open(admin, "")
	again, isNew, err := w.service.CreateSandbox(w.ctx, inside)
	if err != nil || isNew || again.ID != ref.ID {
		t.Fatalf("from inside = %+v %v %v", again, isNew, err)
	}
}

func TestASandboxNameAndSlugFitTheirLimits(t *testing.T) {
	w := newSandboxWorld(t)
	admin, _ := w.workspace("Long", "admin@long.test")
	long := strings.Repeat("é", domain.MaxWorkspaceNameRunes)
	slug := strings.Repeat("a", 54) + "-bbbbbbbb"
	w.exec(admin.Workspace.ID, `UPDATE workspaces SET name=$2,slug=$3 WHERE id=$1`, admin.Workspace.ID, long, slug)

	ref := w.sandbox(admin)

	if !utf8.ValidString(ref.Name) || utf8.RuneCountInString(ref.Name) != domain.MaxWorkspaceNameRunes || !strings.HasSuffix(ref.Name, "é sandbox") {
		t.Fatalf("name = %q (%d runes)", ref.Name, utf8.RuneCountInString(ref.Name))
	}
	if want := strings.Repeat("a", 54) + "-sandbox"; ref.Slug != want {
		t.Fatalf("slug = %q, want %q", ref.Slug, want)
	}
}

func TestASandboxSlugTakenByAnotherWorkspaceGetsASuffix(t *testing.T) {
	w := newSandboxWorld(t)
	w.workspace("Beta sandbox", "owner@other.test")
	admin, _ := w.workspace("Beta", "admin@beta.test")

	ref := w.sandbox(admin)

	if !strings.HasPrefix(ref.Slug, "beta-sandbox-") || len(ref.Slug) != len("beta-sandbox-")+4 {
		t.Fatalf("slug = %q, want beta-sandbox-<4 hex>", ref.Slug)
	}
}

func TestOpeningASandboxKeepsTheCallersCeiling(t *testing.T) {
	w := newSandboxWorld(t)
	admin, _ := w.workspace("Acme", "admin@acme.test")
	w.sandbox(admin)

	inside, _ := w.open(admin, "")
	if !inside.Workspace.Sandbox || inside.LimitedTo != nil || !holdsAdmin(inside) {
		t.Fatalf("an admin's session in the sandbox = %+v limited %v", inside.Workspace, inside.LimitedTo)
	}

	link, err := w.service.Pair(w.ctx, admin.Workspace.Slug, "admin@acme.test")
	if err != nil {
		t.Fatal(err)
	}
	_, pairing, _ := strings.Cut(link, "?token=")
	redeemed, err := w.service.Redeem(w.ctx, pairing, "agent", "", true)
	if err != nil {
		t.Fatal(err)
	}
	limited, err := w.service.Authenticate(w.ctx, redeemed.Token, true)
	if err != nil || limited.LimitedTo == nil {
		t.Fatalf("limited session = %+v %v", limited.LimitedTo, err)
	}
	if fromLimited, _ := w.open(limited, ""); fromLimited.LimitedTo == nil {
		t.Fatal("a session limited to the Agent role opened a whole session")
	}

	token, err := w.service.CreateAgentToken(w.ctx, admin, auth.TokenRequest{Label: "bot", RoleName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	asToken, err := w.service.Authenticate(w.ctx, token.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	if fromToken, _ := w.open(asToken, ""); fromToken.LimitedTo == nil {
		t.Fatal("a token opened a whole session")
	}

	agent, _ := w.member(admin, "sam@acme.test")
	if inside, _ := w.open(agent, ""); holdsAdmin(inside) {
		t.Fatal("an agent of the workspace is an admin of its sandbox")
	}

	// Someone who lost Admin in the workspace loses it in the sandbox at the next open.
	w.exec(admin.Workspace.ID, `DELETE FROM agent_roles WHERE workspace_id=$1 AND agent_id=$2`, admin.Workspace.ID, admin.Agent.ID)
	w.exec(admin.Workspace.ID, `INSERT INTO agent_roles(workspace_id,agent_id,role_id,granted_at)
		SELECT $1,$2,id,now() FROM roles WHERE workspace_id=$1 AND system='agent'`, admin.Workspace.ID, admin.Agent.ID)
	demoted, err := w.service.Authenticate(w.ctx, token.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	if inside, _ := w.open(demoted, ""); holdsAdmin(inside) {
		t.Fatal("a demoted admin kept Admin in the sandbox")
	}
}

func TestDeactivatedInTheWorkspaceIsOutOfItsSandbox(t *testing.T) {
	w := newSandboxWorld(t)
	admin, _ := w.workspace("Acme", "admin@acme.test")
	w.sandbox(admin)
	sam, _ := w.member(admin, "sam@acme.test")
	inside, cookie := w.open(sam, "")
	token, err := w.service.CreateAgentToken(w.ctx, inside, auth.TokenRequest{Label: "bot", RoleName: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Authenticate(w.ctx, token.Token, false); err != nil {
		t.Fatalf("token before: %v", err)
	}

	w.exec(admin.Workspace.ID, `UPDATE agents SET deactivated_at=now() WHERE workspace_id=$1 AND id=$2`, admin.Workspace.ID, sam.Agent.ID)

	if _, err := w.service.Authenticate(w.ctx, cookie, true); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("cookie after deactivation = %v, want ErrSessionRevoked", err)
	}
	if _, err := w.service.Authenticate(w.ctx, token.Token, false); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("token after deactivation = %v, want ErrInvalidCredential", err)
	}
}

func TestBackToTheWorkspaceOnOneOrigin(t *testing.T) {
	w := newSandboxWorld(t)
	admin, cookie := w.workspace("Acme", "admin@acme.test")
	_, otherCookie := w.workspace("Other", "admin@other.test")
	sam, samCookie := w.member(admin, "sam@acme.test")
	w.sandbox(admin)

	noWayBack := func(name string, who auth.Principal) {
		t.Helper()
		if _, err := w.service.ReturnFromSandbox(w.ctx, who); !errors.Is(err, auth.ErrNoWayBack) {
			t.Errorf("%s: return = %v, want ErrNoWayBack", name, err)
		}
		if can, err := w.service.CanReturn(w.ctx, who); err != nil || can {
			t.Errorf("%s: can return = %v %v", name, can, err)
		}
	}
	bare, _ := w.open(admin, "")
	noWayBack("opened in another browser", bare)
	stranger, _ := w.open(admin, otherCookie)
	noWayBack("browser signed in to another workspace", stranger)
	colleague, _ := w.open(admin, samCookie)
	noWayBack("browser signed in as another person", colleague)

	inside, sandboxCookie := w.open(admin, cookie)
	if can, err := w.service.CanReturn(w.ctx, inside); err != nil || !can {
		t.Fatalf("can return = %v %v", can, err)
	}
	link, err := w.service.ReturnFromSandbox(w.ctx, inside)
	if err != nil || link.Opens != "workspace" || link.ExpiresAt == nil {
		t.Fatalf("return = %+v %v", link, err)
	}
	back, _ := w.signIn(link.URL, sandboxCookie)
	if back.Workspace.ID != admin.Workspace.ID || back.Agent.ID != admin.Agent.ID || back.LimitedTo != nil {
		t.Fatalf("back = %+v %+v", back.Workspace, back.LimitedTo)
	}

	token, err := w.service.CreateAgentToken(w.ctx, inside, auth.TokenRequest{Label: "bot", RoleName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	asToken, err := w.service.Authenticate(w.ctx, token.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	noWayBack("an agent token of the sandbox", asToken)

	parentSession := func(set string) {
		t.Helper()
		w.exec(admin.Workspace.ID, `UPDATE sessions SET `+set+` WHERE workspace_id=$1 AND id=$2`, admin.Workspace.ID, admin.SessionID)
	}
	parentSession(`expires_at=now()-interval '1 second'`)
	noWayBack("the session it came from has expired", inside)
	parentSession(`expires_at=now()+interval '1 day'`)
	if can, err := w.service.CanReturn(w.ctx, inside); err != nil || !can {
		t.Fatalf("can return with the session live again = %v %v", can, err)
	}
	parentSession(`revoked_at=now()`)
	noWayBack("the session it came from is revoked", inside)
	_ = sam
}

func TestBackToTheWorkspaceFromItsOwnHostIsItsAddress(t *testing.T) {
	w := newSandboxWorld(t)
	w.service = w.service.WithWorkspaceHosts("example.com")
	_, link, err := w.service.CreateWorkspace(w.ctx, "Acme", "admin@acme.test")
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := w.signIn(link, "")
	w.sandbox(admin)
	opened, err := w.service.OpenSandbox(w.ctx, admin)
	if err != nil || !strings.HasPrefix(opened.URL, "https://acme-sandbox.example.com/sign-in#handoff=") || opened.Opens != "sandbox" {
		t.Fatalf("open = %+v %v", opened, err)
	}
	inside, _ := w.signIn(opened.URL, "")

	back, err := w.service.ReturnFromSandbox(w.ctx, inside)

	if err != nil || back.URL != "https://acme.example.com" || back.ExpiresAt != nil || back.Opens != "workspace" {
		t.Fatalf("return = %+v %v, want the bare address", back, err)
	}
}

func TestCloudSignInSkipsTheSandbox(t *testing.T) {
	w := newSandboxWorld(t)
	admin, _ := w.workspace("Acme", "admin@acme.test")
	ref := w.sandbox(admin)
	w.open(admin, "")

	redeemed, choices, err := w.service.ExchangeCloud(w.ctx, "admin@acme.test", "", "")
	if err != nil || choices != nil || redeemed.Workspace.ID != admin.Workspace.ID || redeemed.OtherWorkspaces {
		t.Fatalf("one real workspace: %+v choices %v other %v %v", redeemed.Workspace, choices, redeemed.OtherWorkspaces, err)
	}
	listed, err := w.service.CloudWorkspaces(w.ctx, "admin@acme.test")
	if err != nil || len(listed) != 2 || listed[0].Sandbox || !listed[1].Sandbox || listed[1].Slug != ref.Slug {
		t.Fatalf("switch list = %+v %v", listed, err)
	}
	if named, _, err := w.service.ExchangeCloud(w.ctx, "admin@acme.test", ref.Slug, ""); err != nil || named.Workspace.ID != ref.ID {
		t.Fatalf("named sandbox = %+v %v", named.Workspace, err)
	}

	w.workspace("Second", "admin@acme.test")
	if _, choices, err := w.service.ExchangeCloud(w.ctx, "admin@acme.test", "", ""); err != nil || len(choices) != 3 {
		t.Fatalf("two real workspaces: choices = %+v %v", choices, err)
	}

	w.exec(admin.Workspace.ID, `UPDATE agents SET deactivated_at=now() WHERE workspace_id=$1 AND id=$2`, admin.Workspace.ID, admin.Agent.ID)
	listed, err = w.service.CloudWorkspaces(w.ctx, "admin@acme.test")
	if err != nil || len(listed) != 1 || listed[0].Slug != "second" {
		t.Fatalf("after deactivation = %+v %v", listed, err)
	}
}

// A way back gives what the person left with: a session held to the Agent role stays held to it.
func TestBackFromTheSandboxStaysWithinTheCeilingItCameWith(t *testing.T) {
	w := newSandboxWorld(t)
	admin, cookie := w.workspace("Acme", "admin@acme.test")
	w.exec(admin.Workspace.ID, `UPDATE sessions SET role_id=(SELECT id FROM roles WHERE workspace_id=$1 AND system=$3)
		WHERE workspace_id=$1 AND id=$2`, admin.Workspace.ID, admin.SessionID, domain.SystemRoleAgent)
	w.sandbox(admin)
	inside, sandboxCookie := w.open(admin, cookie)

	link, err := w.service.ReturnFromSandbox(w.ctx, inside)
	if err != nil {
		t.Fatal(err)
	}
	back, _ := w.signIn(link.URL, sandboxCookie)

	if back.Workspace.ID != admin.Workspace.ID || back.LimitedTo == nil {
		t.Fatalf("back = %+v limited to %+v, want the workspace within the Agent role", back.Workspace, back.LimitedTo)
	}
}
