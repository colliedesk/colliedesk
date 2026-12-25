package triage_test

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite log-messages.txt from the code")

// fieldName is a slog key as the code writes one. Only literals of this shape are listed.
var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// startupFiles are where the errors a server stops with are worded: the exit line of collie.
var startupFiles = []string{
	"cmd/collie/commands.go", "cmd/collie/config_build.go", "cmd/collie/generation.go", "cmd/collie/main.go",
	"cmd/collie/reloader.go", "cmd/collie/serve.go", "internal/database/", "internal/serverconfig/",
}

// startEntries are the functions of package main that check the settings while the server starts. What
// they call, in this package or another, can stop the start or be logged as its reason.
var startEntries = []string{"serve", "buildConfig", "importGroupCheck", "openConfigStore", "startConfig"}

const modulePath = "github.com/colliedesk/colliedesk/server/"

var formatVerb = regexp.MustCompile(`%[-+# 0-9.*]*[a-zA-Z]`)

// startSentences are the error formats of the startup files and of every function the start entries
// reach. A method called on a value is not followed: list its package in startupFiles.
func startSentences(server string, parsed map[string]*ast.File, named map[string]map[string]string) []string {
	type function struct {
		body    ast.Node // a function's body, or the value of a package variable
		dir     string
		imports map[string]string // package name in the file -> directory
	}
	functions := map[string]function{}
	var queue []string
	found := map[string]bool{}
	collect := func(dir string, node ast.Node) {
		ast.Inspect(node, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if receiver := receiverName(selector.X); !(receiver == "fmt" && selector.Sel.Name == "Errorf" || receiver == "errors" && selector.Sel.Name == "New") {
				return true
			}
			format := formatOf(call.Args[0], named[dir])
			// What it wraps is said by its own sentence.
			format = strings.TrimSuffix(format, ": %w")
			// Too few words of its own would match any error.
			if words := formatVerb.ReplaceAllString(format, ""); len(strings.Trim(words, " :\"'(),.")) >= 12 && !strings.ContainsAny(format, "\r\n\t") {
				found[format] = true
			}
			return true
		})
	}
	for path, file := range parsed {
		relative := filepath.ToSlash(strings.TrimPrefix(path, server+string(filepath.Separator)))
		dir := filepath.Dir(path)
		imports := map[string]string{}
		for _, spec := range file.Imports {
			imported, _ := strconv.Unquote(spec.Path.Value)
			if rest, ours := strings.CutPrefix(imported, modulePath); ours {
				name := rest[strings.LastIndex(rest, "/")+1:]
				if spec.Name != nil {
					name = spec.Name.Name
				}
				imports[name] = filepath.Join(server, filepath.FromSlash(rest))
			}
		}
		for _, declaration := range file.Decls {
			// An error kept in a package variable is returned by name.
			if general, ok := declaration.(*ast.GenDecl); ok && general.Tok == token.VAR {
				for _, spec := range general.Specs {
					value := spec.(*ast.ValueSpec)
					for i, ident := range value.Names {
						if i < len(value.Values) {
							functions[dir+"."+ident.Name] = function{body: value.Values[i], dir: dir, imports: imports}
						}
					}
				}
			}
			if declared, ok := declaration.(*ast.FuncDecl); ok && declared.Recv == nil && declared.Body != nil {
				id := dir + "." + declared.Name.Name
				functions[id] = function{body: declared.Body, dir: dir, imports: imports}
				if dir == filepath.Join(server, "cmd", "collie") && slices.Contains(startEntries, declared.Name.Name) {
					queue = append(queue, id)
				}
			}
		}
		if slices.ContainsFunc(startupFiles, func(prefix string) bool { return strings.HasPrefix(relative, prefix) }) {
			collect(dir, file)
		}
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		one, ok := functions[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		collect(one.dir, one.body)
		ast.Inspect(one.body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := node.X.(*ast.Ident); ok && one.imports[pkg.Name] != "" {
					queue = append(queue, one.imports[pkg.Name]+"."+node.Sel.Name)
				}
			case *ast.Ident:
				queue = append(queue, one.dir+"."+node.Name)
			}
			return true
		})
	}
	return slices.Sorted(maps.Keys(found))
}

// returned are the log calls whose message a function returns: the variable logged and the function.
var returned = map[string]string{"billingWarning": "billingAtStart", "signupWarning": "signupProblem"}

