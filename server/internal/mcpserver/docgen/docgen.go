// Package docgen writes the parts of the user guide that come from the tool catalog. The output is
// checked in; a test regenerates it in memory and fails when the files drift (make docs-mcp).
package docgen

import (
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

// ToolTable is the Markdown table of every workspace tool (Path), in catalog order, with its toolset.
func ToolTable(specs []mcpserver.Spec) string {
	return table(WorkspaceTools(specs), true)
}

// ToolsetTable lists the toolsets a connector URL may name, the default first, then all.
func ToolsetTable(sets []mcpserver.Toolset) string {
	var b strings.Builder
	b.WriteString("| Toolset | Tools | For |\n|---|---|---|\n")
	total := 0
	for _, set := range sets {
		name := "`" + set.Name + "`"
		if set.Name == mcpserver.DefaultToolset {
			name += " (default)"
		}
		total += len(set.Tools)
		fmt.Fprintf(&b, "| %s | %d | %s |\n", name, len(set.Tools), upperFirst(set.Doc))
	}
	fmt.Fprintf(&b, "| `all` | %d | Every tool |\n", total)
	return b.String()
}

func upperFirst(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// OperatorToolTable is the table of the operator tools (OperatorPath).
func OperatorToolTable(specs []mcpserver.Spec) string {
	var operator []mcpserver.Spec
	for _, spec := range specs {
		if spec.Operator {
			operator = append(operator, spec)
		}
	}
	return table(operator, false)
}

// WorkspaceTools leaves out the operator tools, which a workspace token never sees.
func WorkspaceTools(specs []mcpserver.Spec) []mcpserver.Spec {
	var workspace []mcpserver.Spec
	for _, spec := range specs {
		if !spec.Operator {
			workspace = append(workspace, spec)
		}
	}
	return workspace
}

func table(specs []mcpserver.Spec, withToolset bool) string {
	var b strings.Builder
	if withToolset {
		b.WriteString("| Tool | Toolset | What it does | Needs |\n|---|---|---|---|\n")
	} else {
		b.WriteString("| Tool | What it does | Needs |\n|---|---|---|\n")
	}
	for _, spec := range specs {
		doc := spec.Doc
		if spec.Destructive() {
			doc += ". Cannot be undone"
		}
		if withToolset {
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", spec.Name, spec.Toolset, doc, needsCell(spec))
		} else {
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n", spec.Name, doc, needsCell(spec))
		}
	}
	return b.String()
}

// needsCell is what a caller must hold to use the tool: its permissions, "any token" when it needs
// none, or "operator" for an operator tool.
func needsCell(spec mcpserver.Spec) string {
	if spec.Operator {
		return "operator"
	}
	if len(spec.Needs) == 0 {
		return "any token"
	}
	return "`" + strings.Join(spec.Needs, "`, `") + "`"
}

// Replace puts body between the lines <!-- generated:name --> and <!-- /generated --> of page.
func Replace(page, name, body string) (string, error) {
	start, end := "<!-- generated:"+name+" -->\n", "<!-- /generated -->"
	before, rest, found := strings.Cut(page, start)
	if !found {
		return "", fmt.Errorf("the page has no %q line", strings.TrimSpace(start))
	}
	_, after, found := strings.Cut(rest, end)
	if !found {
		return "", fmt.Errorf("the page has no %q line after %q", end, strings.TrimSpace(start))
	}
	return before + start + body + end + after, nil
}
