// Package customerbrand holds the gate that keeps the product's name out of everything an end customer
// sees (#125): the emails, the help center, the rating and feedback pages and the chat. It reads the
// sources; the pages and the emails themselves are read by TestEveryPublicPageIsFreeOfTheProductName
// (httpapi) and TestEveryEmailToACustomerIsFreeOfTheProductName (emailoutbox, requestmail).
package customerbrand

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var productName = regexp.MustCompile(`(?i)colliedesk`)

// served are the files sent to a customer as they are.
var served = []string{"helpcenter/templates", "helpcenter/static", "channels/helpchat/web"}

// goSources are the packages and files whose text can reach a customer, by directory below internal/.
var goSources = []string{
	"helpcenter", "requestmail", "emailoutbox", "satisfaction", "autoanswer", "autoclose", "email",
	"channels/webform", "channels/helpchat", "channels/hcrequest", "channels/zalo",
	"httpapi/satisfaction-page.go", "httpapi/auto-answer-feedback-page.go", "httpapi/web-form-handlers.go",
	"httpapi/help-chat-handlers.go", "httpapi/live-chat-visitor-handlers.go",
	"store/satisfaction.go", "store/status-notices.go", "store/live-chat-email.go", "store/help-center-request-mail.go",
}

// allowed are the literals and served lines that name the product and never reach a customer as words,
// each with why. One that is gone from its file makes the test fail, so this list only shrinks.
var allowed = map[string]string{
	"channels/helpchat/web/chat.js var oldKey = 'colliedesk'; // #944": "the message key of the widget.js a site cached before the upgrade, for one release (issue #944)",
	"helpcenter/team-mark.go colliedesk_team":                          "a query parameter only the app's own links carry, for a team member's visit",
	"helpcenter/address-check.go colliedesk help center\x00":           "hashed into the domain check's marker; the page carries only the digest",
	"helpcenter/address-check.go Colliedesk help center check":         "the User-Agent of the server's request to the workspace's own domain",
	"email/parse.go @colliedesk.invalid":                               "the domain of the ids stored for mail without a usable Message-ID; never sent (compose.go)",
}

func TestCustomerFacingSourcesNeverNameTheProduct(t *testing.T) {
	const internal = ".."
	seen := map[string]bool{}
	for _, dir := range served {
		files := 0
		err := filepath.WalkDir(filepath.Join(internal, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			for number, line := range strings.Split(string(body), "\n") {
				if !productName.MatchString(line) {
					continue
				}
				if key := relative(internal, path) + " " + strings.TrimSpace(line); allowed[key] != "" {
					seen[key] = true
					continue
				}
				t.Errorf("%s:%d names the product to a customer: %s", relative(internal, path), number+1, snippet(line))
			}
			return nil
		})
		if err != nil || files == 0 {
			t.Fatalf("%s: %d files read, error %v", dir, files, err)
		}
	}
	for _, source := range goSources {
		files := []string{filepath.Join(internal, source)}
		if !strings.HasSuffix(source, ".go") {
			matches, err := filepath.Glob(filepath.Join(internal, source, "*.go"))
			if err != nil || len(matches) == 0 {
				t.Fatalf("%s: no Go files, error %v", source, err)
			}
			files = matches
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			fileSet := token.NewFileSet()
			file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(node ast.Node) bool {
				if _, ok := node.(*ast.ImportSpec); ok {
					return false
				}
				literal, ok := node.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatalf("%s: %v", path, err)
				}
				if !productName.MatchString(value) {
					return true
				}
				key := relative(internal, path) + " " + value
				if allowed[key] != "" {
					seen[key] = true
					return true
				}
				t.Errorf("%s:%d names the product in text that can reach a customer: %s", relative(internal, path),
					fileSet.Position(literal.Pos()).Line, snippet(value))
				return true
			})
		}
	}
	for key, why := range allowed {
		if !seen[key] {
			t.Errorf("remove the exception %q (%s): its literal is gone", key, why)
		}
	}
}

func relative(base, path string) string {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// snippet is the part of text around the first mention, so a long minified line stays readable.
func snippet(text string) string {
	at := productName.FindStringIndex(text)
	start, end := 0, len(text)
	if at != nil {
		start, end = max(0, at[0]-60), min(len(text), at[1]+60)
	}
	return strings.TrimSpace(text[start:end])
}

// bounces are the lines of the mail receivers under infra/mail whose words reach the person who wrote: a
// bounce quotes the MTA's SMTP reply, the pipe's stderr or the Worker's reason.
var bounces = map[string]*regexp.Regexp{
	"colliedesk-rcpt-policy.py":      regexp.MustCompile(`"[245]\d\d `),
	"colliedesk-inbound-pipe.sh":     regexp.MustCompile(`>&2`),
	"cloud-inbound-worker/worker.js": regexp.MustCompile(`setReject|keepOrReject|^\s*\d{3}: '`),
}

func TestMailBouncesNeverNameTheProduct(t *testing.T) {
	for name, sent := range bounces {
		body, err := os.ReadFile(filepath.Join("../../../infra/mail", name))
		if err != nil {
			t.Fatal(err)
		}
		read := 0
		for number, line := range strings.Split(string(body), "\n") {
			if !sent.MatchString(line) {
				continue
			}
			read++
			if productName.MatchString(line) {
				t.Errorf("infra/mail/%s:%d names the product in a bounce: %s", name, number+1, snippet(line))
			}
		}
		if read == 0 {
			t.Errorf("infra/mail/%s: no line matches %s: the test reads nothing", name, sent)
		}
	}
}
