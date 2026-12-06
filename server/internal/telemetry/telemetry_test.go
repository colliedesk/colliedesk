package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/telemetry"
	"github.com/jackc/pgx/v5"
)

func TestConfigFromEnv(t *testing.T) {
	cases := []struct {
		name       string
		env        map[string]string
		origin     string
		cloud      bool
		wantOff    string
		wantDomain string
		wantRealm  string
	}{
		{name: "on by default", origin: "https://help.acme.com", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DISABLE_TELEMETRY=true", env: map[string]string{"DISABLE_TELEMETRY": "true"}, origin: "https://help.acme.com", wantOff: "DISABLE_TELEMETRY", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DISABLE_TELEMETRY=1", env: map[string]string{"DISABLE_TELEMETRY": "1"}, origin: "https://help.acme.com", wantOff: "DISABLE_TELEMETRY", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DISABLE_TELEMETRY=false keeps it on", env: map[string]string{"DISABLE_TELEMETRY": "false"}, origin: "https://help.acme.com", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DO_NOT_TRACK=1", env: map[string]string{"DO_NOT_TRACK": "1"}, origin: "https://help.acme.com", wantOff: "DO_NOT_TRACK", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "cloud realm", origin: "https://app.colliedesk.com", cloud: true, wantDomain: "app.colliedesk.com", wantRealm: "cloud"},
		{name: "localhost is not sent", origin: "http://localhost:8080", wantRealm: "self-hosted"},
		{name: "private address is not sent", origin: "http://10.0.0.5:8080", wantRealm: "self-hosted"},
		{name: "public address literal is not sent", origin: "http://203.0.113.7", wantRealm: "self-hosted"},
		{name: "lan name is not sent", origin: "https://desk.lan", wantRealm: "self-hosted"},
		{name: "single-label host is not sent", origin: "http://colliedesk:8080", wantRealm: "self-hosted"},
		{name: "port and case are dropped", origin: "https://Help.Acme.com:8443", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		// Any other non-empty opt-out value means off: someone who set it wants it off.
		{name: "DISABLE_TELEMETRY=y", env: map[string]string{"DISABLE_TELEMETRY": "y"}, origin: "https://help.acme.com", wantOff: "DISABLE_TELEMETRY", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DISABLE_TELEMETRY=disable", env: map[string]string{"DISABLE_TELEMETRY": "disable"}, origin: "https://help.acme.com", wantOff: "DISABLE_TELEMETRY", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DO_NOT_TRACK=2", env: map[string]string{"DO_NOT_TRACK": "2"}, origin: "https://help.acme.com", wantOff: "DO_NOT_TRACK", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DISABLE_TELEMETRY=0 keeps it on", env: map[string]string{"DISABLE_TELEMETRY": "0"}, origin: "https://help.acme.com", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "DISABLE_TELEMETRY=Off keeps it on", env: map[string]string{"DISABLE_TELEMETRY": "Off"}, origin: "https://help.acme.com", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		// Only names under an ICANN public suffix are sent.
		{name: "onion service is not sent", origin: "http://abcdefghijklmnop.onion", wantRealm: "self-hosted"},
		{name: "corp name is not sent", origin: "https://desk.acme.corp", wantRealm: "self-hosted"},
		{name: "home name is not sent", origin: "https://desk.home", wantRealm: "self-hosted"},
		{name: "test name is not sent", origin: "https://desk.test", wantRealm: "self-hosted"},
		{name: "tailnet name is not sent", origin: "https://myhost.tail1234.ts.net", wantRealm: "self-hosted"},
		{name: "address in a wildcard DNS name is not sent", origin: "http://10.0.0.5.nip.io", wantRealm: "self-hosted"},
		{name: "short IPv4 form is not sent", origin: "http://127.1:8080", wantRealm: "self-hosted"},
		{name: "hex IPv4 form is not sent", origin: "http://0x7f.0.0.1", wantRealm: "self-hosted"},
		{name: "two trailing dots do not bypass the filter", origin: "https://desk.lan..", wantRealm: "self-hosted"},
		{name: "IPv6 literal is not sent", origin: "http://[2001:db8::1]:8080", wantRealm: "self-hosted"},
		{name: "a bare public suffix is not sent", origin: "https://co.uk", wantRealm: "self-hosted"},
		{name: "credentials in the origin are never sent", origin: "https://user:secret@help.acme.com", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
		{name: "international name is sent in ASCII form", origin: "https://bücher.example.de", wantDomain: "xn--bcher-kva.example.de", wantRealm: "self-hosted"},
		{name: "trailing dot is dropped", origin: "https://help.acme.com.", wantDomain: "help.acme.com", wantRealm: "self-hosted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(key string) string { return tc.env[key] }
			config := telemetry.ConfigFromEnv(getenv, tc.origin, tc.cloud, "1.2.3")
			if tc.wantOff == "" && config.OffReason != "" {
				t.Fatalf("OffReason = %q, want on", config.OffReason)
			}
			if tc.wantOff != "" && !strings.Contains(config.OffReason, tc.wantOff) {
				t.Fatalf("OffReason = %q, want it to name %s", config.OffReason, tc.wantOff)
			}
			if config.Domain != tc.wantDomain {
				t.Fatalf("Domain = %q, want %q", config.Domain, tc.wantDomain)
			}
			if config.Realm != tc.wantRealm {
				t.Fatalf("Realm = %q, want %q", config.Realm, tc.wantRealm)
			}
			if config.Version != "1.2.3" {
				t.Fatalf("Version = %q, want 1.2.3", config.Version)
			}
		})
	}
}

func TestDevelopmentBuildSendsNothing(t *testing.T) {
	config := telemetry.ConfigFromEnv(func(string) string { return "" }, "https://help.acme.com", false, "dev")
	if !strings.Contains(config.OffReason, "development build") {
		t.Fatalf("OffReason = %q, want a development build to be off", config.OffReason)
	}
}

func TestEnabledNeedsAProjectKey(t *testing.T) {
	config := telemetry.Config{Endpoint: "https://example.test", Realm: "self-hosted"}
	if config.Enabled() {
		t.Fatal("a build without a project key must not send anything")
	}
	config.ProjectKey = "phc_test"
	if !config.Enabled() {
		t.Fatal("a key and no off reason should be enabled")
	}
	config.OffReason = "DISABLE_TELEMETRY is set"
	if config.Enabled() {
		t.Fatal("an off reason must win over the key")
	}
}

// capture records every request PostHog would receive.
type capture struct {
	mu     sync.Mutex
	bodies [][]byte
	paths  []string
}

func (c *capture) server(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.bodies = append(c.bodies, body)
		c.paths = append(c.paths, r.Method+" "+r.URL.Path)
		c.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	return server
}

type heartbeat struct {
	APIKey     string         `json:"api_key"`
	Event      string         `json:"event"`
	DistinctID string         `json:"distinct_id"`
	Timestamp  string         `json:"timestamp"`
	Properties map[string]any `json:"properties"`
}

func TestHeartbeatSendsInstanceCountsAndNoPersonalData(t *testing.T) {
	db := newDB(t)
	ctx := context.Background()
	fixture(t, db)

	recorded := &capture{}
	server := recorded.server(t)
	config := telemetry.Config{Endpoint: server.URL, ProjectKey: "phc_test", Version: "1.2.3", Realm: "self-hosted", Domain: "help.acme.com"}
	if err := telemetry.New(db, config, server.Client()).SendOnce(ctx); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}
	if len(recorded.bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(recorded.bodies))
	}
	if recorded.paths[0] != "POST /i/v0/e/" {
		t.Fatalf("request = %q, want POST /i/v0/e/", recorded.paths[0])
	}
	first := decode(t, recorded.bodies[0])
	if first.APIKey != "phc_test" || first.Event != "instance heartbeat" {
		t.Fatalf("api_key/event = %q/%q", first.APIKey, first.Event)
	}
	if !uuidPattern.MatchString(first.DistinctID) {
		t.Fatalf("distinct_id = %q, want a random install id", first.DistinctID)
	}
	if _, err := time.Parse(time.RFC3339, first.Timestamp); err != nil {
		t.Fatalf("timestamp %q: %v", first.Timestamp, err)
	}

	// Expected values come from the fixture: two workspaces; three agents seen in the last 30 days
	// (one only 40 days ago is not counted); two replies in the last 30 days (a note, a reply from
	// 40 days ago and a reply imported from Freshdesk are not counted); an email channel in one
	// workspace; a web form row that is switched off; one Freshdesk import.
	want := map[string]any{
		"version":           "1.2.3",
		"realm":             "self-hosted",
		"domain":            "help.acme.com",
		"workspaces":        float64(2),
		"agents_active_30d": float64(3),
		"replies_30d":       float64(2),
		"email_channel":     true,
		"web_form":          false,
		"freshdesk_import":  true,
	}
	for key, value := range want {
		if first.Properties[key] != value {
			t.Errorf("properties[%q] = %#v, want %#v", key, first.Properties[key], value)
		}
	}
	for _, key := range []string{"os", "arch"} {
		if first.Properties[key] == "" || first.Properties[key] == nil {
			t.Errorf("properties[%q] missing", key)
		}
	}

	// The fields are exactly the ones docs/user/telemetry.md lists; a new one needs the docs first.
	if got, want := keys(first.Properties), "$process_person_profile,agents_active_30d,arch,domain,email_channel,freshdesk_import,os,realm,replies_30d,version,web_form,workspaces"; got != want {
		t.Errorf("property keys = %s, want %s", got, want)
	}
	// An install is not a person: the report must not create one next to the people who use the
	// website and the cloud app in the same PostHog project.
	if first.Properties["$process_person_profile"] != false {
		t.Errorf("$process_person_profile = %#v, want false", first.Properties["$process_person_profile"])
	}

	// Nothing that names a person, a customer or what they wrote leaves the instance.
	raw := string(recorded.bodies[0])
	for _, secret := range []string{"owner-a@example.com", "owner-b@example.com", "helper-a@example.com", "buyer@example.org",
		"Where is my order", "Refund please", "Internal note", "Acme Support", "Beta Help", "support@beta.example"} {
		if strings.Contains(raw, secret) {
			t.Errorf("report contains %q: %s", secret, raw)
		}
	}
}

func TestOneReportPerDayAndTheInstallIDStays(t *testing.T) {
	db := newDB(t)
	ctx := context.Background()
	fixture(t, db)
	recorded := &capture{}
	server := recorded.server(t)
	config := telemetry.Config{Endpoint: server.URL, ProjectKey: "phc_test", Version: "1.2.3", Realm: "self-hosted"}

	if err := telemetry.New(db, config, server.Client()).SendOnce(ctx); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}
	// The same server again, and a second server on the same database (a restart, a crash loop or
	// another replica), stay quiet until a day has passed.
	for range 2 {
		if err := telemetry.New(db, config, server.Client()).SendOnce(ctx); err != nil {
			t.Fatalf("repeat SendOnce: %v", err)
		}
	}
	if len(recorded.bodies) != 1 {
		t.Fatalf("requests = %d, want 1 within a day", len(recorded.bodies))
	}

	execSQL(t, db, `UPDATE instance SET last_reported_at = now() - interval '24 hours'`)
	execSQL(t, db, `UPDATE channels SET enabled = true, disabled_at = NULL WHERE type = 'web_form'`)
	if err := telemetry.New(db, config, server.Client()).SendOnce(ctx); err != nil {
		t.Fatalf("next-day SendOnce: %v", err)
	}
	if len(recorded.bodies) != 2 {
		t.Fatalf("requests = %d, want 2 after a day", len(recorded.bodies))
	}
	first, second := decode(t, recorded.bodies[0]), decode(t, recorded.bodies[1])
	if second.DistinctID != first.DistinctID {
		t.Fatalf("install id changed between reports: %q then %q", first.DistinctID, second.DistinctID)
	}
	if second.Properties["web_form"] != true {
		t.Fatalf("web_form = %#v after switching a form on, want true", second.Properties["web_form"])
	}
}

