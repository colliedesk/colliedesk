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
	groupInsert = regexp.MustCompile(`(?is)\bINSERT\s+INTO\s+conversations\s*\([^)]*\bgroup_id\b`)
	groupSet    = regexp.MustCompile(`(?is)\bgroup_id\s*=`)
)

// writesGroup says whether one SQL text puts a conversation in a group or takes it out.
func writesGroup(sql string) bool {
	if groupInsert.MatchString(sql) {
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
	return groupSet.MatchString(set)
}

// Every write of a conversation's group records who made it: an import writes over only what an import
// wrote, and an undo keeps what a person or an agent changed. A write without group_source in the same
// statement fails here.
func TestEveryGroupWriteKeepsWhoSetIt(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	writes := 0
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
		ast.Inspect(file, func(node ast.Node) bool {
			if n, ok := node.(*ast.BasicLit); ok && n.Kind == token.STRING {
				if text, err := strconv.Unquote(n.Value); err == nil && writesGroup(text) {
					writes++
					if !strings.Contains(text, "group_source") {
						t.Errorf("%s writes a conversation's group without group_source: %s", path, text)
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
	// The move and the split at least: fewer means the scan no longer sees the writes.
	if writes < 2 {
		t.Fatalf("found %d writes of a conversation's group", writes)
	}
}
