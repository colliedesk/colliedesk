// Package triage writes the context file of `collie triage`: what a coding agent reads to investigate a
// self-hosted install. The file is pasted into a public issue, so everything in it is rebuilt from what
// is known to be safe: the words the code itself writes, numbers within a range, values of a closed set
// and error kinds. No line of a log, and no value this package does not know, is ever copied.
package triage

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
)

// listed is generated from the code: go test ./internal/triage -run TestTriageListsEveryLogMessage -update
//
//go:embed log-messages.txt
var listed string

type vocabulary struct {
	// log are the messages of slog calls, printf the words a log.Printf format starts with and startup
	// the words an exit line can start with; each longest first, so the longest match wins.
	log, printf, startup []string
	// sentences are the error formats of the checks the server runs while it starts.
	sentences        []string
	keys, errorTypes map[string]bool
}

var words = sync.OnceValue(func() vocabulary {
	v := vocabulary{keys: map[string]bool{}, errorTypes: map[string]bool{}}
	for _, line := range strings.Split(listed, "\n") {
		kind, text, _ := strings.Cut(line, "\t")
		switch kind {
		case "log":
			v.log = append(v.log, text)
		case "printf":
			v.printf = append(v.printf, text)
		case "error":
			v.startup = append(v.startup, text)
		case "sentence":
			v.sentences = append(v.sentences, text)
		case "key":
			v.keys[text] = true
		case "value":
			if _, value, ok := strings.Cut(text, "\t"); ok {
				v.errorTypes[value] = true
			}
		}
	}
	longestFirst := func(a, b string) int { return len(b) - len(a) }
	slices.SortStableFunc(v.log, longestFirst)
	slices.SortStableFunc(v.printf, longestFirst)
	slices.SortStableFunc(v.startup, longestFirst)
	return v
})
