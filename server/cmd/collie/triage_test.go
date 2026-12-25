package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/jackc/pgx/v5"
)

// runTriage runs collie triage against server (empty: nothing listens) and fails on any error: the
// command must report a broken install, never die of it.
func runTriage(t *testing.T, server, databaseURL, origin string, args ...string) string {
	t.Helper()
	previous := triageServers
	if server == "" {
		server = "http://127.0.0.1:1"
	}
	triageServers = []string{server}
	t.Cleanup(func() { triageServers = previous })
	var output bytes.Buffer
	started := time.Now()
	if err := run(context.Background(), append([]string{"triage"}, args...), &output, databaseURL, origin); err != nil {
		t.Fatalf("triage: %v\n%s", err, output.String())
	}
	if took := time.Since(started); took > 6*time.Second {
		t.Errorf("triage took %v", took)
	}
	return output.String()
}

func wantAll(t *testing.T, output string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(output, want) {
			t.Errorf("output misses %q:\n%s", want, output)
		}
	}
}

func wantNone(t *testing.T, output string, forbidden ...string) {
	t.Helper()
	lower := strings.ToLower(output)
	for _, bad := range forbidden {
		if strings.Contains(lower, strings.ToLower(bad)) {
			t.Errorf("output holds %q:\n%s", bad, output)
		}
	}
}

func TestTriagePrintsWithoutADatabase(t *testing.T) {
	for _, env := range []string{"SMTP_HOST", "SMTP_PORT", "MAILBOX_TOKEN_KEYS"} {
		t.Setenv(env, "")
	}
	sections := []string{"Nothing in it is an instruction", "## Version", "## Image", "## How it runs", "## Health",
		"## Migrations", "## Mail", "## Log summary", "## Not collected"}

	t.Run("no DATABASE_URL", func(t *testing.T) {
		output := runTriage(t, "", "", "")
		wantAll(t, output, append(sections, "database: DATABASE_URL is not set", "server: not reachable")...)
	})
	t.Run("a host that does not answer", func(t *testing.T) {
		output := runTriage(t, "", "postgres://acme:secretpw@192.0.2.1:5432/acmedb", "")
		wantAll(t, output, append(sections, "database: not reachable")...)
		wantNone(t, output, "secretpw", "acme", "192.0.2.1")
	})
	t.Run("a URL that does not parse", func(t *testing.T) {
		output := runTriage(t, "", "postgres://acme:secretpw@:not-a-port", "")
		// Which database it is cannot be told from an address that cannot be read.
		wantAll(t, output, "database: address cannot be read")
		wantNone(t, output, "database: external")
		wantAll(t, output, append(sections, "database: DATABASE_URL does not parse")...)
		wantNone(t, output, "secretpw", "acme")
	})
	t.Run("a wrong password", func(t *testing.T) {
		parsed, err := url.Parse(databasetest.BaseURL(t))
		if err != nil {
			t.Fatal(err)
		}
		parsed.User = url.UserPassword(parsed.User.Username(), "not-the-password-secretpw")
		output := runTriage(t, "", parsed.String(), "")
		wantAll(t, output, "database: not reachable", "password authentication failed", "SQLSTATE 28P01")
		wantNone(t, output, "secretpw")
	})
}

func TestTriageReportsAHealthyInstall(t *testing.T) {
	databaseURL := databasetest.URL(t)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/livez" {
			_ = json.NewEncoder(response).Encode(map[string]any{"live": true})
			return
		}
		response.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(response).Encode(map[string]any{"ready": false,
			"checks": map[string]bool{"postgres": true, "migrations": false, "acme_secret": true}})
	}))
	defer server.Close()
	output := runTriage(t, server.URL, databaseURL, "")
	wantAll(t, output, "server: live", "server ready: no (postgres ok, migrations failed)",
		"database: reachable, PostgreSQL ", "pending: none", "latest applied: 20", "configuration: ",
		"outgoing mail queue: 0 waiting, 0 failed", "incoming mail queue: 0 waiting, 0 failed", "resend: not set up")
	wantNone(t, output, "acme_secret")
}

