package mcpserver_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/docs"
	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

// freshdeskMapPage maps the actions of a Freshdesk MCP to Colliedesk tools (#375). Teams decide whether
// to move from it, so it is checked: every row names tools the server has, and a test that calls them.
const freshdeskMapPage = "user/freshdesk-mcp-map.md"

// freshdeskActions is the table of the page: an action, the tools its row names, and the test functions
// that call them (a journey is named by its agent script, the function that makes the calls).
var freshdeskActions = map[string]struct{ tools, tests []string }{
	"List and filter tickets": {
		[]string{"colliedesk_inbox_search"},
		[]string{"freshdeskWorkflow", "TestInboxSearchFilters"},
	},
	"Read a ticket with its conversations": {
		[]string{"colliedesk_conversation_get"},
		[]string{"freshdeskWorkflow"},
	},
	"Reply to the customer": {
		[]string{"colliedesk_reply_send", "colliedesk_reply_draft"},
		[]string{"freshdeskWorkflow", "TestReplyDraftLeavesAWrittenDraftForAPerson"},
	},
	"Add a private note": {
		[]string{"colliedesk_note_add"},
		[]string{"freshdeskWorkflow"},
	},
	"Update status, priority, tags or assignee": {
		[]string{"colliedesk_conversation_update"},
		[]string{"freshdeskWorkflow"},
	},
	"Update several tickets at once": {
		[]string{"colliedesk_conversations_bulk_update"},
		[]string{"TestConversationsBulkUpdateChangesManyAtOnceAndAllOrNothing"},
	},
	"Create a ticket": {
		[]string{"colliedesk_conversation_create", "colliedesk_conversation_start"},
		[]string{"TestConversationAndContactCreateNeedTheSendTier", "TestConversationStartEmailsTheCustomerInOneStep"},
	},
	"Read an attachment": {
		[]string{"colliedesk_attachment_get"},
		[]string{"TestAttachmentGetReturnsMetadataAndTheTextOfASmallTextFile"},
	},
	"Search contacts": {
		[]string{"colliedesk_contacts_find", "colliedesk_contact_get"},
		[]string{"TestLookupToolsReturnNamesNotJustIDs", "TestContactGetShowsTheCustomerAndTheirConversations"},
	},
	"Search the knowledge base": {
		[]string{"colliedesk_kb_articles_search"},
		[]string{"freshdeskWorkflow"},
	},
	"Read a knowledge base article": {
		[]string{"colliedesk_kb_article_get"},
		[]string{"answer"},
	},
	"Find agents and tags": {
		[]string{"colliedesk_agents_list", "colliedesk_tags_list"},
		[]string{"TestLookupToolsReturnNamesNotJustIDs"},
	},
	"Read or set custom fields": {
		[]string{"colliedesk_conversation_fields_list", "colliedesk_conversation_get", "colliedesk_conversation_update"},
		[]string{"TestAnAgentWorksConversationFieldsByName"},
	},
	"Find groups and give a ticket to one": {
		[]string{"colliedesk_groups_list", "colliedesk_conversation_update", "colliedesk_inbox_search"},
		[]string{"TestAnAgentWorksGroupsByName"},
	},
	"Log time": {
		[]string{"colliedesk_time_entry_save"},
		[]string{"TestTimeEntrySaveLogsAndChangesTime"},
	},
}

// freshdeskIssueActions are the actions #375 asks the page to cover; the map may hold more, never less.
var freshdeskIssueActions = []string{
	"List and filter tickets", "Read a ticket with its conversations", "Reply to the customer", "Add a private note",
	"Update status, priority, tags or assignee", "Search contacts", "Search the knowledge base",
}