func TestMissingInstanceRowIsRecreated(t *testing.T) {
	db := newDB(t)
	execSQL(t, db, `DELETE FROM instance`)
	recorded := &capture{}
	server := recorded.server(t)
	config := telemetry.Config{Endpoint: server.URL, ProjectKey: "phc_test", Version: "1.2.3", Realm: "self-hosted"}
	if err := telemetry.New(db, config, server.Client()).SendOnce(context.Background()); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}
	if len(recorded.bodies) != 1 || !uuidPattern.MatchString(decode(t, recorded.bodies[0]).DistinctID) {
		t.Fatalf("want one report with a new install id, got %d requests", len(recorded.bodies))
	}
}

func TestRunSaysWhyTheReportIsOff(t *testing.T) {
	var logs bytes.Buffer
	done := make(chan struct{})
	go func() {
		telemetry.New(nil, telemetry.Config{OffReason: "DISABLE_TELEMETRY is set"}, nil).Run(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run kept running while the report is off")
	}
	if !strings.Contains(logs.String(), "usage report is off") || !strings.Contains(logs.String(), "DISABLE_TELEMETRY is set") {
		t.Fatalf("log = %q, want the off line with its reason", logs.String())
	}
}

func TestRunStopsWhenTheServerStops(t *testing.T) {
	var logs bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	config := telemetry.Config{Endpoint: "http://127.0.0.1:1", ProjectKey: "phc_test", Version: "1.2.3"}
	go func() {
		telemetry.New(nil, config, nil).Run(ctx, slog.New(slog.NewTextHandler(&logs, nil)))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop when its context ended")
	}
	if !strings.Contains(logs.String(), "usage report is on") || !strings.Contains(logs.String(), "DISABLE_TELEMETRY=true") {
		t.Fatalf("log = %q, want the on line that says how to turn it off", logs.String())
	}
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func decode(t *testing.T, body []byte) heartbeat {
	t.Helper()
	var event heartbeat
	if err := json.Unmarshal(body, &event); err != nil {
		t.Fatal(err)
	}
	return event
}

func keys(m map[string]any) string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, ",")
}

