package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/health"
	"github.com/colliedesk/colliedesk/server/internal/serverconfig"
	"github.com/colliedesk/colliedesk/server/internal/triage"
)

// triageTimeout bounds each probe, and triageTotal the whole command (docs/internals/performance.md).
const (
	triageTimeout = 3 * time.Second
	triageTotal   = 5 * time.Second
)

// triageServers are where the running server answers: in its own container, or from a second
// container on the compose network (docker compose run). Tests replace them.
var triageServers = []string{"http://127.0.0.1:8080", "http://server:8080"}

// triageCommand writes the context file a coding agent reads to investigate this install. It never
// stops over what it is diagnosing: every probe that fails is a line of the report, and the output
// goes on a public issue, so it holds no host, address, name or text the install wrote
// (package triage). It fails only for a wrong flag or an output it cannot write.
func triageCommand(ctx context.Context, args []string, output io.Writer, databaseURL, origin string) error {
	flags := flag.NewFlagSet("triage", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	piped := flags.Bool("stdin", false, "read the image, containers and server log the host pipes in")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: collie triage [--stdin]")
	}
	report := triage.Report{Version: version}
	if *piped {
		report.Input = triage.Parse(stdin)
	}
	ctx, cancel := context.WithTimeout(ctx, triageTotal)
	defer cancel()

	var (
		server []string
		data   triageDatabase
		wg     sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		server = triageServer(ctx)
	}()
	go func() {
		defer wg.Done()
		data = triageData(ctx, databaseURL)
	}()
	wg.Wait()

	report.Runs = []string{
		"public address: " + addressKind(origin),
		"database: " + databaseKind(databaseURL),
		"platform: " + runtime.GOOS + "/" + runtime.GOARCH,
	}
	report.Health = append(server, data.health...)
	report.Migrations = data.migrations
	report.Mail = data.mail
	report.Missing = data.missing
	_, err := io.WriteString(output, report.Markdown())
	return err
}

// triageServer asks the running server its two probes.
func triageServer(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, triageTimeout)
	defer cancel()
	client := &http.Client{}
	get := func(base, path string, into any) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		return json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(into)
	}
	var lastErr error
	for _, base := range triageServers {
		var live struct{ Live bool }
		if lastErr = get(base, health.LivePath, &live); lastErr != nil || !live.Live {
			continue
		}
		lines := []string{"server: live"}
		var ready struct {
			Ready  bool
			Checks map[string]bool
		}
		if err := get(base, health.ReadyPath, &ready); err != nil {
			return append(lines, "server ready: no answer ("+triage.ErrorKind(err.Error())+")")
		}
		var checks []string
		for _, name := range []string{"postgres", "migrations"} {
			if ok, known := ready.Checks[name]; known {
				word := "failed"
				if ok {
					word = "ok"
				}
				checks = append(checks, name+" "+word)
			}
		}
		answer := "no"
		if ready.Ready {
			answer = "yes"
		}
		return append(lines, fmt.Sprintf("server ready: %s (%s)", answer, strings.Join(checks, ", ")))
	}
	if lastErr == nil {
		return []string{"server: answers, but not as Colliedesk"}
	}
	return []string{"server: not reachable (" + triage.ErrorKind(lastErr.Error()) + ")"}
}

// triageDatabase is what the report says of the database and of what is kept in it.
type triageDatabase struct {
	health, migrations, mail, missing []string
}

