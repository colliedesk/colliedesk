package mcpserver_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

// A description, a schema or an answer that names a tool the server does not have sends the model after
// something that does not exist: after a tool is renamed or merged, every text that pointed to the old
// name must point to the new one. The answers ("next", refusals, not-found hints) are written in the
// package's Go source, so this reads the source as well as the catalog.
func TestTextsNameOnlyRealTools(t *testing.T) {
	tools := map[string]bool{}
	var names []string
	for _, spec := range mcpserver.Catalog() {
		tools[spec.Name] = true
		names = append(names, spec.Name)
	}
	name := regexp.MustCompile(`colliedesk_[a-z_]*[a-z](_\*)?`) // colliedesk_help_center_* names a family
	check := func(where, text string) {
		for _, found := range name.FindAllString(text, -1) {
			if prefix, family := strings.CutSuffix(found, "*"); family {
				if !slices.ContainsFunc(names, func(tool string) bool { return strings.HasPrefix(tool, prefix) }) {
					t.Errorf("%s names %s, and no tool of the catalog starts with %s", where, found, prefix)
				}
			} else if !tools[found] {
				t.Errorf("%s names %s, which is not a tool of the catalog", where, found)
			}
		}
	}
	for _, spec := range mcpserver.Catalog() {
		check(spec.Name+" description", spec.Description)
		check(spec.Name+" input", spec.Input)
		check(spec.Name+" output", spec.Output)
	}
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		check(path, string(text))
	}
}
