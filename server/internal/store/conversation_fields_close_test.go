package store_test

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

var (
	statusInsert = regexp.MustCompile(`(?is)\bINSERT\s+INTO\s+conversations\s*\(`)
	statusSet    = regexp.MustCompile(`(?is)(^|[\s,])status\s*=`)
	whereClause  = regexp.MustCompile(`(?is)\bWHERE\b`)
	updateStart  = regexp.MustCompile(`(?is)\bUPDATE\s+conversations\b(\s+[a-z]\b)?\s+SET\b`)
)

// writesStatus says whether one SQL text puts a status on a conversation.
func writesStatus(sql string) bool {
	if statusInsert.MatchString(sql) {
		return true
	}
	start := updateStart.FindStringIndex(sql)
	if start == nil {
		return false
	}
	set := sql[start[1]:]
	if end := whereClause.FindStringIndex(set); end != nil {
		set = set[:end[0]]
	}
	return statusSet.MatchString(set)
}

// Every place that writes a conversation's status, and what it does with required fields: "asks"
// refuses a resolve or close with one empty, anything else says why it goes through. A new place, or
// one more in a file listed here, fails until it says which.
var statusWrites = map[string]struct {
	writes int
	does   string
}{
	"store/conversation-update.go":      {1, "asks"},
	"store/conversation-bulk-update.go": {1, "asks"},
	"store/arrival-rules-run.go":        {1, "a rule sets it as mail arrives or after a wait: nobody is there to fill a field"},
	"store/auto-answer-feedback.go":     {2, "the customer or the quiet time resolves an AI answer, or their 'not solved' reopens it"},
	"store/auto-close.go":               {1, "closes what a person already resolved"},
	"store/auto-send.go":                {1, "sets pending, which closes nothing"},
	"store/channel-ingest.go":           {2, "a customer's message opens, reopens or files as spam"},
	"store/conversation-spam.go":        {2, "Spam and Not spam: filing away and giving back the status from before"},
	"store/conversations.go":            {2, "a new conversation is open"},
	"store/kb-article-feedback.go":      {1, "a new conversation is open"},
	"store/problem-report.go":           {1, "a new conversation is open"},
	"store/message-detach.go":           {1, "a detached message only reopens"},
	"store/message-moves.go":            {6, "a merge closes its source, and its undo gives back the statuses from before; neither resolves a request"},
	"freshdesk/writes.go":               {2, "an import keeps the status the old helpdesk had"},
	"helpscout/conversation-write.go":   {2, "an import keeps the status the old helpdesk had"},
	"bundle/run.go":                     {1, "an import keeps the status the old helpdesk had"},
	"channels/channeltest/contract.go":  {1, "a helper of the channel tests"},
}

// mayBeMissing are the files that may resolve or close with a required field empty through the
// shared update: no person or agent is deciding the status there.
var mayBeMissing = map[string]bool{"channels/zalo/staff.go": true, "store/saved-reply-applications.go": true}

func TestEveryStatusWriteSaysWhatItDoesWithRequiredFields(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]int{}
	asks := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, source, 0)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.BasicLit:
				if n.Kind == token.STRING {
					if text, err := strconv.Unquote(n.Value); err == nil && writesStatus(text) {
						found[name]++
					}
				}
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "FieldsMayBeMissing" && !mayBeMissing[name] {
					t.Errorf("internal/%s skips required fields: only what no person or agent asked for may (mayBeMissing)", name)
				}
			case *ast.CallExpr:
				if called, ok := n.Fun.(*ast.Ident); ok && called.Name == "refuseMissingFields" {
					asks[name] = true
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, count := range found {
		row, listed := statusWrites[name]
		if !listed || row.writes != count {
			t.Errorf("internal/%s writes a conversation's status %d time(s), statusWrites says %d: call refuseMissingFields where a person or an agent resolves or closes, or say in the row why it goes through", name, count, row.writes)
		}
	}
	for name, row := range statusWrites {
		if found[name] == 0 {
			t.Errorf("statusWrites names internal/%s, which writes no status", name)
		}
		if row.does == "asks" && !asks[name] {
			t.Errorf("internal/%s no longer calls refuseMissingFields", name)
		}
	}
}