// scanLog lists what the server's code can put in its log: the messages of every log call, the start
// of every log.Printf format, the words an exit line can start with, the field names and the refusal
// kinds of the MCP tools. unresolved names the log calls whose message is not written in the code.
func scanLog(t *testing.T, server string) (lines, unresolved []string) {
	t.Helper()
	files := token.NewFileSet()
	parsed := map[string]*ast.File{}
	// Package level string constants and variables, so logger.Error(billingWarning) is read too.
	named := map[string]map[string]string{}
	err := filepath.WalkDir(server, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if name == "testdata" || strings.HasSuffix(name, "-stand-in") || name == "triage" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			return err
		}
		parsed[path] = file
		dir := filepath.Dir(path)
		if named[dir] == nil {
			named[dir] = map[string]string{}
		}
		for _, declaration := range file.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok || (general.Tok != token.CONST && general.Tok != token.VAR) {
				continue
			}
			for _, spec := range general.Specs {
				value := spec.(*ast.ValueSpec)
				for i, ident := range value.Names {
					if i < len(value.Values) {
						if text, ok := literal(value.Values[i], nil); ok {
							named[dir][ident.Name] = text
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	loggers := loggerNames(parsed)
	seen := map[string]bool{}
	add := func(parts ...string) {
		line := strings.Join(parts, "\t")
		if !seen[line] {
			seen[line] = true
			lines = append(lines, line)
		}
	}
	key := func(expr ast.Expr) {
		if text, ok := literal(expr, nil); ok && fieldName.MatchString(text) {
			add("key", text)
		}
	}
	for path, file := range parsed {
		relative := filepath.ToSlash(strings.TrimPrefix(path, server+string(filepath.Separator)))
		names := named[filepath.Dir(path)]
		isLogger := loggers.in(filepath.Dir(path), file)
		logs := slices.ContainsFunc(file.Imports, func(spec *ast.ImportSpec) bool { return spec.Path.Value == `"log/slog"` })
		startup := slices.ContainsFunc(startupFiles, func(prefix string) bool { return strings.HasPrefix(relative, prefix) })
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || !slices.Contains(slices.Collect(maps.Values(returned)), function.Name.Name) {
				continue
			}
			ast.Inspect(function, func(node ast.Node) bool {
				if statement, ok := node.(*ast.ReturnStmt); ok {
					for _, result := range statement.Results {
						if call, ok := result.(*ast.CallExpr); ok && len(call.Args) > 0 {
							if text, ok := literal(call.Args[0], names); ok {
								prefix, _, _ := strings.Cut(text, "%")
								add("printf", prefix)
							}
						} else if text, ok := literal(result, names); ok && text != "" {
							add("log", text)
						}
					}
				}
				return true
			})
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.KeyValueExpr:
				if ident, ok := node.Key.(*ast.Ident); ok && ident.Name == "errorType" {
					if text, ok := literal(node.Value, names); ok {
						add("value", "error_type", text)
					}
				}
			case *ast.CompositeLit:
				// Attributes built as a slice: []any{"request_id", id, ...}.
				if array, ok := node.Type.(*ast.ArrayType); logs && ok && array.Len == nil {
					if element, ok := array.Elt.(*ast.Ident); ok && element.Name == "any" {
						for i := 0; i < len(node.Elts); i += 2 {
							key(node.Elts[i])
						}
					}
				}
			case *ast.CallExpr:
				if ident, ok := node.Fun.(*ast.Ident); ok {
					if logs && ident.Name == "append" && len(node.Args) > 2 {
						for i := 1; i < len(node.Args); i += 2 {
							key(node.Args[i])
						}
					}
					if ident.Name == "refusedAs" && len(node.Args) == 1 {
						if text, ok := literal(node.Args[0], names); ok {
							add("value", "error_type", text)
						}
					}
					return true
				}
				selector, ok := node.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				method := selector.Sel.Name
				receiver := receiverName(selector.X)
				switch {
				case method == "refusal" && len(node.Args) > 1 && strings.HasPrefix(relative, "internal/mcpserver/"):
					if text, ok := literal(node.Args[0], names); ok {
						add("value", "error_type", text)
					}
				case startup && (receiver == "fmt" && method == "Errorf" || receiver == "errors" && method == "New") && len(node.Args) > 0:
					if text, ok := literal(node.Args[0], names); ok {
						if prefix := formatPrefix(text); len(prefix) >= 5 {
							add("error", prefix)
						}
					}
				case receiver == "log" && (strings.HasPrefix(method, "Print") || strings.HasPrefix(method, "Fatal")) && len(node.Args) > 0:
					if text, ok := literal(node.Args[0], names); ok {
						if strings.HasSuffix(method, "f") {
							text, _, _ = strings.Cut(text, "%")
						}
						if len(strings.TrimSpace(text)) >= 8 {
							add("printf", text)
						}
					}
				case receiver == "slog" && slices.Contains([]string{"String", "Int", "Int64", "Any", "Bool", "Duration", "Time", "Group"}, method) && len(node.Args) > 0:
					key(node.Args[0])
				case method == "With" && isLogger(selector.X):
					for i := 0; i < len(node.Args); i += 2 {
						key(node.Args[i])
					}
				case isLogger(selector.X):
					at := -1
					switch method {
					case "Debug", "Info", "Warn", "Error":
						at = 0
					case "DebugContext", "InfoContext", "WarnContext", "ErrorContext":
						at = 1
					case "Log":
						at = 2
					}
					if at < 0 || len(node.Args) <= at {
						return true
					}
					if ident, ok := node.Args[at].(*ast.Ident); ok && returned[ident.Name] != "" {
						return true
					}
					text, ok := literal(node.Args[at], names)
					if !ok {
						unresolved = append(unresolved, files.Position(node.Pos()).String())
						return true
					}
					add("log", text)
					for i := at + 1; i < len(node.Args); i++ {
						if _, ok := literal(node.Args[i], nil); ok {
							key(node.Args[i])
							i++
						}
					}
				}
			}
			return true
		})
	}
	for _, sentence := range startSentences(server, parsed, named) {
		add("sentence", sentence)
	}
	slices.Sort(lines)
	slices.Sort(unresolved)
	return lines, unresolved
}

// loggerSet is, per package directory, the names of the fields, parameters, variables and functions
// that are or give a *slog.Logger.
type loggerSet map[string]map[string]bool

func loggerNames(parsed map[string]*ast.File) loggerSet {
	set := loggerSet{}
	for path, file := range parsed {
		dir := filepath.Dir(path)
		if set[dir] == nil {
			set[dir] = map[string]bool{}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.Field:
				if isLoggerType(node.Type) {
					for _, name := range node.Names {
						set[dir][name.Name] = true
					}
				}
			case *ast.FuncDecl:
				if results := node.Type.Results; results != nil && len(results.List) == 1 && isLoggerType(results.List[0].Type) {
					set[dir][node.Name.Name] = true
				}
			}
			return true
		})
	}
	return set
}