func TestDisabledReporterSendsNothing(t *testing.T) {
	db := newDB(t)
	recorded := &capture{}
	server := recorded.server(t)
	config := telemetry.Config{Endpoint: server.URL, ProjectKey: "phc_test", OffReason: "DISABLE_TELEMETRY is set"}
	if err := telemetry.New(db, config, server.Client()).SendOnce(context.Background()); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}
	if len(recorded.bodies) != 0 {
		t.Fatalf("requests = %d, want none", len(recorded.bodies))
	}
}

func TestRejectedReportIsAnError(t *testing.T) {
	db := newDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	config := telemetry.Config{Endpoint: server.URL, ProjectKey: "phc_test"}
	err := telemetry.New(db, config, server.Client()).SendOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("SendOnce error = %v, want one naming status 401", err)
	}
}

func newDB(t *testing.T) *database.DB {
	t.Helper()
	pool := databasetest.Pool(t)
	return database.New(pool)
}

// fixture builds two workspaces with agents, sessions, replies, a note, an email channel and an
// import ledger row, with some activity older than 30 days.
func fixture(t *testing.T, db *database.DB) (acme, beta string) {
	t.Helper()
	ctx := context.Background()
	service := auth.NewWithDB(db, "https://help.acme.com")
	a, _, err := service.CreateWorkspace(ctx, "Acme Support", "owner-a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := service.CreateWorkspace(ctx, "Beta Help", "owner-b@example.com")
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) { t.Helper(); execSQL(t, db, sql, args...) }
	exec(`INSERT INTO agents(workspace_id,email,role) VALUES($1,'helper-a@example.com','agent')`, a.ID)
	exec(`INSERT INTO agents(workspace_id,email,role) VALUES($1,'idle-b@example.com','agent')`, b.ID)
	session := func(workspaceID, email, seen string) {
		exec(`INSERT INTO sessions(workspace_id,agent_id,token_hash,role_ceiling,label,last_seen_at,expires_at)
			SELECT workspace_id,id,convert_to(gen_random_uuid()::text,'UTF8'),role,'test',now()-$3::interval,now()+interval '30 days'
			FROM agents WHERE workspace_id=$1 AND email=$2`, workspaceID, email, seen)
	}
	session(a.ID, "owner-a@example.com", "1 day")
	session(a.ID, "owner-a@example.com", "2 hours") // a second session of the same agent counts once
	session(a.ID, "helper-a@example.com", "3 days")
	session(b.ID, "owner-b@example.com", "29 days")
	session(b.ID, "idle-b@example.com", "40 days")

	exec(`INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Buyer','buyer@example.org')`, a.ID)
	exec(`INSERT INTO conversations(workspace_id,contact_id,subject)
		SELECT workspace_id,id,'Where is my order' FROM contacts WHERE workspace_id=$1`, a.ID)
	message := func(kind, body, age string) {
		exec(`INSERT INTO messages(workspace_id,conversation_id,author_agent_id,kind,body,created_at)
			SELECT c.workspace_id,c.id,a.id,$2,$3,now()-$4::interval
			FROM conversations c JOIN agents a ON a.workspace_id=c.workspace_id AND a.email='owner-a@example.com'
			WHERE c.workspace_id=$1`, a.ID, kind, body, age)
	}
	message("outgoing", "Refund please", "1 hour")
	message("outgoing", "Refund please", "10 days")
	message("note", "Internal note", "1 hour")
	message("outgoing", "Refund please", "40 days")
	message("incoming", "Refund please", "1 hour")
	// A reply imported from Freshdesk keeps its original recent timestamp; it was not sent here.
	exec(`UPDATE messages SET origin = '{"system":"freshdesk"}'::jsonb WHERE id = (
		SELECT id FROM messages WHERE kind = 'outgoing' AND created_at >= now() - interval '2 hours')`)
	message("outgoing", "Refund please", "30 minutes")

	// Agent tokens are sessions with a scope. Acme has one in use, one revoked and one expired; the
	// reply sent 30 minutes ago was written with the one in use. Beta's only token is revoked and
	// was used an hour ago by an agent whose last sign-in was 29 days ago: a token's use is not a sign-in.
	token := func(workspaceID, email, scope, revokedAt, expiresIn string) {
		exec(`INSERT INTO sessions(workspace_id,agent_id,token_hash,role_ceiling,label,scope,last_seen_at,expires_at,revoked_at)
			SELECT workspace_id,id,convert_to(gen_random_uuid()::text,'UTF8'),'agent','token',$3,now()-interval '1 hour',now()+$5::interval,
				CASE WHEN $4 = '' THEN NULL ELSE now() END
			FROM agents WHERE workspace_id=$1 AND email=$2`, workspaceID, email, scope, revokedAt, expiresIn)
	}
	token(a.ID, "owner-a@example.com", "send", "", "30 days")
	token(a.ID, "owner-a@example.com", "read", "revoked", "30 days")
	token(a.ID, "owner-a@example.com", "read", "", "-1 day")
	token(b.ID, "owner-b@example.com", "read", "revoked", "30 days")
	exec(`UPDATE messages SET agent_token_id = (SELECT id FROM sessions WHERE workspace_id=$1 AND scope='send')
		WHERE workspace_id=$1 AND created_at >= now() - interval '31 minutes' AND kind='outgoing'`, a.ID)
	exec(`UPDATE agents SET deactivated_at = now() WHERE workspace_id=$1 AND email='idle-b@example.com'`, b.ID)

	// Acme is 10 days old and still in its trial; Beta is 45 days old and pays for Team.
	exec(`UPDATE workspaces SET created_at = now() - interval '10 days', trial_ends_at = now() + interval '5 days 12 hours' WHERE id=$1`, a.ID)
	exec(`UPDATE workspaces SET created_at = now() - interval '45 days', trial_ends_at = now() - interval '31 days' WHERE id=$1`, b.ID)
	exec(`INSERT INTO workspace_billing(workspace_id,plan,polar_subscription_id,polar_customer_id,status,current_period_end,source_modified_at)
		VALUES($1,'team','sub_beta','cus_beta','active',now() + interval '20 days',now())`, b.ID)

	exec(`WITH c AS (INSERT INTO channels(workspace_id,type,name,is_default) VALUES($1,'email','Email',true) RETURNING id),
		d AS (INSERT INTO email_domains(workspace_id,domain,verification_token) VALUES($1,'beta.example','token') RETURNING 1)
		INSERT INTO email_channels(workspace_id,channel_id,support_address,sender_name,hosted_local) SELECT $1,c.id,'support@beta.example','Beta','support' FROM c,d`, b.ID)
	exec(`WITH c AS (INSERT INTO channels(workspace_id,type,name,is_default,enabled,disabled_at) VALUES($1,'web_form','Web form',true,false,now()) RETURNING id)
		INSERT INTO web_form_channels(workspace_id,channel_id,legacy_slug) SELECT $1,id,true FROM c`, a.ID)
	exec(`INSERT INTO import_items(workspace_id,source,entity,source_id,status) VALUES($1,'freshdesk:account:42','ticket','1','done')`, a.ID)
	// Acme's first import report was ready 1 hour 30 minutes 20 seconds after sign-up; a later import
	// does not move it. A preview, a failed import, an import still running, a report being retried
	// (retry_wait) and an undo ended earlier, but none is an import report ready. Beta's came 2 days 5 seconds after
	// its sign-up, the end of the full pass of an import kept in sync: each workspace counts from its own.
	job := func(workspaceID, kind, state, status, finished string) {
		exec(`INSERT INTO import_jobs(workspace_id,kind,source,domain,state,phase,status,undo_of,finished_at)
			SELECT w.id,$2::text,'freshdesk','acme.freshdesk.com',$3::text,CASE $2::text WHEN 'undo' THEN 'undo' ELSE 'full' END,NULLIF($4,''),
				CASE $2::text WHEN 'undo' THEN (SELECT id FROM import_jobs WHERE workspace_id=w.id AND kind='import' AND state='finished' ORDER BY finished_at LIMIT 1) END,
				w.created_at+NULLIF($5,'')::interval
			FROM workspaces w WHERE w.id=$1`, workspaceID, kind, state, status, finished)
	}
	job(a.ID, "import", "previewed", "", "")
	job(a.ID, "import", "failed", "", "10 minutes")
	job(a.ID, "import", "retry_wait", "", "")
	job(a.ID, "import", "finished", "UNVERIFIED", "1 hour 30 minutes 20 seconds")
	job(a.ID, "import", "finished", "OK", "3 hours")
	job(a.ID, "undo", "finished", "", "5 minutes")
	// Beta's import is kept in sync with Freshdesk (#98): still syncing, its report was ready when its full pass ended.
	exec(`INSERT INTO import_jobs(workspace_id,kind,source,domain,state,phase,status,options,full_pass_finished_at)
		SELECT w.id,'import','freshdesk','beta.freshdesk.com','syncing','sync','FAILED','{"keep_in_sync":true}',w.created_at+interval '2 days 5 seconds'
		FROM workspaces w WHERE w.id=$1`, b.ID)
	// Acme's first backtest report: a run that ended for too few replies 2 hours after sign-up; a failed
	// run before it and a stopped one are no report. Beta only stopped one: no time yet.
	backtest := func(workspaceID, state, finished string) {
		exec(`INSERT INTO ai_backtest_runs(workspace_id,state,error_code,trigger,knowledge,requested_size,sample_size,considered,eligible,
				draft_source,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at,finished_at)
			SELECT w.id,$2::text,CASE $2::text WHEN 'finished' THEN NULL ELSE $2::text END,'manual','as_of_reply',200,0,0,0,'server','AI','m','low',
				'server','AI','m','grade-1',w.created_at,w.created_at+$3::interval FROM workspaces w WHERE w.id=$1`, workspaceID, state, finished)
	}
	backtest(a.ID, "failed", "1 hour")
	backtest(a.ID, "not_enough_replies", "2 hours")
	backtest(a.ID, "finished", "3 hours")
	backtest(b.ID, "cancelled", "1 hour")
	// Auto-answer after Acme's newest import that was not undone (3 hours after sign-up): on its day 2 two
	// customer emails, one AI answered and the customer said it helped, one a person sent; on its day 6 one
	// a person edited. So AI resolved 1 of 2 in the first 3 days, 1 of 3 in the first 7 (#281 Q13).
	draft := func(after, outcome string, resolved bool) {
		exec(`WITH c AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Ann','ann-'||gen_random_uuid()||'@example.com') RETURNING id),
			v AS (INSERT INTO conversations(workspace_id,contact_id,subject,status,created_at)
				SELECT $1,c.id,'Printer','resolved',w.created_at+interval '3 hours' FROM c, workspaces w WHERE w.id=$1 RETURNING id),
			d AS (INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,created_at,ready_at,reply_needed,auto_send_candidate,would_auto_send,
					auto_send_at,outcome,similarity,decided_at,auto_check_wanted)
				SELECT $1,v.id,'ready',true,'x',w.created_at+interval '3 hours'+$2::interval,w.created_at+interval '3 hours'+$2::interval,true,true,true,
					CASE WHEN $3='auto_sent' THEN w.created_at+interval '3 hours'+$2::interval END,$3,
					CASE WHEN $3 IN ('sent_unchanged','sent_edited') THEN 1 END,w.created_at+interval '3 hours'+$2::interval+interval '5 minutes',
					CASE WHEN $3='auto_sent' THEN true END
				FROM v, workspaces w WHERE w.id=$1 RETURNING id)
			INSERT INTO ai_auto_answer_resolutions(workspace_id,draft_id,kind,confirmed_at) SELECT $1,id,'helped',now() FROM d WHERE $4`, a.ID, after, outcome, resolved)
	}
	draft("1 day", "auto_sent", true)
	draft("1 day 2 hours", "sent_unchanged", false)
	draft("5 days", "sent_edited", false)
	return a.ID, b.ID
}

