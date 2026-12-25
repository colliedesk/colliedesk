package triage_test

import (
	"os"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/triage"
)

// hostileInput is what a host could pipe in: the image, the containers and a log where every place a
// value can sit (message, field value, key name, path, error, panic, container name, digest) holds a
// secret, a name or an address.
func hostileInput(t *testing.T) string {
	t.Helper()
	logs, err := os.ReadFile("testdata/hostile.txt")
	if err != nil {
		t.Fatal(err)
	}
	return "## image\n" +
		`["registry.acme-corp.internal/help@sha256:acmedigestsecret","acme-corp/desk@sha256:` + strings.Repeat("a", 64) + `"]` + "\n" +
		"## containers\n" +
		"postgres running healthy 0\n" +
		"server exited  1\n" +
		"acme-corp-proxy running healthy 0\n" +
		"server acme_state acme_health 0\n" +
		"server running healthy 912345678901\n" +
		"## logs\n" + string(logs)
}

var baits = []string{
	"hunter2pass", "sk-ant-", "abc.def.ghi", "re_123456789abcdef", "PRIVATE KEY", "MIIEvQIB", "eyJhbGci", "sigsecret",
	"tok_abcdef123456", "pairtokenSECRET123", "jane@acme-corp.com", "jane.doe@example.com", "alice@example.com",
	"84912345678", "912345678901", "0912 345 678", "Nguyễn Văn An", "Chị Lan", "Jane Doe", "acme",
	"10.20.30.40", "10.0.0.5", "10.0.0.9", "AKIAIOSFODNN7EXAMPLE", "secrettoken", "JOHNS", "keyname", "weird key",
	"exitline", "Please call", "my password",
}

func render(input string) string {
	return triage.Report{Input: triage.Parse(strings.NewReader(input))}.Markdown()
}

func TestTriageNeverPrintsAnInjectedSecret(t *testing.T) {
	input := hostileInput(t)
	output := render(input)
	lower := strings.ToLower(output)
	for _, bait := range baits {
		if !strings.Contains(strings.ToLower(input), strings.ToLower(bait)) {
			t.Errorf("bait %q is not in the input, so it proves nothing", bait)
		}
		if strings.Contains(lower, strings.ToLower(bait)) {
			t.Errorf("output holds the bait %q:\n%s", bait, output)
		}
	}
}

func TestTriageKeepsWhatHelps(t *testing.T) {
	output := render(hostileInput(t))
	for _, want := range []string{
		"SQLSTATE 28P01", "password authentication failed",
		"/api/v1/conversations/{id}", "status=500", "×2",
		"request_id=a1b2c3d4e5f6", "(id from your proxy)", "check=postgres", "EOF",
		"535", "connection refused", "open database", "smtp_port_invalid", "SMTP_PORT must be a TCP port",
		"internal/triage.Summarize logs.go:12", "internal/triage.Parse sections.go:7",
		"runtime error: invalid memory address or nil pointer dereference",
		"help center: render an article of workspace",
		"sha256:" + strings.Repeat("a", 64), "custom image",
		"server exited", "postgres running healthy",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output misses %q:\n%s", want, output)
		}
	}
}

func TestTriageKnowsEveryOutcomeOfAToolCall(t *testing.T) {
	for _, kind := range []string{"internal", "panic", "permission_missing", "no_bearer", "invalid_arguments", "refused"} {
		output := render("## logs\n2026/12/24 10:00:00 ERROR mcp tool call error_type=" + kind + "\n")
		if !strings.Contains(output, "error_type="+kind) {
			t.Errorf("error_type %s is hidden:\n%s", kind, output)
		}
	}
}

// A log line shaped like a section heading is a log line: it cannot replace what the host collected.
func TestTriageSectionsCannotBeForgedFromTheLog(t *testing.T) {
	real, forged := strings.Repeat("a", 64), strings.Repeat("b", 64)
	output := render("## image\n[\"ghcr.io/colliedesk/colliedesk@sha256:" + real + "\"]\n## containers\nserver exited  1\n## logs\n" +
		"## image\n[\"ghcr.io/colliedesk/colliedesk@sha256:" + forged + "\"]\n## containers\nmigrate running healthy 0\n")
	if !strings.Contains(output, real) || !strings.Contains(output, "server exited") {
		t.Errorf("the collected sections are lost:\n%s", output)
	}
	if strings.Contains(output, forged) || strings.Contains(output, "migrate running") {
		t.Errorf("a log line replaced a section:\n%s", output)
	}
}