func isLoggerType(expr ast.Expr) bool {
	pointer, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	selector, ok := pointer.X.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "Logger" && receiverName(selector.X) == "slog"
}

// in says for one file whether an expression is a logger, following the variables it assigns.
func (set loggerSet) in(dir string, file *ast.File) func(ast.Expr) bool {
	variables := map[string]bool{}
	var is func(ast.Expr) bool
	is = func(expr ast.Expr) bool {
		switch expr := expr.(type) {
		case *ast.Ident:
			return expr.Name == "slog" || expr.Name == "logger" || variables[expr.Name] || set[dir][expr.Name]
		case *ast.SelectorExpr:
			return expr.Sel.Name == "Logger" || expr.Sel.Name == "logger" || set[dir][expr.Sel.Name]
		case *ast.CallExpr:
			switch fun := expr.Fun.(type) {
			case *ast.Ident:
				return set[dir][fun.Name]
			case *ast.SelectorExpr:
				if fun.Sel.Name == "With" || fun.Sel.Name == "WithGroup" || fun.Sel.Name == "Default" || fun.Sel.Name == "New" {
					return is(fun.X)
				}
				return set[dir][fun.Sel.Name]
			}
		}
		return false
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if assign, ok := node.(*ast.AssignStmt); ok && len(assign.Lhs) == len(assign.Rhs) {
			for i, value := range assign.Rhs {
				if ident, ok := assign.Lhs[i].(*ast.Ident); ok && is(value) {
					variables[ident.Name] = true
				}
			}
		}
		return true
	})
	return is
}

// receiverName is the last name of what a method is called on: slog, logger, s.config.Logger and
// slog.Default() give slog, logger, Logger and slog.
func receiverName(expr ast.Expr) string {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name
	case *ast.SelectorExpr:
		return expr.Sel.Name
	case *ast.CallExpr:
		if selector, ok := expr.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "Default" {
			return receiverName(selector.X)
		}
	}
	return ""
}

// formatOf is an error's text as a format: what is joined to it at run time is a parameter.
func formatOf(expr ast.Expr, names map[string]string) string {
	if joined, ok := expr.(*ast.BinaryExpr); ok {
		return formatOf(joined.X, names) + formatOf(joined.Y, names)
	}
	if text, ok := literal(expr, names); ok {
		return text
	}
	return "%s"
}

// whole says every part of a string is written in the code.
func whole(expr ast.Expr, names map[string]string) bool {
	if joined, ok := expr.(*ast.BinaryExpr); ok {
		return whole(joined.X, names) && whole(joined.Y, names)
	}
	_, ok := literal(expr, names)
	return ok
}