func execSQL(t *testing.T, db *database.DB, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

type batch struct {
	APIKey string      `json:"api_key"`
	Batch  []heartbeat `json:"batch"`
}

// bodyAt returns the body of the only request made to path.
func (c *capture) bodyAt(t *testing.T, path string) []byte {
	t.Helper()
	var found [][]byte
	for i, p := range c.paths {
		if p == path {
			found = append(found, c.bodies[i])
		}
	}
	if len(found) != 1 {
		t.Fatalf("requests to %s = %d, want 1 (all: %v)", path, len(found), c.paths)
	}
	return found[0]
}

func TestCloudSendsOneSnapshotPerWorkspace(t *testing.T) {
	db := newDB(t)
	acme, beta := fixture(t, db)
	execSQL(t, db, `UPDATE channels SET enabled = true, disabled_at = NULL WHERE type = 'web_form' AND workspace_id = $1`, acme)
	// Gamma signed up and has imported nothing yet.
	gamma, _, err := auth.NewWithDB(db, "https://help.acme.com").CreateWorkspace(context.Background(), "Gamma Desk", "owner-g@example.com")
	if err != nil {
		t.Fatal(err)
	}
	recorded := &capture{}
	server := recorded.server(t)

	if err := cloudReporter(db, server).SendOnce(context.Background()); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}
	if len(recorded.bodies) != 2 {
		t.Fatalf("requests = %v, want the heartbeat and one batch", recorded.paths)
	}
	if heart := decode(t, recorded.bodyAt(t, "POST /i/v0/e/")); heart.Event != "instance heartbeat" {
		t.Fatalf("capture event = %q, want the unchanged instance heartbeat", heart.Event)
	}
	var sent batch
	if err := json.Unmarshal(recorded.bodyAt(t, "POST /batch/"), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.APIKey != "phc_test" || len(sent.Batch) != 3 {
		t.Fatalf("batch = key %q with %d events, want phc_test with 3", sent.APIKey, len(sent.Batch))
	}
	byWorkspace := map[string]heartbeat{}
	for _, event := range sent.Batch {
		if event.Event != "workspace_snapshot" {
			t.Errorf("event = %q, want workspace_snapshot", event.Event)
		}
		if _, err := time.Parse(time.RFC3339, event.Timestamp); err != nil {
			t.Errorf("timestamp %q: %v", event.Timestamp, err)
		}
		byWorkspace[event.DistinctID] = event
	}

	// Expected values are worked out by hand from fixture(). Acme: trial ending in 5.5 days, 10 days
	// old; owner and helper signed in within 7 days; replies sent here: 30 minutes ago (written by
	// an AI agent token) and 10 days ago (the 1-hour-old one was imported, the 40-day-old one is
	// too old); one open conversation made today; the web form switched on above; one token in use
	// (one revoked, one expired); a Freshdesk import. Beta: Team plan, 45 days old; one agent left
	// (the other is deactivated); the last sign-in 29 days ago; the revoked token used an hour ago
	// does not count as a sign-in; an email channel that has received nothing yet. Only Acme had a
	// customer write in (1 hour ago); nobody connected a mailbox.
	want := map[string]map[string]any{
		acme: {
			"plan": "trial", "trial_days_left": float64(6), "days_since_created": float64(10),
			"agents_total": float64(2), "agents_active_7d": float64(2), "agents_active_30d": float64(2),
			"replies_7d": float64(1), "replies_30d": float64(2), "ai_agent_replies_7d": float64(1),
			"conversations_open": float64(1), "conversations_created_7d": float64(1),
			"email_channel": false, "web_form": true, "tokens_active": float64(1), "freshdesk_import": true,
			"email_state": "none", "inbound_messages_7d": float64(1), "mailbox_connected": false,
			"help_chat": false, "chat_answers_month": float64(0), "chat_handoffs_month": float64(0),
			"time_to_first_result_seconds": float64(5420),
			"time_to_backtest_seconds":     float64(7200),
			"workspace_name":               "Acme Support", "workspace_slug": "acme-support",
			"auto_answer_coverage_day3": 0.5, "auto_answer_coverage_day7": 0.333,
		},
		beta: {
			"plan": "team", "trial_days_left": nil, "days_since_created": float64(45),
			"agents_total": float64(1), "agents_active_7d": float64(0), "agents_active_30d": float64(1),
			"replies_7d": float64(0), "replies_30d": float64(0), "ai_agent_replies_7d": float64(0),
			"conversations_open": float64(0), "conversations_created_7d": float64(0),
			"email_channel": true, "web_form": false, "tokens_active": float64(0), "freshdesk_import": false,
			"email_state": "waiting", "inbound_messages_7d": float64(0), "mailbox_connected": false,
			"time_to_first_result_seconds": float64(172805),
			"time_to_backtest_seconds":     nil,
			"workspace_name":               "Beta Help", "workspace_slug": "beta-help",
			"auto_answer_coverage_day3": nil, "auto_answer_coverage_day7": nil,
		},
		gamma.ID: {"freshdesk_import": false, "time_to_first_result_seconds": nil, "workspace_name": "Gamma Desk",
			"email_state": "none", "inbound_messages_7d": float64(0), "mailbox_connected": false},
	}
	for id, fields := range want {
		event, ok := byWorkspace[id]
		if !ok {
			t.Fatalf("no snapshot for workspace %s", id)
		}
		for key, value := range fields {
			if got, present := event.Properties[key]; !present || got != value {
				t.Errorf("workspace %s properties[%q] = %#v (present %v), want %#v", id, key, got, present, value)
			}
		}
		if event.Properties["realm"] != "cloud" || event.Properties["version"] != "0.1.0" || event.Properties["$process_person_profile"] != false {
			t.Errorf("workspace %s realm/version/$process_person_profile = %#v/%#v/%#v", id, event.Properties["realm"], event.Properties["version"], event.Properties["$process_person_profile"])
		}
		// The fields are exactly the ones docs/user/telemetry.md lists; a new one needs the docs first.
		const listed = "$process_person_profile,agents_active_30d,agents_active_7d,agents_total,ai_agent_replies_7d,auto_answer_coverage_day3,auto_answer_coverage_day7,chat_answers_month,chat_handoffs_month,conversations_created_7d,conversations_open,days_since_created,email_channel,email_state,freshdesk_import,help_chat,inbound_messages_7d,mailbox_connected,plan,realm,replies_30d,replies_7d,time_to_backtest_seconds,time_to_first_result_seconds,tokens_active,trial_days_left,version,web_form,workspace_name,workspace_slug"
		if got := keys(event.Properties); got != listed {
			t.Errorf("workspace %s property keys = %s, want %s", id, got, listed)
		}
	}

	// The workspace name and slug are sent (they say which customer it is); addresses, what anyone
	// wrote and billing ids never are.
	raw := string(recorded.bodyAt(t, "POST /batch/"))
	for _, secret := range []string{"owner-a@example.com", "owner-b@example.com", "helper-a@example.com", "idle-b@example.com", "buyer@example.org",
		"Where is my order", "Refund please", "Internal note", "support@beta.example", "sub_beta", "cus_beta"} {
		if strings.Contains(raw, secret) {
			t.Errorf("snapshot contains %q: %s", secret, raw)
		}
	}
}

func TestSelfHostedSendsNoSnapshot(t *testing.T) {
	db := newDB(t)
	fixture(t, db)
	recorded := &capture{}
	server := recorded.server(t)
	config := cloudConfig(server.URL)
	config.Realm = "self-hosted"
	if err := telemetry.New(db, config, server.Client()).SendOnce(context.Background()); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}
	if len(recorded.paths) != 1 || recorded.paths[0] != "POST /i/v0/e/" {
		t.Fatalf("requests = %v, want only the instance heartbeat", recorded.paths)
	}
}