// A frame names a file of this binary: a real function does not let any file name through.
func TestTriagePrintsNoUnknownFileName(t *testing.T) {
	const function = "github.com/colliedesk/colliedesk/server/internal/triage.Summarize"
	output := render("## logs\npanic: x\n\ngoroutine 1 [running]:\n" +
		function + "(...)\n\t/src/logs.go:12 +0x1\n" + function + "(...)\n\t/src/acme_secret.go:13 +0x1\n")
	if !strings.Contains(output, "logs.go:12") {
		t.Errorf("the real frame is missing:\n%s", output)
	}
	if strings.Contains(output, "acme") {
		t.Errorf("an unknown file name is printed:\n%s", output)
	}
}

func TestTriageSaysEachThingOnce(t *testing.T) {
	output := render(hostileInput(t))
	if got := strings.Count(output, "(smtp_port_invalid)"); got != 1 {
		t.Errorf("the refused setting is printed %d times:\n%s", got, output)
	}
	if strings.Contains(output, "→ \n") {
		t.Errorf("a time range has no end:\n%s", output)
	}
}

func TestTriageNamesTheSettingThatStoppedTheServer(t *testing.T) {
	output := render("## logs\n" +
		"collie: import settings from the environment: HOSTED_MAIL_DOMAIN needs MAIL_FROM_INBOUND_SECRET for its forwarder\n" +
		`2026/12/24 10:00:00 ERROR the configuration is refused error="version 4: MAIL_FROM_DOMAIN must be a domain name, got \"acme corp\""` + "\n")
	for _, want := range []string{
		"HOSTED_MAIL_DOMAIN needs MAIL_FROM_INBOUND_SECRET for its forwarder", "hosted_mail_needs_inbound_secret",
		"MAIL_FROM_DOMAIN must be a domain name", "mail_from_domain_invalid",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output misses %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "acme") {
		t.Errorf("a parameter of the setting is printed:\n%s", output)
	}
}

// The checks of the start word their refusals in many packages; each says which setting stopped it.
func TestTriageSaysWhyTheStartRefusedASetting(t *testing.T) {
	output := render("## logs\n" +
		"collie: MAILBOX_TOKEN_KEYS: key \"acmekey\" must be 32 random bytes in standard base64 (openssl rand -base64 32)\n" +
		"collie: MAILBOX_TOKEN_KEYS: key id \"acmetwice\" is listed twice\n" +
		"collie: apply migration 20261224-acme.up.sql: read the PostgreSQL version: acme\n" +
		`2026/12/24 10:00:00 ERROR the operator console stays at APP_ORIGIN/operator/ error="OPERATOR_ORIGIN must use https (http only for localhost or an IP address)"` + "\n")
	for _, want := range []string{
		"EXIT MAILBOX_TOKEN_KEYS: key … must be … random bytes in standard base64", "EXIT MAILBOX_TOKEN_KEYS: key id … is listed twice",
		"OPERATOR_ORIGIN must use https (http only for localhost or an IP address)",
		// What a sentence with a name in it wraps is still said.
		"EXIT apply migration …: read the PostgreSQL version",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output misses %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "acme") {
		t.Errorf("a parameter of a refusal is printed:\n%s", output)
	}
}

// pgx writes each address it tried on a line of its own, under the line the server stopped with.
func TestTriageReadsTheWholeOfAnExitError(t *testing.T) {
	output := render("## logs\n" +
		"collie: read the PostgreSQL version: failed to connect to `user=acme database=acme`:\n" +
		"\t10.0.0.5:5432 (acme-db): tls error: server refused TLS connection\n" +
		"\t10.0.0.5:5432 (acme-db): failed SASL auth: FATAL: password authentication failed for user \"acme\" (SQLSTATE 28P01)\n" +
		"2026/12/24 10:00:00 WARN readiness check failed check=postgres\n")
	for _, want := range []string{
		`EXIT read the PostgreSQL version | error="SQLSTATE 28P01, password authentication failed"`, "WARN readiness check failed",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output misses %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "acme") || strings.Contains(output, "10.0.0.5") {
		t.Errorf("an address is printed:\n%s", output)
	}
}

