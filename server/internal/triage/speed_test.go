package triage

import (
	"strings"
	"testing"
	"time"
)

// The command may take five seconds in all, so no 5 MB of log may hold it up: each of these once did,
// or could.
func TestTriageReadsAHostileLogInSeconds(t *testing.T) {
	for _, c := range []struct{ name, line string }{
		{"short lines", `2026/12/24 10:00:00 ERROR readiness check failed check=postgres error="failed SQLSTATE 28P01 something long enough to be a real message from the database driver"` + "\n"},
		{"api lines", `2026/12/24 10:00:00 ERROR api request request_id=abc method=GET path=/api/v1/nope status=500 duration_ms=1` + "\n"},
		{"long lines", `2026/12/24 10:00:00 ERROR readiness check failed error="` + strings.Repeat("got must be a is not ", 2800) + `"` + "\n"},
		{"many attrs", `2026/12/24 10:00:00 ERROR api request ` + strings.Repeat("workspace=1 ", 5000) + "\n"},
		{"exit", "collie: " + strings.Repeat("connect: ", 6000) + "\n"},
		{"frames", "panic: x\n" + strings.Repeat("github.com/colliedesk/colliedesk/server/internal/nope.x()\n\t/src/nope.go:1\n", 400)},
		{"unlisted", `2026/12/24 10:00:00 ERROR ` + strings.Repeat("a b ", 15000) + "\n"},
	} {
		input := strings.Repeat(c.line, maxLogs/len(c.line)+1)
		start := time.Now()
		Summarize(strings.NewReader(input))
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: %v to read 5 MB", c.name, took)
		}
	}
}
