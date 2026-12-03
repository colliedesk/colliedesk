package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

// listedNames lists the tools /mcp gives with query (for example "?toolsets=kb"), in the order listed.
func listedNames(t *testing.T, e *env, token, query string) []string {
	t.Helper()
	listed, err := e.connectTo(token, query).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(listed.Tools))
	for i, tool := range listed.Tools {
		names[i] = tool.Name
	}
	slices.Sort(names)
	return names
}

// toolsetTools are the catalog's workspace tools that belong to one of the named toolsets, sorted.
func toolsetTools(names ...string) []string {
	var tools []string
	for _, spec := range mcpserver.Catalog() {
		if !spec.Operator && slices.Contains(names, spec.Toolset) {
			tools = append(tools, spec.Name)
		}
	}
	slices.Sort(tools)
	return tools
}

func toolsetNames() []string {
	var names []string
	for _, set := range mcpserver.Toolsets() {
		names = append(names, set.Name)
	}
	return names
}

// Every workspace tool belongs to exactly one toolset, and a toolset names only tools of the catalog, so
// a new tool fails here until it is put in one.
func TestEveryToolBelongsToExactlyOneToolset(t *testing.T) {
	inCatalog := map[string]bool{}
	for _, spec := range mcpserver.Catalog() {
		if spec.Operator {
			if spec.Toolset != "" {
				t.Errorf("operator tool %s is in toolset %q; the operator endpoint has no toolsets", spec.Name, spec.Toolset)
			}
			continue
		}
		inCatalog[spec.Name] = true
		if !slices.Contains(toolsetNames(), spec.Toolset) {
			t.Errorf("%s is in no toolset: add it to one in toolsets.go", spec.Name)
		}
	}
	seen := map[string]string{}
	for _, set := range mcpserver.Toolsets() {
		if set.Name == "" || set.Name == "all" || set.Doc == "" || len(set.Tools) == 0 {
			t.Errorf("toolset %+v needs a name other than all, a sentence and tools", set)
		}
		for _, tool := range set.Tools {
			if other, twice := seen[tool]; twice {
				t.Errorf("%s is in toolsets %s and %s; a tool belongs to one", tool, other, set.Name)
			}
			seen[tool] = set.Name
			if !inCatalog[tool] {
				t.Errorf("toolset %s names %s, which is not a workspace tool of the catalog", set.Name, tool)
			}
		}
	}
	if names := toolsetNames(); len(names) == 0 || names[0] != mcpserver.DefaultToolset {
		t.Errorf("toolsets %v, want the default %s first", names, mcpserver.DefaultToolset)
	}
}

// /mcp without a query lists the daily inbox toolset only; every tool the server instructions tell an
// agent to start with, and every tool of the eval tasks on the inbox, is in it.
func TestMCPListsTheDailyInboxToolsetByDefault(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Default Toolset", "admin@default-toolset.example.com")
	session := e.connectTo(w.read, "")
	listed := listedNames(t, e, w.read, "")
	if want := toolsetTools(mcpserver.DefaultToolset); !slices.Equal(listed, want) {
		t.Fatalf("default list has %d tools, want the %d of toolset %s:\n%v", len(listed), len(want), mcpserver.DefaultToolset, listed)
	}
	if slices.Contains(listed, "colliedesk_kb_article_create") || slices.Contains(listed, "colliedesk_help_center_theme_update") {
		t.Errorf("the default list holds knowledge base writing or help center tools: %v", listed)
	}
	// The instructions say nothing of toolsets: when they said the list held the daily inbox tools only,
	// Haiku called tools without loading their schemas and passed 56 of 75 eval runs against 64
	// (docs/internals/mcp-task-eval.md, 2026-12-03). colliedesk_whoami tells a model about toolsets.
	if strings.Contains(strings.ToLower(session.InitializeResult().Instructions), "toolset") {
		t.Error("the server instructions talk about toolsets; colliedesk_whoami does")
	}
	for _, named := range regexp.MustCompile(`colliedesk_[a-z_]+`).FindAllString(session.InitializeResult().Instructions, -1) {
		if !slices.Contains(listed, named) {
			t.Errorf("the instructions name %s, which the default list leaves out", named)
		}
	}
	// An eval task runs with the toolsets a person would add for it (toolsets in its JSON); the others
	// run on the default list, so every call they need is in it.
	for _, task := range loadEvalTasks(t) {
		sets := append([]string{mcpserver.DefaultToolset}, strings.FieldsFunc(task.Toolsets, func(r rune) bool { return r == ',' })...)
		for _, step := range evalScripts[task.ID].steps {
			if !slices.Contains(toolsetTools(sets...), step.tool) {
				t.Errorf("eval task %s calls %s, which toolsets %v leave out", task.ID, step.tool, sets)
			}
		}
	}
}