// literal reads a string written in the code: a literal, a concatenation that starts with one (the
// leading literals are kept) or a package level name.
func literal(expr ast.Expr, names map[string]string) (string, bool) {
	switch expr := expr.(type) {
	case *ast.BasicLit:
		if expr.Kind != token.STRING {
			return "", false
		}
		text, err := strconv.Unquote(expr.Value)
		return text, err == nil
	case *ast.BinaryExpr:
		left, ok := literal(expr.X, names)
		if !ok {
			return "", false
		}
		if !whole(expr.X, names) {
			return left, true
		}
		right, ok := literal(expr.Y, names)
		if !ok {
			return left, true
		}
		return left + right, true
	case *ast.Ident:
		text, ok := names[expr.Name]
		return text, ok
	}
	return "", false
}

// formatPrefix is a format up to its first parameter, without the colon that joins it to what follows.
func formatPrefix(format string) string {
	prefix, _, _ := strings.Cut(format, "%")
	return strings.TrimRight(prefix, " :(\"'")
}

// A logger kept in a variable of another name is still a logger: its lines say why mail did not come in.
func TestTriageFindsLoggersByWhatTheyAreNotByTheirName(t *testing.T) {
	server := t.TempDir()
	source := `package reader

import "log/slog"

type Reader struct{ audit *slog.Logger }

func (r *Reader) logger() *slog.Logger { return slog.Default() }

func (r *Reader) read(id string, sink *slog.Logger, why string) {
	log := r.logger().With("gmail_message", id)
	log.Warn("message by a derived logger", "bytes", 1)
	r.audit.Info("message by a logger field")
	sink.Error("message by a logger parameter")
	r.logger().With("channel", id).Warn("message by a chained call")
	log.Warn(why)
}
`
	if err := os.WriteFile(filepath.Join(server, "reader.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	lines, unresolved := scanLog(t, server)
	for _, want := range []string{
		"log\tmessage by a derived logger", "log\tmessage by a logger field", "log\tmessage by a logger parameter",
		"log\tmessage by a chained call", "key\tgmail_message", "key\tchannel", "key\tbytes",
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("not listed: %q\n%q", want, lines)
		}
	}
	if len(unresolved) != 1 {
		t.Errorf("a message built at run time is not reported: %q", unresolved)
	}
}

// A check the start calls in any package is listed without anyone naming its file.
func TestTriageListsTheRefusalsOfEveryCheckTheStartCalls(t *testing.T) {
	server := t.TempDir()
	for name, source := range map[string]string{
		"cmd/collie/serve.go": `package main

import "github.com/colliedesk/colliedesk/server/internal/check"

func serve() error { return local() }
`,
		"cmd/collie/local.go": `package main

import "github.com/colliedesk/colliedesk/server/internal/check"

func local() error { return check.Keys("") }

func unused() error { return errors.New("never called while the server starts") }
`,
		"internal/check/check.go": `package check

import (
	"errors"
	"fmt"
)

var errSealed = errors.New("a sealed value cannot be opened")

var errUnused = errors.New("returned by nothing the start calls")

func Keys(value string) error {
	if value == "sealed" {
		return errSealed
	}
	if value == "taken" {
		return errors.New("names below " + value + " already belong to this server")
	}
	return one(value)
}

func one(value string) error {
	if value == "" {
		return fmt.Errorf("key %q must be written in full: %w", value, nil)
	}
	return fmt.Errorf("%s: %w", value, nil)
}
`,
	} {
		path := filepath.Join(server, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lines, _ := scanLog(t, server)
	var sentences []string
	for _, line := range lines {
		if sentence, ok := strings.CutPrefix(line, "sentence\t"); ok {
			sentences = append(sentences, sentence)
		}
	}
	want := []string{"a sealed value cannot be opened", "key %q must be written in full", "names below %s already belong to this server"}
	if !slices.Equal(sentences, want) {
		t.Errorf("sentences %q, want %q", sentences, want)
	}
}

func TestTriageListsEveryLogMessage(t *testing.T) {
	lines, unresolved := scanLog(t, filepath.Join("..", ".."))
	if len(unresolved) > 0 {
		t.Errorf("write these log messages as literals or package constants, so collie triage can list them:\n%s", strings.Join(unresolved, "\n"))
	}
	for _, line := range lines {
		if strings.ContainsAny(line, "\r\n") {
			t.Errorf("a log message holds a line break: %q", line)
		}
	}
	want := strings.Join(lines, "\n") + "\n"
	if *update {
		if err := os.WriteFile("log-messages.txt", []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile("log-messages.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) == want {
		return
	}
	listed := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n")
	var missing, extra []string
	for _, line := range lines {
		if !slices.Contains(listed, line) {
			missing = append(missing, line)
		}
	}
	for _, line := range listed {
		if !slices.Contains(lines, line) {
			extra = append(extra, line)
		}
	}
	t.Errorf("log-messages.txt differs from the code; run\n  go test ./internal/triage -run TestTriageListsEveryLogMessage -update\nmissing: %q\nno longer in the code: %q", missing, extra)
}