// Two settings refused with the same words are told apart by their names, and only a setting's name.
func TestTriageNamesTheSettingASentenceStartsWith(t *testing.T) {
	output := render("## logs\n" +
		`collie: import settings from the environment: TRUSTED_PROXIES entry "acmeproxy" is not a CIDR or an IP address` + "\n" +
		`2026/12/24 10:00:00 ERROR settings in the environment were not imported error="INTERNAL_SIGNUP_NETWORKS entry \"acme\" is not a CIDR or an IP address"` + "\n" +
		`collie: ACMECORP_SECRET entry "x" is not a CIDR or an IP address` + "\n" +
		`collie: smtp.password is sealed with key "acmekey", which the ring no longer has: set it again` + "\n")
	for _, want := range []string{
		"TRUSTED_PROXIES entry … is not a CIDR", "INTERNAL_SIGNUP_NETWORKS entry … is not a CIDR", "smtp.password is sealed with key …",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output misses %q:\n%s", want, output)
		}
	}
	if strings.Contains(strings.ToLower(output), "acme") {
		t.Errorf("an unknown name is printed:\n%s", output)
	}
}

func TestTriageMarksAnEmptySectionAsNotCollected(t *testing.T) {
	output := render("## image\n\n## containers\n## logs\n")
	for _, section := range []string{"image", "containers", "log"} {
		if !strings.Contains(strings.ToLower(output), section+": not collected") {
			t.Errorf("%s is not marked as not collected:\n%s", section, output)
		}
	}
	// The block ran: running it again would only say the same.
	if strings.Contains(output, "run the block") {
		t.Errorf("a block that ran is asked for again:\n%s", output)
	}
	if output := render(""); !strings.Contains(output, "run the block") {
		t.Errorf("without the block, nothing says how to collect:\n%s", output)
	}
}

func TestTriageSkipsAndCountsOverlongLines(t *testing.T) {
	summary := triage.Summarize(strings.NewReader(
		"2026/12/24 10:00:00 ERROR api request status=500 x=" + strings.Repeat("y", 70000) + "\n" +
			"2026/12/24 10:00:01 ERROR api request status=503\n"))
	if summary.TooLong != 1 || len(summary.Groups) != 1 {
		t.Fatalf("too long %d, groups %d", summary.TooLong, len(summary.Groups))
	}
}

func TestTriageKeepsTheNewestGroupsOnly(t *testing.T) {
	var log strings.Builder
	for status := 400; status < 460; status++ {
		log.WriteString("2026/12/24 10:00:00 WARN api request status=" + itoa(status) + "\n")
	}
	summary := triage.Summarize(strings.NewReader(log.String()))
	if len(summary.Groups) != 50 || summary.Older != 10 {
		t.Fatalf("groups %d, older %d", len(summary.Groups), summary.Older)
	}
	if got := strings.Join(summary.Groups[0].Fields, " "); got != "status=459" {
		t.Fatalf("newest first: %q", got)
	}
}

func itoa(n int) string {
	var digits []byte
	for ; n > 0; n /= 10 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
	}
	return string(digits)
}

func TestErrorKind(t *testing.T) {
	for input, want := range map[string]string{
		"ERROR: duplicate key (SQLSTATE 23505)":                   "SQLSTATE 23505",
		"POST https://x.example: HTTP 429 slow down":              "HTTP 429",
		"SMTP RCPT TO: 550 5.1.1 <a@b.example> unknown":           "550",
		"550 5.1.1 <a@b.example>":                                 "550",
		"dial tcp: lookup db.example: no such host":               "no such host",
		"read: i/o timeout":                                       "i/o timeout",
		"something odd about Jane":                                "(error text hidden)",
		"SQLSTATE JOHNS":                                          "(error text hidden)",
		"SQLSTATE ZZ123":                                          "(error text hidden)",
		"x509: certificate signed by unknown authority":           "x509",
		"FATAL: sorry, too many clients already (SQLSTATE 53300)": "SQLSTATE 53300, too many clients",
	} {
		if got := triage.ErrorKind(input); got != want {
			t.Errorf("ErrorKind(%q) = %q, want %q", input, got, want)
		}
	}
}
