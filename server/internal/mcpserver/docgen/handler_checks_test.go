package docgen_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

const (
	handlersDir = "../../httpapi"
	authDir     = "../../auth"
)

// A handler that refuses a caller lacking a permission of its own, besides the one of its route's row,
// must have it declared on that row (Also) and in the Needs of every tool on that route, or the 403,
// the contract and the docs (docs/user/mcp.md, the Needs line of tools/list) miss it. The second
// permission belongs in routeAccess (need(p).and(q)), where the route table checks it and Needs reads it
// (#790). TestGeneratedDocsMatchTheCatalog runs it: the docs match the catalog only when the route
// table declares what the handlers check.
//
// The scan reads the handlers' source: a check is an if at the top of a handler, or first in the closure
// it hands to createOnce or runOnce, whose whole condition is a.refuseUnlessHeld(…, auth.PermX, nil), or
// !who.Can(auth.PermX) with writePermissionMissing in its body. A check that depends on the body or on
// the article (a non-nil last argument, a condition joined with && or ||) is what the body decides
// (BodyNeeds, byHandler rows) and is not read, nor is one made inside another helper.
func handlerChecksAreInTheToolDocs(t *testing.T) {
	checks, known := handlerChecks(t, handlersDir)
	if known < 5 {
		t.Fatalf("the scan found %d handler checks; it no longer reads the handlers (expected at least the publish checks of draft publish, reviews approve and articles publish)", known)
	}
	names := routeHandlers(t, filepath.Join(handlersDir, "routes.go"))
	routes := httpapi.Routes()
	if len(names) != len(routes) {
		t.Fatalf("routes.go lists %d handlers for %d routes: the scan pairs them by index as routeSpecs does", len(names), len(routes))
	}
	for _, problem := range undeclaredChecks(mcpserver.Catalog(), routes, httpapi.RouteAccessTable(), names, checks) {
		t.Error(problem)
	}
}

// The gate fails on a handler that checks a permission its route's row does not declare, or the tool's
// docs do not list, even when another route of the same tool needs it, and says what to change.
func TestHandlerChecksGateNamesTheFix(t *testing.T) {
	checks, known := handlerChecks(t, "testdata/secondcheck")
	if known != 3 {
		t.Fatalf("fixture: found %d checks, want 3 (the conditional ones are not read)", known)
	}
	names := routeHandlers(t, "testdata/secondcheck/routes.go")
	routes := []httpapi.Route{{Method: "PUT", Pattern: "/api/v1/kb/order"}, {Method: "DELETE", Pattern: "/api/v1/kb/collections/{id}"},
		{Method: "POST", Pattern: "/api/v1/kb/collections/{id}/restore"}}
	table := map[string]httpapi.TokenAccess{
		"PUT /api/v1/kb/order":                     {Permission: "kb_articles:update"},
		"DELETE /api/v1/kb/collections/{id}":       {Permission: "kb_articles:delete", Also: []string{"kb_articles:publish"}},
		"POST /api/v1/kb/collections/{id}/restore": {Permission: "kb_articles:delete"},
	}
	specs := []mcpserver.Spec{
		{Name: "colliedesk_kb_order_set", REST: []string{"PUT /api/v1/kb/order"}, Needs: []string{"kb_articles:update"}},
		// restore's check hides behind delete's row in the tool's Needs: the row still has to declare it.
		{Name: "colliedesk_kb_collection_delete", REST: []string{"DELETE /api/v1/kb/collections/{id}", "POST /api/v1/kb/collections/{id}/restore"},
			Needs: []string{"kb_articles:delete", "kb_articles:publish"}},
		{Name: "operator_tool", REST: []string{"PUT /api/v1/kb/order"}, Operator: true},
	}
	problems := undeclaredChecks(specs, routes, table, names, checks)
	fix := ": add it to the route's row in routeAccess (need(…).and(auth.…)) so the route table checks it and Needs lists it"
	want := []string{
		"handler setKBOrder of PUT /api/v1/kb/order checks kb_articles:publish, which its row in routeAccess does not declare" + fix,
		"handler restoreKBCollection of POST /api/v1/kb/collections/{id}/restore checks kb_articles:publish, which its row in routeAccess does not declare" + fix,
		"handler setKBOrder of PUT /api/v1/kb/order checks kb_articles:publish, which the docs of colliedesk_kb_order_set do not list" + fix,
	}
	if !slices.Equal(problems, want) {
		t.Fatalf("problems = %q,\nwant %q", problems, want)
	}
}

// undeclaredChecks names each permission a route's handler checks that the route's row in routeAccess
// does not declare (its permission, Also, or the permission a person-only row needs), then each one a
// workspace tool on the route does not list in Needs.
func undeclaredChecks(specs []mcpserver.Spec, routes []httpapi.Route, table map[string]httpapi.TokenAccess, handlers []string, checks map[string][]string) []string {
	const fix = ": add it to the route's row in routeAccess (need(…).and(auth.…)) so the route table checks it and Needs lists it"
	var problems []string
	byRoute := map[string][]string{}
	for index, route := range routes {
		key := route.Method + " " + route.Pattern
		byRoute[key] = append(byRoute[key], handlers[index])
		row := table[key]
		declared := append([]string{row.Permission, row.PersonNeeds}, row.Also...)
		for _, permission := range checks[handlers[index]] {
			if !slices.Contains(declared, permission) {
				problems = append(problems, fmt.Sprintf("handler %s of %s checks %s, which its row in routeAccess does not declare%s", handlers[index], key, permission, fix))
			}
		}
	}
	for _, spec := range specs {
		if spec.Operator {
			continue
		}
		for _, key := range spec.REST {
			for _, handler := range byRoute[key] {
				for _, permission := range checks[handler] {
					if !slices.Contains(spec.Needs, permission) {
						problems = append(problems, fmt.Sprintf("handler %s of %s checks %s, which the docs of %s do not list%s", handler, key, permission, spec.Name, fix))
					}
				}
			}
		}
	}
	return problems
}

