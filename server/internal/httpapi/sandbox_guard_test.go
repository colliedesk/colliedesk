package httpapi_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// A route that reaches outside the server says what a sandbox does on it: simulate, allow (with why) or
// refuse. A new one fails here until it does.
func TestEveryRouteReachingOutsideSaysWhatASandboxDoes(t *testing.T) {
	rules := httpapi.SandboxRoutesTable()
	for _, route := range slices.Sorted(maps.Keys(httpapi.RoutesReachingOutsideTable())) {
		if _, found := rules[route]; !found {
			t.Errorf("%s reaches outside and has no row in sandboxRoutes (internal/httpapi/sandbox-routes.go)", route)
		}
	}
	routes := map[string]bool{}
	for _, route := range httpapi.Routes() {
		routes[route.Method+" "+route.Pattern] = true
	}
	for route := range rules {
		if !routes[route] && !strings.Contains(route, "/api/v1/channels/{id}/") {
			t.Errorf("sandboxRoutes names %s, which is no route", route)
		}
	}
}

// waysOut is every file of the server that can open a connection to another computer, with why a sandbox
// cannot use it to send. A new one fails here: say which of the sandbox's three guards holds it (the
// outbox trigger, the mail gate, sandboxRoutes), or why it needs none.
var waysOut = map[string]string{
	"email/smtp.go":                       "the SMTP sender itself: every caller is listed here",
	"cmd/collie/generation.go":            "server mail goes through the mail gate; the outbox sender only gets what the database let be queued, and nothing of a sandbox is",
	"cmd/collie/lifecycle.go":             "goes through the mail gate",
	"cmd/collie/retention.go":             "goes through the mail gate",
	"cmd/collie/billing.go":               "an alert to the operator about payments; a sandbox has none",
	"httpapi/operator-config-handlers.go": "the operator's own test email, about no workspace",
	"aiprovider/http.go":                  "calls the workspace's own AI provider (the included AI is off in a sandbox on Cloud); reaches no customer",
	"ai/service.go":                       "the client of the same AI provider calls",
	"webhooks/sender.go":                  "sends to a workspace's webhooks: a sandbox has none, refused by sandboxRoutes and by the database",
	"channels/pipeline/fetch.go":          "fetches the files of what a channel received; a sandbox has no connected channel and receives nothing",
	"channels/zalo/zalo.go":               "needs a Zalo channel, which a sandbox refuses to connect; its replies go through the outbox",
	"google/google.go":                    "needs a connected Gmail mailbox, which a sandbox refuses; replies go through the outbox",
	"microsoft/microsoft.go":              "needs a connected Microsoft mailbox, which a sandbox refuses; replies go through the outbox",
	"cursor/client.go":                    "Autofix, which a sandbox refuses",
	"github/client.go":                    "Autofix, which a sandbox refuses",
	"freshdesk/transport.go":              "imports, which a sandbox refuses",
	"helpscout/transport.go":              "imports, which a sandbox refuses",
	"importkit/transport.go":              "imports, which a sandbox refuses",
	"polar/client.go":                     "checkout and the billing portal, which a sandbox refuses; it has no subscription",
	"resend/domains.go":                   "domain verification, which a sandbox refuses",
	"helpcenter/address-check.go":         "a help center's own domain, which a sandbox refuses to set",
	"hcanalytics/send.go":                 "events of a public help center, which a sandbox cannot turn on",
	"lookup/lookup.go":                    "calls a workspace's lookup server, which a sandbox refuses to connect",
	"mailimage/fetch.go":                  "fetches remote pictures of received email, and a sandbox receives none",
	"metaconversions/worker.go":           "conversion events of sign-ups and payments; a sandbox is neither",
	"telemetry/funnel.go":                 "funnel events, which nothing records for a sandbox",
	"telemetry/telemetry.go":              "the heartbeat, which counts no sandbox",
	"cloudauth/verifier.go":               "checks a sign-in token; carries nothing about a workspace",
	"httpapi/oauth-clients.go":            "reads an MCP client's public metadata; carries nothing about a workspace",
	"httpapi/operator-config-guards.go":   "checks the operator's settings; carries nothing about a workspace",
	"mcpbridge/bridge.go":                 "the command line talking to its own server",
	"cmd/collie/commands.go":              "the health check of its own server",
	"cmd/collie/triage.go":                "the operator's check of its own server and mail relay; it signs in to the relay and sends no message",
	"cmd/collie/e2e_dns.go":               "the end-to-end tests' stand-in DNS",
}

// Anything that dials out: an SMTP sender, an HTTP client, transport or dialer, the default client, and
// the packages' own dialing functions.
var dialingSelectors = map[string][]string{
	"email": {"SMTPSender"},
	"http":  {"Client", "Transport", "DefaultClient", "DefaultTransport", "Get", "Post", "Head", "PostForm"},
	"net":   {"Dialer", "Dial", "DialTimeout", "DialTCP", "DialUDP"},
	"tls":   {"Dial", "DialWithDialer", "Dialer"},
	"smtp":  {"Dial", "SendMail", "NewClient"},
	// The guarded client of addresses a workspace names: it opens connections like any other.
	"aiprovider": {"NewHTTPClient"},
}

func TestEveryWayOutOfTheServerIsKnownToTheSandbox(t *testing.T) {
	found := map[string][]string{}
	for _, root := range []string{"..", "../../cmd/collie"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			imported := map[string]bool{}
			for _, spec := range file.Imports {
				target, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				imported[target] = true
			}
			packages := map[string]bool{
				"email": imported["github.com/colliedesk/colliedesk/server/internal/email"],
				"http":  imported["net/http"], "net": imported["net"], "tls": imported["crypto/tls"], "smtp": imported["net/smtp"],
				"aiprovider": imported["github.com/colliedesk/colliedesk/server/internal/aiprovider"],
			}
			name := strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(path), "../../"), "../")
			ast.Inspect(file, func(node ast.Node) bool {
				// A type named in a signature or a field opens nothing; a value of it does.
				var selector ast.Expr
				switch n := node.(type) {
				case *ast.CompositeLit:
					selector = n.Type
				case *ast.CallExpr:
					selector = n.Fun
				case *ast.SelectorExpr:
					if n.Sel.Name == "DefaultClient" || n.Sel.Name == "DefaultTransport" {
						selector = n
					}
				}
				if selected, ok := selector.(*ast.SelectorExpr); ok {
					if pkg, ok := selected.X.(*ast.Ident); ok && packages[pkg.Name] && slices.Contains(dialingSelectors[pkg.Name], selected.Sel.Name) {
						use := pkg.Name + "." + selected.Sel.Name
						if !slices.Contains(found[name], use) {
							found[name] = append(found[name], use)
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if waysOut[name] == "" {
			t.Errorf("%s opens connections (%s) and waysOut does not say why a sandbox sends nothing through it", name, strings.Join(found[name], ", "))
		}
	}
	for name := range waysOut {
		if found[name] == nil {
			t.Errorf("waysOut names %s, which opens no connection", name)
		}
	}
}