// ?toolsets= adds whole toolsets to the default one, in any order and case, and all lists every tool.
// Each toolset adds tools no other toolset adds, and together they are every workspace tool.
func TestToolsetsInTheURLAddTheirTools(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Toolsets", "admin@toolsets.example.com")
	every := toolsetTools(toolsetNames()...)
	if got := listedNames(t, e, w.read, "?toolsets=all"); !slices.Equal(got, every) {
		t.Fatalf("toolsets=all lists %d tools, want all %d", len(got), len(every))
	}
	want := toolsetTools(mcpserver.DefaultToolset, "kb", "help_center")
	for _, query := range []string{"?toolsets=kb,help_center", "?toolsets=help_center,%20KB,kb", "?toolsets=kb&toolsets=help_center", "?toolsets=inbox,kb,help_center"} {
		if got := listedNames(t, e, w.read, query); !slices.Equal(got, want) {
			t.Errorf("%s lists %d tools, want the %d of inbox, kb and help_center", query, len(got), len(want))
		}
	}
	if got := listedNames(t, e, w.read, "?toolsets="); !slices.Equal(got, toolsetTools(mcpserver.DefaultToolset)) {
		t.Errorf("an empty toolsets lists %d tools, want the default", len(got))
	}
	added := map[string]string{}
	union := toolsetTools(mcpserver.DefaultToolset)
	for _, name := range toolsetNames() {
		got := listedNames(t, e, w.read, "?toolsets="+name)
		for _, tool := range got {
			if slices.Contains(toolsetTools(mcpserver.DefaultToolset), tool) {
				continue
			}
			if other, ok := added[tool]; ok {
				t.Errorf("%s comes with both %s and %s", tool, other, name)
			}
			added[tool] = name
			union = append(union, tool)
		}
	}
	slices.Sort(union)
	if !slices.Equal(union, every) {
		t.Errorf("the toolsets together list %d tools, want every %d", len(union), len(every))
	}
}

// An unknown toolset is refused before any MCP message is read, with the names that work; a request
// without a credential still gets the sign-in challenge first.
func TestAnUnknownToolsetIsRefusedWithTheValidNames(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Bad Toolset", "admin@bad-toolset.example.com")
	response, body := postMCP(t, e.mcpURL()+"?toolsets=kb,knowledge", w.read)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400: %s", response.StatusCode, body)
	}
	var refused struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &refused); err != nil || refused.Error.Code != "unknown_toolset" || !strings.Contains(refused.Error.Message, `"knowledge"`) {
		t.Fatalf("body %s, want error unknown_toolset naming knowledge", body)
	}
	for _, name := range append(toolsetNames(), "all") {
		if !strings.Contains(refused.Error.Message, name) {
			t.Errorf("the refusal does not name toolset %s: %s", name, refused.Error.Message)
		}
	}
	if response, _ := postMCP(t, e.mcpURL()+"?toolsets=knowledge", ""); response.StatusCode != http.StatusUnauthorized ||
		!strings.Contains(response.Header.Get("WWW-Authenticate"), "resource_metadata") {
		t.Errorf("no credential and an unknown toolset: status %d %q, want the 401 sign-in challenge", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
}

// A connector URL names a handful of toolsets. A query of many thousand names is refused at once with
// a short answer, so one token cannot spend the server's CPU or echo its whole query back.
func TestAHugeToolsetsQueryIsRefusedQuicklyAndBriefly(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Huge Toolsets", "admin@huge-toolsets.example.com")
	names := make([]string, 50_000)
	for i := range names {
		names[i] = fmt.Sprintf("x%d", i)
	}
	started := time.Now()
	response, body := postMCP(t, e.mcpURL()+"?toolsets="+strings.Join(names, ","), w.read)
	took := time.Since(started)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", response.StatusCode)
	}
	if len(body) > 2048 {
		t.Errorf("refusal body is %d bytes, want at most 2048", len(body))
	}
	if took > time.Second {
		t.Errorf("refusal took %s, want under 1s", took)
	}
}

