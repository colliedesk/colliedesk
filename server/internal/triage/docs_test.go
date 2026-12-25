package triage_test

import (
	"os"
	"strings"
	"testing"
)

// The command the host runs is written twice: in the troubleshooting page, which tests/triage-smoke.sh
// runs on a real install, and in the playbook an agent follows. They must be the same command.
func TestTriageBlockIsTheSameInTheDocsAndThePlaybook(t *testing.T) {
	block := func(path string) string {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		_, after, marked := strings.Cut(string(content), "<!-- triage-block -->")
		_, after, opened := strings.Cut(after, "```sh\n")
		body, _, closed := strings.Cut(after, "```")
		if !marked || !opened || !closed {
			t.Fatalf("%s holds no triage block", path)
		}
		// The playbook indents it inside its list.
		var lines []string
		for _, line := range strings.Split(strings.TrimRight(body, " \n"), "\n") {
			lines = append(lines, strings.TrimLeft(line, " "))
		}
		return strings.Join(lines, "\n")
	}
	docs := block("../../../docs/self-host/troubleshooting.md")
	if playbook := block("../../../.github/triage/PLAYBOOK.md"); playbook != docs {
		t.Errorf("the playbook's command differs from the docs':\n%s\n---\n%s", playbook, docs)
	}
}