func triageData(ctx context.Context, databaseURL string) triageDatabase {
	var result triageDatabase
	unanswered := func(why string) triageDatabase {
		result.health = []string{why}
		result.migrations = []string{"not checked: the database did not answer"}
		result.missing = append(result.missing, "migrations, mail queues, settings kept in the database: the database did not answer")
		// What is left of the mail settings is what the environment holds.
		result.mail = triageMail(ctx, os.Getenv, nil)
		return result
	}
	if databaseURL == "" {
		return unanswered("database: DATABASE_URL is not set")
	}
	pool, err := openPool(ctx, withConnectTimeout(databaseURL))
	// The pool connects on first use, so this fails for the URL alone. Its error repeats the URL.
	if err != nil {
		return unanswered("database: DATABASE_URL does not parse")
	}
	defer pool.Close()
	db := database.New(pool)
	pingCtx, cancelPing := context.WithTimeout(ctx, triageTimeout)
	defer cancelPing()
	var number int
	if err := pool.QueryRow(pingCtx, `SELECT current_setting('server_version_num')::int`).Scan(&number); err != nil {
		return unanswered("database: not reachable (" + triage.ErrorKind(err.Error()) + ")")
	}
	result.health = []string{fmt.Sprintf("database: reachable, PostgreSQL %d.%d", number/10000, number%10000)}

	probeCtx, cancelProbe := context.WithTimeout(ctx, triageTimeout)
	defer cancelProbe()
	result.migrations = triageMigrations(probeCtx, db)

	store, err := openConfigStore(db)
	if err != nil {
		result.health = append(result.health, "configuration: not read (MAILBOX_TOKEN_KEYS does not parse)")
		result.mail = triageMail(ctx, os.Getenv, nil)
	} else if loaded, err := store.Current(probeCtx); err != nil {
		result.health = append(result.health, "configuration: not read ("+triage.ErrorKind(err.Error())+")")
		result.mail = triageMail(ctx, os.Getenv, nil)
	} else {
		if warnings, errs, err := doctorFindings(probeCtx, store, os.Getenv); err != nil {
			result.health = append(result.health, "configuration: not checked ("+triage.ErrorKind(err.Error())+")")
		} else {
			result.health = append(result.health, fmt.Sprintf("configuration: errors %d, warnings %d (collie config doctor lists them)", len(errs), len(warnings)))
		}
		result.mail = triageMail(ctx, loaded.Getenv, &loaded.Snapshot)
	}

	queueCtx, cancelQueues := context.WithTimeout(ctx, triageTimeout)
	defer cancelQueues()
	outgoing, incoming, err := db.MailQueues(queueCtx)
	if err != nil {
		result.mail = append(result.mail, "mail queues: not counted ("+triage.ErrorKind(err.Error())+")")
		return result
	}
	result.mail = append(result.mail, queueLine("outgoing", outgoing), queueLine("incoming", incoming))
	return result
}

func queueLine(direction string, queue database.MailQueue) string {
	waiting := fmt.Sprintf("%d waiting", queue.Waiting)
	if queue.Waiting > 0 {
		waiting += " (oldest " + queue.Oldest.Round(time.Minute).String() + ")"
	}
	return fmt.Sprintf("%s mail queue: %s, %d failed", direction, waiting, queue.Failed)
}

func triageMigrations(ctx context.Context, db *database.DB) []string {
	latest, unknown, err := db.LatestMigration(ctx)
	if err != nil {
		return []string{"not checked (" + triage.ErrorKind(err.Error()) + ")"}
	}
	pending, err := db.PendingMigrations(ctx)
	if err != nil {
		return []string{"not checked (" + triage.ErrorKind(err.Error()) + ")"}
	}
	if latest == "" {
		latest = "none"
	}
	lines := []string{"latest applied: " + strings.TrimSuffix(latest, ".up.sql"), "pending: none"}
	if len(pending) > 0 {
		lines[1] = fmt.Sprintf("pending: %d (first %s)", len(pending), strings.TrimSuffix(pending[0], ".up.sql"))
	}
	if unknown > 0 {
		lines = append(lines, fmt.Sprintf("applied but not known to this version: %d (a newer release migrated this database)", unknown))
	}
	return lines
}