// The list decides what a client sees, not what a token may do: a tool outside the loaded toolsets
// answers when it is called by name, and permissions still come from the token.
func TestAToolOutsideTheLoadedToolsetsStillAnswers(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Outside Toolset", "admin@outside-toolset.example.com")
	if slices.Contains(toolsetTools(mcpserver.DefaultToolset), "colliedesk_kb_tags_list") {
		t.Fatal("pick a tool outside the default toolset")
	}
	reader := e.connectTo(w.read, "")
	if result := e.call(reader, "colliedesk_kb_tags_list", nil); result.IsError || structured(t, result)["tags"] == nil {
		t.Errorf("colliedesk_kb_tags_list outside the list: %s, want its answer", text(result))
	}
	if message := e.fails(reader, "colliedesk_kb_collection_create", map[string]any{"name": "Billing"}); !strings.Contains(message, "kb_articles:create") {
		t.Errorf("read token creating a collection outside the list: %q, want a refusal naming kb_articles:create", message)
	}
}

// colliedesk_whoami names the toolsets loaded, the others with what they are for, and how to add one;
// the tools it says the token can use are the listed ones.
func TestWhoamiNamesTheToolsetsAndHowToAddOne(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Whoami Toolsets", "admin@whoami-toolsets.example.com")
	me := e.ok(e.connectTo(w.adminTier, ""), "colliedesk_whoami", nil)
	if loaded := at(t, me, "toolsets", "loaded"); !jsonEqual(loaded, []any{"inbox"}) {
		t.Errorf("loaded = %v, want [inbox]", loaded)
	}
	var available []string
	for _, set := range at(t, me, "toolsets", "available").([]any) {
		available = append(available, at(t, set, "name").(string))
		if at(t, set, "for") == "" || at(t, set, "tools").(float64) < 1 {
			t.Errorf("available toolset %v lacks what it is for or its tool count", set)
		}
	}
	if want := slices.DeleteFunc(toolsetNames(), func(name string) bool { return name == mcpserver.DefaultToolset }); !slices.Equal(available, want) {
		t.Errorf("available = %v, want %v", available, want)
	}
	if add := at(t, me, "toolsets", "how_to_add").(string); !strings.Contains(add, "?toolsets=") || !strings.Contains(add, "toolsets=all") {
		t.Errorf("how_to_add = %q, want the URL parameter and toolsets=all", add)
	}
	// Telling a model that an unlisted tool still answers made Haiku call tools by name without loading
	// their schemas, and guess their arguments (docs/internals/mcp-task-eval.md, 2026-12-03). A host only
	// calls listed tools, so the model is told to ask for a toolset instead.
	if add := at(t, me, "toolsets", "how_to_add").(string); strings.Contains(add, "still answers") || strings.Contains(add, "by its name") {
		t.Errorf("how_to_add = %q tells the model to call tools it was not given", add)
	}
	for _, tool := range at(t, me, "tools_you_can_use").([]any) {
		if !slices.Contains(toolsetTools(mcpserver.DefaultToolset), tool.(string)) {
			t.Errorf("tools_you_can_use names %s, which this connection does not list", tool)
		}
	}
	kb := e.ok(e.connectTo(w.adminTier, "?toolsets=kb"), "colliedesk_whoami", nil)
	if loaded := at(t, kb, "toolsets", "loaded"); !jsonEqual(loaded, []any{"inbox", "kb"}) {
		t.Errorf("loaded with ?toolsets=kb = %v, want [inbox kb]", loaded)
	}
	if !slices.Contains(at(t, kb, "tools_you_can_use").([]any), any("colliedesk_kb_article_create")) {
		t.Errorf("with ?toolsets=kb the admin cannot use colliedesk_kb_article_create: %v", at(t, kb, "tools_you_can_use"))
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// An app whose connector URL names toolsets signs in for that URL: the toolsets do not make it another
// resource, and its access token lists those toolsets.
func TestAnAppSignsInWithToolsetsInItsConnectorURL(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("OAuth Toolsets", "admin@oauth-toolsets.example.com")
	access := e.connectWithOAuthTo(w.admin, testOrigin+"/mcp?toolsets=kb")
	if got, want := listedNames(t, e, access, "?toolsets=kb"), toolsetTools(mcpserver.DefaultToolset, "kb"); !slices.Equal(got, want) {
		t.Errorf("OAuth with ?toolsets=kb lists %d tools, want %d", len(got), len(want))
	}
}