func TestEveryFreshdeskActionOnTheMapHasAToolAndATest(t *testing.T) {
	data, err := docs.UserGuides.ReadFile(freshdeskMapPage)
	if err != nil {
		t.Fatalf("the page that maps Freshdesk actions to tools: %v", err)
	}
	page := string(data)
	rows := freshdeskMapRows(t, page)

	for _, action := range freshdeskIssueActions {
		if _, ok := freshdeskActions[action]; !ok {
			t.Errorf("%q is asked for by the issue and is not in freshdeskActions", action)
		}
	}
	if on, listed := slices.Sorted(maps.Keys(rows)), slices.Sorted(maps.Keys(freshdeskActions)); !slices.Equal(on, listed) {
		t.Errorf("the table of %s has the actions\n%v\nand this test lists\n%v", freshdeskMapPage, on, listed)
	}

	catalog := map[string]bool{}
	for _, spec := range mcpserver.Catalog() {
		catalog[spec.Name] = true
	}
	bodies := testFunctionStrings(t)
	for action, row := range rows {
		want, listed := freshdeskActions[action]
		if !listed {
			continue // reported above
		}
		for _, tool := range row {
			if !catalog[tool] {
				t.Errorf("%q: the page names %s, which is not a tool of the catalog", action, tool)
			}
		}
		if on, expected := slices.Sorted(slices.Values(row)), slices.Sorted(slices.Values(want.tools)); !slices.Equal(on, expected) {
			t.Errorf("%q: the page names the tools %v, the test expects %v", action, on, expected)
		}
		called := map[string]bool{}
		for _, name := range want.tests {
			body, ok := bodies[name]
			if !ok {
				t.Errorf("%q: there is no test function %s", action, name)
			}
			maps.Copy(called, body)
		}
		for _, tool := range want.tools {
			if !called[tool] {
				t.Errorf("%q: none of %v calls %s", action, want.tests, tool)
			}
		}
	}

	// A gap without its issue is a dead end: a reader cannot see whether it is coming.
	issue := regexp.MustCompile(`\]\(https://github\.com/colliedesk/colliedesk/issues/\d+\)`)
	gaps := markdownSection(t, page, "## What has no tool yet")
	bullets := 0
	for _, line := range strings.Split(gaps, "\n") {
		if strings.HasPrefix(line, "- ") {
			bullets++
			if !issue.MatchString(line) {
				t.Errorf("a gap without a link to its issue: %s", line)
			}
		}
	}
	if bullets == 0 {
		t.Error("\"What has no tool yet\" lists no gap: say so there, or list them")
	}
}

// freshdeskWorkflowOnTheMap is the Colliedesk column of the page's example workflow, in order.
func freshdeskWorkflowOnTheMap(t *testing.T) []string {
	t.Helper()
	data, err := docs.UserGuides.ReadFile(freshdeskMapPage)
	if err != nil {
		t.Fatal(err)
	}
	tool := regexp.MustCompile("`(colliedesk_[a-z_]+)`")
	var tools []string
	for _, line := range strings.Split(markdownSection(t, string(data), "## A workflow, before and after"), "\n") {
		if cells := strings.Split(strings.Trim(line, "|"), "|"); strings.HasPrefix(line, "|") && len(cells) == 3 {
			if match := tool.FindStringSubmatch(cells[2]); match != nil {
				tools = append(tools, match[1])
			}
		}
	}
	return tools
}

// freshdeskMapRows reads the table of the page: action (first column) to the tools of the third column.
func freshdeskMapRows(t *testing.T, page string) map[string][]string {
	t.Helper()
	tool := regexp.MustCompile("`(colliedesk_[a-z_]+)`")
	rows := map[string][]string{}
	table := 0
	for _, line := range strings.Split(markdownSection(t, page, "## Freshdesk actions and their Colliedesk tools"), "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		if table++; table <= 2 {
			continue // the header and its separator
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 4 {
			t.Fatalf("a row of the table has %d cells, want 4: %s", len(cells), line)
		}
		action := strings.TrimSpace(cells[0])
		if _, twice := rows[action]; twice {
			t.Errorf("%q has two rows", action)
		}
		var tools []string
		for _, match := range tool.FindAllStringSubmatch(cells[2], -1) {
			tools = append(tools, match[1])
		}
		rows[action] = tools
	}
	return rows
}

// markdownSection is the text under a "## " heading, up to the next one.
func markdownSection(t *testing.T, page, heading string) string {
	t.Helper()
	_, after, found := strings.Cut(page, "\n"+heading+"\n")
	if !found {
		t.Fatalf("%s has no heading %q", freshdeskMapPage, heading)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

// testFunctionStrings is, for every function of this package's tests, the string literals in its body.
func testFunctionStrings(t *testing.T) map[string]map[string]bool {
	t.Helper()
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test files: %v", err)
	}
	functions := map[string]map[string]bool{}
	for _, path := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range parsed.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Recv != nil || function.Body == nil {
				continue
			}
			strs := map[string]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
					if value, err := strconv.Unquote(literal.Value); err == nil {
						strs[value] = true
					}
				}
				return true
			})
			functions[function.Name.Name] = strs
		}
	}
	return functions
}
