package helpcenter

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// readerStoreMethods are the store reads of the public site that run as the help center reader:
// row-level security keeps each statement to the rows one help center shows, and the reader has
// no grant on the inbox, contacts or channels. docs/internals/workspace-isolation.md lists them.
var readerStoreMethods = []string{
	"ContactKBSearch", "HelpCenterArticleIn", "HelpCenterArticlesIn", "HelpCenterBrandImage", "HelpCenterCollectionsIn",
	"HelpCenterFile", "HelpCenterImage", "HelpCenterIndex", "HelpCenterLegacyTarget", "HelpCenterRelatedArticlesIn",
	"HelpCenterTranslationIndex", "HelpCenterVideo", "KBArticleVotesVersion", "LogKBSearch", "OpenKBSearch",
	"SearchHelpCenterIn", "VoteKBArticle",
	"EndHelpCenterRequestSession", "HelpCenterRequestLinkState", "HelpCenterRequestSession", "OpenHelpCenterRequestSession",
	"StartHelpCenterRequestSignIn", "SubmitHelpCenterRequest", "UseHelpCenterRequestLink",
	"HelpCenterRequestSuggestions", "RecordKBRequestAvoided", "TakeBackKBRequestAvoided",
}

// appRoleStoreMethods are the reviewed store calls of the public site that stay on the app role,
// each with the reason it must see more than one help center's rows. Adding one is a security
// review; docs/internals/workspace-isolation.md lists the same set.
var appRoleStoreMethods = map[string]string{
	"GetHelpCenterDomain":     "the custom domain record decides which help center a host serves; the reader has no grant on help_center_domains",
	"HelpCenterClaim":         "answers the domain ownership check before any help center is resolved",
	"HelpCenterHost":          "resolves a host name to its workspace and help center, before there is a help center to read as",
	"HelpCenterLegacyItems":   "staff only: the session route that builds the old helpdesk redirect snippet lists every imported article and collection of the workspace, with no help center filter",
	"HelpCenterPreview":       "staff only: the theme preview shows the public articles of the help center it names (onCenter, shownKBArticle), but checks the candidate logo and favicon against the whole media library, trash included, which the reader cannot read",
	"OpenKBArticleFeedback":   "after the vote is written as the reader, opens a conversation from it; the reader has no grant on conversations, contacts or messages, and the setting lives on the primary row",
	"OpenHelpCenter":          "resolves the help center row; content_version and last_article_number live on the primary row; it also reads the default email channel's support address, the default contact link, and the reader has no grant on channels",
	"OpenHelpCenterAt":        "resolves the help center row; content_version and last_article_number live on the primary row; it also reads the default email channel's support address, the default contact link, and the reader has no grant on channels",
	"OpenHelpCenterHandle":    "resolves a handle to its help center among the workspace's help centers",
	"OpenHelpCenterWorkspace": "resolves the help center row; content_version and last_article_number live on the primary row; it also reads the default email channel's support address, the default contact link, and the reader has no grant on channels",
	"WorkspaceForMailSlug":    "resolves a workspace from its slug before any help center is chosen",
	"ConfirmHelpCenterRequest": "reads the waiting request's text and files back (the reader never reads them) and runs it through the channel's pipeline, which writes " +
		"conversations, contacts and messages the reader has no grant on",
	"HelpCenterRequestByToken": "reads the waiting request's subject back to show it on the confirmation page; the reader never reads a request's text",
	"HelpCenterRequestChannel": "finds the help center's request channel; the reader has no grant on channels",
	"HelpCenterRequestRoom": "counts the emails one address got from every workspace of the server (a privileged count: only numbers leave it), " +
		"and the workspace's own emails and waiting files across its help centers",
	"HelpCenterSignedInVisitor": "checks that the session's address is still a customer's (a contact not merged into another) before the visitor reads " +
		"what is kept for signed-in customers; the reader has no grant on contacts",
	"HasMyRequests":     "My requests reads the conversations, contacts and messages of the address signed in; the reader has no grant on the inbox",
	"MyRequests":        "My requests reads the conversations, contacts and messages of the address signed in; the reader has no grant on the inbox",
	"MyRequestByNumber": "My requests reads the conversations, contacts and messages of the address signed in; the reader has no grant on the inbox",
	"DiscardObject": "removes the stored bytes of a refused request's files unless another row of the workspace uses them, which needs every table " +
		"that points at stored bytes",
}

// TestThePublicSiteReadsTheKnowledgeBaseAsTheHelpCenterReader: every store method the public site
// calls is either a reader method, whose body runs through helpCenterScoped and never through the
// app role's scope, or a reviewed app-role method.
func TestThePublicSiteReadsTheKnowledgeBaseAsTheHelpCenterReader(t *testing.T) {
	called := storeCalls(t, ".")
	for _, name := range called {
		if !slices.Contains(readerStoreMethods, name) && appRoleStoreMethods[name] == "" {
			t.Errorf("the public site calls Store.%s: add it to readerStoreMethods (run it through helpCenterScoped) "+
				"or to appRoleStoreMethods with the reason it must cross help centers", name)
		}
	}
	bodies := storeBodies(t, filepath.Join("..", "store"))
	for _, name := range readerStoreMethods {
		body, ok := bodies[name]
		if !ok {
			t.Errorf("store method %s not found", name)
			continue
		}
		if !strings.Contains(body, "helpCenterScoped(") {
			t.Errorf("Store.%s does not run as the help center reader (no helpCenterScoped)", name)
		}
		for _, appScope := range []string{"scoped(ctx", "InWorkspace(", "BeginWorkspace("} {
			if strings.Contains(body, appScope) {
				t.Errorf("Store.%s also reads as the app role (%s)", name, appScope)
			}
		}
	}
}

// storeCalls lists the Store methods the non-test files in dir call through a .Store field.
func storeCalls(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	for _, file := range parseDir(t, dir) {
		ast.Inspect(file.ast, func(n ast.Node) bool {
			call, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if inner, ok := call.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Store" && !slices.Contains(names, call.Sel.Name) {
				names = append(names, call.Sel.Name)
			}
			return true
		})
	}
	return names
}

// storeBodies maps each method of *Store in dir to the source text of its body.
func storeBodies(t *testing.T, dir string) map[string]string {
	t.Helper()
	bodies := map[string]string{}
	for _, file := range parseDir(t, dir) {
		for _, decl := range file.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Body == nil {
				continue
			}
			bodies[fn.Name.Name] = string(file.src[fn.Body.Pos()-file.base : fn.Body.End()-file.base])
		}
	}
	return bodies
}

type parsedFile struct {
	ast  *ast.File
	src  []byte
	base token.Pos
}

func parseDir(t *testing.T, dir string) []parsedFile {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []parsedFile
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, parsedFile{ast: f, src: src, base: token.Pos(fset.File(f.Pos()).Base())})
	}
	return files
}