// triageMail says which mail services are set up and tries the relay without sending mail. snapshot
// is nil when the settings in the database could not be read: getenv is then the environment alone.
func triageMail(ctx context.Context, getenv func(string) string, snapshot *serverconfig.Snapshot) []string {
	var lines []string
	config, err := email.SMTPConfigFromEnv(getenv)
	switch {
	case err != nil:
		lines = append(lines, "smtp: settings refused ("+triage.ErrorKind(err.Error())+")")
	case !config.Configured() && snapshot == nil:
		lines = append(lines, "smtp: not known")
	case !config.Configured():
		lines = append(lines, "smtp: not set up")
	default:
		yes := map[bool]string{true: "on", false: "off"}
		login := "without a password"
		if config.Username != "" {
			login = "signs in with a password"
		}
		lines = append(lines, fmt.Sprintf("smtp: set up, port %d, STARTTLS %s, %s", config.Port, yes[config.StartTLS], login))
		probeCtx, cancel := context.WithTimeout(ctx, triageTimeout)
		defer cancel()
		// Mail greets the relay with its sender's domain, and a relay may refuse any other name.
		domain := strings.TrimSpace(getenv("MAIL_FROM_DOMAIN"))
		helo := domain
		if helo == "" {
			helo = "localhost"
		}
		failed := (email.SMTPSender{Config: config}).Probe(probeCtx, helo)
		line := probeLine(failed)
		if failed != nil && domain == "" {
			line += "; greeted as localhost: MAIL_FROM_DOMAIN is not known here, and a relay may refuse that name"
		}
		lines = append(lines, line)
	}
	if snapshot == nil {
		return lines
	}
	resend := "not set up"
	if getenv("RESEND_API_KEY") != "" {
		resend = "set up"
	}
	lines = append(lines, "resend: "+resend)
	for _, state := range serverconfig.FeatureStates(*snapshot) {
		if state.Name != serverconfig.FeatureGmail && state.Name != serverconfig.FeatureMicrosoft {
			continue
		}
		line := state.Name + ": on"
		if !state.Enabled {
			line = state.Name + ": off"
			if state.Requested != "off" {
				line += ", missing " + strings.Join(state.Missing, ", ")
			}
		}
		lines = append(lines, line)
	}
	return lines
}

func probeLine(err error) string {
	var failed *email.ProbeError
	switch {
	case err == nil:
		return "smtp probe: passed (reached, greeted, encrypted and signed in as set up; no message sent)"
	case errors.As(err, &failed) && failed.Code != 0:
		return fmt.Sprintf("smtp probe: failed at %s (reply %d)", failed.Stage, failed.Code)
	case errors.As(err, &failed) && failed.Reason != "":
		return fmt.Sprintf("smtp probe: failed at %s (%s)", failed.Stage, failed.Reason)
	case errors.As(err, &failed):
		return "smtp probe: failed at " + failed.Stage
	}
	return "smtp probe: failed"
}

// withConnectTimeout keeps a database that does not answer from holding the command past its budget.
func withConnectTimeout(databaseURL string) string {
	parsed, err := url.Parse(databaseURL)
	if err != nil || parsed.Scheme == "" || parsed.Query().Has("connect_timeout") {
		return databaseURL
	}
	query := parsed.Query()
	query.Set("connect_timeout", "3")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// databaseKind says whether the database is the one the compose file runs, without naming it.
func databaseKind(databaseURL string) string {
	if databaseURL == "" {
		return "not set"
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return "address cannot be read"
	}
	if parsed.Hostname() == "postgres" {
		return "bundled"
	}
	return "external"
}

// addressKind is what sort of address APP_ORIGIN is, never the address.
func addressKind(origin string) string {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" {
		return "not a URL"
	}
	host := strings.ToLower(parsed.Hostname())
	ip := net.ParseIP(host)
	switch {
	case host == "localhost" || strings.HasSuffix(host, ".localhost") || ip != nil && ip.IsLoopback():
		return "localhost"
	case ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast()):
		return "private address"
	case ip == nil && (!strings.Contains(host, ".") || slices.ContainsFunc([]string{".local", ".lan", ".internal", ".home.arpa"},
		func(suffix string) bool { return strings.HasSuffix(host, suffix) })):
		return "private address"
	case parsed.Scheme == "https":
		return "public, https"
	}
	return "public, http"
}