// routeHandlers reads the handlers routeSpecs lists, in order: the method names of a.handler.
func routeHandlers(t *testing.T, path string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	ast.Inspect(file, func(node ast.Node) bool {
		function, ok := node.(*ast.FuncDecl)
		if !ok || function.Name.Name != "routeSpecs" {
			return true
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok || names != nil {
				return true
			}
			if array, ok := literal.Type.(*ast.ArrayType); !ok || !strings.Contains(fmt.Sprint(array.Elt), "HandlerFunc") {
				return true
			}
			names = []string{}
			for _, element := range literal.Elts {
				selector, ok := element.(*ast.SelectorExpr)
				if !ok {
					t.Fatalf("%s: routeSpecs lists %T, not a.handler", path, element)
				}
				names = append(names, selector.Sel.Name)
			}
			return false
		})
		return false
	})
	if names == nil {
		t.Fatalf("%s: no handler list in routeSpecs", path)
	}
	return names
}

// handlerChecks reads, per method of API in dir, the permissions it refuses without whatever the
// body says, and how many such checks it found.
func handlerChecks(t *testing.T, dir string) (map[string][]string, int) {
	t.Helper()
	permissions := authPermissions(t)
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	checks, found := map[string][]string{}, 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Recv == nil || function.Body == nil {
				continue
			}
			statements := slices.Clone(function.Body.List)
			for _, statement := range function.Body.List {
				if first := firstInOnceClosure(statement); first != nil {
					statements = append(statements, first)
				}
			}
			for _, statement := range statements {
				constant := checkedPermission(statement)
				if constant == "" {
					continue
				}
				value, ok := permissions[constant]
				if !ok {
					t.Fatalf("%s: %s checks auth.%s, which is not a string constant of package auth", path, function.Name.Name, constant)
				}
				found++
				if !slices.Contains(checks[function.Name.Name], value) {
					checks[function.Name.Name] = append(checks[function.Name.Name], value)
				}
			}
		}
	}
	return checks, found
}

// firstInOnceClosure is the first statement of the closure a top-level a.createOnce or a.runOnce call runs.
func firstInOnceClosure(statement ast.Stmt) ast.Stmt {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call, ok := expression.X.(*ast.CallExpr)
	if !ok || !isMethod(call.Fun, "createOnce", "runOnce") || len(call.Args) == 0 {
		return nil
	}
	closure, ok := call.Args[len(call.Args)-1].(*ast.FuncLit)
	if !ok || len(closure.Body.List) == 0 {
		return nil
	}
	return closure.Body.List[0]
}

// checkedPermission is the auth constant an unconditional check refuses without, or "".
func checkedPermission(statement ast.Stmt) string {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil {
		return ""
	}
	switch condition := branch.Cond.(type) {
	case *ast.CallExpr:
		// a.refuseUnlessHeld(response, request, who, auth.PermX, nil)
		if !isMethod(condition.Fun, "refuseUnlessHeld") || len(condition.Args) != 5 {
			return ""
		}
		if last, ok := condition.Args[4].(*ast.Ident); !ok || last.Name != "nil" {
			return ""
		}
		return authConstant(condition.Args[3])
	case *ast.UnaryExpr:
		// if !who.Can(auth.PermX) { a.writePermissionMissing(…) }
		call, ok := condition.X.(*ast.CallExpr)
		if condition.Op != token.NOT || !ok || !isMethod(call.Fun, "Can") || len(call.Args) != 1 {
			return ""
		}
		answers := false
		ast.Inspect(branch.Body, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok && isMethod(call.Fun, "writePermissionMissing") {
				answers = true
			}
			return !answers
		})
		if !answers {
			return ""
		}
		return authConstant(call.Args[0])
	}
	return ""
}

func isMethod(function ast.Expr, names ...string) bool {
	selector, ok := function.(*ast.SelectorExpr)
	return ok && slices.Contains(names, selector.Sel.Name)
}

// authConstant is the name of auth.Name, or "" for anything else.
func authConstant(expression ast.Expr) string {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if pkg, ok := selector.X.(*ast.Ident); !ok || pkg.Name != "auth" {
		return ""
	}
	return selector.Sel.Name
}

// authPermissions is every string constant of package auth, by name.
func authPermissions(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(authDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range file.Decls {
			group, ok := declaration.(*ast.GenDecl)
			if !ok || group.Tok != token.CONST {
				continue
			}
			for _, spec := range group.Specs {
				value := spec.(*ast.ValueSpec)
				for index, name := range value.Names {
					if index >= len(value.Values) {
						continue
					}
					if literal, ok := value.Values[index].(*ast.BasicLit); ok && literal.Kind == token.STRING {
						if text, err := strconv.Unquote(literal.Value); err == nil {
							values[name.Name] = text
						}
					}
				}
			}
		}
	}
	return values
}