func TestSnapshotsAreSentOncePerDay(t *testing.T) {
	db := newDB(t)
	fixture(t, db)
	recorded := &capture{}
	server := recorded.server(t)
	for range 3 {
		if err := cloudReporter(db, server).SendOnce(context.Background()); err != nil {
			t.Fatalf("SendOnce: %v", err)
		}
	}
	if len(recorded.bodies) != 2 {
		t.Fatalf("requests = %v, want one heartbeat and one batch within a day", recorded.paths)
	}
	execSQL(t, db, `UPDATE instance SET last_reported_at = now() - interval '24 hours'`)
	if err := cloudReporter(db, server).SendOnce(context.Background()); err != nil {
		t.Fatalf("next-day SendOnce: %v", err)
	}
	if len(recorded.bodies) != 4 {
		t.Fatalf("requests = %v, want a second heartbeat and batch after a day", recorded.paths)
	}
}

func TestFailedHeartbeatDoesNotSkipSnapshots(t *testing.T) {
	db := newDB(t)
	fixture(t, db)
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/i/v0/e/" {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)
	err := cloudReporter(db, server).SendOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("SendOnce error = %v, want one naming status 500", err)
	}
	if !slices.Contains(paths, "/batch/") {
		t.Fatalf("requests = %v, want the snapshots sent although the heartbeat failed", paths)
	}
}