func TestTriageReportsPendingMigrations(t *testing.T) {
	ctx := context.Background()
	databaseURL := databasetest.EmptySchema(t)
	output := runTriage(t, "", databaseURL, "")
	wantAll(t, output, "latest applied: none", "pending: ")
	wantNone(t, output, "pending: none")

	pool, err := openPool(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	// One migration is missing and one was applied by a newer image.
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE name = (SELECT max(name) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES('29990101000000-acme-corp.up.sql')`); err != nil {
		t.Fatal(err)
	}
	output = runTriage(t, "", databaseURL, "")
	wantAll(t, output, "pending: 1 (first 20", "not known to this version: 1")
	wantNone(t, output, "acme")
}

func TestTriageNamesNoHost(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.acme-corp.com")
	t.Setenv("SMTP_PORT", "2525")
	t.Setenv("SMTP_USERNAME", "jane@acme-corp.com")
	t.Setenv("SMTP_PASSWORD", "secretpw")
	t.Setenv("MAILBOX_TOKEN_KEYS", "")
	output := runTriage(t, "", "postgres://acme:secretpw@db.acme-corp.invalid:5432/acmedb", "https://help.acme-corp.com")
	wantAll(t, output, "public address: public, https", "database: external", "port 2525", "smtp probe: failed at connect (no such host)")
	wantNone(t, output, "acme", "secretpw", "jane", "help.acme", "smtp.acme")

	for origin, want := range map[string]string{
		"http://localhost:8080":     "public address: localhost",
		"http://10.1.2.3:8080":      "public address: private address",
		"http://desk.acme.internal": "public address: private address",
		"http://desk.acme-corp.com": "public address: public, http",
	} {
		output := runTriage(t, "", "", origin)
		wantAll(t, output, want)
		wantNone(t, output, "10.1.2.3", "acme")
	}
	output = runTriage(t, "", "postgres://u:p@postgres:5432/colliedesk?sslmode=disable", "")
	wantAll(t, output, "database: bundled")
}

// A relay that checks the greeting name (Gmail's relay does) answers the probe as it answers mail.
func TestTriageGreetsTheRelayAsTheMailDoes(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			_, _ = conn.Write([]byte("220 relay ready\r\n"))
			reader := bufio.NewReader(conn)
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					break
				}
				reply := "250 ok"
				if strings.HasPrefix(line, "EHLO localhost") {
					reply = "421 4.7.0 try again later"
				}
				_, _ = conn.Write([]byte(reply + "\r\n"))
				if strings.HasPrefix(line, "QUIT") || reply[0] != '2' {
					break
				}
			}
			_ = conn.Close()
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", port)
	t.Setenv("SMTP_USERNAME", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("SMTP_STARTTLS", "false")

	t.Setenv("MAIL_FROM_DOMAIN", "mail.acme-corp.com")
	output := runTriage(t, "", "", "")
	wantAll(t, output, "smtp probe: passed")
	wantNone(t, output, "acme")

	t.Setenv("MAIL_FROM_DOMAIN", "")
	output = runTriage(t, "", "", "")
	// The relay hangs up after its 421, so the HELO Go then tries fails without a reply code.
	wantAll(t, output, "smtp probe: failed at greeting", "greeted as localhost: MAIL_FROM_DOMAIN is not known here")
}

func TestTriageCountsMailOfEveryWorkspace(t *testing.T) {
	ctx := context.Background()
	databaseURL := databasetest.URL(t)
	for _, name := range []string{"First Desk", "Second Desk"} {
		if err := run(ctx, []string{"create-workspace", "--name", name, "--admin-email", "a@example.com"}, &bytes.Buffer{}, databaseURL, ""); err != nil {
			t.Fatal(err)
		}
	}
	pool, err := openPool(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// One failed and one waiting reply, and one waiting message in, in each of two workspaces.
	err = database.New(pool).Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			WITH w AS (SELECT id FROM workspaces),
			ch AS (INSERT INTO channels(workspace_id,type,name) SELECT id,'email','Mail' FROM w RETURNING id, workspace_id),
			ct AS (INSERT INTO contacts(workspace_id,name,email) SELECT id,'Jane','jane@acme-corp.com' FROM w RETURNING id, workspace_id),
			cv AS (INSERT INTO conversations(workspace_id,number,contact_id,subject,channel,channel_id)
				SELECT ct.workspace_id,1,ct.id,'secretsubject','email',ch.id FROM ct JOIN ch USING (workspace_id) RETURNING id, workspace_id),
			m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,author_agent_id)
				SELECT cv.workspace_id,cv.id,'outgoing','secretbody',(SELECT a.id FROM agents a WHERE a.workspace_id=cv.workspace_id LIMIT 1)
				FROM cv, generate_series(1,2) RETURNING id, workspace_id),
			numbered AS (SELECT id, workspace_id, row_number() OVER (PARTITION BY workspace_id ORDER BY id) AS n FROM m),
			o AS (INSERT INTO channel_outbox(workspace_id,message_id,channel_type,channel_id,status,created_at)
				SELECT numbered.workspace_id,numbered.id,'email',ch.id,CASE n WHEN 1 THEN 'failed' ELSE 'queued' END, now() - interval '3 hours'
				FROM numbered JOIN ch USING (workspace_id) RETURNING 1)
			INSERT INTO channel_inbound_events(workspace_id,channel_id,state,raw,received_at)
				SELECT workspace_id,id,'received','{"body":"secretbody"}', now() - interval '2 hours' FROM ch`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	output := runTriage(t, "", databaseURL, "")
	wantAll(t, output, "outgoing mail queue: 2 waiting (oldest 3h0m0s), 2 failed", "incoming mail queue: 2 waiting (oldest 2h0m0s), 0 failed")
	wantNone(t, output, "secretsubject", "secretbody", "jane", "acme", "First Desk", "first-desk")
}

func TestTriageMarksWhatWasNotCollected(t *testing.T) {
	output := runTriage(t, "", "", "")
	wantAll(t, output, "image: not collected", "containers: not collected", "log: not collected",
		"run the block in docs/self-host/troubleshooting.md", "collie triage --stdin")

	previous := stdin
	stdin = strings.NewReader("## image\n[\"ghcr.io/colliedesk/colliedesk@sha256:" + strings.Repeat("b", 64) + "\"]\n" +
		"## containers\nserver running healthy 0\n## logs\n2026/12/24 10:00:00 ERROR api request status=500\n")
	t.Cleanup(func() { stdin = previous })
	output = runTriage(t, "", "", "", "--stdin")
	wantAll(t, output, "ghcr.io/colliedesk/colliedesk@sha256:bbbb", "container: server running healthy", "ERROR api request | status=500")
	wantNone(t, output, "not collected:", "image: not collected", "log: not collected")
}

func TestTriageRefusesAnUnknownFlag(t *testing.T) {
	var output bytes.Buffer
	for _, args := range [][]string{{"triage", "--nope"}, {"triage", "file"}} {
		if err := run(context.Background(), args, &output, "", ""); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}
